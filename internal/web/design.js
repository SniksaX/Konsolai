// The page around the app. A sheet of glass lies over the frame while the user
// picks, so the click is Konsolai's own and the app does not react to it. The
// app is only asked what is at that point.
(() => {
  "use strict";
  const { app, view } = document.body.dataset;
  const frame = document.getElementById("view");
  const glass = document.getElementById("glass");
  const box = document.getElementById("box");
  const button = document.getElementById("pick");
  const result = document.getElementById("result");
  let next = 0;
  let waiting = null;

  const ask = (event, whole) =>
    new Promise((resolve) => {
      const from = frame.getBoundingClientRect();
      waiting?.resolve(null);
      waiting = { id: ++next, resolve };
      frame.contentWindow.postMessage({ konsolai: "at", id: next, whole, x: event.clientX - from.left, y: event.clientY - from.top }, view);
      setTimeout(resolve, 1500, undefined);
    });

  window.addEventListener("message", (event) => {
    if (event.origin !== view || event.source !== frame.contentWindow || waiting === null || event.data?.id !== waiting.id) {
      return;
    }
    waiting.resolve(event.data.konsolai === "element" ? event.data : null);
    waiting = null;
  });

  const setPicking = (on) => {
    glass.hidden = !on;
    box.hidden = true;
    button.setAttribute("aria-pressed", String(on));
  };
  button.addEventListener("click", () => setPicking(glass.hidden));
  window.addEventListener("keydown", (event) => {
    if (event.key === "Escape") {
      setPicking(false);
    }
  });
  let busy = false;
  glass.addEventListener("mousemove", (event) => {
    if (busy) {
      return;
    }
    busy = true;
    void ask(event, false).then((found) => {
      busy = false;
      if (Array.isArray(found?.box)) {
        const [left, top, width, height] = found.box.map((n) => (Number.isFinite(n) ? n : 0));
        Object.assign(box.style, { left: `${left}px`, top: `${top}px`, width: `${width}px`, height: `${height}px` });
        box.hidden = false;
      }
    });
  });
  glass.addEventListener("click", (event) => {
    if (!event.isTrusted) {
      return;
    }
    void ask(event, true).then(async (found) => {
      setPicking(false);
      if (!found) {
        result.textContent = found === undefined ? "The app did not answer. It may not allow the script of Konsolai." : "There is nothing at this point.";
        return;
      }
      const { tag, text, selector, components, clues } = found;
      const answer = await fetch(`/api/design/${app}/pick`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ tag, text, selector, components, clues }) });
      const got = await answer.json();
      const { place } = got;
      result.textContent = !answer.ok ? "Konsolai could not read the answer." : place === null ? `<${got.tag}> ${got.selector}: ${got.why}` : `<${got.tag}> ${place.file}:${place.line}${place.outer ? " (what is around it)" : ""}\n${place.code}`;
      result.dataset.got = JSON.stringify(got);
    });
  });
})();
