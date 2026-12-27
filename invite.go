package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	appkit "github.com/SORNISITH/app-kit"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	dbtable "github.com/SORNISITH/db-table"
	guardapi "github.com/SORNISITH/guard-api"
	inviteengine "github.com/SORNISITH/invite-engine"
	"github.com/gin-gonic/gin"
	"rsc.io/qr"
)

//go:embed web
var webFS embed.FS

var (
	pages = template.Must(template.New("").Funcs(template.FuncMap{
		"small": func(link string) string { return sized(link, 800) },
		"big":   func(link string) string { return sized(link, 1600) },
		"usd":   func(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) },
		"riel":  func(n int64) string { return group(n) + " ៛" },
		"lines": func(text string) []string { return strings.Fields(text) },
		"in":    invitedTo,
		"parts": func(chosen string) string { return strings.ReplaceAll(chosen, "\n", ", ") },
		"day":   func(ms int64) string { return time.UnixMilli(ms).Format("2 January 15:04") },
	}).ParseFS(webFS, "web/*.html"))
	colorText = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	kinds     = []string{"Wedding", "Engagement", "Birthday", "Housewarming", "Event"}
	designs   = []string{"silk", "photo", "line", "party", "own"}
	errGone   = errors.New("not found")
	errClosed = errors.New("closed")
	errOwn    = errors.New("only with an own link")
)

const exampleProgram = "# Morning | ពេលព្រឹក\n07:00 | Groom's procession | ពិធីហែជំនូន\n09:00 | Hair cutting | ពិធីកាត់សក់\n11:00 | Tying the wrists | ពិធីសំពះផ្ទឹម\n# Evening | ពេលល្ងាច\n17:00 | Welcome and dinner | ទទួលភ្ញៀវ និងពិសាភោជនាហារ"

const (
	maxGuests = 2000 // for each event
	maxEvents = 20   // for each account
)

// Event [Public]: one invitation; a new field with a db tag becomes a column.
type Event struct {
	ID         string `db:"id,key,size=40"`
	UserID     string `db:"user_id,size=191,index"`
	Kind       string `db:"kind,size=20"`
	Design     string `db:"design,size=20"`
	Color      string `db:"color,size=7"` // "" = the color of the day
	Names      string `db:"names,size=200"`
	NamesKm    string `db:"names_km,size=200"`
	Hosts      string `db:"hosts,size=500"` // the parents or the family
	HostsKm    string `db:"hosts_km,size=500"`
	Intro      string `db:"intro,size=1000"`
	IntroKm    string `db:"intro_km,size=1000"`
	Day        string `db:"day,size=10"`  // "2027-01-09"
	Clock      string `db:"clock,size=5"` // "17:00"
	Place      string `db:"place,size=500"`
	PlaceKm    string `db:"place_km,size=500"`
	Map        string `db:"map,size=1000"`
	Program    string `db:"program"` // "07:00 | Groom's procession | ពិធីហែជំនូន"
	Cover      string `db:"cover,size=500"`
	Photos     string `db:"photos"` // one link in each line
	Music      string `db:"music,size=500"`
	Gift       string `db:"gift,size=500"` // picture of the KHQR
	Door       string `db:"door,size=40,index"`
	Preview    string `db:"preview,size=500"` // picture for chats, made by the browser of the host
	Premium    bool   `db:"premium"`          // the shop helps with design and guests
	Hidden     bool   `db:"hidden"`           // guests cannot open it, the data stays
	CloseIn    int64  `db:"close_in"`         // days after the event until it is hidden, 0 = never
	EndsAt     int64  `db:"ends_at"`          // a test without an account is deleted then, 0 = never
	DeskSize   int64  `db:"desk_size"`        // chairs at one table, 0 = 10
	RemindedAt int64  `db:"reminded_at"`      // the host got the email about open answers
	CreatedAt  int64  `db:"created_at"`
}

// Guest [Public]: one guest or family with its own link.
type Guest struct {
	Code       string `db:"code,key,size=40"`
	EventID    string `db:"event_id,size=40,index"`
	Name       string `db:"name,size=100"`
	Team       string `db:"team,size=100"` // "Family", "Work"
	Seats      int64  `db:"seats"`
	Answer     string `db:"answer,size=3"` // "" | "yes" | "no"
	People     int64  `db:"people"`
	Wish       string `db:"wish,size=500"`
	Hidden     bool   `db:"hidden"`   // the host has hidden the wish
	Arrived    int64  `db:"arrived"`  // people at the door
	GiftUSD    int64  `db:"gift_usd"` // cents
	GiftKHR    int64  `db:"gift_khr"`
	GiftNote   string `db:"gift_note,size=200"`
	AnsweredAt int64  `db:"answered_at"`
	ArrivedAt  int64  `db:"arrived_at"`
	Closed     bool   `db:"closed"`  // only this link is off
	SentAt     int64  `db:"sent_at"` // the host has sent the link
	SeenAt     int64  `db:"seen_at"` // the guest has opened the envelope
	RemindedAt int64  `db:"reminded_at"`
	Parts      string `db:"parts,size=1000"` // ceremonies, one in each line, "" = all
	Desk       int64  `db:"desk"`            // table, 0 = none
	CreatedAt  int64  `db:"created_at"`
}

