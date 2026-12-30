package server

import (
	"context"
	"encoding/json"
	"html/template"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mimic890/hyperhack/internal/config"
	"github.com/Mimic890/hyperhack/internal/content"
	"github.com/Mimic890/hyperhack/internal/store"
	"github.com/Mimic890/hyperhack/internal/vault"
)

func testConfig() *config.Config {
	u, _ := url.Parse("https://example.com")
	private, _ := config.ParsePrefixes("127.0.0.0/8,10.0.0.0/8,192.0.2.0/24")
	lots := config.Rate{N: 1000, Per: time.Minute}
	return &config.Config{
		SiteName: "Test <Blog>", SiteURL: u, DefaultLang: "en", ReadingWPM: 200, PageSize: 2, PrefetchAhead: 3,
		AltchaHMACKey: "0123456789abcdef0123456789abcdef", VisitorSecret: "visitor-secret-visitor-secret-32b",
		AltchaExpires: 5 * time.Minute, AltchaMaxNumber: 1000, PopularDays: 30,
		RateVote: lots, RateBeacon: lots, RateSearch: lots, RateReindex: lots, RateDav: lots, MetricsAllow: private,
	}
}

// testDeps returns working dependencies with a fresh SQLite store.
func testDeps(t *testing.T, index func() *content.Index) Deps {
	t.Helper()
	st, err := store.Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ready := new(atomic.Bool)
	ready.Store(true)
	return Deps{Ready: ready, Index: index, Store: st, SyncStats: func() vault.Stats { return vault.Stats{Files: 3} }}
}

func testIndex(n int) *content.Index {
	var posts []*content.Post
	for i := range n {
		posts = append(posts, &content.Post{
			Key: string(rune('a'+i)) + ".md", Slug: "post-" + string(rune('a'+i)), Title: "Post " + string(rune('A'+i)),
			Date: time.Date(2026, 11, 1+i, 0, 0, 0, 0, time.UTC), Lang: "en", Words: 450, HTML: "<p>body</p>",
		})
	}
	posts = append(posts, &content.Post{
		Key: "x.md", Slug: "xss", Title: `<script>alert(1)</script>`, Description: `"><img src=x onerror=alert(1)>`,
		Date: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Updated: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC),
		Lang: "ru", Cover: "assets/covers/a b#c.webp", Words: 10, HTML: template.HTML("<p>Привет</p>"),
	})
	return content.NewIndex(posts, slog.New(slog.DiscardHandler))
}

type testSite struct {
	h   http.Handler
	idx atomic.Pointer[content.Index]
	d   Deps
	cfg *config.Config
}

func newSite(t *testing.T, cfg *config.Config, ix *content.Index) *testSite {
	t.Helper()
	s := &testSite{}
	s.idx.Store(ix)
	s.d = testDeps(t, s.idx.Load)
	s.h = New(slog.New(slog.DiscardHandler), cfg, s.d)
	return s
}

func (s *testSite) get(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	return rec
}

func mustContain(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func TestI18nKeysMatch(t *testing.T) {
	keys := map[string][]string{}
	for _, l := range langs {
		b, err := webFS.ReadFile("web/i18n/" + l + ".json")
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		keys[l] = slices.Sorted(maps.Keys(m))
	}
	// Only Russian has a "few" plural form.
	keys["ru"] = slices.DeleteFunc(keys["ru"], func(k string) bool { return strings.HasSuffix(k, "_few") })
	if !slices.Equal(keys["en"], keys["ru"]) {
		t.Errorf("en and ru keys differ:\nen %v\nru %v", keys["en"], keys["ru"])
	}
}

func TestHome(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(4)) // 5 posts: one featured, the rest 2 per page
	rec := s.get("/")
	body := rec.Body.String()
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("home = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	mustContain(t, body, `<html lang="en">`, "Test &lt;Blog&gt;", `<h1 class="sr">Test &lt;Blog&gt;</h1>`,
		`<article class="featured border-glow-card">`, `<h2><a href="/posts/post-d">Post D</a></h2>`, `<time datetime="2026-11-04">November 4, 2026</time>`,
		`<h3><a href="/posts/post-c">Post C</a></h3>`, `<time datetime="2026-11-03">November 3</time>`, `<h2 class="year">2026 <span class="n">4 posts</span></h2>`,
		"3 min read", "Page 1 of 2", `href="/?page=2"`,
		`<svg class="logo"`, `name="back" value="/"`, `popovertarget="lang-menu"`, `aria-current="true">English`)
	for _, no := range []string{"Post A", `<a class="specular-button" href="https://github.com`, `id="search"`, `<h3><a href="/posts/post-d"`} {
		if strings.Contains(body, no) {
			t.Errorf("page 1 has %q", no)
		}
	}

	body = s.get("/?page=2").Body.String()
	mustContain(t, body, "&lt;script&gt;", "&#34;&gt;&lt;img src=x", `rel="prev" href="/"`, "Page 2 of 2", `<h3><a href="/posts/post-a">`, `<h2 class="year">2026 <span class="n">4 posts</span></h2>`)
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") {
		t.Error("frontmatter not escaped")
	}
	for _, no := range []string{`class="featured"`, `class="top-tags"`, "post-d"} {
		if strings.Contains(body, no) {
			t.Errorf("page 2 has %q", no)
		}
	}
	for _, bad := range []string{"/?page=1", "/?page=3", "/?page=0", "/?page=abc", "/?page=-1"} {
		if got := s.get(bad).Code; got != 404 {
			t.Errorf("%s = %d, want 404", bad, got)
		}
	}
}

