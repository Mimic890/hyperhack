// BorderGlow from React Bits: a pointer near the card's edge lights its mesh border and
// the outer glow, with the cone following the pointer angle. Ported without React.
(() => {
  const card = document.querySelector(".featured.border-glow-card");
  if (!card) return;

  const center = () => {
    const { width, height } = card.getBoundingClientRect();
    return [width / 2, height / 2];
  };

  const edgeProximity = (x, y) => {
    const [cx, cy] = center();
    const dx = x - cx;
    const dy = y - cy;
    let kx = Infinity;
    let ky = Infinity;
    if (dx !== 0) kx = cx / Math.abs(dx);
    if (dy !== 0) ky = cy / Math.abs(dy);
    return Math.min(Math.max(1 / Math.min(kx, ky), 0), 1);
  };

  const cursorAngle = (x, y) => {
    const [cx, cy] = center();
    const dx = x - cx;
    const dy = y - cy;
    if (dx === 0 && dy === 0) return 0;
    const degrees = Math.atan2(dy, dx) * (180 / Math.PI) + 90;
    return degrees < 0 ? degrees + 360 : degrees;
  };

  card.addEventListener("pointermove", (e) => {
    const rect = card.getBoundingClientRect();
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;
    card.style.setProperty("--edge-proximity", (edgeProximity(x, y) * 100).toFixed(3));
    card.style.setProperty("--cursor-angle", cursorAngle(x, y).toFixed(3) + "deg");
  });

  const easeOutCubic = (x) => 1 - Math.pow(1 - x, 3);
  const easeInCubic = (x) => x * x * x;

  const animateValue = ({ start = 0, end = 100, duration = 1000, delay = 0, ease = easeOutCubic, onUpdate, onEnd }) => {
    const t0 = performance.now() + delay;
    let frame = 0;
    const tick = () => {
      const t = Math.min((performance.now() - t0) / duration, 1);
      onUpdate(start + (end - start) * ease(t));
      if (t < 1) frame = requestAnimationFrame(tick);
      else if (onEnd) onEnd();
    };
    const timer = setTimeout(() => {
      frame = requestAnimationFrame(tick);
    }, delay);
    return () => {
      clearTimeout(timer);
      cancelAnimationFrame(frame);
    };
  };

  // Intro sweep: the glow runs around the card once, then rests until the pointer comes near.
  const angleStart = 110;
  const angleEnd = 465;
  const setAngle = (v) => card.style.setProperty("--cursor-angle", ((angleEnd - angleStart) * (v / 100) + angleStart).toFixed(3) + "deg");
  card.classList.add("sweep-active");
  card.style.setProperty("--cursor-angle", angleStart + "deg");
  animateValue({ duration: 500, onUpdate: (v) => card.style.setProperty("--edge-proximity", v) });
  animateValue({ ease: easeInCubic, duration: 1500, end: 50, onUpdate: setAngle });
  animateValue({ ease: easeOutCubic, delay: 1500, duration: 2250, start: 50, end: 100, onUpdate: setAngle });
  animateValue({ ease: easeInCubic, delay: 2500, duration: 1500, start: 100, end: 0, onUpdate: (v) => card.style.setProperty("--edge-proximity", v), onEnd: () => card.classList.remove("sweep-active") });
})();
