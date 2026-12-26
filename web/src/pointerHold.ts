// Between the press and the release of the mouse button nothing may move or be
// built again: the browser makes no click when the element of the press is gone,
// or when another one lies there. So the updates of a running turn wait until the
// button is up, and so do the answers of the server.

/** A button that is held longer selects text, and the turn goes on. */
const MOST_MS = 1000;
/** The click comes right after the release. What it does is drawn first. */
const AFTER_MS = 40;

export interface PointerHold {
  /** Runs now, or after the release. The order stays. waited says which. */
  readonly run: (update: (waited: boolean) => void) => void;
}

type Listens = Pick<Window, "addEventListener" | "setTimeout" | "clearTimeout">;

export function createPointerHold(page: Listens): PointerHold {
  let held = false;
  let timer = 0;
  let waiting: ((waited: boolean) => void)[] = [];
  const flush = (): void => {
    held = false;
    const updates = waiting;
    waiting = [];
    for (const update of updates) {
      update(true);
    }
  };
  const flushIn = (ms: number): void => {
    page.clearTimeout(timer);
    timer = page.setTimeout(flush, ms);
  };
  page.addEventListener(
    "pointerdown",
    () => {
      held = true;
      flushIn(MOST_MS);
    },
    true,
  );
  const over = (ms: number) => (): void => {
    if (held) {
      flushIn(ms);
    }
  };
  page.addEventListener("pointerup", over(AFTER_MS), true);
  page.addEventListener("pointercancel", over(0), true);
  return {
    run: (update) => {
      if (held) {
        waiting.push(update);
      } else {
        update(false);
      }
    },
  };
}

let hold: PointerHold | null = null;

/** afterPress is the one of this page. */
export function afterPress(update: (waited: boolean) => void): void {
  if (hold === null) {
    if (typeof window === "undefined" || typeof window.addEventListener !== "function") {
      update(false);
      return;
    }
    hold = createPointerHold(window);
  }
  hold.run(update);
}

/** released is done when no mouse button is down. */
export function released(): Promise<void> {
  return new Promise((resolve) => afterPress(() => resolve()));
}