// homeSite is a site whose main page has these blocks, parsed from home.md.
func homeSite(t *testing.T, blocks string, ix *content.Index) *testSite {
	t.Helper()
	parsed, problems := content.ParseHome([]byte("---\nblocks:\n" + blocks + "---\n"))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	ix.Home = parsed
	return newSite(t, testConfig(), ix)
}

func TestHomeBlocks(t *testing.T) {
	tagged := func() *content.Index {
		var posts []*content.Post
		for i, y := range []int{2026, 2026, 2025} {
			posts = append(posts, &content.Post{
				Key: string(rune('a'+i)) + ".md", Slug: "p" + string(rune('a'+i)), Title: "P" + string(rune('A'+i)), Lang: "en", Words: 10,
				Date: time.Date(y, 3, 1+i, 0, 0, 0, 0, time.UTC), Tags: []string{"go", "t" + string(rune('a'+i))}, Cover: "assets/c.png", CoverW: 800, CoverH: 600,
			})
		}
		return content.NewIndex(posts, slog.New(slog.DiscardHandler))
	}
	inOrder := func(t *testing.T, body string, want ...string) {
		t.Helper()
		at := 0
		for _, w := range want {
			i := strings.Index(body[at:], w)
			if i < 0 {
				t.Fatalf("missing %q after byte %d", w, at)
			}
			at += i
		}
	}

	t.Run("order and intro", func(t *testing.T) {
		s := homeSite(t, "  - {type: tags, limit: 2}\n  - {type: intro, title: {ru: Привет, en: <b>Hi</b>}, text: Sub}\n  - {type: intro, title: Two}\n  - {type: featured}\n", tagged())
		body := s.get("/").Body.String()
		inOrder(t, body, `<nav class="top-tags"`, "<h1>&lt;b&gt;Hi&lt;/b&gt;</h1>", "<p>Sub</p>", "<h2>Two</h2>", `<article class="featured border-glow-card">`)
		if strings.Contains(body, `<h1 class="sr"`) {
			t.Error("a second h1 for the site name")
		}
		// No posts block: no list, no page 2.
		if strings.Contains(body, `class="post-list"`) || s.get("/?page=2").Code != 404 {
			t.Error("posts without a posts block")
		}
		mustContain(t, s.get("/", &http.Cookie{Name: "lang", Value: "ru"}).Body.String(), "<h1>Привет</h1>", "Новый пост")
	})

	t.Run("tags", func(t *testing.T) {
		body := homeSite(t, "  - {type: tags, limit: 2}\n", tagged()).get("/").Body.String()
		inOrder(t, body, `class="tag specular-button" href="/" aria-current="page"><canvas class="specular-button__light" aria-hidden="true"></canvas>All posts<span class="n">3</span>`, `class="tag specular-button" href="/tags/go"><canvas class="specular-button__light" aria-hidden="true"></canvas><span>#</span>go<span class="n">3</span>`, `class="tag specular-button" href="/tags/ta"><canvas class="specular-button__light" aria-hidden="true"></canvas><span>#</span>ta<span class="n">1</span>`)
		if strings.Contains(body, "/tags/tb") {
			t.Error("limit ignored")
		}
		if b := newSite(t, testConfig(), testIndex(1)).get("/").Body.String(); strings.Contains(b, `class="top-tags"`) {
			t.Error("tags block without tags")
		}
	})

	t.Run("featured cover", func(t *testing.T) {
		body := homeSite(t, "  - {type: featured}\n", tagged()).get("/").Body.String()
		mustContain(t, body, `<picture>`,
			`<img src="/assets/c.png" srcset="/assets/c.png 480w, /assets/c.png 720w, /assets/c.png 1080w, /assets/c.png 1200w, /assets/c.png 1600w" sizes="(max-width: 640px) 140px, 45vw" alt="" width="800" height="600" fetchpriority="high" decoding="async">`,
			`</picture>`, `<span>1 min read</span>`, "New post", `<span class="edge-light" aria-hidden="true"></span>`, `<div class="border-glow-inner">`, `<div class="featured-body">`)
		mustContain(t, body, `src="/static/glow.js?v=`)
		if strings.Contains(body, "featured-head") || strings.Contains(body, "data:image/gif") {
			t.Error("featured card still has the head grid or the hidden cover placeholder")
		}
	})

	t.Run("posts by year and limit", func(t *testing.T) {
		s := homeSite(t, "  - {type: posts, group: year, limit: 1}\n", tagged())
		inOrder(t, s.get("/").Body.String(), `<h2 class="year">2026 <span class="n">2 posts</span></h2>`, `href="/posts/pb"`, "Page 1 of 3")
		inOrder(t, s.get("/?page=3").Body.String(), `<h2 class="year">2025 <span class="n">1 post</span></h2>`, `href="/posts/pc"`)
		// Without featured the newest post stays in the list. Without grouping there is a full date.
		s = homeSite(t, "  - {type: posts}\n", tagged())
		body := s.get("/").Body.String()
		mustContain(t, body, `<h3><a href="/posts/pb"`, "March 2, 2026", `<h2 class="sr">Newest</h2>`)
		if strings.Contains(body, `class="year"`) {
			t.Error("year heading without group: year")
		}
	})

	t.Run("side column", func(t *testing.T) {
		s := homeSite(t, "  - {type: featured, area: side}\n  - {type: posts}\n", tagged())
		body := s.get("/").Body.String()
		inOrder(t, body, `class="home has-side"`, `class="post-list"`, `<aside class="home-side">`, `class="featured border-glow-card"`)
		if b := s.get("/?page=2"); b.Code == 200 && strings.Contains(b.Body.String(), "<aside") {
			t.Error("side column on page 2")
		}
		if b := homeSite(t, "  - {type: posts}\n", tagged()).get("/").Body.String(); strings.Contains(b, "has-side") || strings.Contains(b, "<aside") {
			t.Error("side column without side blocks")
		}
	})

	t.Run("popular limit and views", func(t *testing.T) {
		s := homeSite(t, "  - {type: popular, limit: 1}\n", tagged())
		if strings.Contains(s.get("/").Body.String(), `class="popular"`) {
			t.Error("popular without views")
		}
		day := store.Day(time.Now())
		_ = s.d.Store.Add(context.Background(), day, store.Inc{Slug: "pa", Metric: store.View, N: 7}, store.Inc{Slug: "pb", Metric: store.View, N: 2}, store.Inc{Slug: "gone", Metric: store.View, N: 99})
		for i, v := range []int{1, 1} {
			_, _, _ = s.d.Store.SetVote(context.Background(), string(rune('a'+i)), "pa", v)
		}
		body := s.get("/").Body.String()
		inOrder(t, body, `<section class="popular"`, `<li><a href="/posts/pa">PA</a><p class="meta">`,
			`<span class="sr">Views</span>7</span>`, `<span class="stat stat-like">`, `<span class="sr">Like</span>2</span>`)
		if strings.Contains(body, "Dislike") {
			t.Error("popular still shows dislikes")
		}
		if strings.Contains(body, `href="/posts/pb"`) || strings.Contains(body, "gone") {
			t.Error("popular limit ignored or a removed post shown")
		}
	})
}

