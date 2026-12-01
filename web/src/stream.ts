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

/**
 * What a probe of GET /api/turns/active said when an active-turn stream ended:
 * "active" keeps reconnecting, "idle" means the server has no turn left, and
 * "unknown" means the probe itself failed (the server may be restarting).
 */
export type ActiveProbe = "active" | "idle" | "unknown";

/** The give-up budget for consecutive probe failures. A turn that is really
 * active is probed again on every reconnect, so this only bounds a dead
 * server; it never bounds a running turn. */
export const ACTIVE_UNKNOWN_RETRY_LIMIT = 10;

/**
 * decideActiveReconnect applies the reconnect policy when the caller can ask
 * the server whether the turn is still running:
 * - a terminal end never reconnects;
 * - an idle server never reconnects (the turn is over);
 * - an active server always reconnects, no matter how many tries; and
 * - an unknown probe reconnects up to ACTIVE_UNKNOWN_RETRY_LIMIT times so a
 *   dead server does not spin forever.
 */
export function decideActiveReconnect(end: StreamEnd, probe: ActiveProbe, previousCount: number): ReconnectDecision {
  if (end === "terminal") {
    return { reconnect: false, count: 0 };
  }
  if (probe === "idle") {
    return { reconnect: false, count: 0 };
  }
  if (probe === "active") {
    return { reconnect: true, count: previousCount };
  }
  const count = previousCount + 1;
  return { reconnect: count <= ACTIVE_UNKNOWN_RETRY_LIMIT, count };
}

/** reconnectDelayMs is the capped exponential backoff used between stream
 * reconnects: 1 s, 2 s, 4 s, 8 s, 15 s, 15 s, … */
export function reconnectDelayMs(attempt: number): number {
  const base = 1000;
  const cap = 15000;
  const exponent = Math.max(0, Math.min(attempt - 1, 4));
  return Math.min(cap, base * 2 ** exponent);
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
