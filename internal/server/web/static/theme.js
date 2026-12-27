// Theme switch without a reload: to dark a disc of dark grows from the screen centre,
// to light the old dark layer is pulled in towards the centre.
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

  const apply = (next) => {
    paint(next);
    const secure = location.protocol === "https:" ? "; Secure" : "";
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

    // A full-screen sheet in one theme colour animates its clip-path: going dark, the
    // dark sheet grows from the centre; going light, the old dark sheet shrinks to it.
    const wave = (next) => {
      const had = root.hasAttribute("data-theme");
      const was = root.dataset.theme;
      root.dataset.theme = next;
      const nextBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      if (had) root.dataset.theme = was;
      else delete root.dataset.theme;
      const oldBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      const toDark = next === "dark";
      const r = Math.ceil(Math.hypot(innerWidth / 2, innerHeight / 2));
      const from = toDark ? "circle(0px at 50% 50%)" : `circle(${r}px at 50% 50%)`;
      const to = toDark ? `circle(${r}px at 50% 50%)` : "circle(0px at 50% 50%)";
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
      // The theme wave is the one motion that runs even when the system asks for less
      // motion (its CSS sits outside the reduced-motion query), so only a missing API falls back.
      if (typeof el.animate !== "function") {
        apply(next);
        done();
        return;
      }
      if (!toDark) apply(next); // the light page waits under the dark sheet that is clipped away
      const anim = el.animate([{ clipPath: from }, { clipPath: to }], {
        duration: 520,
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
      }, 1000);
    };

    form.addEventListener("click", (e) => {
      const btn = e.target.closest('button[name="theme"]');
      if (!btn || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      wave(btn.value === "dark" ? "dark" : "light");
    });
  };

  if (document.readyState === "loading") addEventListener("DOMContentLoaded", init, { once: true });
  else init();
})();
