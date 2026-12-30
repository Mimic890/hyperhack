// Interactive day chart on /admin/stats: hovering, focusing or tapping a column
// highlights it and shows the day, views and unique visitors in a tooltip.
(() => {
  const chart = document.querySelector(".chart");
  const card = chart?.closest(".stats-chart");
  if (!chart || !card) return;
  const bars = [...chart.querySelectorAll(".chart-bar")];
  if (!bars.length) return;
  const label = (cls) => document.querySelector(`.stats-legend .${cls}`)?.dataset.label || cls;
  const labels = [label("lg-views"), label("lg-uniques")];
  const lang = document.documentElement.lang || "en";
  const tip = document.createElement("div");
  tip.className = "chart-tip";
  tip.setAttribute("role", "status");
  card.append(tip);
  const dayText = (iso) => {
    const d = new Date(iso + "T00:00:00");
    if (Number.isNaN(d.getTime())) return iso;
    return new Intl.DateTimeFormat(lang, { day: "numeric", month: "short", year: "numeric" }).format(d);
  };
  const show = (bar, x, y) => {
    bars.forEach((b) => b.classList.toggle("is-hot", b === bar));
    chart.classList.add("has-hot");
    tip.textContent = "";
    const head = document.createElement("strong");
    head.textContent = dayText(bar.dataset.day || "");
    tip.append(head);
    for (const [key, name] of [["views", labels[0]], ["uniques", labels[1]]]) {
      const row = document.createElement("span");
      row.textContent = `${name}: ${bar.dataset[key] || "0"}`;
      tip.append(row);
    }
    tip.classList.add("on");
    const cr = card.getBoundingClientRect();
    const sr = chart.getBoundingClientRect();
    const tw = tip.offsetWidth, th = tip.offsetHeight;
    const left = Math.max(4, Math.min(cr.width - tw - 4, x - cr.left - tw / 2));
    // Keep the tooltip inside the plot area, never over the card heading and legend.
    const minTop = sr.top - cr.top + 4;
    const maxTop = Math.max(minTop, sr.bottom - cr.top - th - 4);
    let top = y - cr.top - th - 10;
    if (top < minTop) top = y - cr.top + 16;
    top = Math.max(minTop, Math.min(maxTop, top));
    tip.style.left = Math.round(left) + "px";
    tip.style.top = Math.round(top) + "px";
  };
  const hide = () => {
    bars.forEach((b) => b.classList.remove("is-hot"));
    chart.classList.remove("has-hot");
    tip.classList.remove("on");
  };
  for (const bar of bars) {
    bar.addEventListener("pointerenter", (e) => show(bar, e.clientX, e.clientY));
    bar.addEventListener("pointermove", (e) => show(bar, e.clientX, e.clientY));
    bar.addEventListener("pointerleave", hide);
    bar.addEventListener("focus", () => {
      const r = bar.getBoundingClientRect();
      show(bar, r.left + r.width / 2, r.top);
    });
    bar.addEventListener("blur", hide);
  }
  chart.addEventListener("pointerleave", hide);
  document.addEventListener("pointerdown", (e) => {
    if (!chart.contains(e.target)) hide();
  }, { passive: true });
})();
