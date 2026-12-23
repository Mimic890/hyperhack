// The featured cover on a phone keeps the photo's proportions at the height of the card
// (CSS can stretch it or fix a width, not both). It only gets narrower, and cropped a
// little, when the text beside it would not fit. The desktop width is set in CSS.
(() => {
  const card = document.querySelector(".featured");
  const img = card && card.querySelector("img");
  if (!img) return;
  const narrow = matchMedia("(max-width: 640px)");

  const fit = () => {
    img.style.removeProperty("width");
    if (!narrow.matches) return;
    const h = card.getBoundingClientRect().height;
    const ratio = img.naturalWidth / img.naturalHeight;
    if (!h || !ratio) return;
    img.style.width = Math.floor(Math.min(h * ratio, card.clientWidth * 0.45)) + "px";
  };

  if (img.complete && img.naturalWidth) fit();
  else img.addEventListener("load", fit, { once: true });
  addEventListener("resize", fit);
})();
