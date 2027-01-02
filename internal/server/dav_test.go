package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mimic890/hyperhack/internal/auth"
	"github.com/Mimic890/hyperhack/internal/config"
	"github.com/Mimic890/hyperhack/internal/store"
)

const (
	davPassword = "webdav-password-16"
	davMaxBytes = 1024
)

// setDavPassword gives a fresh PocketBase admin the known davPassword and returns the vault folder.
func setDavPassword(t *testing.T, s *testSite, pb *fakePB) string {
	t.Helper()
	ctx := context.Background()
	pu, err := pb.CreateUser(ctx, "adm@example.com", "very-secret-password-1", "Adm")
	if err != nil {
		t.Fatal(err)
	}
	pb.setRole(pu.ID, store.RoleAdmin)
	if err := s.d.Store.UpsertUser(ctx, store.User{ID: pu.ID, Email: pu.Email, Name: pu.Name, Role: store.RoleAdmin, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	hash := auth.TokenHash([]byte(s.cfg.AuthSecret), "webdav", davPassword)
	if err := s.d.Store.SetWebDAVPassword(ctx, pu.ID, hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	return s.cfg.VaultDir
}

// newDavSite is an accounts-on site with the admin's personal WebDAV password set.
func newDavSite(t *testing.T) (*testSite, string) {
	t.Helper()
	s, pb, _ := accountsSite(t)
	s.cfg.MaxAssetBytes = davMaxBytes
	return s, setDavPassword(t, s, pb)
}

func (s *testSite) dav(method, path, user, pass string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	r := httptest.NewRequest(method, path, rd)
	if user != "" || pass != "" {
		r.SetBasicAuth(user, pass)
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	return rec
}

func TestDavDisabled(t *testing.T) {
	// Accounts on but no personal WebDAV password set: /dav/ answers 404.
	s, _, _ := accountsSite(t)
	for _, path := range []string{"/dav/", "/dav/note.md"} {
		if rec := s.dav("GET", path, "", "", nil, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, rec.Code)
		}
	}
}

func TestDavAuth(t *testing.T) {
	s, _ := newDavSite(t)
	const wwwAuth = `Basic realm="vault", charset="UTF-8"`
	for _, tc := range []struct {
		name, user, pass string
	}{
		{"no credentials", "", ""},
		{"wrong password", "any", "wrong-password"},
		{"empty password", "any", ""},
	} {
		rec := s.dav("PROPFIND", "/dav/", tc.user, tc.pass, nil, map[string]string{"Depth": "0"})
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != wwwAuth {
			t.Errorf("%s: %d %q", tc.name, rec.Code, rec.Header().Get("WWW-Authenticate"))
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
			t.Errorf("%s: body type %q", tc.name, ct)
		}
		if strings.Contains(rec.Body.String(), davPassword) {
			t.Errorf("%s: response leaks the password", tc.name)
		}
	}
	// Any username works; only the password is checked.
	rec := s.dav("PROPFIND", "/dav/", "someone", davPassword, nil, map[string]string{"Depth": "0"})
	if rec.Code != http.StatusMultiStatus {
		t.Errorf("correct password: %d %q", rec.Code, rec.Body.String())
	}
}

func TestDavFiles(t *testing.T) {
	s, vault := newDavSite(t)
	body := []byte("# Note\n\nHello over WebDAV.\n")
	if rec := s.dav("PUT", "/dav/note.md", "any", davPassword, body, nil); rec.Code != http.StatusCreated {
		t.Fatalf("PUT = %d %q", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(vault, "note.md"))
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("vault file = %q, %v", got, err)
	}
	if rec := s.dav("MKCOL", "/dav/sub", "any", davPassword, nil, nil); rec.Code != http.StatusCreated {
		t.Fatalf("MKCOL = %d %q", rec.Code, rec.Body.String())
	}
	move := s.dav("MOVE", "/dav/note.md", "any", davPassword, nil, map[string]string{"Destination": "/dav/sub/note2.md"})
	if move.Code != http.StatusCreated {
		t.Fatalf("MOVE = %d %q", move.Code, move.Body.String())
	}
	if _, err := os.Stat(filepath.Join(vault, "note.md")); !os.IsNotExist(err) {
		t.Errorf("old name still exists: %v", err)
	}
	rec := s.dav("GET", "/dav/sub/note2.md", "any", davPassword, nil, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatalf("GET = %d %q", rec.Code, rec.Body.String())
	}
	if rec := s.dav("DELETE", "/dav/sub/note2.md", "any", davPassword, nil, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %q", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(vault, "sub", "note2.md")); !os.IsNotExist(err) {
		t.Errorf("deleted file still exists: %v", err)
	}
	// A chunked upload within the limit still works and keeps its 201 reply.
	r := httptest.NewRequest("PUT", "/dav/chunked.md", bytes.NewReader([]byte("fits")))
	r.ContentLength = -1
	r.SetBasicAuth("any", davPassword)
	rec = httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusCreated {
		t.Fatalf("chunked PUT = %d %q", rec.Code, rec.Body.String())
	}
	if got, err := os.ReadFile(filepath.Join(vault, "chunked.md")); err != nil || string(got) != "fits" {
		t.Errorf("chunked file = %q, %v", got, err)
	}
}

func TestDavTraversal(t *testing.T) {
	s, vault := newDavSite(t)
	parent := filepath.Dir(vault)
	if err := os.WriteFile(filepath.Join(parent, "secret.txt"), []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/dav/../secret.txt", "/dav/..%2fsecret.txt", "/dav/%2e%2e/secret.txt"} {
		rec := s.dav("GET", path, "any", davPassword, nil, nil)
		if strings.Contains(rec.Body.String(), "top secret") {
			t.Errorf("GET %s read outside the vault: %d", path, rec.Code)
		}
	}
	for _, path := range []string{"/dav/../escape.md", "/dav/..%2fescape.md", "/dav/%2e%2e/escape.md"} {
		s.dav("PUT", path, "any", davPassword, []byte("escaped"), nil)
		if _, err := os.Stat(filepath.Join(parent, "escape.md")); !os.IsNotExist(err) {
			t.Fatalf("PUT %s created a file outside the vault: %v", path, err)
		}
	}
}

func TestDavMaxAssetBytes(t *testing.T) {
	s, vault := newDavSite(t)
	big := bytes.Repeat([]byte("x"), davMaxBytes+1)
	if rec := s.dav("PUT", "/dav/big.md", "any", davPassword, big, nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized PUT = %d, want 413", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(vault, "big.md")); !os.IsNotExist(err) {
		t.Errorf("oversized upload was written: %v", err)
	}
	// Without a Content-Length (chunked upload) webdav fails the copy with 405; the
	// handler still has to answer 413 and remove the partial file.
	r := httptest.NewRequest("PUT", "/dav/big-chunked.md", bytes.NewReader(big))
	r.ContentLength = -1
	r.SetBasicAuth("any", davPassword)
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized chunked PUT = %d, want 413", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(vault, "big-chunked.md")); !os.IsNotExist(err) {
		t.Errorf("oversized chunked upload left a partial file: %v", err)
	}
	// The same over-limit chunked PUT must not touch an existing file.
	if rec := s.dav("PUT", "/dav/keep.md", "any", davPassword, []byte("keep me"), nil); rec.Code != http.StatusCreated {
		t.Fatalf("PUT keep.md = %d %q", rec.Code, rec.Body.String())
	}
	r = httptest.NewRequest("PUT", "/dav/keep.md", bytes.NewReader(big))
	r.ContentLength = -1
	r.SetBasicAuth("any", davPassword)
	rec = httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized PUT over an existing file = %d, want 413", rec.Code)
	}
	if got, err := os.ReadFile(filepath.Join(vault, "keep.md")); err != nil || string(got) != "keep me" {
		t.Errorf("existing file after failed PUT = %q, %v; want %q", got, err, "keep me")
	}
	entries, err := os.ReadDir(vault)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".dav-") {
			t.Errorf("leftover upload temp %q", e.Name())
		}
	}
}

func TestDavRateLimit(t *testing.T) {
	s, pb, _ := accountsSite(t, func(c *config.Config) { c.RateDav = config.Rate{N: 1, Per: time.Minute} })
	setDavPassword(t, s, pb)
	if rec := s.dav("GET", "/dav/", "", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("first request = %d, want 401", rec.Code)
	}
	if rec := s.dav("GET", "/dav/", "", "", nil, nil); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("second request = %d %q, want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}
}
