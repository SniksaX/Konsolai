// An app beside the chat can take the cursor by itself, for example after it
// loaded again. What the user types for Konsolai must not go there. Nothing lies
// over the app for this: a layer that comes and goes with the pointer takes the
// clicks that are meant for the app.

/** Right after a key for Konsolai the cursor stays here, also when the pointer rests over the app. */
export const TYPING_MS = 400;
/** The browser needs a moment to tell this page of a click in the app. */
export const CLICK_MS = 150;
const TAB_MS = 500;

export interface Moment {
  /** Since the pointer came over the app, or null when it is not there. */
  readonly sinceOver: number | null;
  /** Since the last key in Konsolai, and since a Tab: that one moves the cursor on purpose. */
  readonly sinceKey: number;
  readonly sinceTab: number;
}

/**
 * whoTook says what to do when the app has the cursor: take it back now, look
 * again after CLICK_MS whether the user clicked in the app, or leave it there.
 */
export function whoTook({ sinceOver, sinceKey, sinceTab }: Moment): "app" | "ask" | "user" {
  if (sinceTab <= TAB_MS) {
    return "user";
  }
  // Who goes to the app after the last key is about to click there.
  const types = sinceKey < TYPING_MS && (sinceOver === null || sinceOver > sinceKey);
  return sinceOver === null || types ? "app" : "ask";
}

/** guardFocus keeps the cursor in the field of Konsolai until the user moves it. It returns what ends it. */
export function guardFocus(frame: () => HTMLIFrameElement | null): () => void {
  const fieldOf = (target: unknown): HTMLElement | null => (target instanceof HTMLTextAreaElement || target instanceof HTMLInputElement ? target : null);
  // The cursor can be in the message box before the app comes.
  let field = fieldOf(document.activeElement);
  let over = 0;
  let key = 0;
  let tab = 0;
  const focused = (event: FocusEvent): void => {
    field = fieldOf(event.target);
  };
  const moved = (event: PointerEvent): void => {
    const there = event.target !== null && event.target === frame();
    over = !there ? 0 : over > 0 ? over : Date.now();
  };
  const pressed = (event: KeyboardEvent): void => {
    key = Date.now();
    tab = event.key === "Tab" ? key : 0;
  };
  const left = (): void => {
    if (field === null || document.activeElement !== frame() || !window.matchMedia("(hover: hover)").matches) {
      return;
    }
    const back = field;
    const takeBack = (): void => {
      back.blur();
      window.focus();
      back.focus();
    };
    const now = Date.now();
    const who = whoTook({ sinceOver: over > 0 ? now - over : null, sinceKey: now - key, sinceTab: now - tab });
    if (who === "app") {
      // Only after the browser has given the cursor to the app can it be taken back.
      window.setTimeout(takeBack, 0);
    } else if (who === "ask" && navigator.userActivation !== undefined) {
      // A click in the app counts for this page too, and a script of the app does not.
      window.setTimeout(() => {
        if (document.activeElement === frame() && !navigator.userActivation.isActive) {
          takeBack();
        }
      }, CLICK_MS);
    }
  };
  window.addEventListener("focusin", focused);
  window.addEventListener("pointerover", moved);
  window.addEventListener("pointermove", moved);
  window.addEventListener("keydown", pressed, true);
  // Chromium tells it of the window, Firefox of the field.
  window.addEventListener("blur", left, true);
  return () => {
    window.removeEventListener("focusin", focused);
    window.removeEventListener("pointerover", moved);
    window.removeEventListener("pointermove", moved);
    window.removeEventListener("keydown", pressed, true);
    window.removeEventListener("blur", left, true);
  };
}
