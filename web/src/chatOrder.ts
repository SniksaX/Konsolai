// R4 chronological chat ordering: the live turn's trajectory events are the
// timeline (each carries its wall-clock start), so activity before the plan,
// the plan, activity after the plan and the answer interleave in time order
// instead of being painted as fixed blocks.

import type { LiveActivity, LiveState } from "./live.ts";
import type { PlanData, Question } from "./types.ts";

export type ChatItem =
  | { readonly kind: "tool"; readonly at: number; readonly item: LiveActivity }
  | { readonly kind: "plan"; readonly at: number; readonly plan: PlanData }
  | { readonly kind: "question"; readonly at: number; readonly question: Question }
  | { readonly kind: "answered"; readonly at: number; readonly question: Question; readonly label: string }
  | { readonly kind: "answer"; readonly at: number; readonly text: string };

function startMs(value: string | null): number {
  if (value === null || value.length === 0) {
    return Number.MAX_SAFE_INTEGER;
  }
  const parsed = new Date(value).getTime();
  return Number.isNaN(parsed) ? Number.MAX_SAFE_INTEGER : parsed;
}

/**
 * orderLiveChat turns the live trajectory + reducer state into chronological
 * chat items. Plan-approval answered cards are omitted because the plan item
 * itself renders as the collapsed "Plan approved" line (R4); the caller passes
 * `planApproved` only to decide that rendering, the order is unchanged.
 */
export function orderLiveChat(live: LiveState | undefined, _planApproved = false): readonly ChatItem[] {
  if (live === undefined) {
    return [];
  }
  const items: ChatItem[] = [];
  const seenQuestions = new Set<string>();
  for (const event of live.trajectory) {
    const at = startMs(event.start);
    if (event.id === "live-plan") {
      if (live.plan !== null) {
        items.push({ kind: "plan", at, plan: live.plan });
      }
      continue;
    }
    if (event.id.startsWith("live-tool-")) {
      const toolId = event.id.slice("live-tool-".length);
      const item = live.activity.find((activity) => activity.id === toolId);
      if (item !== undefined && item.status !== "rejected") {
        items.push({ kind: "tool", at, item });
      }
      continue;
    }
    if (event.id.startsWith("live-question-")) {
      const questionId = event.id.slice("live-question-".length);
      if (seenQuestions.has(questionId)) {
        continue;
      }
      seenQuestions.add(questionId);
      if (live.question !== null && live.question.question_id === questionId) {
        items.push({ kind: "question", at, question: live.question });
        continue;
      }
      const answered = live.answered.find((entry) => entry.question.question_id === questionId);
      if (answered !== undefined) {
        items.push({ kind: "answered", at, question: answered.question, label: answered.label });
      }
      continue;
    }
    if (event.id === "live-answer" && live.streamText.length > 0) {
      items.push({ kind: "answer", at, text: live.streamText });
    }
  }
  // Stable chronological sort: the trajectory is already in arrival order, so
  // equal timestamps keep that order.
  return items
    .map((item, index) => ({ item, index }))
    .sort((left, right) => left.item.at - right.item.at || left.index - right.index)
    .map((entry) => entry.item);
}

/** planAnsweredCount is the number of answered plan approvals in the live view. */
export function answeredPlanApprovals(live: LiveState | undefined): number {
  if (live === undefined) {
    return 0;
  }
  return live.answered.filter((entry) => entry.question.kind === "plan_approval").length;
}
