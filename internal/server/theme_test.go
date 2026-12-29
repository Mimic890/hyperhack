package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nodeBin(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the theme tests")
		}
		t.Skip("node not installed")
	}
	return node
}

func themeScript(t *testing.T) string {
	t.Helper()
	src, err := webFS.ReadFile("web/static/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "theme.js")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// themeHarness runs theme.js in node over a small fake DOM: the theme select form,
// its three options and three color swatches. cfg.actions drives clicks and menu events.
const themeHarness = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const cfg = JSON.parse(process.argv[2]);
const listeners = {};
const focused = [];
let transitions = 0;
const created = [];

function el(tag) {
  return {
    tag, attrs: {}, dataset: {}, listeners: {},
    style: { setProperty(k, v) { this[k] = v; }, removeProperty() {} },
    setAttribute(k, v) { this.attrs[k] = String(v); },
    getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; },
    removeAttribute(k) { delete this.attrs[k]; },
    toggleAttribute(k, on) { if (on) this.attrs[k] = ""; else delete this.attrs[k]; },
    addEventListener(t, fn) { (this.listeners[t] ||= []).push(fn); },
    dispatch(t, ev) { for (const fn of this.listeners[t] || []) fn(ev || {}); },
    querySelector() { return null; },
    querySelectorAll() { return []; },
    closest() { return null; },
    getBoundingClientRect() { return { left: 10, top: 20, width: 40, height: 30 }; },
    focus() { focused.push(this); },
    contains() { return true; },
  };
}

const root = {
  dataset: {},
  hasAttribute(k) { return k === "data-theme" && "theme" in this.dataset; },
  classList: { add() {}, remove() {} },
  style: { setProperty() {}, removeProperty() {} },
};
if (cfg.htmlTheme) root.dataset.theme = cfg.htmlTheme;
if (cfg.htmlAccent) root.dataset.accent = cfg.htmlAccent;
let scheme = cfg.scheme || "light dark";
const meta = { setAttribute(k, v) { scheme = v; } };
const select = el("div");
const trigger = el("button");
trigger.dataset.ariaTheme = cfg.ariaTheme || "Theme";
trigger.offsetParent = null;
const menu = el("div");
let menuOpen = false;
menu.matches = (s) => s === ":popover-open" && menuOpen;
menu.hidePopover = () => { menuOpen = false; menu.dispatch("toggle", { newState: "closed" }); };
const list = el("div");
const pill = el("span");
pill.offsetHeight = 0;
const names = { system: cfg.nameSystem || "System", light: cfg.nameLight || "Light", dark: cfg.nameDark || "Dark" };
const options = ["system", "light", "dark"].map((value) => {
  const o = el("button");
  o.value = value;
  o.name = "theme";
  const check = el("span");
  const name = { textContent: names[value] };
  o.querySelector = (s) => s === ".glide-select__check" ? check : s === ".glide-select__name" ? name : null;
  o.closest = (s) => s === ".glide-select__option" || s === "button[name]" ? o : null;
  o._check = check;
  o._name = name;
  return o;
});
const swatches = ["orange", "blue", "purple"].map((value) => {
  const s = el("button");
  s.value = value;
  s.name = "accent";
  s.closest = (sel) => sel === "button[name]" ? s : null;
  return s;
});
const form = el("form");
form.querySelector = (sel) => ({
  ".glide-select": select, ".glide-select__trigger": trigger, ".glide-select__menu": menu,
  ".glide-select__list": list, ".glide-select__pill": pill
}[sel] || null);
form.querySelectorAll = (sel) => sel === ".glide-select__option" ? options : sel === ".theme-swatch" ? swatches : [];

const doc = {
  documentElement: root,
  readyState: "complete",
  cookie: cfg.cookie || "",
  querySelector(sel) {
    if (sel === 'meta[name="color-scheme"]') return meta;
    if (sel === "form.theme-prefs") return form;
    if (sel === ".glide-select__trigger") return trigger;
    return null;
  },
  createElement() {
    const e = el("div");
    e.remove = () => {};
    if (cfg.animate) {
      e.animate = (frames, opts) => { e.frames = frames; e.opts = opts; return { finished: Promise.resolve() }; };
    }
    created.push(e);
    return e;
  },
  body: { append() {} },
  addEventListener() {},
  activeElement: null,
};
if (cfg.hasVT) doc.startViewTransition = (cb) => { transitions++; cb(); return { finished: Promise.resolve() }; };
globalThis.document = doc;
globalThis.innerWidth = 800;
globalThis.innerHeight = 600;
globalThis.location = { protocol: "https:" };
globalThis.addEventListener = (t, fn) => (listeners[t] ||= []).push(fn);
globalThis.matchMedia = (q) => ({ matches: q === "(prefers-color-scheme: dark)" ? cfg.system === "dark" : false });
globalThis.getComputedStyle = () => ({ getPropertyValue: () => cfg.bg || "#fff", backgroundColor: "#fff" });
Object.defineProperty(globalThis, "navigator", { value: { userAgent: cfg.ua || "Mozilla/5.0 Chrome/130" }, configurable: true });
(0, eval)(src);

const ev = (over) => Object.assign({
  button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false,
  detail: 1, clientX: 120, clientY: 30, preventDefault() { this.defaultPrevented = true; },
}, over);
const byValue = (arr, v) => arr.find((x) => x.value === v);
for (const a of cfg.actions || []) {
  if (a.type === "click") form.dispatch("click", ev({ target: byValue(options, a.value) }));
  else if (a.type === "accent") form.dispatch("click", ev({ target: byValue(swatches, a.value) }));
  else if (a.type === "open") { menuOpen = true; menu.dispatch("toggle", { newState: "open" }); }
  else if (a.type === "close") { menuOpen = false; menu.dispatch("toggle", { newState: "closed" }); }
  else if (a.type === "over") list.dispatch("pointerover", { pointerType: "mouse", target: byValue(options, a.value) });
  else if (a.type === "overTouch") list.dispatch("pointerover", { pointerType: "touch", target: byValue(options, a.value) });
  else if (a.type === "focus") list.dispatch("focusin", { target: byValue(options, a.value) });
  else if (a.type === "key") menu.dispatch("keydown", ev({ key: a.key, target: a.from ? byValue(options, a.from) : options[Math.max(0, a.index || 0)] }));
  else if (a.type === "swapend") select.dispatch("animationend", { animationName: "gs-swap" });
}
const done = () => {
  const el0 = created[0];
  process.stdout.write(JSON.stringify({
    theme: root.dataset.theme || "",
    accent: root.dataset.accent || "",
    scheme,
    cookie: doc.cookie,
    label: trigger.attrs["aria-label"] || "",
    expanded: trigger.attrs["aria-expanded"] || "",
    selected: options.map((o) => o.attrs["aria-selected"] || ""),
    checks: options.map((o) => "data-on" in o._check.attrs),
    pressed: swatches.map((s) => s.attrs["aria-pressed"] || ""),
    pill: pill.style.transform || "",
    pillOpacity: pill.style.opacity || "",
    pillDur: pill.style.transitionDuration || "",
    live: "live" in list.dataset,
    focusIndex: focused.length ? options.indexOf(focused[focused.length - 1]) : -1,
    focusCount: focused.length,
    menuOpen,
    transitions,
    created: created.length,
    discClass: el0 ? el0.className : "",
    discWidth: el0 && el0.style ? el0.style.width : "",
    discFrames: el0 && el0.frames ? el0.frames.map((f) => Object.keys(f).sort().join(",") + ":" + (f.transform || "")) : [],
    discDuration: el0 && el0.opts ? el0.opts.duration : 0,
    swapAttr: "swap" in select.dataset,
  }));
};
if (cfg.async) setTimeout(done, 20); else done();`

type themeResult struct {
	Theme, Accent, Scheme, Cookie string
	Label, Expanded               string
	Selected                      []string
	Checks                        []bool
	Pressed                       []string
	Pill, PillOpacity, PillDur    string
	Live                          bool
	FocusIndex, FocusCount        int
	MenuOpen                      bool
	Transitions, Created          int
	DiscClass, DiscWidth          string
	DiscFrames                    []string
	DiscDuration                  int
	SwapAttr                      bool
}

func runTheme(t *testing.T, cfg map[string]any) themeResult {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(nodeBin(t), "-e", themeHarness, themeScript(t), string(raw))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got themeResult
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output %s: %v", out, err)
	}
	return got
}

// TestThemeRevealAppliesCookie: a page rendered before the theme or color switch (prerender
// or HTTP cache) must take the cookies on pagereveal, even when its HTML had neither attribute.
func TestThemeRevealAppliesCookie(t *testing.T) {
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
process.stdout.write(JSON.stringify({ theme: root.dataset.theme || "", accent: root.dataset.accent || "", scheme }));`
	for _, tc := range []struct {
		name, html, load, now, want, wantAccent, wantScheme string
	}{
		{"prerendered without a cookie", "", "", "theme=dark", "dark", "", "dark"},
		{"stale light html", "light", "theme=light", "theme=dark", "dark", "", "dark"},
		{"stale dark html", "dark", "theme=dark", "theme=light", "light", "", "light"},
		{"already matching", "dark", "theme=dark", "theme=dark", "dark", "", "dark"},
		{"theme cookie cleared returns to system", "dark", "theme=dark", "", "", "", "light dark"},
		{"accent from a cookie", "", "", "accent=purple", "", "purple", "light dark"},
		{"stale accent removed", "", "accent=purple", "", "", "", "light dark"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(nodeBin(t), "-e", script, scriptFile, tc.html, tc.load, tc.now)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("node: %v", err)
			}
			var got struct{ Theme, Accent, Scheme string }
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("output %s: %v", out, err)
			}
			if got.Theme != tc.want || got.Accent != tc.wantAccent || got.Scheme != tc.wantScheme {
				t.Errorf("theme = %q, accent = %q, scheme = %q; want %q, %q, %q", got.Theme, got.Accent, got.Scheme, tc.want, tc.wantAccent, tc.wantScheme)
			}
		})
	}
}

