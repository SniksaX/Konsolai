// The browser side of follow.ts: it listens to the chat and moves it.
import * as React from "react";
import { createFollowState, goesToEnd, innerTakes, keptTop, keyMove, leavesMore, nextFollow, placeOf, shiftOf, wheelMove } from "./follow";
import type { Block, FollowEvent, Move, Place, ScrollBox } from "./follow";
import type { ReadingPlace } from "./spots";

/** Where the reader was on a page, also on an earlier visit. */
export interface Keeper {
  readonly read: (page: string) => ReadingPlace | null;
  readonly keep: (page: string, place: ReadingPlace | null) => void;
}

const KEEP_AFTER = 300;

function readingPlace(log: Element, place: Place): ReadingPlace | null {
  const turn = place.blocks[0];
  const seq = turn?.block instanceof HTMLElement ? Number(turn.block.dataset["seq"] ?? "") : 0;
  return turn === undefined || !(seq > 0) ? null : { seq, into: Math.round(log.scrollTop - turn.at) };
}

export interface Follow {
  /** The ref of the scroller. */
  readonly ref: (node: HTMLDivElement | null) => void;
  /** There is something below that the reader does not see and the chat does not follow. */
  readonly behind: boolean;
  /** Goes to the end and follows from there. */
  readonly follow: () => void;
}

function boxOf(node: Element): ScrollBox {
  return { top: node.scrollTop, view: node.clientHeight, height: node.scrollHeight };
}

function scrolls(block: Block): boolean {
  if (!(block instanceof Element) || block.scrollHeight <= block.clientHeight) {
    return false;
  }
  const overflow = getComputedStyle(block).overflowY;
  return overflow === "auto" || overflow === "scroll";
}

/** The scrollers between the element of an event and the chat. */
function innerScrollers(target: EventTarget | null, log: Element): ScrollBox[] {
  const found: ScrollBox[] = [];
  for (let node = target instanceof Element ? target : null; node !== null && node !== log; node = node.parentElement) {
    if (scrolls(node)) {
      found.push(boxOf(node));
    }
  }
  return found;
}

/** keyScrolls is true when a key that was pressed here moves the chat. */
function keyScrolls(event: KeyboardEvent, log: Element): boolean {
  const target = event.target;
  if (event.defaultPrevented || !(target instanceof Element)) {
    return false;
  }
  if (target === document.body) {
    // Without a focus the browser moves what was clicked last.
    return log.contains(document.getSelection()?.anchorNode ?? null);
  }
  if (!log.contains(target) || target.closest("input, textarea, select, [contenteditable]") !== null) {
    return false;
  }
  return event.key !== " " || target.closest("button, summary") === null;
}

/**
 * useFollow keeps the chat at its end while the reader is there. After any move
 * up it leaves the reader alone, and keeps the place when content above changes.
 * page: another session, or the view of an agent, starts where the keeper says,
 * else at its end.
 */
