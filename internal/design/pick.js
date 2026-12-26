// Runs first in the page of the app. It answers one question of Konsolai's page:
// which element is at this point, and where does it come from? It never acts by
// itself. The app shares this window and can change every answer, so Konsolai
// treats them as text from a stranger.
(() => {
  "use strict";
  const PAGE = "KONSOLAI_PAGE";
  const MARK = "data-konsolai-tag";
  if (window.parent === window) {
    return;
  }
  const made = new WeakMap(); // element -> Error, where a script made it
  const filled = new WeakMap(); // element -> Error, where a script wrote its content

  const wrap = (owner, name, note) => {
    const old = owner[name];
    if (typeof old === "function") {
      owner[name] = function (...args) {
        const result = old.apply(this, args);
        note(this, result);
        return result;
      };
    }
  };
  for (const name of ["createElement", "createElementNS"]) {
    wrap(Document.prototype, name, (_, element) => made.set(element, new Error()));
  }
  wrap(Element.prototype, "insertAdjacentHTML", (element) => filled.set(element, new Error()));
  for (const name of ["innerHTML", "outerHTML"]) {
    const old = Object.getOwnPropertyDescriptor(Element.prototype, name);
    Object.defineProperty(Element.prototype, name, {
      ...old,
      set(value) {
        const around = name === "innerHTML" ? this : this.parentElement;
        old.set.call(this, value);
        if (around !== null) {
          filled.set(around, new Error());
        }
      },
    });
  }

  // Chrome: "at App (http://host/src/App.tsx:3:5)". Firefox: "App@http://...:3:5".
  const places = (error) =>
    String(error?.stack ?? "")
      .split("\n")
      .map((line) => /(https?:\/\/[^\s()]+):(\d+):(\d+)\)?$/.exec(line.trim()))
      .filter((m) => m !== null && !m[1].includes("/__konsolai/") && !m[1].includes("/node_modules/") && !m[1].includes("/@"))
      .map((m) => ({ url: m[1], line: Number(m[2]), column: Number(m[3]) }));

  const fiberOf = (element) => {
    const key = Object.keys(element).find((name) => name.startsWith("__reactFiber$"));
    return key === undefined ? null : element[key];
  };
  const nameOf = (fiber) => {
    const type = fiber?.type?.render ?? fiber?.type?.type ?? fiber?.type;
    return typeof type === "function" ? type.displayName || type.name || "" : "";
  };

  // A build for production has neither names nor lines. React says it itself;
  // without React the names of the scripts do.
  let react = null;
  const isBuilt = () => {
    if (react === null) {
      const all = document.getElementsByTagName("*");
      for (let i = 0; i < Math.min(all.length, 400) && react === null; i++) {
        const fiber = fiberOf(all[i]);
        react = fiber === null ? null : "_debugOwner" in fiber ? "dev" : "built";
      }
    }
    if (react !== null) {
      return react === "built";
    }
    const scripts = [...document.scripts].map((script) => script.src).filter((src) => src.startsWith(location.origin));
    return !scripts.some((src) => src.includes("/@vite/")) && scripts.some((src) => /[-.][A-Za-z0-9_-]{8,}\.js$/.test(src));
  };

  // The component whose outermost element this is.
  const componentOf = (element) => {
    for (let f = fiberOf(element)?.return; f && typeof f.type !== "string"; f = f.return) {
      const name = nameOf(f);
      if (name !== "" && !isBuilt()) {
        return name;
      }
    }
    return "";
  };
  const wordsOf = (element, most) => {
    const list = [];
    const walk = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    for (let size = 0; size < most && walk.nextNode(); ) {
      const text = walk.currentNode.data.trim().replace(/\s+/g, " ");
      if (text !== "" && !/^(SCRIPT|STYLE)$/.test(walk.currentNode.parentElement?.tagName ?? "")) {
        list.push(text);
        size += text.length;
      }
    }
    return list;
  };
  // Classes that say how something looks say nothing about what it is.
  const look = /[:[\]/%]|^-|^(css|sc|jsx|svelte)-|^(flex|grid|block|inline|hidden|relative|absolute|fixed|sticky|container|truncate|rounded|border|shadow|underline|italic|antialiased)$|^(p|m|w|h|px|py|pt|pb|pl|pr|mx|my|mt|mb|ml|mr|gap|text|bg|font|flex|grid|items|justify|self|space|rounded|border|shadow|min|max|z|top|left|right|bottom|inset|overflow|leading|tracking|opacity|transition|duration|is|has)-/;
  const classOf = (element) => {
    for (const name of element.classList) {
      const plain = /^_([A-Za-z][A-Za-z-]*)_/.exec(name)?.[1] ?? /^[A-Z][A-Za-z]*_([a-z][A-Za-z-]*)__/.exec(name)?.[1] ?? name;
      if (!look.test(plain) && /^[A-Za-z][A-Za-z_-]*$/.test(plain)) {
        const words = plain.replace(/[-_]+/g, " ").trim();
        return words.charAt(0).toUpperCase() + words.slice(1);
      }
    }
    return "";
  };
  const ACTS = "button,a,label,summary,[role=button],[role=tab],[role=menuitem]";
  // A short name for the user: never all the text of what is inside.
  const labelOf = (element) => {
    const said = componentOf(element) || element.getAttribute("aria-label") || element.getAttribute("alt") || element.getAttribute("placeholder") || element.getAttribute("title");
    if (said) {
      return said;
    }
    if (element.matches(ACTS) || element.childElementCount === 0) {
      const text = wordsOf(element, 40).find((part) => part.length > 1);
      if (text !== undefined) {
        return text.length > 40 ? `${text.slice(0, 39)}\u2026` : text;
      }
    }
    return classOf(element) || element.id || element.tagName.toLowerCase();
  };

  // The smallest element that means something to the user: not a part of a
  // drawing, not a piece of the text of a button.
  const usefulOf = (element) => {
    let at = element;
    for (let svg = at.closest("svg"); svg !== null; svg = svg.parentElement?.closest("svg") ?? null) {
      at = svg;
    }
    const button = at.closest(ACTS);
    if (button !== null && at !== button) {
      const alone = at.tagName.toLowerCase() === "svg" && wordsOf(button, 1).length === 0;
      if (alone || /^(SPAN|B|I|EM|STRONG|SMALL|KBD|BR|CODE)$/.test(at.tagName)) {
        return button;
      }
    }
    return at;
  };
  const NEAR = 12;
  // Between two elements the point is on what is around both. The user means the
  // closer one.
  const nearOf = (element, x, y) => {
    for (let at = element; ; ) {
      let best = null;
      let least = NEAR;
      for (const child of at.children) {
        const box = child.getBoundingClientRect();
        const far = Math.hypot(Math.max(box.left - x, 0, x - box.right), Math.max(box.top - y, 0, y - box.bottom));
        if (box.width > 0 && box.height > 0 && far <= least && getComputedStyle(child).visibility !== "hidden") {
          [best, least] = [child, far];
        }
      }
      if (best === null || at instanceof SVGElement) {
        return at;
      }
      at = best;
    }
  };
  const same = (a, b) => ["left", "top", "right", "bottom"].every((side) => Math.abs(a[side] - b[side]) < 3);
  // What is around it, the closest first. A wrapper that adds nothing is left out.
  const aroundOf = (element) => {
    const list = [];
    let box = element.getBoundingClientRect();
    for (let at = element.parentElement; at !== null && at !== document.body && at !== document.documentElement && list.length < 5; at = at.parentElement) {
      const next = at.getBoundingClientRect();
      if (at.id !== "root" && (!same(box, next) || componentOf(at) !== "")) {
        list.push(at);
        box = next;
      }
    }
    return list;
  };

  const cluesOf = (element) => {
    const clues = [];
    const components = [];
    for (let at = element; at instanceof Element && clues.length < 50; at = at.parentElement) {
      const add = (clue, outer = at !== element) => clues.push(outer ? { ...clue, outer } : clue);
      const fiber = fiberOf(at);
      for (let f = fiber, n = 0; f && n < 20; f = f._debugOwner, n++) {
        // An owner is the component around it, not the element itself.
        const outer = at !== element || n > 0;
        if (f._debugSource?.fileName) { // React 18 and before
          add({ file: String(f._debugSource.fileName), line: Number(f._debugSource.lineNumber) || 0, how: "react" }, outer);
        }
        for (const place of places(f._debugStack)) { // React 19
          add({ ...place, how: "react" }, outer);
        }
        const name = nameOf(f);
        if (at === element && name !== "") {
          components.push(name);
        }
      }
      if (fiber === null) {
        for (const place of places(made.get(at))) {
          add({ ...place, how: "script" });
        }
        // The page that a framework or a build fills is not where the element is from.
        if (at.hasAttribute(MARK) && (at === element || fiberOf(element) === null && !isBuilt())) {
          add({ url: location.href, tag: Number(at.getAttribute(MARK)), how: "html" });
        }
        for (const place of places(filled.get(at.parentElement))) {
          add({ ...place, how: "script" });
        }
      }
    }
    return { clues, components };
  };

  const selectorOf = (element) => {
    const parts = [];
    for (let at = element; at instanceof Element && parts.length < 6; at = at.parentElement) {
      if (at.id !== "") {
        parts.unshift(`#${CSS.escape(at.id)}`);
        break;
      }
      const same = at.parentElement === null ? [] : [...at.parentElement.children].filter((other) => other.tagName === at.tagName);
      parts.unshift(at.tagName.toLowerCase() + (same.length > 1 ? `:nth-of-type(${same.indexOf(at) + 1})` : ""));
    }
    return parts.join(" > ");
  };

  // Also inside open shadow roots.
  const elementAt = (x, y) => {
    let found = document.elementFromPoint(x, y);
    while (found?.shadowRoot?.elementFromPoint(x, y) && found.shadowRoot.elementFromPoint(x, y) !== found) {
      found = found.shadowRoot.elementFromPoint(x, y);
    }
    return found;
  };

  // The last picked element and what is around it, for the choice of a parent.
  let kept = [];
  window.addEventListener("message", (event) => {
    const ask = event.data;
    if (event.origin !== PAGE || event.source !== window.parent || !["at", "up", "about"].includes(ask?.konsolai)) {
      return;
    }
    event.stopImmediatePropagation();
    const say = (answer) => window.parent.postMessage({ id: ask.id, built: isBuilt(), ...answer }, PAGE);
    if (ask.konsolai === "about") {
      say({ konsolai: "about" });
      return;
    }
    let element = null;
    if (ask.konsolai === "up") {
      element = kept[Number(ask.up)] ?? null;
    } else {
      const [x, y] = [Number(ask.x), Number(ask.y)];
      const hit = elementAt(x, y);
      element = hit === null ? null : usefulOf(nearOf(hit, x, y));
      if (ask.whole === true) {
        kept = element === null ? [] : [element, ...aroundOf(element)];
      }
    }
    if (element === null || !element.isConnected) {
      say({ konsolai: "none" });
      return;
    }
    const box = element.getBoundingClientRect();
    const answer = { konsolai: "element", box: [box.left, box.top, box.width, box.height], tag: element.tagName.toLowerCase(), name: labelOf(element) };
    if (ask.whole === true) {
      Object.assign(answer, cluesOf(element), { selector: selectorOf(element), text: wordsOf(element, 120).join(" ").slice(0, 120), names: kept.map(labelOf) });
    }
    say(answer);
  });
})();