// openInvites [Private]: creates the tables and mounts the pages.
func (a *app) openInvites(ctx context.Context) error {
	db, dialect := a.DB.DB, string(a.DB.Dialect)
	a.events = dbtable.Table[Event]{DB: db, Dialect: dialect, Name: "events"}
	a.guests = dbtable.Table[Guest]{DB: db, Dialect: dialect, Name: "guests"}
	if err := errors.Join(a.events.Sync(ctx), a.guests.Sync(ctx)); err != nil {
		return err
	}
	a.newCards()
	r := a.Router
	r.GET("/", func(c *gin.Context) {
		a.show(c, http.StatusOK, "home.html", gin.H{"Title": a.Name, "Try": a.triesPerDay > 0})
	})
	r.GET("/robots.txt", func(c *gin.Context) {
		// Chats must open invitations to show the picture, search engines read "noindex" there.
		c.String(http.StatusOK, "User-agent: *\nDisallow: /events\nDisallow: /studio\n")
	})
	for _, name := range []string{"app.css", "invite.css", "invite.js", "edit.js", "guests.js", "try.js", "fonts.css", "moul.woff2", "battambang.woff2", "marcellus.woff2"} {
		r.GET("/web/"+name, func(c *gin.Context) {
			c.Header("Cache-Control", "no-cache")
			if strings.HasSuffix(name, ".woff2") {
				c.Header("Cache-Control", "public, max-age=2592000")
				c.Header("Access-Control-Allow-Origin", "*") // own code of a card runs in a closed frame
			}
			c.FileFromFS("web/"+name, http.FS(webFS))
		})
	}
	r.GET("/e/:id", a.openInvite)
	r.GET("/e/:id/event.ics", a.calendar)
	r.GET("/e/:id/qr.png", func(c *gin.Context) { a.sendQR(c, "/e/"+c.Param("id")) })
	r.GET("/e/:id/preview.png", a.simplePreview)
	r.GET("/i/:code", a.guestInvite)
	r.POST("/i/:code", guardapi.Limit(20, 20), a.answer)
	r.POST("/i/:code/seen", guardapi.Limit(20, 20), a.seen)
	r.GET("/i/:code/event.ics", a.calendar)
	r.GET("/i/:code/preview.png", a.simplePreview)
	r.GET("/i/:code/qr.png", a.guestQR)
	r.GET("/in/:code", a.arrive)
	r.POST("/in/:code", a.saveArrive)
	r.GET("/door/:door", guardapi.Limit(60, 60), a.door)
	r.POST("/door/:door", a.walkIn)
	host := r.Group("/events", a.host)
	host.GET("", a.myEvents)
	host.GET("/:id", a.editEvent)
	host.POST("/:id", a.saveEvent)
	host.POST("/:id/delete", a.removeEvent)
	host.POST("/:id/state", a.changeState)
	host.POST("/:id/preview", a.savePreview)
	host.POST("/:id/import", a.importGuests)
	host.POST("/:id/door", a.newDoor)
	host.POST("/:id/premium", a.buyPremium)
	host.GET("/:id/tables", a.tables)
	host.POST("/:id/tables", a.saveTables)
	host.GET("/:id/card", a.card)
	host.GET("/:id/guests", a.guestList)
	host.POST("/:id/guests", a.addGuests)
	host.POST("/:id/guests/:code", a.changeGuest)
	host.GET("/:id/guests/:code/qr.png", a.linkQR)
	host.GET("/:id/guests.csv", a.exportGuests)
	return errors.Join(a.lists.Init(), a.cards.Init(), a.openStudio())
}

// group [Private]: 1200000 -> "1,200,000".
func group(n int64) string {
	text := strconv.FormatInt(n, 10)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

// sized [Private]: returns the link of a smaller image from file-api.
func sized(link string, width int) string {
	if strings.HasPrefix(link, "/api/files/") && !strings.Contains(link, "?") {
		return link + "?w=" + strconv.Itoa(width)
	}
	return link
}

// newID [Private]: returns a secret that nobody can guess.
func newID() string { return strings.ToLower(rand.Text()) }

// badInput [Private]: a message for the user.
type badInput string

// Error [Public]: returns the message.
func (e badInput) Error() string { return string(e) }

// clean [Private]: removes letters that databases refuse and checks the length.
func clean(name string, text *string, most int) error {
	*text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.ToValidUTF8(*text, ""), "\x00", ""), "\r\n", "\n"))
	if len([]rune(*text)) > most {
		return badInput(fmt.Sprintf("%s is too long, %d letters at most.", name, most))
	}
	return nil
}

