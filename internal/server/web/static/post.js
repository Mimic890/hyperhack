// Post page: the like button (with ALTCHA), contents, copy buttons, sharing and the metrics beacon.
// The page works without this script.
(() => {
  const article = document.querySelector("article.post[data-slug]");
  if (!article) return;
  const slug = article.dataset.slug;

  // Post time: the server prints the author's time; show it in the reader's zone.
  for (const el of document.querySelectorAll("time[datetime*='T']")) {
    const d = new Date(el.getAttribute("datetime"));
    if (Number.isNaN(d.getTime())) continue;
    const lang = document.documentElement.lang || "en";
    const datePart = new Intl.DateTimeFormat(lang, { day: "numeric", month: "long", year: "numeric" })
      .format(d)
      .replace(/\s*г\.$/, "");
    const hh = String(d.getHours()).padStart(2, "0");
    const mm = String(d.getMinutes()).padStart(2, "0");
    el.title = el.textContent;
    el.textContent = `${datePart}, ${hh}:${mm}`;
  }
  const hex = (b) => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  const post = (url, body, keepalive) =>
    fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), keepalive });

  // Like: signed-in readers post directly; with accounts off the old ALTCHA path stays.
  // Clicking the pressed heart removes the like.
  const votes = article.querySelector(".votes");
  const status = votes?.querySelector("[role=status]");
  const authed = votes?.dataset.auth === "1";
  // With accounts the signed-in button needs no solver; with ALTCHA the solver needs crypto.subtle.
  const canVote = authed || (globalThis.hyperhackAltcha && globalThis.crypto?.subtle);
  if (votes && !canVote) {
    const message = document.body.dataset.voteUnavailable;
    if (message) {
      if (status) status.textContent = message;
      votes.querySelectorAll("button[data-vote]").forEach((b) => b.setAttribute("title", message));
    }
  }
  if (votes && canVote) {
    const buttons = votes.querySelectorAll("button[data-vote]");
    const busy = (on) => {
      votes.setAttribute("aria-busy", String(on));
      buttons.forEach((b) => (b.disabled = on));
    };
    buttons.forEach((btn) => {
      btn.disabled = false;
      btn.addEventListener("click", async () => {
        const vote = btn.getAttribute("aria-pressed") === "true" ? "none" : btn.dataset.vote;
        busy(true);
        status.textContent = "";
        try {
          const body = { slug, vote };
          if (!authed) {
            const r1 = await fetch("/api/altcha");
            if (!r1.ok) throw new Error(String(r1.status));
            body.altcha = await globalThis.hyperhackAltcha.solve(await r1.json());
          }
          const r2 = await post("/api/vote", body, false);
          if (r2.status === 401) {
            location.href = "/login?next=" + encodeURIComponent(location.pathname);
            return;
          }
          if (!r2.ok) throw new Error(String(r2.status));
          const res = await r2.json();
          buttons.forEach((b) => {
            b.setAttribute("aria-pressed", String(b.dataset.vote === res.vote));
            const n = b.querySelector(".n");
            if (n && n.textContent !== String(res.likes)) n.textContent = String(res.likes);
            if (b.dataset.label) b.setAttribute("aria-label", `${b.dataset.label}, ${res.likes}`);
          });
        } catch {
          status.textContent = votes.dataset.error;
        } finally {
          busy(false);
        }
      });
    });
  }

  // Beacon: on every hide, send what is new since the last send. Every delta carries
  // the same random view id; the server sums time per view and counts the view once.
  const view = hex(crypto.getRandomValues(new Uint8Array(16)));
  let first = true;
  let visibleMs = 0;
  // A prerendered page is not a view yet: nothing is sent until it is shown.
  let since = document.prerendering || document.visibilityState !== "visible" ? null : performance.now();
  let copies = 0;
  const depth = new Set();
  const outbound = [];

  const source = () => {
    if (!document.referrer) return "direct";
    let host;
    try {
      host = new URL(document.referrer).hostname.toLowerCase();
    } catch {
      return "other";
    }
    if (host === location.hostname) return "internal";
    const known = [
      ["telegram", /(^|\.)(t\.me|telegram\.(org|me))$/],
      ["google", /(^|\.)google\.[a-z.]+$/],
      ["yandex", /(^|\.)(yandex\.[a-z.]+|ya\.ru)$/],
      ["bing", /(^|\.)bing\.com$/],
      ["github", /(^|\.)github\.com$/],
    ];
    for (const [name, re] of known) if (re.test(host)) return name;
    return "other";
  };
  const device = () => (innerWidth < 768 ? "mobile" : innerWidth < 1024 ? "tablet" : "desktop");
  const theme = () =>
    document.documentElement.dataset.theme || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
  const lang = () => {
    const l = document.querySelector(".topbar")?.lang;
    return l === "ru" ? "ru" : "en";
  };

  let context; // taken at the first flush, after a prerendered page is shown

  if ("IntersectionObserver" in globalThis) {
    const io = new IntersectionObserver((entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue;
        depth.add(Number(e.target.dataset.depth));
        io.unobserve(e.target);
      }
    });
    article.querySelectorAll(".depth").forEach((m) => io.observe(m));
  }

  // Contents: the active item is the last heading that has reached the top, where a
  // contents link puts it. At the end of the page the last visible heading wins, since
  // short sections there never reach the top. A clicked item stays active until the
  // reader scrolls: a short section would otherwise hand it to the next heading.
  // The accent line is drawn through the parent sections to the active row, and the
  // marker moves to its top-level row.
  const heads = [...article.querySelectorAll(".prose h2[id], .prose h3[id], .prose h4[id]")];
  const items = article.querySelectorAll(".toc a");
  const ticks = article.querySelectorAll(".toc-tick");
  if (items.length) {
    let active, pinned, queued;
    const clearAccent = () => {
      article.querySelectorAll(".branched-menu__reach[data-on]").forEach((p) => p.removeAttribute("data-on"));
      article.querySelectorAll(".branched-menu__marker.on").forEach((m) => m.classList.remove("on"));
      article.querySelectorAll(".branched-menu").forEach((m) => m.style.removeProperty("--bm-active"));
    };
    const mark = () => {
      queued = false;
      const top = (document.querySelector(".topbar")?.offsetHeight || 0) + 32;
      let cur = pinned || heads.findLast((h) => h.getBoundingClientRect().top <= top);
      if (!pinned && innerHeight + scrollY >= document.documentElement.scrollHeight - 2) {
        cur = heads.findLast((h) => h.getBoundingClientRect().top < innerHeight) || cur;
      }
      if (cur === active) return;
      active = cur;
      const href = cur ? "#" + cur.id : "";
      clearAccent();
      const current = [];
      items.forEach((a) => {
        const on = a.getAttribute("href") === href;
        if (on) {
          a.setAttribute("aria-current", "location");
          current.push(a);
        } else {
          a.removeAttribute("aria-current");
        }
      });
      for (const a of current) {
        const menu = a.closest(".branched-menu");
        if (menu) {
          const mr = menu.getBoundingClientRect(), ar = a.getBoundingClientRect();
          if (mr.height > 8) {
            const y = ar.top + ar.height / 2 - mr.top - 8;
            menu.style.setProperty("--bm-active", Math.max(0, Math.min(100, (y / (mr.height - 8)) * 100)).toFixed(1) + "%");
          }
        }
        let node = a.closest(".branched-menu__section");
        let top = null;
        while (node) {
          if (node.dataset.id) {
            article.querySelectorAll(".branched-menu__reach").forEach((p) => {
              if (p.dataset.id === node.dataset.id) p.setAttribute("data-on", "");
            });
          }
          const parent = node.parentElement?.closest(".branched-menu__section");
          if (!parent) top = node;
          node = parent;
        }
        // The marker points at the top-level heading: its own head when active, or the
        // open top-level section that holds the active child; top-level leaves get one too.
        const direct = top?.parentElement?.classList.contains("branched-menu");
        const own = direct && a.parentElement === top && a.classList.contains("branched-menu__item");
        const ownHead = direct && a.parentElement?.classList.contains("branched-menu__head-row");
        if (top && (top.hasAttribute("data-open") || own || ownHead)) {
          const marker = menu?.querySelector(":scope > .branched-menu__marker");
          const row = own ? a : top.querySelector(":scope > .branched-menu__head-row");
          if (menu && marker && row) {
            const rr = row.getBoundingClientRect(), mr = menu.getBoundingClientRect();
            marker.style.top = Math.round(rr.top + rr.height / 2 - mr.top - 12) + "px";
            marker.classList.add("on");
          }
        }
      }
      ticks.forEach((t) => {
        if (cur && t.getAttribute("href") === href) t.setAttribute("aria-current", "location");
        else t.removeAttribute("aria-current");
      });
    };
    const later = () => {
      if (!queued) {
        queued = true;
        requestAnimationFrame(mark);
      }
    };
    // Contents links glide instead of teleporting: start slow, accelerate, settle.
    // Very long jumps (a long article) still teleport.
    let glide = 0;
    const stopGlide = () => {
      if (glide) cancelAnimationFrame(glide);
      glide = 0;
    };
    const glideTo = (el) => {
      stopGlide();
      const pad = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
      const max = document.documentElement.scrollHeight - innerHeight;
      const to = Math.max(0, Math.min(max, Math.round(el.getBoundingClientRect().top + scrollY - pad)));
      const from = scrollY, delta = to - from;
      if (!delta) return;
      if (Math.abs(delta) > innerHeight * 4) {
        scrollTo({ top: to, behavior: "instant" });
        return;
      }
      const duration = Math.min(800, Math.max(360, Math.abs(delta) * 0.28));
      const started = performance.now();
      const ease = (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
      const step = (now) => {
        const t = Math.min(1, (now - started) / duration);
        scrollTo({ top: Math.round(from + delta * ease(t)), behavior: "instant" });
        glide = t < 1 ? requestAnimationFrame(step) : 0;
      };
      glide = requestAnimationFrame(step);
    };
    for (const t of ["wheel", "touchstart", "keydown", "pointerdown"]) {
      addEventListener(t, stopGlide, { passive: true });
    }
    article.querySelectorAll(".toc a, .toc-tick").forEach((a) =>
      a.addEventListener("click", (e) => {
        pinned = heads.find((h) => "#" + h.id === a.getAttribute("href"));
        mark();
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        const href = a.getAttribute("href") || "";
        const target = href.length > 1 ? document.getElementById(decodeURIComponent(href.slice(1))) : null;
        if (!target) return;
        e.preventDefault();
        if (location.hash !== href) history.pushState(null, "", href);
        glideTo(target);
      }),
    );
    // Sections fold with the chevron; the marker and the accent line follow the new layout.
    article.querySelectorAll(".branched-menu__chev").forEach((btn) => {
      btn.addEventListener("click", () => {
        const sec = btn.closest(".branched-menu__section");
        if (!sec) return;
        const open = sec.toggleAttribute("data-open");
        btn.setAttribute("aria-expanded", String(open));
        active = null;
        mark();
      });
    });
    article.querySelectorAll(".branched-menu__body").forEach((body) => {
      body.addEventListener("transitionend", (e) => {
        if (e.target !== body || e.propertyName !== "grid-template-rows") return;
        active = null;
        mark();
      });
    });

    // The left rail lights up around the pointer; its length is a share of the menu height.
    article.querySelectorAll(".branched-menu").forEach((menu) => {
      const glow = menu.querySelector(":scope > .branched-menu__glow");
      if (!glow) return;
      const railTop = 8;
      const place = (e) => {
        const mr = menu.getBoundingClientRect();
        const railH = mr.height - railTop;
        if (railH <= 0) return;
        const gh = Math.round(Math.max(24, Math.min(railH * 0.15, 64)));
        const y = Math.max(0, Math.min(railH, e.clientY - mr.top - railTop));
        glow.style.height = gh + "px";
        glow.style.transform = `translateY(${Math.round(Math.max(0, Math.min(railH - gh, y - gh / 2)))}px)`;
        glow.classList.add("on");
      };
      menu.addEventListener("pointermove", (e) => {
        if (e.pointerType !== "touch") place(e);
      });
      menu.addEventListener("pointerleave", () => glow.classList.remove("on"));
    });
    // Only the reader's own input unpins; the link's smooth scroll fires none of these.
    for (const t of ["wheel", "touchstart", "keydown"]) {
      addEventListener(t, () => { if (pinned) { pinned = undefined; later(); } }, { passive: true });
    }
    addEventListener("scroll", later, { passive: true });
    addEventListener("resize", later);

    // Tick hover: the hovered tick grows fully, its neighbours by half and the next pair
    // by a quarter; the outline card is anchored to the hovered tick with a pointer.
    const rail = article.querySelector(".toc-rail");
    const pop = article.querySelector(".toc-pop");
    const popBox = rail?.querySelector(".toc-pop-box");
    const grow = (i) => {
      ticks.forEach((t, j) => {
        const d = Math.abs(j - i);
        const g = d === 0 ? 1 : d === 1 ? 0.5 : d === 2 ? 0.25 : 0;
        if (g) t.style.setProperty("--grow", String(g));
        else t.style.removeProperty("--grow");
      });
    };
    const ungrow = () => ticks.forEach((t) => t.style.removeProperty("--grow"));
    const placePop = (tick) => {
      if (!rail || !pop || !popBox) return;
      const rr = rail.getBoundingClientRect();
      const tr = tick.getBoundingClientRect();
      const h = pop.offsetHeight;
      const centre = tr.top + tr.height / 2;
      const top = Math.max(8, Math.min(centre - h / 2, innerHeight - h - 8));
      rail.classList.add("anchored");
      rail.style.setProperty("--pop-top", Math.round(top - rr.top) + "px");
      pop.style.setProperty("--arrow-y", Math.round(Math.max(14, Math.min(centre - top, h - 14))) + "px");
    };
    ticks.forEach((tick, i) => {
      tick.addEventListener("pointerenter", () => {
        grow(i);
        placePop(tick);
      });
      tick.addEventListener("focus", () => {
        grow(i);
        placePop(tick);
      });
    });
    rail?.addEventListener("pointerleave", ungrow);
    rail?.addEventListener("focusout", (e) => {
      if (!rail.contains(e.relatedTarget)) ungrow();
    });

    // Mobile contents sheet: the top bar button opens the outline dialog; a link, the
    // close button, the backdrop or a swipe to the right closes it.
    const sheet = article.querySelector(".toc-sheet");
    const toggle = document.querySelector(".toc-toggle");
    if (sheet && toggle) {
      const close = () => {
        if (!sheet.open) return;
        sheet.style.transform = "";
        sheet.classList.remove("dragging");
        sheet.close();
        toggle.setAttribute("aria-expanded", "false");
      };
      toggle.addEventListener("click", () => {
        sheet.showModal();
        active = null;
        mark();
        toggle.setAttribute("aria-expanded", "true");
      });
      sheet.addEventListener("cancel", () => toggle.setAttribute("aria-expanded", "false"));
      // closedby="any" closes the dialog natively without the close() helper above.
      sheet.addEventListener("close", () => {
        sheet.style.transform = "";
        sheet.classList.remove("dragging");
        toggle.setAttribute("aria-expanded", "false");
      });
      sheet.querySelector(".toc-sheet-close")?.addEventListener("click", close);
      sheet.querySelectorAll(".toc a").forEach((a) => a.addEventListener("click", close));
      // Backdrop fallback for browsers without closedby. A ::backdrop click targets the
      // dialog; clicks inside its box must not close.
      if (!("closedBy" in HTMLDialogElement.prototype)) {
        sheet.addEventListener("click", (e) => {
          const r = sheet.getBoundingClientRect();
          if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) close();
        });
      }
      // Swipe the sheet back to the right: it follows a horizontal drag and closes past
      // a third of its width (or 120px), otherwise it eases back.
      let drag = null;
      let suppressClick = false;
      sheet.addEventListener("pointerdown", (e) => {
        if (e.pointerType === "mouse" && e.button !== 0) return;
        drag = { id: e.pointerId, x: e.clientX, y: e.clientY, dx: 0, lock: "" };
      });
      sheet.addEventListener("pointermove", (e) => {
        if (!drag || e.pointerId !== drag.id) return;
        const dx = e.clientX - drag.x;
        const dy = e.clientY - drag.y;
        if (!drag.lock) {
          if (Math.abs(dx) < 10 && Math.abs(dy) < 10) return;
          drag.lock = dx > 0 && Math.abs(dx) > Math.abs(dy) ? "x" : "other";
          if (drag.lock === "x") sheet.classList.add("dragging");
        }
        if (drag.lock !== "x") return;
        drag.dx = Math.max(0, dx);
        sheet.style.transform = `translateX(${Math.round(drag.dx)}px)`;
      });
      const endDrag = (e) => {
        if (!drag || (e && e.pointerId !== drag.id)) return;
        const d = drag;
        drag = null;
        if (d.lock !== "x") return;
        sheet.classList.remove("dragging");
        suppressClick = d.dx > 10;
        setTimeout(() => (suppressClick = false), 50);
        if (d.dx > Math.min(120, sheet.getBoundingClientRect().width * 0.3)) close();
        else sheet.style.transform = "";
      };
      sheet.addEventListener("pointerup", endDrag);
      sheet.addEventListener("pointercancel", endDrag);
      sheet.addEventListener(
        "click",
        (e) => {
          if (suppressClick) {
            e.stopPropagation();
            e.preventDefault();
          }
        },
        true,
      );
    }
    mark();
  }

  // The clipboard API exists only in secure contexts; without it these controls do not appear.
  const clip = navigator.clipboard;
  const pageURL = () => location.href.split("#")[0];
  const specLight = () => {
    const canvas = document.createElement("canvas");
    canvas.className = "specular-button__light";
    canvas.setAttribute("aria-hidden", "true");
    return canvas;
  };
  const uiLang = document.querySelector(".topbar")?.lang;
  if (clip) {
    article.querySelectorAll(".code-head").forEach((head) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "copy specular-button";
      btn.lang = uiLang;
      btn.setAttribute("aria-live", "polite");
      const label = document.createElement("span");
      label.className = "sr";
      label.textContent = article.dataset.copy;
      btn.append(specLight(), label);
      btn.title = article.dataset.copy;
      let timer;
      btn.addEventListener("click", async () => {
        try {
          await clip.writeText(head.nextElementSibling.textContent);
        } catch {
          return;
        }
        copies++; // writeText fires no copy event
        label.textContent = article.dataset.copied;
        btn.title = article.dataset.copied;
        btn.classList.add("done");
        clearTimeout(timer);
        timer = setTimeout(() => {
          label.textContent = article.dataset.copy;
          btn.title = article.dataset.copy;
          btn.classList.remove("done");
        }, 1500);
      });
      head.append(btn);
    });
    // A click on a ::before marker targets the heading, left of its box.
    article.querySelector(".prose")?.addEventListener("click", (e) => {
      const h = e.target;
      if (h.matches(".prose > h2[id], .prose > h3[id]") && e.clientX < h.getBoundingClientRect().left) {
        clip.writeText(pageURL() + "#" + h.id).catch(() => {});
      }
    });
  }

  // Back to top: a button in the corner once the reader is well past the first screen.
  const toTop = document.createElement("button");
  toTop.type = "button";
  toTop.className = "to-top specular-button";
  toTop.setAttribute("aria-label", article.dataset.toTop);
  toTop.title = article.dataset.toTop;
  toTop.lang = uiLang;
  toTop.append(specLight());
  article.after(toTop);
  const onScroll = () => {
    const nearEnd = innerHeight + scrollY >= document.documentElement.scrollHeight - 120;
    document.documentElement.classList.toggle("at-end", nearEnd);
    toTop.classList.toggle("on", scrollY > innerHeight * 1.5);
  };
  toTop.addEventListener("click", () => {
    const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
    scrollTo({ top: 0, behavior: reduce ? "auto" : "smooth" });
    const h1 = article.querySelector("h1");
    if (h1) {
      h1.tabIndex = -1;
      h1.focus({ preventScroll: true });
    }
  });
  addEventListener("scroll", onScroll, { passive: true });
  addEventListener("resize", onScroll);
  onScroll();

  // Wide reading: the CSS shows this button only from 1000px. It lifts the 760px
  // reading cap to 90vw and asks the browser for larger image copies.
  const wideToggle = document.createElement("button");
  wideToggle.type = "button";
  wideToggle.className = "wide-toggle specular-button";
  wideToggle.lang = uiLang;
  wideToggle.append(specLight());
  const setWide = (on) => {
    article.classList.toggle("wide", on);
    wideToggle.setAttribute("aria-pressed", String(on));
    const label = on ? article.dataset.narrow : article.dataset.widen;
    wideToggle.setAttribute("aria-label", label);
    wideToggle.title = label;
    const sizes = on ? "90vw" : "(max-width: 640px) calc(100vw - 32px), (max-width: 824px) calc(100vw - 64px), 760px";
    article.querySelectorAll(".prose img[sizes]").forEach((img) => (img.sizes = sizes));
  };
  // Width: auto cannot transition, so the old and new column widths are read in pixels
  // and the head and body ease between them: the text reflows live as the column opens.
  let wideAnims = [];
  const toggleWide = (on) => {
    const parts = () => [article.querySelector(".post-head"), article.querySelector(".post-grid")].filter(Boolean);
    const snap = () =>
      parts().map((el) => {
        const cs = getComputedStyle(el);
        return { width: cs.width, marginLeft: cs.marginLeft, marginRight: cs.marginRight };
      });
    const from = snap();
    wideAnims.forEach((a) => a.cancel());
    setWide(on);
    const to = snap();
    wideAnims = parts().map((el, i) =>
      el.animate([from[i], to[i]], { duration: 420, easing: "cubic-bezier(0.22, 0.61, 0.36, 1)" }),
    );
  };
  wideToggle.addEventListener("click", () => toggleWide(!article.classList.contains("wide")));
  setWide(false);
  article.after(wideToggle);

  // The post title shows in the top bar only after the page title has scrolled under it.
  const bar = document.querySelector(".topbar");
  const h1 = article.querySelector("h1");
  if (bar && h1 && "IntersectionObserver" in window) {
    new IntersectionObserver(([e]) => {
      bar.classList.toggle("past-title", !e.isIntersecting && e.boundingClientRect.top < bar.offsetHeight);
    }, { rootMargin: `-${bar.offsetHeight}px 0px 0px 0px` }).observe(h1);
  }

  const share = article.querySelector(".share");
  if (share && (navigator.share || clip)) {
    share.hidden = false;
    const shareStatus = votes.querySelector(".share-status");
    let shareTimer;
    share.addEventListener("click", async () => {
      if (navigator.share) {
        try {
          await navigator.share({ title: article.querySelector("h1").textContent, url: pageURL() });
          return;
        } catch (e) {
          if (e.name === "AbortError") return; // the reader closed the share sheet
        }
      }
      try {
        await clip.writeText(pageURL());
        // The icon turns into a check mark; the text is only for screen readers.
        shareStatus.textContent = votes.dataset.linkCopied;
        share.classList.add("done");
        clearTimeout(shareTimer);
        shareTimer = setTimeout(() => {
          share.classList.remove("done");
          shareStatus.textContent = "";
        }, 1500);
      } catch {
        // nothing to copy with: no message
      }
    });
  }

  const onClick = (e) => {
    const a = e.target.closest && e.target.closest(".prose a[href]");
    if (!a || outbound.length >= 20) return;
    try {
      const u = new URL(a.href);
      if ((u.protocol === "https:" || u.protocol === "http:") && u.hostname !== location.hostname) outbound.push(u.hostname.toLowerCase());
    } catch {
      // not a URL
    }
  };
  article.addEventListener("click", onClick);
  article.addEventListener("auxclick", onClick);
  document.addEventListener("copy", () => {
    const n = document.getSelection()?.anchorNode;
    const el = n && (n.nodeType === 1 ? n : n.parentElement);
    if (el && el.closest("pre, code") && article.contains(el)) copies++;
  });

  const flush = () => {
    if (document.prerendering) return;
    if (since !== null) {
      const now = performance.now();
      visibleMs += now - since;
      since = document.visibilityState === "visible" ? now : null;
    }
    const time = Math.floor(visibleMs / 1000);
    visibleMs -= time * 1000;
    if (!first && time === 0 && depth.size === 0 && outbound.length === 0 && copies === 0) return;
    const b = { slug, view, first, time: Math.min(time, 14400), depth: [...depth], outbound: outbound.splice(0), copies: Math.min(copies, 100) };
    if (first) Object.assign(b, context ??= { source: source(), device: device(), lang: lang(), theme: theme() });
    first = false;
    depth.clear();
    copies = 0;
    post("/api/beacon", b, true).catch(() => {});
  };
  // RUM: one timing report per page load (TTFB, LCP, full load), sent when the
  // page is hidden or shortly after load; prerendered pages wait for pagereveal.
  let rumSent = false;
  const sendRUM = () => {
    if (rumSent || document.prerendering) return;
    const nav = performance.getEntriesByType("navigation")[0];
    if (!nav) return;
    const ttfb = Math.round(nav.responseStart);
    const load = Math.round(nav.loadEventEnd || performance.now());
    if (ttfb <= 0 || load <= 0) return;
    rumSent = true;
    const body = { slug, ttfb: Math.min(ttfb, 60000), lcp: Math.min(Math.round(lcpMs), 60000), load: Math.min(load, 60000) };
    post("/api/rum", body, true).catch(() => {});
  };
  let lcpMs = 0;
  try {
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) lcpMs = e.startTime;
    }).observe({ type: "largest-contentful-paint", buffered: true });
  } catch {
    // LCP is optional
  }
  if (document.readyState === "complete") setTimeout(sendRUM, 1500);
  else addEventListener("load", () => setTimeout(sendRUM, 1500));
  addEventListener("pagehide", sendRUM);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "hidden") flush();
    else since = performance.now();
  });
  document.addEventListener("prerenderingchange", () => {
    if (!document.prerendering && document.visibilityState === "visible" && since === null) since = performance.now();
  });
  addEventListener("pagehide", flush);
})();
