package server

import (
	"bytes"
	"html/template"
	"image"
	"image/png"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mimic890/hyperhack/internal/content"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// assetSite builds a site whose published post references some assets; the rest
// are draft-only, unreferenced or not assets at all.
func assetSite(t *testing.T) *testSite {
	t.Helper()
	vault := t.TempDir()
	img := string(pngBytes(t))
	for name, body := range map[string]string{
		"assets/a.png":        img,
		"assets/my photo.png": img,
		"assets/t.png":        img,
		"assets/cover.png":    img,
		"assets/logo.svg":     `<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>`,
		"assets/og.png":       img,
		"assets/draft.png":    img,
		"assets/unused.png":   img,
		"assets/x.svg":        `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"assets/note.md":      "# private",
		"assets/x.html":       "<script>alert(1)</script>",
		"assets/.tmp-1":       "partial",
		"hello.md":            "# post",
		".hyperhack.json":     "{}",
	} {
		p := filepath.Join(vault, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(vault, "assets", "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(vault, "assets", "dir.png"), 0o755); err != nil {
		t.Fatal(err)
	}

	posts := []*content.Post{
		{
			Key: "p.md", Slug: "p", Title: "P", Date: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			Lang: "en", Words: 10, Cover: "assets/cover.png",
			HTML: template.HTML(`<p><img src="/assets/a.png"></p>
<p><img src="/assets/my%20photo.png"></p>
<p><img srcset="/thumb/s/assets/t.png 480w"></p>
<img src="/assets/x.svg"><img src="/assets/link.png"><img src="/assets/dir.png"><img src="/assets/missing.png">`),
		},
		{
			Key: "draft.md", Slug: "draft", Title: "Draft", Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
			Lang: "en", Words: 10, Draft: true, HTML: template.HTML(`<img src="/assets/draft.png">`),
		},
	}
	ix := content.NewIndex(posts, slog.New(slog.DiscardHandler))
	ix.AllowAssets("assets/logo.svg")
	cfg := testConfig()
	cfg.VaultDir = vault
	cfg.DataDir = filepath.Join(t.TempDir(), "data")
	cfg.DefaultOGImage = "assets/og.png"
	return newSite(t, cfg, ix)
}

func TestAssetsAllowlist(t *testing.T) {
	s := assetSite(t)
	for path, wantType := range map[string]string{
		"/assets/a.png":          "image/png",
		"/assets/my%20photo.png": "image/png",
		"/assets/t.png":          "image/png",
		"/assets/cover.png":      "image/png",
		"/assets/logo.svg":       "image/svg+xml",
		"/assets/og.png":         "image/png",
		"/assets/x.svg":          "image/svg+xml",
	} {
		rec := s.get(path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d", path, rec.Code)
			continue
		}
		if got := rec.Header().Get("Content-Type"); got != wantType {
			t.Errorf("%s type = %q", path, got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != assetCSP {
			t.Errorf("%s CSP = %q", path, got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s nosniff = %q", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=300" {
			t.Errorf("%s cache = %q", path, got)
		}
	}

	for _, path := range []string{
		"/assets/draft.png", "/assets/unused.png",
		"/assets/note.md", "/assets/x.html", "/assets/.tmp-1", "/assets/", "/assets/missing.png",
		"/assets/link.png", "/assets/dir.png", "/hello.md", "/.hyperhack.json",
		"/assets/..%2fhello.md", "/assets/%2e%2e/.hyperhack.json",
	} {
		rec := s.get(path)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMovedPermanently && rec.Code != http.StatusTemporaryRedirect {
			t.Errorf("%s = %d, want 404", path, rec.Code)
		}
		if body := rec.Body.String(); body == "secret" || body == "{}" || body == "# post" {
			t.Errorf("%s leaked %q", path, body)
		}
	}
}

func TestAssetsWithoutIndex(t *testing.T) {
	s := newSite(t, testConfig(), nil)
	if got := s.get("/assets/a.png").Code; got != http.StatusNotFound {
		t.Errorf("assets without index = %d, want 404", got)
	}
}

func TestAssetsAllowlistThumb(t *testing.T) {
	s := assetSite(t)
	rec := s.get("/thumb/s/assets/t.png")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" {
		t.Errorf("referenced thumb = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, path := range []string{"/thumb/s/assets/unused.png", "/thumb/s/assets/draft.png"} {
		if got := s.get(path).Code; got != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, got)
		}
	}
}

// TestCSPUpgradeOnlyDroppedInDevMode: production always sends upgrade-insecure-requests;
// a dev site with a plain http SITE_URL drops it.
func TestCSPUpgradeOnlyDroppedInDevMode(t *testing.T) {
	for _, c := range []struct {
		dev, https, want bool
	}{{false, true, true}, {true, true, true}, {true, false, false}} {
		cfg := testConfig()
		cfg.DevMode = c.dev
		if !c.https {
			cfg.SiteURL = &url.URL{Scheme: "http", Host: "127.0.0.1:8080"}
		}
		h := New(slog.New(slog.DiscardHandler), cfg, testDeps(t, func() *content.Index { return nil }))
		got := strings.Contains(do(h, "GET", "/healthz").Header().Get("Content-Security-Policy"), "upgrade-insecure-requests")
		if got != c.want {
			t.Errorf("dev %v, https %v: upgrade = %v", c.dev, c.https, got)
		}
	}
}