// TestThemeSelectPicks: the three theme rows pin or clear the theme cookie; "system" is
// the absence of data-theme and of the cookie, so later system changes are followed.
func TestThemeSelectPicks(t *testing.T) {
	const pinned = "; Path=/; Max-Age=31536000; SameSite=Lax; Secure"
	const cleared = "theme=; Path=/; Max-Age=0; SameSite=Lax; Secure"
	for _, tc := range []struct {
		name, sys, html, cookie, click string
		theme, scheme, wantCookie      string
		label                          string
		selected                       [3]string
	}{
		{"system light, pick dark", "light", "", "", "dark", "dark", "dark", "theme=dark" + pinned, "Theme: Dark", [3]string{"false", "false", "true"}},
		{"system dark, pick light", "dark", "", "", "light", "light", "light", "theme=light" + pinned, "Theme: Light", [3]string{"false", "true", "false"}},
		// Picking the scheme the system already shows pins it now instead of following the system.
		{"system light, pick light pins it", "light", "", "", "light", "light", "light", "theme=light" + pinned, "Theme: Light", [3]string{"false", "true", "false"}},
		{"explicit dark, pick system clears", "dark", "dark", "theme=dark", "system", "", "light dark", cleared, "Theme: System", [3]string{"true", "false", "false"}},
		{"explicit light, pick system clears", "light", "light", "theme=light", "system", "", "light dark", cleared, "Theme: System", [3]string{"true", "false", "false"}},
		{"already system, pick system keeps no cookie", "light", "", "", "system", "", "light dark", "", "Theme: System", [3]string{"true", "false", "false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runTheme(t, map[string]any{
				"system": tc.sys, "htmlTheme": tc.html, "cookie": tc.cookie,
				"actions": []map[string]any{{"type": "click", "value": tc.click}},
			})
			if got.Theme != tc.theme || got.Scheme != tc.scheme || got.Cookie != tc.wantCookie {
				t.Errorf("theme = %q, scheme = %q, cookie = %q; want %q, %q, %q", got.Theme, got.Scheme, got.Cookie, tc.theme, tc.scheme, tc.wantCookie)
			}
			if got.Label != tc.label {
				t.Errorf("label = %q, want %q", got.Label, tc.label)
			}
			for i, sel := range tc.selected {
				if got.Selected[i] != sel || got.Checks[i] != (sel == "true") {
					t.Errorf("option %d: aria-selected = %q, check = %v; want %q", i, got.Selected[i], got.Checks[i], sel)
				}
			}
		})
	}
}

