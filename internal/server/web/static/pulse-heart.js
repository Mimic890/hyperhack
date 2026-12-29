// PulseHeart: the like reaction on a post, ported from the React Bits component.
// The button is server-rendered; this script runs the press animation (swell,
// outline -> filled flip at 40%, pill beat, rolling count) and reports presses
// through the onChange callback, which may return a promise with the final state.
(() => {
  const OUT = 0.4;
  const CFG = { duration: 560, dotSize: 0.3, overshoot: 1.7, beat: 3, rollDuration: 350 };
  const format = (n) => new Intl.NumberFormat().format(n);
  const back = (k, c) => {
    const u = k - 1;
    return 1 + (c + 1) * u ** 3 + c * u ** 2;
  };
  const swellOf = (t, c) => (t <= 0 ? 0 : t < OUT ? 1 - (1 - t / OUT) ** 3 : 1 - back((t - OUT) / (1 - OUT), c));

  const create = (root, options = {}) => {
    if (!root || root.dataset.pulseReady) return null;
    const pill = root.querySelector(".pulse-heart__pill");
    const heart = root.querySelector(".pulse-heart__heart");
    const glyph = heart?.querySelector("g");
    const count = root.querySelector(".pulse-heart__count");
    const sr = root.querySelector(".pulse-heart__sr");
    if (!pill || !heart || !count) return null;
    root.dataset.pulseReady = "1";
    const label = root.dataset.label || "Like";
    let liked = root.dataset.liked === "true";
    let total = Math.max(0, Number(root.dataset.count) || 0);
    let shown = { liked, total };
    let raf = 0;
    let swell = 0;
    let roll = null;
    let rollTimer = 0;
    let pending = false;
    let viaPointer = false;

    const span = (text) => {
      const el = document.createElement("span");
      el.textContent = text;
      return el;
    };

    const digits = (n) => [...format(n)].map(span);

    const drawPlain = () => count.replaceChildren(...digits(shown.total));

    const drawRoll = () => {
      if (!roll) {
        drawPlain();
        return;
      }
      let cells;
      if (roll.at === -1) {
        cells = [[roll.up ? roll.a : roll.b, roll.up ? roll.b : roll.a, true]];
      } else {
        cells = [...roll.b].map((ch, i) =>
          i === roll.at ? [roll.up ? roll.a[i] : ch, roll.up ? ch : roll.a[i], true] : [ch, "", false],
        );
      }
      const nodes = cells.map(([top, bottom, change]) => {
        if (!change) return span(top);
        const slot = span("");
        slot.className = "pulse-heart__slot";
        const roller = span("");
        roller.className = "pulse-heart__roll";
        roller.append(span(top), span(bottom));
        slot.append(roller);
        return slot;
      });
      count.replaceChildren(...nodes);
      const roller = count.querySelector(".pulse-heart__roll");
      if (!roller) return;
      roller.style.transition = "none";
      roller.style.transform = `translateY(${roll.up ? "0" : "-1em"})`;
      void roller.offsetWidth;
      roller.style.transition = "";
      roller.style.transform = `translateY(${roll.up ? "-1em" : "0"})`;
    };

    const drawCount = () => (roll ? drawRoll() : drawPlain());

    const startRoll = (from, to) => {
      clearTimeout(rollTimer);
      if (from === to) {
        roll = null;
        drawPlain();
        return;
      }
      const a = format(from);
      const b = format(to);
      const changed = a.length === b.length ? [...b].flatMap((ch, i) => (ch !== a[i] ? [i] : [])) : [];
      roll = { a, b, at: changed.length === 1 ? changed[0] : -1, up: to > from };
      drawRoll();
      rollTimer = setTimeout(() => {
        roll = null;
        drawCount();
      }, CFG.rollDuration);
    };

    const updateSr = () => {
      if (sr) sr.textContent = `${label}, ${format(total)}`;
    };
    const syncAria = () => root.setAttribute("aria-pressed", String(liked));
    const applyShown = () => {
      root.dataset.liked = String(shown.liked);
      drawPlain();
    };

    const cancelRun = () => {
      if (raf) {
        cancelAnimationFrame(raf);
        raf = 0;
      }
      clearTimeout(rollTimer);
      roll = null;
      if (glyph) glyph.removeAttribute("transform");
      heart.style.transform = "";
      pill.style.transform = "";
      delete root.dataset.running;
    };

    const run = (nextLiked, nextTotal) => {
      cancelRun();
      const initial = swell;
      root.dataset.running = "";
      let swapped = false;
      let prev = 0;
      const t0 = performance.now();
      const tick = (now) => {
        const t = CFG.duration > 0 ? Math.min(1, (now - t0) / CFG.duration) : 1;
        const step = prev ? now - prev : 1000 / 60;
        prev = now;
        const s = t < OUT ? initial + (1 - initial) * swellOf(t, CFG.overshoot) : swellOf(t, CFG.overshoot);
        swell = s;
        const k = 1 - (1 - CFG.dotSize) * s;
        if (glyph) glyph.setAttribute("transform", `translate(12 12) scale(${k}) translate(-12 -12)`);
        else heart.style.transform = `scale(${k})`;
        pill.style.transform = `scale(${1 - (CFG.beat / 100) * s})`;
        if (!swapped && t + step / 2 / CFG.duration >= OUT) {
          swapped = true;
          root.dataset.liked = String(nextLiked);
          startRoll(shown.total, nextTotal);
          shown = { liked: nextLiked, total: nextTotal };
        }
        if (t < 1) {
          raf = requestAnimationFrame(tick);
          return;
        }
        raf = 0;
        if (glyph) glyph.removeAttribute("transform");
        heart.style.transform = "";
        pill.style.transform = "";
        delete root.dataset.running;
        if (liked !== shown.liked || total !== shown.total) {
          shown = { liked, total };
          applyShown();
        }
      };
      raf = requestAnimationFrame(tick);
    };

    const press = (pointer) => {
      if (root.disabled || pending) return;
      const before = { liked, total };
      liked = !liked;
      total = Math.max(0, total + (liked ? 1 : -1));
      syncAria();
      updateSr();
      pending = true;
      let result;
      try {
        result = options.onChange
          ? options.onChange(liked, total, { liked: before.liked, total: before.total })
          : undefined;
      } catch (err) {
        result = Promise.reject(err);
      }
      if (pointer) run(liked, total);
      else {
        cancelRun();
        shown = { liked, total };
        applyShown();
      }
      Promise.resolve(result).then(
        (res) => {
          pending = false;
          if (!res || typeof res.total !== "number") return;
          const nextLiked = typeof res.liked === "boolean" ? res.liked : liked;
          if (nextLiked === liked && res.total === total) return;
          liked = nextLiked;
          total = Math.max(0, res.total);
          syncAria();
          updateSr();
          if (!raf) {
            shown = { liked, total };
            applyShown();
          }
        },
        () => {
          pending = false;
          cancelRun();
          liked = before.liked;
          total = before.total;
          syncAria();
          updateSr();
          shown = { liked, total };
          applyShown();
        },
      );
    };

    root.addEventListener("pointerdown", (e) => {
      if (e.button !== 0 || root.disabled) return;
      viaPointer = true;
      root.dataset.pressed = "";
    });
    const release = () => {
      delete root.dataset.pressed;
    };
    root.addEventListener("pointerup", release);
    root.addEventListener("pointerleave", release);
    root.addEventListener("pointercancel", () => {
      viaPointer = false;
      release();
    });
    root.addEventListener("keydown", () => {
      viaPointer = false;
    });
    root.addEventListener("click", (e) => {
      if (root.disabled) return;
      const pointer = viaPointer && e.detail !== 0;
      viaPointer = false;
      press(pointer);
    });

    drawPlain();
    updateSr();
    return {
      el: root,
      enable() {
        root.disabled = false;
      },
      state() {
        return { liked, total };
      },
      // Controlled update without a run; also used to recover from failed votes.
      set(nextLiked, nextTotal) {
        cancelRun();
        liked = !!nextLiked;
        total = Math.max(0, Number(nextTotal) || 0);
        syncAria();
        updateSr();
        shown = { liked, total };
        applyShown();
      },
    };
  };

  window.hyperhackPulseHeart = create;
})();
