package main

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type visitor struct {
	a       *app
	cookies map[string]*http.Cookie
}

func (v *visitor) do(t *testing.T, method, path, kind string, body io.Reader, status int) string {
	t.Helper()
	r := httptest.NewRequest(method, path, body)
	r.Header.Set("Content-Type", kind)
	for _, c := range v.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	v.a.Router.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		v.cookies[c.Name] = c
	}
	if w.Code != status {
		t.Fatalf("%s %s: %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Header().Get("Location") + w.Body.String()
}

func (v *visitor) get(t *testing.T, path string, status int) string {
	t.Helper()
	return v.do(t, "GET", path, "", nil, status)
}

func (v *visitor) post(t *testing.T, path string, form url.Values, status int) string {
	t.Helper()
	return v.do(t, "POST", path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), status)
}

func (v *visitor) upload(t *testing.T, status int) string {
	t.Helper()
	var body, picture bytes.Buffer
	_ = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 900, 900)))
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "a.png")
	_, _ = part.Write(picture.Bytes())
	form.Close()
	return v.do(t, "POST", "/api/files?public=1", form.FormDataContentType(), &body, status)
}

func TestInviteStory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, value := range map[string]string{"DATA_DIR": t.TempDir(), "SESSION_KEY": strings.Repeat("k", 32), "ADMIN_EMAILS": "root@example.com", "ADMIN_PASSWORD": "password1",
		"PUBLIC_BASE_URL": "http://localhost:8080", "DATABASE_URL": os.Getenv("TEST_DATABASE_URL"), "S3_ENDPOINT": "", "SMTP_HOST": ""} {
		t.Setenv(name, value)
	}
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(t.Context()) })
	for range 2 {
		if err := a.Seed(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	user, err := a.Auth.AdminCreateUser(t.Context(), "ann@example.com", "ann", "password1")
	if err != nil {
		t.Fatal(err)
	}
	person := func() *visitor { return &visitor{a, map[string]*http.Cookie{}} }
	root, ann, guest, helper := person(), person(), person(), person()
	root.post(t, "/api/login", url.Values{"email": {"root@example.com"}, "password": {"password1"}}, 303)
	ann.post(t, "/api/login", url.Values{"email": {"ann@example.com"}, "password": {"password1"}}, 303)
	guest.get(t, "/events", 303)
	guest.upload(t, 401)
	link := regexp.MustCompile(`/api/files/\w+`).FindString(ann.upload(t, 201))

	form := url.Values{"kind": {"Wedding"}, "design": {"photo"}, "names": {"Dara <b>& Sophea"}, "names_km": {"តារា"}, "day": {"2027-01-09"}, "clock": {"17:00"}, "place": {"Garden; Hall"}, "map": {"javascript:alert(1)"},
		"program": {"# Evening | ល្ងាច\n17:00 | Dinner | អាហារ"}, "cover": {link}, "photos": {link + "\n" + link}}
	if text := ann.post(t, "/events/new", form, 400); !strings.Contains(text, "https://") || !strings.Contains(text, "17:00 | Dinner") {
		t.Error("the text is lost: ", text)
	}
	form.Set("map", "https://maps.google.com/?q=1,2")
	form.Set("music", "https://evil.example.com/a.mp3")
	ann.post(t, "/events/new", form, 400)
	form.Del("music")
	form.Set("own_color", "yes")
	form.Set("color", "red;}")
	ann.post(t, "/events/new", form, 400)
	form.Del("own_color")
	list := ann.post(t, "/events/new", form, 303)
	event := strings.TrimSuffix(list, "/guests")
	public := strings.Replace(event, "/events/", "/e/", 1)

	for _, path := range []string{event, list, event + "/card", list + ".csv"} {
		root.get(t, path, 404)
		guest.get(t, path, 303)
	}
	root.post(t, event, form, 404)
	root.post(t, event+"/delete", nil, 404)
	root.post(t, event+"/door", nil, 404)
	root.post(t, list, url.Values{"guests": {"x"}}, 404)

	guest.get(t, public, 403)
	guest.get(t, public+"/event.ics", 403)
	ann.get(t, public, 200)
	if _, err := a.events.Exec(t.Context(), "UPDATE {t} SET premium = ? WHERE user_id = ?", true, user.ID); err != nil {
		t.Fatal(err)
	}

	page := guest.get(t, public+"?lang=en", 200)
	if !strings.Contains(page, "Saturday 9 January 2027, 17:00") || !strings.Contains(page, dayColors[6]) || !strings.Contains(page, "Dinner") || strings.Contains(page, "<b>& S") || strings.Contains(page, "<form") {
		t.Error(page)
	}
	if page := guest.get(t, public, 200); !strings.Contains(page, "ថ្ងៃសៅរ៍ ទី៩ ខែមករា") || !strings.Contains(page, "អាហារ") || strings.Contains(page, "ZgotmplZ") {
		t.Error(page)
	}
	if text := guest.get(t, public+"/event.ics?lang=en", 200); !strings.Contains(text, "DTSTART:20270109T170000\r\n") || !strings.Contains(text, `Garden\; Hall`) {
		t.Error(text)
	}
	guest.get(t, public+"/qr.png", 200)

	ann.post(t, list, url.Values{"guests": {"Bopha, Family, 99"}}, 400)
	ann.post(t, list, url.Values{"guests": {"Bopha, Family, 4\r\n\r\n=Visal, Work\n"}}, 303)
	page = ann.get(t, list, 200)
	codes := regexp.MustCompile(`data-copy="http://localhost:8080(/i/\w+)"`).FindAllStringSubmatch(page, -1)
	door := regexp.MustCompile(`data-copy="http://localhost:8080(/door/\w+)"`).FindStringSubmatch(page)[1]
	if len(codes) != 2 {
		t.Fatal(page)
	}
	visal, bopha := codes[1][1], codes[0][1]
	if !strings.Contains(guest.get(t, bopha, 200), "Bopha") {
		visal, bopha = bopha, visal
	}
	guest.post(t, bopha, url.Values{"answer": {"maybe"}}, 400)
	guest.post(t, bopha, url.Values{"answer": {"yes"}, "people": {"40"}, "wish": {"Be <i>happy</i>"}}, 303)
	if page := guest.get(t, visal, 200); !strings.Contains(page, "Be &lt;i&gt;happy") {
		t.Error("the wish is missing: ", page)
	}
	if strings.Contains(guest.get(t, public, 200), "happy") {
		t.Error("a wish is public")
	}
	if page := ann.get(t, list, 200); !strings.Contains(page, "<b>4</b>people come") {
		t.Error(page)
	}
	code := strings.TrimPrefix(bopha, "/i/")
	guest.post(t, list+"/"+code, url.Values{"do": {"delete"}}, 303)
	ann.post(t, list+"/"+code, url.Values{"do": {"hide"}}, 303)
	if strings.Contains(guest.get(t, visal, 200), "happy") {
		t.Error("a hidden wish is visible")
	}
	guest.get(t, bopha+"/qr.png", 200)

	enter := "/in/" + code
	gift := url.Values{"seen": {"0"}, "people": {"3"}, "usd": {"$50.5"}, "khr": {"200,000"}, "note": {"two envelopes"}}
	if to := guest.get(t, enter, 303); !strings.HasPrefix(to, bopha) {
		t.Error("the guest is at the door: ", to)
	}
	guest.post(t, enter, gift, 303)
	guest.get(t, "/door/wrong", 404)
	if page := helper.get(t, door+"?q=BOP", 200); !strings.Contains(page, enter) || strings.Contains(page, "$") {
		t.Error(page)
	}
	helper.get(t, enter, 200)
	helper.post(t, enter, url.Values{"people": {"1"}, "usd": {"-5"}}, 400)
	for field, wrong := range map[string]string{"khr": "50.000", "usd": "50,5"} {
		helper.post(t, enter, url.Values{"seen": {"0"}, "people": {"1"}, field: {wrong}}, 400)
	}
	helper.post(t, enter, gift, 303)
	helper.post(t, enter, gift, 400)
	page = ann.get(t, list, 200)
	if !strings.Contains(page, "$50.50") || !strings.Contains(page, "200,000 ៛") || !strings.Contains(page, "<b>3</b>are here") {
		t.Error(page)
	}
	walk := helper.post(t, door, url.Values{"name": {"Neighbor"}}, 303)
	helper.get(t, walk, 200)
	ann.get(t, walk, 200)
	if text := ann.get(t, list+".csv", 200); !strings.Contains(text, "'=Visal") || !strings.Contains(text, "Bopha,Family,4,yes,4,") || !strings.Contains(text, "50.50,200000,two envelopes") {
		t.Error(text)
	}
	other := regexp.MustCompile(`/in/\w+`).FindString(root.get(t, regexp.MustCompile(`/door/\w+`).FindString(root.get(t, regexp.MustCompile(`/events/\w+/guests`).FindString(root.get(t, "/events", 200)), 200))+"?q=bopha", 200))
	helper.get(t, other, 303)
	ann.post(t, event+"/door", nil, 303)
	helper.get(t, door, 404)
	helper.get(t, enter, 303)

	guest.get(t, "/print", 200)
	guest.get(t, "/api/print/products", 200)
	guest.get(t, "/api/print/admin/orders", 401)
	ann.get(t, "/api/print/admin/orders", 403)
	root.get(t, "/api/print/admin/orders", 200)
	for _, path := range []string{"/", "/web/app.css", "/web/invite.css", "/web/invite.js", "/web/edit.js", "/web/moul.woff2", "/robots.txt", "/healthz"} {
		guest.get(t, path, 200)
	}
	file := func() string { return regexp.MustCompile(`/api/files/\w+`).FindString(ann.upload(t, 201)) }
	second, open := file(), file()
	form.Set("cover", second)
	ann.post(t, event, form, 303)
	guest.get(t, link, 200) // still in photos
	form.Set("photos", "")
	ann.post(t, event, form, 303)
	guest.get(t, link, 404)
	copied := strings.TrimSuffix(ann.post(t, "/events/new", form, 303), "/guests")
	ann.post(t, copied+"/delete", nil, 303)
	guest.get(t, second, 200) // the other invitation needs it
	guest.get(t, open, 200)
	link = second
	if err := a.Auth.AdminDeleteUser(t.Context(), user.ID); err != nil {
		t.Fatal(err)
	}
	guest.get(t, public, 404)
	guest.get(t, bopha, 404)
	guest.get(t, link, 404)
}
