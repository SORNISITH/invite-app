package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	authapi "github.com/SORNISITH/auth-api"
	"github.com/gin-gonic/gin"
)

const loginLinkDays = 7

// openStudio [Private]: premium customers, for designers only.
func (a *app) openStudio() error {
	r := a.Router.Group("/studio", a.Perms.Require("invites", "manage"))
	r.GET("", func(c *gin.Context) { a.studio(c, http.StatusOK, gin.H{}) })
	r.POST("", a.newCustomer)
	r.POST("/premium", a.setPremium)
	r.POST("/login/:id", a.loginLink)
	return nil
}

// studio [Private]: shows the page with all premium invitations.
func (a *app) studio(c *gin.Context, status int, page gin.H) {
	ctx := c.Request.Context()
	events, err := a.events.Find(ctx, "WHERE premium = ? ORDER BY day DESC, id", true)
	users, listError := a.Auth.AdminListUsers(ctx)
	if err = errors.Join(err, listError); err != nil {
		a.fail(c, err)
		return
	}
	emails := map[string]string{}
	for _, u := range users {
		emails[u.ID] = u.Email
	}
	type row struct {
		invitation
		Email  string
		Closed bool
	}
	rows := make([]row, len(events))
	for i, e := range events {
		rows[i] = row{view(e, "en"), emails[e.UserID], e.closed()}
	}
	page["Title"], page["Rows"] = "Studio", rows
	a.show(c, status, "studio.html", page)
}

// refuse [Private]: shows the page with a problem.
func (a *app) refuse(c *gin.Context, problem string) {
	a.studio(c, http.StatusBadRequest, gin.H{"Error": problem, "Email": c.PostForm("email"), "Names": c.PostForm("names"), "Day": c.PostForm("day")})
}

// customer [Private]: returns the account of an email, a new one gets a password that nobody knows.
func (a *app) customer(ctx context.Context, email string) (authapi.User, error) {
	user, err := a.Auth.Database.FindUserByEmail(ctx, email)
	if errors.Is(err, authapi.ErrUserNotFound) {
		user, err = a.Auth.AdminCreateUser(ctx, email, "customer-"+newID()[:12], newID())
	}
	return user, err
}

// newCustomer [Route]: POST /studio
func (a *app) newCustomer(c *gin.Context) {
	ctx, email := c.Request.Context(), strings.ToLower(strings.TrimSpace(c.PostForm("email")))
	e := Event{ID: newID(), Door: newID(), Premium: true, Kind: "Wedding", Design: "silk", Clock: "17:00", Names: c.PostForm("names"), Day: c.PostForm("day"), Program: exampleProgram, CreatedAt: time.Now().UnixMilli()}
	if err := checkEvent(&e); err != nil {
		a.refuse(c, err.Error())
		return
	}
	user, err := a.customer(ctx, email)
	if errors.Is(err, authapi.ErrInvalidUser) {
		a.refuse(c, "Write the email of the customer.")
		return
	}
	if err == nil {
		e.UserID = user.ID
		err = a.events.Insert(ctx, e)
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/studio#"+e.ID)
}

// eventLink [Private]: finds the id in "/e/ID", "/events/ID" or "ID".
var eventLink = regexp.MustCompile(`(?:/(?:e|events|cards)/|^)([a-z0-9]{20,40})(?:[/?#]|$)`)

// setPremium [Route]: POST /studio/premium
func (a *app) setPremium(c *gin.Context) {
	found := eventLink.FindStringSubmatch(strings.TrimSpace(c.PostForm("link")))
	if found == nil {
		a.refuse(c, "Paste the link of the invitation, with /e/ inside.")
		return
	}
	if e, err := find(c.Request.Context(), a.events, "WHERE id = ?", found[1]); err != nil {
		a.fail(c, err)
		return
	} else if e.EndsAt > 0 {
		a.refuse(c, "This is a test without an account. The customer makes an account first.")
		return
	}
	if _, err := a.events.Exec(c.Request.Context(), "UPDATE {t} SET premium = ? WHERE id = ?", c.PostForm("do") != "stop", found[1]); err != nil {
		a.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/studio")
}

// loginLink [Route]: POST /studio/login/:id
func (a *app) loginLink(c *gin.Context) {
	ctx := c.Request.Context()
	e, err := find(ctx, a.events, "WHERE id = ? AND premium = ?", c.Param("id"), true)
	link := ""
	if err == nil {
		users, listError := a.Auth.AdminListUsers(ctx)
		err = listError
		for _, u := range users {
			if u.ID != e.UserID {
				continue
			}
			// A link for a designer would open the shop to everybody who reads the chat.
			if a.designer(u.ID) {
				a.refuse(c, "This account is a designer, use \"Forgot password\" for it.")
				return
			}
			link, err = a.Auth.AdminPasswordLink(ctx, u.Email, loginLinkDays*24*time.Hour)
		}
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	a.studio(c, http.StatusOK, gin.H{"LoginLink": link, "LoginFor": e.ID, "Days": loginLinkDays})
}
