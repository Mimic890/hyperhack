// The language form still posts to /prefs. Intercept it so the button shows the
// wait at once, the request stays one round trip, and the page reloads with the
// new cookie instead of sitting through a plain navigation with no feedback.
(() => {
  const form = document.querySelector('form.prefs button[name="lang"]')?.closest("form");
  if (!form) return;
  const toggle = form.querySelector(".lang-toggle");

  const restore = (buttons) => {
    for (const b of buttons) b.disabled = false;
    form.removeAttribute("aria-busy");
    if (toggle) toggle.removeAttribute("aria-busy");
  };

  form.addEventListener("submit", (e) => {
    if (e.defaultPrevented) return;
    const submitter = e.submitter;
    if (!submitter || submitter.name !== "lang") return;
    e.preventDefault();
    if (form.getAttribute("aria-busy") === "true") return;

    const body = new URLSearchParams();
    for (const [k, v] of new FormData(form)) body.append(k, v);
    body.set("lang", submitter.value);

    const buttons = [...form.querySelectorAll("button")];
    for (const b of buttons) b.disabled = true;
    form.setAttribute("aria-busy", "true");
    if (toggle) toggle.setAttribute("aria-busy", "true");

    const fail = () => restore(buttons);
    fetch(form.action, { method: "POST", body, credentials: "same-origin", redirect: "manual" }).then((res) => {
      // A manual redirect is opaque in some browsers; any redirect or 2xx means the cookie is set.
      if (res.type === "opaqueredirect" || res.ok || (res.status >= 300 && res.status < 400)) {
        location.reload();
        return;
      }
      fail();
    }, fail);
  });
})();
