package vault

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func TestSavePostAndOverwrite(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{})
	ctx := context.Background()
	src := post("Hello", "2026-11-03", "slug: hello\n")
	if err := v.SavePost(ctx, "hello.md", src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "hello.md"))
	if err != nil || !bytes.Equal(got, src) {
		t.Fatalf("saved file = %q, %v", got, err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "hello.md")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v", fi, err)
	}
	if p := v.Index().Get("hello"); p == nil || p.Title != "Hello" {
		t.Fatalf("post after save = %+v", p)
	}

	src2 := post("Hello Again", "2026-11-03", "slug: hello\n")
	if err := v.SavePost(ctx, "hello.md", src2); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(dir, "hello.md"))
	if err != nil || !bytes.Equal(got, src2) {
		t.Fatalf("overwritten file = %q, %v", got, err)
	}
	if p := v.Index().Get("hello"); p == nil || p.Title != "Hello Again" {
		t.Fatalf("post after overwrite = %+v", p)
	}
}

func TestSavePostRefusals(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{MaxPostBytes: 64})
	ctx := context.Background()
	if err := v.SavePost(ctx, "big.md", bytes.Repeat([]byte("x"), 65)); err == nil {
		t.Error("oversized post was accepted")
	}
	src := post("T", "2026-11-03", "slug: t\n")
	for _, key := range []string{"../x.md", "assets/a.md", "home.md", "sub/x.md"} {
		if err := v.SavePost(ctx, key, src); err == nil {
			t.Errorf("SavePost(%q) accepted", key)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("refused saves left files: %v", entries)
	}
}

func TestDeletePostTrash(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{})
	ctx := context.Background()
	src := post("Bye", "2026-11-03", "slug: bye\n")
	if err := v.SavePost(ctx, "bye.md", src); err != nil {
		t.Fatal(err)
	}
	first, err := v.DeletePost(ctx, "bye.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, ".trash/") || !strings.HasSuffix(first, "-bye.md") {
		t.Errorf("trash key = %q", first)
	}
	if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(first))); err != nil || !bytes.Equal(got, src) {
		t.Errorf("trashed file = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bye.md")); !os.IsNotExist(err) {
		t.Errorf("post still in vault, err = %v", err)
	}
	if v.Index().Get("bye") != nil {
		t.Error("deleted post still in index")
	}

	if err := v.SavePost(ctx, "bye.md", post("Bye 2", "2026-11-04", "slug: bye\n")); err != nil {
		t.Fatal(err)
	}
	second, err := v.DeletePost(ctx, "bye.md")
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Errorf("second delete reused trash key %q", second)
	}
	for _, key := range []string{first, second} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(key))); err != nil {
			t.Errorf("trash file %s: %v", key, err)
		}
	}

	write(t, dir, "assets/pic.png", pngBytes(t, 1, 1))
	if _, err := v.DeletePost(ctx, "assets/pic.png"); err == nil {
		t.Error("asset deletion accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "pic.png")); err != nil {
		t.Errorf("asset touched: %v", err)
	}
}

func TestSaveAsset(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{})
	ctx := context.Background()
	first := pngBytes(t, 2, 2)
	key, err := v.SaveAsset(ctx, "My Photo.PNG", bytes.NewReader(first))
	if err != nil {
		t.Fatal(err)
	}
	if key != "assets/my-photo.png" {
		t.Errorf("key = %q", key)
	}
	got, err := os.ReadFile(filepath.Join(dir, "assets", "my-photo.png"))
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("saved asset = %q, %v", got, err)
	}
	second := pngBytes(t, 3, 3)
	key2, err := v.SaveAsset(ctx, "My Photo.PNG", bytes.NewReader(second))
	if err != nil {
		t.Fatal(err)
	}
	if key2 != "assets/my-photo-2.png" {
		t.Errorf("second key = %q", key2)
	}
	got, err = os.ReadFile(filepath.Join(dir, "assets", "my-photo-2.png"))
	if err != nil || !bytes.Equal(got, second) {
		t.Fatalf("second asset = %q, %v", got, err)
	}
	if _, err := v.SaveAsset(ctx, "evil.exe", strings.NewReader("MZ")); err == nil {
		t.Error("executable upload accepted")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Errorf("leftover upload temp %q", e.Name())
		}
	}
}

func TestSaveAssetLimits(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{MaxAssetBytes: 16})
	ctx := context.Background()
	if _, err := v.SaveAsset(ctx, "big.png", bytes.NewReader(bytes.Repeat([]byte{1}, 17))); err == nil {
		t.Error("oversized asset accepted")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("failed upload left files: %v", entries)
	}
	if _, err := v.SaveAsset(ctx, "ok.png", bytes.NewReader(bytes.Repeat([]byte{1}, 16))); err != nil {
		t.Errorf("asset at the limit refused: %v", err)
	}

	fullDir := t.TempDir()
	write(t, fullDir, "a.md", post("A", "2026-11-03", "slug: a\n"))
	full := newTestVault(t, fullDir, Options{MaxObjects: 1})
	if err := full.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := full.SaveAsset(ctx, "x.png", bytes.NewReader(pngBytes(t, 1, 1))); err == nil {
		t.Error("asset accepted with vault at MaxObjects")
	}
	if _, err := os.Stat(filepath.Join(fullDir, "assets", "x.png")); !os.IsNotExist(err) {
		t.Errorf("full vault got an asset, err = %v", err)
	}
}

