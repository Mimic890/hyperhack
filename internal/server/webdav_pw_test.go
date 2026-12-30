package server

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var webdavPassRe = regexp.MustCompile(`class="webdav-pass">([^<]+)<`)

func basicAuthHdr(pass string) map[string]string {
	return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("any:"+pass))}
}

func TestWebDAVPassword(t *testing.T) {
	s, pb, ml := accountsSite(t)
	// Accounts on, no password anywhere: the WebDAV route exists but stays off.
	if rec := s.get("/dav/a.md"); rec.Code != http.StatusNotFound {
		t.Fatalf("dav without any password = %d, want 404", rec.Code)
	}
	// A plain reader has no WebDAV section and cannot set a password.
	ann := registerAndVerify(t, s, ml, "Ann", "ann@example.com", "very-secret-password-1")
	acc := s.get("/account", ann).Body.String()
	if strings.Contains(acc, "Create WebDAV password") || strings.Contains(acc, "/account/webdav/new") {
		t.Error("reader sees the WebDAV section")
	}
	csrfAnn := csrfFrom(t, acc)
	if rec := s.postForm(t, "/account/webdav/new", url.Values{"csrf": {csrfAnn}}, ann); rec.Code != http.StatusForbidden {
		t.Errorf("reader webdav/new = %d, want 403", rec.Code)
	}
	// The admin gets the section and generates a password.
	adm := adminLogin(t, s, pb, ml)
	body := s.get("/account", adm).Body.String()
	mustContain(t, body, "WebDAV", "Create WebDAV password", `action="/account/webdav/new"`)
	csrf := csrfFrom(t, body)
	rec := s.postForm(t, "/account/webdav/new", url.Values{"csrf": {csrf}, "password": {"very-secret-password-1"}}, adm)
	if rec.Code != http.StatusOK {
		t.Fatalf("webdav/new = %d: %.300s", rec.Code, rec.Body.String())
	}
	page := rec.Body.String()
	mustContain(t, page, "New WebDAV password (shown once)", "WebDAV password set:")
	m := webdavPassRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("password not shown on the page")
	}
	pass := m[1]
	if len(pass) < 32 {
		t.Errorf("password too short: %q", pass)
	}
	// The vault now answers that password (any login name), not others.
	if rec := s.do("GET", "/dav/a.md", "", basicAuthHdr(pass)); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "title: Заметка") {
		t.Errorf("dav with the password = %d", rec.Code)
	}
	if rec := s.do("GET", "/dav/a.md", "", basicAuthHdr("wrong-password")); rec.Code != http.StatusUnauthorized {
		t.Errorf("dav wrong password = %d, want 401", rec.Code)
	}
	if rec := s.get("/dav/a.md"); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("dav without auth = %d, want 401 + challenge", rec.Code)
	}
	// Regenerating replaces the old password.
	rec = s.postForm(t, "/account/webdav/new", url.Values{"csrf": {csrf}, "password": {"very-secret-password-1"}}, adm)
	if rec.Code != http.StatusOK {
		t.Fatalf("webdav/new again = %d", rec.Code)
	}
	m2 := webdavPassRe.FindStringSubmatch(rec.Body.String())
	if m2 == nil || m2[1] == pass {
		t.Fatalf("new password not fresh")
	}
	pass2 := m2[1]
	if rec := s.do("GET", "/dav/a.md", "", basicAuthHdr(pass)); rec.Code != http.StatusUnauthorized {
		t.Errorf("old password still works: %d", rec.Code)
	}
	if rec := s.do("GET", "/dav/a.md", "", basicAuthHdr(pass2)); rec.Code != http.StatusOK {
		t.Errorf("new password = %d", rec.Code)
	}
	// Removing it turns /dav/ off again.
	if rec := s.postForm(t, "/account/webdav/clear", url.Values{"csrf": {csrf}, "password": {"very-secret-password-1"}}, adm); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?ok=webdav_clear" {
		t.Fatalf("webdav/clear = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := s.do("GET", "/dav/a.md", "", basicAuthHdr(pass2)); rec.Code != http.StatusNotFound {
		t.Errorf("dav after clear = %d, want 404", rec.Code)
	}
	mustContain(t, s.get("/account?ok=webdav_clear", adm).Body.String(), "WebDAV password removed", "Create WebDAV password")
	// The POST paths refuse GET.
	if got := s.get("/account/webdav/new", adm).Code; got != http.StatusMethodNotAllowed {
		t.Errorf("GET webdav/new = %d, want 405", got)
	}
}