func TestHomeEmptyAndNotReady(t *testing.T) {
	mustContain(t, newSite(t, testConfig(), content.NewIndex(nil, slog.New(slog.DiscardHandler))).get("/").Body.String(), "No posts yet.")
	s := newSite(t, testConfig(), nil)
	for _, p := range []string{"/", "/posts/x"} {
		rec := s.get(p)
		if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%s not ready = %d", p, rec.Code)
		}
		mustContain(t, rec.Body.String(), "Starting up")
	}
}

func TestErrorPageCode(t *testing.T) {
	p := newPages(slog.New(slog.DiscardHandler), testConfig(), testDeps(t, func() *content.Index { return nil }))
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		rec := httptest.NewRecorder()
		p.errorPage(rec, httptest.NewRequest("GET", "/gone", nil), status)
		code := strconv.Itoa(status)
		if rec.Code != status {
			t.Errorf("errorPage(%d) status = %d", status, rec.Code)
		}
		mustContain(t, rec.Body.String(),
			`<canvas class="error-code" role="img" aria-label="`+code+`">`+code+`</canvas>`,
			"errorfx.js?v=")
	}
	if strings.Contains(newSite(t, testConfig(), testIndex(1)).get("/").Body.String(), "errorfx.js") {
		t.Error("the main page loads errorfx.js")
	}
}

