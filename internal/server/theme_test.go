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
