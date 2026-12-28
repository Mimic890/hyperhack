package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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
