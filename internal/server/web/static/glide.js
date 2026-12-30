// Sliding highlight for menu lists: one pill glides to the hovered row with the
// motion of the theme select rows. Menus opt in with data-glide="<row selector>".
(() => {
  const attach = (menu, selector) => {
    if (!menu || menu.dataset.glideReady || !selector) return;
    if (!menu.querySelector(selector)) return;
    menu.dataset.glideReady = "1";
    const pill = document.createElement("span");
    pill.className = "glide-pill";
    pill.setAttribute("aria-hidden", "true");
    menu.prepend(pill);
    let cur = null;
    const place = (row, animate) => {
      const mr = menu.getBoundingClientRect();
      const rr = row.getBoundingClientRect();
      pill.style.transitionDuration = animate ? "" : "0ms, 0ms, 0ms, 150ms";
      pill.style.width = rr.width + "px";
      pill.style.height = rr.height + "px";
      // Absolute children start at the padding box, inside the border.
      const x = rr.left - mr.left - menu.clientLeft;
      const y = rr.top - mr.top - menu.clientTop;
      pill.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px)`;
      pill.style.opacity = "1";
    };
    const hide = () => {
      cur = null;
      pill.style.opacity = "0";
      delete menu.dataset.glideLive;
    };
    const live = (row) => {
      const moved = cur !== null;
      cur = row;
      menu.dataset.glideLive = "";
      place(row, moved);
    };
    menu.addEventListener("pointerover", (e) => {
      if (e.pointerType === "touch") return;
      const row = e.target?.closest?.(selector);
      if (!row || !menu.contains(row)) {
        if (menu.contains(e.target)) hide();
        return;
      }
      if (row !== cur) live(row);
    });
    menu.addEventListener("pointerleave", hide);
    menu.addEventListener("toggle", (e) => {
      if (e.newState === "closed") hide();
    });
    menu.addEventListener("scroll", () => {
      if (cur && cur.offsetParent !== null) place(cur, false);
      else if (cur) hide();
    }, { passive: true });
    if (typeof ResizeObserver === "function") {
      new ResizeObserver(() => {
        if (cur && cur.offsetParent !== null) place(cur, false);
        else if (cur) hide();
      }).observe(menu);
    }
  };
  document.querySelectorAll("[data-glide]").forEach((menu) => attach(menu, menu.dataset.glide));
})();
