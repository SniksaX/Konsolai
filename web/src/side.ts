// The two sides of the sidebar, Chat and Code: which one is shown, what stands
// on it, and what waits on the one that is hidden.

import { sessionsOf } from "./sessionRows.ts";
import type { NowRow } from "./sessionRows.ts";
import type { ProjectGroup, SessionKind, SessionSummary } from "./types.ts";

export const SIDES: readonly { readonly kind: SessionKind; readonly name: string }[] = [
  { kind: "chat", name: "Chat" },
  { kind: "code", name: "Code" },
];

/** The storage key of the last side. */
export const SIDE_KEY = "konsolai.side";

/** readSide is the last side: that of this tab, else that of the browser, else Code. */
export function readSide(...stores: readonly (Pick<Storage, "getItem"> | null | undefined)[]): SessionKind {
  for (const store of stores) {
    try {
      const value = store?.getItem(SIDE_KEY);
      if (value === "chat" || value === "code") {
        return value;
      }
    } catch {
      // Storage is closed in some private windows.
    }
  }
  return "code";
}

export function writeSide(side: SessionKind, ...stores: readonly (Pick<Storage, "setItem"> | null | undefined)[]): void {
  for (const store of stores) {
    try {
      store?.setItem(SIDE_KEY, side);
    } catch {
      // The choice counts for this visit.
    }
  }
}

function groupSide(project: ProjectGroup): SessionKind {
  return project.chats === true ? "chat" : "code";
}

/** onSide keeps the groups of one side. */
export function onSide(projects: readonly ProjectGroup[], side: SessionKind): readonly ProjectGroup[] {
  return projects.filter((project) => project !== null && typeof project === "object" && groupSide(project) === side);
}

/** sideOf is the side of a listed session; null when the list does not have it. */
export function sideOf(projects: readonly ProjectGroup[], sessionId: string): SessionKind | null {
  const group = projects.find((project) => project !== null && typeof project === "object" && sessionsOf(project).some((session) => session?.id === sessionId));
  return group === undefined ? null : groupSide(group);
}

/** waitingBySide counts the sessions that wait for the user. */
export function waitingBySide(rows: readonly NowRow[]): Readonly<Record<SessionKind, number>> {
  const count = (side: SessionKind): number => rows.filter((row) => row.kind === "waiting" && row.side === side).length;
  return { chat: count("chat"), code: count("code") };
}

/** waitingWords is "1 session waits for you". */
export function waitingWords(side: SessionKind, count: number): string {
  const name = side === "chat" ? "chat" : "session";
  return count === 1 ? `1 ${name} waits for you` : `${count} ${name}s wait for you`;
}

/** The chats of one stretch of days. */
export interface ChatDays {
  readonly name: "Today" | "Yesterday" | "Earlier";
  readonly sessions: readonly SessionSummary[];
}

/** lastUsed is the time of the last activity, or null when nobody knows it. */
function lastUsed(session: SessionSummary, now: number): number | null {
  const at = typeof session.updated_at === "string" ? Date.parse(session.updated_at) : Number.NaN;
  if (Number.isFinite(at)) {
    return at;
  }
  return typeof session.age_ms === "number" ? now - session.age_ms : null;
}

/** chatDays groups chats by the days of this computer and keeps their order. */
export function chatDays(sessions: readonly SessionSummary[], now: number): readonly ChatDays[] {
  const day = new Date(now);
  day.setHours(0, 0, 0, 0);
  const today = day.getTime();
  day.setDate(day.getDate() - 1);
  const yesterday = day.getTime();
  const nameOf = (session: SessionSummary): ChatDays["name"] => {
    const at = lastUsed(session, now);
    return at === null || at < yesterday ? "Earlier" : at < today ? "Yesterday" : "Today";
  };
  return (["Today", "Yesterday", "Earlier"] as const)
    .map((name) => ({ name, sessions: sessions.filter((session) => nameOf(session) === name) }))
    .filter((group) => group.sessions.length > 0);
}
