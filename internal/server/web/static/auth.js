// Sign-in and account pages: ALTCHA for the auth forms, the login window behind the
// guest like button, and the copy / download helpers of the second factor setup.
(() => {
  // Forms marked data-altcha get the hidden altcha field filled right before the submit.
  document.querySelectorAll("form[data-altcha]").forEach((form) => {
    const status = form.querySelector("[role=status]");
    const button = form.querySelector("button[type=submit]");
    let solved = false;
    form.addEventListener("submit", async (e) => {
      if (solved) return;
      e.preventDefault();
      const field = form.querySelector("input[name=altcha]");
      if (!globalThis.hyperhackAltcha || !globalThis.crypto?.subtle || !field) {
        if (status) status.textContent = form.dataset.altchaError || "";
        return;
      }
      try {
        if (button) button.disabled = true;
        const r = await fetch("/api/altcha");
        if (!r.ok) throw new Error(String(r.status));
        field.value = JSON.stringify(await globalThis.hyperhackAltcha.solve(await r.json()));
        solved = true;
        form.submit(); // skips this listener; the browser still runs the normal submit
      } catch {
        if (status) status.textContent = form.dataset.altchaError || "";
        if (button) button.disabled = false;
      }
    });
  });

  // Buttons with data-dialog-open open a native dialog by id (2FA disable asks for the password there).
  document.querySelectorAll("[data-dialog-open]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const dialog = document.getElementById(btn.dataset.dialogOpen);
      if (dialog?.showModal && !dialog.open) {
        dialog.showModal();
        dialog.querySelector("input[type=password], input[type=text]")?.focus();
      }
    });
  });

  // The guest like button opens the login window; without a dialog it goes to /login.
  const dialog = document.getElementById("login-modal");
  const likeForm = document.querySelector("form.vote-login");
  if (dialog && likeForm && typeof dialog.showModal === "function") {
    likeForm.querySelector("button")?.addEventListener("click", (e) => {
      e.preventDefault();
      const next = dialog.querySelector("input[name=next]");
      const from = likeForm.querySelector("input[name=next]");
      if (next && from) next.value = from.value;
      dialog.showModal();
    });
  }

  // Icon-only copy (WebDAV password): copy turns into a green check, no press/hover motion.
  const copyTimers = new WeakMap();
  document.addEventListener("click", async (e) => {
    const btn = e.target.closest?.(".webdav-copy");
    if (!btn) return;
    const src = document.getElementById(btn.dataset.copyFrom);
    if (!src) return;
    try {
      await navigator.clipboard.writeText(src.querySelector("code")?.innerText.trim() || src.innerText.trim());
    } catch {
      return;
    }
    const label = btn.dataset.copyLabel || "";
    const copied = btn.dataset.copied || label;
    btn.classList.add("done");
    btn.setAttribute("aria-label", copied);
    btn.title = copied;
    clearTimeout(copyTimers.get(btn));
    copyTimers.set(btn, setTimeout(() => {
      btn.classList.remove("done");
      btn.setAttribute("aria-label", label);
      btn.title = label;
    }, 1500));
  });

  // [data-copy-target] copies the text of the element with that id.
  document.querySelectorAll("[data-copy-target]").forEach((btn) => {
    const src = document.getElementById(btn.dataset.copyTarget);
    if (!src) return;
    btn.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(src.innerText.trim());
        const old = btn.lastChild.textContent;
        btn.lastChild.textContent = btn.dataset.copied || old;
        setTimeout(() => (btn.lastChild.textContent = old), 1500);
      } catch {}
    });
  });

  // The admin back arrow returns to the previous page when it came from this site.
  document.querySelectorAll(".admin-back").forEach((a) => {
    a.addEventListener("click", (e) => {
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      const ref = document.referrer ? new URL(document.referrer) : null;
      if (ref && ref.origin === location.origin && history.length > 1) {
        e.preventDefault();
        history.back();
      }
    });
  });

  // A menu link to the page already open only closes the menu, no reload.
  document.querySelectorAll(".user-menu-pop a[href]").forEach((a) => {
    a.addEventListener("click", (e) => {
      const url = new URL(a.href, location.href);
      if (url.origin === location.origin && url.pathname === location.pathname && url.search === location.search) {
        e.preventDefault();
        a.closest(".user-menu-pop")?.hidePopover?.();
      }
    });
  });

  // "Saved" notices from account, editor and login forms show as a short green toast.
  const showToast = (text) => {
    if (!text) return;
    document.querySelectorAll(".toast").forEach((t) => t.remove());
    const toast = document.createElement("div");
    toast.className = "toast";
    toast.setAttribute("role", "status");
    toast.textContent = text;
    document.body.append(toast);
    requestAnimationFrame(() => toast.classList.add("on"));
    setTimeout(() => {
      toast.classList.remove("on");
      setTimeout(() => toast.remove(), 400);
    }, 4000);
  };
  const noticeEls = [...document.querySelectorAll(".toast-src")];
  const notices = noticeEls.map((el) => el.textContent.trim()).filter(Boolean);
  if (notices.length) {
    noticeEls.forEach((el) => (el.hidden = true));
    showToast(notices.join(" "));
  }

  // Account forms save in place: the server still renders the whole page, and the
  // fresh account section replaces the old one, so saving never reloads.
  if (globalThis.fetch && globalThis.DOMParser) {
    document.addEventListener("submit", async (e) => {
      const form = e.target;
      if (!(form instanceof HTMLFormElement)) return;
      const account = form.closest("section.account");
      if (!account || account.hasAttribute("aria-busy")) return;
      const action = new URL(form.action, location.href).pathname;
      if (action === "/account/logout-all" || action === "/account/delete") return;
      e.preventDefault();
      account.setAttribute("aria-busy", "true");
      const button = form.querySelector("button[type=submit], button:not([type])");
      if (button) button.disabled = true;
      try {
        const res = await fetch(form.action, {
          method: "POST",
          body: new URLSearchParams(new FormData(form)),
          credentials: "same-origin",
          headers: { "Content-Type": "application/x-www-form-urlencoded" },
        });
        if (!(res.headers.get("content-type") || "").startsWith("text/html")) throw new Error("html");
        const doc = new DOMParser().parseFromString(await res.text(), "text/html");
        const next = doc.querySelector("section.account");
        if (!next) {
          location.assign(res.url || "/account");
          return;
        }
        const notice = next.querySelector(".toast-src")?.textContent.trim() || "";
        next.querySelectorAll(".toast-src").forEach((el) => el.remove());
        const name = next.querySelector(".account-id")?.firstChild?.textContent.trim();
        const nextEl = document.importNode(next, true);
        // The page-load reveal hides any main child without .in; the fresh section skips it.
        nextEl.classList.add("in", "settled");
        account.replaceWith(nextEl);
        if (name) document.querySelectorAll(".account-name").forEach((el) => (el.textContent = name));
        history.replaceState(null, "", "/account");
        if (notice) showToast(notice);
      } catch {
        account.removeAttribute("aria-busy");
        if (button) button.disabled = false;
        form.submit();
      }
    });
  }

  // Recovery codes download as a plain text file.
  const download = document.querySelector("[data-download-codes]");
  if (download) {
    download.addEventListener("click", (e) => {
      const list = document.getElementById("recovery-codes");
      if (!list) return;
      e.preventDefault();
      const text = [...list.querySelectorAll("li")].map((li) => li.textContent.trim()).join("\n") + "\n";
      const a = document.createElement("a");
      a.href = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
      a.download = "recovery-codes.txt";
      a.click();
      URL.revokeObjectURL(a.href);
    });
  }
})();