func TestPost(t *testing.T) {
	cfg := testConfig()
	cfg.GitHubURL = "https://github.com/example"
	ix := testIndex(1)
	ix.Logo = content.Logo{}.Or("assets/logo.svg")
	s := newSite(t, cfg, ix)
	rec := s.get("/posts/xss")
	if rec.Code != 200 {
		t.Fatalf("post = %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body, `<html lang="ru">`, `<header class="topbar" lang="en">`, "<p>Привет</p>",
		`src="/assets/covers/a%20b%23c.webp"`, "Updated November 5, 2026", "1 min read",
		`<img class="logo" src="/assets/logo.svg"`, `href="https://github.com/example"`, `name="back" value="/posts/xss"`)
	if strings.Contains(body, "<script>alert") {
		t.Error("title not escaped")
	}
	if rec := s.get("/posts/nope"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "Page not found") {
		t.Errorf("missing post = %d", rec.Code)
	}
}

func TestTopBarSearch(t *testing.T) {
	cfg := testConfig()
	cfg.GitHubURL = "https://github.com/example"
	s := newSite(t, cfg, testIndex(3))
	order := func(body string, want ...string) {
		t.Helper()
		at := 0
		for _, w := range want {
			i := strings.Index(body[at:], w)
			if i < 0 {
				t.Fatalf("missing %q after byte %d", w, at)
			}
			at += i
		}
	}
	home := s.get("/").Body.String()
	order(home, `<a class="search-field specular-button" href="/search"`, "Search posts", "Ctrl K", `name="theme"`, `popovertarget="lang-menu"`)
	// RSS and the social links live in the footer, after the page content.
	order(home, `</main>`, `<footer class="foot"`, `<a class="specular-button" href="https://github.com/example" rel="noopener noreferrer me"`, `<a class="specular-button" href="/rss.xml"`)
	if page2 := s.get("/?page=2").Body.String(); !strings.Contains(page2, `class="search-field specular-button"`) {
		t.Error("page 2 of the main page has no search field")
	}
	// Other pages get the icon only, and the link works without JS.
	for _, path := range []string{"/posts/post-a", "/search", "/nope"} {
		body := s.get(path).Body.String()
		if strings.Contains(body, "search-field") || strings.Contains(body, "Ctrl K") {
			t.Errorf("%s has the search field", path)
		}
		order(body, `<a class="icon specular-button" href="/search"`, `name="theme"`)
	}
}

func TestFooterBacklight(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(1))
	if rec := s.get("/static/footfx.js"); rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Errorf("footfx.js = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, path := range []string{"/", "/posts/post-a", "/search", "/nope"} {
		body := s.get(path).Body.String()
		mustContain(t, body, `<canvas class="foot-fx" aria-hidden="true"></canvas>`, `src="/static/footfx.js?v=`)
	}
}

// TestThemeSelect: the theme and site color control is a GlideSelect-style chip whose
// popover holds the three theme rows and the three color swatches; the server marks the
// current choices and the labels follow the UI language.
func TestThemeSelect(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(1))
	body := s.get("/").Body.String()
	mustContain(t, body,
		`class="glide-select__trigger specular-button"`, `popovertarget="theme-menu"`, `aria-label="Theme: System"`,
		`id="theme-menu" popover`,
		`name="theme" value="system" role="option" aria-selected="true"`,
		`name="theme" value="light" role="option" aria-selected="false"`,
		`name="theme" value="dark" role="option" aria-selected="false"`,
		`>System<`, `>Light<`, `>Dark<`,
		`name="accent" value="orange" aria-label="Orange" title="Orange" aria-pressed="false"`,
		`name="accent" value="blue" aria-label="Blue" title="Blue" aria-pressed="true"`,
		`name="accent" value="purple" aria-label="Purple" title="Purple" aria-pressed="false"`,
	)
	if strings.Contains(body, `value="teal"`) {
		t.Error("the removed teal swatch is still in the page")
	}
	body = s.get("/", &http.Cookie{Name: "theme", Value: "dark"}, &http.Cookie{Name: "accent", Value: "purple"}).Body.String()
	mustContain(t, body, `aria-label="Theme: Dark"`,
		`name="theme" value="dark" role="option" aria-selected="true"`,
		`name="accent" value="purple" aria-label="Purple" title="Purple" aria-pressed="true"`)
	if strings.Count(body, ` class="glide-select__check" data-on="1"`) != 1 {
		t.Error("the theme check is not on exactly one row")
	}
	body = s.get("/", &http.Cookie{Name: "lang", Value: "ru"}).Body.String()
	mustContain(t, body, `aria-label="Тема: Как в системе"`, `>Как в системе<`, `>Светлая<`, `>Тёмная<`,
		`aria-label="Оранжевый"`, `aria-label="Синий"`, `aria-label="Фиолетовый"`)
}

