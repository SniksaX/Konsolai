// The answer the page posts for a question, and the line it shows afterwards.

import { clarifyAnswerLabel } from "./clarify.ts";
import { decisionLabel } from "./format.ts";
import { keep, readKept } from "./kept.ts";
import { isRecord, readText } from "./read.ts";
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

/** reviewDraft is what was typed at a question and not sent. */
export function reviewDraft(id: string): ReviewDraft {
  const kept = readKept(`answer ${id}`);
  return isRecord(kept) ? { typing: kept["typing"] === true, text: readText(kept["text"]) } : { typing: false, text: "" };
}

/** keepReviewDraft stores what was typed; an untouched card stores nothing. */
export function keepReviewDraft(id: string, draft: ReviewDraft): void {
  keep(`answer ${id}`, draft.typing || draft.text.length > 0 ? draft : null);
}

/** The selected extras of each review question, as "1,3". The card in the chat and the Changes page show the same. */
const selections = new Map<string, string>();
const listeners = new Set<() => void>();

export function selectedExtras(id: string): string {
  return selections.get(id) ?? "";
}

export function selectExtra(id: string, number: number, on: boolean): void {
  const now = new Set(selectedExtras(id).split(",").map(Number).filter((one) => one > 0));
  if (on) {
    now.add(number);
  } else {
    now.delete(number);
  }
  selections.set(id, [...now].sort((a, b) => a - b).join(","));
  listeners.forEach((listener) => { listener(); });
}

/** onSelection calls listener after each change and returns the end of that. */
export function onSelection(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** answerRequest sends a text only where the server accepts one. */
export function answerRequest(question: Question, decision: Decision, text?: string): AnswerRequest {
  const takesText =
    (question.kind === "clarify" && decision === "option_4") ||
    (question.kind === "keep_files" && (decision === "keep_some" || decision === "change")) ||
    ((question.kind === "show_plan" || question.kind === "start_teams") && decision === "change");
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
      const extras = question.review?.extras;
      const names = (text ?? "").split(",").map((number) => (extras !== undefined ? extras[Number(number) - 1]?.folder : question.options?.[Number(number) - 1]?.split(" · ")[0]) ?? "");
      const all = extras !== undefined && question.choices.some((choice) => choice.decision === "approve") ? "keep all, also" : "keep";
      return `${all} ${names.filter((name) => name.length > 0).join(", ")}`;
    }
    if (decision === "change") {
      return `change: ${text ?? ""}`;
    }
    if (decision === "continue") {
      return "go on";
    }
    if ((question.options ?? []).length > 0) {
      return decision === "approve" ? "keep all of these" : "keep none of these"; // the other changes have their own question
    }
    return decision === "approve" ? "keep all" : "keep nothing";
  }
  if ((question.kind === "show_plan" || question.kind === "start_teams") && decision === "change") {
    return `change: ${text ?? ""}`;
  }
  return question.choices.find((choice) => choice.decision === decision)?.label ?? decisionLabel(decision);
}
