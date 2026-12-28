package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestRevealScript runs static/transition.js in node: blocks already on screen at
// load are marked settled at once and left alone, while blocks below the fold are
// observed and revealed in waves with a 50ms stagger; each new wave settles the
// previous one.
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
const tops = [100, 300, 900, 1300, 1700];
const els = tops.map((top) => {
  const el = { style: {}, set: new Set() };
  el.classList = { add(...cs) { for (const c of cs) el.set.add(c); } };
  el.getBoundingClientRect = () => ({ top });
  return el;
});
let cb = null;
const observed = [];
globalThis.IntersectionObserver = class {
  constructor(fn) { cb = fn; }
  observe(el) { observed.push(el); }
  unobserve(el) { const i = observed.indexOf(el); if (i >= 0) observed.splice(i, 1); }
};
globalThis.innerHeight = 800;
const root = { set: new Set() };
root.classList = { add(c) { root.set.add(c); } };
globalThis.document = {
  documentElement: root,
  readyState: "complete",
  querySelectorAll: () => els,
};
globalThis.addEventListener = () => {};
(0, eval)(src);
const initialObserved = observed.map((e) => els.indexOf(e));
cb([
  { isIntersecting: true, target: els[2] },
  { isIntersecting: false, target: els[3] },
  { isIntersecting: true, target: els[4] },
]);
cb([{ isIntersecting: true, target: els[3] }]);
process.stdout.write(JSON.stringify({
  root: [...root.set],
  initialObserved,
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
		Root            []string
		InitialObserved []int
		Delays          []string
		Shown           []bool
		Settled         []bool
		Observed        []int
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output %s: %v", out, err)
	}
	if len(got.Root) != 1 || got.Root[0] != "rv" {
		t.Errorf("root classes = %v, want [rv]", got.Root)
	}
	if len(got.InitialObserved) != 3 || got.InitialObserved[0] != 2 || got.InitialObserved[1] != 3 || got.InitialObserved[2] != 4 {
		t.Errorf("initially observed = %v, want [2 3 4]", got.InitialObserved)
	}
	for i, want := range []string{"", "", "0ms", "0ms", "50ms"} {
		if got.Delays[i] != want {
			t.Errorf("delay[%d] = %q, want %q", i, got.Delays[i], want)
		}
	}
	for i, want := range []bool{true, true, true, true, true} {
		if got.Shown[i] != want {
			t.Errorf("shown[%d] = %v, want %v", i, got.Shown[i], want)
		}
	}
	for i, want := range []bool{true, true, true, false, true} {
		if got.Settled[i] != want {
			t.Errorf("settled[%d] = %v, want %v", i, got.Settled[i], want)
		}
	}
	if len(got.Observed) != 0 {
		t.Errorf("still observed = %v, want []", got.Observed)
	}
}
