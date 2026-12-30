package server

import (
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/Mimic890/hyperhack/internal/content"
)

func postSite(t *testing.T) *testSite {
	t.Helper()
	r := content.NewRenderer("en")
	var posts []*content.Post
	for key, src := range map[string]string{
		"full.md":   "---\ntitle: Full <b>post</b>\ndate: 2026-11-03\nupdated: 2026-11-05\ntags: [go]\ncover: assets/c.png\n---\n## One & two\n\n### Sub\n\n#### Deep\n\n> [!tip] Hint\n> Body\n\n```go\nfunc f() {}\n```\n",
		"plain.md":  "---\ntitle: Plain\ndate: 2026-11-02\nlang: ru\n---\nNo headings.\n\n> [!note]\n> Текст\n",
		"oldest.md": "---\ntitle: Oldest <i>one</i>\ndate: 2026-11-01\n---\nText.\n",
		"draft.md":  "---\ntitle: Draft\ndate: 2026-10-01\ndraft: true\n---\nHidden.\n",
	} {
		p, err := r.Parse(key, []byte(src))
		if err != nil {
			t.Fatal(key, err)
		}
		posts = append(posts, p)
	}
	cfg := testConfig()
	cfg.RSSLimit = 10
	return newSite(t, cfg, content.NewIndex(posts, slog.New(slog.DiscardHandler)))
}

func TestPostLayout(t *testing.T) {
	s := postSite(t)
	inOrder := func(body string, want ...string) {
		t.Helper()
		at := 0
		for _, w := range want {
			i := strings.Index(body[at:], w)
			if i < 0 {
				t.Fatalf("missing %q after byte %d", w, at)
			}
			at += i + len(w)
		}
	}

	t.Run("full post", func(t *testing.T) {
		body := s.get("/posts/full").Body.String()
		inOrder(body,
			`class="brand"`, `<span class="bar-title" aria-hidden="true">Full &lt;b&gt;post&lt;/b&gt;</span>`, `<nav class="tools"`,
			`<div class="banner"><img class="cover" src="/assets/c.png" srcset="/assets/c.png 480w, /assets/c.png 720w, /assets/c.png 1080w, /assets/c.png 1200w, /assets/c.png 1600w" sizes="100vw" alt="" fetchpriority="high" decoding="async">`, `<main id="main">`,
			`<header class="post-head">`, `class="tag specular-button"`, `<h1>Full &lt;b&gt;post&lt;/b&gt;</h1>`,
			`datetime="2026-11-03"`, "Updated November 5, 2026", "1 min read", "Views: 0", `</header>`,
			`<details class="toc toc-details" lang="en">`, `<summary>Contents</summary>`, `</details>`,
			`<div class="prose">`, `<h2 id="one-two">`,
			`<blockquote class="callout callout-tip"><p class="callout-title">Hint</p>`,
			`<div class="code-block"><div class="code-head" data-lang="go"></div>`,
			`Was this post helpful?`, `class="vote like specular-button" data-vote="like" aria-pressed="false"`, `<span class="n">0</span>`, `role="status"`,
			`<button type="button" class="vote share specular-button" aria-label="Share" title="Share" hidden><canvas class="specular-button__light" aria-hidden="true"></canvas><svg`, `</footer>`,
			`<nav class="post-nav" lang="en" aria-label="More posts">`,
			`<a class="post-card specular-button" href="/posts/plain"><canvas class="specular-button__light" aria-hidden="true"></canvas><span class="label">Previous post</span><strong lang="ru">Plain</strong></a>`,
			`<div class="toc-rail" lang="en">`,
			`<a class="toc-tick l2" href="#one-two" aria-label="One &amp; two" title="One &amp; two" tabindex="-1"></a>`,
			`<a class="toc-tick l3" href="#sub" aria-label="Sub" title="Sub" tabindex="-1"></a>`,
			`<a class="toc-tick l4" href="#deep" aria-label="Deep" title="Deep" tabindex="-1"></a>`,
			`<nav class="toc-pop" tabindex="0" aria-label="Contents">`,
			`<dialog class="toc-sheet" id="toc-sheet" closedby="any" lang="en" aria-label="Contents">`,
			`<button type="button" class="toc-sheet-close specular-button" aria-label="Close" title="Close"><canvas class="specular-button__light" aria-hidden="true"></canvas>`,
			`<nav class="toc toc-sheet-nav" aria-label="Contents">`,
		)
		mustContain(t, body, `<button type="button" class="icon toc-toggle specular-button" aria-controls="toc-sheet" aria-expanded="false" aria-label="Contents" title="Contents"><canvas class="specular-button__light" aria-hidden="true"></canvas>`)
		if n := strings.Count(body, `class="branched-menu"`); n != 3 {
			t.Errorf("contents tree appears %d times, want 3 (details, hover card and sheet)", n)
		}
		mustContain(t, body,
			`<div class="branched-menu__section" data-id="one-two" data-open>`,
			`<a class="branched-menu__head" href="#one-two"><span class="branched-menu__label">One &amp; two</span></a>`,
			`<button type="button" class="branched-menu__chev" aria-expanded="true" aria-label="Contents section">`,
			`<path class="branched-menu__reach" data-id="sub" pathLength="1"`,
			`<div class="branched-menu__section" data-id="sub" data-open>`,
			`<a class="branched-menu__head" href="#sub"><span class="branched-menu__label">Sub</span></a>`,
			`<div class="branched-menu__section" data-id="deep"><a class="branched-menu__item" href="#deep"><span class="branched-menu__label">Deep</span></a></div>`,
		)
		mustContain(t, body, `data-copy="Copy"`, `data-copied="Copied"`, `data-link-copied="Link copied"`)
		// The Copy buttons are added by the script.
		if strings.Contains(body, `class="copy"`) {
			t.Error("Copy button in server HTML")
		}
	})

	t.Run("no cover, no headings", func(t *testing.T) {
		body := s.get("/posts/plain").Body.String()
		for _, no := range []string{`class="banner"`, `class="toc`} {
			if strings.Contains(body, no) {
				t.Errorf("found %q", no)
			}
		}
		// The next older post, not the draft.
		mustContain(t, body, `href="/posts/oldest"`, `<p class="callout-title">Заметка</p>`, `<html lang="ru">`)
	})

	t.Run("oldest post", func(t *testing.T) {
		body := s.get("/posts/oldest").Body.String()
		if strings.Contains(body, "Previous post") {
			t.Error("previous post card on the oldest post")
		}
	})

	t.Run("Russian UI", func(t *testing.T) {
		body := s.get("/posts/full", &http.Cookie{Name: "lang", Value: "ru"}).Body.String()
		mustContain(t, body, "Пост был полезен?", `aria-label="Поделиться"`, `data-link-copied="Ссылка скопирована"`,
			`data-copy="Копировать"`, `data-copied="Скопировано"`, "<summary>Содержание</summary>", "Предыдущий пост")
	})

	t.Run("no top bar title elsewhere", func(t *testing.T) {
		if strings.Contains(s.get("/").Body.String(), "bar-title") {
			t.Error("bar title on the main page")
		}
	})
}

