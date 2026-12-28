// Page content enters as it is scrolled into view: a block starts 100px lower,
// fades in over 500ms, and blocks that come in together are 50ms apart. The hidden
// starting state needs the `.rv` class set here, before the first frame; without
// this script the CSS hides nothing and the page is readable as is.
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
  let intro = true;
  const settle = () => {
    for (const el of wave) el.classList.add("settled");
    wave = [];
  };
  // The reader's first scroll ends the intro wave instead of letting it run alongside.
  addEventListener("scroll", () => {
    if (!intro) return;
    intro = false;
    settle();
  }, { passive: true });

  const start = () => {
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
          if (wave.length) intro = false;
          settle();
          wave = next;
        }
      },
      // A huge top margin counts blocks above the viewport as in view: a jump down
      // the page (hash link, back-to-top, find) must not leave skipped blocks hidden.
      { rootMargin: "100000px 0px 0px 0px" },
    );
    for (const el of document.querySelectorAll(selector)) io.observe(el);
  };

  if (document.readyState === "loading") addEventListener("DOMContentLoaded", start, { once: true });
  else start();
})();
