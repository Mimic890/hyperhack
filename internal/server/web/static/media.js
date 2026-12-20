// Images fade in once decoded, so a cover or a photo never pops into an empty box.
// Size comes from the HTML attributes, so the layout stands still while they load.
(() => {
  const show = (img) => img.classList.add("in");
  for (const img of document.querySelectorAll(".banner img, .featured img, .prose img")) {
    if (img.complete && img.naturalWidth > 0) continue;
    img.classList.add("media");
    img.addEventListener("load", () => show(img), { once: true });
    img.addEventListener("error", () => show(img), { once: true });
  }
})();
