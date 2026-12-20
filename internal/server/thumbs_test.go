package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gen2brain/webp"

	"github.com/Mimic890/hyperhack/internal/config"
	"github.com/Mimic890/hyperhack/internal/content"
)

// coverSite is a site whose vault holds assets/cover.png (1000×600) and a text file,
// with the cover set on a single post.
func coverSite(t *testing.T) (*testSite, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := testConfig()
	cfg.VaultDir = filepath.Join(dir, "vault")
	cfg.DataDir = filepath.Join(dir, "data")
	if err := os.MkdirAll(filepath.Join(cfg.VaultDir, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	src := image.NewRGBA(image.Rect(0, 0, 1000, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 1000; x++ {
			src.Set(x, y, color.RGBA{uint8(x / 4), uint8(y / 4), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.VaultDir, "assets", "cover.png"), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.VaultDir, "assets", "notes.txt"), []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := content.NewRenderer("en")
	r.ImageSize = func(string) (int, int) { return 1000, 600 }
	post, err := r.Parse("p.md", []byte("---\ntitle: P\ndate: 2026-11-01\ncover: assets/cover.png\n---\nBody.\n"))
	if err != nil {
		t.Fatal(err)
	}
	return newSite(t, cfg, content.NewIndex([]*content.Post{post}, slog.New(slog.DiscardHandler))), cfg
}

func TestThumb(t *testing.T) {
	s, cfg := coverSite(t)
	page := s.get("/posts/p").Body.String()
	mustContain(t, page, `/thumb/s/assets/cover.png?v=`, ` 480w, `, ` 1600w" sizes="100vw"`)
	m := regexp.MustCompile(`srcset="([^"]+) 480w`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no srcset in the banner:\n%s", page)
	}
	thumbURL := m[1]
	rec := s.get(thumbURL)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("thumb: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("cache-control = %q", got)
	}
	body := rec.Body.Bytes()
	if !bytes.HasPrefix(body, []byte("RIFF")) || !bytes.Contains(body[:min(16, len(body))], []byte("WEBP")) {
		t.Fatalf("not a WebP file: %q", body[:min(16, len(body))])
	}
	img, err := webp.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 480 || b.Dy() != 288 {
		t.Errorf("thumb size = %dx%d, want 480x288", b.Dx(), b.Dy())
	}
	// One WebP copy is cached under DATA_DIR/thumbs.
	ents, err := os.ReadDir(filepath.Join(cfg.DataDir, "thumbs"))
	if err != nil || len(ents) != 1 || !strings.HasSuffix(ents[0].Name(), ".webp") {
		t.Errorf("cache dir: %v %v", ents, err)
	}
	// The version in the URL allows a 304 on revalidation.
	r := httptest.NewRequest("GET", thumbURL, nil)
	r.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	rr := httptest.NewRecorder()
	s.h.ServeHTTP(rr, r)
	if rr.Code != http.StatusNotModified {
		t.Errorf("revalidate = %d, want 304", rr.Code)
	}
	// Without ?v the copy is cached briefly but still served.
	plain := strings.Split(thumbURL, "?")[0]
	if rec := s.get(plain); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=300" {
		t.Errorf("plain url: %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

func TestThumbNotFound(t *testing.T) {
	s, _ := coverSite(t)
	for _, p := range []string{
		"/thumb/x/assets/cover.png?v=1", // unknown size
		"/thumb/s/assets/missing.png",   // no such asset
		"/thumb/s/assets/notes.txt",     // not an image
		"/thumb/s/elsewhere/cover.png",  // not under assets/
	} {
		if rec := s.get(p); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, rec.Code)
		}
	}
}

// URL points at the small copy for a readable image and falls back to the asset otherwise.
func TestThumbURL(t *testing.T) {
	_, cfg := coverSite(t)
	th := newThumbs(cfg.VaultDir, cfg.DataDir)
	if u := th.URL("assets/cover.png", "s"); !strings.HasPrefix(u, "/thumb/s/assets/cover.png?v=") {
		t.Errorf("url = %q", u)
	}
	if got := th.URL("assets/notes.txt", "s"); got != "/assets/notes.txt" {
		t.Errorf("non-image = %q", got)
	}
	if got := th.URL("assets/cover.png", "x"); got != "/assets/cover.png" {
		t.Errorf("unknown size = %q", got)
	}
	if got := th.URL("assets/none.png", "s"); got != "/assets/none.png" {
		t.Errorf("missing = %q", got)
	}
}