// find [Private]: returns the first row of a table.
func find[T any](ctx context.Context, t dbtable.Table[T], where string, args ...any) (T, error) {
	rows, err := t.Find(ctx, where, args...)
	if err == nil && len(rows) == 0 {
		err = errGone
	}
	if err != nil {
		var none T
		return none, err
	}
	return rows[0], nil
}

// show [Private]: writes a page with the values that every page needs.
func (a *app) show(c *gin.Context, status int, name string, view gin.H) {
	_, signedIn := a.Auth.CurrentUser(c)
	view["App"], view["URL"], view["SignedIn"], view["Trying"] = a.Name, a.URL, signedIn, !signedIn && tryOwner(c) != ""
	if user, ok := a.Auth.CurrentUser(c); ok {
		view["Shop"], view["Studio"], view["Payments"] = a.Perms.Can(user.ID, "print", "manage"), a.designer(user.ID), a.khqr != nil
	}
	var page strings.Builder
	if err := pages.ExecuteTemplate(&page, name, view); err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Robots-Tag", "noindex")
	c.Header("Referrer-Policy", "same-origin") // the link of a guest is secret
	c.Data(status, "text/html; charset=utf-8", []byte(page.String()))
}

// fail [Private]: answers with an error page.
func (a *app) fail(c *gin.Context, err error) {
	var bad badInput
	switch {
	case errors.Is(err, errGone):
		a.show(c, http.StatusNotFound, "message.html", gin.H{"Title": "Not found", "Text": "Check the link, or ask the person who sent it."})
	case errors.Is(err, errClosed):
		a.show(c, http.StatusGone, "message.html", gin.H{"Title": "This invitation is closed", "Text": "ធៀបនេះត្រូវបានបិទ។ Ask the person who sent it."})
	case errors.Is(err, errOwn):
		a.show(c, http.StatusForbidden, "message.html", gin.H{"Title": "This invitation is personal", "Text": "Every guest has an own link. Ask the person who invites you for yours."})
	case errors.As(err, &bad):
		a.show(c, http.StatusBadRequest, "message.html", gin.H{"Title": "Not saved", "Text": bad.Error() + " Go back, your text is still there."})
	default:
		slog.Error("invite", "path", c.FullPath(), "error", err)
		c.String(http.StatusInternalServerError, "Something went wrong, try again.")
	}
}

// line [Private]: one line of the program.
type line struct{ Time, Text, Note string }

// invitation [Private]: an event in one language.
type invitation struct {
	Event
	Lang     string
	Title    string // "Wedding"
	Names    string
	Hosts    string
	Intro    string
	Place    string
	Date     string
	Left     string // "12 days to go"
	Program  []line // without Time = a heading
	Both     bool   // has texts in both languages
	Shade    template.CSS
	Ink      string // "6e1836", for the drawings
	HasDate  bool
	MapLink  template.URL
	PhotoSet []string
}

// T [Public]: a fixed text in the language of the invitation.
func (v invitation) T(text string) string {
	if v.Lang == "km" && texts[text] != "" {
		return texts[text]
	}
	return text
}

