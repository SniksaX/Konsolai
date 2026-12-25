// The approved plan while the turn works on it: a pure view of its steps and of
// the progress that the turn reported (plan_progress).

import type { PlanStepProgress } from "./live.ts";

/** not_reported: the turn ended and the model never closed this step. */
export type TodoStatus = "pending" | "in_progress" | "done" | "failed" | "skipped" | "not_reported";

export interface TodoItem {
  /** The step id: its 1-based index in the plan's steps. */
  readonly step: number;
  readonly text: string;
  readonly status: TodoStatus;
  readonly note?: string;
  /** v0.10.0 additive: the agent id that worked this plan step. */
  readonly agent?: string;
  /** v0.10.0 additive: the task key/id that worked this plan step. */
  readonly task?: string;
}

export interface TodoView {
  readonly items: readonly TodoItem[];
  /** "Plan, step 2 of 3: write the tests", or how far it came. */
  readonly header: string;
}

/**
 * todoView builds the view from the plan's steps and the reported progress, or
 * null when no step was reported. At the end of the turn a step the model never
 * closed reads "not reported", never done.
 */
export function todoView(steps: readonly string[], progress: readonly PlanStepProgress[], ended: boolean): TodoView | null {
  if (steps.length === 0 || progress.length === 0) {
    return null;
  }
  const byStep = new Map(progress.map((item) => [item.step, item]));
  const items: TodoItem[] = steps.map((text, index) => {
    const step = index + 1;
    const report = byStep.get(step);
    const status: TodoStatus = report?.status ?? "pending";
    return {
      step,
      text,
      status: ended && (status === "pending" || status === "in_progress") ? "not_reported" : status,
      ...(report?.note !== undefined ? { note: report.note } : {}),
      ...(report?.agent !== undefined ? { agent: report.agent } : {}),
      ...(report?.task !== undefined ? { task: report.task } : {}),
    };
  });
  const count = (status: TodoStatus): number => items.filter((item) => item.status === status).length;
  const current = items.find((item) => item.status === "in_progress");
  const start = current !== undefined ? `Plan, step ${current.step} of ${items.length}: ${current.text}` : `Plan: ${count("done")} of ${items.length} done`;
  const rest = [
    [count("failed"), "failed"],
    [count("not_reported"), "not reported"],
  ] as const;
  return { items, header: [start, ...rest.filter(([number]) => number > 0).map(([number, word]) => `${number} ${word}`)].join(", ") };
}
