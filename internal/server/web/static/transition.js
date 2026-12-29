// Page content enters as the page opens and as it is scrolled into view: a block
// starts 100px lower, fades in over 500ms, and blocks that come in together are 50ms
// apart. The first screen enters as one sheet - the same animation with no stagger, so
// a post opens with an entrance instead of assembling from separately moving headings
// and images. `.rv` goes on before the first frame, so nothing paints and then jumps;
// the opening wave waits for DOMContentLoaded, or for pagereveal when the page was
// prerendered (so a prerendered page still plays it when the reader lands on it).
// Without this script the CSS hides nothing.
(() => {
  if (!("IntersectionObserver" in globalThis)) return;
  const root = document.documentElement;
  root.classList.add("rv");

  const selector = [
    "main > :not(.home):not(.post)",
    ".home-main > *",
    ".home-side > *",
    ".post > .post-head",
    ".post .votes",
    ".post .post-nav",
    ".prose > *:not(.depth)",
  ].join(", ");

  let wave = [];
  const settle = () => {
    for (const el of wave) el.classList.add("settled");
    wave = [];
  };

  const start = () => {
    const first = [];
    const rest = [];
    for (const el of document.querySelectorAll(selector)) {
      if (el.getBoundingClientRect().top < innerHeight) first.push(el);
      else rest.push(el);
    }
    // Same delay on every block above the fold: they move and fade as one layer.
    for (const el of first) el.classList.add("in");
    wave = first;

    const io = new IntersectionObserver(
      (entries) => {
        let i = 0;
        const next = [];
        for (const e of entries) {
          if (!e.isIntersecting) continue;
          // Inline style would be blocked by the CSP; the CSSOM is not. The stagger is
          // capped so a batch of adjacent headings does not queue for seconds.
          e.target.style.animationDelay = Math.min(i++, 6) * 50 + "ms";
          e.target.classList.add("in");
          io.unobserve(e.target);
          next.push(e.target);
        }
        if (next.length) {
          // A new wave settles the previous one: scrolling never runs two waves at once.
          settle();
          wave = next;
        }
      },
      // A huge top margin counts blocks above the viewport as in view: a jump down
      // the page (hash link, back-to-top, find) must not leave skipped blocks hidden.
      { rootMargin: "100000px 0px 0px 0px" },
    );
    for (const el of rest) io.observe(el);
  };

  if (document.prerendering) addEventListener("pagereveal", start, { once: true });
  else if (document.readyState === "loading") addEventListener("DOMContentLoaded", start, { once: true });
  else start();
})();
