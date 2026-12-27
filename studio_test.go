package main

import (
	"bytes"
	"html"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func (v *visitor) send(t *testing.T, path, name string, content []byte, status int) string {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", name)
	_, _ = part.Write(content)
	form.Close()
	return v.do(t, "POST", path, form.FormDataContentType(), &body, status)
}

func TestStudioStory(t *testing.T) {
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
	person := func() *visitor { return &visitor{a, map[string]*http.Cookie{}} }
	root, sok, ann, guest := person(), person(), person(), person()
	if _, err := a.Auth.AdminCreateUser(t.Context(), "ann@example.com", "ann", "password1"); err != nil {
		t.Fatal(err)
	}
	login := func(v *visitor, email, password string) {
		v.post(t, "/api/login", url.Values{"email": {email}, "password": {password}}, 303)
	}
	login(root, "root@example.com", "password1")
	login(ann, "ann@example.com", "password1")

	// The shop makes a customer, the customer signs in with the link.
	ann.get(t, "/studio", 403)
	customer := url.Values{"email": {"sok@example.com"}, "names": {"Sok & Lina"}, "day": {time.Now().AddDate(0, 1, 0).Format(time.DateOnly)}}
	ann.post(t, "/studio", customer, 403)
	root.post(t, "/studio", url.Values{"email": {"nothing"}, "names": {"a"}, "day": {"2027-01-01"}}, 400)
	id := strings.TrimPrefix(root.post(t, "/studio", customer, 303), "/studio#")
	page := root.post(t, "/studio/login/"+id, nil, 200)
	token := regexp.MustCompile(`token=([\w-]+)`).FindStringSubmatch(page)[1]
	sok.post(t, "/api/reset", url.Values{"token": {token}, "password": {"my-password"}, "confirm": {"my-password"}}, 303)
	guest.post(t, "/api/reset", url.Values{"token": {token}, "password": {"stolen-it"}, "confirm": {"stolen-it"}}, 400)
	login(sok, "sok@example.com", "my-password")
	list := "/events/" + id + "/guests"
	sok.get(t, list, 200)
	root.get(t, list, 200)
	ann.get(t, list, 404)
	ann.get(t, "/api/cards/"+id, 404)

	// A part and a template of the designer.
	const lotus = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 9 16"><g id="a"><path d="M0 0h9v9z"/></g></svg>`
	root.send(t, "/api/files?public=1", "bad.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 415)
	part := regexp.MustCompile(`/api/files/\w+`).FindString(root.send(t, "/api/files?public=1", "lotus.svg", []byte(lotus), 201))
	call := func(v *visitor, method, path, body string, status int) string {
		t.Helper()
		return v.do(t, method, "/api/cards/"+path, "application/json", strings.NewReader(body), status)
	}
	design := `"design":{"color":"#102030","layers":[{"kind":"picture","url":"` + part + `","w":100},{"kind":"text","text":"{names} for {guest}","w":80}]}`
	call(sok, "PUT", id, `{"code":"<b>x</b>",`+design+`}`, 403)
	call(root, "PUT", id, `{"code":"<b>{{guest}}</b><script>1</script>",`+design+`}`, 200)
	template := regexp.MustCompile(`shelf-\w+`).FindString(call(root, "POST", id+"/shelf", `{"kind":"template","name":"Night","level":"premium"}`, 200))
	other := strings.TrimSuffix(strings.TrimPrefix(ann.post(t, "/events/new", url.Values{"kind": {"Birthday"}, "design": {"party"}, "names": {"Ann"}, "day": {"2027-01-09"}}, 303), "/events/"), "/guests")
	call(ann, "POST", other+"/use/"+template, "", 404)
	call(root, "PUT", id+"/shelf/"+template, `{"name":"Night","level":"free"}`, 204)
	call(ann, "POST", other+"/use/"+template, "", 200)
	if page := ann.get(t, "/e/"+other, 200); !strings.Contains(page, `sandbox="allow-scripts"`) {
		t.Error("the template is not on the page: ", page)
	}
	if !strings.Contains(guest.get(t, "/e/"+id, 200), "preview.png") {
		t.Error("no picture for chats")
	}
	guest.get(t, "/e/"+id+"/preview.png", 200)

	// Guests from a file.
	page = sok.send(t, "/events/"+id+"/import", "guests.csv", []byte("ឈ្មោះ,Group,ចំនួន\nBopha,Family,៤\nbopha,,\nVisal,Work,99\n"), 200)
	if !strings.Contains(page, "1 of 3") || !strings.Contains(page, "twice in the file") || !strings.Contains(page, "people: 1 to 50") {
		t.Error(page)
	}
	ann.send(t, "/events/"+id+"/import", "guests.csv", []byte("a"), 404)
	sok.send(t, "/events/"+id+"/import", "a.png", []byte("\x89PNG\x00"), 400)
	rows := url.Values{"pick": {"0", "2"}, "name": {"Bopha", "bopha", "Visal"}, "group": {"Family", "", "Work"}, "seats": {"4", "2", "3"}}
	sok.post(t, list, url.Values{"pick": {"7"}, "name": {"a"}, "group": {""}, "seats": {""}}, 400)
	sok.post(t, list, rows, 303)
	page = sok.get(t, list, 200)
	links := regexp.MustCompile(`data-copy="http://localhost:8080(/i/\w+)"`).FindAllStringSubmatch(page, -1)
	if len(links) != 2 {
		t.Fatal(page)
	}
	bopha, visal := links[0][1], links[1][1]
	do := list + "/" + strings.TrimPrefix(bopha, "/i/")
	sok.get(t, do+"/qr.png", 200)
	ann.get(t, do+"/qr.png", 404)
	sok.post(t, do, url.Values{"do": {"sent"}}, 303)
	if !strings.Contains(sok.get(t, list, 200), "<b>1</b>of 2 links sent") {
		t.Error("the link is not marked as sent")
	}
	invite := guest.get(t, bopha, 200)
	if !strings.Contains(invite, `og:description" content="`) || !strings.Contains(invite, "Bopha") {
		t.Error(invite)
	}
	frame := regexp.MustCompile(`src="(/api/cards/[^"]+/code[^"]+)"`).FindStringSubmatch(invite)
	if frame == nil {
		t.Fatal("no own code on the page: ", invite)
	}
	if text := guest.get(t, html.UnescapeString(frame[1]), 200); !strings.Contains(text, "Bopha") || strings.Contains(text, "{{guest}}") {
		t.Error(text)
	}

	// The picture for chats, and what is thrown away.
	var picture bytes.Buffer
	_ = jpeg.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 12, 6)), nil)
	preview := regexp.MustCompile(`/api/files/\w+`).FindString(sok.send(t, "/api/files?public=1", "p.jpg", picture.Bytes(), 201))
	sok.post(t, "/events/"+id+"/preview", url.Values{"link": {"https://evil.example.com/a.jpg"}}, 400)
	sok.post(t, "/events/"+id+"/preview", url.Values{"link": {part}}, 400)
	sok.post(t, "/events/"+id+"/preview", url.Values{"link": {preview}}, 204)
	if !strings.Contains(guest.get(t, bopha, 200), `content="http://localhost:8080`+preview) {
		t.Error("the picture is not used")
	}

	// Closed links.
	sok.post(t, do, url.Values{"do": {"close"}}, 303)
	if strings.Contains(guest.get(t, bopha, 410), "Sok") {
		t.Error("a closed page shows names")
	}
	guest.post(t, bopha, url.Values{"answer": {"yes"}}, 410)
	guest.get(t, visal, 200)
	sok.post(t, "/events/"+id+"/state", url.Values{"do": {"hide"}}, 303)
	for _, path := range []string{visal, "/e/" + id, "/e/" + id + "/event.ics", "/e/" + id + "/preview.png"} {
		guest.get(t, path, 410)
	}
	sok.get(t, visal, 200)
	sok.get(t, list, 200)
	sok.post(t, "/events/"+id+"/state", url.Values{"do": {"open"}}, 303)
	guest.get(t, visal, 200)
	old := Event{Day: time.Now().AddDate(0, 0, -3).Format(time.DateOnly), CloseIn: 2}
	if !old.closed() {
		t.Error("open for too long")
	}
	if old.CloseIn = 3; old.closed() {
		t.Error("closed too early")
	}

	// Without premium the shop is out; the part stays while a card needs it.
	root.post(t, "/studio/premium", url.Values{"link": {"http://localhost:8080/e/" + id}, "do": {"stop"}}, 303)
	root.get(t, list, 404)
	ann.post(t, "/studio/premium", url.Values{"link": {other}}, 403)
	root.post(t, "/studio/premium", url.Values{"link": {"http://localhost:8080/e/" + other + "?lang=en"}}, 303)
	root.get(t, "/events/"+other, 200)
	sok.post(t, "/events/"+id+"/delete", nil, 303)
	guest.get(t, visal, 404)
	guest.get(t, part, 200)
	call(root, "DELETE", other+"/shelf/"+template, "", 204)
	ann.post(t, "/events/"+other+"/delete", nil, 303)
	if used, err := a.cards.Uses(t.Context(), part); used || err != nil {
		t.Error("the cards are still there", err)
	}
	user, _ := a.Auth.Database.FindUserByEmail(t.Context(), "root@example.com")
	if err := a.dropFilesOf(t.Context(), user.ID, []string{part}); err != nil {
		t.Error(err)
	}
	guest.get(t, part, 404)
	root.post(t, "/studio", url.Values{"email": {"root@example.com"}, "names": {"Mine"}, "day": {"2027-05-05"}}, 303)
	mine := regexp.MustCompile(`/studio/login/\w+`).FindString(root.get(t, "/studio", 200))
	root.post(t, mine, nil, 400)
}
