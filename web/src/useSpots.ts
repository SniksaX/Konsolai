// The browser side of spots.ts: Back and Forward go through the places of the page.
import * as React from "react";
import { addressOf, placeAt, readSpot, stepOf } from "./spots";
import type { Spot } from "./spots";

/** What the page says after each render. */
export interface Spots {
  /** null while the page is on its way. */
  readonly spot: Spot | null;
  /** Brings a place back; first: the one before a reload. */
  readonly go: (spot: Spot, first: boolean) => void;
  /** Closes what lies over the page, and says whether there was something. */
  readonly closeOver: () => boolean;
}

export const NO_SPOTS: Spots = { spot: null, go: () => undefined, closeOver: () => false };

/**
 * useSpots writes each place into the history of the browser, and brings it back.
 * What it returns says that the page goes to the next place by itself.
 */
export function useSpots(page: { readonly current: Spots }): () => void {
  const last = React.useRef<Spot | null>(null);
  const quiet = React.useRef(false);
  React.useEffect(() => {
    const spot = page.current.spot;
    if (spot === null) {
      return;
    }
    if (last.current === null) {
      // After a reload the history knows the place, and for a link its address does.
      const before = readSpot(window.history.state) ?? placeAt(window.location.pathname, spot);
      if (before !== null && before.session === spot.session && before.side === spot.side) {
        last.current = before;
        quiet.current = true;
        page.current.go(before, true);
        return;
      }
    }
    const step = stepOf(last.current, spot, quiet.current);
    quiet.current = false;
    if (step === "none") {
      return;
    }
    last.current = spot;
    // Nothing loads again: only the address of the place changes.
    if (step === "push") {
      window.history.pushState({ konsolai: spot }, "", addressOf(spot));
    } else {
      window.history.replaceState({ konsolai: spot }, "", addressOf(spot));
    }
  });
  React.useEffect(() => {
    const back = (event: PopStateEvent): void => {
      if (last.current !== null && page.current.closeOver()) {
        window.history.pushState({ konsolai: last.current }, "", addressOf(last.current));
        return;
      }
      const there = readSpot(event.state);
      if (there !== null) {
        last.current = there;
        quiet.current = true;
        page.current.go(there, false);
      }
    };
    window.addEventListener("popstate", back);
    return () => window.removeEventListener("popstate", back);
  }, [page]);
  return React.useCallback(() => {
    quiet.current = true;
  }, []);
}