// view [Private]: prepares an event for the page, lang "km" or "en".
func view(e Event, lang string) invitation {
	pick := func(en, km string) string {
		if lang == "km" && km != "" || en == "" {
			return km
		}
		return en
	}
	v := invitation{Event: e, Lang: lang, Both: e.Names != "" && e.NamesKm != "", Names: pick(e.Names, e.NamesKm), Hosts: pick(e.Hosts, e.HostsKm), Intro: pick(e.Intro, e.IntroKm), Place: pick(e.Place, e.PlaceKm), MapLink: template.URL(e.Map), PhotoSet: strings.Fields(e.Photos)}
	v.Title = v.T(e.Kind)
	color := e.Color
	if day, err := time.Parse(time.DateOnly, e.Day); err == nil {
		v.HasDate = true
		if color == "" {
			color = dayColors[day.Weekday()]
		}
		v.Date = dateText(day, lang) + ", " + e.Clock
		if e.Clock == "" {
			v.Date = dateText(day, lang)
		}
		now := time.Now()
		switch left := int(day.Sub(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24); {
		case left == 0:
			v.Left = v.T("today")
		case left == 1:
			v.Left = v.T("tomorrow")
		case left > 1:
			v.Left = strconv.Itoa(left) + " " + v.T("days to go")
		}
	}
	if color == "" {
		color = dayColors[0]
	}
	if lang == "km" {
		v.Date, v.Left = khmerDigits(v.Date), khmerDigits(v.Left)
	}
	v.Ink = color[1:]
	v.Shade = template.CSS("--day:" + color) // only #rrggbb is ever saved
	for text := range strings.SplitSeq(e.Program, "\n") {
		parts := strings.Split(text, "|")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		switch {
		case parts[0] == "" && len(parts) == 1:
		case strings.HasPrefix(parts[0], "#"):
			parts = append(parts, "", "", "")
			note := parts[2]
			if day, err := time.Parse(time.DateOnly, parts[3]); err == nil {
				when := dateText(day, lang)
				if lang == "km" {
					when = khmerDigits(when)
				}
				note = strings.Trim(when+", "+note, ", ")
			}
			v.Program = append(v.Program, line{Text: pick(strings.TrimSpace(parts[0][1:]), parts[1]), Note: note})
		default:
			parts = append(parts, "", "")
			v.Program = append(v.Program, line{Time: parts[0], Text: pick(parts[1], parts[2])})
		}
	}
	return v
}

// dateText [Private]: "Saturday 9 January 2027".
func dateText(day time.Time, lang string) string {
	if lang == "km" {
		return fmt.Sprintf("ថ្ងៃ%s ទី%d ខែ%s ឆ្នាំ%d", khmerDays[day.Weekday()], day.Day(), khmerMonths[day.Month()-1], day.Year())
	}
	return day.Format("Monday 2 January 2006")
}

// khmerDigits [Private]: "17:00" -> "១៧:០០".
func khmerDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r - '0' + '០'
		}
		return r
	}, text)
}

// language [Private]: Khmer first when the invitation has it.
func language(c *gin.Context, e Event) string {
	if lang := c.Query("lang"); lang == "km" || lang == "en" {
		return lang
	}
	if e.NamesKm != "" {
		return "km"
	}
	return "en"
}

