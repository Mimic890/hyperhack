package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runNode(t *testing.T, script, file string, args ...string) []byte {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required in CI for the scripts tests")
		}
		t.Skip("node not installed")
	}
	src, err := webFS.ReadFile("web/static/" + file)
	if err != nil {
		t.Fatal(err)
	}
	scriptFile := filepath.Join(t.TempDir(), file)
	if err := os.WriteFile(scriptFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	argv := append([]string{"-e", script, scriptFile}, args...)
	out, err := exec.Command(node, argv...).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return out
}

// TestPrefetchScript: touch warm-up starts after idle, fetches one page at a time,
// respects saveData and stops on form interaction or pagehide.
func TestPrefetchScript(t *testing.T) {
	const harness = `const fs = require("fs");
const realSetTimeout = setTimeout;
const src = fs.readFileSync(process.argv[1], "utf8");
const scenario = process.argv[2];
const listeners = {};
globalThis.addEventListener = (type, fn) => { (listeners[type] ||= []).push(fn); };
globalThis.Element = class {
  closest() { return null; }
};
class FormTarget extends globalThis.Element {
  closest(sel) { return sel === "form" ? {} : null; }
}
let idleCb = null;
let idleCalls = 0;
globalThis.requestIdleCallback = (cb) => { idleCalls++; idleCb = cb; return 1; };
globalThis.requestAnimationFrame = (fn) => { fn(); return 1; };
globalThis.matchMedia = () => ({ matches: true });
Object.defineProperty(globalThis, "navigator", { value: { connection: { saveData: scenario === "saveData" } }, configurable: true });
globalThis.location = { origin: "https://example.com", pathname: "/", href: "https://example.com/" };
globalThis.innerHeight = 1000;
const links = [
  { href: "https://example.com/posts/one", getBoundingClientRect: () => ({ top: 0, bottom: 10 }) },
  { href: "https://example.com/posts/two", getBoundingClientRect: () => ({ top: 900, bottom: 910 }) },
  { href: "https://example.com/posts/three", getBoundingClientRect: () => ({ top: 1200, bottom: 1210 }) },
];
globalThis.document = {
  querySelector(sel) { return sel === 'meta[name="prefetch"]' ? { content: "1" } : null; },
  querySelectorAll() { return links; },
};
const calls = [];
const resolvers = [];
globalThis.fetch = (url, opts) => {
  const call = { url, aborted: false };
  if (opts && opts.signal) opts.signal.addEventListener("abort", () => { call.aborted = true; });
  calls.push(call);
  return new Promise((resolve) => resolvers.push(() => resolve({ ok: true })));
};
(0, eval)(src);
const fire = (type, ev) => { for (const fn of listeners[type] || []) fn(ev); };
const tick = () => new Promise((r) => realSetTimeout(r, 10));
(async () => {
  const out = { idleCalls, callsBefore: calls.length };
  if (scenario === "saveData") {
    out.callsFinal = calls.length;
    process.stdout.write(JSON.stringify(out));
    return;
  }
  if (scenario === "formBeforeIdle") {
    fire("pointerdown", { target: new FormTarget() });
    if (idleCb) idleCb();
    out.callsFinal = calls.length;
    process.stdout.write(JSON.stringify(out));
    return;
  }
  idleCb();
  out.callsAfterIdle = calls.length;
  out.firstUrl = calls[0] && calls[0].url;
  if (scenario === "serial") {
    resolvers[0]();
    await tick();
    out.callsAfterFirst = calls.length;
    out.secondUrl = calls[1] && calls[1].url;
    resolvers[1]();
    await tick();
    out.callsFinal = calls.length;
  } else if (scenario === "pagehide") {
    fire("pagehide", {});
    out.aborted = calls[0] && calls[0].aborted;
    resolvers[0]();
    await tick();
    out.callsFinal = calls.length;
  } else if (scenario === "formAfterIdle") {
    fire("pointerdown", { target: new FormTarget() });
    out.aborted = calls[0] && calls[0].aborted;
    resolvers[0]();
    await tick();
    out.callsFinal = calls.length;
  }
  process.stdout.write(JSON.stringify(out));
})();`
	type result struct {
		IdleCalls, CallsBefore, CallsAfterIdle, CallsAfterFirst, CallsFinal int
		FirstURL, SecondURL                                                 string
		Aborted                                                             bool
	}
	decode := func(t *testing.T, scenario string) result {
		t.Helper()
		out := runNode(t, harness, "prefetch.js", scenario)
		var got result
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("output %s: %v", out, err)
		}
		return got
	}
	t.Run("serial and after idle", func(t *testing.T) {
		got := decode(t, "serial")
		if got.IdleCalls != 1 || got.CallsBefore != 0 || got.CallsAfterIdle != 1 {
			t.Errorf("idle start = %+v", got)
		}
		if got.FirstURL != "https://example.com/posts/one" || got.CallsAfterFirst != 2 || got.SecondURL != "https://example.com/posts/two" || got.CallsFinal != 3 {
			t.Errorf("serial fetch = %+v", got)
		}
	})
	t.Run("saveData", func(t *testing.T) {
		if got := decode(t, "saveData"); got.IdleCalls != 0 || got.CallsFinal != 0 {
			t.Errorf("saveData = %+v", got)
		}
	})
	t.Run("form before idle", func(t *testing.T) {
		if got := decode(t, "formBeforeIdle"); got.CallsFinal != 0 {
			t.Errorf("form before idle = %+v", got)
		}
	})
	t.Run("pagehide aborts", func(t *testing.T) {
		got := decode(t, "pagehide")
		if !got.Aborted || got.CallsFinal != 1 {
			t.Errorf("pagehide = %+v", got)
		}
	})
	t.Run("form after idle aborts", func(t *testing.T) {
		got := decode(t, "formAfterIdle")
		if !got.Aborted || got.CallsFinal != 1 {
			t.Errorf("form after idle = %+v", got)
		}
	})
}
