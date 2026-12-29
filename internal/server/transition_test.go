package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// TestRevealScript runs static/transition.js in node: blocks already on screen at
// load enter together as the opening wave with no stagger, blocks below the fold are
// observed and revealed in waves with a 50ms stagger; each new wave settles the
// previous one. A page opened from another page adds vt-nav and marks its first screen
// settled (the view transition is its entrance), and a prerendered page waits for
// pagereveal.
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
const mode = process.argv[2];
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
root.classList = { add(c) { root.set.add(c); }, remove(c) { root.set.delete(c); } };
globalThis.location = { href: "https://example.com/posts/x", origin: "https://example.com" };
globalThis.sessionStorage = { getItem: () => "", removeItem() {}, setItem() {} };
globalThis.setTimeout = () => 0;
globalThis.document = {
  documentElement: root,
  readyState: "complete",
  prerendering: mode === "pre",
  referrer: mode === "nav" ? "https://example.com/" : "",
  querySelectorAll: () => els,
  querySelector: () => null,
};
const listeners = {};
globalThis.addEventListener = (t, fn) => (listeners[t] ||= []).push(fn);
(0, eval)(src);
const before = { shown: els.map((e) => e.set.has("in")), observed: observed.length };
if (mode === "pre") for (const fn of listeners.pagereveal || []) fn({});
if (mode === "nav") {
  // A same-site navigation reaches pagereveal with a view transition; the finished
  // snapshot is already ready, and the scroll reveal starts only after the transition.
  const navBefore = { root: [...root.set], shown: els.map((e) => e.set.has("in")) };
  for (const fn of listeners.pagereveal || []) fn({ viewTransition: { finished: Promise.resolve() } });
  Promise.resolve().then(() => Promise.resolve()).then(() => {
    process.stdout.write(JSON.stringify({
      root: [...root.set],
      navBefore,
      delays: els.map((e) => e.style.animationDelay || ""),
      shown: els.map((e) => e.set.has("in")),
      settled: els.map((e) => e.set.has("settled")),
      observed: observed.map((e) => els.indexOf(e)),
    }));
  });
} else {
  const initialObserved = observed.map((e) => els.indexOf(e));
  const initialShown = els.map((e) => e.set.has("in"));
  const initialSettled = els.map((e) => e.set.has("settled"));
  cb([
    { isIntersecting: true, target: els[2] },
    { isIntersecting: false, target: els[3] },
    { isIntersecting: true, target: els[4] },
  ]);
  cb([{ isIntersecting: true, target: els[3] }]);
  process.stdout.write(JSON.stringify({
    root: [...root.set],
    before,
    initialObserved,
    initialShown,
    initialSettled,
    delays: els.map((e) => e.style.animationDelay || ""),
    shown: els.map((e) => e.set.has("in")),
    settled: els.map((e) => e.set.has("settled")),
    observed: observed.map((e) => els.indexOf(e)),
  }));
}`
	run := func(mode string) (out []byte) {
		out, err = exec.Command(node, "-e", script, scriptFile, mode).Output()
		if err != nil {
			t.Fatalf("node (%s): %v", mode, err)
		}
		return out
	}
	var got struct {
		Root      []string
		NavBefore struct {
			Root  []string
			Shown []bool
		}
		Before struct {
			Shown    []bool
			Observed int
		}
		InitialObserved []int
		InitialShown    []bool
		InitialSettled  []bool
		Delays          []string
		Shown           []bool
		Settled         []bool
		Observed        []int
	}
	out := run("normal")
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output %s: %v", out, err)
	}
	if len(got.Root) != 1 || got.Root[0] != "rv" {
		t.Errorf("root classes = %v, want [rv]", got.Root)
	}
	if len(got.InitialObserved) != 3 || got.InitialObserved[0] != 2 || got.InitialObserved[1] != 3 || got.InitialObserved[2] != 4 {
		t.Errorf("initially observed = %v, want [2 3 4]", got.InitialObserved)
	}
	// The opening wave is already in before the first scroll, not settled yet, so the
	// first screen plays the same page-in animation without per-block stagger.
	for i, want := range []bool{true, true, false, false, false} {
		if got.InitialShown[i] != want {
			t.Errorf("initially shown[%d] = %v, want %v", i, got.InitialShown[i], want)
		}
	}
	for i, v := range got.InitialSettled {
		if v {
			t.Errorf("initially settled[%d] = true, want false", i)
		}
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

	// A prerendered page stays hidden until pagereveal, so the opening wave plays when
	// the reader lands on it instead of running away in the background.
	if err := json.Unmarshal(run("pre"), &got); err != nil {
		t.Fatalf("pre output: %v", err)
	}
	if got.Before.Observed != 0 || len(got.InitialObserved) != 3 {
		t.Errorf("pre: before reveal observed = %d, after = %v", got.Before.Observed, got.InitialObserved)
	}
	for i, shown := range got.Before.Shown {
		if shown {
			t.Errorf("pre: block %d was shown before pagereveal", i)
		}
	}
	if !slices.Contains(got.Root, "rv") || len(got.Delays) != 5 || got.Delays[4] != "50ms" {
		t.Errorf("pre: after pagereveal root = %v, delays = %v", got.Root, got.Delays)
	}

	// A same-site navigation: before pagereveal the root has vt-nav and nothing is
	// hidden (the snapshot is the finished page); once the view transition finishes,
	// vt-nav comes off and the scroll reveal takes over with the first screen settled.
	if err := json.Unmarshal(run("nav"), &got); err != nil {
		t.Fatalf("nav output: %v", err)
	}
	if !slices.Contains(got.NavBefore.Root, "vt-nav") || slices.Contains(got.NavBefore.Root, "rv") {
		t.Errorf("nav: root before reveal = %v, want vt-nav without rv", got.NavBefore.Root)
	}
	for i, shown := range got.NavBefore.Shown {
		if shown {
			t.Errorf("nav: block %d marked in before pagereveal", i)
		}
	}
	if len(got.Root) != 1 || got.Root[0] != "rv" {
		t.Errorf("nav: root after transition = %v, want [rv]", got.Root)
	}
	for i, want := range []bool{true, true, false, false, false} {
		if got.Shown[i] != want {
			t.Errorf("nav: shown[%d] = %v, want %v", i, got.Shown[i], want)
		}
		if got.Settled[i] != want {
			t.Errorf("nav: settled[%d] = %v, want %v", i, got.Settled[i], want)
		}
	}
	if len(got.Observed) != 3 || got.Observed[0] != 2 || got.Observed[1] != 3 || got.Observed[2] != 4 {
		t.Errorf("nav: observed after transition = %v, want [2 3 4]", got.Observed)
	}
}
