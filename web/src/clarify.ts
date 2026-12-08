// v0.8.2: the clarifying question's client half. The model asks ONE question
// with three options before its plan; the user picks 1 to 3, types something
// else (4), skips (s) or cancels the turn (c), with the same keys as the REPL.

import type { Decision, Question } from "./types.ts";

/** The longest typed answer the server keeps (interaction.ClarifyTextMax). */
export const CLARIFY_TEXT_MAX = 500;

/** One key press on the clarify card, mapped to what it does. */
export type ClarifyKeyAction =
  | { readonly kind: "option"; readonly decision: Decision }
  | { readonly kind: "type" }
  | { readonly kind: "skip" }
  | { readonly kind: "cancel" };

const OPTION_KEYS: Readonly<Record<string, Decision>> = {
  "1": "option_1",
  "2": "option_2",
  "3": "option_3",
};

/**
 * clarifyKeyAction maps one key on the card: 1 to 3 pick an option, 4 opens
 * the typed answer, s skips, c cancels the turn. While the user types in the
 * answer field (or holds a modifier) no key is taken over.
 */
export function clarifyKeyAction(
  key: string,
  typing: boolean,
  modified = false,
): ClarifyKeyAction | null {
  if (typing || modified) {
    return null;
  }
  const lower = key.toLowerCase();
  const decision = OPTION_KEYS[lower];
  if (decision !== undefined) {
    return { kind: "option", decision };
  }
  if (lower === "4") {
    return { kind: "type" };
  }
  if (lower === "s") {
    return { kind: "skip" };
  }
  if (lower === "c") {
    return { kind: "cancel" };
  }
  return null;
}

/**
 * clarifyText trims the typed answer and caps it at CLARIFY_TEXT_MAX
 * characters, like the server; an empty answer is null (not sendable).
 */
export function clarifyText(raw: string): string | null {
  const trimmed = raw.trim();
  if (trimmed.length === 0) {
    return null;
  }
  const chars = Array.from(trimmed);
  return chars.length > CLARIFY_TEXT_MAX ? chars.slice(0, CLARIFY_TEXT_MAX).join("").trim() : trimmed;
}

/** clarifyOptions returns the question's three option texts (empty when absent). */
export function clarifyOptions(question: Pick<Question, "options">): readonly string[] {
  const options = question.options;
  if (!Array.isArray(options)) {
    return [];
  }
  return options.filter((option): option is string => typeof option === "string").slice(0, 3);
}

/**
 * clarifyAnswerLabel is the answered card's text: the chosen option's text,
 * the typed answer, or "Skipped".
 */
/**
 * clarifyAnswerFromOutput reads the answer label back from a stored
 * ask_clarification result (v0.8.3), for the answered line after a reload:
 * the option text, the typed answer, or "Skipped".
 */
export function clarifyAnswerFromOutput(output: unknown): string {
  const text = typeof output === "string" ? output.trim() : "";
  const option = /^The user chose option [1-3]: ([\s\S]+)$/.exec(text);
  if (option?.[1] !== undefined) {
    return option[1].trim();
  }
  const typed = /^The user answered: ([\s\S]+)$/.exec(text);
  if (typed?.[1] !== undefined) {
    return typed[1].trim();
  }
  return "Skipped";
}

export function clarifyAnswerLabel(question: Pick<Question, "options">, decision: Decision, text?: string): string {
  const options = clarifyOptions(question);
  const index = ["option_1", "option_2", "option_3"].indexOf(decision);
  if (index >= 0) {
    return options[index] ?? `Option ${index + 1}`;
  }
  if (decision === "option_4") {
    return text !== undefined && text.length > 0 ? text : "Something else";
  }
  return "Skipped";
}
