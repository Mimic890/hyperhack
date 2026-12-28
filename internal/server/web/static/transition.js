// Page content enters as it is scrolled into view: a block starts 100px lower,
// fades in over 500ms, and blocks that come in together are 50ms apart. Blocks
// already on screen at load stay put, so a post never assembles from separately
// moving headings and images; `.rv` goes on only after those blocks are marked
// settled, so nothing is hidden at first paint. Without this script nothing is hidden.
(() => {
  if (!("IntersectionObserver" in globalThis)) return;
  const root = document.documentElement;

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
    const rest = [];
    for (const el of document.querySelectorAll(selector)) {
      if (el.getBoundingClientRect().top < innerHeight) el.classList.add("in", "settled");
      else rest.push(el);
    }
    root.classList.add("rv");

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

  if (document.readyState === "loading") addEventListener("DOMContentLoaded", start, { once: true });
  else start();
})();
