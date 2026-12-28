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

    // Browsers without View Transitions: a full-screen colour sheet grows from the click
    // point to dark, or shrinks back into it to light, through the Web Animations API.
    const disc = (next, x, y, r) => {
      const had = root.hasAttribute("data-theme");
      const was = root.dataset.theme;
      root.dataset.theme = next;
      const nextBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      if (had) root.dataset.theme = was;
      else delete root.dataset.theme;
      const oldBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      const toDark = next === "dark";
      const from = toDark ? `circle(0px at ${x}px ${y}px)` : `circle(${r}px at ${x}px ${y}px)`;
      const to = toDark ? `circle(${r}px at ${x}px ${y}px)` : `circle(0px at ${x}px ${y}px)`;
      const el = document.createElement("div");
      el.className = "theme-wave";
      el.setAttribute("aria-hidden", "true");
      el.style.setProperty("--wave-bg", toDark ? nextBg : oldBg);
      el.style.clipPath = from;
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
      if (!toDark) apply(next); // the light page sits under the dark sheet being clipped away
      const anim = el.animate([{ clipPath: from }, { clipPath: to }], {
        duration: 480,
        easing: "cubic-bezier(0.4, 0, 0.2, 1)",
      });
      const flip = () => {
        if (toDark) apply(next);
        done();
      };
      anim.finished.then(flip, flip);
      // Never leave the sheet behind if something cancels the animation.
      setTimeout(() => {
        if (el.isConnected) flip();
      }, 900);
    };

    const swap = (next, x, y) => {
      const r = Math.ceil(Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)));
      // The theme wave is the one motion that runs even when the system asks for less motion
      // (its CSS sits outside the reduced-motion query), so only a missing API falls back.
      if (typeof document.startViewTransition !== "function") {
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
