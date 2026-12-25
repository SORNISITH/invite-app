package main

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// totals [Private]: the numbers above the guest list.
type totals struct{ Guests, Sent, Seen, Remind, Yes, People, No, Open, Arrived, USD, KHR int64 }

// guestList [Route]: GET /events/:id/guests
func (a *app) guestList(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	guests, err := a.guests.Find(c.Request.Context(), "WHERE event_id = ? ORDER BY team, name, code", e.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	type row struct {
		Guest
		Link   string
		Remind bool // has the link, no answer, no reminder today
	}
	today := time.Now().Format(time.DateOnly)
	rows, sum := make([]row, len(guests)), totals{Guests: int64(len(guests))}
	for i, g := range guests {
		link := a.URL + "/i/" + g.Code
		rows[i] = row{g, link, g.SentAt > 0 && g.Answer == "" && !g.Closed && !e.closed() && e.Day >= today && time.Since(time.UnixMilli(max(g.SentAt, g.RemindedAt))) > 24*time.Hour}
		if rows[i].Remind {
			sum.Remind++
		}
		if g.SeenAt > 0 {
			sum.Seen++
		}
		switch g.Answer {
		case "yes":
			sum.Yes++
			sum.People += g.People
		case "no":
			sum.No++
		default:
			sum.Open++
		}
		if g.SentAt > 0 {
			sum.Sent++
		}
		sum.Arrived += g.Arrived
		sum.USD += g.GiftUSD
		sum.KHR += g.GiftKHR
	}
	type come struct {
		Name   string
		People int64
	}
	var parts []come
	for _, name := range e.Parts() {
		p := come{Name: name}
		for _, g := range guests {
			if g.Answer == "yes" && invitedTo(g.Parts, name) {
				p.People += g.People
			}
		}
		parts = append(parts, p)
	}
	have, err := a.invited(c.Request.Context(), e.UserID)
	if err != nil {
		a.fail(c, err)
		return
	}
	price := ""
	if a.khqr != nil {
		price = fmt.Sprintf("$%d.%02d", a.price/100, a.price%100)
	}
	a.show(c, http.StatusOK, "guests.html", gin.H{"Title": "Guests", "Come": parts, "Have": have, "Limit": e.people(), "Free": freePeople, "Price": price, "V": view(e, "en"), "Closed": e.closed(), "Chat": view(e, language(c, e)), "Rows": rows, "Sum": sum, "Door": a.URL + "/door/" + e.Door})
}

// parseGuests [Private]: reads one guest in each line: "Sok Dara, Family, 4".
func parseGuests(text string, e Event) ([]Guest, error) {
	var guests []Guest
	for row := range strings.SplitSeq(text, "\n") {
		parts := append(strings.Split(row, ","), "", "")
		g := Guest{Code: newID(), EventID: e.ID, Name: parts[0], Team: parts[1], Seats: e.seats(), CreatedAt: time.Now().UnixMilli()}
		if err := clean("The name", &g.Name, 100); err != nil {
			return nil, err
		}
		if err := clean("The group", &g.Team, 100); err != nil {
			return nil, err
		}
		if g.Name == "" {
			continue
		}
		if err := g.setSeats(parts[2]); err != nil {
			return nil, err
		}
		guests = append(guests, g)
	}
	return guests, nil
}

// setSeats [Private]: reads the number of people, also in Khmer digits; "" keeps the number.
func (g *Guest) setSeats(text string) error {
	text = strings.Map(func(r rune) rune {
		if r >= '០' && r <= '៩' {
			return r - '០' + '0'
		}
		return r
	}, strings.TrimSpace(text))
	if text == "" {
		return nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 || n > 50 {
		return badInput(g.Name + ": the number of people is 1 to 50.")
	}
	g.Seats = n
	return nil
}

// addGuests [Route]: POST /events/:id/guests
func (a *app) addGuests(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	guests, err := parseGuests(c.PostForm("guests"), e)
	if picked := c.PostFormArray("pick"); len(picked) > 0 && err == nil {
		guests, err = pickedGuests(c, picked, e)
	}
	for i := range guests {
		guests[i].Parts = pickedParts(c, e)
	}
	if err == nil {
		// All or none: after an error the same list can be sent again.
		err = a.invite(c, e, guests)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/guests")
}

// changeGuest [Route]: POST /events/:id/guests/:code
func (a *app) changeGuest(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	var err error
	switch c.PostForm("do") {
	case "delete":
		_, err = a.guests.Exec(c.Request.Context(), "DELETE FROM {t} WHERE code = ? AND event_id = ?", c.Param("code"), e.ID)
	case "close", "open":
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET closed = ? WHERE code = ? AND event_id = ?", c.PostForm("do") == "close", c.Param("code"), e.ID)
	case "sent", "unsent":
		sent := int64(0)
		if c.PostForm("do") == "sent" {
			sent = time.Now().UnixMilli()
		}
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET sent_at = ? WHERE code = ? AND event_id = ?", sent, c.Param("code"), e.ID)
	case "reminded":
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET reminded_at = ? WHERE code = ? AND event_id = ?", time.Now().UnixMilli(), c.Param("code"), e.ID)
	case "parts":
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET parts = ? WHERE code = ? AND event_id = ?", pickedParts(c, e), c.Param("code"), e.ID)
	case "hide", "unhide":
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET hidden = ? WHERE code = ? AND event_id = ?", c.PostForm("do") == "hide", c.Param("code"), e.ID)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/guests")
}

// exportGuests [Route]: GET /events/:id/guests.csv
func (a *app) exportGuests(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	guests, err := a.guests.Find(c.Request.Context(), "WHERE event_id = ? ORDER BY team, name, code", e.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="guests.csv"`)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	_, _ = c.Writer.WriteString("\ufeff") // Excel needs it to read Khmer
	// A text that starts like a formula would run in Excel.
	safe := func(text string) string {
		if text != "" && strings.ContainsAny(text[:1], "=+-@\t\r") {
			return "'" + text
		}
		return text
	}
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"Name", "Group", "Invited", "Answer", "People", "Wish", "Arrived", "Gift USD", "Gift KHR", "Gift note", "Link", "Table", "Ceremonies", "Seen"})
	for _, g := range guests {
		_ = w.Write([]string{safe(g.Name), safe(g.Team), strconv.FormatInt(g.Seats, 10), g.Answer, strconv.FormatInt(g.People, 10), safe(g.Wish), strconv.FormatInt(g.Arrived, 10),
			fmt.Sprintf("%d.%02d", g.GiftUSD/100, g.GiftUSD%100), strconv.FormatInt(g.GiftKHR, 10), safe(g.GiftNote), a.URL + "/i/" + g.Code, number(g.Desk), safe(strings.ReplaceAll(g.Parts, "\n", ", ")), seenText(g.SeenAt)})
	}
	w.Flush()
}

// number [Private]: 0 = "".
func number(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

// seenText [Private]: "2027-01-09 17:00", 0 = "".
func seenText(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04")
}

// newDoor [Route]: POST /events/:id/door
func (a *app) newDoor(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	if _, err := a.events.Exec(c.Request.Context(), "UPDATE {t} SET door = ? WHERE id = ?", newID(), e.ID); err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/guests")
}

// door [Route]: GET /door/:door?q=
func (a *app) door(c *gin.Context) {
	e, err := find(c.Request.Context(), a.events, "WHERE door = ?", c.Param("door"))
	if err != nil {
		a.fail(c, err)
		return
	}
	// The camera of the phone opens /in/CODE, this cookie tells that the phone stands at the door.
	http.SetCookie(c.Writer, &http.Cookie{Name: "door", Value: e.Door, Path: "/in", MaxAge: 3 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.URL, "https://")})
	guests, err := a.guests.Find(c.Request.Context(), "WHERE event_id = ? ORDER BY name, code", e.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	q, arrived := strings.ToLower(strings.TrimSpace(c.Query("q"))), int64(0)
	var found []Guest
	for _, g := range guests {
		arrived += g.Arrived
		if q != "" && strings.Contains(strings.ToLower(g.Name+" "+g.Team), q) && len(found) < 50 {
			found = append(found, g)
		}
	}
	a.show(c, http.StatusOK, "door.html", gin.H{"Title": "Entrance", "V": view(e, "en"), "Q": c.Query("q"), "Found": found, "Arrived": arrived})
}

// walkIn [Route]: POST /door/:door
func (a *app) walkIn(c *gin.Context) {
	ctx := c.Request.Context()
	e, err := find(ctx, a.events, "WHERE door = ?", c.Param("door"))
	g := Guest{Code: newID(), EventID: e.ID, Name: c.PostForm("name"), Team: "At the door", Seats: 50, CreatedAt: time.Now().UnixMilli()}
	if err == nil {
		err = clean("The name", &g.Name, 100)
	}
	if err == nil && g.Name == "" {
		err = badInput("Write a name.")
	}
	if !e.Premium {
		g.Seats = 1
	}
	if err == nil {
		err = a.invite(c, e, []Guest{g})
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/in/"+g.Code)
}

// atDoor [Private]: returns the guest for a helper with the door link or for the host.
func (a *app) atDoor(c *gin.Context) (Guest, Event, bool) {
	g, e, err := a.guest(c.Request.Context(), c.Param("code"))
	if err != nil {
		a.fail(c, err)
		return g, e, false
	}
	if door, _ := c.Cookie("door"); door != e.Door && !a.mayEdit(c, e) {
		// The guest has opened the own code.
		c.Redirect(http.StatusSeeOther, "/i/"+g.Code)
		return g, e, false
	}
	return g, e, true
}

// arrive [Route]: GET /in/:code
func (a *app) arrive(c *gin.Context) {
	if g, e, ok := a.atDoor(c); ok {
		a.show(c, http.StatusOK, "arrive.html", gin.H{"Title": g.Name, "V": view(e, "en"), "G": g})
	}
}

// money [Private]: "50", "1,000.50"; not "50.000" or "50,5", where a point or comma has another meaning.
var money = regexp.MustCompile(`^(\d+|\d{1,3}(,\d{3})+)(\.\d{1,2})?$`)

// amount [Private]: reads money like "1,000.50" with this many cents in one unit.
func amount(text string, unit int64) (int64, error) {
	text = strings.NewReplacer(" ", "", "$", "", "៛", "").Replace(text)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", ""), 64)
	if !money.MatchString(text) || unit == 1 && strings.Contains(text, ".") || err != nil || n > 1e10 {
		return 0, badInput("Write the gift like 50.50 in dollars or 200,000 in riel.")
	}
	return int64(n*float64(unit) + 0.5), nil
}

// saveArrive [Route]: POST /in/:code
func (a *app) saveArrive(c *gin.Context) {
	g, e, ok := a.atDoor(c)
	if !ok {
		return
	}
	people, _ := strconv.ParseInt(c.PostForm("people"), 10, 64)
	seen, _ := strconv.ParseInt(c.PostForm("seen"), 10, 64)
	usd, err := amount(c.PostForm("usd"), 100)
	khr, khrError := amount(c.PostForm("khr"), 1)
	note := c.PostForm("note")
	if err == nil {
		err = khrError
	}
	if err == nil && (people < 0 || people > 50) {
		err = badInput("0 to 50 people.")
	}
	if err == nil {
		err = clean("The note", &note, 200)
	}
	if err == nil {
		// seen guards the row: two phones at the door do not overwrite a gift.
		var n int64
		n, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET arrived = ?, gift_usd = ?, gift_khr = ?, gift_note = ?, arrived_at = ? WHERE code = ? AND arrived_at = ?",
			people, usd, khr, note, max(time.Now().UnixMilli(), g.ArrivedAt+1), g.Code, seen)
		if err == nil && n == 0 {
			err = badInput("Another phone has just saved this guest, open the guest again.")
		}
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/door/"+e.Door)
}
