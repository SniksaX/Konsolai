// How the page of a worker is looked at: its zoom, and moving it with the hand.
import * as React from "react";

import { nextZoom } from "./memberPage";
import type { DesignTool } from "./components/DesignBar";

export interface Stage {
  readonly stage: { current: HTMLDivElement | null };
  /** null: as wide as there is room. */
  readonly zoom: number | null;
  /** What is shown now. */
  readonly shown: number;
  readonly setZoom: (zoom: number | null) => void;
  readonly tool: DesignTool;
  readonly setTool: (tool: DesignTool) => void;
  /** The hand counts now, also while Space is held. */
  readonly moves: boolean;
  readonly onKeyDown: (event: React.KeyboardEvent<HTMLElement>) => void;
  readonly onKeyUp: (event: React.KeyboardEvent<HTMLElement>) => void;
  readonly onPointerDown: (event: React.PointerEvent<HTMLElement>) => void;
}

/** width is that of the screen of the page, 0 without a page. */
export function useStage(width: number): Stage {
  const stage = React.useRef<HTMLDivElement | null>(null);
  const [zoom, setZoom] = React.useState<number | null>(null);
  const [fit, setFit] = React.useState(1);
  const [tool, setTool] = React.useState<DesignTool>("point");
  const [space, setSpace] = React.useState(false);
  const shown = zoom ?? fit;
  const shownRef = React.useRef(shown);
  shownRef.current = shown;
  React.useEffect(() => {
    setZoom(null);
    stage.current?.scrollTo?.(0, 0);
  }, [width]);
  React.useEffect(() => {
    const own = stage.current;
    if (own === null || width <= 0 || typeof ResizeObserver === "undefined") {
      return undefined;
    }
    const measure = (): void => setFit(own.clientWidth > 0 ? Math.min(1, own.clientWidth / width) : 1);
    measure();
    const size = new ResizeObserver(measure);
    size.observe(own);
    // With Ctrl the wheel makes the page larger and not the whole window.
    const wheel = (event: WheelEvent): void => {
      if (event.ctrlKey || event.metaKey) {
        event.preventDefault();
        setZoom(nextZoom(shownRef.current, event.deltaY < 0 ? 1 : -1));
      }
    };
    own.addEventListener("wheel", wheel, { passive: false });
    return () => {
      size.disconnect();
      own.removeEventListener("wheel", wheel);
    };
  }, [width]);
  const moves = tool === "move" || space;
  const writes = (event: React.KeyboardEvent<HTMLElement>): boolean => event.target instanceof Element && event.target.closest("input, textarea, select, button") !== null;
  return {
    stage,
    zoom,
    shown,
    setZoom,
    tool,
    setTool,
    moves,
    onKeyDown: (event) => {
      if (writes(event) || event.ctrlKey || event.metaKey || event.altKey) {
        return;
      }
      const does: Readonly<Record<string, () => void>> = {
        v: () => setTool("point"),
        h: () => setTool("move"),
        "+": () => setZoom(nextZoom(shown, 1)),
        "=": () => setZoom(nextZoom(shown, 1)),
        "-": () => setZoom(nextZoom(shown, -1)),
        "0": () => setZoom(null),
        " ": () => setSpace(true),
      };
      const run = does[event.key.toLowerCase()];
      if (run !== undefined) {
        event.preventDefault();
        event.stopPropagation();
        run();
      }
    },
    onKeyUp: (event) => {
      if (event.key === " ") {
        setSpace(false);
      }
    },
    onPointerDown: (event) => {
      const own = stage.current;
      if (!moves || event.button !== 0 || own === null) {
        return;
      }
      event.preventDefault();
      own.focus({ preventScroll: true });
      const from = { x: event.clientX, y: event.clientY, left: own.scrollLeft, top: own.scrollTop };
      const move = (next: PointerEvent): void => {
        own.scrollLeft = from.left - (next.clientX - from.x);
        own.scrollTop = from.top - (next.clientY - from.y);
      };
      const end = (): void => {
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", end);
        window.removeEventListener("pointercancel", end);
      };
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", end);
      window.addEventListener("pointercancel", end);
    },
  };
}