func TestSaveAssetConcurrent(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{})
	ctx := context.Background()
	const n = 8
	keys := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			keys[i], errs[i] = v.SaveAsset(ctx, "same.png", strings.NewReader(fmt.Sprintf("upload-%d", i)))
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range n {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if seen[keys[i]] {
			t.Errorf("two uploads got the same key %q", keys[i])
		}
		seen[keys[i]] = true
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(keys[i])))
		if want := fmt.Sprintf("upload-%d", i); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", keys[i], got, err, want)
		}
	}
	if !strings.HasPrefix(keys[n-1], "assets/same") {
		t.Errorf("last key = %q", keys[n-1])
	}
}

func TestSaveAssetMaxObjectsConcurrent(t *testing.T) {
	dir := t.TempDir()
	v := newTestVault(t, dir, Options{MaxObjects: 2})
	ctx := context.Background()
	const n = 8
	var wg sync.WaitGroup
	var ok atomic.Int64
	for i := range n {
		wg.Go(func() {
			if _, err := v.SaveAsset(ctx, fmt.Sprintf("up%d.png", i), strings.NewReader("x")); err == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 2 {
		t.Errorf("uploads accepted = %d with MaxObjects 2", ok.Load())
	}
}

func TestReadRawPostAndHome(t *testing.T) {
	dir := t.TempDir()
	postSrc := post("Hello", "2026-11-03", "slug: hello\n")
	homeSrc := []byte("---\nblocks:\n  - type: intro\n    text: Hi\n---\n")
	write(t, dir, "hello.md", postSrc)
	write(t, dir, "home.md", homeSrc)
	write(t, dir, "assets/pic.png", pngBytes(t, 1, 1))
	v := newTestVault(t, dir, Options{})
	if got, err := v.Read("hello.md"); err != nil || !bytes.Equal(got, postSrc) {
		t.Errorf("Read(post) = %q, %v", got, err)
	}
	if got, err := v.Read("home.md"); err != nil || !bytes.Equal(got, homeSrc) {
		t.Errorf("Read(home) = %q, %v", got, err)
	}
	for _, key := range []string{"assets/pic.png", "missing.md", "../x.md"} {
		if _, err := v.Read(key); err == nil {
			t.Errorf("Read(%q) accepted", key)
		}
	}
}

func TestPostsOrder(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "future.md", post("Future", "2027-01-01", "slug: future\n"))
	write(t, dir, "new.md", post("New", "2026-12-20", "slug: new\n"))
	write(t, dir, "draft.md", post("Draft", "2026-12-15", "slug: draft\ndraft: true\n"))
	write(t, dir, "b.md", post("B", "2026-12-10", "slug: b\n"))
	write(t, dir, "a.md", post("A", "2026-12-10", "slug: a\n"))
	write(t, dir, "old.md", post("Old", "2026-11-01", "slug: old\n"))
	write(t, dir, "z-draft.md", post("Z Draft", "", "slug: zdraft\ndraft: true\n"))
	write(t, dir, "a-draft.md", []byte("---\ntitle: A Draft\nslug: adraft\ndraft: true\n---\n\nHello\n"))

	v := newTestVault(t, dir, Options{})
	v.now = func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	if err := v.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range v.Posts() {
		got = append(got, p.Key)
	}
	want := []string{"future.md", "new.md", "draft.md", "a.md", "b.md", "old.md", "a-draft.md", "z-draft.md"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Posts order = %v, want %v", got, want)
	}
	ix := v.Index()
	for _, slug := range []string{"future", "draft", "zdraft", "adraft"} {
		if ix.Get(slug) != nil {
			t.Errorf("%s must not be in the index", slug)
		}
	}
	for _, slug := range []string{"new", "a", "b", "old"} {
		if ix.Get(slug) == nil {
			t.Errorf("%s missing from the index", slug)
		}
	}
}

func TestScheduledPublish(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "soon.md", post("Soon", "2026-12-29T13:00", "slug: soon\n"))
	write(t, dir, "later.md", post("Later", "2026-12-29T14:00", "slug: later\n"))
	write(t, dir, "now.md", post("Now", "2026-12-29T12:00", "slug: now\n"))
	v := newTestVault(t, dir, Options{})
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	v.now = func() time.Time { return now }
	ctx := context.Background()
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("now") == nil {
		t.Error("current post missing")
	}
	if v.Index().Get("soon") != nil || v.Index().Get("later") != nil {
		t.Error("future post visible early")
	}

	now = time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("soon") == nil {
		t.Error("due post missing after Sync")
	}
	if v.Index().Get("later") != nil {
		t.Error("later post visible early")
	}
	if got, want := v.dueAt.Load(), time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC).UnixNano(); got != want {
		t.Errorf("due = %d, want %d", got, want)
	}

	now = time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)
	if err := v.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v.Index().Get("later") == nil {
		t.Error("last due post missing after Sync")
	}
	if got := v.dueAt.Load(); got != 0 {
		t.Errorf("due = %d, want cleared", got)
	}
}
