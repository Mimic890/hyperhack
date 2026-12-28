package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestRevealScript runs static/transition.js in node: it marks the root for the CSS
// hidden state, observes the content blocks and reveals the ones in view with a 50ms
// stagger between blocks that enter together; blocks below the fold stay hidden.
func TestRevealScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the reveal test")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/transition.js")
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), "transition.js")
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const els = [];
for (let i = 0; i < 3; i++) {
  const el = { style: {}, set: new Set() };
  el.classList = { add(c) { el.set.add(c); } };
  els.push(el);
}
let cb = null;
const observed = [];
globalThis.IntersectionObserver = class {
  constructor(fn) { cb = fn; }
  observe(el) { observed.push(el); }
  unobserve(el) { const i = observed.indexOf(el); if (i >= 0) observed.splice(i, 1); }
};
const root = { set: new Set() };
root.classList = { add(c) { root.set.add(c); } };
globalThis.document = {
  documentElement: root,
  readyState: "complete",
  querySelectorAll: () => els,
};
globalThis.addEventListener = () => {};
(0, eval)(src);
cb([
  { isIntersecting: true, target: els[0] },
  { isIntersecting: false, target: els[1] },
  { isIntersecting: true, target: els[2] },
]);
cb([{ isIntersecting: true, target: els[1] }]);
process.stdout.write(JSON.stringify({
  root: [...root.set],
  delays: els.map((e) => e.style.animationDelay || ""),
  shown: els.map((e) => e.set.has("in")),
  settled: els.map((e) => e.set.has("settled")),
  observed: observed.map((e) => els.indexOf(e)),
}));`
	out, err := exec.Command(node, "-e", script, scriptFile).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got struct {
		Root     []string
		Delays   []string
		Shown    []bool
		Settled  []bool
		Observed []int
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output %s: %v", out, err)
	}
	if len(got.Root) != 1 || got.Root[0] != "rv" {
		t.Errorf("root classes = %v, want [rv]", got.Root)
	}
	for i, want := range []string{"0ms", "0ms", "50ms"} {
		if got.Delays[i] != want {
			t.Errorf("delay[%d] = %q, want %q", i, got.Delays[i], want)
		}
	}
	for i, want := range []bool{true, true, true} {
		if got.Shown[i] != want {
			t.Errorf("shown[%d] = %v, want %v", i, got.Shown[i], want)
		}
	}
	for i, want := range []bool{true, false, true} {
		if got.Settled[i] != want {
			t.Errorf("settled[%d] = %v, want %v", i, got.Settled[i], want)
		}
	}
	if len(got.Observed) != 0 {
		t.Errorf("still observed = %v, want []", got.Observed)
	}
}
