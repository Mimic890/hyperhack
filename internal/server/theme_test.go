package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestThemeRevealAppliesCookie runs static/theme.js in node: a page rendered before the
// theme switch (prerender or HTTP cache) must take the cookie's theme on pagereveal,
// even when its HTML had no data-theme at all.
func TestThemeRevealAppliesCookie(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the theme reveal test")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), "theme.js")
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const [htmlTheme, cookieLoad, cookieNow] = process.argv.slice(2);
const listeners = {};
const root = { dataset: {} };
if (htmlTheme) root.dataset.theme = htmlTheme;
let scheme = htmlTheme || "light dark";
const doc = {
  documentElement: root,
  readyState: "complete",
  cookie: cookieLoad,
  querySelector(sel) {
    if (sel === 'meta[name="color-scheme"]') return { setAttribute(k, v) { scheme = v; } };
    return null;
  },
  addEventListener() {},
};
globalThis.document = doc;
globalThis.location = { protocol: "https:" };
globalThis.addEventListener = (type, fn) => (listeners[type] ||= []).push(fn);
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "", backgroundColor: "#fff" });
(0, eval)(src);
doc.cookie = cookieNow;
for (const fn of listeners.pagereveal || []) fn();
process.stdout.write(JSON.stringify({ theme: root.dataset.theme || "", scheme }));`
	for _, tc := range []struct {
		name, html, load, now, want string
	}{
		{"prerendered without a cookie", "", "", "theme=dark", "dark"},
		{"stale light html", "light", "theme=light", "theme=dark", "dark"},
		{"stale dark html", "dark", "theme=dark", "theme=light", "light"},
		{"already matching", "dark", "theme=dark", "theme=dark", "dark"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(node, "-e", script, scriptFile, tc.html, tc.load, tc.now)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("node: %v", err)
			}
			var got struct{ Theme, Scheme string }
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("output %s: %v", out, err)
			}
			if got.Theme != tc.want || got.Scheme != tc.want {
				t.Errorf("theme = %q, scheme = %q, want %q", got.Theme, got.Scheme, tc.want)
			}
		})
	}
}

// TestThemeToggleFollowsSystem: picking the scheme the system already shows clears the
// cookie and returns to the system preference; any other pick pins the theme.
func TestThemeToggleFollowsSystem(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the theme toggle test")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), "theme.js")
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const [systemDark, click] = process.argv.slice(2);
const listeners = {};
const root = {
  dataset: {},
  hasAttribute: () => false,
  classList: { add() {}, remove() {} },
  style: { setProperty() {}, removeProperty() {} },
};
let scheme = "light dark";
const meta = { setAttribute(k, v) { scheme = v; } };
const other = { offsetParent: null, focus() {} };
const btn = {
  value: click,
  getBoundingClientRect: () => ({ left: 0, top: 0, width: 10, height: 10 }),
  closest(sel) {
    if (sel === 'button[name="theme"]') return btn;
    if (sel === "form") return form;
    return null;
  },
};
const form = {
  addEventListener(type, fn) { listeners["form-" + type] = fn; },
  querySelector(sel) { return sel === ".to-light" || sel === ".to-dark" ? other : null; },
};
globalThis.document = {
  documentElement: root,
  readyState: "complete",
  cookie: "",
  querySelector(sel) {
    if (sel === 'meta[name="color-scheme"]') return meta;
    if (sel === 'button[name="theme"]') return btn;
    return null;
  },
  createElement() {
    return { style: { setProperty() {}, clipPath: "" }, setAttribute() {}, className: "", remove() {} };
  },
  body: { append() {} },
  addEventListener() {},
};
globalThis.innerWidth = 800;
globalThis.innerHeight = 600;
globalThis.location = { protocol: "https:" };
globalThis.addEventListener = () => {};
globalThis.matchMedia = () => ({ matches: systemDark === "dark" });
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "", backgroundColor: "#fff" });
(0, eval)(src);
listeners["form-click"]({
  target: btn, button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false,
  detail: 0, preventDefault() {},
});
process.stdout.write(JSON.stringify({ theme: root.dataset.theme || "", scheme, cookie: document.cookie }));`
	for _, tc := range []struct {
		name, sys, click, theme, scheme, cookie string
	}{
		{"system light, pick dark", "light", "dark", "dark", "dark", "theme=dark; Path=/; Max-Age=31536000; SameSite=Lax; Secure"},
		{"system dark, pick light", "dark", "light", "light", "light", "theme=light; Path=/; Max-Age=31536000; SameSite=Lax; Secure"},
		{"system dark, pick dark follows system", "dark", "dark", "", "light dark", "theme=; Path=/; Max-Age=0; SameSite=Lax; Secure"},
		{"system light, pick light follows system", "light", "light", "", "light dark", "theme=; Path=/; Max-Age=0; SameSite=Lax; Secure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(node, "-e", script, scriptFile, tc.sys, tc.click)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("node: %v", err)
			}
			var got struct{ Theme, Scheme, Cookie string }
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("output %s: %v", out, err)
			}
			if got.Theme != tc.theme || got.Scheme != tc.scheme || got.Cookie != tc.cookie {
				t.Errorf("theme = %q, scheme = %q, cookie = %q; want %q, %q, %q", got.Theme, got.Scheme, got.Cookie, tc.theme, tc.scheme, tc.cookie)
			}
		})
	}
}