func TestThemeScript(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(1))
	for _, path := range []string{"/", "/posts/post-a", "/search"} {
		body := s.get(path).Body.String()
		// Blocking and in <head>: a cached or prerendered page must be corrected before the first frame.
		script := regexp.MustCompile(`<script src="/static/theme\.js\?v=[^"]+"></script>`)
		if loc := script.FindStringIndex(body); loc == nil || loc[0] > strings.Index(body, "</head>") {
			t.Errorf("%s: no blocking theme script in <head>", path)
		}
	}
	if rec := s.get("/static/theme.js"); rec.Code != 200 || rec.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("theme.js = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestCookies(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(1))
	body := s.get("/", &http.Cookie{Name: "lang", Value: "ru"}, &http.Cookie{Name: "theme", Value: "dark"}).Body.String()
	mustContain(t, body, `<html lang="ru" data-theme="dark">`, `content="dark"`, "Новый пост", "1 ноября 2026", "3 мин чтения", `aria-label="Язык: ru"`, `aria-current="true">Русский`)

	body = s.get("/", &http.Cookie{Name: "lang", Value: "de"}, &http.Cookie{Name: "theme", Value: `"><script>`}).Body.String()
	mustContain(t, body, `<html lang="en">`, `content="light dark"`, "New post")

	body = s.get("/", &http.Cookie{Name: "theme", Value: "dark"}, &http.Cookie{Name: "accent", Value: "purple"}).Body.String()
	mustContain(t, body, `<html lang="en" data-theme="dark" data-accent="purple">`)
	body = s.get("/", &http.Cookie{Name: "accent", Value: `red"><script>`}).Body.String()
	mustContain(t, body, `<html lang="en">`)
	if strings.Contains(body, "data-accent") {
		t.Error("an invalid accent cookie reached the page")
	}

	cfg := testConfig()
	cfg.DefaultLang = "ru"
	mustContain(t, newSite(t, cfg, testIndex(1)).get("/nope").Body.String(), "Страница не найдена")
}

