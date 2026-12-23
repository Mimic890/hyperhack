// Touch screens have no hover, so the browser cannot start a prerender before the tap.
// Warm the HTTP cache for the articles the reader is about to reach instead: what is on
// screen, the next few below it, and the tapped link at once. Desktop prerenders itself
// through the Speculation-Rules header and never runs this.
(() => {
  if (!matchMedia("(pointer: coarse)").matches) return;
  const ahead = Number(document.querySelector('meta[name="prefetch"]')?.content) || 0;
  if (ahead <= 0) return;

  const seen = new Set();
  const queue = [];
  let running = 0;
  const pump = () => {
    while (running < 2 && queue.length) {
      const url = queue.shift();
      running++;
      fetch(url, { credentials: "same-origin", priority: "low" })
        .catch(() => {})
        .finally(() => {
          running--;
          pump();
        });
    }
  };
  const load = (url) => {
    if (seen.has(url)) return;
    seen.add(url);
    queue.push(url);
    pump();
  };

  const items = [];
  for (const a of document.querySelectorAll('a[href*="/posts/"]')) {
    let u;
    try {
      u = new URL(a.href, location.href);
    } catch {
      continue;
    }
    if (u.origin !== location.origin || !/^\/posts\/[a-z0-9-]+$/.test(u.pathname)) continue;
    if (u.pathname === location.pathname) continue;
    items.push({ a, url: u.href });
  }
  if (!items.length) return;

  let ticking = false;
  const update = () => {
    ticking = false;
    const h = innerHeight;
    const below = [];
    for (const { a, url } of items) {
      const r = a.getBoundingClientRect();
      if (r.bottom > 0 && r.top < h) load(url);
      else if (r.top >= h) below.push(url);
    }
    for (const url of below.slice(0, ahead)) load(url);
  };
  const plan = () => {
    if (ticking) return;
    ticking = true;
    requestAnimationFrame(update);
  };
  addEventListener("scroll", plan, { passive: true });
  addEventListener("resize", plan, { passive: true });

  // A tap is the last moment the browser still has time to fetch.
  addEventListener(
    "pointerdown",
    (e) => {
      const a = e.target instanceof Element && e.target.closest('a[href*="/posts/"]');
      if (!a || a.origin !== location.origin) return;
      load(a.href);
    },
    { capture: true, passive: true },
  );

  update();
})();