// The feed carries the same post markup, and the Copy button stays out of it.
func TestPostMarkupInFeed(t *testing.T) {
	s := postSite(t)
	body := s.get("/rss.xml").Body.String()
	mustContain(t, body, "callout-title", "code-block")
	if strings.Contains(body, "copy") {
		t.Error("Copy button in the feed")
	}
}

func TestMotionMarkup(t *testing.T) {
	s := postSite(t)
	for _, path := range []string{"/", "/posts/full", "/search", "/tags/go", "/nope"} {
		body := s.get(path).Body.String()
		// Blocking and before the body: pagereveal fires before the first frame.
		script := regexp.MustCompile(`<script src="/static/transition\.js\?v=[^"]+"></script>`)
		if loc := script.FindStringIndex(body); loc == nil || loc[0] > strings.Index(body, "</head>") {
			t.Errorf("%s: no blocking transition script in <head>", path)
		}
		mustContain(t, body, `<link rel="expect" href="#main" blocking="render">`, `<main id="main">`)
		if got := strings.Contains(body, `class="progress"`); got != (path == "/posts/full") {
			t.Errorf("%s: reading progress = %v", path, got)
		}
	}
}

func TestDiagramScripts(t *testing.T) {
	r := content.NewRenderer("en")
	var posts []*content.Post
	for key, src := range map[string]string{
		"chart.md": "---\ntitle: Chart\ndate: 2026-11-03\n---\n```mermaid\nflowchart LR\n  A --> B\n```\n",
		"math.md":  "---\ntitle: Math\ndate: 2026-11-02\n---\nArea $\\pi r^2$.\n\n```go\nx := 1\n```\n",
	} {
		p, err := r.Parse(key, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		posts = append(posts, p)
	}
	s := newSite(t, testConfig(), content.NewIndex(posts, slog.New(slog.DiscardHandler)))
	for path, want := range map[string]bool{"/posts/chart": true, "/posts/math": false} {
		body := s.get(path).Body.String()
		for _, js := range []string{"/static/pele.js?v=", "/static/diagram.js?v="} {
			if strings.Contains(body, js) != want {
				t.Errorf("%s: %s loaded = %v, want %v", path, js, !want, want)
			}
		}
	}
	if !strings.Contains(s.get("/posts/math").Body.String(), "<math ") {
		t.Error("math post has no MathML")
	}
	if w := s.get("/static/pele.js"); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "/*! Pele 1.13.0") {
		t.Errorf("pele.js: %d", w.Code)
	}
}

