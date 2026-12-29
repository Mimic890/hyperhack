// React Bits SpecularButton ported to the site stack. Every `.specular-button` holds
// a small 2D canvas; one shared WebGL2 context paints the light rim into it, so a page
// with many buttons still has a single GL context. Buttons that have a border at rest
// keep their idle light and the rim follows the pointer nearby; borderless ones - the
// top bar, the footer, code copy - stay plain until hover or press (`proximity: 1`).
// Everything is drawn through the CSSOM/canvas API, never inline styles (CSP).
(() => {
  const PAD = 24;

  const VERTEX = `#version 300 es
in vec2 aPosition;
void main() {
  gl_Position = vec4(aPosition, 0.0, 1.0);
}`;

  const FRAGMENT = `#version 300 es
precision highp float;
uniform vec2 uCenter;
uniform vec2 uHalf;
uniform float uRadius;
uniform float uPx;
uniform float uSpot;
uniform vec2 uEntry;
uniform vec3 uLineColor;
uniform float uIntensity;
uniform vec2 uWindow;
uniform float uThickness;
uniform float uGlow;
out vec4 outColor;

float roundedBox(vec2 p, vec2 b, float r) {
  vec2 q = abs(p) - b + r;
  return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}

float loopPosition(vec2 p, vec2 b, float r) {
  vec2 inner = b - r;
  float arc = 1.5707963 * r;
  float quarter = inner.x + inner.y + arc;
  vec2 a = abs(p);
  vec2 q = a - inner;
  float s = q.x > 0.0 && q.y > 0.0
    ? inner.y + atan(q.y, q.x) * r
    : (q.x > q.y ? min(a.y, inner.y) : inner.y + arc + inner.x - min(a.x, inner.x));
  if (p.x < 0.0) s = p.y >= 0.0 ? 2.0 * quarter - s : 2.0 * quarter + s;
  else if (p.y < 0.0) s = 4.0 * quarter - s;
  return s / max(4.0 * quarter, 0.0001);
}

float lobe(float position, float center) {
  float gap = abs(fract(position - center + 0.5) - 0.5);
  return 1.0 - smoothstep(uWindow.x, uWindow.x + uWindow.y, gap);
}

void main() {
  vec2 p = gl_FragCoord.xy - uCenter;
  float d = roundedBox(p, uHalf, uRadius);
  float position = loopPosition(p, uHalf, uRadius);
  float key = lobe(position, uSpot);
  float back = lobe(position, uSpot + 0.5);
  float streak = key + back * 0.45;
  float width = max(uThickness * uPx * mix(1.0, max(key, back), 0.6), 0.35);
  float band = smoothstep(-width - 0.6, -width + 0.6, d) * (1.0 - smoothstep(-0.6, 0.6, d));
  float inside = 1.0 - smoothstep(-0.6, 0.6, d);
  vec2 pool = (p - uEntry) / (uHalf.y * vec2(1.6, 1.1));
  float glow = streak * 0.2 * exp(-abs(d + width * 0.5) / (5.0 * uPx)) + inside * 0.08 * exp(-dot(pool, pool));
  float light = clamp((band * streak + glow * uGlow) * uIntensity, 0.0, 1.0);
  outColor = vec4(uLineColor, 1.0) * light;
}`;

  const UNIFORMS = [
    "uCenter",
    "uHalf",
    "uRadius",
    "uPx",
    "uSpot",
    "uEntry",
    "uLineColor",
    "uIntensity",
    "uWindow",
    "uThickness",
    "uGlow"
  ];

  const clamp = (value, min, max) => Math.min(max, Math.max(min, value));
  const wrap = (value) => value - Math.floor(value);

  const loopPosition = (x, y, halfX, halfY, r) => {
    const innerX = halfX - r;
    const innerY = halfY - r;
    const arc = (Math.PI / 2) * r;
    const quarter = innerX + innerY + arc;
    const ax = Math.abs(x);
    const ay = Math.abs(y);
    const qx = ax - innerX;
    const qy = ay - innerY;
    let s;
    if (qx > 0 && qy > 0) s = innerY + Math.atan2(qy, qx) * r;
    else if (qx > qy) s = Math.min(ay, innerY);
    else s = innerY + arc + innerX - Math.min(ax, innerX);
    if (x < 0) s = y >= 0 ? 2 * quarter - s : 2 * quarter + s;
    else if (y < 0) s = 4 * quarter - s;
    return wrap(s / Math.max(4 * quarter, 0.0001));
  };

  const rimPoint = (position, halfX, halfY, r) => {
    const innerX = halfX - r;
    const innerY = halfY - r;
    const arc = (Math.PI / 2) * r;
    const quarter = innerX + innerY + arc;
    let s = wrap(position) * 4 * quarter;
    let signX = 1;
    let signY = 1;
    if (s > 3 * quarter) {
      s = 4 * quarter - s;
      signY = -1;
    } else if (s > 2 * quarter) {
      s -= 2 * quarter;
      signX = -1;
      signY = -1;
    } else if (s > quarter) {
      s = 2 * quarter - s;
      signX = -1;
    }
    let x = innerX - (s - innerY - arc);
    let y = halfY;
    if (s <= innerY) {
      x = halfX;
      y = s;
    } else if (s <= innerY + arc) {
      const angle = (s - innerY) / Math.max(r, 0.0001);
      x = innerX + Math.cos(angle) * r;
      y = innerY + Math.sin(angle) * r;
    }
    return [x * signX, y * signY];
  };

  const compile = (gl, type, source) => {
    const shader = gl.createShader(type);
    if (!shader) return null;
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    if (gl.getShaderParameter(shader, gl.COMPILE_STATUS)) return shader;
    gl.deleteShader(shader);
    return null;
  };

  const link = (gl) => {
    const vertex = compile(gl, gl.VERTEX_SHADER, VERTEX);
    const fragment = compile(gl, gl.FRAGMENT_SHADER, FRAGMENT);
    const program = gl.createProgram();
    if (!vertex || !fragment || !program) return null;
    gl.attachShader(program, vertex);
    gl.attachShader(program, fragment);
    gl.bindAttribLocation(program, 0, "aPosition");
    gl.linkProgram(program);
    gl.deleteShader(vertex);
    gl.deleteShader(fragment);
    if (gl.getProgramParameter(program, gl.LINK_STATUS)) return program;
    gl.deleteProgram(program);
    return null;
  };

  const elements = [...document.querySelectorAll(".specular-button")];
  if (!elements.length) return;

  let glCanvas = null;
  let gl = null;
  let glFailed = false;
  let program = null;
  let uniforms = null;
  let vao = null;

  const ensureGL = () => {
    if (gl) return true;
    if (glFailed) return false;
    glCanvas = document.createElement("canvas");
    const ctx = glCanvas.getContext("webgl2", {
      alpha: true,
      premultipliedAlpha: true,
      antialias: false,
      depth: false,
      stencil: false
    });
    const prog = ctx ? link(ctx) : null;
    if (!ctx || !prog) {
      glFailed = true;
      return false;
    }
    const buffer = ctx.createBuffer();
    const state = ctx.createVertexArray();
    ctx.bindVertexArray(state);
    ctx.bindBuffer(ctx.ARRAY_BUFFER, buffer);
    ctx.bufferData(ctx.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), ctx.STATIC_DRAW);
    ctx.enableVertexAttribArray(0);
    ctx.vertexAttribPointer(0, 2, ctx.FLOAT, false, 0, 0);
    ctx.bindVertexArray(null);
    const locs = {};
    for (const name of UNIFORMS) locs[name] = ctx.getUniformLocation(prog, name);
    gl = ctx;
    program = prog;
    vao = state;
    uniforms = locs;
    return true;
  };

  // Colors come from the site tokens; the probe canvas parses them into the vec3s.
  const probe = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  const colorCache = new Map();
  const toRgb = (value) => {
    if (colorCache.has(value)) return colorCache.get(value);
    let rgb = [1, 1, 1];
    if (probe) {
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = "#000000";
      probe.fillStyle = value;
      probe.fillRect(0, 0, 1, 1);
      const [r, g, b] = probe.getImageData(0, 0, 1, 1).data;
      rgb = [r / 255, g / 255, b / 255];
    }
    colorCache.set(value, rgb);
    return rgb;
  };
  const readLine = () => {
    const v = getComputedStyle(document.documentElement).getPropertyValue("--uv").trim();
    return toRgb(v || "#1D4ED8");
  };
  let lineColor = readLine();

  const pointer = { x: 0, y: 0, known: false };
  let touchStart = null;
  const instances = [];
  let raf = 0;
  // Touch has no hover: a shorter fade and a smaller backing store keep taps snappy.
  const touch = matchMedia("(hover: none)").matches || matchMedia("(pointer: coarse)").matches;
  const maxRatio = touch ? 1.5 : 3;

  const cornerRadius = (inst) => Math.min(inst.radius, inst.view.width / 2, inst.view.height / 2);

  const restSpot = (inst) => {
    const r = cornerRadius(inst);
    const inset = r * (1 - Math.SQRT1_2);
    return loopPosition(inset - inst.view.width / 2, inst.view.height / 2 - inset, inst.view.width / 2, inst.view.height / 2, r);
  };

  const aim = (inst) => {
    const cfg = inst.cfg;
    if (!cfg.followMouse || inst.el.disabled || !pointer.known) return null;
    const rect = inst.el.getBoundingClientRect();
    const scale = rect.width / inst.view.width || 1;
    const halfX = inst.view.width / 2;
    const halfY = inst.view.height / 2;
    const x = (pointer.x - rect.left - rect.width / 2) / scale;
    const y = (rect.top + rect.height / 2 - pointer.y) / scale;
    const r = cornerRadius(inst);
    // Distance to the rounded shape, not its bounding box: a pill's corners are
    // outside the button, so a pointer passing near an end must not light it.
    const qx = Math.abs(x) - (halfX - r);
    const qy = Math.abs(y) - (halfY - r);
    const distance = Math.max(0, Math.hypot(Math.max(qx, 0), Math.max(qy, 0)) + Math.min(Math.max(qx, qy), 0) - r);
    const t = clamp(1 - distance / cfg.proximity, 0, 1);
    const near = t * t * (3 - 2 * t);
    const nearest = loopPosition(x, y, halfX, halfY, r);
    if (distance > 0) return { spot: nearest, near };
    const depth = clamp(Math.min(halfX - Math.abs(x), halfY - Math.abs(y)) / (halfY * 0.8), 0, 1);
    const sway = restSpot(inst) - (x / halfX) * 0.06 - (y / halfY) * 0.02;
    const offset = sway - nearest - Math.round(sway - nearest);
    return { spot: wrap(nearest + offset * depth * depth * (3 - 2 * depth)), near };
  };

  const draw = (inst) => {
    if (!ensureGL()) return;
    const { width, height, ratio } = inst.view;
    const canvas = inst.canvas;
    const W = canvas.width;
    const H = canvas.height;
    if (glCanvas.width < W) glCanvas.width = W;
    if (glCanvas.height < H) glCanvas.height = H;
    gl.viewport(0, 0, W, H);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    gl.useProgram(program);
    const scaleX = W / (width + PAD * 2);
    const scaleY = H / (height + PAD * 2);
    gl.uniform2f(uniforms.uCenter, (PAD + width / 2) * scaleX, (PAD + height / 2) * scaleY);
    gl.uniform2f(uniforms.uHalf, (width / 2) * scaleX, (height / 2) * scaleY);
    const r = Math.min(inst.radius, width / 2, height / 2);
    gl.uniform1f(uniforms.uRadius, r * scaleX);
    gl.uniform1f(uniforms.uPx, ratio);
    const state = inst.state;
    const cfg = inst.cfg;
    const [rimX, rimY] = rimPoint(state.spot, width / 2, height / 2, r);
    const pull = 1 - Math.min(0.35 * (height / 2), Math.hypot(rimX, rimY)) / Math.max(Math.hypot(rimX, rimY), 0.0001);
    gl.uniform1f(uniforms.uSpot, state.spot);
    gl.uniform2f(uniforms.uEntry, rimX * pull * scaleX, rimY * pull * scaleY);
    gl.uniform3fv(uniforms.uLineColor, lineColor);
    gl.uniform1f(uniforms.uIntensity, cfg.intensity * (state.level + state.press * 0.8));
    gl.uniform2f(uniforms.uWindow, cfg.shineSize / 360 + state.press * 0.06, cfg.shineFade / 360 + 0.0001);
    gl.uniform1f(uniforms.uThickness, cfg.thickness);
    gl.uniform1f(uniforms.uGlow, cfg.glow);
    gl.bindVertexArray(vao);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    gl.bindVertexArray(null);
    const ctx = inst.ctx;
    // The viewport sits in the bottom-left corner of the shared buffer; copy it over.
    ctx.globalCompositeOperation = "copy";
    ctx.drawImage(glCanvas, 0, glCanvas.height - H, W, H, 0, 0, W, H);
  };

  const measure = (inst, entry) => {
    const box = entry?.borderBoxSize?.[0];
    const width = Math.max(1, box ? box.inlineSize : inst.el.offsetWidth) + inst.bleed * 2;
    const height = Math.max(1, box ? box.blockSize : inst.el.offsetHeight);
    const ratio = Math.min(window.devicePixelRatio || 1, maxRatio);
    if (inst.measured && width === inst.view.width && height === inst.view.height && ratio === inst.view.ratio) return;
    inst.measured = true;
    inst.view.width = width;
    inst.view.height = height;
    inst.view.ratio = ratio;
    inst.radius = parseFloat(getComputedStyle(inst.el).borderTopLeftRadius) || 12;
    inst.canvas.width = Math.max(1, Math.round((width + PAD * 2) * ratio));
    inst.canvas.height = Math.max(1, Math.round((height + PAD * 2) * ratio));
    inst.dirty = true;
    wake();
  };

  const tick = (now) => {
    raf = 0;
    if (glFailed) return;
    let again = false;
    for (const inst of instances) {
      if (!inst.visible) {
        inst.last = 0;
        continue;
      }
      const cfg = inst.cfg;
      const state = inst.state;
      const dt = inst.last ? Math.min(0.05, (now - inst.last) / 1000) : 1 / 60;
      inst.last = now;
      const target = aim(inst);
      const steering = !!target && target.near > 0;
      if (!state.ready) {
        state.spot = restSpot(inst);
        state.level = cfg.idle;
        state.ready = true;
      }
      let diff = (steering ? target.spot : restSpot(inst)) - state.spot;
      diff -= Math.round(diff);
      state.spot = wrap(state.spot + diff * (1 - Math.exp(-dt * 8)));
      const level = cfg.idle + (1 - cfg.idle) * (target ? target.near : 0);
      // The light belongs to hover and press only; after the pointer leaves (or a
      // finger lifts) it eases out over about half a second on every device.
      state.level += (level - state.level) * (1 - Math.exp(-dt * 10));
      state.press *= Math.exp(-dt * 4);
      const settling = Math.abs(diff) > 0.0002 || Math.abs(level - state.level) > 0.001 || state.press > 0.002;
      if (settling || inst.dirty) {
        draw(inst);
        inst.dirty = false;
      }
      if (settling) again = true;
      else {
        inst.last = 0;
      }
    }
    if (again) raf = requestAnimationFrame(tick);
  };

  const wake = () => {
    if (raf || glFailed) return;
    raf = requestAnimationFrame(tick);
  };

  // Every control lights only while the pointer is on it or it is pressed;
  // resting borders stay CSS and no longer add an idle light or a proximity glow.
  for (const el of elements) {
    const canvas = el.querySelector(".specular-button__light");
    if (!canvas) continue;
    const ctx = canvas.getContext("2d");
    if (!ctx) continue;
    // Rows draw 12px wider on each side, matching the hover plate of .row::before.
    const bleed = el.matches?.(".row") ? 12 : 0;
    const inst = {
      el,
      canvas,
      ctx,
      bleed,
      view: { width: 1, height: 1, ratio: 1 },
      radius: 12,
      state: { spot: 0, level: 0, press: 0, ready: false },
      last: 0,
      visible: true,
      dirty: true,
      measured: false,
      cfg: {
        followMouse: true,
        intensity: 1,
        idle: 0,
        proximity: 1,
        shineSize: 10,
        shineFade: 34,
        thickness: 1.2,
        glow: 1
      }
    };
    instances.push(inst);
    el.addEventListener("pointerdown", (event) => {
      // Rows and search cards are containers, not controls: on touch, dragging a
      // finger across them to scroll must not flash the whole block's light.
      if (event.pointerType !== "mouse" && el.matches?.(".row, .card")) return;
      pointer.x = event.clientX;
      pointer.y = event.clientY;
      pointer.known = true;
      if (event.pointerType !== "mouse") touchStart = { x: event.clientX, y: event.clientY };
      if (!el.disabled) inst.state.press = 1;
      wake();
    });
  }

  window.addEventListener("pointermove", (event) => {
    if (event.pointerType === "touch") {
      // A drag is a scroll, not a press: drop the light as soon as the finger moves.
      if (touchStart && Math.hypot(event.clientX - touchStart.x, event.clientY - touchStart.y) > 8) {
        touchStart = null;
        clearPointer(event);
      }
      return;
    }
    pointer.x = event.clientX;
    pointer.y = event.clientY;
    pointer.known = true;
    wake();
  }, { passive: true });
  const clearPointer = (event) => {
    if (event.pointerType === "mouse") return;
    touchStart = null;
    pointer.known = false;
    // A lifted finger should not leave the light fading for a second. Only the
    // button that was actually lit fades; marking every control dirty would
    // redraw the whole page's canvases on each tap.
    let lit = false;
    for (const inst of instances) {
      const active = inst.state.press > 0.002 || inst.state.level > 0.001;
      inst.state.press = 0;
      if (!active) continue;
      inst.dirty = true;
      lit = true;
    }
    if (lit) wake();
  };
  window.addEventListener("pointerup", clearPointer, { passive: true });
  window.addEventListener("pointercancel", clearPointer, { passive: true });
  document.documentElement.addEventListener("pointerleave", () => {
    pointer.known = false;
    wake();
  });

  const byElement = new Map(instances.map((inst) => [inst.el, inst]));
  const resizeObserver = new ResizeObserver((entries) => {
    for (const entry of entries) {
      const inst = byElement.get(entry.target);
      if (inst) measure(inst, entry);
    }
  });
  const intersection = new IntersectionObserver((entries) => {
    let shown = false;
    for (const entry of entries) {
      const inst = byElement.get(entry.target);
      if (!inst) continue;
      inst.visible = entry.isIntersecting;
      if (inst.visible) {
        inst.last = 0;
        inst.dirty = true;
        shown = true;
      }
    }
    if (shown) wake();
  });
  for (const inst of instances) {
    resizeObserver.observe(inst.el);
    intersection.observe(inst.el);
    measure(inst);
  }

  new MutationObserver(() => {
    lineColor = readLine();
    for (const inst of instances) inst.dirty = true;
    wake();
  }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-accent"] });

  // While the site color walks the palette theme.js rewrites the tokens every frame.
  // The rim follows them; on touch the canvases repaint once at the end.
  document.addEventListener("accentmix", (event) => {
    lineColor = readLine();
    const done = !!(event.detail && event.detail.done);
    if (touch && !done) return;
    for (const inst of instances) inst.dirty = true;
    wake();
  });

  if (document.fonts?.ready) {
    document.fonts.ready.then(() => {
      for (const inst of instances) measure(inst);
    });
  }
})();
