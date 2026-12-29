// Admin post editor: the slug follows the title until it is edited by hand,
// an uploaded image lands in the text at the cursor, delete asks first.
(() => {
  const form = document.getElementById("post-form");
  const title = form?.querySelector("input[name=title]");
  const slug = form?.querySelector("input[name=slug]");
  if (title && slug && slug.dataset.auto === "1") {
    const map = {
      а: "a", б: "b", в: "v", г: "g", д: "d", е: "e", ё: "yo", ж: "zh", з: "z", и: "i", й: "y",
      к: "k", л: "l", м: "m", н: "n", о: "o", п: "p", р: "r", с: "s", т: "t", у: "u", ф: "f",
      х: "kh", ц: "ts", ч: "ch", ш: "sh", щ: "shch", ъ: "", ы: "y", ь: "", э: "e", ю: "yu", я: "ya",
    };
    const slugify = (s) => {
      let out = "";
      let dash = false;
      for (const ch of s.toLowerCase()) {
        let t;
        if ((ch >= "a" && ch <= "z") || (ch >= "0" && ch <= "9")) t = ch;
        else if (map[ch] !== undefined) t = map[ch];
        else {
          dash = out.length > 0;
          continue;
        }
        if (t === "") continue;
        if (dash) {
          out += "-";
          dash = false;
        }
        out += t;
      }
      return out.slice(0, 100).replace(/-+$/, "");
    };
    title.addEventListener("input", () => {
      if (slug.dataset.auto === "1") slug.value = slugify(title.value);
    });
    slug.addEventListener("input", () => {
      slug.dataset.auto = "0";
    });
  }

  const upload = document.getElementById("imgform");
  const area = document.getElementById("post-body");
  const status = document.getElementById("upload-status");
  if (upload && area) {
    upload.addEventListener("submit", async (e) => {
      e.preventDefault();
      const file = upload.querySelector("input[name=image]");
      if (!file || !file.files.length) {
        if (status) status.textContent = upload.dataset.missing || "";
        return;
      }
      const button = upload.querySelector("button[type=submit]");
      if (button) button.disabled = true;
      if (status) status.textContent = "";
      try {
        const res = await fetch("/admin/upload?json=1", {
          method: "POST",
          body: new FormData(upload),
          credentials: "same-origin",
        });
        if (!res.ok) throw new Error(String(res.status));
        const data = await res.json();
        const md = "\n" + data.markdown + "\n";
        const start = area.selectionStart ?? area.value.length;
        const end = area.selectionEnd ?? area.value.length;
        area.value = area.value.slice(0, start) + md + area.value.slice(end);
        area.focus();
        area.selectionStart = area.selectionEnd = start + md.length;
        file.value = "";
        if (status) status.textContent = upload.dataset.done || "";
      } catch {
        if (status) status.textContent = upload.dataset.error || "";
      } finally {
        if (button) button.disabled = false;
      }
    });
  }

  const del = document.querySelector("form.editor-delete");
  if (del) {
    del.addEventListener("submit", (e) => {
      if (!window.confirm(del.dataset.confirm || "")) e.preventDefault();
    });
  }
})();
