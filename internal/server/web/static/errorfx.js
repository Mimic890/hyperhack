// The error page number: a 2D canvas port of the React Bits FuzzyText component,
// with the props from its example (click burst, glitch bursts, colour split, intro).
(() => {
  const canvas = document.querySelector(".error-code");
  const ctx = canvas?.getContext("2d");
  if (!canvas || !ctx) return;

  const INTRO_PEAK = 2;
  const BURST_ATTACK = 70;
  const BURST_DECAY = 240;

  const text = canvas.textContent.trim();
  const fuzzRange = 30;
  const sliceSize = 6;
  const baseIntensity = 0.05;
  const hoverIntensity = 0.7;
  const colorSplit = 0.7;
  const transitionDuration = 25;
  const fps = 60;
  const glitchInterval = 2000;
  const glitchDuration = 240;
  const introDuration = 1100;
  const fontWeight = 900;

  const source = document.createElement("canvas");
  const sourceCtx = source.getContext("2d");
  const channels = [0, 1, 2].map(() => {
    const layer = document.createElement("canvas");
    return { canvas: layer, ctx: layer.getContext("2d") };
  });
  if (!text || !sourceCtx || channels.some((channel) => !channel.ctx)) return;

  let colorProbe = null;
  const toRgb = (value) => {
    if (!colorProbe) {
      const probe = document.createElement("canvas");
      probe.width = 1;
      probe.height = 1;
      colorProbe = probe.getContext("2d", { willReadFrequently: true });
    }
    if (!colorProbe) return [255, 255, 255];
    colorProbe.clearRect(0, 0, 1, 1);
    colorProbe.fillStyle = "#000";
    colorProbe.fillStyle = value;
    colorProbe.fillRect(0, 0, 1, 1);
    const [r, g, b] = colorProbe.getImageData(0, 0, 1, 1).data;
    return [r, g, b];
  };
  const channelColor = (rgb, channel, additive) =>
    `rgb(${rgb.map((value, index) => (index === channel ? value : additive ? 0 : 255)).join(",")})`;

  // The horizontal fuzz shifts strips left and right; the split copies need a little
  // room beside the text, and the inset keeps the glyph edges inside the source canvas.
  const splitPad = Math.ceil(fuzzRange * 0.5) + 4;
  const padX = fuzzRange + 20 + splitPad;
  const inset = 5;

  const intro = { start: 0, done: false };
  let frame = 0;
  let resizeFrame = 0;
  let lastFrame = 0;
  let lastInkCheck = 0;
  let burstAt = 0;
  let glitch = false;
  let glitchOn = 0;
  let glitchOff = 0;
  let built = false;
  let eased = baseIntensity;
  let intensity = eased;
  let coarse = 1;
  let drawn = -1;
  let ink = "";
  let blend = "multiply";
  let dpr = 1;
  let fontPx = 16;
  let rows = new Int32Array(1);
  let box = { left: 0, ascent: 0, width: 0, height: 0, cssWidth: 0, cssHeight: 0 };

  const family = () => getComputedStyle(canvas).fontFamily || "sans-serif";
  const font = () => `${fontWeight} ${fontPx}px ${family()}`;
  const resolveInk = () => getComputedStyle(canvas).color || "#000";
  const pixelRatio = () => Math.min(window.devicePixelRatio || 1, 2);
  const measureFontSize = () => {
    const size = parseFloat(getComputedStyle(canvas).fontSize);
    return Number.isFinite(size) && size > 0 ? size : 16;
  };

  const paintText = (target, targetCtx, color) => {
    target.width = source.width;
    target.height = source.height;
    targetCtx.setTransform(1, 0, 0, 1, 0, 0);
    targetCtx.clearRect(0, 0, target.width, target.height);
    targetCtx.setTransform(dpr, 0, 0, dpr, 0, 0);
    targetCtx.font = font();
    targetCtx.textBaseline = "alphabetic";
    targetCtx.fillStyle = color;
    targetCtx.fillText(text, inset + box.left, box.ascent);
  };

  const paintSource = () => {
    paintText(source, sourceCtx, ink);
    const rgb = toRgb(ink);
    const light = (0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2]) / 255 >= 0.5;
    blend = light ? "lighter" : "multiply";
    channels.forEach((channel, index) => paintText(channel.canvas, channel.ctx, channelColor(rgb, index, light)));
  };

  const fuzz = (image, shift, jitter, step, amp) => {
    const sw = image.width;
    const sh = image.height;
    const ox = Math.round(padX * dpr);
    const wobble = () => (jitter ? Math.round((Math.random() - 0.5) * jitter) : 0);
    if (amp < 0.5) {
      ctx.drawImage(image, ox + shift, 0);
      return;
    }
    for (let y = 0, index = 0; y < sh; y += step, index++) {
      const h = Math.min(step, sh - y);
      ctx.drawImage(image, 0, y, sw, h, ox + rows[index] + wobble() + shift, y, sw, h);
    }
  };

  const draw = () => {
    const step = Math.max(1, Math.round(sliceSize * coarse * dpr));
    const amp = intensity * fuzzRange * dpr;
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.globalCompositeOperation = "source-over";
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    drawn = intensity;
    if (amp >= 0.5) {
      for (let index = 0; index * step < source.height; index++) {
        rows[index] = Math.round((Math.random() - 0.5) * amp);
      }
    }
    const split = Math.round(colorSplit * (2 + intensity * fuzzRange * 0.18) * dpr);
    if (split < 1) {
      fuzz(source, 0, 0, step, amp);
      return;
    }
    const jitter = colorSplit * amp * 0.2;
    ctx.globalCompositeOperation = blend;
    fuzz(channels[0].canvas, -split, jitter, step, amp);
    fuzz(channels[1].canvas, 0, 0, step, amp);
    fuzz(channels[2].canvas, split, jitter, step, amp);
    ctx.globalCompositeOperation = "source-over";
  };

  const build = () => {
    dpr = pixelRatio();
    fontPx = measureFontSize();
    sourceCtx.setTransform(1, 0, 0, 1, 0, 0);
    sourceCtx.font = font();
    const metrics = sourceCtx.measureText(text);
    const left = metrics.actualBoundingBoxLeft ?? 0;
    const ascent = metrics.actualBoundingBoxAscent ?? fontPx;
    const descent = metrics.actualBoundingBoxDescent ?? fontPx * 0.2;
    const textWidth = Math.max(1, Math.ceil(left + (metrics.actualBoundingBoxRight ?? metrics.width)));
    const textHeight = Math.max(1, Math.ceil(ascent + descent));
    box = {
      left,
      ascent,
      width: textWidth,
      height: textHeight,
      cssWidth: textWidth + inset * 2 + padX * 2,
      cssHeight: textHeight,
    };
    source.width = Math.ceil((textWidth + inset * 2) * dpr);
    source.height = Math.ceil(textHeight * dpr);
    canvas.width = Math.ceil(box.cssWidth * dpr);
    canvas.height = Math.ceil(box.cssHeight * dpr);
    rows = new Int32Array(source.height + 1);
    canvas.style.width = `${box.cssWidth}px`;
    canvas.style.height = `${box.cssHeight}px`;
    if (!intro.start) canvas.style.opacity = "0";
    ink = resolveInk();
    paintSource();
    built = true;
    draw();
  };

  const tick = (now) => {
    frame = requestAnimationFrame(tick);
    const interval = 1000 / fps;
    if (now - lastFrame < interval - 1) return;
    lastFrame = Math.max(lastFrame + interval, now - interval);
    if (now - lastInkCheck > 250) {
      lastInkCheck = now;
      const next = resolveInk();
      if (next !== ink) {
        ink = next;
        paintSource();
        drawn = -1;
      }
    }
    const goal = glitch ? 1 : baseIntensity;
    eased += (goal - eased) * (1 - Math.pow(0.05, 1 / transitionDuration));
    if (Math.abs(goal - eased) < 0.002) eased = goal;
    let level = eased;
    let energy = 0;
    if (burstAt) {
      const age = now - burstAt;
      const envelope =
        age < BURST_ATTACK ? 1 - Math.pow(1 - age / BURST_ATTACK, 2) : Math.exp(-(age - BURST_ATTACK) / BURST_DECAY);
      if (age >= BURST_ATTACK && envelope < 0.004) {
        burstAt = 0;
      } else {
        const peak = Math.min(2, 0.6 + hoverIntensity * 1.4);
        level += (Math.max(peak, level) - level) * envelope;
        energy = envelope;
      }
    }
    if (!intro.done) {
      if (!intro.start) intro.start = now;
      const progress = Math.min(1, (now - intro.start) / introDuration);
      const envelope = Math.pow(1 - progress, 2.5);
      level += (INTRO_PEAK - level) * envelope;
      energy = Math.max(energy, envelope);
      canvas.style.opacity = progress < 0.3 ? (1 - Math.pow(1 - progress / 0.3, 2)).toFixed(3) : "";
      if (progress >= 1) intro.done = true;
    }
    intensity = level;
    coarse = 1 + 3 * energy * energy;
    if (intensity === 0 && drawn === 0) return;
    draw();
  };

  const scheduleGlitch = () => {
    glitchOn = setTimeout(() => {
      glitch = true;
      glitchOff = setTimeout(() => {
        glitch = false;
        scheduleGlitch();
      }, glitchDuration);
    }, glitchInterval);
  };

  canvas.addEventListener("click", () => {
    burstAt = performance.now();
  });

  window.addEventListener("resize", () => {
    cancelAnimationFrame(resizeFrame);
    resizeFrame = requestAnimationFrame(() => {
      if (built && (measureFontSize() !== fontPx || pixelRatio() !== dpr)) build();
    });
  });

  const start = async () => {
    canvas.classList.add("is-live");
    fontPx = measureFontSize();
    try {
      await document.fonts?.load(font());
    } catch {
      await document.fonts?.ready;
    }
    build();
    scheduleGlitch();
    frame = requestAnimationFrame(tick);
  };
  start();
})();
