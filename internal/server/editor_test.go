package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func adminLogin(t *testing.T, s *testSite, pb *fakePB, ml *mailSpy) *http.Cookie {
	t.Helper()
	registerAndVerify(t, s, ml, "Admin", "admin@example.com", "very-secret-password-1")
	// The mirror row picks the role up at the next sign-in.
	u, err := pb.FindUserByEmail(t.Context(), "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	pb.setRole(u.ID, "admin")
	rec := login(t, s, "admin@example.com", "very-secret-password-1", false, "/admin")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("admin login = %d", rec.Code)
	}
	c := cookieOf(rec, "sid")
	if c == nil {
		t.Fatal("no admin cookie")
	}
	return c
}

func adminCSRF(t *testing.T, s *testSite, c *http.Cookie) string {
	t.Helper()
	rec := s.get("/admin/new", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("new post page = %d", rec.Code)
	}
	return csrfFrom(t, rec.Body.String())
}

// upload posts one multipart file to /admin/upload?json=1.
func upload(t *testing.T, s *testSite, c *http.Cookie, csrf, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if csrf != "" {
		_ = mw.WriteField("csrf", csrf)
	}
	fw, err := mw.CreateFormFile("image", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/upload?json=1", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	return rec
}

func TestEditorGates(t *testing.T) {
	s, pb, ml := accountsSite(t)
	for _, path := range []string{"/admin", "/admin/new", "/admin/edit?key=a.md", "/admin/home"} {
		if rec := s.get(path); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=/admin" {
			t.Errorf("guest %s = %d %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", "very-secret-password-1")
	if rec := s.get("/admin/new", c); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "This page is for the site admin only") {
		t.Errorf("reader /admin/new = %d", rec.Code)
	}
	if rec := s.postForm(t, "/admin/save", url.Values{"title": {"x"}, "slug": {"x"}, "body": {"y"}}, c); rec.Code != http.StatusForbidden {
		t.Errorf("reader save = %d, want 403", rec.Code)
	}
	ac := adminLogin(t, s, pb, ml)
	rec := s.get("/admin", ac)
	if rec.Code != 200 {
		t.Fatalf("admin list = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "Admin", "Заметка", "Note", "/admin/new", "/admin/home",
		"/admin/edit?key=a.md", "/admin/edit?key=zametka.md", "published")
	for _, path := range []string{"/admin/save", "/admin/preview", "/admin/delete", "/admin/upload", "/admin/home/save"} {
		if got := s.get(path).Code; got != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d, want 405", path, got)
		}
	}
}

func TestEditorSaveAndPublish(t *testing.T) {
	s, pb, ml := accountsSite(t)
	c := adminLogin(t, s, pb, ml)
	csrf := adminCSRF(t, s, c)

	rec := s.postForm(t, "/admin/save", url.Values{
		"csrf": {csrf}, "slug": {"kak-provesti-leto"}, "title": {"Как провести лето"},
		"tags": {"Go, жизнь"}, "body": {"Привет, **мир**!\r\nВторая строка."}, "lang": {"ru"},
	}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/edit?key=kak-provesti-leto.md&ok=saved" {
		t.Fatalf("save = %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	raw, err := s.d.Vault.Read("kak-provesti-leto.md")
	if err != nil {
		t.Fatal(err)
	}
	file := string(raw)
	mustContain(t, file, "---\ntitle: Как провести лето\n", "\ndate: ", "\ntime: ", "\nlang: ru\n", "- go", "- жизнь", "\n---\n", "Привет, **мир**!")
	if strings.Contains(file, "draft:") {
		t.Error("published post carries a draft field")
	}
	if strings.Contains(file, "\r") {
		t.Error("file body kept CRLF line breaks")
	}
	// Visible on the site, in the feed and in the index straight away.
	if p := s.get("/posts/kak-provesti-leto"); p.Code != 200 || !strings.Contains(p.Body.String(), "<strong>мир</strong>") {
		t.Errorf("post page = %d", p.Code)
	}
	mustContain(t, s.get("/rss.xml").Body.String(), "kak-provesti-leto")
	if s.d.Vault.Index().Get("kak-provesti-leto") == nil {
		t.Error("post missing from the index after save")
	}

	// Validation errors keep the form and say what is wrong.
	for name, tc := range map[string]struct {
		vals url.Values
		want string
	}{
		"bad slug": {url.Values{"slug": {"Плохой слаг"}, "title": {"T"}, "body": {"b"}}, "File name: latin letters"},
		"no title": {url.Values{"slug": {"ok"}, "title": {" "}, "body": {"b"}}, "Title is required"},
		"bad tz":   {url.Values{"slug": {"ok"}, "title": {"T"}, "body": {"b"}, "timezone": {"Mars/Olympus"}}, "Unknown timezone"},
		"bad date": {url.Values{"slug": {"ok"}, "title": {"T"}, "body": {"b"}, "date": {"2026-02-31"}}, "Date must be"},
		"bad time": {url.Values{"slug": {"ok"}, "title": {"T"}, "body": {"b"}, "time": {"25:00"}}, "Time must be"},
		"bad tags": {url.Values{"slug": {"ok"}, "title": {"T"}, "body": {"b"}, "tags": {"ok, (bad)"}}, "Bad tags"},
	} {
		t.Run(name, func(t *testing.T) {
			v := url.Values{}
			for k, x := range tc.vals {
				v[k] = x
			}
			v.Set("csrf", csrf)
			rec := s.postForm(t, "/admin/save", v, c)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
				t.Errorf("save %s = %d", name, rec.Code)
			}
		})
	}
	// A taken file name is refused; a taken slug too.
	if rec := s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "slug": {"a"}, "title": {"Other"}, "body": {"b"}}, c); rec.Code != 400 || !strings.Contains(rec.Body.String(), "already exists") {
		t.Errorf("duplicate file = %d", rec.Code)
	}
	// Without the CSRF token nothing is written.
	if rec := s.postForm(t, "/admin/save", url.Values{"slug": {"z"}, "title": {"Z"}, "body": {"b"}}, c); rec.Code != http.StatusForbidden {
		t.Errorf("save without csrf = %d, want 403", rec.Code)
	}
	// A post in a subfolder keeps its folder when renamed.
	if err := os.MkdirAll(filepath.Join(s.cfg.VaultDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.d.Vault.SavePost(t.Context(), "sub/inner.md", []byte("---\ntitle: Inner\ndate: 2026-11-05\n---\nBody.\n")); err != nil {
		t.Fatal(err)
	}
	rec = s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "orig": {"sub/inner.md"}, "slug": {"inner-two"}, "title": {"Inner"}, "date": {"2026-11-05"}, "body": {"Body."}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/edit?key=sub%2Finner-two.md&ok=saved" {
		t.Fatalf("subfolder rename = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if s.d.Vault.Index().Get("inner-two") == nil {
		t.Error("renamed subfolder post missing")
	}
}

func TestEditorDraftAndSchedule(t *testing.T) {
	s, pb, ml := accountsSite(t)
	c := adminLogin(t, s, pb, ml)
	csrf := adminCSRF(t, s, c)

	// A draft needs no date and stays off the site.
	rec := s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "slug": {"chernovik"}, "title": {"Черновик"}, "body": {"Секрет"}, "draft": {"1"}}, c)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("draft save = %d %s", rec.Code, rec.Body.String())
	}
	raw, err := s.d.Vault.Read("chernovik.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "draft: true") || strings.Contains(string(raw), "date:") {
		t.Errorf("draft file:\n%s", raw)
	}
	if got := s.get("/posts/chernovik").Code; got != 404 {
		t.Errorf("draft visible on the site: %d", got)
	}
	mustContain(t, s.get("/admin", c).Body.String(), "Черновик", "draft")

	// Publishing fills the current moment in the chosen timezone.
	rec = s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "orig": {"chernovik.md"}, "slug": {"chernovik"}, "title": {"Черновик"}, "body": {"Секрет"}, "timezone": {"Europe/Moscow"}}, c)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body.String())
	}
	p := s.d.Vault.Index().Get("chernovik")
	if p == nil {
		t.Fatal("published draft missing from the index")
	}
	if d := time.Since(p.Date); d < -time.Minute || d > 5*time.Minute {
		t.Errorf("date = %v (%v ago)", p.Date, d)
	}
	if p.Date.Location().String() != "Europe/Moscow" {
		t.Errorf("zone = %s", p.Date.Location())
	}

	// A future date hides the post until then and the list says scheduled.
	rec = s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "slug": {"zavtra"}, "title": {"Завтра"}, "body": {"Будущее"},
		"date": {"2099-01-01"}, "time": {"10:00"}, "timezone": {"+03:00"}}, c)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("scheduled save = %d", rec.Code)
	}
	if s.d.Vault.Index().Get("zavtra") != nil {
		t.Error("future post is already public")
	}
	if got := s.get("/posts/zavtra").Code; got != 404 {
		t.Errorf("future post page = %d", got)
	}
	mustContain(t, s.get("/admin", c).Body.String(), "Завтра", "scheduled")
}

