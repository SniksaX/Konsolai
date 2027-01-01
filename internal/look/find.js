// Finds the element that a step is about, by a selector or by what it shows, brings it
// into view and answers where its middle is. It runs in the world of page.js.
(function (on, focus) {
  const shown = (el) => el.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && el.getBoundingClientRect().width > 0;
  const squeeze = (s) => (s || "").replace(/\s+/g, " ").trim().toLowerCase();
  const says = (el) => squeeze(el.getAttribute("aria-label") || el.innerText || el.value || el.getAttribute("placeholder"));
  let found = [];
  try { found = [...document.querySelectorAll(on)]; } catch { /* words, not a selector */ }
  if (!found.length) {
    const words = squeeze(on);
    const controls = [...document.querySelectorAll("a[href],button,input,select,textarea,summary,label,[role],[onclick],[tabindex]")];
    const all = [...document.querySelectorAll("body *")];
    found = controls.filter((el) => says(el) === words);
    if (!found.length) found = controls.filter((el) => says(el).includes(words));
    // The innermost element with these words.
    if (!found.length) found = all.filter((el) => squeeze(el.innerText).includes(words)).reverse();
  }
  if (!found.length) return { why: "nothing on the page has this selector or these words" };
  const el = found.find(shown);
  if (!el) return { why: "it is on the page, but it is not visible" };
  if (el.disabled) return { why: "it is disabled" };
  el.scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
  if (focus) el.focus({ preventScroll: true });
  const b = el.getBoundingClientRect(), x = b.left + b.width / 2, y = b.top + b.height / 2;
  const top = document.elementFromPoint(x, y);
  if (!top) return { why: "it lies outside the screen" };
  if (!focus && top !== el && !el.contains(top) && !top.contains(el) && !(el.labels && [...el.labels].includes(top))) {
    const name = top.id ? "#" + top.id : typeof top.className === "string" && top.className.trim() ? "." + top.className.trim().split(/\s+/)[0] : "";
    return { why: "something lies over it: " + top.localName + name };
  }
  return { x, y };
})