func TestPrefs(t *testing.T) {
	cfg := testConfig()
	s := newSite(t, cfg, testIndex(1))
	post := func(form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/prefs", strings.NewReader(form.Encode()))
		r.Host = cfg.SiteURL.Host
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", cfg.SiteURL.Scheme+"://"+cfg.SiteURL.Host)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		rec := httptest.NewRecorder()
		s.h.ServeHTTP(rec, r)
		return rec
	}
	// A cross-site form must not change the visitor's theme or language.
	for _, h := range []map[string]string{
		{},
		{"Origin": "https://evil.example"},
		{"Origin": "https://example.com", "Sec-Fetch-Site": "cross-site"},
		{"Origin": "https://example.com", "Sec-Fetch-Site": "same-site"},
		{"Origin": "null"},
	} {
		r := httptest.NewRequest("POST", "/prefs", strings.NewReader("theme=dark"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for k, v := range h {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("cross-site prefs with %v = %d %q", h, rec.Code, rec.Header().Get("Set-Cookie"))
		}
		// A refused form is a rendered error page, not bare plain text.
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") || !strings.Contains(rec.Body.String(), `<section class="error">`) {
			t.Errorf("cross-site prefs with %v: body is not an error page: %q %q", h, ct, rec.Body.String())
		}
	}
	rec := post(url.Values{"theme": {"dark"}, "back": {"/posts/xss?x=1"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/posts/xss?x=1" {
		t.Fatalf("prefs = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	c := rec.Header().Get("Set-Cookie")
	for _, want := range []string{"theme=dark", "Path=/", "Max-Age=31536000", "Secure", "SameSite=Lax"} {
		if !strings.Contains(c, want) {
			t.Errorf("cookie %q missing %s", c, want)
		}
	}
	// theme.js switches the theme in place and writes this cookie itself.
	if strings.Contains(c, "HttpOnly") {
		t.Errorf("theme cookie must be readable from JS: %q", c)
	}
	if rec := post(url.Values{"lang": {"ru"}}); rec.Header().Get("Location") != "/" || !strings.Contains(rec.Header().Get("Set-Cookie"), "lang=ru") || !strings.Contains(rec.Header().Get("Set-Cookie"), "HttpOnly") {
		t.Errorf("lang prefs = %v", rec.Header())
	}
	// The theme and the site color are written in place by theme.js, so these cookies
	// are readable from JS; theme=system clears the theme cookie instead of storing it.
	if c := post(url.Values{"accent": {"purple"}}).Header().Get("Set-Cookie"); !strings.Contains(c, "accent=purple") || strings.Contains(c, "HttpOnly") || !strings.Contains(c, "Max-Age=31536000") {
		t.Errorf("accent cookie = %q", c)
	}
	if c := post(url.Values{"theme": {"system"}}).Header().Get("Set-Cookie"); !strings.Contains(c, "theme=;") || !strings.Contains(c, "Max-Age=0") || strings.Contains(c, "HttpOnly") {
		t.Errorf("system theme cookie = %q", c)
	}
	for _, bad := range []url.Values{{"theme": {"blue"}}, {"accent": {"red"}}, {"lang": {"de"}}, {"lang": {"ru; Path=/x"}}} {
		if rec := post(bad); rec.Code != 400 || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("%v = %d", bad, rec.Code)
		}
	}
	if rec := post(url.Values{"back": {strings.Repeat("a", 5000)}}); rec.Code != 400 {
		t.Errorf("oversized body = %d", rec.Code)
	}
	cfg = testConfig()
	cfg.SiteURL, _ = url.Parse("http://localhost:8080")
	s = newSite(t, cfg, testIndex(1))
	rec = post(url.Values{"theme": {"light"}})
	if c := rec.Header().Get("Set-Cookie"); rec.Code != http.StatusSeeOther || !strings.Contains(c, "theme=light") || strings.Contains(c, "Secure") {
		t.Errorf("http site prefs = %d %q", rec.Code, c)
	}
}

func TestPrefsOriginAndProxy(t *testing.T) {
	cfg := testConfig()
	s := newSite(t, cfg, testIndex(1))
	post := func(host, remote string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/prefs", strings.NewReader("theme=dark"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if host != "" {
			r.Host = host
		}
		if remote != "" {
			r.RemoteAddr = remote
		}
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.h.ServeHTTP(rec, r)
		return rec
	}
	for _, tc := range []struct {
		name string
		hdr  map[string]string
	}{
		{"same-origin Origin", map[string]string{"Origin": "https://example.com", "Sec-Fetch-Site": "same-origin"}},
		{"default port and case", map[string]string{"Origin": "HTTPS://Example.COM:443"}},
		{"localhost instead of SITE_URL host", map[string]string{"Origin": "https://localhost:8443", "Sec-Fetch-Site": "same-origin"}},
		{"missing Origin with same-origin fetch metadata", map[string]string{"Sec-Fetch-Site": "same-origin"}},
		{"null Origin with same-origin fetch metadata", map[string]string{"Origin": "null", "Sec-Fetch-Site": "same-origin"}},
		{"matching Referer without fetch metadata", map[string]string{"Referer": "https://example.com/posts/a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := "example.com"
			if strings.Contains(tc.name, "localhost") {
				host = "localhost:8443"
			}
			rec := post(host, "", tc.hdr)
			if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Set-Cookie"), "theme=dark") {
				t.Errorf("prefs = %d %q", rec.Code, rec.Header().Get("Set-Cookie"))
			}
		})
	}
	for _, tc := range []struct {
		name string
		hdr  map[string]string
	}{
		{"foreign Origin", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "same-origin"}},
		{"other host", map[string]string{"Origin": "https://www.example.com", "Sec-Fetch-Site": "same-origin"}},
		{"other port", map[string]string{"Origin": "https://example.com:8443", "Sec-Fetch-Site": "same-origin"}},
		{"http Origin on an https site", map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"}},
		{"cross-site fetch metadata", map[string]string{"Origin": "https://example.com", "Sec-Fetch-Site": "cross-site"}},
		{"same-site fetch metadata", map[string]string{"Origin": "https://example.com", "Sec-Fetch-Site": "same-site"}},
		{"null Origin without fetch metadata", map[string]string{"Origin": "null"}},
		{"foreign Referer without fetch metadata", map[string]string{"Referer": "https://evil.example/"}},
		{"no Origin and no Referer", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := post("example.com", "", tc.hdr)
			if rec.Code != http.StatusForbidden || rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("prefs = %d %q", rec.Code, rec.Header().Get("Set-Cookie"))
			}
			if body := rec.Body.String(); !strings.Contains(body, `<section class="error">`) || strings.Contains(body, "Forbidden\n") {
				t.Errorf("403 body = %q", body)
			}
		})
	}

	// Behind a trusted proxy the forwarded host and scheme are the public origin.
	cfg = testConfig()
	trusted, err := config.ParsePrefixes("10.0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	cfg.TrustedProxies = trusted
	s = newSite(t, cfg, testIndex(1))
	hdr := map[string]string{
		"Origin": "https://hyperchat.example", "Sec-Fetch-Site": "same-origin",
		"X-Forwarded-Host": "hyperchat.example", "X-Forwarded-Proto": "https",
	}
	if rec := post("backend:8080", "10.0.0.5:5000", hdr); rec.Code != http.StatusSeeOther {
		t.Errorf("trusted proxy = %d", rec.Code)
	}
	if rec := post("backend:8080", "203.0.113.9:5000", hdr); rec.Code != http.StatusForbidden {
		t.Errorf("untrusted proxy headers accepted = %d", rec.Code)
	}
}

func TestPrefsDevHost(t *testing.T) {
	cfg := testConfig()
	cfg.SiteURL, _ = url.Parse("http://127.0.0.1:8080")
	s := newSite(t, cfg, testIndex(1))
	r := httptest.NewRequest("POST", "/prefs", strings.NewReader("theme=dark"))
	r.Host = "localhost:8080"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://localhost:8080")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	if c := rec.Header().Get("Set-Cookie"); rec.Code != http.StatusSeeOther || !strings.Contains(c, "theme=dark") {
		t.Errorf("localhost prefs = %d %q", rec.Code, c)
	}
}

