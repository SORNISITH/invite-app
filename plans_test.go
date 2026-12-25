package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math/bits"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	khqrapi "github.com/SORNISITH/khqr-api"
	"github.com/gin-gonic/gin"
)

func solve(task string) string {
	for n := 0; ; n++ {
		sum := sha256.Sum256([]byte(task + strconv.Itoa(n)))
		if bits.LeadingZeros64(uint64(sum[0])<<56|uint64(sum[1])<<48|uint64(sum[2])<<40) >= workBits {
			return strconv.Itoa(n)
		}
	}
}

func startApp(t *testing.T, more map[string]string) *app {
	t.Helper()
	gin.SetMode(gin.TestMode)
	for name, value := range map[string]string{"DATA_DIR": t.TempDir(), "SESSION_KEY": strings.Repeat("k", 32), "ADMIN_EMAILS": "root@example.com", "ADMIN_PASSWORD": "password1",
		"PUBLIC_BASE_URL": "http://localhost:8080", "DATABASE_URL": os.Getenv("TEST_DATABASE_URL"), "S3_ENDPOINT": "", "SMTP_HOST": "", "KHQR_ACCOUNT": "", "KHQR_QR": "", "PREMIUM_PRICE": ""} {
		t.Setenv(name, value)
	}
	for name, value := range more {
		t.Setenv(name, value)
	}
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.close(context.Background()) })
	return a
}

var task = regexp.MustCompile(`name="work" value="(\w+)"`)

func (v *visitor) try(t *testing.T, status int) string {
	t.Helper()
	work := task.FindStringSubmatch(v.get(t, "/try", 200))[1]
	return v.post(t, "/try", url.Values{"kind": {"Birthday"}, "names": {"Lina"}, "day": {"2027-05-05"}, "guest": {"Visal"}, "work": {work}, "answer": {solve(work)}}, status)
}

func TestTryWithoutAccount(t *testing.T) {
	a := startApp(t, nil)
	person := func() *visitor { return &visitor{a, map[string]*http.Cookie{}} }
	one, two := person(), person()
	work := task.FindStringSubmatch(one.get(t, "/try", 200))[1]
	form := url.Values{"kind": {"Birthday"}, "names": {"Lina"}, "day": {"2027-05-05"}, "guest": {"Visal"}, "work": {work}, "answer": {"no"}}
	one.post(t, "/try", form, 400)
	forged := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 16) + strings.Repeat("a", 28)
	form.Set("work", forged)
	form.Set("answer", solve(forged))
	one.post(t, "/try", form, 400)
	form.Set("work", work)
	form.Set("answer", solve(work))
	list := one.post(t, "/try", form, 303)
	if page := two.post(t, "/try", form, 400); !strings.Contains(page, "again") {
		t.Error("one task gives two tests: ", page)
	}
	event := strings.TrimSuffix(list, "/guests")
	page := one.get(t, list, 200)
	link := regexp.MustCompile(`data-copy="http://localhost:8080(/i/\w+)"`).FindStringSubmatch(page)[1]
	door := regexp.MustCompile(`data-copy="http://localhost:8080(/door/\w+)"`).FindStringSubmatch(page)[1]
	two.get(t, list, 303)
	if !strings.Contains(two.get(t, link, 200), "This is a test") {
		t.Error("a test looks real")
	}
	two.get(t, strings.Replace(event, "/events/", "/e/", 1), 403)

	// No way to a second person, a new invitation, uploads or premium.
	one.post(t, list, url.Values{"guests": {"Bopha"}}, 400)
	two.post(t, door, url.Values{"name": {"Bopha"}}, 400)
	one.get(t, "/events/new", 303)
	one.post(t, "/events/new", form, 303)
	one.upload(t, 401)
	one.post(t, event+"/premium", nil, 303)
	if !strings.HasPrefix(one.get(t, "/try", 303), list) {
		t.Error("the test is lost")
	}
	edit := url.Values{"kind": {"Birthday"}, "design": {"party"}, "names": {"Lina is 7"}, "day": {"2027-05-05"}, "map": {"https://evil.example.com"}, "gift": {"/api/files/abc"}}
	one.post(t, event, edit, 303)
	if e, err := find(t.Context(), a.events, "WHERE design = 'party'"); err != nil || e.Map != "" || e.Gift != "" || e.Premium {
		t.Error("a test has a map or a gift: ", e, err)
	}
	one.get(t, "/api/cards/"+strings.TrimPrefix(event, "/events/"), 200)
	two.get(t, "/api/cards/"+strings.TrimPrefix(event, "/events/"), 404)

	// Deleting and adding again ends too.
	for i := range 4 {
		code := regexp.MustCompile(`/i/(\w+)"`).FindStringSubmatch(one.get(t, list, 200))[1]
		one.post(t, list+"/"+code, url.Values{"do": {"delete"}}, 303)
		status := 303
		if i == 3 {
			status = 400
		}
		one.post(t, list, url.Values{"guests": {"Bopha"}}, status)
	}

	// Three tests for one network.
	two.try(t, 303)
	person().try(t, 303)
	person().try(t, 400)

	// The account keeps the test.
	if _, err := a.auth.AdminCreateUser(t.Context(), "ann@example.com", "ann", "password1"); err != nil {
		t.Fatal(err)
	}
	two.post(t, "/api/login", url.Values{"email": {"ann@example.com"}, "password": {"password1"}}, 303)
	if page := two.get(t, "/events", 200); !strings.Contains(page, "Lina") {
		t.Error("the test is not in the account: ", page)
	}

	// After a day it is gone, the kept one stays.
	if _, err := a.events.Exec(t.Context(), "UPDATE {t} SET ends_at = 1 WHERE ends_at > 0"); err != nil {
		t.Fatal(err)
	}
	if err := a.hourly(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left, err := a.events.Find(t.Context(), "WHERE id <> ''"); err != nil || len(left) != 1 || left[0].EndsAt != 0 {
		t.Error(left, err)
	}
}

