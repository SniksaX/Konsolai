import type { Message } from "./types.ts";

/** How the Retry button of a failed turn starts the new attempt. */
export type RetryRoute = "regenerate" | "send";

/**
 * retryRoute decides how a failed turn is retried. When the session's stored
 * tail is that turn (its user message, then at most tool calls and tool rows,
 * no answer), the retry replays the stored message through regenerate, so no
 * second user message is stored. Anything else (no stored detail yet, another
 * text, an answered earlier copy of the same text) sends a new turn.
 */
export function retryRoute(messages: readonly Message[] | null | undefined, text: string): RetryRoute {
  if (messages === null || messages === undefined) {
    return "send";
  }
  const wanted = text.trim();
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]!;
    if (m.role === "user") {
      return wanted.length > 0 && m.content.trim() === wanted ? "regenerate" : "send";
    }
    if (m.role === "assistant" && (m.tool_calls === null || m.tool_calls.length === 0) && m.content.trim().length > 0) {
      return "send";
    }
  }
  return "send";
}
