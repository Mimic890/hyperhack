// Theme and site color switch without a reload. To dark the dark layer grows out of the
// picked row; to light the dark layer is pulled back into it. The system theme and the
// three site colors come from cookies; the select menu still posts to /prefs when the
// script does not run.
// Blocking in <head>: a page from the HTTP cache or a prerender carries the old theme,
// and the cookie is the reader's choice, so both attributes are fixed before the first frame.
(() => {
  const root = document.documentElement;
  const ACCENTS = ["orange", "blue", "purple"];

  const paint = (state) => {
    if (state === "light" || state === "dark") root.dataset.theme = state;
    else delete root.dataset.theme;
    const meta = document.querySelector('meta[name="color-scheme"]');
    if (meta) meta.setAttribute("content", state === "light" || state === "dark" ? state : "light dark");
  };

  const paintAccent = (value) => {
    if (value) root.dataset.accent = value;
    else delete root.dataset.accent;
  };

  const system = () => (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
  const effective = (state) => (state === "light" || state === "dark" ? state : system());
  const current = () => (root.dataset.theme === "light" || root.dataset.theme === "dark" ? root.dataset.theme : "system");

  const cookie = (name, value) => {
    const secure = location.protocol === "https:" ? "; Secure" : "";
    if (value) document.cookie = `${name}=${value}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
    else document.cookie = `${name}=; Path=/; Max-Age=0; SameSite=Lax${secure}`;
  };

  // "system" is the absence of the theme cookie: the page follows later system changes.
  const apply = (state) => {
    paint(state);
    cookie("theme", state === "light" || state === "dark" ? state : "");
  };
  const applyAccent = (value) => {
    paintAccent(value);
    cookie("accent", value);
  };

  // Site color walk: the current and the picked accent sit as two points on the color
  // wheel; the mix travels the straight chord between them in Oklab (linear light,
  // perceptual), so the page passes through the colors between instead of jumping.
  const ACCENT_DURATION = 600;
  const ACCENT_PROPS = ["--uv", "--ember", "--uv-soft"];
  let accentMix = 0;
  const rafFn = typeof requestAnimationFrame === "function" ? requestAnimationFrame.bind(globalThis) : null;
  const cafFn = typeof cancelAnimationFrame === "function" ? cancelAnimationFrame.bind(globalThis) : null;

  let probeCtx = null;
  let probeDone = false;
  const parseColor = (value) => {
    if (!probeDone) {
      probeDone = true;
      try {
        probeCtx = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
      } catch {
        probeCtx = null;
      }
    }
    if (!probeCtx) return [0, 0, 0, 1];
    probeCtx.clearRect(0, 0, 1, 1);
    probeCtx.fillStyle = "#000000";
    probeCtx.fillStyle = value;
    probeCtx.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = probeCtx.getImageData(0, 0, 1, 1).data;
    return [r / 255, g / 255, b / 255, a / 255];
  };
  const clamp01 = (v) => Math.min(1, Math.max(0, v));
  const toOklab = ([r, g, b]) => {
    const lin = (c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
    const R = lin(r), G = lin(g), B = lin(b);
    const l = Math.cbrt(0.4122214708 * R + 0.5363325363 * G + 0.0514459929 * B);
    const m = Math.cbrt(0.2119034982 * R + 0.6806995451 * G + 0.1073969566 * B);
    const s = Math.cbrt(0.0883024619 * R + 0.2817188376 * G + 0.6299787005 * B);
    return [
      0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
      1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
      0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s
    ];
  };
  const fromOklab = ([L, a, b]) => {
    const gam = (c) => (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);
    const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
    const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
    const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
    return [
      clamp01(gam(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s)),
      clamp01(gam(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s)),
      clamp01(gam(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s))
    ];
  };
  const mixColor = (from, to, t) => {
    const a = toOklab(from), b = toOklab(to);
    const rgb = fromOklab([a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t]);
    return [rgb[0], rgb[1], rgb[2], from[3] + (to[3] - from[3]) * t];
  };
  const cssColor = (c) => `rgba(${Math.round(c[0] * 255)}, ${Math.round(c[1] * 255)}, ${Math.round(c[2] * 255)}, ${Math.round(c[3] * 10000) / 10000})`;
  const readAccent = () => {
    const cs = getComputedStyle(root);
    return ACCENT_PROPS.map((name) => parseColor(cs.getPropertyValue(name).trim()));
  };
  const writeAccent = (cols) => {
    ACCENT_PROPS.forEach((name, i) => root.style.setProperty(name, cssColor(cols[i])));
  };
  const clearAccent = () => {
    ACCENT_PROPS.forEach((name) => root.style?.removeProperty?.(name));
    root.classList?.remove?.("accent-mixing");
  };
  const cancelAccentMix = () => {
    if (accentMix && cafFn) cafFn(accentMix);
    accentMix = 0;
  };
  const accentEvent = (done) => {
    if (typeof document.dispatchEvent !== "function" || typeof CustomEvent !== "function") return;
    document.dispatchEvent(new CustomEvent("accentmix", { detail: { done } }));
  };
  const mixAccent = (value) => {
    cancelAccentMix();
    if (!rafFn) {
      clearAccent();
      applyAccent(value);
      accentEvent(true);
      return;
    }
    const from = readAccent();
    clearAccent();
    paintAccent(value);
    const to = readAccent();
    if (from.every((c, i) => Math.abs(c[0] - to[i][0]) + Math.abs(c[1] - to[i][1]) + Math.abs(c[2] - to[i][2]) + Math.abs(c[3] - to[i][3]) < 0.002)) {
      cookie("accent", value);
      return;
    }
    writeAccent(from);
    root.classList?.add?.("accent-mixing");
    cookie("accent", value);
    const start = performance.now();
    const step = (now) => {
      const k = Math.min(1, Math.max(0, (now - start) / ACCENT_DURATION));
      const e = k * k * (3 - 2 * k);
      if (k < 1) {
        writeAccent(from.map((c, i) => mixColor(c, to[i], e)));
        accentEvent(false);
        accentMix = rafFn(step);
      } else {
        accentMix = 0;
        clearAccent();
        accentEvent(true);
      }
    };
    accentMix = rafFn(step);
  };

  // The cookie is the reader's choice; the HTML may have been built before it changed.
  const storedTheme = () => {
    const m = document.cookie.match(/(?:^|; )theme=(light|dark)/);
    return m ? m[1] : "";
  };
  const storedAccent = () => {
    const m = document.cookie.match(/(?:^|; )accent=(orange|blue|purple)/);
    return m ? m[1] : "";
  };

  const sync = () => {
    cancelAccentMix();
    clearAccent();
    const t = storedTheme() || "system";
    if (current() !== t) paint(t);
    const a = storedAccent();
    if ((root.dataset.accent || "") !== a) paintAccent(a);
  };

  // A page revealed from the prerender or the back-forward cache still has the old one.
  addEventListener("pagereveal", sync);

  const init = () => {
    // Browsers without pagereveal: fix the page as soon as the DOM is there.
    sync();
    addEventListener("pageshow", sync);

    // WebKit clips the View Transition snapshots on the main thread and caps it at 60Hz,
    // so Safari gets the transform disc below, which runs on the compositor at the
    // display's refresh rate. Chromium and Gecko keep the snapshots, on phones too: the
    // circle reveals the page, not a flat sheet of colour.
    const webkit = typeof navigator !== "undefined" &&
      /AppleWebKit/.test(navigator.userAgent) && !/Chrome|Chromium|Android/.test(navigator.userAgent);
    let wave = 0; // generation of the running theme wave; 0 when none

    // Click-point wave without View Transitions (and on WebKit): a disc of the new
    // theme colour grows out of the click point to dark, or the old colour shrinks back
    // into it to light. Only transform animates, so the compositor keeps the circle smooth.
    const disc = (state, x, y, r) => {
      const gen = ++wave;
      document.querySelectorAll?.(".theme-wave").forEach((old) => old.remove());
      const next = effective(state);
      const had = root.hasAttribute("data-theme");
      const was = root.dataset.theme;
      root.dataset.theme = next;
      const nextBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      if (had) root.dataset.theme = was;
      else delete root.dataset.theme;
      const oldBg = getComputedStyle(root).getPropertyValue("--bg").trim() || getComputedStyle(root).backgroundColor;
      const toDark = next === "dark";
      const base = Math.ceil(Math.hypot(innerWidth, innerHeight));
      const grow = (2 * r) / base;
      const el = document.createElement("div");
      el.className = "theme-wave";
      el.setAttribute("aria-hidden", "true");
      el.style.setProperty("--wave-bg", toDark ? nextBg : oldBg);
      el.style.left = x - base / 2 + "px";
      el.style.top = y - base / 2 + "px";
      el.style.width = base + "px";
      el.style.height = base + "px";
      el.style.transform = `scale(${toDark ? 0 : grow})`;
      document.body.append(el);
      const done = () => {
        el.remove();
      };
      if (typeof el.animate !== "function") {
        if (gen === wave) {
          apply(state);
          wave = 0;
        }
        done();
        return;
      }
      if (!toDark) apply(state); // the light page sits under the dark disc being scaled away
      const anim = el.animate(
        [{ transform: `scale(${toDark ? 0 : grow})` }, { transform: `scale(${toDark ? grow : 0})` }],
        { duration: 480, easing: "cubic-bezier(0.4, 0, 0.2, 1)" }
      );
      const flip = () => {
        if (gen === wave) {
          if (toDark) apply(state);
          wave = 0;
        }
        done();
      };
      anim.finished.then(flip, flip);
      // Never leave the disc behind if something cancels the animation.
      setTimeout(() => {
        if (el.isConnected) flip();
      }, 900);
    };

    const swap = (state, x, y) => {
      const after = effective(state);
      if (effective(current()) === after) {
        apply(state);
        return;
      }
      const r = Math.ceil(Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)));
      // The theme wave is the one motion that runs even when the system asks for less motion
      // (its CSS sits outside the reduced-motion query), so only WebKit and a missing API
      // take the disc.
      if (webkit || typeof document.startViewTransition !== "function") {
        disc(state, x, y, r);
        return;
      }
      const gen = ++wave;
      root.classList.remove("vt-theme", "vt-to-dark", "vt-to-light");
      root.style.setProperty("--vt-x", x + "px");
      root.style.setProperty("--vt-y", y + "px");
      root.style.setProperty("--vt-r", r + "px");
      root.classList.add("vt-theme", after === "dark" ? "vt-to-dark" : "vt-to-light");
      let vt;
      try {
        vt = document.startViewTransition(() => apply(state));
      } catch {
        apply(state);
        wave = 0;
        root.classList.remove("vt-theme", "vt-to-dark", "vt-to-light");
        return;
      }
      vt.ready?.catch?.(() => {});
      const done = () => {
        if (gen !== wave) return;
        wave = 0;
        root.classList.remove("vt-theme", "vt-to-dark", "vt-to-light");
        root.style.removeProperty("--vt-x");
        root.style.removeProperty("--vt-y");
        root.style.removeProperty("--vt-r");
      };
      vt.finished.then(done, done);
    };

    const form = document.querySelector("form.theme-prefs");
    if (!form) return;
    const select = form.querySelector(".glide-select");
    const trigger = form.querySelector(".glide-select__trigger");
    const menu = form.querySelector(".glide-select__menu");
    const list = form.querySelector(".glide-select__list");
    const pill = form.querySelector(".glide-select__pill");
    const options = [...form.querySelectorAll(".glide-select__option")];
    const swatches = [...form.querySelectorAll(".theme-swatch")];
    const spill = form.querySelector(".glide-select__spill");
    let step = 35; // row height + 1px gap; phones use the large size
    let active = null;
    let swActive = null;

    // The menu stays open while the theme wave runs: a document view transition puts
    // its overlay over the page, and the native light dismiss would take the next rapid
    // click on a theme row as an outside press and close the menu. Manual mode plus our
    // own dismissal keeps the menu up; a press on a row while the wave is running is
    // hit-tested through the overlay and still picks that row.
    menu?.setAttribute?.("popover", "manual");
    const closeMenu = () => {
      if (menu?.matches?.(":popover-open")) menu.hidePopover?.();
    };
    document.addEventListener("pointerdown", (e) => {
      if (!menu?.matches?.(":popover-open")) return;
      if (menu.contains(e.target) || trigger?.contains?.(e.target)) return;
      if (wave) {
        const hit = typeof document.elementFromPoint === "function"
          ? document.elementFromPoint(e.clientX, e.clientY)
          : e.target;
        const btn = hit?.closest?.("button[name]");
        if (btn && menu.contains(btn)) {
          e.preventDefault();
          e.stopPropagation();
          btn.dispatchEvent(new MouseEvent("click", {
            bubbles: true,
            cancelable: true,
            clientX: e.clientX,
            clientY: e.clientY,
            detail: 1
          }));
        }
        return; // the wave overlay is up; never dismiss the menu from underneath it
      }
      closeMenu();
    }, true);
    document.addEventListener("keydown", (e) => {
      if (e.key !== "Escape" || !menu?.matches?.(":popover-open")) return;
      e.preventDefault();
      closeMenu();
      trigger?.focus?.({ preventScroll: true });
    });

    const place = (i, animate) => {
      if (!pill) return;
      if (i === null) {
        pill.style.opacity = "0";
        if (list) delete list.dataset.live;
        return;
      }
      // The reference sets transition-duration: 0ms for the jump and lets the pill fade in.
      pill.style.transitionDuration = animate ? "" : "0ms, 150ms";
      pill.style.transform = `translateY(${i * step}px)`;
      pill.style.opacity = "1";
      if (list) list.dataset.live = "";
    };
    const setActive = (i, animate) => {
      if (i === active) return;
      active = i;
      place(i, animate);
    };
    const placeSwatch = (i, animate) => {
      const row = i === null || i < 0 ? null : swatches[i];
      const wrap = row?.parentElement || spill?.parentElement;
      if (!spill) return;
      if (!row) {
        spill.style.opacity = "0";
        if (wrap) delete wrap.dataset.live;
        return;
      }
      const swStep = (row.offsetHeight || 34) + 1;
      spill.style.transitionDuration = animate ? "" : "0ms, 150ms";
      spill.style.transform = `translateY(${i * swStep}px)`;
      spill.style.opacity = "1";
      if (wrap) wrap.dataset.live = "";
    };

    const markTheme = (value) => {
      options.forEach((o) => {
        const on = o.value === value;
        o.setAttribute("aria-selected", String(on));
        const check = o.querySelector(".glide-select__check");
        if (check) check.toggleAttribute("data-on", on);
        if (on && trigger) {
          const name = o.querySelector(".glide-select__name");
          if (name && trigger.dataset.ariaTheme) {
            trigger.setAttribute("aria-label", trigger.dataset.ariaTheme + ": " + name.textContent);
          }
        }
      });
    };
    const markAccent = (value) => {
      swatches.forEach((s) => s.setAttribute("aria-pressed", String(s.value === value)));
    };
    const syncMenu = () => {
      markTheme(current());
      markAccent(root.dataset.accent || "blue");
    };
    syncMenu();

    const opened = () => {
      step = (options[0]?.offsetHeight || 34) + 1;
      const i = Math.max(0, options.findIndex((o) => o.getAttribute("aria-selected") === "true"));
      active = i;
      if (pill) {
        pill.style.transition = "none";
        pill.style.transform = `translateY(${i * step}px)`;
        pill.style.opacity = "0";
        void pill.offsetHeight;
        pill.style.transition = "";
      }
      place(i, false); // fade the pill in on the selected row, no glide on open
      swActive = null;
      placeSwatch(null, false);
      if (options[i]) options[i].focus({ preventScroll: true });
      if (trigger) trigger.setAttribute("aria-expanded", "true");
    };
    const closed = () => {
      active = null;
      swActive = null;
      if (pill) pill.style.opacity = "0";
      if (list) delete list.dataset.live;
      placeSwatch(null, false);
      if (trigger) trigger.setAttribute("aria-expanded", "false");
    };
    menu?.addEventListener("toggle", () => {
      if (menu.matches?.(":popover-open")) opened();
      else closed();
    });

    list?.addEventListener("pointerover", (e) => {
      if (e.pointerType === "touch") return;
      const row = e.target?.closest?.(".glide-select__option");
      const i = row ? options.indexOf(row) : -1;
      if (i >= 0) setActive(i, true);
    });
    const swatchWrap = spill?.parentElement;
    swatchWrap?.addEventListener("pointerover", (e) => {
      if (e.pointerType === "touch") return;
      const s = e.target?.closest?.(".theme-swatch");
      const i = s ? swatches.indexOf(s) : -1;
      if (i >= 0 && i !== swActive) {
        swActive = i;
        placeSwatch(i, true);
      }
    });
    swatchWrap?.addEventListener("pointerleave", () => {
      swActive = null;
      placeSwatch(null, true);
    });
    list?.addEventListener("focusin", (e) => {
      const row = e.target?.closest?.(".glide-select__option");
      const i = row ? options.indexOf(row) : -1;
      if (i >= 0) setActive(i, false);
    });
    menu?.addEventListener("keydown", (e) => {
      const row = e.target?.closest?.(".glide-select__option");
      const at = row ? options.indexOf(row) : -1;
      if (at < 0) return;
      let i = at;
      if (e.key === "ArrowDown") i = Math.min(options.length - 1, at + 1);
      else if (e.key === "ArrowUp") i = Math.max(0, at - 1);
      else if (e.key === "Home") i = 0;
      else if (e.key === "End") i = options.length - 1;
      else return;
      e.preventDefault();
      setActive(i, false);
      options[i].focus({ preventScroll: true });
    });

    const pickTheme = (value, e, btn) => {
      const changed = current() !== value;
      const i = options.indexOf(btn);
      if (i >= 0) setActive(i, true); // the pill stays on the picked row, also on touch
      markTheme(value);
      const rect = btn.getBoundingClientRect();
      const x = e.detail ? e.clientX : rect.left + rect.width / 2;
      const y = e.detail ? e.clientY : rect.top + rect.height / 2;
      if (!changed) return;
      if (select) select.dataset.swap = "";
      swap(value, x, y);
    };

    form.addEventListener("click", (e) => {
      const btn = e.target?.closest?.("button[name]");
      if (!btn || !form.contains(btn)) return;
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      if (btn.name === "theme") {
        e.preventDefault();
        pickTheme(btn.value === "light" || btn.value === "dark" ? btn.value : "system", e, btn);
      } else if (btn.name === "accent") {
        if (!ACCENTS.includes(btn.value)) return;
        e.preventDefault();
        markAccent(btn.value); // not syncMenu: a theme transition may still be applying
        const si = swatches.indexOf(btn);
        if (si >= 0) {
          swActive = si;
          placeSwatch(si, true);
        }
        if ((root.dataset.accent || "blue") === btn.value) {
          applyAccent(btn.value);
          return;
        }
        mixAccent(btn.value);
      }
    });
    select?.addEventListener("animationend", (e) => {
      if (e.animationName === "gs-swap") delete select.dataset.swap;
    });
  };

  if (document.readyState === "loading") addEventListener("DOMContentLoaded", init, { once: true });
  else init();
})();