// TestThemeSelectAccent: a swatch sets data-accent and the accent cookie, keeps the menu
// open for previewing the other colors and marks only the picked swatch.
func TestThemeSelectAccent(t *testing.T) {
	got := runTheme(t, map[string]any{
		"system": "light", "htmlAccent": "blue", "cookie": "accent=blue",
		"actions": []map[string]any{
			{"type": "open"},
			{"type": "accent", "value": "purple"},
		},
	})
	if got.Accent != "purple" {
		t.Errorf("accent = %q", got.Accent)
	}
	if want := "accent=purple; Path=/; Max-Age=31536000; SameSite=Lax; Secure"; got.Cookie != want {
		t.Errorf("cookie = %q, want %q", got.Cookie, want)
	}
	if !got.MenuOpen {
		t.Error("menu closed on a color pick")
	}
	if strings.Join(got.Pressed, ",") != "false,false,true" {
		t.Errorf("aria-pressed = %v", got.Pressed)
	}
	got = runTheme(t, map[string]any{
		"system": "light", "htmlAccent": "blue", "cookie": "accent=blue",
		"actions": []map[string]any{{"type": "accent", "value": "orange"}},
	})
	if got.Accent != "orange" || strings.Join(got.Pressed, ",") != "true,false,false" {
		t.Errorf("orange pick = %q pressed %v", got.Accent, got.Pressed)
	}
}

