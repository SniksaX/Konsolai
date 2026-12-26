// The line over the steps of a turn: how many there were, where they ran and
// how long it took. And the paths that a turn changed.

import type { WorkRow } from "./answerView.ts";

export interface StepsFacts {
  /** The steps as they are listed: a run of reads is one. */
  readonly steps: number;
  readonly rows: readonly WorkRow[];
  /** It works, or worked, in a sealed copy; null or absent: not known. */
  readonly tryFirst?: boolean | null | undefined;
  /** This machine has no sandbox now. */
  readonly noSandbox?: boolean;
}

export interface StepsLine {
  readonly text: string;
  /** Something ran on the user's machine although there is a sandbox. */
  readonly warn: boolean;
}

const NOT_RUN: ReadonlySet<string> = new Set(["running", "waiting", "blocked", "denied", "not_run"]);

function stepWord(count: number): string {
  return `${count} ${count === 1 ? "step" : "steps"}`;
}

/** stepsLine is the folded line of a turn that ended: "7 steps in a sealed copy", or "2 searches" when it only searched the web. */
export function stepsLine({ steps, rows, tryFirst, noSandbox = false }: StepsFacts): StepsLine {
  const searches = rows.filter((row) => row.kind === "web" && row.status === "ok").length;
  if (searches > 0 && rows.every((row) => row.kind === "web" || row.narration === true)) {
    return { text: `${searches} ${searches === 1 ? "search" : "searches"}`, warn: false };
  }
  const commands = rows.filter((row) => row.kind === "run" && row.narration !== true && !NOT_RUN.has(row.status));
  const onMachine = commands.filter((row) => row.place === "host").length;
  if (onMachine > 0) {
    const all = onMachine === steps || (noSandbox && onMachine === commands.length);
    return { text: all ? `${stepWord(steps)} on your machine` : `${stepWord(steps)}, ${onMachine} on your machine`, warn: !(all && noSandbox) };
  }
  // An old row does not know where its command ran, so the line does not say it.
  const known = commands.every((row) => row.place !== undefined);
  return { text: tryFirst === true && known ? `${stepWord(steps)} in a sealed copy` : stepWord(steps), warn: false };
}

/** workingLine stands over the steps while the turn works. */
export function workingLine({ rows, tryFirst, noSandbox = false }: Omit<StepsFacts, "steps">): StepsLine {
  if (tryFirst === true) {
    const onMachine = rows.filter((row) => row.place === "host").length;
    return onMachine > 0
      ? { text: `Working in a sealed copy, ${stepWord(onMachine)} on your machine`, warn: true }
      : { text: "Working in a sealed copy", warn: false };
  }
  return { text: noSandbox ? "Working on your machine" : tryFirst === false ? "Working in your project" : "Working", warn: false };
}

/** turnTime is the time beside that line, "" when none was measured. */
export function turnTime(ms: number | null): string {
  if (ms === null || !Number.isFinite(ms) || ms <= 0) {
    return "";
  }
  const seconds = Math.round(ms / 1000);
  if (seconds < 1) {
    return "under 1 s";
  }
  return seconds < 60 ? `${seconds} s` : `${Math.floor(seconds / 60)} min ${seconds % 60} s`;
}

/** changedPaths is each changed path once. */
export function changedPaths(changes: readonly { readonly path: string }[]): readonly string[] {
  return [...new Set(changes.map((change) => change.path.trim().replace(/^\.\//, "")).filter((path) => path.length > 0))];
}
