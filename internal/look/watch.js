// Runs in every document and frame before the page, in the same world of its own
// as page.js. It tells every text that the page had at any time, also one that
// is gone again when the picture is taken.
(function (tell, most) {
  const names = ["value", "placeholder", "label", "alt", "title", "aria-label"], told = new Set();
  let size = 0;
  const say = (words) => {
    const text = words.join("\n");
    if (size > most || !text.trim() || told.has(text)) return;
    size += text.length;
    told.add(text);
    tell(size > most ? "" : text); // nothing means: too much to follow
  };
  const quiet = (n) => n && (n.localName === "script" || n.localName === "style");
  const from = (node, words, done) => {
    if (done.has(node)) return;
    done.add(node);
    if (node.nodeType === 3) { if (!quiet(node.parentNode)) words.push(node.data); return; }
    if (node.nodeType !== 1 && node.nodeType !== 11 || quiet(node)) return;
    if (node.nodeType === 1) for (const a of names) if (node.hasAttribute(a)) words.push(node.getAttribute(a));
    for (const part of [node, node.shadowRoot, node.localName === "template" && node.content]) {
      if (part) for (let c = part.firstChild; c; c = c.nextSibling) from(c, words, done);
    }
  };
  new MutationObserver((list) => {
    if (size > most) return;
    const words = [], done = new Set();
    for (const m of list) {
      if (m.type === "childList") for (const n of [...m.addedNodes, ...m.removedNodes]) from(n, words, done);
      else if (m.type === "attributes") words.push(m.oldValue || "", m.target.getAttribute(m.attributeName) || "");
      else if (!quiet(m.target.parentNode)) words.push(m.oldValue || "", m.target.data);
    }
    say(words);
  }).observe(document, { subtree: true, childList: true, characterData: true, characterDataOldValue: true, attributes: true, attributeOldValue: true, attributeFilter: names });
  // Text that only the style has, also in the steps of an animation.
  addEventListener("load", () => {
    const words = [];
    const rules = (list) => { for (const r of list) { if (r.style && r.style.content) words.push(r.style.content); if (r.cssRules) rules(r.cssRules); } };
    for (const s of [...document.styleSheets, ...document.adoptedStyleSheets]) try { rules(s.cssRules); } catch { /* of another address */ }
    say(words);
  });
})
