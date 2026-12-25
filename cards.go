package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	carddesignapi "github.com/SORNISITH/card-design-api"
	carddesignui "github.com/SORNISITH/card-design-ui"
	importapi "github.com/SORNISITH/import-api"
	"github.com/gin-gonic/gin"
)

// startCard [Private]: the card of a new design, every piece can be moved.
var startCard = carddesignapi.Design{Color: "#6e1836", Layers: []carddesignapi.Layer{
	{Kind: "picture", URL: "/cards/art/frame.svg?c=e6b985", W: 100},
	{Kind: "picture", URL: "/cards/art/lotus.svg?c=e6b985", X: 30, Y: 13, W: 40, Motion: "fade"},
	{Kind: "text", Text: "{kind}", X: 10, Y: 29, W: 80, Size: 5, Font: "Text", Color: "#f3dfe5", Motion: "rise"},
	{Kind: "text", Text: "{names}", X: 6, Y: 35, W: 88, Size: 11, Font: "Royal", Color: "#e6b985", Motion: "rise", Delay: 0.3},
	{Kind: "text", Text: "{dear}\n{guest}", X: 10, Y: 56, W: 80, Size: 6, Font: "Royal", Color: "#ffffff", Motion: "rise", Delay: 0.6},
	{Kind: "text", Text: "{date}\n{place}", X: 10, Y: 73, W: 80, Size: 4.4, Font: "Text", Color: "#f3dfe5", Motion: "fade", Delay: 0.9},
}}

// designer [Private]: reports if a user designs cards for customers.
func (a *app) designer(userID string) bool { return a.perms.Can(userID, "invites", "manage") }

// newCards [Private]: creates the card designer and the reader of guest lists.
func (a *app) newCards() {
	a.lists = importapi.New(importapi.Config{MaxRows: maxGuests, Columns: []importapi.Column{
		{Key: "name", Names: []string{"names", "guest", "guest name", "full name", "ឈ្មោះ", "ឈ្មោះភ្ញៀវ", "នាម", "គោត្តនាម និងនាម"}},
		{Key: "group", Names: []string{"team", "side", "ក្រុម", "ខាង"}},
		{Key: "seats", Names: []string{"people", "number of people", "invited", "count", "ចំនួន", "ចំនួននាក់"}},
	}})
	a.cards = carddesignapi.New(carddesignapi.Config{
		Router: a.router, DB: a.db.DB, Dialect: string(a.db.Dialect), Allow: a.allowCard, Start: startCard,
		OnSave: func(ctx context.Context, card carddesignapi.Card) {
			_, err := a.events.Exec(ctx, "UPDATE {t} SET design = 'own', preview = '' WHERE id = ?", card.ID)
			if err != nil {
				slog.Error("invite: show the new card", "error", err)
			}
		},
		UI: carddesignui.New(carddesignui.Config{Title: a.name, Fonts: []string{"Royal", "Text", "system-ui"}, Styles: []string{"/web/fonts.css"}}),
	})
}

// allowCard [Private]: the host edits the own card, a designer also the cards of premium customers.
func (a *app) allowCard(c *gin.Context, id string) (carddesignapi.Access, bool) {
	e, err := find(c.Request.Context(), a.events, "WHERE id = ?", id)
	if err != nil || !a.mayEdit(c, e) {
		return carddesignapi.Access{}, false
	}
	user, _ := a.auth.CurrentUser(c)
	designer, v := a.designer(user.ID), view(e, language(c, e))
	guest := "Aunt Bopha"
	if v.Lang == "km" {
		guest = "អ្នកមីង បុប្ផា"
	}
	return carddesignapi.Access{Designer: designer, Premium: e.Premium, Values: cardValues(v, guest), Back: "/events/" + e.ID + "/guests"}, true
}

// cardValues [Private]: the texts that a card fills in by itself.
func cardValues(v invitation, guest string) map[string]string {
	dear := v.T("Dear")
	if guest == "" {
		dear, guest = v.T("You are invited"), ""
	}
	return map[string]string{"kind": v.Title, "names": v.Names, "hosts": v.Hosts, "intro": v.Intro, "dear": dear, "guest": guest, "date": v.Date, "place": v.Place}
}

// Previewed [Public]: what the browser of the host needs to draw the picture for chats.
func (v invitation) Previewed() map[string]any {
	return map[string]any{"id": v.ID, "kind": v.Title, "names": v.Names, "date": v.Date, "place": v.Place, "cover": v.Cover, "ink": v.Ink, "own": v.Design == "own"}
}

// changeState [Route]: POST /events/:id/state
func (a *app) changeState(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	hide := c.PostForm("do") == "hide"
	query, args := "UPDATE {t} SET hidden = ? WHERE id = ?", []any{hide, e.ID}
	if !hide { // also ends the closing after some days, else it would stay closed
		query, args = "UPDATE {t} SET hidden = ?, close_in = ? WHERE id = ?", []any{false, 0, e.ID}
	}
	if _, err := a.events.Exec(c.Request.Context(), query, args...); err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/guests")
}

