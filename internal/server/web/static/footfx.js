/* Footer backlight: a smooth glow with an ASCII gradient over it, drawn once (no animation).
   Colors come from the --fx-1..3 tokens, so the theme picks the palette. */
(() => {
  const canvas = document.querySelector('.foot-fx');
  const ctx = canvas && canvas.getContext('2d');
  if (!ctx) return;

  const GLYPHS = ' =+xX0S8#@'; // dimmest to brightest, as in the GradientASCII component
  const TOKENS = ['--fx-1', '--fx-2', '--fx-3'];

  const hex = value => {
    const m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(value.trim());
    if (!m) return null;
    let h = m[1];
    if (h.length === 3) h = h[0] + h[0] + h[1] + h[1] + h[2] + h[2];
    return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16)];
  };

  const palette = () => {
    const css = getComputedStyle(document.documentElement);
    return TOKENS.map(name => hex(css.getPropertyValue(name)) || [255, 93, 0]);
  };

  // Fixed scatter per cell: the same field on every draw, so resizing never reshuffles it.
  const hash = (col, row) => {
    let n = Math.imul(col + 1, 374761393) + Math.imul(row + 1, 668265263) | 0;
    n = Math.imul(n ^ (n >>> 13), 1274126177);
    return ((n ^ (n >>> 16)) >>> 0) / 4294967296;
  };

  const mix = (a, b, f) => [
    Math.round(a[0] + (b[0] - a[0]) * f),
    Math.round(a[1] + (b[1] - a[1]) * f),
    Math.round(a[2] + (b[2] - a[2]) * f),
  ];
  const rgba = (c, a) => `rgba(${c[0]},${c[1]},${c[2]},${a.toFixed(3)})`;

  const draw = () => {
    const w = canvas.clientWidth, h = canvas.clientHeight;
    if (!w || !h) return;
    // 1x on purpose: whole pixels stay chunky on retina screens and phones paint less.
    canvas.width = w;
    canvas.height = h;
    const [c0, c1, c2] = palette();
    const ramp = t => (t < 0.5 ? mix(c0, c1, t * 2) : mix(c1, c2, (t - 0.5) * 2));
    // On a dark theme the hottest glyphs go pure white so they stay readable over the core.
    const white = (c2[0] + c2[1] + c2[2]) / 3 > 150 ? [255, 255, 255] : c2;
    const glyph = t => (t > 0.65 ? mix(ramp(t), white, (t - 0.65) / 0.35) : ramp(t));

    // An ellipse of light rising from the bottom centre: beside the footer links on
    // wide screens, below them on a phone.
    const narrow = w < 640;
    const cx = w / 2;
    const cy = h * 0.86;
    const rx = narrow ? w * 0.56 : Math.min(w * 0.26, w / 2 - 220);
    const ry = h * (narrow ? 0.42 : 0.58);

    // The soft glow itself: one elliptical radial gradient, solid out to the hot core,
    // only the outer rim fading into the page (as in the GradientASCII rise shape).
    ctx.save();
    ctx.translate(cx, cy);
    ctx.scale(1, ry / rx);
    const glow = ctx.createRadialGradient(0, 0, 0, 0, 0, rx);
    glow.addColorStop(0, rgba(c2, 1));
    glow.addColorStop(0.12, rgba(c2, 1));
    glow.addColorStop(0.36, rgba(c1, 1));
    glow.addColorStop(0.64, rgba(c0, 1));
    glow.addColorStop(0.82, rgba(c0, 0.55));
    glow.addColorStop(0.94, rgba(c0, 0.18));
    glow.addColorStop(1, rgba(c0, 0));
    ctx.fillStyle = glow;
    ctx.fillRect(-rx, -rx, rx * 2, rx * 2);
    ctx.restore();

    // Characters on top: the same field, turned into glyphs and the colour ramp.
    const cellH = w < 480 ? 12 : 15;
    ctx.font = `700 ${Math.round(cellH * 0.95)}px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    const cellW = Math.max(1, ctx.measureText('M').width);
    // Whole cells only, aligned to the bottom: no glyph is cut by the canvas edge.
    const cols = Math.max(1, Math.floor(w / cellW)), rows = Math.max(1, Math.floor(h / cellH));
    const ox = (w - cols * cellW) / 2, oy = h - rows * cellH;
    for (let row = 0; row < rows; row++) {
      const y = oy + row * cellH + cellH / 2;
      const ny = (y - cy) / ry;
      for (let col = 0; col < cols; col++) {
        const x = ox + col * cellW + cellW / 2;
        const d = Math.hypot((x - cx) / rx, ny);
        const t = Math.min(1, Math.max(0, 1 - d) * 1.3);
        if (t <= 0.03) continue;
        if (hash(col, row) > 0.3 + 0.68 * t) continue;
        ctx.fillStyle = rgba(glyph(t), Math.min(1, 0.45 + 0.65 * t));
        ctx.fillText(GLYPHS[Math.floor(t * (GLYPHS.length - 1) + 0.5)], x, y);
      }
    }
    canvas.classList.add('on');
  };

  let queued = 0;
  const redraw = () => {
    if (queued) cancelAnimationFrame(queued);
    queued = requestAnimationFrame(() => { queued = 0; draw(); });
  };

  new ResizeObserver(redraw).observe(canvas);
  // theme.js flips data-theme in place; drawing right in the observer lets the theme
  // view transition snapshot the new colors instead of the previous ones.
  new MutationObserver(draw).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
  matchMedia('(prefers-color-scheme: dark)').addEventListener('change', redraw);
  draw();
})();
