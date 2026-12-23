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

  const swap = (btn, next, x, y) => {
    const focus = () => {
      const b = other(next);
      if (b && b.offsetParent !== null) b.focus({ preventScroll: true });
    };
    if (reduce.matches || typeof document.startViewTransition !== "function") {
      apply(next);
      focus();
      return;
    }
    const r = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y));
    root.style.setProperty("--vt-x", x + "px");
    root.style.setProperty("--vt-y", y + "px");
    root.style.setProperty("--vt-r", Math.ceil(r) + "px");
    root.classList.add("vt-theme");
    const vt = document.startViewTransition(() => apply(next));
    const done = () => {
      root.classList.remove("vt-theme");
      root.style.removeProperty("--vt-x");
      root.style.removeProperty("--vt-y");
      root.style.removeProperty("--vt-r");
      focus();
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
    swap(btn, next, x, y);
  });
})();
