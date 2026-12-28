// The language form switches the page in place. It posts the choice (the lang cookie
// is HttpOnly), fetches the same page in the new language and swaps the text that
// differs: the live DOM has no markup for translations, so the fetched page is the
// source. Changed text unfolds character by character like FoldText (paper, top hinge).
// Without JS the form still posts to /prefs and the page reloads.
(() => {
  const form = document.querySelector('form.prefs button[name="lang"]')?.closest("form");
  if (!form) return;
  const toggle = form.querySelector(".lang-toggle");
  const menu = form.querySelector(".lang-menu");

  // Attributes that carry translated text: they are set directly, without animation.
  const ATTRS = ["title", "aria-label", "placeholder", "lang", "data-copy", "data-copied", "data-to-top", "data-widen", "data-narrow", "data-error", "data-link-copied"];
  // Subtrees whose text is not translated (post body) or is rebuilt by scripts.
  const SKIP = ".prose, .palette-list, .palette-chips";
  // Nodes scripts add on top of the server markup; the fetched page does not have them.
  const EXTRA = ".copy, .to-top, .wide-toggle, .nav-bar, .theme-wave";
  const FOLD_MS = 650;
  const STAGGER_MS = 45;
  const STAGGER_CAP_MS = 900;

  let runs = []; // text replaced by a fold; restored when the fold ends or before the next swap

  const unfold = (rec) => {
    clearTimeout(rec.timer);
    if (rec.run.parentNode) rec.run.parentNode.replaceChild(document.createTextNode(rec.text), rec.run);
    runs = runs.filter((r) => r !== rec);
  };

  const fold = (node, text) => {
    const parent = node.parentNode;
    if (!parent || !text.trim()) {
      node.nodeValue = text;
      return;
    }
    const count = [...text].filter((c) => !/\s/.test(c)).length;
    const step = count > 1 ? Math.min(STAGGER_MS, STAGGER_CAP_MS / (count - 1)) : 0;
    const run = document.createElement("span");
    run.className = "fold-run";
    let i = 0;
    for (const part of text.split(/(\s+)/)) {
      if (!part) continue;
      if (/^\s+$/.test(part)) {
        run.append(part);
        continue;
      }
      const word = document.createElement("span");
      word.className = "fold-word";
      for (const ch of part) {
        const seg = document.createElement("span");
        seg.className = "fold-seg";
        const piece = document.createElement("span");
        piece.className = "fold-piece";
        piece.setAttribute("data-c", ch);
        piece.style.setProperty("--fold-delay", Math.round(i * step) + "ms");
        piece.append(ch);
        seg.append(piece);
        word.append(seg);
        i++;
      }
      run.append(word);
    }
    parent.replaceChild(run, node);
    const rec = { run, text, timer: 0 };
    rec.timer = setTimeout(() => unfold(rec), FOLD_MS + Math.round(Math.max(0, i - 1) * step) + 100);
    runs.push(rec);
  };

  // sync walks the live node and the fresh one together: text that differs is swapped
  // with the fold, translated attributes are updated. The trees match except for the
  // script-made nodes, which are skipped on the live side.
  const sync = (a, b) => {
    if (a.nodeType === 3) {
      if (a.nodeValue !== b.nodeValue) fold(a, b.nodeValue);
      return;
    }
    if (a.nodeType !== 1 || a.tagName !== b.tagName) return;
    for (const name of ATTRS) {
      const v = b.getAttribute(name);
      if (v !== null && a.getAttribute(name) !== v) a.setAttribute(name, v);
    }
    if (a.matches(SKIP)) return;
    const live = [...a.childNodes];
    const next = [...b.childNodes];
    let i = 0;
    let j = 0;
    while (i < live.length && j < next.length) {
      const x = live[i];
      const y = next[j];
      if (x.nodeType === y.nodeType && (x.nodeType !== 1 || x.tagName === y.tagName)) {
        sync(x, y);
        i++;
        j++;
        continue;
      }
      if (x.nodeType === 1 && x.matches(EXTRA)) {
        i++;
        continue;
      }
      break;
    }
  };

  // Labels the scripts built from the article data attributes are refreshed by hand.
  const syncControls = (article) => {
    const uiLang = document.querySelector(".topbar")?.getAttribute("lang");
    article.querySelectorAll(".code-head .copy").forEach((btn) => {
      const text = btn.classList.contains("done") ? article.getAttribute("data-copied") : article.getAttribute("data-copy");
      const label = btn.querySelector("span");
      if (label && label.textContent !== text) label.textContent = text;
      btn.title = text;
      if (uiLang) btn.setAttribute("lang", uiLang);
    });
    const top = document.querySelector(".to-top");
    if (top) {
      const text = article.getAttribute("data-to-top");
      top.setAttribute("aria-label", text);
      top.title = text;
    }
    const wide = document.querySelector(".wide-toggle");
    if (wide) {
      const text = wide.getAttribute("aria-pressed") === "true" ? article.getAttribute("data-narrow") : article.getAttribute("data-widen");
      wide.setAttribute("aria-label", text);
      wide.title = text;
    }
  };

  const apply = (doc, lang) => {
    if (!doc.body) return;
    for (const rec of [...runs]) unfold(rec);
    document.title = doc.title;
    if (doc.documentElement.lang) document.documentElement.lang = doc.documentElement.lang;
    sync(document.body, doc.body);
    const article = document.querySelector("article.post[data-slug]");
    if (article) syncControls(article);
    for (const b of form.querySelectorAll("button")) {
      if (b.getAttribute("name") !== "lang") continue;
      b.setAttribute("aria-current", String(b.getAttribute("value") === lang));
    }
    if (menu?.matches(":popover-open")) menu.hidePopover();
  };

  form.addEventListener("submit", (e) => {
    if (e.defaultPrevented) return;
    const submitter = e.submitter;
    if (!submitter || submitter.name !== "lang") return;
    e.preventDefault();
    if (form.getAttribute("aria-busy") === "true") return;
    if (submitter.getAttribute("aria-current") === "true") {
      if (menu?.matches(":popover-open")) menu.hidePopover();
      return;
    }

    const body = new URLSearchParams();
    for (const [k, v] of new FormData(form)) body.append(k, v);
    body.set("lang", submitter.value);

    const buttons = [...form.querySelectorAll("button")];
    for (const b of buttons) b.disabled = true;
    form.setAttribute("aria-busy", "true");
    if (toggle) toggle.setAttribute("aria-busy", "true");

    fetch(form.action, { method: "POST", body, credentials: "same-origin", redirect: "manual" })
      .then((res) => {
        // A manual redirect is opaque in some browsers; any redirect or 2xx means the cookie is set.
        if (!(res.type === "opaqueredirect" || res.ok || (res.status >= 300 && res.status < 400))) throw new Error(String(res.status));
        return fetch(location.href, { credentials: "same-origin", cache: "no-store" });
      })
      .then((res) => {
        // Error pages (403, 404, 503) carry the same header and translations too.
        if (!(res.headers.get("content-type") || "").startsWith("text/html")) throw new Error(String(res.status));
        return res.text();
      })
      .then((html) => apply(new DOMParser().parseFromString(html, "text/html"), submitter.value))
      .catch(() => {}) // nothing changed: the page stays as it was
      .finally(() => {
        for (const b of buttons) b.disabled = false;
        form.removeAttribute("aria-busy");
        if (toggle) toggle.removeAttribute("aria-busy");
      });
  });
})();