// savePreview [Route]: POST /events/:id/preview
func (a *app) savePreview(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	link := c.PostForm("link")
	file, err := a.files.Find(c.Request.Context(), strings.TrimPrefix(link, "/api/files/"))
	if err != nil || file.URL != link || file.Type != "image/jpeg" || !file.Public {
		a.fail(c, badInput("The picture is missing."))
		return
	}
	if _, err := a.events.Exec(c.Request.Context(), "UPDATE {t} SET preview = ? WHERE id = ?", link, e.ID); err != nil {
		a.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// simplePreview [Route]: GET /e/:id/preview.png
func (a *app) simplePreview(c *gin.Context) {
	e, err := find(c.Request.Context(), a.events, "WHERE id = ?", c.Param("id"))
	if err == nil && e.closed() {
		err = errClosed
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	n, _ := strconv.ParseUint(view(e, "en").Ink, 16, 32)
	day := color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
	thread := color.RGBA{uint8((int(day.R) + 3*255) / 4), uint8((int(day.G) + 3*223) / 4), uint8((int(day.B) + 3*158) / 4), 255}
	picture := image.NewPaletted(image.Rect(0, 0, 1200, 630), color.Palette{day, thread})
	abs := func(n int) int { return max(n, -n) }
	for y := range 630 {
		for x := range 1200 {
			// Woven diamonds along the top and the bottom, one big in the middle.
			fromEdge := min(y, 629-y) / 6
			small, big := abs(x/6%20-10)+abs(fromEdge-11), abs(x-600)/12+abs(y-315)/12
			if small < 10 && small%3 != 1 || fromEdge == 24 || big < 11 && big%3 != 1 {
				picture.Pix[y*picture.Stride+x] = 1
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "image/png", out.Bytes())
}

// linkQR [Route]: GET /events/:id/guests/:code/qr.png
func (a *app) linkQR(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	g, err := find(c.Request.Context(), a.guests, "WHERE code = ? AND event_id = ?", c.Param("code"), e.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.sendQR(c, "/i/"+g.Code)
}

// importGuests [Route]: POST /events/:id/import
func (a *app) importGuests(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	name, content, err := readUpload(c)
	var rows []importapi.Row
	if err == nil {
		rows, err = a.lists.Read(name, content)
	}
	var problem importapi.Error
	switch {
	case errors.As(err, &problem):
		err = badInput(problem.Error())
	case err == nil && len(rows) == 0:
		err = badInput("There are no names in the file.")
	}
	var old []Guest
	if err == nil {
		old, err = a.guests.Find(c.Request.Context(), "WHERE event_id = ?", e.ID)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	type found struct{ Name, Group, Seats, Problem string }
	list, good := make([]found, len(rows)), 0
	for i, row := range rows {
		f := found{Name: row.Values["name"], Group: row.Values["group"], Seats: row.Values["seats"]}
		g := Guest{Name: f.Name, Seats: 2}
		switch {
		case row.Double:
			f.Problem = "twice in the file"
		case slices.ContainsFunc(old, func(g Guest) bool { return importapi.Same(g.Name, f.Name) }):
			f.Problem = "already on your list"
		case len([]rune(f.Name)) > 100 || len([]rune(f.Group)) > 100:
			f.Problem = "too long, 100 letters at most"
		case g.setSeats(f.Seats) != nil:
			f.Problem = "people: 1 to 50"
		}
		if f.Problem == "" {
			good++
		}
		f.Seats = strconv.FormatInt(g.Seats, 10)
		list[i] = f
	}
	a.show(c, http.StatusOK, "import.html", gin.H{"Title": "Check the list", "V": view(e, "en"), "Rows": list, "Good": good})
}

// readUpload [Private]: returns the file or the text of a form.
func readUpload(c *gin.Context) (string, []byte, error) {
	file, err := c.FormFile("file")
	if errors.Is(err, http.ErrMissingFile) || err == nil && file.Size == 0 {
		return "", nil, badInput("Choose a file.")
	}
	if err != nil {
		return "", nil, badInput("The file is too big, 2 MB at most.")
	}
	in, err := file.Open()
	if err != nil {
		return "", nil, err
	}
	defer in.Close()
	content, err := io.ReadAll(in)
	return file.Filename, content, err
}

// pickedGuests [Private]: reads the guests that the host has chosen from a file.
func pickedGuests(c *gin.Context, picked []string, event string) ([]Guest, error) {
	names, groups, seats := c.PostFormArray("name"), c.PostFormArray("group"), c.PostFormArray("seats")
	guests := make([]Guest, 0, len(picked))
	for _, text := range picked {
		i, err := strconv.Atoi(text)
		if err != nil || i < 0 || i >= min(len(names), len(groups), len(seats)) {
			return nil, badInput("The list is not complete, choose the file again.")
		}
		g := Guest{Code: newID(), EventID: event, Name: names[i], Team: groups[i], Seats: 2, CreatedAt: time.Now().UnixMilli()}
		if err := errors.Join(clean("The name", &g.Name, 100), clean("The group", &g.Team, 100)); err != nil {
			return nil, badInput(fmt.Sprintf("Guest %d: the name or the group is too long.", i+1))
		}
		if err := g.setSeats(seats[i]); err != nil {
			return nil, err
		}
		if g.Name != "" {
			guests = append(guests, g)
		}
	}
	return guests, nil
}
