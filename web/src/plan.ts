// R4 plan progress: the approved plan's files and commands tick off as the
// live frames report them. Pure: the caller passes the reducer state.

import type { PlanData } from "./types.ts";
import type { LiveState } from "./live.ts";
import { readPlan } from "./live.ts";

export interface PlanItemProgress {
  readonly label: string;
  readonly done: boolean;
}

export interface PlanProgress {
  readonly files: readonly PlanItemProgress[];
  readonly commands: readonly PlanItemProgress[];
  /** The first not-done file/command, highlighted as the current step. */
  readonly current: PlanItemProgress | null;
  readonly total: number;
  readonly done: number;
}

function safePlan(plan: PlanData | null): PlanData | null {
  return plan === null ? null : readPlan(plan);
}

function commandDone(state: LiveState, command: string): boolean {
  const needle = command.trim().toLowerCase();
  if (needle.length === 0) {
    return false;
  }
  for (const activity of state.activity) {
    if (activity.status !== "ok") {
      continue;
    }
    const text = `${activity.summary} ${activity.meta ?? ""}`.toLowerCase();
    if (text.includes(needle)) {
      return true;
    }
  }
  return false;
}

/** planProgress derives the file/command checklist shown in the side panel. */
export function planProgress(plan: PlanData | null, live: LiveState | undefined): PlanProgress {
  const safe = safePlan(plan);
  if (safe === null) {
    return { files: [], commands: [], current: null, total: 0, done: 0 };
  }
  const changes = live?.liveFileChanges ?? [];
  const files = (safe.files ?? []).map((file) => ({
    label: file,
    done: changes.some((change) => change.path === file || change.path.endsWith(`/${file}`)),
  }));
  const commands = (safe.commands ?? []).map((command) => ({
    label: command,
    done: live !== undefined && commandDone(live, command),
  }));
  const all = [...files, ...commands];
  const done = all.filter((item) => item.done).length;
  const current = all.find((item) => !item.done) ?? null;
  return { files, commands, current, total: all.length, done };
}

/** planApprovedFromLive reports the last answered plan_approval decision (R4). */
export function planApprovedFromLive(live: LiveState | undefined): boolean | null {
  if (live === undefined) {
    return null;
  }
  let result: boolean | null = null;
  for (const answered of live.answered) {
    if (answered.question.kind !== "plan_approval") {
      continue;
    }
    const label = answered.label.trim().toLowerCase();
    result = !(label.includes("reject") || label.includes("quit") || label.includes("no"));
  }
  return result;
}
