// v0.8.3: the to-do panel docked above the composer. A pure view of the
// approved plan's steps and the progress the turn reported (plan_progress).

import { displayCommandText, isWorkRowTool } from "./answerView.ts";
import type { PlanStepProgress } from "./live.ts";

/** not_reported: the turn ended and the model never closed this step. */
export type TodoStatus = "pending" | "in_progress" | "done" | "failed" | "skipped" | "not_reported";

export interface TodoItem {
  /** The step id: its 1-based index in the plan's steps. */
  readonly step: number;
  readonly text: string;
  readonly status: TodoStatus;
  readonly note?: string;
  /** Time spent on the step; null when it never started. */
  readonly durationMs: number | null;
  /** The tool call id of the first row the step ran, for the jump. */
  readonly firstCallId?: string;
  /** v0.10.0 additive: the agent id that worked this plan step. */
  readonly agent?: string;
  /** v0.10.0 additive: the task key/id that worked this plan step. */
  readonly task?: string;
}

export interface TodoView {
  readonly items: readonly TodoItem[];
  readonly inProgress: number;
  readonly pending: number;
  readonly done: number;
  readonly failed: number;
  readonly skipped: number;
  readonly notReported: number;
  /** First start to last end (or now while running); null before any start. */
  readonly totalMs: number | null;
  /** The step being worked on, for the activity line. */
  readonly current: TodoItem | null;
  /** When the current step started. */
  readonly currentStartedAtMs: number | null;
  /** "1 in progress, 3 pending" (plus failed and not reported counts). */
  readonly header: string;
}

/** A row the panel can jump to: its call id and start time. */
export interface TodoRowLike {
  readonly id: string;
  readonly startedAtMs?: number | null;
}

/**
 * todoView builds the panel from the plan's steps and the reported progress,
 * or null when no step was reported. At the end of the turn a step the model
 * never closed reads "not reported", never done.
 */
export function todoView(
  steps: readonly string[],
  progress: readonly PlanStepProgress[],
  ended: boolean,
  now: number,
  rows: readonly TodoRowLike[] = [],
): TodoView | null {
  if (steps.length === 0 || progress.length === 0) {
    return null;
  }
  const byStep = new Map(progress.map((item) => [item.step, item]));
  let firstStart: number | null = null;
  let lastEnd: number | null = null;
  let running = false;
  const items: TodoItem[] = steps.map((text, index) => {
    const step = index + 1;
    const report = byStep.get(step);
    let status: TodoStatus = report?.status ?? "pending";
    if (ended && (status === "pending" || status === "in_progress")) {
      status = "not_reported";
    }
    const start = report?.startedAtMs;
    const end = report?.endedAtMs ?? (status === "in_progress" ? now : undefined);
    if (start !== undefined) {
      firstStart = firstStart === null ? start : Math.min(firstStart, start);
    }
    if (report?.endedAtMs !== undefined) {
      lastEnd = lastEnd === null ? report.endedAtMs : Math.max(lastEnd, report.endedAtMs);
    }
    if (status === "in_progress") {
      running = true;
    }
    const durationMs = start !== undefined && end !== undefined ? Math.max(0, end - start) : null;
    const first = start !== undefined ? rows.find((row) => typeof row.startedAtMs === "number" && row.startedAtMs >= start && (report?.endedAtMs === undefined || row.startedAtMs <= report.endedAtMs)) : undefined;
    return {
      step,
      text,
      status,
      ...(report?.note !== undefined ? { note: report.note } : {}),
      ...(report?.agent !== undefined ? { agent: report.agent } : {}),
      ...(report?.task !== undefined ? { task: report.task } : {}),
      durationMs,
      ...(first !== undefined ? { firstCallId: first.id } : {}),
    };
  });
  const count = (status: TodoStatus): number => items.filter((item) => item.status === status).length;
  const current = items.find((item) => item.status === "in_progress") ?? null;
  const end: number | null = running ? now : lastEnd;
  const totalMs = firstStart !== null && end !== null ? Math.max(0, end - firstStart) : null;
  const view = {
    items,
    inProgress: count("in_progress"),
    pending: count("pending"),
    done: count("done"),
    failed: count("failed"),
    skipped: count("skipped"),
    notReported: count("not_reported"),
    totalMs,
    current,
    currentStartedAtMs: current !== null ? byStep.get(current.step)?.startedAtMs ?? null : null,
  };
  const parts = [`${view.inProgress} in progress`, `${view.pending} pending`];
  if (view.failed > 0) {
    parts.push(`${view.failed} failed`);
  }
  if (view.notReported > 0) {
    parts.push(`${view.notReported} not reported`);
  }
  return { ...view, header: parts.join(", ") };
}

/** A live call the activity line can name. */
export interface ActivityCallLike {
  readonly tool: string;
  readonly summary: string;
  readonly status: string;
  readonly description?: string;
  readonly target?: string;
  readonly startedAtMs?: number | null;
}

/** The activity line: the current action and when it started. */
export interface ActivityLineView {
  readonly text: string;
  readonly startedAtMs: number | null;
}

function sameText(a: string, b: string): boolean {
  return a.trim().replace(/\s+/g, " ").toLowerCase() === b.trim().replace(/\s+/g, " ").toLowerCase();
}

/**
 * activityLine names the current action (v0.8.3): the running call's
 * description, else its summary, with its start for the elapsed time. It is
 * null when no call runs or when it would only repeat the step in progress.
 */
export function activityLine(view: TodoView | null, calls: readonly ActivityCallLike[]): ActivityLineView | null {
  let running: ActivityCallLike | undefined;
  for (let index = calls.length - 1; index >= 0; index--) {
    const call = calls[index];
    if (call !== undefined && call.status === "running" && isWorkRowTool(call.tool)) {
      running = call;
      break;
    }
  }
  if (running === undefined) {
    return null;
  }
  const description = typeof running.description === "string" ? running.description.trim() : "";
  const summary = displayCommandText(running.summary).trim();
  const target = typeof running.target === "string" ? running.target.trim() : "";
  const text = description.length > 0 ? description : summary.length > 0 ? summary : target;
  if (text.length === 0) {
    return null;
  }
  const current = view?.current ?? null;
  if (current !== null && (sameText(text, current.text) || (current.note !== undefined && sameText(text, current.note)))) {
    return null;
  }
  const started = typeof running.startedAtMs === "number" && Number.isFinite(running.startedAtMs) ? running.startedAtMs : null;
  return { text, startedAtMs: started };
}
