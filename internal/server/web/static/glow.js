// BorderGlow from React Bits: a pointer near the card's edge lights its mesh border and
// the outer glow, with the cone following the pointer angle. Ported without React.
(() => {
  const card = document.querySelector(".featured.border-glow-card");
  if (!card) return;
  const hasHover = document.documentElement.classList.contains("has-hover");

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

  const setProximity = (v) => card.style.setProperty("--edge-proximity", v.toFixed(3));
  const setAngle = (v) => card.style.setProperty("--cursor-angle", v.toFixed(3) + "deg");

  // The border follows a mouse only: a finger scrolls the page, so tracking it would
  // repaint the glow on every touch frame and never leave it off.
  card.addEventListener("pointermove", (e) => {
    if (e.pointerType !== "mouse") return;
    const rect = card.getBoundingClientRect();
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;
    setProximity(edgeProximity(x, y) * 100);
    setAngle(cursorAngle(x, y));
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

  let cancels = [];
  const run = (opts) => cancels.push(animateValue(opts));
  const stop = () => {
    cancels.forEach((cancel) => cancel());
    cancels = [];
  };

  // Touch: one short sweep from the finger, then the glow fades out by itself within a
  // second so the card is back in its normal state (a phone has no hover to end it).
  const pulse = (x, y) => {
    stop();
    card.classList.add("sweep-active");
    if (x !== undefined) {
      const rect = card.getBoundingClientRect();
      setAngle(cursorAngle(x - rect.left, y - rect.top));
    }
    run({ duration: 250, onUpdate: setProximity });
    run({
      duration: 750,
      delay: 250,
      start: 100,
      end: 0,
      onUpdate: setProximity,
      onEnd: () => {
        card.classList.remove("sweep-active");
        cancels = [];
      },
    });
  };

  card.addEventListener("pointerdown", (e) => {
    if (e.pointerType === "mouse") return;
    pulse(e.clientX, e.clientY);
  });

  if (!hasHover) {
    pulse();
    return;
  }

  // Mouse: the glow runs around the card once on mount, then the pointer drives it.
  const angleStart = 110;
  const angleEnd = 465;
  const sweepAngle = (v) => setAngle((angleEnd - angleStart) * (v / 100) + angleStart);
  card.classList.add("sweep-active");
  card.style.setProperty("--cursor-angle", angleStart + "deg");
  run({ duration: 500, onUpdate: setProximity });
  run({ ease: easeInCubic, duration: 1500, end: 50, onUpdate: sweepAngle });
  run({ ease: easeOutCubic, delay: 1500, duration: 2250, start: 50, end: 100, onUpdate: sweepAngle });
  run({
    ease: easeInCubic,
    delay: 2500,
    duration: 1500,
    start: 100,
    end: 0,
    onUpdate: setProximity,
    onEnd: () => {
      card.classList.remove("sweep-active");
      cancels = [];
    },
  });
})();
