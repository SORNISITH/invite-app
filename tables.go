package main

import (
	"database/sql"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	dbtable "github.com/SORNISITH/db-table"
	inviteengine "github.com/SORNISITH/invite-engine"
	"github.com/gin-gonic/gin"
)

const maxDesks = 500

// Parts [Public]: the names of the ceremonies, nil when there is nothing to choose.
func (e Event) Parts() []string { return inviteengine.Parts(e.Program) }

// invitedTo [Private]: reports if a guest is invited to a ceremony, "" = all.
func invitedTo(chosen, name string) bool {
	return chosen == "" || slices.Contains(strings.Split(chosen, "\n"), name)
}

// only [Private]: the event as a guest of some ceremonies may see it, without a trace of the others.
func (e Event) only(chosen string) Event {
	if chosen == "" {
		return e
	}
	before, parts := inviteengine.Ceremonies(e.Program)
	parts = slices.DeleteFunc(parts, func(p inviteengine.Ceremony) bool { return !invitedTo(chosen, p.Name) })
	program := before
	for _, p := range parts {
		program = append(program, p.Lines...)
	}
	// The picture for chats shows the time of the whole event.
	e.Program, e.Preview, e.Clock = strings.Join(program, "\n"), "", ""
	if len(parts) == 0 {
		return e
	}
	first := parts[0]
	if first.Day != "" {
		e.Day = first.Day
	}
	if first.Place != "" {
		e.Place, e.PlaceKm, e.Map = first.Place, "", ""
	}
	for _, text := range first.Lines[1:] {
		clock, _, _ := strings.Cut(text, "|")
		if _, err := time.Parse("15:04", strings.TrimSpace(clock)); err == nil {
			e.Clock = strings.TrimSpace(clock)
			break
		}
	}
	return e
}

// checkParts [Private]: checks the headings of a program.
func checkParts(program string) error {
	_, parts := inviteengine.Ceremonies(program)
	if len(parts) > 10 {
		return badInput("10 ceremonies at most.")
	}
	for _, p := range parts {
		if _, err := time.Parse(time.DateOnly, p.Day); p.Day != "" && err != nil {
			return badInput("Write the day of a ceremony like 2027-01-30: # Evening | ពេលល្ងាច | place | day")
		}
		if len([]rune(p.Name)) > 90 {
			return badInput("The name of a ceremony is too long.")
		}
	}
	return nil
}

// pickedParts [Private]: reads the ceremonies of a form, none or all = "".
func pickedParts(c *gin.Context, e Event) string {
	all := e.Parts()
	picked := slices.DeleteFunc(slices.Clone(all), func(name string) bool { return !slices.Contains(c.PostFormArray("part"), name) })
	if len(picked) == len(all) {
		return ""
	}
	return strings.Join(picked, "\n")
}

// engine [Private]: the guest as invite-engine needs it to plan the tables.
func (g Guest) engine() inviteengine.Guest {
	return inviteengine.Guest{Team: g.Team, Seats: g.Seats, Answer: g.Answer, People: g.People, Desk: g.Desk}
}

// coming [Private]: people who need a chair, everybody who has not said no.
func (g Guest) coming() int64 { return g.engine().Coming() }

// fillDesks [Private]: gives a table to guests without one, a group stays together when it fits.
func fillDesks(guests []Guest, size int64) {
	all := make([]inviteengine.Guest, len(guests))
	for i, g := range guests {
		all[i] = g.engine()
	}
	inviteengine.FillDesks(all, size)
	for i := range guests {
		guests[i].Desk = all[i].Desk
	}
}

// deskSize [Private]: chairs at one table.
func (e Event) deskSize() int64 {
	if e.DeskSize == 0 {
		return 10
	}
	return e.DeskSize
}

// tables [Route]: GET /events/:id/tables
func (a *app) tables(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	guests, err := a.guests.Find(c.Request.Context(), "WHERE event_id = ? AND answer <> 'no' ORDER BY desk, team, name, code", e.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	type row struct {
		Guest
		Chairs int64
	}
	type desk struct {
		N, People int64
		Over      bool
		Guests    []row
	}
	var desks []desk
	for _, g := range guests {
		if len(desks) == 0 || desks[len(desks)-1].N != g.Desk {
			desks = append(desks, desk{N: g.Desk})
		}
		d := &desks[len(desks)-1]
		d.People += g.coming()
		d.Over = d.N > 0 && d.People > e.deskSize()
		d.Guests = append(d.Guests, row{g, g.coming()})
	}
	a.show(c, http.StatusOK, "tables.html", gin.H{"Title": "Tables", "V": view(e, "en"), "Desks": desks, "Size": e.deskSize()})
}

// saveTables [Route]: POST /events/:id/tables
func (a *app) saveTables(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	ctx, codes, desks := c.Request.Context(), c.PostFormArray("code"), c.PostFormArray("desk")
	size, sizeError := strconv.ParseInt(c.PostForm("size"), 10, 64)
	guests, err := a.guests.Find(ctx, "WHERE event_id = ? ORDER BY team, name, code", e.ID)
	if err == nil && (sizeError != nil || size < 1 || size > 100 || len(codes) != len(desks)) {
		err = badInput("Write 1 to 100 people for one table.")
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	wanted, old := map[string]string{}, map[string]int64{}
	for i, code := range codes {
		wanted[code] = strings.TrimSpace(desks[i])
	}
	for i := range guests {
		g := &guests[i]
		old[g.Code] = g.Desk
		text, sent := wanted[g.Code]
		if c.PostForm("do") == "clear" {
			g.Desk = 0
		} else if sent {
			if g.Desk = 0; text != "" {
				if g.Desk, err = strconv.ParseInt(text, 10, 64); err != nil || g.Desk < 0 || g.Desk > maxDesks {
					a.fail(c, badInput(g.Name+": the table is a number from 1 to "+strconv.Itoa(maxDesks)+"."))
					return
				}
			}
		}
	}
	if c.PostForm("do") == "fill" {
		fillDesks(guests, size)
	}
	err = dbtable.Tx(ctx, a.DB.DB, func(tx *sql.Tx) error {
		for _, g := range guests {
			if g.Desk == old[g.Code] {
				continue
			}
			if _, err := a.guests.In(tx).Exec(ctx, "UPDATE {t} SET desk = ? WHERE code = ?", g.Desk, g.Code); err != nil {
				return err
			}
		}
		_, err := a.events.In(tx).Exec(ctx, "UPDATE {t} SET desk_size = ? WHERE id = ?", size, e.ID)
		return err
	})
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/tables")
}
