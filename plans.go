package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	appkit "github.com/SORNISITH/app-kit"
	"log/slog"
	"math/bits"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	dbtable "github.com/SORNISITH/db-table"
	guardapi "github.com/SORNISITH/guard-api"
	khqrapi "github.com/SORNISITH/khqr-api"
	mailapi "github.com/SORNISITH/mail-api"
	"github.com/gin-gonic/gin"
)

const (
	freePeople    = 5              // all normal invitations of one account together
	tryPeople     = 1              // a test without an account
	tryTime       = 24 * time.Hour // then the test is deleted
	triesPerIP    = 3              // tests of one network in a day
	peoplePerIP   = 60             // free guests of one network in a day, phones share networks
	workBits      = 17             // some seconds of work for an old phone
	workTime      = 30 * time.Minute
	remindHostDay = 7 // days before the event
)

// Count [Public]: how often something was done until a time.
type Count struct {
	Key    string `db:"id,key,size=80"`
	N      int64  `db:"n"`
	EndsAt int64  `db:"ends_at"`
}

// openPlans [Private]: creates the counters, the test page and the payment for premium.
func (a *app) openPlans(ctx context.Context) error {
	a.counts = dbtable.Table[Count]{DB: a.DB.DB, Dialect: string(a.DB.Dialect), Name: "counts"}
	if err := a.counts.Sync(ctx); err != nil {
		return err
	}
	var err error
	if a.triesPerDay, err = strconv.ParseInt(appkit.EnvOr("TRY_PER_DAY", "200"), 10, 64); err != nil {
		return fmt.Errorf("TRY_PER_DAY: %w", err)
	}
	if a.triesPerDay > 0 {
		a.Router.GET("/try", a.tryPage)
		a.Router.POST("/try", guardapi.Limit(10, 10), a.startTry)
	}
	a.Jobs.Every("invite clean and remind", time.Hour, a.hourly)
	return a.openPayments()
}

// openPayments [Private]: premium for money, off without KHQR_ACCOUNT and KHQR_QR.
func (a *app) openPayments() error {
	config, price := khqrapi.ConfigFromEnv(), os.Getenv("PREMIUM_PRICE")
	if config.Account == "" && config.QR == "" {
		return nil
	}
	var err error
	if a.price, err = amount(price, 100); err != nil || a.price == 0 {
		return errors.New("PREMIUM_PRICE is required with KHQR, like 19.90 (US dollars)")
	}
	config.Router, config.DB, config.Dialect, config.Admin = a.Router, a.DB.DB, string(a.DB.Dialect), a.Perms.Require("payments", "manage")
	config.OnPaid = a.premiumPaid
	config.OnClaim = func(_ context.Context, p khqrapi.Payment) {
		slog.Error("a customer says that premium is paid, check it on /khqr/admin", "title", p.Title)
	}
	a.khqr = khqrapi.New(config)
	if err := a.khqr.Init(); err != nil {
		return err
	}
	a.Jobs.Every("khqr", 10*time.Minute, a.khqr.Run)
	return nil
}

// premiumPaid [Private]: makes an invitation premium after the payment, can run twice.
func (a *app) premiumPaid(ctx context.Context, p khqrapi.Payment) error {
	id, ok := strings.CutPrefix(p.Ref, "premium:")
	if !ok {
		return nil
	}
	if _, err := find(ctx, a.events, "WHERE id = ?", id); errors.Is(err, errGone) {
		slog.Error("premium is paid for a deleted invitation, send the money back", "payment", p.ID)
		return nil
	} else if err != nil {
		return err
	}
	_, err := a.events.Exec(ctx, "UPDATE {t} SET premium = ? WHERE id = ?", true, id)
	return err
}

// buyPremium [Route]: POST /events/:id/premium
func (a *app) buyPremium(c *gin.Context) {
	e, ok := a.mine(c)
	if !ok {
		return
	}
	back := "/events/" + e.ID + "/guests"
	if _, signedIn := a.Auth.CurrentUser(c); !signedIn {
		c.Redirect(http.StatusSeeOther, "/register")
		return
	}
	if e.Premium || a.khqr == nil {
		c.Redirect(http.StatusSeeOther, back)
		return
	}
	link, err := a.khqr.Pay(c.Request.Context(), khqrapi.Order{Ref: "premium:" + e.ID, Title: "Premium: " + view(e, "en").Names, Amount: a.price, Back: back})
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, link)
}

// visitor [Private]: returns the account, or the secret owner of a test without an account.
func (a *app) visitor(c *gin.Context) (id string, signedIn bool) {
	if user, ok := a.Auth.CurrentUser(c); ok {
		return user.ID, true
	}
	return tryOwner(c), false
}

