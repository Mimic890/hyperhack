// Press feedback on touch: unlike a mouse, a phone keeps :active after the finger lifts,
// so the dip is a class that comes off on pointerup or pointercancel.
(() => {
  // Hover feedback is for real pointers only: a mouse or a pad, not a phone.
  if (navigator.maxTouchPoints === 0 || matchMedia("(hover: hover)").matches || matchMedia("(any-hover: hover)").matches) {
    document.documentElement.classList.add("has-hover");
  }

  let el = null;
  let down = null;
  const release = () => {
    if (el) el.classList.remove("press");
    el = null;
    down = null;
  };
  document.addEventListener("pointerdown", (e) => {
    if (e.pointerType === "mouse") return; // the mouse uses :active in CSS
    release();
    const t = e.target instanceof Element && e.target.closest("a, button, summary");
    if (!t) return;
    el = t;
    down = { x: e.clientX, y: e.clientY };
    el.classList.add("press");
    addEventListener("pointerup", release, { once: true });
    addEventListener("pointercancel", release, { once: true });
  }, { passive: true });
  // A drag is a scroll: take the press off before the browser cancels the pointer.
  addEventListener("pointermove", (e) => {
    if (!el || !down) return;
    if (Math.hypot(e.clientX - down.x, e.clientY - down.y) > 8) release();
  }, { passive: true });
  addEventListener("scroll", release, { passive: true });
})();
