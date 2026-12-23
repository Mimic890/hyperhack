// Theme switch without a reload: the new palette grows out of the pressed button.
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

    // Browsers without View Transitions: an opaque disc in the new background colour grows
    // from the button through the Web Animations API, then the theme flips under it.
    const disc = (next, x, y, r) => {
      const had = root.hasAttribute("data-theme");
      const was = root.dataset.theme;
      root.dataset.theme = next;
      const bg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      if (had) root.dataset.theme = was;
      else delete root.dataset.theme;
      const el = document.createElement("div");
      el.className = "theme-wave";
      el.setAttribute("aria-hidden", "true");
      el.style.setProperty("--wave-bg", bg);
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
      const anim = el.animate(
        [{ clipPath: `circle(0px at ${x}px ${y}px)` }, { clipPath: `circle(${r}px at ${x}px ${y}px)` }],
        { duration: 480, easing: "cubic-bezier(0.4, 0, 0.2, 1)" },
      );
      const flip = () => {
        apply(next);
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
      // (its CSS sits outside the reduced-motion query), so only a missing API falls back.
      if (typeof document.startViewTransition !== "function") {
        disc(next, x, y, r);
        return;
      }
      root.style.setProperty("--vt-x", x + "px");
      root.style.setProperty("--vt-y", y + "px");
      root.style.setProperty("--vt-r", r + "px");
      root.classList.add("vt-theme");
      const vt = document.startViewTransition(() => apply(next));
      const done = () => {
        root.classList.remove("vt-theme");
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
