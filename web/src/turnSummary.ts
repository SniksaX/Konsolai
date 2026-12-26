// The replies that the server stores for a finish call. They are never an answer.

/** The synthetic finish reply old servers stored when a turn ended. */
export const SYNTHETIC_FINISH_MARKER = "not executed: turn ended";

/** Track F: an interrupted-before-finish turn stores exactly this reply. */
export const FINISH_INTERRUPTED_REPLY = "turn ended before the finish call was executed";

export function isSyntheticFinishSummary(text: unknown): boolean {
  if (typeof text !== "string") {
    return false;
  }
  return text.trim().toLowerCase() === SYNTHETIC_FINISH_MARKER;
}

/** isInterruptedFinishReply reports the F12 interrupted-turn finish reply. */
export function isInterruptedFinishReply(text: unknown): boolean {
  return typeof text === "string" && text.trim().toLowerCase() === FINISH_INTERRUPTED_REPLY;
}

/** isSuppressedFinishReplyText is true for both never-rendered reply markers. */
export function isSuppressedFinishReplyText(text: unknown): boolean {
  return isSyntheticFinishSummary(text) || isInterruptedFinishReply(text);
}