func TestFreeAndPremium(t *testing.T) {
	a := startApp(t, map[string]string{"KHQR_ACCOUNT": "sok_shop@aclb", "KHQR_NAME": "Sok Shop", "PREMIUM_PRICE": "19.90"})
	if _, err := a.auth.AdminCreateUser(t.Context(), "ann@example.com", "ann", "password1"); err != nil {
		t.Fatal(err)
	}
	ann, guest := &visitor{a, map[string]*http.Cookie{}}, &visitor{a, map[string]*http.Cookie{}}
	ann.post(t, "/api/login", url.Values{"email": {"ann@example.com"}, "password": {"password1"}}, 303)
	day := time.Now().AddDate(0, 0, 5).Format(time.DateOnly)
	form := url.Values{"kind": {"Wedding"}, "design": {"silk"}, "names": {"Dara"}, "day": {day}, "clock": {"17:00"}, "place": {"Garden Hall"}, "map": {"https://evil.example.com/"},
		"program": {"# Morning | ពេលព្រឹក | Home of the bride | " + day + "\n07:30 | Procession\n# Evening | ពេលល្ងាច\n17:00 | Dinner"}}
	ann.post(t, "/events/new", form, 400)
	form.Set("map", "https://www.google.com/url?q=https://evil.example.com")
	ann.post(t, "/events/new", form, 400)
	form.Set("map", "https://maps.app.goo.gl/abc")
	first, second := ann.post(t, "/events/new", form, 303), ann.post(t, "/events/new", form, 303)

	// Many requests at once do not get more than five people, on all invitations together.
	var wait sync.WaitGroup
	for i := range 12 {
		wait.Go(func() {
			v := &visitor{a, map[string]*http.Cookie{}}
			for name, cookie := range ann.cookies {
				v.cookies[name] = cookie
			}
			r, _ := http.NewRequest("POST", []string{first, second}[i%2], strings.NewReader(url.Values{"guests": {"G" + strconv.Itoa(i)}}.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, cookie := range v.cookies {
				r.AddCookie(cookie)
			}
			a.router.ServeHTTP(discard{http.Header{}}, r)
		})
	}
	wait.Wait()
	user, _ := a.auth.Database.FindUserByEmail(t.Context(), "ann@example.com")
	if n, err := a.invited(t.Context(), user.ID); n != freePeople || err != nil {
		t.Fatal("people: ", n, err)
	}

	// Payment.
	event := strings.TrimSuffix(first, "/guests")
	pay := ann.post(t, event+"/premium", nil, 303)
	guest.get(t, pay, 200)
	ann.post(t, first, url.Values{"guests": {"Late"}}, 400)
	if _, err := a.khqr.MarkPaid(t.Context(), strings.TrimPrefix(pay, "/khqr/"), "test"); err != nil {
		t.Fatal(err)
	}
	if err := a.premiumPaid(t.Context(), khqrapi.Payment{Ref: "premium:gone"}); err != nil {
		t.Error(err)
	}
	guest.get(t, strings.Replace(event, "/events/", "/e/", 1), 200)

	// A guest of the morning finds no trace of the evening.
	ann.post(t, first, url.Values{"guests": {"Bopha, Family, 4"}, "part": {"Morning"}}, 303)
	ann.post(t, first, url.Values{"guests": {"Visal, Work, 7\nSokha, Family, 3\nNita, Work, 2"}, "part": {"Morning", "Evening"}}, 303)
	bopha, err := find(t.Context(), a.guests, "WHERE name = 'Bopha'")
	if err != nil || bopha.Parts != "Morning" {
		t.Fatal(bopha, err)
	}
	link := "/i/" + bopha.Code
	page := guest.get(t, link+"?lang=en", 200)
	for _, secret := range []string{"Evening", "ល្ងាច", "Dinner", "17:00", "Garden Hall", "maps.app", strings.TrimPrefix(event, "/events/")} {
		if strings.Contains(page+guest.get(t, link+"/event.ics", 200), secret) {
			t.Errorf("a guest of the morning can read %q", secret)
		}
	}
	if !strings.Contains(page, "07:30") || !strings.Contains(page, "Home of the bride") {
		t.Error(page)
	}
	guest.get(t, link+"/preview.png", 200)
	renamed := func(program string) url.Values {
		form.Set("program", program)
		return form
	}
	if page := ann.post(t, event, renamed("# Evening\n17:00 | Dinner"), 400); !strings.Contains(page, "Bopha") {
		t.Error("the ceremony of a guest is gone: ", page)
	}
	ann.post(t, event, renamed("# Early\n07:30 | Procession\n# Evening\n17:00 | Dinner"), 303)
	if g, _ := find(t.Context(), a.guests, "WHERE name = 'Bopha'"); g.Parts != "Early" {
		t.Error(g.Parts)
	}

	// Seen: not by a chat or the host, only by the tap of the guest.
	state := func() Guest { g, _ := find(t.Context(), a.guests, "WHERE name = 'Bopha'"); return g }
	guest.get(t, link, 200)
	ann.post(t, link+"/seen", nil, 204)
	if state().SeenAt != 0 {
		t.Error("seen without a tap of the guest")
	}
	guest.post(t, link+"/seen", nil, 204)
	if state().SeenAt == 0 || !strings.Contains(ann.get(t, first, 200), "✓✓") {
		t.Error("not seen")
	}

	// Reminders: a day after the link, and one email to the host.
	do := first + "/" + bopha.Code
	ann.post(t, do, url.Values{"do": {"sent"}}, 303)
	if strings.Contains(ann.get(t, first, 200), `id="remind"`) {
		t.Error("a reminder right after the link")
	}
	if _, err := a.guests.Exec(t.Context(), "UPDATE {t} SET sent_at = 1 WHERE code = ?", bopha.Code); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ann.get(t, first, 200), "Remind 1 ") {
		t.Error("no reminder")
	}
	ann.post(t, do, url.Values{"do": {"reminded"}}, 303)
	if strings.Contains(ann.get(t, first, 200), `id="remind"`) {
		t.Error("two reminders on one day")
	}
	if err := a.hourly(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e, _ := find(t.Context(), a.events, "WHERE id = ?", strings.TrimPrefix(event, "/events/")); e.RemindedAt == 0 {
		t.Error("no email to the host")
	}

	// Tables.
	tables := event + "/tables"
	guest.get(t, tables, 303)
	ann.post(t, tables, url.Values{"size": {"10"}, "do": {"fill"}}, 303)
	guest.post(t, link, url.Values{"answer": {"yes"}, "people": {"4"}}, 303)
	if g := state(); g.Desk == 0 || !strings.Contains(guest.get(t, link+"?lang=en", 200), "Your table <b>"+strconv.FormatInt(g.Desk, 10)) {
		t.Error("the guest does not see the table")
	}
	ann.post(t, tables, url.Values{"size": {"10"}, "code": {bopha.Code}, "desk": {"x"}}, 400)
	ann.post(t, tables, url.Values{"size": {"10"}, "code": {bopha.Code}, "desk": {"44"}}, 303)
	if state().Desk != 44 {
		t.Error("the table is not saved")
	}
	ann.get(t, tables, 200)
	ann.post(t, tables, url.Values{"size": {"10"}, "do": {"clear"}}, 303)
	if state().Desk != 0 {
		t.Error("the table is still there")
	}
}

type discard struct{ header http.Header }

func (d discard) Header() http.Header         { return d.header }
func (d discard) Write(b []byte) (int, error) { return len(b), nil }
func (d discard) WriteHeader(int)             {}

func TestFillDesks(t *testing.T) {
	guests := []Guest{{Name: "a", Team: "Family", Seats: 6}, {Name: "b", Team: "Family", Seats: 4}, {Name: "c", Team: "Work", Seats: 7}, {Name: "d", Team: "Work", Seats: 5}, {Name: "e", Seats: 3}, {Name: "f", Team: "Family", Seats: 9, Answer: "no"}, {Name: "g", Team: "Big", Seats: 14}, {Name: "h", Team: "Work", Seats: 1, Desk: 9}}
	fillDesks(guests, 10)
	used := map[int64]int64{}
	for _, g := range guests {
		used[g.Desk] += g.coming()
	}
	for desk, n := range used {
		if n > 10 && desk != guests[6].Desk {
			t.Error("too many people: ", desk, n)
		}
	}
	if guests[0].Desk != guests[1].Desk || guests[5].Desk != 0 || guests[7].Desk != 9 || used[0] != 0 || used[guests[6].Desk] != 14 {
		text, _ := json.Marshal(guests)
		t.Error(string(text))
	}
}
