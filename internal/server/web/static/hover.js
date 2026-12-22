// Post cards lean away from the pointer and grow a little, with a slow viscous
// follow (the CSS transition does the lag). Only with a real pointer, and not
// with reduced motion. The transform is set through the CSSOM, the CSP forbids
// inline styles.
(() => {
  const fine = window.matchMedia("(hover: hover) and (pointer: fine)");
  const calm = window.matchMedia("(prefers-reduced-motion: reduce)");
  if (!fine.matches || calm.matches) return;

  const SEL = ".featured, .row, .card";
  const PULL = 12; // px sideways at the card edge
  const LIFT = 6;  // px up or down at the card edge
  const GROW = 1.014;
  let active = null, at = null, queued = false;

  const rest = (el) => {
    el.style.transform = "";
    el.style.willChange = "";
  };

  const draw = () => {
    queued = false;
    if (!active || !at) return;
    const r = active.getBoundingClientRect();
    // -0.5 at the left/top edge, 0 at the middle, 0.5 at the right/bottom edge.
    const dx = Math.max(-0.5, Math.min(0.5, (at.clientX - r.left) / r.width - 0.5));
    const dy = Math.max(-0.5, Math.min(0.5, (at.clientY - r.top) / r.height - 0.5));
    // The card moves the other way, away from the pointer.
    active.style.transform = `translate3d(${(-dx * PULL).toFixed(2)}px, ${(-dy * LIFT).toFixed(2)}px, 0) scale(${GROW})`;
  };

  document.addEventListener("pointermove", (e) => {
    const el = e.target instanceof Element ? e.target.closest(SEL) : null;
    if (el !== active) {
      if (active) rest(active);
      active = el;
      if (active) active.style.willChange = "transform";
    }
    if (!active) return;
    at = e;
    if (!queued) {
      queued = true;
      requestAnimationFrame(draw);
    }
  }, { passive: true });

  const leave = () => {
    if (active) rest(active);
    active = null;
    at = null;
  };
  document.addEventListener("pointerleave", leave);
  window.addEventListener("blur", leave);
})();
