// Cards and controls lean away from the pointer and drag behind it, with a slow viscous
// follow: the CSS transition on transform does the lag. Only a real pointer moves them;
// a touch has no hover at all. The transform goes through the CSSOM (the CSP forbids
// inline styles).
(() => {
  if (!document.documentElement.classList.contains("has-hover")) return;
  const SEL = ".featured, .row, .card, .post-card, .tools button, .tools .icon, .tools .account-link, .tools .search-field, .foot-links a, .tag, .pager a, .search button, .copy, .vote, .to-top, .error a";
  const CARD = ".featured, .row, .card";
  let active = null, at = null, queued = false, held = null;

  const rest = (el) => {
    el.style.transform = "";
    el.style.willChange = "";
  };

  const draw = () => {
    queued = false;
    if (!active || !at || held === active) return;
    const r = active.getBoundingClientRect();
    // -0.5 at the left/top edge, 0 at the middle, 0.5 at the right/bottom edge.
    const dx = Math.max(-0.5, Math.min(0.5, (at.clientX - r.left) / r.width - 0.5));
    const dy = Math.max(-0.5, Math.min(0.5, (at.clientY - r.top) / r.height - 0.5));
    const card = active.matches(CARD);
    const pull = Math.min(card ? 12 : 6, Math.min(r.width, r.height) * 0.18);
    // The element moves the other way, away from the pointer.
    const x = -dx * pull, y = -dy * pull * 0.5;
    active.style.transform = `translate3d(${x.toFixed(2)}px, ${y.toFixed(2)}px, 0) scale(${card ? 1.014 : 1.05})`;
  };

  const leave = () => {
    if (active) rest(active);
    active = null;
    at = null;
  };

  document.addEventListener("pointermove", (e) => {
    if (e.pointerType === "touch") {
      leave();
      return;
    }
    const hit = e.target instanceof Element ? e.target.closest(SEL) : null;
    // Menus keep only their gliding highlight; the labels stay still, so no lean.
    const el = hit && !hit.closest(".glide-select, .lang-menu, .user-menu-pop") ? hit : null;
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

  // A press takes over with the CSS dip: the inline lean steps aside while the button
  // is down. Cards with a stretched link keep their lean until the click lands — snapping
  // them back on pointerdown moved the link out from under the pointer and made the
  // first click miss.
  document.addEventListener("pointerdown", () => {
    if (!active) return;
    if (active.matches(CARD) || active.matches(".post-card")) return;
    held = active;
    rest(active);
  }, { passive: true });
  const unhold = () => { held = null; };
  document.addEventListener("pointerup", unhold, { passive: true });
  document.addEventListener("pointercancel", unhold, { passive: true });
  document.addEventListener("pointerleave", leave);
  window.addEventListener("blur", leave);
})();