func TestThemeStylesheet(t *testing.T) {
	r := content.NewRenderer("en")
	var posts []*content.Post
	for key, fm := range map[string]string{
		"plain.md": "",
		"own.md":   "theme:\n  light:\n    accent: \"#c03\"\n",
	} {
		p, err := r.Parse(key, []byte("---\ntitle: T\ndate: 2026-11-01\n"+fm+"---\nbody\n"))
		if err != nil {
			t.Fatal(err)
		}
		posts = append(posts, p)
	}
	ix := content.NewIndex(posts, slog.New(slog.DiscardHandler))
	ix.SetTheme(content.Theme{Light: map[string]string{"bg": "#eee"}})
	s := newSite(t, testConfig(), ix)

	link := regexp.MustCompile(`<link rel="stylesheet" href="(/static/theme/[0-9a-f]{16}\.css)">`)
	sheet := func(path string) string {
		m := link.FindStringSubmatch(s.get(path).Body.String())
		if m == nil {
			t.Fatalf("%s: no theme stylesheet", path)
		}
		w := s.get(m[1])
		if w.Code != 200 || w.Header().Get("Content-Type") != "text/css; charset=utf-8" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: %d %v", m[1], w.Code, w.Header())
		}
		return w.Body.String()
	}
	for _, path := range []string{"/", "/posts/plain", "/nope"} {
		if css := sheet(path); css != ":root { --bg: #eee; }\n" {
			t.Errorf("%s: %q", path, css)
		}
	}
	if css := sheet("/posts/own"); css != ":root { --bg: #eee; --uv: #c03; }\n" {
		t.Errorf("own: %q", css)
	}
	for _, path := range []string{"/static/theme/0123456789abcdef.css", "/static/theme/x", "/static/theme/.css"} {
		if w := s.get(path); w.Code != 404 {
			t.Errorf("%s = %d, want 404", path, w.Code)
		}
	}
	if strings.Contains(newSite(t, testConfig(), testIndex(1)).get("/").Body.String(), "/static/theme/") {
		t.Error("theme stylesheet without a theme")
	}
}

func TestPostTime(t *testing.T) {
	r := content.NewRenderer("en")
	timed, err := r.Parse("timed.md", []byte("---\ntitle: Timed\ndate: 2026-11-03\ntime: \"20:59\"\ntimezone: Europe/Moscow\n---\nBody.\n"))
	if err != nil {
		t.Fatal(err)
	}
	dated, err := r.Parse("dated.md", []byte("---\ntitle: Dated\ndate: 2026-11-02\n---\nBody.\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t, testConfig(), content.NewIndex([]*content.Post{timed, dated}, slog.New(slog.DiscardHandler)))
	// A post with a time carries the moment with its offset; the script localizes it.
	body := s.get("/posts/timed").Body.String()
	mustContain(t, body,
		`<time datetime="2026-11-03T20:59:00&#43;03:00">November 3, 2026, 20:59</time>`,
		`src="/static/post.js?v=`)
	// A date-only post keeps the plain date element.
	mustContain(t, s.get("/posts/dated").Body.String(), `<time datetime="2026-11-02">November 2, 2026</time>`)
}
