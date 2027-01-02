// What became of a turn's files: the line under its answer.

import { readAppStart } from "./apps.ts";
import { isRecord } from "./read.ts";
import { countOf } from "./review.ts";
import type { AppStart, Decision, KeptData, TurnFlow } from "./types.ts";

const FLOWS: readonly unknown[] = ["auto", "try_first", "plan_first"];

/** worksFirst: the turn worked in a sealed copy and asked at the end. */
export function worksFirst(flow: TurnFlow | undefined): boolean {
  return flow?.flow === "auto" || flow?.flow === "try_first";
}

/** storedFlow reads the stored end of a turn from its stats. */
export function storedFlow(stats: { readonly flow?: unknown } | null | undefined): TurnFlow | undefined {
  const flow = stats?.flow;
  if (!isRecord(flow) || !FLOWS.includes(flow["flow"]) || typeof flow["outcome"] !== "string") {
    return undefined;
  }
  const count = (value: unknown): number | undefined => (typeof value === "number" && value >= 0 ? value : undefined);
  const start = readAppStart(flow["start"]);
  const [kept, steps] = [count(flow["kept"]), count(flow["steps"])];
  return {
    flow: flow["flow"] as TurnFlow["flow"],
    outcome: flow["outcome"],
    ...(kept !== undefined ? { kept } : {}),
    ...(typeof flow["check"] === "string" ? { check: flow["check"] } : {}),
    ...(steps !== undefined ? { steps } : {}),
    ...(flow["undone"] === true ? { undone: true } : {}),
    ...(start !== null ? { start } : {}),
  };
}

export interface TurnEnd {
  readonly kind: "kept" | "dropped" | "undone" | "changed" | "ready";
  readonly text: string;
  /** "commit these changes" can be sent: the project is a git repository. */
  readonly commit: boolean;
  /** There are changes in the project that an undo can take back. */
  readonly undo: boolean;
  /** What was not kept is still there and can come back. */
  readonly bring?: boolean;
  /** The app that the turn built can be started with this. */
  readonly start?: AppStart;
}

/** An undo this page asked for. After a reload only the stored end is known. */
export interface PageUndo {
  readonly skipped: number;
}

export interface TurnEndInput {
  readonly flow?: TurnFlow | undefined;
  /** The folder of the project, as the page writes it: "~/shop". */
  readonly folder?: string | undefined;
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
  /** How the app of the turn can be started now; nothing while an app of the project runs. */
  readonly start?: AppStart | undefined;
  /** It stopped at the plan, and the plan says so. */
  readonly atPlan?: boolean | undefined;
  /** The team paused, so its work is not in the project but still there. */
  readonly teamPaused?: boolean | undefined;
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
  const end = input.atPlan === true && input.changes === 0 ? null : filesEnd(input);
  const { start } = input;
  if (start === undefined || end?.kind === "undone" || end?.kind === "dropped") {
    return end;
  }
  return { ...(end ?? { kind: "ready", text: "The app can be started", commit: false, undo: false }), start };
}

function filesEnd(input: TurnEndInput): TurnEnd | null {
  const { flow, folder = "", kept = null, decision = null, pageUndo = null, changes, onMachine = false, bringBack = false } = input;
  const still = changes > 0;
  const dropped = (text: string): TurnEnd => ({ kind: "dropped", text, commit: false, undo: still, ...(bringBack ? { bring: true } : {}) });
  const keptText = folder.length > 0 ? `Kept in ${folder}` : "Kept in your project";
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
    return { kind: "kept", text: keptText, commit: kept.commit, undo: still };
  }
  if (flow !== undefined && worksFirst(flow)) {
    if (flow.outcome === "kept") {
      return { kind: "kept", text: keptText, commit: false, undo: still };
    }
    if (flow.outcome === "dropped") {
      return dropped(rest(still, onMachine));
    }
    if (flow.outcome === "stopped" && input.teamPaused === true && !still) {
      return dropped("The team paused here and kept its work for the next run. The project is unchanged.");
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
