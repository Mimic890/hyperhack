// Theme switch without a reload: the new palette grows out of the pressed button.
// The form still posts to /prefs when the script does not run.
(() => {
  const root = document.documentElement;
  const form = document.querySelector('button[name="theme"]')?.closest("form");
  if (!form) return;
  const reduce = matchMedia("(prefers-reduced-motion: reduce)");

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

  // A page that was prerendered before the theme changed must not show the old one.
  const stored = () => {
    const m = document.cookie.match(/(?:^|; )theme=(light|dark)/);
    return m && m[1];
  };
  addEventListener("pagereveal", () => {
    const t = stored();
    if (t && root.dataset.theme && root.dataset.theme !== t) paint(t);
  });

  const other = (next) => form.querySelector(next === "dark" ? ".to-light" : ".to-dark");

  const finish = (next) => {
    const b = other(next);
    if (b && b.offsetParent !== null) b.focus({ preventScroll: true });
  };

  // Browsers without View Transitions: an opaque disc in the new background colour grows
  // from the button, then the theme flips under it.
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
    root.style.setProperty("--vt-x", x + "px");
    root.style.setProperty("--vt-y", y + "px");
    root.style.setProperty("--vt-r", r + "px");
    document.body.append(el);
    const done = () => {
      el.remove();
      root.style.removeProperty("--vt-x");
      root.style.removeProperty("--vt-y");
      root.style.removeProperty("--vt-r");
    };
    el.addEventListener("animationend", () => {
      apply(next);
      done();
      finish(next);
    }, { once: true });
    // No animation at all (an old engine): never leave the disc behind.
    setTimeout(() => {
      if (!el.isConnected) return;
      if (root.dataset.theme !== next) apply(next);
      done();
      finish(next);
    }, 900);
  };

  const swap = (next, x, y) => {
    if (reduce.matches) {
      apply(next);
      finish(next);
      return;
    }
    const r = Math.ceil(Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)));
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
})();
