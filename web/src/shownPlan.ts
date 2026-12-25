// The plan of the question "Build it like this?", which Auto asks before the
// first change: its words, and the plans a turn has shown, live and stored.

import { reveal } from "./format.ts";
import { isRecord, readText } from "./read.ts";
import type { Message, SessionAction, ShowPlan } from "./types.ts";

/** The tool that shows a plan. Its call is no step: the plan stands in the chat. */
export const SHOW_PLAN_TOOL = "show_plan";

/** What became of a shown plan. "shown": the answer is not known here. */
export type PlanAnswer = "approved" | "changed" | "stopped" | "shown";

export interface ShownPlan {
  readonly id: string;
  readonly plan: ShowPlan;
  /** null while the question about it is open. */
  readonly answer: PlanAnswer | null;
  /** What the user wanted changed. */
  readonly text: string;
}

/** readShowPlan reads a plan with at least one step, with every hidden character shown. */
export function readShowPlan(value: unknown): ShowPlan | null {
  if (!isRecord(value) || !Array.isArray(value["steps"])) {
    return null;
  }
  const words = (field: unknown): string => reveal(readText(field)).trim();
  const steps = value["steps"]
    .filter(isRecord)
    .map((step) => ({ what: words(step["what"]), how: words(step["how"]) }))
    .filter((step) => step.what.length > 0);
  return steps.length === 0
    ? null
    : { title: words(value["title"]), steps, why: words(value["why"]), needs_network: value["needs_network"] === true, because: words(value["because"]) };
}

/** askReason says at the side of the question why Auto asks, "" when the model chose to. */
export function askReason(because: string): string {
  if (because.length === 0) {
    return "";
  }
  return because === "the plan of the turn before" ? "This is the plan of the turn before" : `Auto asks because ${because}`;
}

/** planNote is the text under the steps. */
export function planNote(plan: ShowPlan): string {
  const why = plan.why.length === 0 || /[.!?]$/.test(plan.why) ? plan.why : `${plan.why}.`;
  return [why, plan.needs_network ? "It needs packages from the network, and asks before it gets them." : ""].filter((text) => text.length > 0).join(" ");
}

/** withShownPlan adds a plan that a question asks about. The same question changes nothing. */
export function withShownPlan(plans: readonly ShownPlan[], id: string, plan: ShowPlan | undefined): readonly ShownPlan[] {
  return plan === undefined || plans.some((shown) => shown.id === id) ? plans : [...plans, { id, plan, answer: null, text: "" }];
}

/** answeredPlan stores the answer to a plan that has none yet. */
export function answeredPlan(plans: readonly ShownPlan[], id: string | null, answer: PlanAnswer, text = ""): readonly ShownPlan[] {
  const at = id === null ? plans.findIndex((shown) => shown.answer === null) : plans.findIndex((shown) => shown.id === id);
  return plans[at]?.answer !== null ? plans : plans.map((shown, index) => (index === at ? { ...shown, answer, text } : shown));
}

/** planResult reads the meta of a finished call: "approved", "stopped" or "changed: " and the text. */
export function planResult(meta: string): { readonly answer: PlanAnswer; readonly text: string } {
  const changed = /^changed:\s*(.*)$/s.exec(meta);
  if (changed !== null) {
    return { answer: "changed", text: changed[1] ?? "" };
  }
  return { answer: meta === "approved" || meta === "stopped" ? meta : "shown", text: "" };
}

/** livePlans are the plans of a turn in this page. One that nobody answered before the end was stopped. */
export function livePlans(plans: readonly ShownPlan[], open: string | null, running: boolean): readonly ShownPlan[] {
  return plans.flatMap((shown) => {
    if (shown.answer !== null) {
      return [shown];
    }
    // The card of the open question shows it.
    return running && shown.id === open ? [] : [{ ...shown, answer: running ? "shown" as const : "stopped" as const }];
  });
}

/** What the tool result says before the text of the user (internal/agent/showplan.go). */
const HE_SAYS = " He says: ";

function argumentsOf(messages: readonly Message[], id: string): unknown {
  for (const message of messages) {
    const call = (Array.isArray(message.tool_calls) ? message.tool_calls : []).find((entry) => entry?.id === id);
    if (call !== undefined) {
      try {
        return JSON.parse(call.function.arguments) as unknown;
      } catch {
        return null;
      }
    }
  }
  return null;
}

/** storedPlans are the plans that a stored turn has shown. A call that was refused showed none. */
export function storedPlans(actions: readonly SessionAction[], messages: readonly Message[]): readonly ShownPlan[] {
  return actions.flatMap((action) => {
    if (action.tool !== SHOW_PLAN_TOOL || action.is_error === true || typeof action.call_id !== "string") {
      return [];
    }
    const plan = readShowPlan(argumentsOf(messages, action.call_id));
    if (plan === null) {
      return [];
    }
    const output = readText(action.output);
    const at = output.indexOf(HE_SAYS);
    const answer: PlanAnswer = action.decision === "approved" ? "approved" : action.decision !== "rejected" ? "shown" : at >= 0 ? "changed" : "stopped";
    return [{ id: action.call_id, plan, answer, text: answer === "changed" ? output.slice(at + HE_SAYS.length).trim() : "" }];
  });
}
