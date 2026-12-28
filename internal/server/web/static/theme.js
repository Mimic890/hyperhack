// Theme switch without a reload. To dark the dark layer grows out of the pressed button;
// to light the dark layer is pulled back into it.
// The form still posts to /prefs when the script does not run.
// Blocking in <head>: a page from the HTTP cache or a prerender carries the old theme,
// and the cookie is the reader's choice, so the attribute is fixed before the first frame.
(() => {
  const root = document.documentElement;

  const paint = (next) => {
    root.dataset.theme = next;
    const meta = document.querySelector('meta[name="color-scheme"]');
    if (meta) meta.setAttribute("content", next);
  };

  const system = () => (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");

  // Choosing the scheme the system already shows returns to following the system: the
  // cookie is cleared and data-theme removed, so the page tracks later system changes.
  const apply = (next) => {
    const secure = location.protocol === "https:" ? "; Secure" : "";
    if (next === system()) {
      delete root.dataset.theme;
      const meta = document.querySelector('meta[name="color-scheme"]');
      if (meta) meta.setAttribute("content", "light dark");
      document.cookie = `theme=; Path=/; Max-Age=0; SameSite=Lax${secure}`;
      return;
    }
    paint(next);
    document.cookie = `theme=${next}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
  };

  // The cookie is the reader's choice; the HTML may have been built before it changed.
  const stored = () => {
    const m = document.cookie.match(/(?:^|; )theme=(light|dark)/);
    return m && m[1];
  };

  const sync = () => {
    const t = stored();
    if (t && root.dataset.theme !== t) paint(t);
  };

  // A page revealed from the prerender or the back-forward cache still has the old one.
  addEventListener("pagereveal", sync);

  const init = () => {
    // Browsers without pagereveal: fix the page as soon as the DOM is there.
    sync();
    addEventListener("pageshow", sync);
    const form = document.querySelector('button[name="theme"]')?.closest("form");
    if (!form) return;

    const other = (next) => form.querySelector(next === "dark" ? ".to-light" : ".to-dark");

    const finish = (next) => {
      const b = other(next);
      if (b && b.offsetParent !== null) b.focus({ preventScroll: true });
    };

    // Phones (coarse pointer) and WebKit: clipping the View Transition snapshots runs on
    // the main thread or too slowly for a phone GPU, so they get the transform disc below,
    // which runs on the compositor at the display's refresh rate.
    const webkit = typeof navigator !== "undefined" &&
      /AppleWebKit/.test(navigator.userAgent) && !/Chrome|Chromium|Android/.test(navigator.userAgent);
    const discOnly = webkit || (typeof matchMedia === "function" && matchMedia("(pointer: coarse)").matches);

    // Click-point wave without View Transitions (and on phones/WebKit): a disc of the new
    // theme colour grows out of the click point to dark, or the old colour shrinks back
    // into it to light. Only transform animates, so the compositor keeps the circle smooth.
    const disc = (next, x, y, r) => {
      const had = root.hasAttribute("data-theme");
      const was = root.dataset.theme;
      root.dataset.theme = next;
      const nextBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      if (had) root.dataset.theme = was;
      else delete root.dataset.theme;
      const oldBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      const toDark = next === "dark";
      const base = Math.ceil(Math.hypot(innerWidth, innerHeight));
      const grow = (2 * r) / base;
      const el = document.createElement("div");
      el.className = "theme-wave";
      el.setAttribute("aria-hidden", "true");
      el.style.setProperty("--wave-bg", toDark ? nextBg : oldBg);
      el.style.left = x - base / 2 + "px";
      el.style.top = y - base / 2 + "px";
      el.style.width = base + "px";
      el.style.height = base + "px";
      el.style.transform = `scale(${toDark ? 0 : grow})`;
      document.body.append(el);
      const done = () => {
        el.remove();
        finish(next);
      };
      if (typeof el.animate !== "function") {
        apply(next);
        done();
        return;
      }
      if (!toDark) apply(next); // the light page sits under the dark disc being scaled away
      const anim = el.animate(
        [{ transform: `scale(${toDark ? 0 : grow})` }, { transform: `scale(${toDark ? grow : 0})` }],
        { duration: 480, easing: "cubic-bezier(0.4, 0, 0.2, 1)" }
      );
      const flip = () => {
        if (toDark) apply(next);
        done();
      };
      anim.finished.then(flip, flip);
      // Never leave the disc behind if something cancels the animation.
      setTimeout(() => {
        if (el.isConnected) flip();
      }, 900);
    };

    const swap = (next, x, y) => {
      const r = Math.ceil(Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)));
      // The theme wave is the one motion that runs even when the system asks for less motion
      // (its CSS sits outside the reduced-motion query), so only phones, WebKit and a
      // missing API take the disc.
      if (discOnly || typeof document.startViewTransition !== "function") {
        disc(next, x, y, r);
        return;
      }
      root.style.setProperty("--vt-x", x + "px");
      root.style.setProperty("--vt-y", y + "px");
      root.style.setProperty("--vt-r", r + "px");
      root.classList.add("vt-theme", next === "dark" ? "vt-to-dark" : "vt-to-light");
      const vt = document.startViewTransition(() => apply(next));
      const done = () => {
        root.classList.remove("vt-theme", "vt-to-dark", "vt-to-light");
        root.style.removeProperty("--vt-x");
        root.style.removeProperty("--vt-y");
        root.style.removeProperty("--vt-r");
        finish(next);
      };
      vt.finished.then(done, done);
    };

    form.addEventListener("click", (e) => {
      const btn = e.target.closest('button[name="theme"]');
      if (!btn || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      const next = btn.value === "dark" ? "dark" : "light";
      const rect = btn.getBoundingClientRect();
      const x = e.detail ? e.clientX : rect.left + rect.width / 2;
      const y = e.detail ? e.clientY : rect.top + rect.height / 2;
      swap(next, x, y);
    });
  };

  if (document.readyState === "loading") addEventListener("DOMContentLoaded", init, { once: true });
  else init();
})();
