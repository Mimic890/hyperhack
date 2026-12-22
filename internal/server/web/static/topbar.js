// The top bar never squeezes the site name: as soon as the search box would come
// closer than AIR px to it, the box shrinks to the icon button of a phone
// (.topbar.compact-search in the CSS). The width of the open box, margins
// included, is measured while it is open, so the switch cannot flip back and forth.
(() => {
  const bar = document.querySelector(".topbar");
  const brand = bar && bar.querySelector(".brand");
  const span = brand && brand.querySelector("span");
  const tools = bar && bar.querySelector(".tools");
  const field = tools && tools.querySelector(".search-field");
  if (!field || !brand) return;

  const AIR = 32; // free px kept between the site name and the tools
  const outer = (el) => {
    const cs = getComputedStyle(el);
    return el.offsetWidth + parseFloat(cs.marginLeft) + parseFloat(cs.marginRight);
  };
  let full = 0; // outer width of the search box when it shows the label

  const fit = () => {
    if (!bar.classList.contains("compact-search")) full = outer(field);
    if (!full) return;
    // The brand as if the name were not cut off, and the tools as if the search
    // box still had its full width.
    const brandFull = brand.scrollWidth - (span ? span.clientWidth - span.scrollWidth : 0);
    const cs = getComputedStyle(bar);
    const inner = bar.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
    const gap = parseFloat(cs.columnGap) || 0;
    const toolsFull = tools.offsetWidth - outer(field) + full;
    bar.classList.toggle("compact-search", inner - brandFull - toolsFull - gap < AIR);
  };

  fit();
  addEventListener("resize", fit);
  if (document.fonts) document.fonts.ready.then(fit);
})();
