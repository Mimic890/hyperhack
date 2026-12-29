package vault

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mimic890/hyperhack/internal/content"
)

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// newTestVault makes a vault over dir with the default test limits.
func newTestVault(t *testing.T, dir string, opts Options) *Vault {
	t.Helper()
	if opts.MaxPostBytes == 0 {
		opts.MaxPostBytes = 1 << 20
	}
	if opts.MaxAssetBytes == 0 {
		opts.MaxAssetBytes = 1 << 20
	}
	if opts.MaxObjects == 0 {
		opts.MaxObjects = 100
	}
	r := content.NewRenderer("en")
	v := New(dir, r, opts, discard())
	r.ImageSize = v.ImageSize
	r.Thumb = func(key, size string) string { return "/thumb/" + size + "/" + key + "?v=1" }
	return v
}

func write(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func post(title, date string, extra string) []byte {
	return []byte("---\ntitle: " + title + "\ndate: " + date + "\n" + extra + "---\n\nHello **world**\n")
}

// pngBytes returns a plain w×h PNG, unique per size so rewrites change the file.
func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLoadsPostsHomeAndIgnoresHidden(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "hello.md", post("Hello", "2026-11-03", "slug: hello\n"))
	write(t, dir, "draft.md", post("Draft", "2026-11-04", "slug: draft\ndraft: true\n"))
	write(t, dir, "bad.md", []byte("no frontmatter"))
	write(t, dir, ".trash/old.md", post("Old", "2026-01-01", "slug: old\n"))
	write(t, dir, "_drafts/wip.md", post("WIP", "2026-01-01", "slug: wip\n"))
	write(t, dir, ".hidden.md", post("Hidden", "2026-01-01", "slug: hidden\n"))
	write(t, dir, "assets/logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="20"></svg>`))
	write(t, dir, "assets/note.txt", []byte("not an asset"))
	write(t, dir, "home.md", []byte("---\nblocks:\n  - type: intro\n    text: Hi\n---\n"))

	v := newTestVault(t, dir, Options{})
	if err := v.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	ix := v.Index()
	if ix == nil {
		t.Fatal("no index after Sync")
	}
	if ix.Get("hello") == nil {
		t.Fatalf("hello missing, posts = %v", ix.Posts())
	}
	for _, slug := range []string{"draft", "old", "wip", "hidden"} {
		if ix.Get(slug) != nil {
			t.Errorf("%s must not be in the index", slug)
		}
	}
	if len(ix.Home) != 1 || ix.Home[0].Type != content.BlockIntro {
		t.Errorf("home = %+v", ix.Home)
	}
	if ix.Logo.Light != LogoKey {
		t.Errorf("legacy logo fallback = %q, want %q", ix.Logo.Light, LogoKey)
	}
	if st := v.Stats(); st.Files != 5 || st.LastSuccess == 0 { // hello, draft, bad, home, logo
		t.Errorf("stats = %+v, want 5 files", st)
	}
}

func TestSyncPicksUpAddChangeAndRemove(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.md", post("A", "2026-11-03", "slug: a\n"))
	v := newTestVault(t, dir, Options{})
	ctx := context.Background()
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("a") == nil {
		t.Fatal("a missing")
	}

	write(t, dir, "b.md", post("B", "2026-11-04", "slug: b\n"))
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("b") == nil {
		t.Fatalf("b missing after Sync, posts = %v", v.Index().Posts())
	}

	write(t, dir, "a.md", post("A2", "2026-11-03", "slug: a\n"))
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := v.Index().Get("a"); got == nil || got.Title != "A2" {
		t.Fatalf("changed post = %+v", got)
	}

	if err := os.Remove(filepath.Join(dir, "b.md")); err != nil {
		t.Fatal(err)
	}
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("b") != nil {
		t.Fatal("removed post still in the index")
	}
}

func TestWatcherReactsToNewFilesAndFolders(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.md", post("A", "2026-11-03", "slug: a\n"))
	v := newTestVault(t, dir, Options{Debounce: 20 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	var ready atomic.Bool
	go func() { done <- v.Run(ctx, &ready) }()
	waitFor(t, func() bool { return ready.Load() && v.Index() != nil })

	write(t, dir, "b.md", post("B", "2026-11-04", "slug: b\n"))
	waitFor(t, func() bool { return v.Index().Get("b") != nil })

	// A folder made after start must be watched too.
	write(t, dir, "sub/c.md", post("C", "2026-11-05", "slug: c\n"))
	waitFor(t, func() bool { return v.Index().Get("c") != nil })

	if err := os.Remove(filepath.Join(dir, "sub", "c.md")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return v.Index().Get("c") == nil })

	// Hidden folders are ignored, so their changes never land in the index.
	write(t, dir, ".obsidian/x.md", post("X", "2026-11-06", "slug: x\n"))
	time.Sleep(80 * time.Millisecond)
	if v.Index().Get("x") != nil {
		t.Fatal("hidden folder content reached the index")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop on cancel")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestSkipsTooLargePost(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "big.md", post("Big", "2026-11-03", "slug: big\ndescription: "+strings.Repeat("x", 900)+"\n"))
	write(t, dir, "ok.md", post("OK", "2026-11-04", "slug: ok\n"))
	v := newTestVault(t, dir, Options{MaxPostBytes: 300})
	if err := v.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("big") != nil {
		t.Fatal("post over MAX_POST_BYTES was kept")
	}
	if v.Index().Get("ok") == nil {
		t.Fatal("ok post missing")
	}
}

func TestCoverSizeUpdatesWhenAssetChanges(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "assets/pic.png", pngBytes(t, 1, 1))
	write(t, dir, "p.md", post("P", "2026-11-03", "slug: p\ncover: assets/pic.png\n"))
	v := newTestVault(t, dir, Options{})
	ctx := context.Background()
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if p := v.Index().Get("p"); p == nil || p.CoverW != 1 || p.CoverH != 1 {
		t.Fatalf("cover = %+v", v.Index().Get("p"))
	}

	write(t, dir, "assets/pic.png", pngBytes(t, 2, 3))
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if p := v.Index().Get("p"); p == nil || p.CoverW != 2 || p.CoverH != 3 {
		t.Fatalf("cover after asset change = %+v", v.Index().Get("p"))
	}
}

func TestImageSize(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "assets/a.png", pngBytes(t, 7, 5))
	write(t, dir, "assets/b.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 80"></svg>`))
	write(t, dir, "assets/c.txt", []byte("text"))
	v := newTestVault(t, dir, Options{})
	for key, want := range map[string][2]int{
		"assets/a.png": {7, 5}, "assets/b.svg": {120, 80}, "assets/c.txt": {0, 0}, "assets/missing.png": {0, 0},
	} {
		w, h := v.ImageSize(key)
		if w != want[0] || h != want[1] {
			t.Errorf("%s = %dx%d, want %dx%d", key, w, h, want[0], want[1])
		}
	}
}

func TestSyncMissingFolderErrors(t *testing.T) {
	v := newTestVault(t, filepath.Join(t.TempDir(), "nope"), Options{})
	if err := v.Sync(context.Background()); err == nil {
		t.Fatal("Sync on a missing folder must fail")
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestChangedURLs(t *testing.T) {
	r := content.NewRenderer("en")
	mk := func(key, title, date, body string) *content.Post {
		p, err := r.Parse(key, []byte("---\ntitle: "+title+"\ndate: "+date+"\nslug: "+strings.TrimSuffix(key, ".md")+"\n---\n\n"+body+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	oldIx := content.NewIndex([]*content.Post{mk("a.md", "A", "2026-11-01", "one"), mk("b.md", "B", "2026-11-02", "two")}, discard())
	curIx := content.NewIndex([]*content.Post{mk("a.md", "A", "2026-11-01", "changed"), mk("c.md", "C", "2026-11-03", "three")}, discard())
	v := newTestVault(t, t.TempDir(), Options{SiteURL: mustURL("https://example.com")})
	got := strings.Join(v.changedURLs(oldIx, curIx), ",")
	if !strings.Contains(got, "https://example.com/posts/a") || !strings.Contains(got, "https://example.com/posts/c") || !strings.Contains(got, "https://example.com/posts/b") {
		t.Errorf("changedURLs = %s", got)
	}
	if len(v.changedURLs(oldIx, oldIx)) != 0 {
		t.Errorf("unchanged index gave URLs: %v", v.changedURLs(oldIx, oldIx))
	}
}