// TestThemeWaveDisc: WebKit takes the click-point disc and animates only transform,
// because WebKit clips View Transition snapshots on the main thread; other engines keep
// the View Transition snapshots when the API exists, phones included, so the circle
// reveals the page instead of a flat colour.
func TestThemeWaveDisc(t *testing.T) {
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const [ua, click, hasVT, sysDark, pointer] = process.argv.slice(2);
const listeners = {};
Object.defineProperty(globalThis, "navigator", { value: { userAgent: ua }, configurable: true });
const root = {
  dataset: {},
  hasAttribute: () => false,
  classList: { add() {}, remove() {} },
  style: { setProperty() {}, removeProperty() {} },
};
let scheme = "light dark";
let transitions = 0;
const created = [];
const doc = {
  documentElement: root,
  readyState: "complete",
  cookie: "",
  querySelector(sel) {
    if (sel === 'meta[name="color-scheme"]') return { setAttribute(k, v) { scheme = v; } };
    if (sel === 'button[name="theme"]') return btn;
    return null;
  },
  createElement() {
    const el = {
      style: { setProperty() {} },
      setAttribute() {},
      className: "",
      remove() {},
      animate(frames, opts) {
        el.frames = frames;
        el.opts = opts;
        return { finished: Promise.resolve() };
      },
    };
    created.push(el);
    return el;
  },
  body: { append() {} },
  addEventListener() {},
};
if (hasVT === "hasvt") doc.startViewTransition = (cb) => { transitions++; cb(); return { finished: Promise.resolve() }; };
globalThis.document = doc;
const other = { offsetParent: null, focus() {} };
const btn = {
  value: click,
  getBoundingClientRect: () => ({ left: 100, top: 10, width: 44, height: 44 }),
  closest(sel) { return sel === 'button[name="theme"]' ? btn : sel === "form" ? form : null; },
};
const form = {
  addEventListener(type, fn) { listeners["form-" + type] = fn; },
  querySelector(sel) { return sel === ".to-light" || sel === ".to-dark" ? other : null; },
};
globalThis.innerWidth = 390;
globalThis.innerHeight = 844;
globalThis.location = { protocol: "https:" };
globalThis.addEventListener = () => {};
globalThis.matchMedia = (q) => ({ matches: q === "(prefers-color-scheme: dark)" ? sysDark === "dark" : pointer === "coarse" });
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "", backgroundColor: "#0a0a0a" });
(0, eval)(src);
listeners["form-click"]({
  target: btn, button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false,
  detail: 1, clientX: 120, clientY: 30, preventDefault() {},
});
setTimeout(() => {
  const el = created[0];
  process.stdout.write(JSON.stringify({
    transitions,
    created: created.length,
    cls: el ? el.className : "",
    width: el ? el.style.width : "",
    frames: el && el.frames ? el.frames.map((f) => Object.keys(f).sort().join(",") + ":" + (f.transform || "")) : [],
    duration: el && el.opts ? el.opts.duration : 0,
    theme: root.dataset.theme || "",
  }));
}, 20);`
	for _, tc := range []struct {
		name, ua, click, hasVT, sysDark, pointer string
		disc, transitions                        int
		theme, first                             string
	}{
		{"iphone safari takes the disc even with view transitions",
			"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.2 Mobile/15E148 Safari/604.1",
			"dark", "hasvt", "light", "coarse", 1, 0, "dark", "transform:scale(0)"},
		{"android chrome keeps view transitions",
			"Mozilla/5.0 (Linux; Android 14; Pixel 8 Pro) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Mobile Safari/537.36",
			"dark", "hasvt", "light", "coarse", 0, 1, "dark", ""},
		{"android firefox keeps view transitions",
			"Mozilla/5.0 (Android 16; Mobile; rv:162.0) Gecko/162.0 Firefox/162.0",
			"light", "hasvt", "dark", "coarse", 0, 1, "light", ""},
		{"desktop chrome keeps view transitions",
			"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
			"dark", "hasvt", "light", "fine", 0, 1, "dark", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := runNode(t, script, "theme.js", tc.ua, tc.click, tc.hasVT, tc.sysDark, tc.pointer)
			var got struct {
				Transitions int
				Created     int
				Cls         string
				Width       string
				Frames      []string
				Duration    int
				Theme       string
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("output %s: %v", out, err)
			}
			if got.Created != tc.disc || got.Transitions != tc.transitions {
				t.Errorf("disc = %d, transitions = %d; want %d, %d", got.Created, got.Transitions, tc.disc, tc.transitions)
			}
			if tc.disc == 1 {
				if got.Cls != "theme-wave" || got.Width != "930px" {
					t.Errorf("disc class = %q, width = %q", got.Cls, got.Width)
				}
				if len(got.Frames) != 2 || !strings.HasPrefix(got.Frames[0], tc.first) || !strings.HasPrefix(got.Frames[1], "transform:scale(") {
					t.Errorf("disc frames = %v", got.Frames)
				}
				if got.Duration != 480 {
					t.Errorf("disc duration = %d", got.Duration)
				}
			}
			if got.Theme != tc.theme {
				t.Errorf("theme = %q, want %q", got.Theme, tc.theme)
			}
		})
	}
}
