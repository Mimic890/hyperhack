/* Footer backlight: a gradient made of character cells, drawn once (no animation).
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

  // Fixed scatter per cell: same field on every draw, so resizing never reshuffles it.
  const hash = (col, row) => {
    let n = Math.imul(col + 1, 374761393) + Math.imul(row + 1, 668265263) | 0;
    n = Math.imul(n ^ (n >>> 13), 1274126177);
    return ((n ^ (n >>> 16)) >>> 0) / 4294967296;
  };

  const draw = () => {
    const w = canvas.clientWidth, h = canvas.clientHeight;
    if (!w || !h) return;
    // 1x on purpose: whole pixels stay chunky on retina screens and phones paint less.
    canvas.width = w;
    canvas.height = h;
    const cellH = w < 480 ? 12 : 15;
    ctx.font = `700 ${Math.round(cellH * 0.92)}px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    const cellW = Math.max(1, ctx.measureText('M').width);
    // Whole cells only, aligned to the bottom: no glyph is cut by the canvas edge.
    const cols = Math.max(1, Math.floor(w / cellW)), rows = Math.max(1, Math.floor(h / cellH));
    const ox = (w - cols * cellW) / 2, oy = h - rows * cellH;
    const aspect = w / h;
    // A dome of light: beside the footer links on wide screens, below them on a phone.
    const narrow = w < 640;
    // Wide screens keep a 220px gutter on each side, where the footer links sit.
    const rxPx = narrow ? 0.5 * w : Math.min(0.31 * w, w / 2 - 220);
    const rx = Math.max(rxPx, 60) / h;
    const ry = narrow ? 0.35 : 0.62, cy = narrow ? -0.35 : -0.1;
    const colors = palette();
    for (let row = 0; row < rows; row++) {
      const x0y = oy + row * cellH;
      const yUp = 0.5 - (x0y + cellH / 2) / h;
      const dy = (yUp - cy) / ry;
      // Fade out at the bottom edge of the page and at the sides.
      const vfade = Math.min(1, (0.5 - yUp) / 0.14);
      for (let col = 0; col < cols; col++) {
        const x0 = ox + col * cellW;
        const nx = (x0 + cellW / 2) / w * 2 - 1;
        const dx = ((x0 + cellW / 2) / w - 0.5) * aspect / rx;
        const fade = Math.min(1, (1 - Math.abs(nx)) / 0.18);
        const t = Math.min(1, Math.pow(Math.max(0, 1 - Math.hypot(dx, dy)), 1.05) * 1.35) * fade * vfade;
        if (t <= 0.02) continue;
        const tone = Math.min(1, Math.pow(t, 0.75));
        const span = Math.min(1, Math.max(0, (t - 0.25) / 0.75)) * (colors.length - 1);
        const i = Math.min(colors.length - 2, Math.floor(span)), f = span - i;
        const a = colors[i], b = colors[i + 1];
        const r = Math.round(a[0] + (b[0] - a[0]) * f);
        const g = Math.round(a[1] + (b[1] - a[1]) * f);
        const bl = Math.round(a[2] + (b[2] - a[2]) * f);
        const edge = Math.min(1, t / 0.34);
        const alpha = edge * edge * (3 - 2 * edge);
        // The soft wash is built from cell-sized blocks, which is where the pixel look comes from.
        ctx.fillStyle = `rgba(${r},${g},${bl},${(alpha * 0.12).toFixed(3)})`;
        ctx.fillRect(x0, x0y, cellW + 0.5, cellH + 0.5);
        if (hash(col, row) < 0.55 * (0.55 + 0.45 * (0.3 + tone * 1.1))) {
          ctx.fillStyle = `rgba(${r},${g},${bl},${(alpha * 0.85).toFixed(3)})`;
          ctx.fillText(GLYPHS[Math.floor(tone * (GLYPHS.length - 1) + 0.5)], x0 + cellW / 2, x0y + cellH / 2 + 0.5);
        }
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
