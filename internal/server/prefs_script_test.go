package server

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPrefsScript: the language form is intercepted, shows busy state at once,
// posts the selected language, reloads on success and restores on failure.
func TestPrefsScript(t *testing.T) {
	const harness = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const scenario = process.argv[2];
const listeners = {};
let reloaded = 0;
let fetchCall = null;
let resolveFetch;
const attrs = {};
const buttons = [
  { name: "lang", value: "ru", disabled: false, setAttribute() {}, removeAttribute() {} },
  { name: "lang", value: "en", disabled: false, setAttribute() {}, removeAttribute() {} },
];
const toggle = { disabled: false, attrs: {}, setAttribute(k, v) { this.attrs[k] = v; }, removeAttribute(k) { delete this.attrs[k]; } };
const form = {
  action: "https://example.com/prefs",
  attrs,
  getAttribute(k) { return this.attrs[k] ?? null; },
  setAttribute(k, v) { this.attrs[k] = String(v); },
  removeAttribute(k) { delete this.attrs[k]; },
  addEventListener(type, fn) { (listeners[type] ||= []).push(fn); },
  querySelector(sel) { return sel === ".lang-toggle" ? toggle : null; },
  querySelectorAll(sel) { return sel === "button" ? buttons : []; },
};
globalThis.FormData = class {
  *[Symbol.iterator]() { yield ["back", "/posts/a"]; }
};
globalThis.document = {
  querySelector(sel) {
    if (sel === 'form.prefs button[name="lang"]') return { closest: (s) => (s === "form" ? form : null) };
    return null;
  },
};
globalThis.location = { reload() { reloaded++; } };
globalThis.fetch = (url, opts) => {
  fetchCall = { url, opts };
  return new Promise((resolve) => { resolveFetch = resolve; });
};
(0, eval)(src);
const submitter = { name: "lang", value: "ru" };
const ev = { defaultPrevented: false, submitter, preventDefault() { this.defaultPrevented = true; } };
for (const fn of listeners.submit || []) fn(ev);
const immediate = {
  prevented: ev.defaultPrevented,
  disabled: buttons.map((b) => b.disabled),
  busy: attrs["aria-busy"] || "",
  toggleBusy: toggle.attrs["aria-busy"] || "",
  url: fetchCall && fetchCall.url,
  method: fetchCall && fetchCall.opts.method,
  credentials: fetchCall && fetchCall.opts.credentials,
  redirect: fetchCall && fetchCall.opts.redirect,
  body: fetchCall && fetchCall.opts.body.toString(),
};
(async () => {
  if (scenario === "ok") resolveFetch({ type: "opaqueredirect", ok: false, status: 0 });
  else if (scenario === "ok200") resolveFetch({ type: "basic", ok: true, status: 200 });
  else resolveFetch({ type: "basic", ok: false, status: 403 });
  await new Promise((r) => setTimeout(r, 10));
  process.stdout.write(JSON.stringify({
    immediate,
    reloaded,
    disabledAfter: buttons.map((b) => b.disabled),
    busyAfter: attrs["aria-busy"] || "",
    toggleAfter: toggle.attrs["aria-busy"] || "",
  }));
})();`
	type result struct {
		Immediate struct {
			Prevented                                bool
			Disabled                                 []bool
			Busy, ToggleBusy                         string
			URL, Method, Credentials, Redirect, Body string
		}
		Reloaded      int
		DisabledAfter []bool
		BusyAfter     string
		ToggleAfter   string
	}
	for _, tc := range []struct {
		scenario string
		reload   bool
	}{
		{"ok", true},
		{"ok200", true},
		{"fail", false},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			out := runNode(t, harness, "prefs.js", tc.scenario)
			var got result
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("output %s: %v", out, err)
			}
			im := got.Immediate
			if !im.Prevented || len(im.Disabled) != 2 || !im.Disabled[0] || !im.Disabled[1] || im.Busy != "true" || im.ToggleBusy != "true" {
				t.Errorf("immediate state = %+v", im)
			}
			if im.URL != "https://example.com/prefs" || im.Method != "POST" || im.Credentials != "same-origin" || im.Redirect != "manual" {
				t.Errorf("fetch = %+v", im)
			}
			if im.Body != "back=%2Fposts%2Fa&lang=ru" {
				t.Errorf("body = %q", im.Body)
			}
			if want := 0; tc.reload {
				if got.Reloaded != 1 {
					t.Errorf("reloaded = %d", got.Reloaded)
				}
			} else {
				if got.Reloaded != want || got.DisabledAfter[0] || got.DisabledAfter[1] || got.BusyAfter != "" || got.ToggleAfter != "" {
					t.Errorf("failure did not restore: %+v", got)
				}
			}
		})
	}
}

func TestScriptsLoaded(t *testing.T) {
	s := newSite(t, testConfig(), testIndex(1))
	page := s.get("/").Body.String()
	for _, name := range []string{"prefs.js", "prefetch.js", "nav.js"} {
		if !strings.Contains(page, name+"?v=") {
			t.Errorf("page does not load %s", name)
		}
		if rec := s.get("/static/" + name); rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("%s = %d %q", name, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}