export function useFollow(page: string, keeper: Keeper | null = null): Follow {
  const [log, setLog] = React.useState<HTMLDivElement | null>(null);
  const [behind, setBehind] = React.useState(false);
  const state = React.useRef(createFollowState());
  const place = React.useRef<Place | null>(null);
  const keeperRef = React.useRef(keeper);
  keeperRef.current = keeper;
  const pageRef = React.useRef(page);
  const keeping = React.useRef<{ readonly timer: number; readonly now: () => void } | null>(null);
  const keepSoon = React.useCallback((reading: ReadingPlace | null): void => {
    const on = pageRef.current;
    if (keeping.current !== null) {
      window.clearTimeout(keeping.current.timer);
    }
    const now = (): void => {
      keeping.current = null;
      keeperRef.current?.keep(on, reading);
    };
    keeping.current = { timer: window.setTimeout(now, KEEP_AFTER), now };
  }, []);

  const apply = React.useCallback(
    (event: FollowEvent): void => {
      if (log === null) {
        return;
      }
      const box = boxOf(log);
      let next = nextFollow(state.current, event, box);
      if (goesToEnd(next, box)) {
        log.scrollTop = log.scrollHeight;
        next = nextFollow(next, "placed", boxOf(log));
      }
      state.current = next;
      place.current = next.following ? null : placeOf(log, scrolls);
      if (keeperRef.current !== null && event !== "placed") {
        keepSoon(place.current === null ? null : readingPlace(log, place.current));
      }
      setBehind(leavesMore(next));
    },
    [log, keepSoon],
  );

  React.useLayoutEffect(() => {
    if (keeping.current !== null) {
      window.clearTimeout(keeping.current.timer);
      keeping.current.now();
    }
    pageRef.current = page;
    const kept = log === null ? null : (keeperRef.current?.read(page) ?? null);
    const turn = kept === null ? null : (log?.querySelector<HTMLElement>(`.turn[data-seq="${kept.seq}"]`) ?? null);
    if (log === null || kept === null || turn === null) {
      apply("follow");
      return;
    }
    state.current = { ...createFollowState(), following: false };
    log.scrollTop += turn.getBoundingClientRect().top - log.getBoundingClientRect().top + kept.into;
    apply("placed");
  }, [apply, page]);

  React.useEffect(() => {
    const now = (): void => keeping.current?.now();
    window.addEventListener("pagehide", now);
    return () => {
      window.removeEventListener("pagehide", now);
      now();
    };
  }, []);

  React.useEffect(() => {
    if (log === null) {
      return undefined;
    }
    const changed = (): void => {
      const shift = place.current === null ? 0 : shiftOf(log, place.current);
      if (Math.abs(shift) >= 0.5) {
        log.scrollTop = keptTop(state.current, boxOf(log), shift);
        apply("placed");
      } else {
        apply("seen");
      }
    };
    const moves = (event: Event, move: Move | null): void => {
      if (move !== null && !innerTakes(innerScrollers(event.target, log), move)) {
        apply(move);
      }
    };
    let finger = { x: 0, y: 0 };
    const listening = new AbortController();
    const quiet = { passive: true, signal: listening.signal };
    log.addEventListener("scroll", () => apply("seen"), quiet);
    // The reader's own events come before the page moves. Without them, new
    // text could take the page back to the end in between.
    log.addEventListener("wheel", (event) => moves(event, wheelMove(event)), quiet);
    log.addEventListener(
      "touchstart",
      (event) => {
        finger = { x: event.touches[0]?.clientX ?? 0, y: event.touches[0]?.clientY ?? 0 };
      },
      quiet,
    );
    log.addEventListener(
      "touchmove",
      (event) => {
        const touch = event.touches[0];
        if (touch === undefined || event.touches.length > 1) {
          return;
        }
        // A finger that goes down moves the page up, the other way than a wheel.
        const by = { deltaX: finger.x - touch.clientX, deltaY: finger.y - touch.clientY, ctrlKey: false, shiftKey: false };
        finger = { x: touch.clientX, y: touch.clientY };
        moves(event, wheelMove(by));
      },
      quiet,
    );
    document.addEventListener(
      "keydown",
      (event) => {
        if (keyScrolls(event, log)) {
          moves(event, keyMove(event));
        }
      },
      quiet,
    );
    // A press on the scroller itself, not on its content, is the scroll bar.
    log.addEventListener(
      "pointerdown",
      (event) => {
        if (event.target === log) {
          apply("hold");
        }
      },
      quiet,
    );
    const release = (): void => {
      if (state.current.held) {
        apply("release");
      }
    };
    window.addEventListener("pointerup", release, quiet);
    window.addEventListener("pointercancel", release, quiet);
    window.addEventListener("blur", release, quiet);
    // Some browsers do not tell when the scroll bar is let go.
    window.addEventListener(
      "pointermove",
      (event) => {
        if (event.buttons === 0) {
          release();
        }
      },
      quiet,
    );

    const content = new MutationObserver(changed);
    content.observe(log, { childList: true, subtree: true, characterData: true });
    // The log gets lower when a question opens under it.
    const size = new ResizeObserver(changed);
    size.observe(log);
    return () => {
      listening.abort();
      content.disconnect();
      size.disconnect();
    };
  }, [log, apply]);

  const follow = React.useCallback((): void => {
    apply("follow");
  }, [apply]);
  return { ref: setLog, behind, follow };
}
