// Runs in a world of its own in the page: the page cannot replace the functions
// used here. What it returns is still the word of the page.
(function (most, parts, tall) {
  const root = document.documentElement, width = root.clientWidth, height = root.clientHeight;
  const out = { width, full: Math.max(root.scrollWidth, document.body ? document.body.scrollWidth : 0), height: root.scrollHeight,
    title: document.title, url: location.href, viewport: !!document.querySelector("meta[name=viewport i]"),
    wide: [], away: [], cut: [], short: [], broken: [], login: false, empty: true, many: false, parts: [] };
  const short = (s) => (s || "").replace(/\s+/g, " ").trim().slice(0, 80);
  const label = (el) => {
    let name = el.localName;
    if (el.id) name += "#" + el.id;
    else if (typeof el.className === "string" && el.className.trim()) name += "." + el.className.trim().split(/\s+/)[0];
    return { name: name.slice(0, 60), text: short(el.getAttribute("aria-label") || el.innerText || el.getAttribute("alt") || el.getAttribute("placeholder")) };
  };
  const styles = new Map();
  const style = (el) => { let s = styles.get(el); if (!s) styles.set(el, (s = getComputedStyle(el))); return s; };
  const parent = (el) => el.assignedSlot || el.parentElement || (el.getRootNode() instanceof ShadowRoot ? el.getRootNode().host : null);
  const scrolls = (v) => v === "auto" || v === "scroll", hides = (v) => v === "hidden" || v === "clip";
  const shown = (el) => el.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && !el.closest("[aria-hidden=true],[inert]");
  // around looks at the boxes around an element: whether one of them scrolls
  // sideways, clips it completely, or takes it out of the normal flow.
  const around = (el, box) => {
    const r = { scroll: false, gone: false, placed: false };
    for (let e = el; e && e !== document.body && e !== root; e = parent(e)) {
      const s = style(e);
      if (s.position === "fixed" || s.position === "absolute" || s.transform !== "none" || s.translate !== "none") r.placed = true;
      if (e === el) continue;
      const b = e.getBoundingClientRect();
      if (scrolls(s.overflowX) && e.scrollWidth > e.clientWidth) r.scroll = true;
      if (hides(s.overflowX) && (box.left >= b.right - 1 || box.right <= b.left + 1)) r.gone = true;
      if (hides(s.overflowY) && (box.top >= b.bottom - 1 || box.bottom <= b.top + 1)) r.gone = true;
    }
    return r;
  };
  const control = (el) => el.matches("a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=tab],[onclick]");
  const sideways = out.full > width + 1, wide = new Set();
  const add = (list, what) => { if (list.length < most) list.push(what); else out.many = true; };
  let seen = 0;
  const visit = (el) => {
    if (++seen > 20000) { out.many = true; return; }
    if (el.localName === "script" || el.localName === "style" || !shown(el)) {
      // A child of an invisible element can be visible again.
      if (style(el).display === "none" || el.closest("[aria-hidden=true],[inert]")) return;
    } else {
      const b = el.getBoundingClientRect();
      if (b.width >= 8 && b.height >= 8 && b.top < tall && el !== document.body && !el.ownerSVGElement && out.parts.length < parts) {
        const { name, text } = label(el);
        out.parts.push({ element: el.localName, name: name.slice(el.localName.length), text, x: Math.round(b.left), y: Math.round(b.top + scrollY), width: Math.round(b.width), height: Math.round(b.height) });
      }
      if (b.width > 1 && b.height > 1) {
        if (el.matches("input[type=password]")) out.login = true;
        if (/^(img|svg|canvas|video|iframe|input|button)$/.test(el.localName)) out.empty = false;
        if (el.localName === "img" && el.complete && !el.naturalWidth && el.currentSrc) add(out.broken, { ...label(el), url: el.currentSrc.slice(0, 200) });
        const right = b.right > width + 1, left = b.left < -1 && b.right > 1;
        if (right || left) {
          const a = around(el, b), beyond = b.left >= width - 1;
          const inside = [...wide].some((w) => w.contains(el));
          if (!a.scroll && !a.gone && !(beyond && a.placed && !sideways)) {
            const item = { ...label(el), left: Math.round(b.left), right: Math.round(b.right) };
            // A control counts when its middle cannot be seen.
            if (control(el) && (b.left + b.right) / 2 >= width) add(out.away, item);
            else if (!inside) add(out.wide, item);
            if (!inside) wide.add(el);
          }
        }
      }
      for (const n of el.childNodes) if (n.nodeType === 3 && n.data.trim()) text(el, n);
    }
    for (const c of (el.shadowRoot || el).children) visit(c);
    if (el.shadowRoot) for (const c of el.children) visit(c);
  };
  const text = (el, node) => {
    const range = document.createRange();
    range.selectNodeContents(node);
    const t = range.getBoundingClientRect();
    if (t.width < 1 || t.height < 1) return;
    out.empty = false;
    const line = parseFloat(style(el).fontSize) || 16;
    for (let e = el, sx = false, sy = false; e && e !== document.body && e !== root; e = parent(e)) {
      const s = style(e), b = e.getBoundingClientRect();
      sx = sx || scrolls(s.overflowX); sy = sy || scrolls(s.overflowY);
      if (b.width <= 2 || b.height <= 2) { if (hides(s.overflowX)) return; continue; }
      const x = !sx && hides(s.overflowX) && (t.right > b.right + 2 || t.left < b.left - 2);
      const y = !sy && hides(s.overflowY) && t.bottom > b.bottom + line * 0.4;
      if (!x && !y) continue;
      if (t.left >= b.right || t.right <= b.left || t.top >= b.bottom || t.bottom <= b.top) return; // closed on purpose
      const meant = s.textOverflow === "ellipsis" || s.webkitLineClamp !== "none" && s.webkitLineClamp !== "";
      add(meant ? out.short : out.cut, { ...label(e), text: short(node.data), way: x ? "sideways" : "below" });
      return;
    }
  };
  if (document.body) visit(document.body);
  return out;
})