func TestEditorEditPreviewUploadDelete(t *testing.T) {
	s, pb, ml := accountsSite(t)
	c := adminLogin(t, s, pb, ml)
	csrf := adminCSRF(t, s, c)

	// The edit form shows the stored values.
	rec := s.get("/admin/edit?key=a.md", c)
	if rec.Code != 200 {
		t.Fatalf("edit form = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), `value="Заметка"`, `name="orig" value="a.md"`, "Text.", `action="/admin/delete"`, `id="imgform"`, `src="/static/editor.js?v=`)
	if got := s.get("/admin/new", c).Body.String(); !strings.Contains(got, `data-auto="1"`) {
		t.Error("new post slug has no data-auto")
	}
	if got := s.get("/admin/edit?key=nope.md", c).Code; got != 404 {
		t.Errorf("missing key = %d", got)
	}

	// A slug change renames the file.
	rec = s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "orig": {"a.md"}, "slug": {"zametka-two"}, "title": {"Заметка"},
		"body": {"Text."}, "lang": {"ru"}, "date": {"2026-11-02"}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/edit?key=zametka-two.md&ok=saved" {
		t.Fatalf("rename = %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if _, err := s.d.Vault.Read("a.md"); err == nil {
		t.Error("old file still exists after the rename")
	}
	if s.d.Vault.Index().Get("zametka-two") == nil {
		t.Error("renamed post missing from the index")
	}

	// Preview renders the posted body through the sanitizer.
	rec = s.postForm(t, "/admin/preview", url.Values{"csrf": {csrf}, "title": {"Превью"}, "body": {"**жирный** <script>alert(1)</script>"}}, c)
	preview := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(preview, "<strong>жирный</strong>") || strings.Contains(preview, "<script>alert(1)") {
		t.Errorf("preview = %d, body = %.400s", rec.Code, rec.Body.String())
	}

	// Image upload answers with the Markdown link.
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 64))
	up := upload(t, s, c, csrf, "My Photo.PNG", png)
	if up.Code != 200 {
		t.Fatalf("upload = %d %s", up.Code, up.Body.String())
	}
	var body struct{ Markdown, Key string }
	if err := json.Unmarshal(up.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Key != "assets/my-photo.png" || body.Markdown != "![](assets/my-photo.png)" {
		t.Errorf("upload body = %+v", body)
	}
	// Not public until a published post points at it.
	if got := s.get("/assets/my-photo.png").Code; got != 404 {
		t.Errorf("unused asset = %d, want 404", got)
	}
	rec = s.postForm(t, "/admin/save", url.Values{"csrf": {csrf}, "slug": {"s-kartinkoy"}, "title": {"С картинкой"}, "body": {"![](" + body.Key + ")"}}, c)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save with image = %d", rec.Code)
	}
	if got := s.get("/assets/my-photo.png").Code; got != 200 {
		t.Errorf("used asset = %d, want 200", got)
	}
	// Wrong type and missing CSRF are refused.
	if got := upload(t, s, c, csrf, "evil.exe", []byte("MZ")); got.Code != 400 {
		t.Errorf("bad upload = %d, want 400", got.Code)
	}
	if got := upload(t, s, c, "", "photo.png", png); got.Code != http.StatusForbidden {
		t.Errorf("upload without csrf = %d, want 403", got.Code)
	}

	// Delete moves the file to .trash and takes the post off the site.
	rec = s.postForm(t, "/admin/delete", url.Values{"csrf": {csrf}, "key": {"zametka-two.md"}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin?ok=deleted" {
		t.Fatalf("delete = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := s.get("/posts/zametka-two").Code; got != 404 {
		t.Errorf("deleted post page = %d", got)
	}
	if strings.Contains(s.get("/admin", c).Body.String(), "zametka-two") {
		t.Error("deleted post still in the list")
	}

	// home.md editor reads and writes the raw file.
	if got := s.get("/admin/home", c); got.Code != 200 || !strings.Contains(got.Body.String(), `name="content"`) {
		t.Errorf("home editor = %d", got.Code)
	}
	rec = s.postForm(t, "/admin/home/save", url.Values{"csrf": {csrf}, "content": {"# Главная\n\nПривет"}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/home?ok=home" {
		t.Fatalf("home save = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	raw, err := s.d.Vault.Read("home.md")
	if err != nil || string(raw) != "# Главная\n\nПривет" {
		t.Errorf("home.md = %q %v", raw, err)
	}
}
