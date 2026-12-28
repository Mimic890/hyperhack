package server

import (
	"encoding/json"
	"testing"
)

// TestNavScript: the loading bar starts for a slow page link but never for clicks that
// do not navigate the page (the RSS feed downloads, so there is no pagehide).
func TestNavScript(t *testing.T) {
	const harness = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const scenario = process.argv[2];
const listeners = {};
globalThis.addEventListener = (type, fn) => { (listeners[type] ||= []).push(fn); };
globalThis.Element = class {};
const anchor = {
  href: "https://example.com" + scenario,
  target: "",
  hasAttribute: () => scenario === "/download",
};
anchor.closest = (sel) => (sel === "a[href]" ? anchor : null);
const bars = [];
globalThis.document = {
  createElement: () => ({ className: "", remove() { this.removed = true; } }),
  body: { append(el) { bars.push(el); } },
};
globalThis.location = { origin: "https://example.com", pathname: "/", href: "https://example.com/" };
(0, eval)(src);
const fire = (type, ev) => { for (const fn of listeners[type] || []) fn(ev); };
fire("click", { defaultPrevented: false, button: 0, target: Object.assign(new globalThis.Element(), { closest: () => anchor }) });
setTimeout(() => {
  process.stdout.write(JSON.stringify({ bars: bars.length, className: bars[0] && bars[0].className }));
}, 250);`
	type result struct {
		Bars      int
		ClassName string
	}
	for _, tc := range []struct {
		path string
		bars int
	}{
		{"/posts/hello", 1},
		{"/rss.xml", 0},
		{"/prefs", 0},
		{"/api/like", 0},
		{"/download", 0},
	} {
		out := runNode(t, harness, "nav.js", tc.path)
		var got result
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v\n%s", tc.path, err, out)
		}
		if got.Bars != tc.bars {
			t.Errorf("%s: bars = %d, want %d", tc.path, got.Bars, tc.bars)
		}
		if tc.bars == 1 && got.ClassName != "nav-bar" {
			t.Errorf("%s: bar class = %q", tc.path, got.ClassName)
		}
	}
}
