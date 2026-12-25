package main

import (
	"cmp"
	"database/sql"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	dbtable "github.com/SORNISITH/db-table"
	"github.com/gin-gonic/gin"
)

const maxDesks = 500

// part [Private]: one ceremony of the program: "# Evening | ពេលល្ងាច | Garden Hall | 2027-01-30".
type part struct {
	Name       string // the first name that is written, guests are saved with it
	En, Km     string
	Place, Day string
	Lines      []string // with the heading
}

// ceremonies [Private]: splits a program at its headings; before = lines for everybody.
func ceremonies(program string) (before []string, parts []part) {
	for text := range strings.SplitSeq(program, "\n") {
		heading, ok := strings.CutPrefix(strings.TrimSpace(text), "#")
		if ok {
			f := append(strings.Split(heading, "|"), "", "", "")
			for i := range f {
				f[i] = strings.TrimSpace(f[i])
			}
			if name := cmp.Or(f[0], f[1]); name != "" {
				parts = append(parts, part{Name: name, En: f[0], Km: f[1], Place: f[2], Day: f[3]})
			}
		}
		if len(parts) == 0 {
			before = append(before, text)
		} else {
			parts[len(parts)-1].Lines = append(parts[len(parts)-1].Lines, text)
		}
	}
	return before, parts
}

// Parts [Public]: the names of the ceremonies, nil when there is nothing to choose.
func (e Event) Parts() []string {
	_, parts := ceremonies(e.Program)
	var names []string
	for _, p := range parts {
		if !slices.Contains(names, p.Name) {
			names = append(names, p.Name)
		}
	}
	if len(names) < 2 {
		return nil
	}
	return names
}

// invitedTo [Private]: reports if a guest is invited to a ceremony, "" = all.
func invitedTo(chosen, name string) bool {
	return chosen == "" || slices.Contains(strings.Split(chosen, "\n"), name)
}

// only [Private]: the event as a guest of some ceremonies may see it, without a trace of the others.
func (e Event) only(chosen string) Event {
	if chosen == "" {
		return e
	}
	before, parts := ceremonies(e.Program)
	parts = slices.DeleteFunc(parts, func(p part) bool { return !invitedTo(chosen, p.Name) })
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
	_, parts := ceremonies(program)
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

// moveParts [Private]: finds the ceremonies of a guest in a changed program, false when one is gone.
func moveParts(chosen string, old, now []string) (string, bool) {
	if chosen == "" {
		return "", true
	}
	names := strings.Split(chosen, "\n")
	for i, name := range names {
		if slices.Contains(now, name) {
			continue
		}
		at := slices.Index(old, name)
		if at < 0 || len(old) != len(now) || slices.Contains(old, now[at]) {
			return "", false
		}
		names[i] = now[at] // a new name at the same place
	}
	return strings.Join(names, "\n"), true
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

// coming [Private]: people who need a chair, everybody who has not said no.
func (g Guest) coming() int64 {
	switch g.Answer {
	case "yes":
		return g.People
	case "no":
		return 0
	}
	return g.Seats
}

// fillDesks [Private]: gives a table to guests without one, a group stays together when it fits.
func fillDesks(guests []Guest, size int64) {
	used, teams, last := map[int64]int64{}, map[string]map[int64]bool{}, int64(0)
	sit := func(g *Guest, desk int64) {
		g.Desk = desk
		used[desk] += g.coming()
		last = max(last, desk)
		if teams[g.Team] == nil {
			teams[g.Team] = map[int64]bool{}
		}
		teams[g.Team][desk] = true
	}
	open := map[string]int64{}
	for i := range guests {
		if g := &guests[i]; g.Desk > 0 && g.coming() > 0 {
			sit(g, g.Desk)
		} else {
			open[g.Team] += g.coming()
		}
	}
	find := func(need int64, ok func(desk int64) bool) int64 {
		for desk := int64(1); desk <= last; desk++ {
			if used[desk]+need <= size && ok(desk) {
				return desk
			}
		}
		return 0
	}
	for i := range guests {
		g := &guests[i]
		if g.Desk > 0 || g.coming() == 0 {
			continue
		}
		desk := int64(0)
		if g.Team != "" {
			desk = find(g.coming(), func(desk int64) bool { return teams[g.Team][desk] })
		}
		if desk == 0 {
			desk = find(min(max(open[g.Team], g.coming()), size), func(int64) bool { return true })
		}
		if desk == 0 && g.Team == "" {
			desk = find(g.coming(), func(int64) bool { return true })
		}
		if desk == 0 {
			desk = min(last+1, maxDesks)
		}
		open[g.Team] -= g.coming()
		sit(g, desk)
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
