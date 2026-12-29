package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestSpecularScript runs static/specular.js in node over a fake DOM, a fake WebGL2
// context and a fake 2D canvas: all buttons share one GL context, every button
// (bordered or not) stays dark until hovered or pressed, the pointer near a button
// does not light it, and a theme change recolors the rim.
func TestSpecularScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the specular test")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/specular.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), "specular.js")
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const mode = process.argv[2] || "mouse";
let glCount = 0;
const draws = [];
const makeGL = () => {
  glCount++;
  const uniforms = {};
  const gl = {
    VERTEX_SHADER: 1, FRAGMENT_SHADER: 2, COMPILE_STATUS: 3, LINK_STATUS: 4,
    ARRAY_BUFFER: 5, STATIC_DRAW: 6, FLOAT: 7, TRIANGLES: 8, COLOR_BUFFER_BIT: 9,
    createShader: () => ({}), shaderSource() {}, compileShader() {}, getShaderParameter: () => true,
    deleteShader() {}, createProgram: () => ({}), attachShader() {}, bindAttribLocation() {},
    linkProgram() {}, getProgramParameter: () => true, deleteProgram() {},
    getUniformLocation: (p, n) => n,
    createBuffer: () => ({}), createVertexArray: () => ({}), bindVertexArray() {},
    bindBuffer() {}, bufferData() {}, enableVertexAttribArray() {}, vertexAttribPointer() {},
    viewport() {}, clearColor() {}, clear() {}, useProgram() {},
    uniform1f: (n, v) => { uniforms[n] = v; },
    uniform2f: (n, a, b) => { uniforms[n] = [a, b]; },
    uniform3fv: (n, v) => { uniforms[n] = v.slice(); },
    drawArrays() { draws.push(JSON.parse(JSON.stringify(uniforms))); }
  };
  return gl;
};
const parseFill = (v) => {
  if (typeof v !== "string") return [255, 255, 255];
  let m = v.match(/^#([0-9a-f]{6})$/i);
  if (m) return [parseInt(m[1].slice(0, 2), 16), parseInt(m[1].slice(2, 4), 16), parseInt(m[1].slice(4, 6), 16)];
  return [255, 255, 255];
};
const make2d = (canvas) => {
  const ctx = {
    canvas, fillStyle: "#000000", lastDraw: null, clears: 0,
    clearRect() { ctx.clears++; },
    fillRect() {},
    getImageData() { const c = parseFill(ctx.fillStyle); return { data: [c[0], c[1], c[2], 255] }; },
    drawImage() { ctx.lastDraw = draws[draws.length - 1] || null; ctx.draws = (ctx.draws || 0) + 1; }
  };
  return ctx;
};
const els = [];
const mkButton = (name, o) => {
  const canvas = { width: 0, height: 0, className: "specular-button__light" };
  const ctx = make2d(canvas);
  canvas.getContext = (t) => (t === "2d" ? ctx : null);
  const el = {
    name, className: "specular-button " + name, finished: false,
    offsetWidth: o.w, offsetHeight: o.h, disabled: false,
    border: o.border || "0px", radius: o.radius || "12px", inBar: !!o.inBar,
    rect: { left: o.left, top: o.top, width: o.w, height: o.h },
    listeners: {},
    querySelector(sel) { return sel === ".specular-button__light" ? canvas : null; },
    closest(sel) { return el.inBar && sel.includes(".foot") ? {} : null; },
    getBoundingClientRect() { return { left: el.rect.left, top: el.rect.top, width: el.rect.width, height: el.rect.height }; },
    addEventListener(t, fn) { (el.listeners[t] ||= []).push(fn); },
    canvas, ctx
  };
  els.push(el);
  return el;
};
const topbar = mkButton("topbar", { w: 55, h: 38, inBar: true, left: 1000, top: 10 });
const footer = mkButton("footer", { w: 44, h: 44, inBar: true, left: 100, top: 800 });
const vote = mkButton("vote", { w: 63, h: 44, border: "1px", left: 100, top: 300 });
const copy = mkButton("copy", { w: 44, h: 44, left: 300, top: 300 });

const rootProps = { "--uv": "#1D4ED8" };
const created = [];
const doc = {
  documentElement: { addEventListener() {} },
  querySelectorAll: (sel) => (sel === ".specular-button" ? els : []),
  createElement: (tag) => {
    const c = { width: 0, height: 0, tag };
    c.getContext = (type) => {
      if (type === "webgl2") return makeGL();
      return make2d(c);
    };
    created.push(c);
    return c;
  },
  fonts: undefined,
  addEventListener() {}
};
globalThis.document = doc;
globalThis.window = globalThis;
globalThis.window.devicePixelRatio = mode === "touch" ? 3 : 2;
globalThis.matchMedia = () => ({ matches: mode === "touch" });
globalThis.getComputedStyle = (el) => {
  if (el === doc.documentElement) return { getPropertyValue: (n) => rootProps[n] || "" };
  const style = el.border === "0px" ? "none" : "solid";
  return {
    borderTopWidth: el.border, borderRightWidth: el.border, borderBottomWidth: el.border, borderLeftWidth: el.border,
    borderTopStyle: style, borderRightStyle: style, borderBottomStyle: style, borderLeftStyle: style,
    borderTopLeftRadius: el.radius
  };
};
const winListeners = {};
globalThis.addEventListener = (t, fn) => { (winListeners[t] ||= []).push(fn); };
let rafSeq = 0;
const rafQueue = new Map();
globalThis.requestAnimationFrame = (fn) => { const id = ++rafSeq; rafQueue.set(id, fn); return id; };
globalThis.cancelAnimationFrame = (id) => rafQueue.delete(id);
const observers = { ro: [], io: [], mo: [] };
globalThis.ResizeObserver = class { constructor(fn) { this.fn = fn; observers.ro.push(this); } observe() {} disconnect() {} };
globalThis.IntersectionObserver = class { constructor(fn) { this.fn = fn; observers.io.push(this); } observe() {} disconnect() {} };
globalThis.MutationObserver = class { constructor(fn) { this.fn = fn; observers.mo.push(this); } observe() {} disconnect() {} };

(0, eval)(src);
let clock = 0;
const frame = (now = 0) => { clock = Math.max(now, clock + 16); const q = [...rafQueue.values()]; rafQueue.clear(); for (const fn of q) fn(clock); };
const run = (from, n) => { for (let i = 0; i < n; i++) frame(from + i * 16); };
const drawOf = (el, key) => (el.ctx.lastDraw ? el.ctx.lastDraw[key] : null);
const out = { glCount, buttons: {} };

// First frames: every visible button draws once; idle intensities differ.
run(16, 2);
out.glCount = glCount;
out.initial = {
  topbar: drawOf(topbar, "uIntensity"),
  footer: drawOf(footer, "uIntensity"),
  vote: drawOf(vote, "uIntensity"),
  copy: drawOf(copy, "uIntensity"),
  voteColor: drawOf(vote, "uLineColor"),
  canvases: els.map((e) => [e.canvas.width, e.canvas.height]),
  glCanvas: created.length // probe + shared GL canvas
};

const move = (x, y, type = "mouse") => { for (const fn of winListeners.pointermove || []) fn({ clientX: x, clientY: y, pointerType: type }); };
const down = (el, x, y) => { for (const fn of el.listeners.pointerdown || []) fn({ clientX: x, clientY: y, pointerType: "mouse" }); };
const up = (x, y, type = "mouse") => { for (const fn of winListeners.pointerup || []) fn({ clientX: x, clientY: y, pointerType: type }); };
// Pointer passing near the bordered vote button must not light it.
move(110, 250);
run(100, 20);
out.voteNear = drawOf(vote, "uIntensity");
// Pointer inside it: its light rises to full, the others stay dark.
move(110, 310);
run(100, 80);
out.voteHover = { intensity: drawOf(vote, "uIntensity"), topbar: drawOf(topbar, "uIntensity"), copy: drawOf(copy, "uIntensity") };

// Pointer inside the top bar and the footer buttons: ghost lights only while over them.
move(1010, 20);
run(200, 80);
out.topbarHover = { intensity: drawOf(topbar, "uIntensity"), vote: drawOf(vote, "uIntensity") };
move(110, 810);
run(300, 80);
out.footerHover = { intensity: drawOf(footer, "uIntensity"), topbar: drawOf(topbar, "uIntensity") };

// Press on the footer button: press raises intensity past hover and widens the window.
down(footer, 110, 810);
frame(310);
out.footerPress = { intensity: drawOf(footer, "uIntensity"), window: drawOf(footer, "uWindow") };
up(110, 810);
move(500, 500);
run(320, 120);
out.afterLeave = { footer: drawOf(footer, "uIntensity"), vote: drawOf(vote, "uIntensity") };

// Theme change: the accent token recolors the rim on the next draw.
rootProps["--uv"] = "#FB923C";
for (const o of observers.mo) o.fn();
frame(2300);
out.theme = { voteColor: drawOf(vote, "uLineColor"), topbarColor: drawOf(topbar, "uLineColor") };

// Resize: the canvas backing store follows the new border box (2x ratio + 48px pad).
vote.rect.width = 100;
for (const o of observers.ro) o.fn([{ target: vote, borderBoxSize: [{ inlineSize: 100, blockSize: 50 }] }]);
frame(2340);
out.resize = { canvas: [vote.canvas.width, vote.canvas.height] };

if (mode === "touch") {
  for (let i = 0; i < 80; i++) frame();
  out.touchCanvases = els.map((e) => [e.canvas.width, e.canvas.height]);
  // Touch moves do not drive a hover light.
  for (const fn of winListeners.pointermove || []) fn({ clientX: 1010, clientY: 20, pointerType: "touch" });
  run(3000, 5);
  out.touchMove = drawOf(topbar, "uIntensity");
  // A finger press lights the button, lifting it fades quickly and clears press.
  for (const fn of topbar.listeners.pointerdown || []) fn({ clientX: 1010, clientY: 20, pointerType: "touch" });
  run(3200, 12);
  out.touchDown = drawOf(topbar, "uIntensity");
  const beforeUp = [footer.ctx.draws || 0, vote.ctx.draws || 0, copy.ctx.draws || 0];
  for (const fn of winListeners.pointerup || []) fn({ clientX: 1010, clientY: 20, pointerType: "touch" });
  run(3400, 10);
  out.touchUp = drawOf(topbar, "uIntensity");
  out.touchUpWindow = drawOf(topbar, "uWindow");
  run(3600, 40);
  out.touchUpLate = drawOf(topbar, "uIntensity");
  // A touch drag (scroll) drops the light as soon as the finger moves.
  for (const fn of topbar.listeners.pointerdown || []) fn({ clientX: 1010, clientY: 20, pointerType: "touch" });
  run(4000, 6);
  out.touchDragDown = drawOf(topbar, "uIntensity");
  for (const fn of winListeners.pointermove || []) fn({ clientX: 1060, clientY: 70, pointerType: "touch" });
  run(4100, 10);
  out.touchDrag = drawOf(topbar, "uIntensity");
  for (const fn of winListeners.pointerup || []) fn({ pointerType: "touch" });
  // Only the lit button fades on lift; other canvases are not redrawn.
  out.touchUpOthers = [footer.ctx.draws || 0, vote.ctx.draws || 0, copy.ctx.draws || 0].map((n, i) => n - beforeUp[i]);
}

process.stdout.write(JSON.stringify(out));`
	out, err := exec.Command(node, "-e", script, scriptFile).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got struct {
		GlCount  int
		VoteNear float64
		Initial  struct {
			Topbar, Footer, Vote, Copy float64
			VoteColor                  []float64
			Canvases                   [][2]int
			GlCanvas                   int
		}
		VoteHover struct {
			Intensity, Topbar, Copy float64
		}
		TopbarHover struct {
			Intensity, Vote float64
		}
		FooterHover struct {
			Intensity, Topbar float64
		}
		FooterPress struct {
			Intensity float64
			Window    [2]float64
		}
		AfterLeave struct {
			Footer, Vote float64
		}
		Theme struct {
			VoteColor, TopbarColor []float64
		}
		Resize struct {
			Canvas [2]int
		}
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output %s: %v", out, err)
	}
	if got.GlCount != 1 {
		t.Errorf("one shared WebGL2 context for %d buttons, got %d", 4, got.GlCount)
	}
	if got.Initial.Topbar != 0 || got.Initial.Footer != 0 || got.Initial.Copy != 0 || got.Initial.Vote != 0 {
		t.Errorf("buttons idle at 0: topbar %v footer %v copy %v vote %v", got.Initial.Topbar, got.Initial.Footer, got.Initial.Copy, got.Initial.Vote)
	}
	if got.VoteNear != 0 {
		t.Errorf("pointer near the vote button lit it: %v", got.VoteNear)
	}
	// #1D4ED8 = 29, 78, 216 over 255
	if len(got.Initial.VoteColor) != 3 || got.Initial.VoteColor[0] < 0.11 || got.Initial.VoteColor[0] > 0.12 || got.Initial.VoteColor[2] < 0.84 || got.Initial.VoteColor[2] > 0.86 {
		t.Errorf("initial line color = %v, want #1D4ED8", got.Initial.VoteColor)
	}
	// 2x ratio: (w + 48) * 2, (h + 48) * 2
	wantCanvas := [][2]int{{206, 172}, {184, 184}, {222, 184}, {184, 184}}
	for i, want := range wantCanvas {
		if got.Initial.Canvases[i] != want {
			t.Errorf("canvas %d = %v, want %v", i, got.Initial.Canvases[i], want)
		}
	}
	if got.VoteHover.Intensity < 0.9 || got.VoteHover.Topbar != 0 || got.VoteHover.Copy != 0 {
		t.Errorf("vote hover = %v, topbar = %v, copy = %v", got.VoteHover.Intensity, got.VoteHover.Topbar, got.VoteHover.Copy)
	}
	if got.TopbarHover.Intensity < 0.9 || got.TopbarHover.Vote > 0.5 {
		t.Errorf("topbar hover = %v, vote = %v", got.TopbarHover.Intensity, got.TopbarHover.Vote)
	}
	if got.FooterHover.Intensity < 0.9 || got.FooterHover.Topbar > 0.05 {
		t.Errorf("footer hover = %v, topbar = %v", got.FooterHover.Intensity, got.FooterHover.Topbar)
	}
	if got.FooterPress.Intensity <= got.FooterHover.Intensity || got.FooterPress.Window[0] <= 10.0/360 {
		t.Errorf("press = %v window %v, want above hover %v and wider window", got.FooterPress.Intensity, got.FooterPress.Window, got.FooterHover.Intensity)
	}
	if got.AfterLeave.Footer > 0.05 || got.AfterLeave.Vote > 0.05 {
		t.Errorf("after leaving: footer = %v, vote = %v, want both near 0", got.AfterLeave.Footer, got.AfterLeave.Vote)
	}
	// #FB923C = 251, 146, 60 => 0.984, 0.573, 0.235
	if len(got.Theme.VoteColor) != 3 || got.Theme.VoteColor[0] < 0.98 || got.Theme.VoteColor[1] < 0.56 || got.Theme.VoteColor[1] > 0.58 || got.Theme.VoteColor[2] < 0.22 || got.Theme.VoteColor[2] > 0.25 {
		t.Errorf("theme recolor = %v, want #FB923C", got.Theme.VoteColor)
	}
	if got.Resize.Canvas != [2]int{296, 196} {
		t.Errorf("resized canvas = %v, want [296 196]", got.Resize.Canvas)
	}

	// Touch: the backing store is capped at 1.5x, touch moves do not drive the light,
	// and lifting the finger fades the light out fast with no press tail.
	touchOut, err := exec.Command(node, "-e", script, scriptFile, "touch").Output()
	if err != nil {
		t.Fatalf("node (touch): %v", err)
	}
	var touch struct {
		TouchCanvases [][2]int
		TouchMove     float64
		TouchUpOthers []int
		TouchDown     float64
		TouchUp       float64
		TouchUpLate   float64
		TouchDragDown float64
		TouchDrag     float64
		TouchUpWindow [2]float64
	}
	if err := json.Unmarshal(touchOut, &touch); err != nil {
		t.Fatalf("touch output %s: %v", touchOut, err)
	}
	if touch.TouchCanvases[0] != [2]int{155, 129} {
		t.Errorf("touch topbar canvas = %v, want [155 129]", touch.TouchCanvases[0])
	}
	if touch.TouchMove > 0.001 {
		t.Errorf("touch move lit the button: %v", touch.TouchMove)
	}
	if touch.TouchDown < 0.5 {
		t.Errorf("touch press did not light the button: %v", touch.TouchDown)
	}
	if touch.TouchUp < 0.08 || touch.TouchUp > 0.6 {
		t.Errorf("touch release should ease out, at ~160ms got %v", touch.TouchUp)
	}
	if touch.TouchUpLate > 0.05 {
		t.Errorf("touch release still glowing after ~800ms: %v", touch.TouchUpLate)
	}
	if touch.TouchDragDown < 0.5 {
		t.Errorf("touch press did not light before drag: %v", touch.TouchDragDown)
	}
	if touch.TouchDrag > 0.5 || touch.TouchDrag >= touch.TouchDragDown {
		t.Errorf("touch drag did not drop the light: down %v drag %v", touch.TouchDragDown, touch.TouchDrag)
	}
	if touch.TouchUpWindow[0] > 10.0/360+0.001 {
		t.Errorf("touch release kept press window: %v", touch.TouchUpWindow[0])
	}
	for i, n := range touch.TouchUpOthers {
		if n != 0 {
			t.Errorf("touch lift redrew inactive canvas %d: %d draws", i, n)
		}
	}
}
