// The answer the page posts for a question, and the line it shows afterwards.

import { clarifyAnswerLabel } from "./clarify.ts";
import { decisionLabel } from "./format.ts";
import type { AnswerRequest, Decision, Question } from "./types.ts";

/** groupNumbers writes the checked groups of a keep_files question as "1,3". */
export function groupNumbers(checked: readonly boolean[]): string {
  return checked.flatMap((on, index) => (on ? [String(index + 1)] : [])).join(",");
}

/** The longest text the server keeps for "change" (interaction.ChangeTextMax). */
export const CHANGE_TEXT_MAX = 4000;

interface ReviewDraft {
  readonly typing: boolean;
  readonly text: string;
}

/** What was typed at each review question, while another view hides its card. */
const reviewDrafts = new Map<string, ReviewDraft>();

export function reviewDraft(id: string): ReviewDraft {
  return reviewDrafts.get(id) ?? { typing: false, text: "" };
}

/** keepReviewDraft stores what was typed; an untouched card stores nothing. */
export function keepReviewDraft(id: string, draft: ReviewDraft): void {
  if (draft.typing || draft.text.length > 0) {
    reviewDrafts.set(id, draft);
  } else {
    reviewDrafts.delete(id);
  }
}

/** answerRequest sends a text only where the server accepts one. */
export function answerRequest(question: Question, decision: Decision, text?: string): AnswerRequest {
  const takesText =
    (question.kind === "clarify" && decision === "option_4") ||
    (question.kind === "keep_files" && (decision === "keep_some" || decision === "change")) ||
    (question.kind === "show_plan" && decision === "change");
  return {
    question_id: question.question_id,
    decision,
    ...(takesText && text !== undefined ? { text } : {}),
  };
}

/** answerLabel is the text of the answered card. */
export function answerLabel(question: Question, decision: Decision, text?: string): string {
  if (question.kind === "clarify") {
    return clarifyAnswerLabel(question, decision, text);
  }
  if (question.kind === "keep_files") {
    if (decision === "keep_some") {
      const names = (text ?? "").split(",").map((number) => question.options?.[Number(number) - 1] ?? "");
      return `keep ${names.filter((name) => name.length > 0).join(", ")}`;
    }
    if (decision === "change") {
      return `change: ${text ?? ""}`;
    }
    if (decision === "continue") {
      return "go on";
    }
    return decision === "approve" ? "keep all" : "keep nothing";
  }
  if (question.kind === "show_plan" && decision === "change") {
    return `change: ${text ?? ""}`;
  }
  return question.choices.find((choice) => choice.decision === decision)?.label ?? decisionLabel(decision);
}
