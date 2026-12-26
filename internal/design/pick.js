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
        if (at.hasAttribute(MARK)) {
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

  window.addEventListener("message", (event) => {
    const ask = event.data;
    if (event.origin !== PAGE || event.source !== window.parent || ask?.konsolai !== "at") {
      return;
    }
    event.stopImmediatePropagation();
    const element = elementAt(Number(ask.x), Number(ask.y));
    if (element === null) {
      window.parent.postMessage({ konsolai: "none", id: ask.id }, PAGE);
      return;
    }
    const box = element.getBoundingClientRect();
    const answer = { konsolai: "element", id: ask.id, box: [box.left, box.top, box.width, box.height], tag: element.tagName.toLowerCase() };
    if (ask.whole === true) {
      Object.assign(answer, cluesOf(element), { selector: selectorOf(element), text: (element.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 200) });
    }
    window.parent.postMessage(answer, PAGE);
  });
})();
