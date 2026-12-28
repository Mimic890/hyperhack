// Navigation feedback: a thin bar at the top appears only when the next page is slow.
// Links are prefetched through the Speculation-Rules response header, so most clicks are instant.
(() => {
  const DELAY = 160;
  let timer;
  let bar;
  const stop = () => {
    clearTimeout(timer);
    timer = undefined;
    if (bar) {
      bar.remove();
      bar = undefined;
    }
  };
  addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = e.target instanceof Element && e.target.closest("a[href]");
    if (!a || a.target || a.hasAttribute("download")) return;
    const url = new URL(a.href, location.href);
    if (url.origin !== location.origin) return;
    if (url.pathname === location.pathname && url.hash) return;
    if (url.pathname === "/prefs" || url.pathname.startsWith("/api/")) return;
    // Browsers download the feed instead of navigating, so pagehide never clears the bar.
    if (url.pathname === "/rss.xml") return;
    stop();
    timer = setTimeout(() => {
      bar = document.createElement("div");
      bar.className = "nav-bar";
      document.body.append(bar);
    }, DELAY);
  });
  addEventListener("pageshow", stop);
  addEventListener("pagehide", stop);
})();
