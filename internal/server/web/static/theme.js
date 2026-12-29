// Theme and site color switch without a reload. To dark the dark layer grows out of the
// picked row; to light the dark layer is pulled back into it. The system theme and the
// four site colors come from cookies; the select menu still posts to /prefs when the
// script does not run.
// Blocking in <head>: a page from the HTTP cache or a prerender carries the old theme,
// and the cookie is the reader's choice, so both attributes are fixed before the first frame.
(() => {
  const root = document.documentElement;
  const ACCENTS = ["orange", "blue", "purple", "teal"];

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

  // The cookie is the reader's choice; the HTML may have been built before it changed.
  const storedTheme = () => {
    const m = document.cookie.match(/(?:^|; )theme=(light|dark)/);
    return m ? m[1] : "";
  };
  const storedAccent = () => {
    const m = document.cookie.match(/(?:^|; )accent=(orange|blue|purple|teal)/);
    return m ? m[1] : "";
  };

  const sync = () => {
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

    const finish = () => {
      const b = document.querySelector(".glide-select__trigger");
      if (b && b.offsetParent !== null) b.focus({ preventScroll: true });
    };

    // Click-point wave without View Transitions (and on WebKit): a disc of the new
    // theme colour grows out of the click point to dark, or the old colour shrinks back
    // into it to light. Only transform animates, so the compositor keeps the circle smooth.
    const disc = (state, x, y, r) => {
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
        finish();
      };
      if (typeof el.animate !== "function") {
        apply(state);
        done();
        return;
      }
      if (!toDark) apply(state); // the light page sits under the dark disc being scaled away
      const anim = el.animate(
        [{ transform: `scale(${toDark ? 0 : grow})` }, { transform: `scale(${toDark ? grow : 0})` }],
        { duration: 480, easing: "cubic-bezier(0.4, 0, 0.2, 1)" }
      );
      const flip = () => {
        if (toDark) apply(state);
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
        finish();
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
      root.style.setProperty("--vt-x", x + "px");
      root.style.setProperty("--vt-y", y + "px");
      root.style.setProperty("--vt-r", r + "px");
      root.classList.add("vt-theme", after === "dark" ? "vt-to-dark" : "vt-to-light");
      const vt = document.startViewTransition(() => apply(state));
      const done = () => {
        root.classList.remove("vt-theme", "vt-to-dark", "vt-to-light");
        root.style.removeProperty("--vt-x");
        root.style.removeProperty("--vt-y");
        root.style.removeProperty("--vt-r");
        finish();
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
    let step = 35; // row height + 1px gap; phones use the large size
    let active = null;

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
      if (options[i]) options[i].focus({ preventScroll: true });
      if (trigger) trigger.setAttribute("aria-expanded", "true");
    };
    const closed = () => {
      active = null;
      if (pill) pill.style.opacity = "0";
      if (list) delete list.dataset.live;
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
      markTheme(value);
      const rect = btn.getBoundingClientRect();
      const x = e.detail ? e.clientX : rect.left + rect.width / 2;
      const y = e.detail ? e.clientY : rect.top + rect.height / 2;
      if (menu?.matches?.(":popover-open")) menu.hidePopover?.();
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
        applyAccent(btn.value);
        syncMenu();
      }
    });
    select?.addEventListener("animationend", (e) => {
      if (e.animationName === "gs-swap") delete select.dataset.swap;
    });
  };

  if (document.readyState === "loading") addEventListener("DOMContentLoaded", init, { once: true });
  else init();
})();
