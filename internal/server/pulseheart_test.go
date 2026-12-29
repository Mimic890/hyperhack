package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPulseHeartScript runs static/pulse-heart.js in node over a fake DOM: the
// factory enables the button, pointer presses toggle optimistically and animate
// (the glyph shrinks, the state flips at 40% and the count rolls), keyboard
// presses swap without a run, the promise result reconciles the state, and a
// rejected vote rolls everything back.
func TestPulseHeartScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the pulse heart test")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/pulse-heart.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), "pulse-heart.js")
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
class El {
  constructor(tag) { this.tag = tag; this.children = []; this.style = {}; this.dataset = {}; this.attrs = {};
    this.listeners = {}; this.className = ""; this.textContent = ""; this.disabled = false; }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = [...nodes]; this._text = ""; }
  setAttribute(n, v) { this.attrs[n] = String(v); }
  getAttribute(n) { return this.attrs[n]; }
  removeAttribute(n) { delete this.attrs[n]; }
  addEventListener(t, fn) { (this.listeners[t] ||= []).push(fn); }
  fire(t, ev = {}) { for (const fn of this.listeners[t] || []) fn(ev); }
  get offsetWidth() { return 42; }
  set textContent(v) { this._text = String(v); this.children = []; }
  get textContent() { return this.children.length ? this.children.map((c) => c.textContent).join("") : (this._text || ""); }
  querySelector(sel) {
    if (sel === "g") return findTag(this, "g");
    if (sel.startsWith(".")) return findClass(this, sel.slice(1));
    return null;
  }
}
const findTag = (el, tag) => {
  for (const c of el.children) {
    if (c.tag === tag) return c;
    const deep = findTag(c, tag);
    if (deep) return deep;
  }
  return null;
};
const findClass = (el, cls) => {
  for (const c of el.children) {
    if ((c.className || "").split(/\s+/).includes(cls)) return c;
    const deep = findClass(c, cls);
    if (deep) return deep;
  }
  return null;
};
const mkPulse = ({ liked, count, label }) => {
  const root = new El("button");
  root.disabled = true;
  root.dataset.liked = String(liked);
  root.dataset.count = String(count);
  root.dataset.label = label;
  root.setAttribute("aria-pressed", String(liked));
  const pill = new El("span"); pill.className = "pulse-heart__pill";
  const heart = new El("span"); heart.className = "pulse-heart__heart";
  const glyph = new El("g");
  const svg = new El("svg"); svg.append(glyph);
  heart.append(svg);
  const cnt = new El("span"); cnt.className = "pulse-heart__count";
  const sr = new El("span"); sr.className = "pulse-heart__sr";
  pill.append(heart, cnt, sr);
  root.append(pill);
  return { root, pill, heart, glyph, cnt, sr };
};
let now = 0, seq = 0;
const queue = new Map();
globalThis.performance = { now: () => now };
globalThis.requestAnimationFrame = (fn) => { const id = ++seq; queue.set(id, fn); return id; };
globalThis.cancelAnimationFrame = (id) => queue.delete(id);
const frame = (dt) => { now += dt; const fns = [...queue.values()]; queue.clear(); for (const fn of fns) fn(now); };
const frames = (n, dt = 16) => { for (let i = 0; i < n; i++) frame(dt); };
globalThis.window = globalThis;
globalThis.document = { createElement: (tag) => new El(tag) };
(0, eval)(src);
const out = {};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  const p = mkPulse({ liked: false, count: 2, label: "Like" });
  const ctl = window.hyperhackPulseHeart(p.root, {
    onChange: (liked, total) => Promise.resolve({ liked, total })
  });
  out.ready = !!ctl;
  ctl.enable();
  out.enabled = p.root.disabled === false;
  out.initialCount = p.cnt.textContent;
  out.initialSr = p.sr.textContent;
  out.initialPressed = p.root.getAttribute("aria-pressed");

  p.root.fire("pointerdown", { button: 0 });
  p.root.fire("click", { detail: 1 });
  out.pressedOptimistic = p.root.getAttribute("aria-pressed");
  frames(3);
  out.glyphMid = p.glyph.getAttribute("transform") || "";
  out.pillMid = p.pill.style.transform || "";
  out.likedBeforeSwap = p.root.dataset.liked;
  frames(22);
  out.likedAfterSwap = p.root.dataset.liked;
  out.rollPresent = !!p.cnt.querySelector(".pulse-heart__roll");
  frames(25);
  out.runningDone = p.root.dataset.running === undefined;
  out.glyphDone = p.glyph.getAttribute("transform") === undefined;
  out.pillDone = p.pill.style.transform === "";
  await Promise.resolve(); await Promise.resolve();
  await sleep(400);
  out.rolledCount = p.cnt.textContent;
  out.srAfter = p.sr.textContent;
  out.stateAfter = ctl.state();

  // Keyboard press: instant swap, no run.
  p.root.fire("keydown", {});
  p.root.fire("click", { detail: 0 });
  out.keyboardPressed = p.root.getAttribute("aria-pressed");
  out.keyboardLiked = p.root.dataset.liked;
  out.keyboardCount = p.cnt.textContent;
  out.keyboardRunning = p.root.dataset.running ?? null;
  await Promise.resolve(); await Promise.resolve();
  out.keyboardState = ctl.state();

  // Failed vote rolls back.
  const f = mkPulse({ liked: false, count: 0, label: "Like" });
  const fail = window.hyperhackPulseHeart(f.root, { onChange: () => Promise.reject(new Error("nope")) });
  fail.enable();
  f.root.fire("pointerdown", { button: 0 });
  f.root.fire("click", { detail: 1 });
  out.failPressed = f.root.getAttribute("aria-pressed");
  frames(3);
  await Promise.resolve(); await Promise.resolve();
  out.failReverted = f.root.getAttribute("aria-pressed") === "false" && f.root.dataset.liked === "false" && f.cnt.textContent === "0" && f.root.dataset.running === undefined;
  out.failState = fail.state();

  // Server truth wins after the press.
  const s = mkPulse({ liked: false, count: 9, label: "Like" });
  const srv = window.hyperhackPulseHeart(s.root, { onChange: () => Promise.resolve({ liked: true, total: 42 }) });
  srv.enable();
  s.root.fire("keydown", {});
  s.root.fire("click", { detail: 0 });
  await Promise.resolve(); await Promise.resolve();
  out.serverCount = s.cnt.textContent;
  out.serverState = srv.state();
  out.serverSr = s.sr.textContent;
  console.log(JSON.stringify(out));
})().catch((e) => { console.error(e && e.stack || e); process.exit(1); });
`
	out, err := exec.Command(node, "-e", script, scriptFile).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	// FailReverted is a boolean; decode into a looser shape instead.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	failReverted := string(raw["failReverted"]) == "true"
	_decode := func(key string, v any) {
		if err := json.Unmarshal(raw[key], v); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	if s := strings.TrimSpace(string(raw["ready"])); s != "true" {
		t.Error("factory missing")
	}
	if s := strings.TrimSpace(string(raw["enabled"])); s != "true" {
		t.Error("enable did not clear disabled")
	}
	var initialCount, initialSr, initialPressed, pressedOptimistic, glyphMid, pillMid string
	var likedBefore, likedAfter, rolledCount, srAfter, keyboardPressed, keyboardLiked, keyboardCount, failPressed, serverCount, serverSr string
	var rollPresent, runningDone, glyphDone, pillDone bool
	_decode("initialCount", &initialCount)
	_decode("initialSr", &initialSr)
	_decode("initialPressed", &initialPressed)
	_decode("pressedOptimistic", &pressedOptimistic)
	_decode("glyphMid", &glyphMid)
	_decode("pillMid", &pillMid)
	_decode("likedBeforeSwap", &likedBefore)
	_decode("likedAfterSwap", &likedAfter)
	_decode("rollPresent", &rollPresent)
	_decode("runningDone", &runningDone)
	_decode("glyphDone", &glyphDone)
	_decode("pillDone", &pillDone)
	_decode("rolledCount", &rolledCount)
	_decode("srAfter", &srAfter)
	_decode("keyboardPressed", &keyboardPressed)
	_decode("keyboardLiked", &keyboardLiked)
	_decode("keyboardCount", &keyboardCount)
	_decode("failPressed", &failPressed)
	_decode("serverCount", &serverCount)
	_decode("serverSr", &serverSr)
	var stateAfter, keyboardState, failState, serverState struct {
		Liked bool
		Total int
	}
	_decode("stateAfter", &stateAfter)
	_decode("keyboardState", &keyboardState)
	_decode("failState", &failState)
	_decode("serverState", &serverState)
	var keyboardRunning any
	_decode("keyboardRunning", &keyboardRunning)

	if initialCount != "2" || initialSr != "Like, 2" || initialPressed != "false" {
		t.Errorf("initial = %q %q %q", initialCount, initialSr, initialPressed)
	}
	if pressedOptimistic != "true" {
		t.Errorf("optimistic aria-pressed = %q", pressedOptimistic)
	}
	if glyphMid == "" || pillMid == "" {
		t.Errorf("no mid-run animation: glyph %q pill %q", glyphMid, pillMid)
	}
	if likedBefore != "false" || likedAfter != "true" {
		t.Errorf("flip = %q -> %q", likedBefore, likedAfter)
	}
	if !rollPresent {
		t.Error("count roll was not rendered")
	}
	if !runningDone || !glyphDone || !pillDone {
		t.Errorf("run did not clean up: running=%v glyph=%v pill=%v", runningDone, glyphDone, pillDone)
	}
	if rolledCount != "3" || srAfter != "Like, 3" || !stateAfter.Liked || stateAfter.Total != 3 {
		t.Errorf("after run = count %q sr %q state %+v", rolledCount, srAfter, stateAfter)
	}
	if keyboardPressed != "false" || keyboardLiked != "false" || keyboardCount != "2" || keyboardRunning != nil {
		t.Errorf("keyboard = %q %q %q %v", keyboardPressed, keyboardLiked, keyboardCount, keyboardRunning)
	}
	if keyboardState.Liked || keyboardState.Total != 2 {
		t.Errorf("keyboard state = %+v", keyboardState)
	}
	if failPressed != "true" || !failReverted || failState.Liked || failState.Total != 0 {
		t.Errorf("failed vote did not roll back: pressed %q reverted %v state %+v", failPressed, failReverted, failState)
	}
	if serverCount != "42" || !serverState.Liked || serverState.Total != 42 || serverSr != "Like, 42" {
		t.Errorf("server truth = %q %+v %q", serverCount, serverState, serverSr)
	}
}
