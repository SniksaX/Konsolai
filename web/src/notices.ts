// v0.8.3: repeated notices. A muted notice that says the same thing on every
// turn (such as "MCP server X is rooted outside this project") is shown in the
// first turn of a session that emits it, not again in the later turns. Per-turn
// facts (recalled memories, a cut answer, the intent badge) are always shown.

import type { NoticeData } from "./types.ts";

/**
 * NoticeMemory maps a notice text to the notice frame that first carried it in
 * the session. The live reducer keeps each frame's object as it is, so the
 * first turn keeps showing its own notice and a later turn's copy is a
 * different object.
 */
export type NoticeMemory = Map<string, NoticeData>;

const PER_TURN_PREFIXES: readonly string[] = ["recalled ", "· "];

/** onceKey is the dedup key of a session-static notice, or null when the notice is always shown. */
export function onceKey(notice: NoticeData): string | null {
  const text = typeof notice?.text === "string" ? notice.text.trim() : "";
  if (notice?.level !== "muted" || text.length === 0) {
    return null;
  }
  if (PER_TURN_PREFIXES.some((prefix) => text.startsWith(prefix))) {
    return null;
  }
  return text;
}

/**
 * noticesOncePerSession keeps the notices to show: a session-static notice is
 * shown only as the first frame that carried it in the session (a repeat in
 * the same turn or a later turn is dropped). memory is the session's record;
 * it is updated in place.
 */
export function noticesOncePerSession(notices: readonly NoticeData[], memory: NoticeMemory): readonly NoticeData[] {
  const out: NoticeData[] = [];
  for (const notice of notices) {
    const key = onceKey(notice);
    if (key === null) {
      out.push(notice);
      continue;
    }
    const first = memory.get(key);
    if (first === undefined) {
      memory.set(key, notice);
    } else if (first !== notice) {
      continue;
    }
    out.push(notice);
  }
  return out;
}