// tryOwner [Private]: returns the owner of the test in this browser, "" = none.
func tryOwner(c *gin.Context) string {
	secret, err := c.Cookie("try")
	if err != nil || len(secret) != len(newID()) {
		return ""
	}
	sum := sha256.Sum256([]byte(secret))
	return "try:" + hex.EncodeToString(sum[:20])
}

// host [Private]: lets accounts in, and tests without an account to everything but new invitations.
func (a *app) host(c *gin.Context) {
	if id, signedIn := a.visitor(c); !signedIn && (id == "" || c.Param("id") == "new") {
		a.Auth.RequireAuth()(c)
	}
}

// setTry [Private]: saves or removes the cookie of a test.
func (a *app) setTry(c *gin.Context, secret string, life time.Duration) {
	http.SetCookie(c.Writer, &http.Cookie{Name: "try", Value: secret, Path: "/", MaxAge: int(life.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.URL, "https://")})
}

// locked [Private]: runs fn with an app inside of a transaction, one at a time on all servers.
func (a *app) locked(ctx context.Context, fn func(a *app) error) error {
	return dbtable.Locked(ctx, a.DB.DB, string(a.DB.Dialect), "invite limits", func(tx dbtable.Conn) error {
		in := *a
		in.events, in.guests, in.counts = a.events.In(tx), a.guests.In(tx), a.counts.In(tx)
		return fn(&in)
	})
}

// take [Private]: counts n more for a key, false when it would be over the limit.
// Only inside of a.locked.
func (a *app) take(ctx context.Context, key string, n, limit int64, life time.Duration) (bool, error) {
	now := time.Now()
	old, err := find(ctx, a.counts, "WHERE id = ?", key)
	if errors.Is(err, errGone) {
		if n > limit {
			return false, nil
		}
		return true, a.counts.Insert(ctx, Count{key, n, now.Add(life).UnixMilli()})
	}
	if err != nil {
		return false, err
	}
	if old.EndsAt <= now.UnixMilli() {
		old.N, old.EndsAt = 0, now.Add(life).UnixMilli()
	}
	if old.N+n > limit {
		return false, nil
	}
	_, err = a.counts.Exec(ctx, "UPDATE {t} SET n = ?, ends_at = ? WHERE id = ?", old.N+n, old.EndsAt, key)
	return err == nil, err
}

// sign [Private]: returns a short signature that only this app can make.
func (a *app) sign(text string) string {
	mac := hmac.New(sha256.New, a.Key)
	mac.Write([]byte("invite " + text))
	return hex.EncodeToString(mac.Sum(nil))[:16]
}

// network [Private]: the network of a visitor without its address, for the counters.
func (a *app) network(c *gin.Context) string { return a.sign("network " + guardapi.ByIP(c)) }

// newWork [Private]: returns a small task for the browser, it makes automatic requests slow.
func (a *app) newWork() string {
	text := strconv.FormatInt(time.Now().Add(workTime).Unix(), 16) + newID()[:12]
	return text + a.sign(text)
}

// worked [Private]: checks the answer of a task.
func (a *app) worked(task, answer string) bool {
	if len(task) < 29 || len(answer) == 0 || len(answer) > 10 || !hmac.Equal([]byte(task[len(task)-16:]), []byte(a.sign(task[:len(task)-16]))) {
		return false
	}
	end, err := strconv.ParseInt(task[:len(task)-28], 16, 64)
	sum := sha256.Sum256([]byte(task + answer))
	return err == nil && time.Now().Unix() < end && bits.LeadingZeros32(uint32(sum[0])<<24|uint32(sum[1])<<16|uint32(sum[2])<<8|uint32(sum[3])) >= workBits
}

// people [Private]: how many people the owner of an event can invite, 0 = only maxGuests counts.
func (e Event) people() int64 {
	switch {
	case e.Premium:
		return 0
	case e.EndsAt > 0:
		return tryPeople
	}
	return freePeople
}

// seats [Private]: people of a guest without a number.
func (e Event) seats() int64 {
	if e.Premium {
		return 2
	}
	return 1
}

// invited [Private]: people on all normal invitations of an account.
func (a *app) invited(ctx context.Context, userID string) (int64, error) {
	guests, err := a.guests.Find(ctx, "WHERE event_id IN (SELECT id FROM events WHERE user_id = ? AND premium = ?)", userID, false)
	n := int64(0)
	for _, g := range guests {
		n += g.Seats
	}
	return n, err
}

// invite [Private]: saves guests when the plan of the host allows them, all or none.
func (a *app) invite(c *gin.Context, e Event, guests []Guest) error {
	if len(guests) == 0 {
		return nil
	}
	ctx := c.Request.Context()
	return a.locked(ctx, func(a *app) error { return a.inviteNow(ctx, c, e, guests) })
}

