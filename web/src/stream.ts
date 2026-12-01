// Pure helpers for the event stream. No React and no DOM: the reconnect and
// dedupe rules are unit-tested with node:test and live in one place.

/** How one event-stream connection ended. */
export type StreamEnd = "terminal" | "error" | "unexpected";

export interface ReconnectDecision {
  readonly reconnect: boolean;
  readonly count: number;
}

const TERMINAL_TYPES: ReadonlySet<string> = new Set(["stream_closed", "turn_ended"]);

/** isTerminalType reports an event type that ends a stream for good. */
export function isTerminalType(type: string): boolean {
  return TERMINAL_TYPES.has(type);
}

/**
 * decideReconnect applies the reconnect policy to one finished connection.
 * A terminal end never reconnects. A network error always reconnects and keeps
 * the consecutive count. A clean end without a terminal frame reconnects at
 * most 3 times in a row; the count restarts at 1 when the connection delivered
 * a fresh frame.
 */
export function decideReconnect(end: StreamEnd, previousCount: number, sawFreshFrame: boolean): ReconnectDecision {
  if (end === "terminal") {
    return { reconnect: false, count: 0 };
  }
  if (end === "error") {
    return { reconnect: true, count: previousCount };
  }
  const count = sawFreshFrame ? 1 : previousCount + 1;
  return { reconnect: count <= 3, count };
}

export type Deduper = (id: string | null) => boolean;

/** createDeduper drops repeated SSE ids; a null id always passes. */
export function createDeduper(): Deduper {
  const seen = new Set<string>();
  return (id: string | null): boolean => {
    if (id === null) {
      return true;
    }
    if (seen.has(id)) {
      return false;
    }
    seen.add(id);
    return true;
  };
}

const NOISE_LABELS: ReadonlySet<string> = new Set(["answer", "lookup", "act", "build"]);

// Leading decoration a notice may carry: spaces and the marks a frontend uses
// before an intent label (· ◆ • * > -).
const LEADING_MARKS = /^[\s·◆•*>\-]+/;

/**
 * isNoiseNotice reports a notice with no content: an empty text or a bare
 * intent label such as " · answer" or "◆ lookup".
 */
export function isNoiseNotice(text: string): boolean {
  const stripped = text.replace(LEADING_MARKS, "").trim().toLowerCase();
  return stripped.length === 0 || NOISE_LABELS.has(stripped);
}
