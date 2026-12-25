// The stages of a turn for the side column. They come from what the page knows
// of the running turn, or from the stored end of the last one.

import { countOf } from "./review.ts";
import { storedFlow } from "./turnEnd.ts";
import type { LiveState } from "./live.ts";
import type { SessionDetail, TurnFlow } from "./types.ts";

export type StageState = "done" | "now" | "you" | "bad" | "warn" | "next";

export interface Stage {
  readonly label: string;
  readonly state: StageState;
  readonly note: string;
}

const HIDDEN_TOOLS: ReadonlySet<string> = new Set(["finish", "final", "propose_plan", "plan_progress", "summary"]);

function stage(label: string, state: StageState, note = ""): Stage {
  return { label, state, note };
}

function stepsNote(steps: number): string {
  return steps > 0 ? countOf(steps, "step", "steps") : "";
}

function checkOf(text: string): Pick<Stage, "state" | "note"> {
  if (text === "exit 0") {
    return { state: "done", note: "" };
  }
  return { state: /^exit \d+$/.test(text) ? "bad" : "warn", note: text === "none" ? "no check" : text };
}

function sealedStages(live: LiveState, running: boolean, steps: number): readonly Stage[] {
  const question = live.question;
  const review = live.review;
  const result = review?.question.review;
  const asked = question?.kind === "keep_files";
  const checking = live.question?.kind === "check_running";
  const over = !running;
  const waits = running && question !== null && !asked && !checking;
  const failed = over && (live.outcome?.status === "failed" || live.outcome?.status === "aborted");
  const work: Stage = waits
    ? stage("Sealed copy", "you", "asks you")
    : stage("Sealed copy", running && !asked && !checking ? "now" : failed && review === null ? "bad" : "done", stepsNote(steps));
  let check = stage("Check again", "next");
  if (checking) {
    check = stage("Check again", "now", "running");
  } else if ((asked || over) && review !== null) {
    const facts = result?.check;
    const time = facts?.again === true && (facts.millis ?? 0) > 0 ? `${((facts.millis ?? 0) / 1000).toFixed(1)} s` : "";
    check =
      facts === undefined
        ? stage("Check again", "warn", "no check")
        : stage("Check again", facts.result === "passed" ? "done" : facts.result === "failed" ? "bad" : "warn", time.length > 0 ? time : facts.again ? "" : "not run again");
  }
  const decision = review?.decision ?? null;
  const kept = live.kept;
  const yes = asked ? stage("Your yes", "you") : over && decision !== null ? stage("Your yes", "done", decision === "reject" ? "no" : "") : stage("Your yes", "next");
  const project =
    kept !== null ? stage("Your project", "done", kept.size[0] ?? "") : stage("Your project", "next", over ? "nothing kept" : "");
  return [stage("Your request", "done"), work, check, yes, project];
}

function planStages(live: LiveState, running: boolean, steps: number): readonly Stage[] {
  const question = live.question;
  const approval = question?.kind === "plan_approval";
  const planned = live.plan !== null;
  const waits = running && question !== null && !approval && question.kind !== "check_running";
  const answer = live.streamText.length > 0;
  return [
    stage("Your request", "done"),
    stage("Plan", planned ? "done" : running ? "now" : "next"),
    stage("Your approval", approval ? "you" : planned && (steps > 0 || !running) ? "done" : "next"),
    stage("Work", waits ? "you" : planned && !approval && running && !answer ? "now" : planned && !approval ? "done" : "next", waits ? "asks you" : planned && !approval ? stepsNote(steps) : ""),
    stage("Answer", running ? (answer && !approval ? "now" : "next") : "done"),
  ];
}

function storedStages(flow: TurnFlow): readonly Stage[] {
  const steps = stepsNote(flow.steps ?? 0);
  if (flow.flow === "plan_first") {
    const over = flow.outcome === "finished";
    return [stage("Your request", "done"), stage("Plan and work", over ? "done" : "warn", steps), stage("Answer", over ? "done" : "warn", over ? "" : flow.outcome)];
  }
  const check = flow.check === undefined ? { state: "next" as const, note: "" } : checkOf(flow.check);
  const kept = flow.outcome === "kept";
  const answered = kept || flow.outcome === "dropped";
  return [
    stage("Your request", "done"),
    stage("Sealed copy", flow.outcome === "stopped" || flow.outcome === "" ? "warn" : "done", steps),
    { label: "Check again", ...check },
    stage("Your yes", answered ? "done" : "next", flow.outcome === "dropped" ? "no" : ""),
    stage(
      "Your project",
      kept && flow.undone !== true ? "done" : "next",
      flow.undone === true ? "undone" : kept ? countOf(flow.kept ?? 0, "file", "files") : flow.outcome === "no changes" ? "no changes" : "nothing kept",
    ),
  ];
}

/** turnStages is null when it is not known how the turn works, as for a plain answer. */
export function turnStages(session: SessionDetail | null, live: LiveState | undefined, turnActive: boolean): readonly Stage[] | null {
  const running = turnActive || (live !== undefined && live.turn !== null);
  const stored = storedFlow(session?.turns?.at(-1));
  if (live !== undefined && live.tryFirst !== null && (running || live.outcome !== null || live.kept !== null || live.review !== null)) {
    const counted = live.activity.filter((item) => !HIDDEN_TOOLS.has(item.tool.trim().toLowerCase())).length;
    const steps = running ? counted : Math.max(counted, stored?.steps ?? 0);
    if (live.tryFirst) {
      // An undo in this page is known only from the stored end.
      return !running && stored?.undone === true ? storedStages(stored) : sealedStages(live, running, steps);
    }
    return live.plan !== null || live.question?.kind === "plan_approval" || running ? planStages(live, running, steps) : null;
  }
  return !running && stored !== undefined ? storedStages(stored) : null;
}
