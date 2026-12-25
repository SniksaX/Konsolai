// What became of a turn's files: the line under its answer.

import { isRecord } from "./read.ts";
import { countOf } from "./review.ts";
import type { Decision, KeptData, TurnFlow } from "./types.ts";

/** storedFlow reads the stored end of a turn from its stats. */
export function storedFlow(stats: { readonly flow?: unknown } | null | undefined): TurnFlow | undefined {
  const flow = stats?.flow;
  if (!isRecord(flow) || (flow["flow"] !== "try_first" && flow["flow"] !== "plan_first") || typeof flow["outcome"] !== "string") {
    return undefined;
  }
  const count = (value: unknown): number | undefined => (typeof value === "number" && value >= 0 ? value : undefined);
  const [kept, steps] = [count(flow["kept"]), count(flow["steps"])];
  return {
    flow: flow["flow"],
    outcome: flow["outcome"],
    ...(kept !== undefined ? { kept } : {}),
    ...(typeof flow["check"] === "string" ? { check: flow["check"] } : {}),
    ...(steps !== undefined ? { steps } : {}),
    ...(flow["undone"] === true ? { undone: true } : {}),
  };
}

export interface TurnEnd {
  readonly kind: "kept" | "dropped" | "undone" | "changed";
  readonly text: string;
  /** "commit these changes" can be sent: the project is a git repository. */
  readonly commit: boolean;
  /** There are changes in the project that an undo can take back. */
  readonly undo: boolean;
  /** What was not kept is still there and can come back. */
  readonly bring?: boolean;
}

/** An undo this page asked for. After a reload only the stored end is known. */
export interface PageUndo {
  readonly skipped: number;
}

export interface TurnEndInput {
  readonly flow?: TurnFlow | undefined;
  /** What the turn kept, when it ended in this page. */
  readonly kept?: KeptData | null;
  /** The answer to the last question, when it was given in this page. */
  readonly decision?: Decision | null;
  readonly pageUndo?: PageUndo | null;
  /** The recorded changes of the turn. */
  readonly changes: number;
  /** A command of the turn ran on the user's machine. */
  readonly onMachine?: boolean | undefined;
  /** The server still holds the work of the "Keep nothing" at the end of this turn. */
  readonly bringBack?: boolean | undefined;
}

/** What is in the project although the user kept nothing at the end. */
function rest(still: boolean, onMachine: boolean): string {
  if (still) {
    return "Nothing else was kept. What you approved earlier stays.";
  }
  return onMachine ? "Nothing was kept. What ran on your machine stays." : "Nothing was kept. The project is unchanged.";
}

/** turnEnd returns null when the turn has no end to speak of. */
export function turnEnd(input: TurnEndInput): TurnEnd | null {
  const { flow, kept = null, decision = null, pageUndo = null, changes, onMachine = false, bringBack = false } = input;
  const still = changes > 0;
  const dropped = (text: string): TurnEnd => ({ kind: "dropped", text, commit: false, undo: still, ...(bringBack ? { bring: true } : {}) });
  if (pageUndo !== null) {
    return pageUndo.skipped === 0
      ? { kind: "undone", text: "Undone. The project is as it was before.", commit: false, undo: false }
      : {
          kind: "undone",
          text: `Undone, but ${countOf(pageUndo.skipped, "path was", "paths were")} left as ${pageUndo.skipped === 1 ? "it is" : "they are"}.`,
          commit: false,
          undo: still,
        };
  }
  if (flow?.undone === true) {
    return { kind: "undone", text: "Undone.", commit: false, undo: false };
  }
  if (kept !== null && kept.size.length > 0) {
    return { kind: "kept", text: "Kept in your project", commit: kept.commit, undo: still };
  }
  if (flow?.flow === "try_first") {
    if (flow.outcome === "kept") {
      return { kind: "kept", text: "Kept in your project", commit: false, undo: still };
    }
    if (flow.outcome === "dropped") {
      return dropped(rest(still, onMachine));
    }
    if (flow.outcome === "stopped") {
      return dropped(`The turn stopped. ${rest(still, onMachine)}`);
    }
  }
  if (decision === "reject" || bringBack) {
    return dropped(rest(still, onMachine));
  }
  return still ? { kind: "changed", text: "Changed in your project", commit: false, undo: true } : null;
}