// TestThemeSelectMenu: the pill starts on the selected row, glides on hover, jumps on
// keyboard focus, hides when the popover closes; a theme pick closes the menu and plays
// the label blur swap.
func TestThemeSelectMenu(t *testing.T) {
	got := runTheme(t, map[string]any{
		"system": "dark", "htmlTheme": "dark", "cookie": "theme=dark",
		"actions": []map[string]any{{"type": "open"}},
	})
	if got.Pill != "translateY(70px)" || got.PillOpacity != "1" || !got.Live || got.FocusIndex != 2 || got.Expanded != "true" {
		t.Errorf("open state: pill %q opacity %q live %v focus %d expanded %q", got.Pill, got.PillOpacity, got.Live, got.FocusIndex, got.Expanded)
	}
	got = runTheme(t, map[string]any{
		"system": "light", "htmlTheme": "light", "cookie": "theme=light",
		"actions": []map[string]any{
			{"type": "open"},
			{"type": "over", "value": "system"},
		},
	})
	if got.Pill != "translateY(0px)" || got.PillDur != "" {
		t.Errorf("hover glide: pill %q duration %q", got.Pill, got.PillDur)
	}
	got = runTheme(t, map[string]any{
		"system": "light", "htmlTheme": "light", "cookie": "theme=light",
		"actions": []map[string]any{
			{"type": "open"},
			{"type": "key", "key": "ArrowUp", "index": 1},
		},
	})
	if got.Pill != "translateY(0px)" || got.PillDur != "0ms, 150ms" || got.FocusIndex != 0 {
		t.Errorf("keyboard move: pill %q duration %q focus %d", got.Pill, got.PillDur, got.FocusIndex)
	}
	got = runTheme(t, map[string]any{
		"system": "light", "htmlTheme": "light", "cookie": "theme=light",
		"actions": []map[string]any{{"type": "open"}, {"type": "close"}},
	})
	if got.PillOpacity != "0" || got.Live || got.Expanded != "false" {
		t.Errorf("closed state: opacity %q live %v expanded %q", got.PillOpacity, got.Live, got.Expanded)
	}
	got = runTheme(t, map[string]any{
		"system": "light", "htmlTheme": "light", "cookie": "theme=light",
		"actions": []map[string]any{{"type": "open"}, {"type": "click", "value": "dark"}},
	})
	if !got.MenuOpen || !got.SwapAttr || got.Pill != "translateY(70px)" {
		t.Errorf("after pick: menu open %v swap %v pill %q; the menu stays open and the pill rests on the picked row", got.MenuOpen, got.SwapAttr, got.Pill)
	}
}

