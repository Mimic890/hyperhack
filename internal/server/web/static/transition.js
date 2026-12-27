// Names for the page view transitions. CSP forbids inline styles, so they are set
// through the CSSOM. This file is not deferred: it runs before the first frame.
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
      return new URL(url, location.href).pathname;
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
  const clearClasses = () => root.classList.remove("vt-nav", "vt-leave-post", "vt-home-to-post");
  if (initialFrom && pathOf(initialFrom)) {
    const fromSlug = slugOf(initialFrom);
    const hereSlug = slugOf(location.href);
    root.classList.add("vt-nav");
    if (fromSlug && !hereSlug) root.classList.add("vt-leave-post");
    else if (!fromSlug && hereSlug && pathOf(initialFrom) === "/") root.classList.add("vt-home-to-post");
    setTimeout(clearClasses, 1500);
  }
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
      return;
    }
    mark(vt, [[document.querySelector(".topbar"), "topbar"]]);
    vt.finished.then(clearClasses, clearClasses);
    const fromSlug = slugOf(globalThis.navigation?.activation?.from?.url || initialFrom);
    if (fromSlug) return;
    name(vt, slugOf(location.href));
  });
})();
