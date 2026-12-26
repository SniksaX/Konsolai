// A list that grows and a time line that shrinks move away from the mouse. While
// the mouse moves over them they stay as they are, so the user hits what they aim
// at. When the mouse rests they catch up.
import * as React from "react";

/** The mouse rests when it did not move for this long. */
export const REST_MS = 300;
/** A mouse that never rests does not stop the news. */
export const MOST_MS = 2000;

export interface Moves {
  /** When the mouse began to move, and when it moved last. 0: it rests. */
  readonly since: number;
  readonly last: number;
}

export const RESTS: Moves = { since: 0, last: 0 };

export function moved(moves: Moves, now: number): Moves {
  return { since: moves.since > 0 && now - moves.last < REST_MS ? moves.since : now, last: now };
}

/** staysAsItIs: the mouse is on its way to something. */
export function staysAsItIs(moves: Moves, now: number): boolean {
  return now - moves.last < REST_MS && now - moves.since < MOST_MS;
}

/** useSteady gives the value of before while the mouse moves over what shows it. A new key counts at once. */
export function useSteady<T>(value: T, key: string): readonly [T, () => void] {
  const shown = React.useRef({ value, key });
  const moves = React.useRef(RESTS);
  const timer = React.useRef(0);
  const [, again] = React.useState(0);
  React.useEffect(() => () => window.clearTimeout(timer.current), []);
  const now = Date.now();
  if (key !== shown.current.key || !staysAsItIs(moves.current, now)) {
    if (moves.current !== RESTS && now - moves.current.last < REST_MS) {
      moves.current = { since: now, last: moves.current.last };
    }
    shown.current = { value, key };
  }
  const onMove = (): void => {
    moves.current = moved(moves.current, Date.now());
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => again((number) => number + 1), REST_MS);
  };
  return [shown.current.value, onMove];
}
