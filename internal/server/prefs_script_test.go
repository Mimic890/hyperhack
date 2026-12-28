package server

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPrefsScript: the language form is intercepted, shows the busy state at once,
// posts the selected language and swaps the page text in place from the freshly
// fetched page (no reload): the changed text is folded, translated attributes are
// updated, the post body and the script-made controls stay; a failed request
// restores the form and changes nothing.
func TestPrefsScript(t *testing.T) {
	const harness = `const fs = require("fs");
const src = fs.readFileSync(process.argv[1], "utf8");
const scenario = process.argv[2];
const listeners = {};
const fetchCalls = [];
const pending = [];
let reloaded = 0;

class Text {
  constructor(v) { this.nodeType = 3; this.nodeValue = v; this.parentNode = null; }
}
class El {
  constructor(tag) {
    this.nodeType = 1;
    this.tagName = tag.toUpperCase();
    this.childNodes = [];
    this.parentNode = null;
    this._attrs = {};
    this._cls = new Set();
    this.disabled = false;
    this.style = { props: {}, setProperty(k, v) { this.props[k] = v; } };
  }
  append(...kids) {
    for (const k of kids) {
      const n = typeof k === "string" ? new Text(k) : k;
      n.parentNode = this;
      this.childNodes.push(n);
    }
  }
  replaceChild(n, old) {
    const i = this.childNodes.indexOf(old);
    if (i < 0) throw new Error("replaceChild: not a child");
    n.parentNode = this;
    old.parentNode = null;
    this.childNodes[i] = n;
  }
  getAttribute(k) { return k in this._attrs ? this._attrs[k] : null; }
  setAttribute(k, v) { this._attrs[k] = String(v); }
  removeAttribute(k) { delete this._attrs[k]; }
  hasAttribute(k) { return k in this._attrs; }
  get className() { return [...this._cls].join(" "); }
  set className(v) { this._cls = new Set(String(v).split(/\s+/).filter(Boolean)); this._attrs.class = String(v); }
  get classList() { const cls = this._cls; return { contains: (c) => cls.has(c) }; }
  matches(sel) {
    return sel.split(",").some((part) => {
      part = part.trim();
      if (part === ":popover-open") return false;
      if (part.startsWith(".")) return this._cls.has(part.slice(1));
      return false;
    });
  }
  querySelectorAll(sel) {
    const out = [];
    const walk = (n) => {
      if (n.nodeType === 1) {
        if (n.matches(sel)) out.push(n);
        n.childNodes.forEach(walk);
      }
    };
    this.childNodes.forEach(walk);
    return out;
  }
  get textContent() { return this.childNodes.map((n) => (n.nodeType === 3 ? n.nodeValue : n.textContent)).join(""); }
  set textContent(v) { this.childNodes = []; if (v !== "") this.append(String(v)); }
}

const label = new El("p");
label.className = "label";
label.setAttribute("title", "Settings");
label.append("Settings");
const read = new El("span");
read.className = "read";
read.append("3 min read");
const extra = new El("button");
extra.className = "to-top";
const prose = new El("div");
prose.className = "prose";
prose.append("Old body");
const body = new El("body");
body.append(label, read, extra, prose);

const flabel = new El("p");
flabel.className = "label";
flabel.setAttribute("title", "Настройки");
flabel.append("Настройки");
const fread = new El("span");
fread.className = "read";
fread.append("3 min read");
const fprose = new El("div");
fprose.className = "prose";
fprose.append("Новое тело");
const fbody = new El("body");
fbody.append(flabel, fread, fprose);

const html = new El("html");
html.lang = "en";
const fhtml = new El("html");
fhtml.lang = "ru";

const toggle = new El("button");
toggle.className = "lang-toggle";
const langBtn = (value, current) => {
  const b = new El("button");
  b.setAttribute("name", "lang");
  b.setAttribute("value", value);
  b.setAttribute("aria-current", current);
  return b;
};
const en = langBtn("en", "true");
const ru = langBtn("ru", "false");
const buttons = [en, ru, toggle];

const formAttrs = {};
const form = {
  action: "https://example.com/prefs",
  getAttribute(k) { return k in formAttrs ? formAttrs[k] : null; },
  setAttribute(k, v) { formAttrs[k] = String(v); },
  removeAttribute(k) { delete formAttrs[k]; },
  addEventListener(type, fn) { (listeners[type] ||= []).push(fn); },
  querySelector(sel) { return sel === ".lang-toggle" ? toggle : null; },
  querySelectorAll() { return buttons; },
};

globalThis.document = {
  title: "Old title",
  documentElement: html,
  body,
  createElement: (t) => new El(t),
  createTextNode: (t) => new Text(t),
  querySelector(sel) {
    if (sel === 'form.prefs button[name="lang"]') return { closest: (s) => (s === "form" ? form : null) };
    return null;
  },
};
globalThis.location = { href: "https://example.com/posts/a", reload() { reloaded++; } };
globalThis.DOMParser = class {
  parseFromString() { return { title: "Настройки", documentElement: fhtml, body: fbody }; }
};
globalThis.FormData = class {
  *[Symbol.iterator]() { yield ["back", "/posts/a"]; }
};
globalThis.fetch = (url, opts) => {
  fetchCalls.push({
    url,
    method: opts && opts.method,
    credentials: opts && opts.credentials,
    redirect: opts && opts.redirect,
    cache: opts && opts.cache,
    body: opts && opts.body ? opts.body.toString() : "",
  });
  return new Promise((resolve) => pending.push({ resolve }));
};

(0, eval)(src);

const submitter = { name: "lang", value: "ru", getAttribute(k) { return ru.getAttribute(k); } };
const ev = { defaultPrevented: false, submitter, preventDefault() { this.defaultPrevented = true; } };
for (const fn of listeners.submit || []) fn(ev);
const immediate = {
  prevented: ev.defaultPrevented,
  disabled: buttons.map((b) => b.disabled),
  busy: formAttrs["aria-busy"] || "",
  toggleBusy: toggle.getAttribute("aria-busy") || "",
  calls: fetchCalls.length,
  url: fetchCalls[0] && fetchCalls[0].url,
  method: fetchCalls[0] && fetchCalls[0].method,
  credentials: fetchCalls[0] && fetchCalls[0].credentials,
  redirect: fetchCalls[0] && fetchCalls[0].redirect,
  body: fetchCalls[0] && fetchCalls[0].body,
};
const tick = () => new Promise((r) => setTimeout(r, 0));
(async () => {
  await tick();
  if (scenario === "fail") {
    pending[0].resolve({ type: "basic", ok: false, status: 403 });
  } else {
    pending[0].resolve(scenario === "ok200" ? { type: "basic", ok: true, status: 200 } : { type: "opaqueredirect", ok: false, status: 0 });
    await tick();
    await tick();
    const page = scenario === "badtype"
      ? { headers: { get: () => "text/plain" }, text: () => Promise.resolve("nope") }
      : { headers: { get: () => "text/html; charset=utf-8" }, text: () => Promise.resolve("<html></html>") };
    if (pending[1]) pending[1].resolve(page);
  }
  await new Promise((r) => setTimeout(r, 30));
  const run = label.childNodes.length === 1 && label.childNodes[0].nodeType === 1 ? label.childNodes[0] : null;
  const pieces = run ? run.querySelectorAll(".fold-piece") : [];
  process.stdout.write(JSON.stringify({
    immediate,
    calls: fetchCalls,
    reloaded,
    disabledAfter: buttons.map((b) => b.disabled),
    busyAfter: formAttrs["aria-busy"] || "",
    toggleAfter: toggle.getAttribute("aria-busy") || "",
    title: globalThis.document.title,
    htmlLang: html.lang,
    labelText: label.textContent,
    labelTitle: label.getAttribute("title"),
    labelFolded: !!(run && run.className === "fold-run"),
    labelPieces: pieces.length,
    lastDelay: pieces.length ? pieces[pieces.length - 1].style.props["--fold-delay"] : "",
    readChildren: read.childNodes.length,
    readText: read.textContent,
    proseText: prose.textContent,
    extraText: extra.textContent,
    ariaCurrent: en.getAttribute("value") + ":" + en.getAttribute("aria-current") + "," + ru.getAttribute("value") + ":" + ru.getAttribute("aria-current"),
  }));
  process.exit(0);
})();`
	type result struct {
		Immediate struct {
			Prevented                                bool
			Disabled                                 []bool
			Busy, ToggleBusy                         string
			Calls                                    int
			URL, Method, Credentials, Redirect, Body string
		}
		Calls []struct {
			URL, Method, Credentials, Redirect, Cache, Body string
		}
		Reloaded      int
		DisabledAfter []bool
		BusyAfter     string
		ToggleAfter   string
		Title         string
		HTMLLang      string
		LabelText     string
		LabelTitle    string
		LabelFolded   bool
		LabelPieces   int
		LastDelay     string
		ReadChildren  int
		ReadText      string
		ProseText     string
		ExtraText     string
		AriaCurrent   string
	}
	for _, tc := range []struct {
		scenario  string
		swaps     bool
		pageFetch bool
	}{
		{"ok", true, true},
		{"ok200", true, true},
		{"fail", false, false},
		{"badtype", false, true},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			out := runNode(t, harness, "prefs.js", tc.scenario)
			var got result
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("output %s: %v", out, err)
			}
			im := got.Immediate
			if !im.Prevented || len(im.Disabled) != 3 || !im.Disabled[0] || !im.Disabled[1] || !im.Disabled[2] || im.Busy != "true" || im.ToggleBusy != "true" {
				t.Errorf("immediate state = %+v", im)
			}
			if im.Calls != 1 || im.URL != "https://example.com/prefs" || im.Method != "POST" || im.Credentials != "same-origin" || im.Redirect != "manual" || im.Body != "back=%2Fposts%2Fa&lang=ru" {
				t.Errorf("prefs fetch = %+v", im)
			}
			if len(got.DisabledAfter) != 3 || got.DisabledAfter[0] || got.DisabledAfter[1] || got.DisabledAfter[2] || got.BusyAfter != "" || got.ToggleAfter != "" {
				t.Errorf("form not restored: %+v", got)
			}
			if got.Reloaded != 0 {
				t.Errorf("reloaded = %d, want 0", got.Reloaded)
			}
			wantCalls := 1
			if tc.pageFetch {
				wantCalls = 2
			}
			if len(got.Calls) != wantCalls {
				t.Fatalf("calls = %d, want %d", len(got.Calls), wantCalls)
			}
			if !tc.swaps {
				if got.Title != "Old title" || got.HTMLLang != "en" || got.LabelText != "Settings" || got.LabelTitle != "Settings" || got.LabelFolded {
					t.Errorf("page changed on failure: %+v", got)
				}
				if got.AriaCurrent != "en:true,ru:false" {
					t.Errorf("aria-current changed on failure: %q", got.AriaCurrent)
				}
				return
			}
			page := got.Calls[1]
			if page.URL != "https://example.com/posts/a" || page.Credentials != "same-origin" || page.Cache != "no-store" || page.Method != "" {
				t.Errorf("page fetch = %+v", page)
			}
			if got.Title != "Настройки" || got.HTMLLang != "ru" || got.LabelText != "Настройки" || got.LabelTitle != "Настройки" {
				t.Errorf("page not swapped: %+v", got)
			}
			if !got.LabelFolded || got.LabelPieces != 9 || got.LastDelay != "360ms" {
				t.Errorf("fold = %v pieces %d last delay %q, want 9 pieces and 360ms", got.LabelFolded, got.LabelPieces, got.LastDelay)
			}
			if got.ReadChildren != 1 || got.ReadText != "3 min read" || got.ProseText != "Old body" || got.ExtraText != "" {
				t.Errorf("unchanged nodes touched: %+v", got)
			}
			if got.AriaCurrent != "en:false,ru:true" {
				t.Errorf("aria-current = %q", got.AriaCurrent)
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
