package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGlowScript runs static/glow.js in node with a fake clock: the intro sweep runs on
// every device, a mouse drives the border with pointermove, and a finger lights the
// border where it rests and the glow fades to zero within a second after it lifts.
func TestGlowScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the glow script test")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/glow.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), "glow.js")
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const mode = process.argv[2];
let now = 0, seq = 0;
const timers = new Map(), frames = new Map();
global.setTimeout = (fn, ms = 0) => { const id = ++seq; timers.set(id, { t: now + ms, fn }); return id; };
global.clearTimeout = (id) => timers.delete(id);
global.requestAnimationFrame = (fn) => { const id = ++seq; frames.set(id, fn); return id; };
global.cancelAnimationFrame = (id) => frames.delete(id);
global.performance = { now: () => now };
const advance = (ms) => {
  const end = now + ms;
  for (;;) {
    let next = null;
    for (const [id, o] of timers) if (o.t <= end && (!next || o.t < next.t)) next = { id, t: o.t, timer: o };
    const frameAt = now + 16;
    if (frames.size && frameAt <= end && (!next || frameAt < next.t)) {
      const [id, fn] = frames.entries().next().value;
      next = { id, t: frameAt, frame: fn };
    }
    if (!next) break;
    now = next.t;
    if (next.timer) { timers.delete(next.id); next.timer.fn(); }
    else { frames.delete(next.id); next.frame(); }
  }
  now = end;
};
class El {
  constructor() {
    this._cls = new Set();
    this.props = {};
    const self = this;
    this.style = { setProperty(k, v) { self.props[k] = String(v); } };
    this.l = {};
    this.classList = { add: (...c) => c.forEach((x) => self._cls.add(x)), remove: (...c) => c.forEach((x) => self._cls.delete(x)), contains: (c) => self._cls.has(c) };
  }
  addEventListener(t, fn) { (this.l[t] ??= []).push(fn); }
  fire(t, e) { (this.l[t] || []).forEach((fn) => fn(e)); }
  getBoundingClientRect() { return { left: 0, top: 0, width: 200, height: 100 }; }
}
const card = new El(), html = new El();
if (mode === "hover") html.classList.add("has-hover");
global.document = { querySelector: () => card, documentElement: html };
eval(src);
const state = () => ({ sweep: card.classList.contains("sweep-active"), prox: card.props["--edge-proximity"] ?? "", angle: card.props["--cursor-angle"] ?? "" });
const out = { atLoad: state() };
advance(1000);
out.midIntro = state();
advance(5000);
out.afterSweep = state();
if (mode === "touch") {
  card.fire("pointermove", { pointerType: "touch", pointerId: 7, clientX: 195, clientY: 50 });
  out.afterTouchMove = state();
  card.fire("pointerdown", { pointerType: "touch", pointerId: 7, clientX: 195, clientY: 50 });
  out.atTap = state();
  card.fire("pointermove", { pointerType: "touch", pointerId: 7, clientX: 5, clientY: 50 });
  out.atDrag = state();
  card.fire("pointerup", { pointerType: "touch", pointerId: 7, clientX: 5, clientY: 50 });
  advance(1200);
  out.afterRelease = state();
} else {
  card.fire("pointermove", { pointerType: "touch", pointerId: 7, clientX: 10, clientY: 10 });
  out.afterTouchMove = state();
  card.fire("pointermove", { pointerType: "mouse", pointerId: 1, clientX: 195, clientY: 50 });
  out.afterMouse = state();
}
console.log(JSON.stringify(out));
`
	type glowState struct {
		Sweep bool   `json:"sweep"`
		Prox  string `json:"prox"`
		Angle string `json:"angle"`
	}
	type glowOut struct {
		AtLoad         glowState `json:"atLoad"`
		MidIntro       glowState `json:"midIntro"`
		AfterSweep     glowState `json:"afterSweep"`
		AfterTouchMove glowState `json:"afterTouchMove"`
		AtTap          glowState `json:"atTap"`
		AtDrag         glowState `json:"atDrag"`
		AfterRelease   glowState `json:"afterRelease"`
		AfterMouse     glowState `json:"afterMouse"`
	}
	run := func(mode string) glowOut {
		t.Helper()
		out, err := exec.Command(node, "-e", script, scriptFile, mode).CombinedOutput()
		if err != nil {
			t.Fatalf("node: %v\n%s", err, out)
		}
		var result glowOut
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("json: %v\n%s", err, out)
		}
		return result
	}

	touch := run("touch")
	if !touch.AtLoad.Sweep {
		t.Error("touch: intro sweep is not active at load")
	}
	if !touch.MidIntro.Sweep || touch.MidIntro.Prox != "100.000" {
		t.Errorf("touch: the intro sweep is not running at 1s (a phone must get the full intro): %+v", touch.MidIntro)
	}
	if touch.AfterSweep.Sweep || touch.AfterSweep.Prox != "0.000" {
		t.Errorf("touch: after the intro = %+v, want sweep off and proximity 0", touch.AfterSweep)
	}
	if touch.AfterTouchMove.Prox != touch.AfterSweep.Prox || touch.AfterTouchMove.Angle != touch.AfterSweep.Angle {
		t.Errorf("touch: a passing finger changed the glow: %+v -> %+v", touch.AfterSweep, touch.AfterTouchMove)
	}
	if !touch.AtTap.Sweep {
		t.Error("touch: pointerdown did not light the border")
	}
	if touch.AtTap.Prox != "95.000" || touch.AtDrag.Prox != "95.000" {
		t.Errorf("touch: touch did not follow the finger: tap %+v, drag %+v", touch.AtTap, touch.AtDrag)
	}
	if touch.AtDrag.Angle == touch.AtTap.Angle {
		t.Errorf("touch: angle did not move with the finger: tap %+v, drag %+v", touch.AtTap, touch.AtDrag)
	}
	if touch.AfterRelease.Sweep || touch.AfterRelease.Prox != "0.000" {
		t.Errorf("touch: after release = %+v, want sweep off and proximity 0 within a second", touch.AfterRelease)
	}

	hover := run("hover")
	if !hover.MidIntro.Sweep || hover.MidIntro.Prox != "100.000" {
		t.Errorf("hover: the intro sweep is not running at 1s: %+v", hover.MidIntro)
	}
	if !hover.AtLoad.Sweep || hover.AfterSweep.Sweep {
		t.Errorf("hover: intro sweep at load = %+v, after 6s = %+v, want on then off", hover.AtLoad, hover.AfterSweep)
	}
	if hover.AfterTouchMove.Prox != hover.AfterSweep.Prox || hover.AfterTouchMove.Angle != hover.AfterSweep.Angle {
		t.Errorf("hover: touch pointermove changed the glow: %+v -> %+v", hover.AfterSweep, hover.AfterTouchMove)
	}
	if hover.AfterMouse.Prox != "95.000" {
		t.Errorf("hover: mouse pointermove did not set the edge proximity: %+v", hover.AfterMouse)
	}

	css, err := webFS.ReadFile("web/static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		":root:not(.has-hover) .border-glow-card:not(.sweep-active)::before",
		":root:not(.has-hover) .border-glow-card:not(.sweep-active) > .edge-light",
		/* card background stays the blue tint on every screen and inside the ring */
		".featured {\n  display: flex;\n  align-items: stretch;\n  overflow: hidden;\n  border-radius: 20px;\n  border: 1px solid var(--line);\n  background: var(--uv-soft);",
		"--card-bg: color-mix(in srgb, var(--uv) 10%, var(--bg));",
		"--card-bg: color-mix(in srgb, var(--uv) 18%, var(--bg));",
		/* the glow paints above the inner card, so it runs over the cover too */
		".border-glow-card > .edge-light {\n  inset: calc(var(--glow-padding) * -1);\n  pointer-events: none;\n  z-index: 2;",
	} {
		if !strings.Contains(string(css), want) {
			t.Errorf("style.css: missing %q", want)
		}
	}
}