// inviteNow [Private]: checks the plan and saves the guests, only inside of a.locked.
func (a *app) inviteNow(ctx context.Context, c *gin.Context, e Event, guests []Guest) error {
	if limit := e.people(); limit == 0 {
		old, err := a.guests.Find(ctx, "WHERE event_id = ?", e.ID)
		if err != nil {
			return err
		}
		if len(old)+len(guests) > maxGuests {
			return badInput(fmt.Sprintf("%d guests at most.", maxGuests))
		}
	} else {
		old, err := a.invited(ctx, e.UserID)
		if err != nil {
			return err
		}
		n := int64(0)
		for _, g := range guests {
			n += g.Seats
		}
		if old+n > limit {
			if e.EndsAt > 0 {
				return badInput("A test without an account can invite 1 person. Make an account to invite more.")
			}
			return badInput(fmt.Sprintf("Without premium you can invite %d people, you have %d already.", limit, old))
		}
		// Deleting and adding again does not make endless links.
		for _, count := range []struct {
			key   string
			limit int64
			life  time.Duration
		}{{"people " + e.UserID, 4 * limit, 30 * 24 * time.Hour}, {"people " + a.network(c), peoplePerIP, 24 * time.Hour}} {
			if ok, err := a.take(ctx, count.key, n, count.limit, count.life); err != nil {
				return err
			} else if !ok {
				return badInput("Too many new guests for free invitations. Try again later, or use premium.")
			}
		}
	}
	for _, g := range guests {
		if err := a.guests.Insert(ctx, g); err != nil {
			return err
		}
	}
	return nil
}

// mapHosts [Private]: maps that free invitations can link to, other pages could cheat guests.
var mapHosts = []string{"maps.app.goo.gl", "goo.gl", "maps.google.com", "www.google.com", "google.com", "maps.apple.com", "www.openstreetmap.org"}

// limitFree [Private]: takes things out that people without premium or without an account could misuse.
func limitFree(e *Event) error {
	if e.EndsAt > 0 {
		e.Map, e.Gift, e.Music, e.Cover, e.Photos = "", "", "", "", ""
	}
	if link, err := url.Parse(e.Map); !e.Premium && e.Map != "" && (err != nil || !slices.Contains(mapHosts, link.Host) || link.Host == "goo.gl" && !strings.HasPrefix(link.Path, "/maps/") || strings.HasSuffix(link.Host, "google.com") && link.Host != "maps.google.com" && !strings.HasPrefix(link.Path, "/maps")) {
		return badInput("Use a link from Google Maps, Apple Maps or OpenStreetMap.")
	}
	return nil
}

// tryPage [Route]: GET /try
func (a *app) tryPage(c *gin.Context) {
	if id, signedIn := a.visitor(c); signedIn {
		c.Redirect(http.StatusSeeOther, "/events/new")
		return
	} else if old, err := find(c.Request.Context(), a.events, "WHERE user_id = ?", id); id != "" && err == nil && !old.closed() {
		c.Redirect(http.StatusSeeOther, "/events/"+old.ID+"/guests")
		return
	}
	a.showTry(c, http.StatusOK, "")
}

// showTry [Private]: shows the form of a test with a new task.
func (a *app) showTry(c *gin.Context, status int, problem string) {
	a.show(c, status, "try.html", gin.H{"Title": "Try it", "Kinds": kinds, "Kind": c.PostForm("kind"), "Names": c.PostForm("names"), "Day": c.PostForm("day"), "Guest": c.PostForm("guest"), "Error": problem, "Work": a.newWork(), "Bits": workBits})
}

