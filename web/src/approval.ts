// WEB-24 F8: the client half of the approval-mode policy. The server
// auto-answers every question while the session mode is all_safe, except the
// never-auto kinds below. The page also hides what the server answered so a
// stale/slow frame cannot show a card the user must not see.

import type { ApprovalPolicy, QuestionKind } from "./types.ts";

/** The kinds that ALWAYS reach the user, even with Don't ask selected. */
export const NEVER_AUTO_APPROVAL_KINDS: readonly QuestionKind[] = [
  "sensitive_write",
  "run_written_file",
  "remote_confirm",
  "mcp_private",
  "host_command",
  "keep_files",
  "check_running",
];

/** Exact selector/tooltip copy required by the WEB-24 contract. */
export const APPROVAL_TOOLTIP =
  "Don't ask never covers code-running writes, written-file runs, commands that leave the sandbox, keeping files outside the plan, remote confirmations or private MCP server consents.";

/** isNeverAutoQuestion reports the kinds that always render a card. */
export function isNeverAutoQuestion(kind: QuestionKind | string | null | undefined): boolean {
  return typeof kind === "string" && (NEVER_AUTO_APPROVAL_KINDS as readonly string[]).includes(kind);
}

/**
 * shouldRenderQuestion decides whether a question card is shown. In ask mode
 * every card renders; in all_safe only the never-auto kinds do, because
 * the core auto-answers everything else (a stale frame must not show them).
 */
export function shouldRenderQuestion(
  kind: QuestionKind | string | null | undefined,
  mode: ApprovalPolicy | string | null | undefined,
): boolean {
  // v0.8.2: the clarifying question is never auto-answered, in any mode.
  if (mode === "all_safe") {
    return isNeverAutoQuestion(kind) || kind === "clarify";
  }
  return true;
}

/** shouldRenderAnsweredQuestion applies the same suppression to answered cards. */
export function shouldRenderAnsweredQuestion(
  kind: QuestionKind | string | null | undefined,
  mode: ApprovalPolicy | string | null | undefined,
): boolean {
  // v0.8.2: the clarifying question is never auto-answered, in any mode.
  if (mode === "all_safe") {
    return isNeverAutoQuestion(kind) || kind === "clarify";
  }
  return true;
}

/**
 * shouldRenderPlanCard decides whether the plan card/approved line is shown.
 * Under all_safe the core auto-answers the plan approval, so no plan card is
 * painted (F8); under ask the normal R4 behaviour applies.
 */
export function shouldRenderPlanCard(mode: ApprovalPolicy | string | null | undefined): boolean {
  return mode !== "all_safe";
}

/** approvalTooltipFor returns the exact copy for the current mode. */
export function approvalTooltipFor(mode: ApprovalPolicy | string | null | undefined): string {
  if (mode === "all_safe") {
    return APPROVAL_TOOLTIP;
  }
  return `Ask keeps every confirmation. ${APPROVAL_TOOLTIP}`;
}