func TestLocalPath(t *testing.T) {
	tests := map[string]string{
		"/":                    "/",
		"/posts/a?page=2":      "/posts/a?page=2",
		"":                     "/",
		"posts/a":              "/",
		"//evil.example":       "/",
		`/\evil.example`:       "/",
		"https://evil.example": "/",
		"/a\r\nSet-Cookie: x":  "/",
		"/%0d%0a":              "/%0d%0a",
		"javascript:alert(1)":  "/",
	}
	for in, want := range tests {
		if got := localPath(in); got != want {
			t.Errorf("localPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStatic(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(1))
	home := s.get("/").Body.String()
	i := strings.Index(home, "/static/style.css?v=")
	if i < 0 {
		t.Fatal("no stylesheet link")
	}
	rec := s.get("/static/style.css")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("css = %d %v", rec.Code, rec.Header())
	}
	css := rec.Body.String()
	mustContain(t, css, ".chroma .k", "light-dark(", "@font-face", "calc(1180px + 2 * var(--gutter))")
	if strings.Contains(css, ".chroma .bg") || strings.Contains(css, ".bg{") {
		t.Error("chroma .bg rule not dropped")
	}
	if strings.Contains(css, "/*") {
		t.Error("served css still has comments")
	}
	if rec := s.get("/static/fonts/onest-latin-wght-normal.woff2"); rec.Code != 200 || rec.Body.Len() < 10000 {
		t.Errorf("font = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if got := s.get("/static/fonts/../../pages.go").Code; got == 200 {
		t.Error("path traversal served a file")
	}
	for _, p := range []string{"/static/fonts/", "/static/fonts/nope.woff2", "/static/fonts/..%2fstyle.css", "/static/"} {
		if got := s.get(p).Code; got != 404 {
			t.Errorf("%s = %d, want 404", p, got)
		}
	}
}

func TestFavicon(t *testing.T) {
	ix := testIndex(1)
	s := newSite(t, testConfig(), ix)
	mustContain(t, s.get("/").Body.String(), `<link rel="icon" href="/favicon.ico">`)
	for _, idx := range []*content.Index{ix, nil} { // nil: still starting, no index yet
		s.idx.Store(idx)
		rec := s.get("/favicon.ico")
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(rec.Body.String(), "<svg") {
			t.Errorf("built-in favicon = %d %q", rec.Code, rec.Header().Get("Content-Type"))
		}
	}

	ix.Logo = content.Logo{}.Or("assets/logo.svg")
	s.idx.Store(ix)
	mustContain(t, s.get("/").Body.String(), `<link rel="icon" href="/assets/logo.svg">`)
	if rec := s.get("/favicon.ico"); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/assets/logo.svg" {
		t.Errorf("favicon with logo = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	ix.Logo = content.Logo{Light: "assets/brand/day.svg", Dark: "assets/brand/night logo.png", Favicon: "assets/brand/icon.png"}
	body := s.get("/").Body.String()
	mustContain(t, body, `<link rel="icon" href="/assets/brand/icon.png">`,
		`<img class="logo logo-light" src="/assets/brand/day.svg"`, `<img class="logo logo-dark" src="/assets/brand/night%20logo.png"`)
	if strings.Contains(body, `<svg class="logo"`) {
		t.Error("built-in mark next to bucket logos")
	}
	if rec := s.get("/favicon.ico"); rec.Header().Get("Location") != "/assets/brand/icon.png" {
		t.Errorf("favicon = %q", rec.Header().Get("Location"))
	}
}

func TestLogoDedupe(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	day := `<svg xmlns="http://www.w3.org/2000/svg"><path stroke="#111214" d="M1 1"/></svg>`
	dayURL := `%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%3E%3Cpath%20stroke%3D%22%23111214%22%20d%3D%22M1%201%22%2F%3E%3C%2Fsvg%3E`
	night := `<svg xmlns="http://www.w3.org/2000/svg"><path stroke="#F2F1EC" d="M1 1h1"/></svg>`
	icon := `<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>`
	write("assets/day.svg", day)
	write("assets/night.svg", night)
	write("assets/copy.svg", day) // same bytes as day.svg under another key
	write("assets/icon.svg", icon)

	cfg := testConfig()
	cfg.VaultDir = dir
	ix := testIndex(1)
	s := newSite(t, cfg, ix)

	// Light and dark hold the same bytes under two keys: one <img>, not one per theme.
	ix.Logo = content.Logo{Light: "assets/day.svg", Dark: "assets/copy.svg", Favicon: "assets/icon.svg"}
	body := s.get("/").Body.String()
	mustContain(t, body, `<img class="logo" src="/assets/day.svg"`, `<link rel="icon" href="/assets/icon.svg">`)
	if strings.Contains(body, "logo-light") || strings.Contains(body, "logo-dark") {
		t.Error("two top bar logos for one picture")
	}

	// A favicon that is one of the top bar logos rides in the page as a data: URL,
	// so the file is fetched once, as the logo.
	ix.Logo = content.Logo{Light: "assets/day.svg", Dark: "assets/night.svg", Favicon: "assets/day.svg"}
	body = s.get("/").Body.String()
	mustContain(t, body, `<img class="logo logo-light" src="/assets/day.svg"`, `<img class="logo logo-dark" src="/assets/night.svg"`,
		// html/template escapes the "+" of the MIME type; the browser reads it back.
		`<link rel="icon" href="data:image/svg&#43;xml,`+dayURL+`">`)
	if n := strings.Count(body, "/assets/day.svg"); n != 1 {
		t.Errorf("day.svg referenced %d times, want only the logo <img>", n)
	}

	// A separate favicon stays a link, and both top bar logos stay in the page.
	ix.Logo = content.Logo{Light: "assets/day.svg", Dark: "assets/night.svg", Favicon: "assets/icon.svg"}
	mustContain(t, s.get("/").Body.String(), `<link rel="icon" href="/assets/icon.svg">`,
		`<img class="logo logo-light" src="/assets/day.svg"`, `<img class="logo logo-dark" src="/assets/night.svg"`)

	// Missing files keep the plain asset links.
	ix.Logo = content.Logo{Light: "assets/gone.svg", Dark: "assets/night.svg", Favicon: "assets/gone.svg"}
	mustContain(t, s.get("/").Body.String(), `<link rel="icon" href="/assets/gone.svg">`,
		`<img class="logo logo-light" src="/assets/gone.svg"`)

	// A logo favicon too big to paste into the page stays a link.
	write("assets/big.svg", `<svg xmlns="http://www.w3.org/2000/svg">`+strings.Repeat(" ", inlineAssetMax)+`</svg>`)
	ix.Logo = content.Logo{Light: "assets/big.svg", Dark: "assets/night.svg", Favicon: "assets/big.svg"}
	mustContain(t, s.get("/").Body.String(), `<link rel="icon" href="/assets/big.svg">`)
}

func TestPluralForm(t *testing.T) {
	ru := map[string]string{"posts_few": ""}
	for n, want := range map[int]string{0: "many", 1: "one", 2: "few", 4: "few", 5: "many", 11: "many", 12: "many", 14: "many", 21: "one", 22: "few", 25: "many", 101: "one", 111: "many", 112: "many", 122: "few"} {
		if got := pluralForm(ru, "posts", n); got != want {
			t.Errorf("ru %d: %s, want %s", n, got, want)
		}
	}
	for n, want := range map[int]string{0: "many", 1: "one", 2: "many", 21: "many"} {
		if got := pluralForm(map[string]string{}, "posts", n); got != want {
			t.Errorf("en %d: %s, want %s", n, got, want)
		}
	}
}

func TestSocialLinks(t *testing.T) {
	cfg := testConfig()
	cfg.GitHubURL = "https://github.com/from-env"
	ix := testIndex(1)
	s := newSite(t, cfg, ix)
	body := s.get("/").Body.String()
	mustContain(t, body, `href="https://github.com/from-env"`)
	if strings.Contains(body, `aria-label="Telegram"`) || strings.Contains(body, `aria-label="X"`) {
		t.Error("social buttons without links")
	}

	ix.Links = content.Links{X: "https://x.com/example", Telegram: "https://t.me/example"}
	body = s.get("/").Body.String()
	at := 0
	for _, w := range []string{`class="lang-toggle specular-button"`, `<a class="specular-button" href="https://t.me/example" rel="noopener noreferrer me" title="Telegram" aria-label="Telegram">`,
		`<a class="specular-button" href="https://x.com/example" rel="noopener noreferrer me" title="X" aria-label="X">`, `<a class="specular-button" href="/rss.xml" title="RSS feed" aria-label="RSS feed">`} {
		i := strings.Index(body[at:], w)
		if i < 0 {
			t.Fatalf("missing or out of order: %s", w)
		}
		at += i
	}
	if strings.Contains(body, "from-env") {
		t.Error("GITHUB_URL shown although home.md sets the links")
	}
}

// The home page describes itself with the intro text (title when there is no text), and a tag
// page with its tag: search engines flag pages without a meta description.
func TestMetaDescription(t *testing.T) {
	empty := content.NewIndex(nil, slog.New(slog.DiscardHandler))
	body := homeSite(t, "  - {type: intro, title: {en: Plain title}, text: {en: Intro text}}\n", empty).get("/").Body.String()
	mustContain(t, body, `<meta name="description" content="Intro text">`, `<meta property="og:description" content="Intro text">`)
	body = homeSite(t, "  - {type: intro, title: {en: Plain title}}\n", empty).get("/").Body.String()
	mustContain(t, body, `<meta name="description" content="Plain title">`)
	body = homeSite(t, "  - {type: tags, limit: 2}\n", empty).get("/").Body.String()
	if strings.Contains(body, `name="description"`) {
		t.Error("a description without an intro or a tag")
	}
	tagged := seoSite(t).get("/tags/go").Body.String()
	mustContain(t, tagged, `name="description" content="#go - `)
	long := strings.Repeat("word ", 60)
	if got := metaDesc(long); len([]rune(got)) != 160 || !strings.HasSuffix(got, "…") {
		t.Errorf("metaDesc length %d: %q", len([]rune(got)), got)
	}
}
