// Cross-page view transitions (topbar stays, title and cover morph, the old page is
// wiped away top to bottom and the new one glows out of blur) plus the content reveal:
// blocks below the fold slide in as they scroll into view. Above the fold, a page
// opened from another page of the site is already visible for the transition snapshot;
// a direct load plays the opening wave as one sheet. CSP forbids inline styles, so view
// transition names and stagger delays go through the CSSOM. This file runs before the
// first frame.
(() => {
  const root = document.documentElement;

  const slugOf = (url) => {
    try {
      return /^\/posts\/([a-z0-9-]{1,100})$/.exec(new URL(url).pathname)?.[1];
    } catch {
      return undefined;
    }
  };
  const pathOf = (url) => {
    if (!url) return "";
    try {
      const u = new URL(url, location.href);
      return u.origin === location.origin ? u.pathname : "";
    } catch {
      return "";
    }
  };
  let saved = "";
  try {
    saved = sessionStorage.getItem("vt-from") || "";
    sessionStorage.removeItem("vt-from");
  } catch {}
  const initialFrom = globalThis.navigation?.activation?.from?.url || saved || document.referrer || "";
  const fromSite = !!pathOf(initialFrom);
  const clearClasses = () => root.classList.remove("vt-nav");
  if (fromSite) {
    root.classList.add("vt-nav");
    setTimeout(clearClasses, 1500);
  }
  // On a direct load the reveal's starting state is set before the first frame;
  // without this script nothing is hidden. A page opened from the site, or a
  // prerendered page, is captured first by the view transition and only then gets
  // the scroll reveal, so its snapshot is the finished page.
  if (!fromSite && !document.prerendering) root.classList.add("rv");
  const inView = (el) => {
    const r = el.getBoundingClientRect();
    return r.bottom > 0 && r.top < innerHeight;
  };
  const mark = (vt, named) => {
    const set = named.filter(([el]) => el);
    for (const [el, n, cls] of set) {
      el.style.viewTransitionName = n;
      if (cls) el.style.viewTransitionClass = cls;
    }
    // A page restored from the back-forward cache must not keep them.
    const clear = () => {
      for (const [el] of set) {
        el.style.viewTransitionName = "";
        el.style.viewTransitionClass = "";
      }
    };
    if (vt) vt.finished.then(clear, clear);
  };
  const name = (vt, slug) => {
    if (!vt || !slug) return;
    const post = document.querySelector("article.post[data-slug]");
    const named = [];
    if (post?.dataset.slug === slug) {
      // The tags and metadata get a name too: a named cover would paint over them otherwise.
      named.push([post.querySelector(".post-head"), "post-head"], [post.querySelector("h1"), "title-" + slug]);
      named.push([document.querySelector(".banner"), "cover-" + slug, "cover"]);
    } else {
      const has = `:has(a[href="/posts/${slug}"])`;
      // Block boxes only: a name on a wrapped inline link would skip the whole transition.
      const title = document.querySelector(`.featured h2${has}, .row h3${has}, .card h2${has}, a.post-card[href="/posts/${slug}"] strong`);
      named.push([title, "title-" + slug], [title?.closest(".featured")?.querySelector("img"), "cover-" + slug, "cover"]);
    }
    mark(vt, named.filter(([el]) => el && inView(el)));
  };

  // Content reveal: blocks start 100px lower and fade in over 500ms; blocks that enter
  // together are 50ms apart. The first screen enters as one sheet with no stagger.
  const selector = [
    "main > :not(.home):not(.post)",
    ".home-main > *",
    ".home-side > *",
    ".post > .post-head",
    ".post .votes",
    ".post .post-nav",
    ".prose > *:not(.depth)",
  ].join(", ");
  let revealStarted = false;
  const startReveal = (instantFirst) => {
    if (revealStarted || !("IntersectionObserver" in globalThis)) return;
    revealStarted = true;
    root.classList.add("rv");
    const first = [];
    const rest = [];
    for (const el of document.querySelectorAll(selector)) {
      if (el.getBoundingClientRect().top < innerHeight) first.push(el);
      else rest.push(el);
    }
    // A page opened from another page is already visible in the transition snapshot;
    // the wipe and glow are its entrance, so the first screen must not fade in again.
    for (const el of first) {
      el.classList.add("in");
      if (instantFirst) el.classList.add("settled");
    }
    let wave = first;
    const settle = () => {
      for (const el of wave) el.classList.add("settled");
      wave = [];
    };
    const io = new IntersectionObserver(
      (entries) => {
        let i = 0;
        const next = [];
        for (const e of entries) {
          if (!e.isIntersecting) continue;
          // Inline style would be blocked by the CSP; the CSSOM is not. The stagger is
          // capped so a batch of adjacent headings does not queue for seconds.
          e.target.style.animationDelay = Math.min(i++, 6) * 50 + "ms";
          e.target.classList.add("in");
          io.unobserve(e.target);
          next.push(e.target);
        }
        if (next.length) {
          // A new wave settles the previous one: scrolling never runs two waves at once.
          settle();
          wave = next;
        }
      },
      // A huge top margin counts blocks above the viewport as in view: a jump down
      // the page (hash link, back-to-top, find) must not leave skipped blocks hidden.
      { rootMargin: "100000px 0px 0px 0px" },
    );
    for (const el of rest) io.observe(el);
  };

  addEventListener("pageswap", (e) => {
    try {
      sessionStorage.setItem("vt-from", location.href);
    } catch {}
    const vt = e.viewTransition;
    if (!vt) return;
    mark(vt, [[document.querySelector(".topbar"), "topbar"]]);
    if (document.querySelector("article.post[data-slug]")) return;
    name(vt, slugOf(e.activation?.entry?.url) || slugOf(location.href));
  });
  addEventListener("pagereveal", (e) => {
    const vt = e.viewTransition;
    if (!vt) {
      clearClasses();
      startReveal(fromSite);
      return;
    }
    // A prerendered page starts its script before pageswap; the class has to be set
    // here too so the wipe and glow cover that navigation as well.
    root.classList.add("vt-nav");
    mark(vt, [[document.querySelector(".topbar"), "topbar"]]);
    let handedOver = false;
    const after = () => {
      if (handedOver) return;
      handedOver = true;
      clearClasses();
      // The transition snapshot needs the finished page; only now hand the page over
      // to the scroll reveal for the blocks below the fold.
      startReveal(true);
    };
    vt.finished.then(after, after);
    setTimeout(after, 900);
    const fromSlug = slugOf(globalThis.navigation?.activation?.from?.url || initialFrom);
    if (!fromSlug) name(vt, slugOf(location.href));
  });

  const begin = () => {
    if (!fromSite) startReveal(false);
  };
  if (!document.prerendering) {
    if (document.readyState === "loading") addEventListener("DOMContentLoaded", begin, { once: true });
    else begin();
  }
})();
