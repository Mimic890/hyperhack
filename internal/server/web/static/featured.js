// The featured card puts the date and the reading time next to the title while the row
// has room for both (.both). If only the reading time fits, it stays on the right and
// the date goes back under the title (.time). Otherwise both stay under the title.
(() => {
  const head = document.querySelector(".featured-head");
  if (!head) return;
  const h2 = head.querySelector("h2");
  const link = h2 && h2.querySelector("a");
  const meta = head.querySelector(".meta");
  const date = meta && meta.querySelector("time");
  const read = meta && meta.querySelector(".read");
  if (!h2 || !link || !meta || !date || !read) return;

  const GAP = 16; // the column gap of .featured-head, 1rem

  const fit = () => {
    head.classList.remove("both", "time");
    // The title on one line, whatever its length: nowrap keeps the link from wrapping,
    // so its width is the width of the whole title.
    h2.style.whiteSpace = "nowrap";
    const title = link.getBoundingClientRect().width;
    h2.style.whiteSpace = "";
    const avail = head.clientWidth;
    const gap = parseFloat(getComputedStyle(meta).columnGap) || 0; // between date and time
    const d = date.getBoundingClientRect().width;
    const r = read.getBoundingClientRect().width;
    if (title + d + r + gap + GAP <= avail) head.classList.add("both");
    else if (title + r + GAP <= avail) head.classList.add("time");
  };

  fit();
  addEventListener("resize", fit);
  if (document.fonts) document.fonts.ready.then(fit);
})();