// TestThemeWaveDisc: WebKit takes the click-point disc and animates only transform,
// because WebKit clips View Transition snapshots on the main thread; other engines keep
// the View Transition snapshots when the API exists, phones included, so the circle
// reveals the page instead of a flat colour.
func TestThemeWaveDisc(t *testing.T) {
	for _, tc := range []struct {
		name, ua, click, hasVT, sysDark string
		disc, transitions               int
		theme, first                    string
	}{
		{"iphone safari takes the disc even with view transitions",
			"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.2 Mobile/15E148 Safari/604.1",
			"dark", "hasvt", "light", 1, 0, "dark", "transform:scale(0)"},
		{"android chrome keeps view transitions",
			"Mozilla/5.0 (Linux; Android 14; Pixel 8 Pro) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Mobile Safari/537.36",
			"dark", "hasvt", "light", 0, 1, "dark", ""},
		{"android firefox keeps view transitions",
			"Mozilla/5.0 (Android 16; Mobile; rv:162.0) Gecko/162.0 Firefox/162.0",
			"light", "hasvt", "dark", 0, 1, "light", ""},
		{"desktop chrome keeps view transitions",
			"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
			"dark", "hasvt", "light", 0, 1, "dark", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runTheme(t, map[string]any{
				"ua": tc.ua, "hasVT": tc.hasVT, "system": tc.sysDark, "animate": true, "async": true,
				"actions": []map[string]any{{"type": "click", "value": tc.click}},
			})
			if got.Created != tc.disc || got.Transitions != tc.transitions {
				t.Errorf("disc = %d, transitions = %d; want %d, %d", got.Created, got.Transitions, tc.disc, tc.transitions)
			}
			if tc.disc == 1 {
				if got.DiscClass != "theme-wave" || got.DiscWidth != "1000px" {
					t.Errorf("disc class = %q, width = %q", got.DiscClass, got.DiscWidth)
				}
				if len(got.DiscFrames) != 2 || !strings.HasPrefix(got.DiscFrames[0], tc.first) || !strings.HasPrefix(got.DiscFrames[1], "transform:scale(") {
					t.Errorf("disc frames = %v", got.DiscFrames)
				}
				if got.DiscDuration != 480 {
					t.Errorf("disc duration = %d", got.DiscDuration)
				}
			}
			if got.Theme != tc.theme {
				t.Errorf("theme = %q, want %q", got.Theme, tc.theme)
			}
		})
	}
}