// openInvite [Route]: GET /e/:id
func (a *app) openInvite(c *gin.Context) {
	e, err := find(c.Request.Context(), a.events, "WHERE id = ?", c.Param("id"))
	if err == nil && !a.mayEdit(c, e) {
		err = e.public()
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	a.showInvite(c, e, Guest{}, gin.H{"Path": "/e/" + e.ID, "Closed": e.closed()})
}

// public [Private]: reports why the link without a name is not open for everybody.
func (e Event) public() error {
	if e.closed() {
		return errClosed
	}
	if !e.Premium { // one link for all people would go around the limit
		return errOwn
	}
	return nil
}

// closed [Private]: reports if guests cannot open the invitation any more.
func (e Event) closed() bool {
	day, err := time.ParseInLocation(time.DateOnly, e.Day, time.Local)
	return e.Hidden || e.EndsAt > 0 && time.Now().UnixMilli() > e.EndsAt || e.CloseIn > 0 && err == nil && time.Now().After(day.AddDate(0, 0, int(e.CloseIn)+1))
}

// showInvite [Private]: shows the invitation in its design.
func (a *app) showInvite(c *gin.Context, e Event, g Guest, page gin.H) {
	e = e.only(g.Parts)
	v := view(e, language(c, e))
	if e.Design == "own" {
		card, err := a.cards.Show(c.Request.Context(), e.ID, cardValues(v, g.Name))
		if err != nil {
			a.fail(c, err)
			return
		}
		page["Card"] = card
	}
	page["V"] = v
	a.show(c, http.StatusOK, "invite.html", page)
}

// guest [Private]: returns the guest of a link and the event.
func (a *app) guest(ctx context.Context, code string) (Guest, Event, error) {
	g, err := find(ctx, a.guests, "WHERE code = ?", code)
	if err != nil {
		return g, Event{}, err
	}
	e, err := find(ctx, a.events, "WHERE id = ?", g.EventID)
	return g, e, err
}

// guestInvite [Route]: GET /i/:code
func (a *app) guestInvite(c *gin.Context) {
	g, e, err := a.guest(c.Request.Context(), c.Param("code"))
	closed := g.Closed || e.closed()
	if err == nil && closed && !a.mayEdit(c, e) {
		err = errClosed
	}
	var wishes []Guest
	if err == nil {
		wishes, err = a.guests.Find(c.Request.Context(), "WHERE event_id = ? AND wish <> '' AND hidden = ? ORDER BY answered_at DESC, code LIMIT 60", e.ID, false)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	if g.Answer != "yes" {
		g.People = g.Seats // chosen at the start
	}
	seats := make([]int64, g.Seats)
	for i := range seats {
		seats[i] = int64(i + 1)
	}
	a.showInvite(c, e, g, gin.H{"G": g, "Seats": seats, "Wishes": wishes, "Path": "/i/" + g.Code, "Closed": closed})
}

// answer [Route]: POST /i/:code
func (a *app) answer(c *gin.Context) {
	g, e, err := a.guest(c.Request.Context(), c.Param("code"))
	if err == nil && (g.Closed || e.closed()) {
		err = errClosed
	}
	wish, yes := c.PostForm("wish"), c.PostForm("answer")
	if err == nil {
		err = clean("The wish", &wish, 500)
	}
	if err == nil && yes != "yes" && yes != "no" {
		err = badInput("Choose yes or no.")
	}
	people, _ := strconv.ParseInt(c.PostForm("people"), 10, 64)
	if people = min(max(people, 1), g.Seats); yes == "no" {
		people = 0
	}
	now, seen := time.Now().UnixMilli(), g.SeenAt
	if seen == 0 {
		seen = now
	}
	if err == nil {
		// A changed wish is visible again only when the host has not hidden the old one.
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET answer = ?, people = ?, wish = ?, answered_at = ?, seen_at = ? WHERE code = ?", yes, people, wish, now, seen, g.Code)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	back := "/i/" + g.Code
	if lang := c.Query("lang"); lang == "en" || lang == "km" {
		back += "?lang=" + lang
	}
	c.Redirect(http.StatusSeeOther, back+"#answer")
}

// seen [Route]: POST /i/:code/seen
func (a *app) seen(c *gin.Context) {
	g, e, err := a.guest(c.Request.Context(), c.Param("code"))
	if err == nil && (g.Closed || e.closed()) {
		err = errClosed
	}
	if err == nil && !a.mayEdit(c, e) { // the host only looks at it
		_, err = a.guests.Exec(c.Request.Context(), "UPDATE {t} SET seen_at = ? WHERE code = ? AND seen_at = ?", time.Now().UnixMilli(), g.Code, 0)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// linked [Private]: returns the event of /i/:code as this guest sees it, or of /e/:id.
func (a *app) linked(c *gin.Context) (Event, error) {
	if code := c.Param("code"); code != "" {
		g, e, err := a.guest(c.Request.Context(), code)
		if err == nil && (g.Closed || e.closed()) {
			err = errClosed
		}
		return e.only(g.Parts), err
	}
	e, err := find(c.Request.Context(), a.events, "WHERE id = ?", c.Param("id"))
	if err == nil && !a.mayEdit(c, e) {
		err = e.public()
	}
	return e, err
}

// guestQR [Route]: GET /i/:code/qr.png
func (a *app) guestQR(c *gin.Context) {
	g, _, err := a.guest(c.Request.Context(), c.Param("code"))
	if err != nil {
		a.fail(c, err)
		return
	}
	a.sendQR(c, "/in/"+g.Code)
}

// sendQR [Private]: sends a QR picture with a link of the app.
func (a *app) sendQR(c *gin.Context, path string) {
	code, err := qr.Encode(a.URL+path, qr.M)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.Data(http.StatusOK, "image/png", code.PNG())
}

// calendar [Route]: GET /e/:id/event.ics, GET /i/:code/event.ics
func (a *app) calendar(c *gin.Context) {
	e, err := a.linked(c)
	day, dateErr := time.Parse(time.DateOnly, e.Day)
	if err == nil && dateErr != nil {
		err = errGone
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	v := view(e, language(c, e))
	safe := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`, "\r", "")
	when := "DTSTART;VALUE=DATE:" + day.Format("20060102")
	if clock, err := time.Parse("15:04", e.Clock); err == nil {
		// Without a zone it is the time at the place of the phone.
		when = "DTSTART:" + day.Format("20060102") + "T" + clock.Format("150405")
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//invite-app//EN", "BEGIN:VEVENT", "UID:" + c.Param("id") + c.Param("code") + "@invite-app", "DTSTAMP:" + time.Now().UTC().Format("20060102T150405Z"), when,
		"SUMMARY:" + safe.Replace(v.Title+": "+v.Names), "LOCATION:" + safe.Replace(v.Place), "URL:" + a.URL + strings.TrimSuffix(c.Request.URL.Path, "/event.ics"), "END:VEVENT", "END:VCALENDAR", ""}
	c.Header("Content-Disposition", `attachment; filename="event.ics"`)
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(strings.Join(lines, "\r\n")))
}

// mayEdit [Private]: reports if the visitor is the host, or a designer and the event is premium.
func (a *app) mayEdit(c *gin.Context, e Event) bool {
	id, signedIn := a.visitor(c)
	return id != "" && id == e.UserID || signedIn && e.Premium && a.designer(id)
}

// mine [Private]: returns an event that the visitor may edit, or answers 404.
func (a *app) mine(c *gin.Context) (Event, bool) {
	e, err := find(c.Request.Context(), a.events, "WHERE id = ?", c.Param("id"))
	if err == nil && !a.mayEdit(c, e) {
		err = errGone
	}
	if err != nil {
		a.fail(c, err)
		return e, false
	}
	return e, true
}

// myEvents [Route]: GET /events
func (a *app) myEvents(c *gin.Context) {
	id, signedIn := a.visitor(c)
	var err error
	if signedIn {
		err = a.keepTry(c, id)
	}
	events, findError := a.events.Find(c.Request.Context(), "WHERE user_id = ? ORDER BY day DESC, id", id)
	err = errors.Join(err, findError)
	if err != nil {
		a.fail(c, err)
		return
	}
	views := make([]invitation, len(events))
	for i, e := range events {
		views[i] = view(e, "en")
	}
	a.show(c, http.StatusOK, "events.html", gin.H{"Title": "My invitations", "Events": views, "Free": freePeople})
}

// editEvent [Route]: GET /events/:id
func (a *app) editEvent(c *gin.Context) {
	if c.Param("id") == "new" {
		a.form(c, http.StatusOK, Event{Kind: "Wedding", Design: "silk", Clock: "17:00", Intro: "We would be happy to celebrate this day with you.", IntroKm: "យើងខ្ញុំមានកិត្តិយសសូមគោរពអញ្ជើញចូលរួមជាអធិបតី និងជាភ្ញៀវកិត្តិយស។",
			Program: exampleProgram}, "")
		return
	}
	if e, ok := a.mine(c); ok {
		a.form(c, http.StatusOK, e, "")
	}
}

// form [Private]: shows the form with an event.
func (a *app) form(c *gin.Context, status int, e Event, problem string) {
	title := "New invitation"
	if e.ID != "" {
		title = "Edit the invitation"
	}
	a.show(c, status, "edit.html", gin.H{"Title": title, "E": e, "Kinds": kinds, "Designs": designs, "Error": problem})
}

// checkEvent [Private]: cleans and checks the texts of an event.
func checkEvent(e *Event) error {
	for _, field := range []struct {
		name string
		text *string
		most int
	}{{"The names", &e.Names, 200}, {"The Khmer names", &e.NamesKm, 200}, {"The family", &e.Hosts, 500}, {"The Khmer family", &e.HostsKm, 500}, {"The text", &e.Intro, 1000}, {"The Khmer text", &e.IntroKm, 1000},
		{"The place", &e.Place, 500}, {"The Khmer place", &e.PlaceKm, 500}, {"The map link", &e.Map, 1000}, {"The program", &e.Program, 5000}, {"The photos", &e.Photos, 5000}, {"The cover", &e.Cover, 500}, {"The music", &e.Music, 500}, {"The gift code", &e.Gift, 500}} {
		if err := clean(field.name, field.text, field.most); err != nil {
			return err
		}
	}
	if e.Names == "" && e.NamesKm == "" {
		return badInput("Write the names.")
	}
	if day, err := time.Parse(time.DateOnly, e.Day); err != nil || day.Year() < 2000 || day.Year() > 2200 {
		return badInput("Choose the day.")
	}
	if _, err := time.Parse("15:04", e.Clock); e.Clock != "" && err != nil {
		return badInput("Write the time like 17:00.")
	}
	if e.Color != "" && !colorText.MatchString(e.Color) {
		return badInput("Choose a color.")
	}
	if !slices.Contains(kinds, e.Kind) || !slices.Contains(designs, e.Design) {
		return badInput("Choose the kind and the design.")
	}
	if link, err := url.Parse(e.Map); e.Map != "" && (err != nil || link.Scheme != "https" || link.Host == "") {
		return badInput("The map link starts with https://")
	}
	// Only uploaded files: a picture from another website could follow the guests.
	for _, link := range append(strings.Fields(e.Photos), e.Cover, e.Music, e.Gift) {
		if link != "" && !strings.HasPrefix(link, "/api/files/") {
			return badInput("Upload pictures and music with the buttons.")
		}
	}
	return checkParts(e.Program)
}

// saveEvent [Route]: POST /events/:id
func (a *app) saveEvent(c *gin.Context) {
	ctx, e := c.Request.Context(), Event{}
	if c.Param("id") != "new" {
		var ok bool
		if e, ok = a.mine(c); !ok {
			return
		}
	}
	old := e
	for name, field := range map[string]*string{"kind": &e.Kind, "design": &e.Design, "names": &e.Names, "names_km": &e.NamesKm, "hosts": &e.Hosts, "hosts_km": &e.HostsKm, "intro": &e.Intro, "intro_km": &e.IntroKm, "day": &e.Day, "clock": &e.Clock,
		"place": &e.Place, "place_km": &e.PlaceKm, "map": &e.Map, "program": &e.Program, "cover": &e.Cover, "photos": &e.Photos, "music": &e.Music, "gift": &e.Gift} {
		*field = c.PostForm(name)
	}
	e.CloseIn, _ = strconv.ParseInt(c.PostForm("close_in"), 10, 64)
	e.CloseIn = min(max(e.CloseIn, 0), 3650)
	if e.Color = ""; c.PostForm("own_color") == "yes" {
		e.Color = c.PostForm("color")
	}
	user, _ := a.Auth.CurrentUser(c)
	if e.ID == "" {
		e.Premium = a.designer(user.ID)
	}
	err := checkEvent(&e)
	if err == nil {
		err = limitFree(&e)
	}
	var moved []Guest
	if err == nil && e.ID != "" {
		moved, err = a.movedGuests(ctx, old, e)
	}
	var bad badInput
	if errors.As(err, &bad) {
		a.form(c, http.StatusBadRequest, e, bad.Error())
		return
	}
	if e.ID == "" {
		var mine []Event
		if mine, err = a.events.Find(ctx, "WHERE user_id = ?", user.ID); err == nil && len(mine) >= maxEvents {
			a.form(c, http.StatusBadRequest, e, fmt.Sprintf("%d invitations at most, delete an old one.", maxEvents))
			return
		}
		e.ID, e.UserID, e.Door, e.CreatedAt = newID(), user.ID, newID(), time.Now().UnixMilli()
		if err == nil {
			err = a.events.Insert(ctx, e)
		}
	} else {
		err = dbtable.Tx(ctx, a.DB.DB, func(tx *sql.Tx) error {
			for _, g := range moved {
				if _, err := a.guests.In(tx).Exec(ctx, "UPDATE {t} SET parts = ? WHERE code = ?", g.Parts, g.Code); err != nil {
					return err
				}
			}
			_, err := a.events.In(tx).Exec(ctx, `UPDATE {t} SET kind = ?, design = ?, color = ?, names = ?, names_km = ?, hosts = ?, hosts_km = ?, intro = ?, intro_km = ?, day = ?, clock = ?, place = ?, place_km = ?,
			map = ?, program = ?, cover = ?, photos = ?, music = ?, gift = ?, close_in = ?, reminded_at = 0, preview = '' WHERE id = ?`, e.Kind, e.Design, e.Color, e.Names, e.NamesKm, e.Hosts, e.HostsKm, e.Intro, e.IntroKm, e.Day, e.Clock, e.Place, e.PlaceKm,
				e.Map, e.Program, e.Cover, e.Photos, e.Music, e.Gift, e.CloseIn, e.ID)
			return err
		})
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	a.dropFiles(ctx, e.UserID, old)
	if e.Design == "own" && old.Design != "own" {
		c.Redirect(http.StatusSeeOther, "/cards/"+e.ID)
		return
	}
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/guests")
}

// movedGuests [Private]: returns the guests whose ceremony has a new name; one that guests need cannot go away.
func (a *app) movedGuests(ctx context.Context, old, now Event) ([]Guest, error) {
	guests, err := a.guests.Find(ctx, "WHERE event_id = ? AND parts <> ''", old.ID)
	var moved []Guest
	for _, g := range guests {
		parts, ok := inviteengine.MoveParts(g.Parts, old.Parts(), now.Parts())
		if !ok {
			return nil, badInput(fmt.Sprintf("%s is invited only to: %s. Keep this ceremony in the program, or change the guest first.", g.Name, strings.ReplaceAll(g.Parts, "\n", ", ")))
		}
		if parts != g.Parts {
			g.Parts = parts
			moved = append(moved, g)
		}
	}
	return moved, err
}

// deleteEvent [Private]: deletes an event with its guests.
func (a *app) deleteEvent(ctx context.Context, id string) error {
	if _, err := a.guests.Exec(ctx, "DELETE FROM {t} WHERE event_id = ?", id); err != nil {
		return err
	}
	if err := a.cards.Delete(ctx, id); err != nil {
		return err
	}
	_, err := a.events.Exec(ctx, "DELETE FROM {t} WHERE id = ?", id)
	return err
}

// links [Private]: returns the uploads of an event.
func (e Event) links() []string {
	return append(strings.Fields(e.Photos), e.Cover, e.Music, e.Gift, e.Preview)
}

// dropFiles [Private]: deletes uploads that no event, card or part needs: those of the old event, and others after a day.
func (a *app) dropFiles(ctx context.Context, userID string, old Event) {
	ctx = context.WithoutCancel(ctx)
	owners := []string{userID}
	if old.Premium { // the shop has uploaded some of them
		for _, link := range old.links() {
			id, _, _ := strings.Cut(strings.TrimPrefix(link, "/api/files/"), "?")
			if file, err := a.files.Find(ctx, id); err == nil && !slices.Contains(owners, file.OwnerID) {
				owners = append(owners, file.OwnerID)
			}
		}
	}
	for _, owner := range owners {
		if err := a.dropFilesOf(ctx, owner, old.links()); err != nil {
			slog.Error("invite: delete old files", "error", err)
		}
	}
}

// dropFilesOf [Private]: deletes the uploads of one user that nobody needs.
func (a *app) dropFilesOf(ctx context.Context, userID string, old []string) error {
	events, err := a.events.Find(ctx, "WHERE user_id = ? OR premium = ?", userID, true)
	files, listError := a.files.List(ctx, userID)
	if err = errors.Join(err, listError); err != nil {
		return err
	}
	var used []string
	for _, e := range events {
		used = append(used, e.links()...)
	}
	for _, f := range files {
		is := func(link string) bool { return strings.HasPrefix(link, f.URL) }
		// A new upload can belong to a form that is still open.
		if slices.ContainsFunc(used, is) || !slices.ContainsFunc(old, is) && time.Since(f.CreatedAt) < 24*time.Hour {
			continue
		}
		inCard, useError := a.cards.Uses(ctx, f.URL)
		if err = errors.Join(err, useError); useError == nil && !inCard {
			err = errors.Join(err, a.files.Delete(ctx, f.ID))
		}
	}
	return err
}

// removeEvent [Route]: POST /events/:id/delete
func (a *app) removeEvent(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	if err := a.deleteEvent(c.Request.Context(), e.ID); err != nil {
		a.fail(c, err)
		return
	}
	a.dropFiles(c.Request.Context(), e.UserID, e)
	c.Redirect(http.StatusSeeOther, "/events")
}

// card [Route]: GET /events/:id/card
func (a *app) card(c *gin.Context) {
	if e, ok := a.mine(c); ok {
		a.show(c, http.StatusOK, "card.html", gin.H{"V": view(e, language(c, e)), "Path": "/events/" + e.ID + "/card"})
	}
}

// Seed [Public]: adds an example invitation for the first admin.
func (a *app) Seed(ctx context.Context) error {
	admins := appkit.EnvList("ADMIN_EMAILS")
	if len(admins) == 0 {
		return errors.New("ADMIN_EMAILS is empty")
	}
	user, err := a.Auth.Database.FindUserByEmail(ctx, strings.ToLower(admins[0]))
	if err != nil {
		return err
	}
	if old, err := a.events.Find(ctx, "WHERE user_id = ?", user.ID); err != nil || len(old) > 0 {
		fmt.Println("there is an invitation already, nothing added")
		return err
	}
	e := Event{ID: newID(), UserID: user.ID, Premium: true, Door: newID(), Kind: "Wedding", Design: "silk", Names: "Dara & Sophea", NamesKm: "តារា និង សុភា", Hosts: "Mr. Sok Vannak and Mrs. Chan Mony\nMr. Lim Heng and Mrs. Keo Srey", HostsKm: "លោក សុខ វណ្ណៈ និងលោកស្រី ចាន់ មុន្នី\nលោក លឹម ហេង និងលោកស្រី កែវ ស្រី",
		Intro: "We would be happy to celebrate this day with you.", IntroKm: "យើងខ្ញុំមានកិត្តិយសសូមគោរពអញ្ជើញចូលរួមជាអធិបតី និងជាភ្ញៀវកិត្តិយស។", Day: nextSaturday(time.Now().AddDate(0, 1, 0)).Format(time.DateOnly), Clock: "17:00",
		Place: "Garden Hall, Phnom Penh", PlaceKm: "សាលសួនច្បារ រាជធានីភ្នំពេញ", Map: "https://maps.google.com/?q=11.5564,104.9282",
		Program: exampleProgram, CreatedAt: time.Now().UnixMilli()}
	if err := a.events.Insert(ctx, e); err != nil {
		return err
	}
	guests, err := parseGuests("Aunt Bopha, Family, 4\nVisal, Work, 2\nលោកគ្រូ សុវណ្ណ, School, 2", e)
	for _, g := range guests {
		err = errors.Join(err, a.guests.Insert(ctx, g))
	}
	fmt.Println("example added: " + a.URL + "/i/" + guests[0].Code)
	return err
}

// nextSaturday [Private]: returns the first Saturday from a day on.
func nextSaturday(day time.Time) time.Time {
	return day.AddDate(0, 0, int(time.Saturday-day.Weekday()))
}
