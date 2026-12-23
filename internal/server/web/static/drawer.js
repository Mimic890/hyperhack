// Phone drawer: keeps aria-expanded in step with the native popover and hands focus back.
(() => {
  const drawer = document.getElementById("drawer");
  const btn = document.querySelector(".menu-btn");
  if (!drawer || !btn) return;
  drawer.addEventListener("toggle", (e) => {
    const open = e.newState === "open";
    btn.setAttribute("aria-expanded", String(open));
    if (open) drawer.querySelector("a")?.focus();
    else btn.focus({ preventScroll: true });
  });
})();