// TestAccentMix: a site color pick walks the three accent tokens from the current
// color to the picked one along the Oklab chord over 600ms, sets the cookie and the
// attribute at once, and clears the inline tokens when it lands on the target.
func TestAccentMix(t *testing.T) {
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
let NOW = 1000;
globalThis.performance = { now: () => NOW };
let seq = 0;
const rafQ = new Map();
globalThis.requestAnimationFrame = (fn) => { const id = ++seq; rafQ.set(id, fn); return id; };
globalThis.cancelAnimationFrame = (id) => rafQ.delete(id);
const step = (t) => { NOW = t; const q = [...rafQ.values()]; rafQ.clear(); for (const fn of q) fn(t); };
const events = [];
class CE { constructor(type, init) { this.type = type; this.detail = init && init.detail; } }
globalThis.CustomEvent = CE;

const PAL = {
  blue: ["#1D4ED8", "#1D4ED8", "rgba(29, 78, 216, 0.1)"],
  orange: ["#BA3A0C", "#BA3A0C", "rgba(186, 58, 12, 0.1)"],
  purple: ["#7C3AED", "#7C3AED", "rgba(124, 58, 237, 0.1)"]
};
const parseCSS = (v) => {
  let m = String(v).match(/^#([0-9a-f]{6})$/i);
  if (m) return [parseInt(m[1].slice(0, 2), 16), parseInt(m[1].slice(2, 4), 16), parseInt(m[1].slice(4, 6), 16), 255];
  m = String(v).match(/rgba?\(([^)]+)\)/);
  if (m) {
    const p = m[1].split(/[,\s/]+/).filter(Boolean).map(Number);
    return [Math.round(p[0]), Math.round(p[1]), Math.round(p[2]), Math.round((p.length > 3 ? p[3] : 1) * 255)];
  }
  return [0, 0, 0, 255];
};
const inline = {};
const root = {
  dataset: { accent: "blue" },
  classList: { set: new Set(), add(...c) { c.forEach((x) => this.set.add(x)); }, remove(...c) { c.forEach((x) => this.set.delete(x)); }, contains(x) { return this.set.has(x); } },
  style: {
    setProperty(k, v) { inline[k] = v; },
    removeProperty(k) { delete inline[k]; },
    getPropertyValue(k) { return inline[k] || ""; }
  }
};
const mk = () => ({
  style: {}, dataset: {}, attrs: {}, listeners: {},
  classList: { add() {}, remove() {} },
  setAttribute(k, v) { this.attrs[k] = String(v); },
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; },
  removeAttribute(k) { delete this.attrs[k]; },
  toggleAttribute(k, on) { if (on) this.attrs[k] = ""; else delete this.attrs[k]; },
  addEventListener(t, fn) { (this.listeners[t] ||= []).push(fn); },
  dispatch(t, ev) { for (const fn of this.listeners[t] || []) fn(ev); },
  querySelector() { return null; },
  querySelectorAll() { return []; },
  closest() { return null; },
  contains() { return false; },
  matches() { return false; },
  focus() {},
  getBoundingClientRect() { return { left: 0, top: 0, width: 40, height: 30 }; }
});
const select = mk(), trigger = mk(), menu = mk(), list = mk(), pill = mk();
trigger.dataset.ariaTheme = "Theme";
pill.offsetHeight = 0;
const swatches = ["orange", "blue", "purple"].map((value) => {
  const s = mk();
  s.value = value;
  s.name = "accent";
  s.closest = (sel) => (sel === "button[name]" ? s : null);
  return s;
});
const form = mk();
form.contains = () => true;
form.querySelector = (sel) => ({ ".glide-select": select, ".glide-select__trigger": trigger, ".glide-select__menu": menu, ".glide-select__list": list, ".glide-select__pill": pill }[sel] || null);
form.querySelectorAll = (sel) => (sel === ".theme-swatch" ? swatches : []);
const docListeners = {};
const doc = {
  documentElement: root,
  readyState: "complete",
  cookie: "",
  querySelector(sel) {
    if (sel === 'meta[name="color-scheme"]') return { setAttribute() {} };
    if (sel === "form.theme-prefs") return form;
    return null;
  },
  querySelectorAll() { return []; },
  createElement() {
    return {
      getContext() {
        return {
          fillStyle: "#000000",
          clearRect() {},
          fillRect() {},
          getImageData() { return { data: parseCSS(this.fillStyle) }; }
        };
      }
    };
  },
  addEventListener(t, fn) { (docListeners[t] ||= []).push(fn); },
  dispatchEvent(ev) {
    if (ev.type === "accentmix") events.push(ev.detail);
    return true;
  }
};
globalThis.document = doc;
globalThis.location = { protocol: "https:" };
globalThis.addEventListener = () => {};
globalThis.matchMedia = () => ({ matches: false });
globalThis.getComputedStyle = (el) => ({
  backgroundColor: "#fff",
  getPropertyValue(name) {
    const idx = { "--uv": 0, "--ember": 1, "--uv-soft": 2 }[name];
    if (idx === undefined) return "";
    if (name in inline) return inline[name];
    const a = PAL[el.dataset && el.dataset.accent] ? el.dataset.accent : "blue";
    return PAL[a][idx];
  }
});
(0, eval)(src);
const click = (btn) => form.dispatch("click", { target: btn, button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false, detail: 1, clientX: 5, clientY: 5, preventDefault() {} });
const out = {};
click(swatches[0]); // orange
out.start = {
  accent: root.dataset.accent,
  mixing: root.classList.contains("accent-mixing"),
  inline: inline["--uv"] || "",
  cookie: doc.cookie
};
step(1300);
out.mid = {
  inline: inline["--uv"] || "",
  mixing: root.classList.contains("accent-mixing"),
  lastDone: events.length ? events[events.length - 1].done : null
};
step(1605);
out.end = {
  accent: root.dataset.accent,
  mixing: root.classList.contains("accent-mixing"),
  inline: inline["--uv"] || "",
  computed: getComputedStyle(root).getPropertyValue("--uv"),
  lastDone: events.length ? events[events.length - 1].done : null,
  frames: events.length,
  cookie: doc.cookie
};
process.stdout.write(JSON.stringify(out));`
	out, err := exec.Command(nodeBin(t), "-e", script, scriptFile).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got struct {
		Start struct {
			Accent, Inline, Cookie string
			Mixing                 bool
		}
		Mid struct {
			Inline   string
			Mixing   bool
			LastDone *bool
		}
		End struct {
			Accent, Inline, Computed, Cookie string
			Mixing                           bool
			LastDone                         *bool
			Frames                           int
		}
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output %s: %v", out, err)
	}
	if got.Start.Accent != "orange" || !got.Start.Mixing || !strings.HasPrefix(got.Start.Inline, "rgba(29, 78, 216") || !strings.Contains(got.Start.Cookie, "accent=orange") {
		t.Errorf("start = %+v", got.Start)
	}
	if !got.Mid.Mixing || got.Mid.LastDone == nil || *got.Mid.LastDone || got.Mid.Inline == "" || got.Mid.Inline == got.Start.Inline {
		t.Errorf("mid = %+v", got.Mid)
	}
	if got.End.Accent != "orange" || got.End.Mixing || got.End.Inline != "" || got.End.Computed != "#BA3A0C" || got.End.LastDone == nil || !*got.End.LastDone {
		t.Errorf("end = %+v", got.End)
	}
	if got.End.Frames < 2 || !strings.Contains(got.End.Cookie, "accent=orange") {
		t.Errorf("frames/cookie = %d %q", got.End.Frames, got.End.Cookie)
	}
}
