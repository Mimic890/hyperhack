// Touch screens have no hover, so the browser cannot start a prerender before the tap.
// Warm the HTTP cache for the articles the reader is about to reach instead: what is on
// screen, the next few below it, and the tapped link at once. Desktop prerenders itself
// through the Speculation-Rules header and never runs this.
(() => {
  if (!matchMedia("(pointer: coarse)").matches) return;
  if (navigator.connection && navigator.connection.saveData) return;
  const ahead = Number(document.querySelector('meta[name="prefetch"]')?.content) || 0;
  if (ahead <= 0) return;

  const seen = new Set();
  const queue = [];
  let current = null;
  let stopped = false;
  let started = false;

  const cancel = () => {
    queue.length = 0;
    if (current) current.abort();
    current = null;
  };
  const stop = () => {
    stopped = true;
    cancel();
  };

  // One request at a time, so warming never competes with the page the reader opens.
  const pump = () => {
    if (stopped || current || !queue.length) return;
    const url = queue.shift();
    const ac = new AbortController();
    current = ac;
    fetch(url, { credentials: "same-origin", priority: "low", signal: ac.signal })
      .catch(() => {})
      .finally(() => {
        if (current === ac) current = null;
        pump();
      });
  };
  const load = (url) => {
    if (stopped || seen.has(url)) return;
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
    if (ticking || stopped) return;
    ticking = true;
    requestAnimationFrame(update);
  };

  // A form interaction or leaving the page cancels the warm-up queue and its request.
  const onForm = (e) => {
    if (e.target instanceof Element && e.target.closest("form")) stop();
  };
  for (const type of ["pointerdown", "focusin", "submit"]) addEventListener(type, onForm, true);
  addEventListener("pagehide", stop);

  // Wait until the page is idle before spending bandwidth on pages ahead.
  const start = () => {
    if (stopped || started) return;
    started = true;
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
  };
  if (typeof requestIdleCallback === "function") requestIdleCallback(start, { timeout: 2000 });
  else setTimeout(start, 200);
})();
