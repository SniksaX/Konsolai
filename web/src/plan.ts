// What the live answers say about the plan. Pure: the caller passes the reducer state.

import type { LiveState } from "./live.ts";

/** planApprovedFromLive reports the last answered plan_approval decision (R4). */
export function planApprovedFromLive(live: LiveState | undefined): boolean | null {
  if (live === undefined) {
    return null;
  }
  let result: boolean | null = null;
  for (const answered of live.answered) {
    if (answered.question.kind !== "plan_approval") {
      continue;
    }
    const label = answered.label.trim().toLowerCase();
    result = !(label.includes("reject") || label.includes("quit") || label.includes("no"));
  }
  return result;
}