// startTry [Route]: POST /try
func (a *app) startTry(c *gin.Context) {
	ctx, secret, now := c.Request.Context(), newID(), time.Now()
	e := Event{ID: newID(), Door: newID(), Kind: c.PostForm("kind"), Design: "silk", Names: c.PostForm("names"), Day: c.PostForm("day"), Clock: "17:00", Program: exampleProgram, CreatedAt: now.UnixMilli(), EndsAt: now.Add(tryTime).UnixMilli()}
	g := Guest{Code: newID(), EventID: e.ID, Name: c.PostForm("guest"), Seats: 1, CreatedAt: now.UnixMilli()}
	err := checkEvent(&e)
	if err == nil {
		err = clean("The name", &g.Name, 100)
	}
	if err == nil && g.Name == "" {
		err = badInput("Write the name of a guest, your own for example.")
	}
	if err == nil && !a.worked(c.PostForm("work"), c.PostForm("answer")) {
		err = badInput("This page was open too long, or JavaScript is off. Press the button again.")
	}
	if err == nil {
		err = a.countTry(ctx, c)
	}
	var bad badInput
	if errors.As(err, &bad) {
		a.showTry(c, http.StatusBadRequest, bad.Error())
		return
	}
	if err == nil {
		c.Request.AddCookie(&http.Cookie{Name: "try", Value: secret})
		sum := sha256.Sum256([]byte(secret))
		e.UserID = "try:" + hex.EncodeToString(sum[:20])
		err = a.events.Insert(ctx, e)
	}
	if err == nil {
		err = a.invite(c, e, []Guest{g})
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	a.setTry(c, secret, tryTime)
	c.Redirect(http.StatusSeeOther, "/events/"+e.ID+"/guests")
}

// countTry [Private]: one task gives one test, with limits for each network and for the whole app.
func (a *app) countTry(ctx context.Context, c *gin.Context) error {
	const full = "There are too many tests today. Make an account, it is free."
	counts := []struct {
		key, problem string
		limit        int64
		life         time.Duration
	}{{"work " + c.PostForm("work"), "Press the button again.", 1, workTime}, {"try " + a.network(c), full, triesPerIP, 24 * time.Hour}, {"try all", full, a.triesPerDay, 24 * time.Hour}}
	return a.locked(ctx, func(a *app) error {
		for _, count := range counts {
			if ok, err := a.take(ctx, count.key, 1, count.limit, count.life); err != nil {
				return err
			} else if !ok {
				return badInput(count.problem)
			}
		}
		return nil
	})
}

// keepTry [Private]: moves the test of this browser into the account when there is a free place.
func (a *app) keepTry(c *gin.Context, userID string) error {
	owner, ctx := tryOwner(c), c.Request.Context()
	if owner == "" {
		return nil
	}
	a.setTry(c, "", -time.Second)
	return a.locked(ctx, func(a *app) error {
		mine, err := a.events.Find(ctx, "WHERE user_id = ?", userID)
		have, countError := a.invited(ctx, userID)
		if err = errors.Join(err, countError); err != nil || have+tryPeople > freePeople || len(mine) >= maxEvents {
			return err
		}
		_, err = a.events.Exec(ctx, "UPDATE {t} SET user_id = ?, ends_at = ? WHERE user_id = ? AND ends_at > ?", userID, 0, owner, time.Now().UnixMilli())
		return err
	})
}

// hourly [Private]: deletes old tests and counters, tells hosts who has not answered.
func (a *app) hourly(ctx context.Context) error {
	now := time.Now()
	old, err := a.events.Find(ctx, "WHERE ends_at > ? AND ends_at < ?", 0, now.UnixMilli())
	for _, e := range old {
		err = errors.Join(err, a.deleteEvent(ctx, e.ID))
	}
	_, countError := a.counts.Exec(ctx, "DELETE FROM {t} WHERE ends_at < ?", now.UnixMilli())
	return errors.Join(err, countError, a.remindHosts(ctx, now))
}

// remindHosts [Private]: one email a week before the event when guests have not answered.
func (a *app) remindHosts(ctx context.Context, now time.Time) error {
	events, err := a.events.Find(ctx, "WHERE reminded_at = ? AND ends_at = ? AND hidden = ? AND day > ? AND day <= ?", 0, 0, false, now.Format(time.DateOnly), now.AddDate(0, 0, remindHostDay).Format(time.DateOnly))
	if err != nil || len(events) == 0 {
		return err
	}
	users, err := a.Auth.AdminListUsers(ctx)
	if err != nil {
		return err
	}
	emails := map[string]string{}
	for _, u := range users {
		emails[u.ID] = u.ContactEmail()
	}
	for _, e := range events {
		open, findError := a.guests.Find(ctx, "WHERE event_id = ? AND answer = '' AND sent_at > ? AND closed = ?", e.ID, 0, false)
		if findError != nil || len(open) == 0 || emails[e.UserID] == "" {
			err = errors.Join(err, findError)
			continue
		}
		v := view(e, "en")
		if sendError := a.Mail.Send(ctx, mailapi.Message{To: emails[e.UserID], Subject: fmt.Sprintf("%d guests have not answered", len(open)),
			Text: fmt.Sprintf("%s, %s\n\n%d guests got a link and have not answered. Remind them one by one:\n%s/events/%s/guests\n", v.Names, v.Date, len(open), a.URL, e.ID)}); sendError != nil {
			err = errors.Join(err, sendError)
			continue
		}
		_, saveError := a.events.Exec(ctx, "UPDATE {t} SET reminded_at = ? WHERE id = ?", now.UnixMilli(), e.ID)
		err = errors.Join(err, saveError)
	}
	return err
}
