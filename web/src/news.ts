// Notifications: what to tell a user who looks at something else. A conversation
// that begins to wait for an answer, or whose work is over, is told once. Only
// the name of the conversation is said, never a text of it.

import type { NowRow } from "./sessionRows.ts";
import { askedThrough, asksUser, teamWorks } from "./teams.ts";
import type { Team } from "./teams.ts";

/** Page-setting storage key (no config key): on only after a yes of the user. */
export const NOTICES_KEY = "konsolai.web.notices";
/** A state has to hold this long: between two steps a conversation can look idle. */
export const SETTLED_MS = 2000;

export type WorkState = "works" | "asks";

export interface Work {
  readonly id: string;
  readonly title: string;
  readonly state: WorkState;
}

export interface Notice {
  readonly id: string;
  readonly title: string;
  readonly kind: "asks" | "over";
}

/** workOf is every conversation that works or waits for the user, also those of teams. */
export function workOf(rows: readonly NowRow[], teams: readonly Team[]): readonly Work[] {
  const own = rows.map((row): Work => ({ id: row.sessionId, title: row.title, state: row.kind === "waiting" ? "asks" : "works" }));
  const through = askedThrough(teams);
  const ofTeams = teams.flatMap((team) =>
    team.sessions.flatMap((session): Work[] => {
      const title = session.title.trim().length > 0 ? session.title : team.name;
      // The general lead shows this question, so the user hears of it from there.
      return through.has(session.id) ? [{ id: session.id, title, state: "works" }] : asksUser(session) ? [{ id: session.id, title, state: "asks" }] : teamWorks({ ...team, sessions: [session] }) ? [{ id: session.id, title, state: "works" }] : [];
    }),
  );
  const known = new Set(ofTeams.map((work) => work.id));
  return [...ofTeams, ...own.filter((work) => !known.has(work.id))];
}

/** noticesOf compares two moments. Without a moment before, as after a reload, nothing is new. */
export function noticesOf(before: readonly Work[] | null, now: readonly Work[]): readonly Notice[] {
  if (before === null) {
    return [];
  }
  const was = new Map(before.map((work) => [work.id, work.state]));
  const is = new Set(now.map((work) => work.id));
  return [
    ...now.filter((work) => work.state === "asks" && was.get(work.id) !== "asks").map((work): Notice => ({ id: work.id, title: work.title, kind: "asks" })),
    ...before.filter((work) => !is.has(work.id)).map((work): Notice => ({ id: work.id, title: work.title, kind: "over" })),
  ];
}

export function noticeWords(notice: Notice): string {
  return notice.kind === "asks" ? "Waits for your answer" : "The work is over";
}

export function readNotices(storage: Pick<Storage, "getItem"> | null): boolean {
  try {
    return storage?.getItem(NOTICES_KEY) === "on";
  } catch {
    return false;
  }
}

export function writeNotices(storage: Pick<Storage, "setItem"> | null, on: boolean): void {
  try {
    storage?.setItem(NOTICES_KEY, on ? "on" : "off");
  } catch {
    // A full or closed storage: the choice counts for this page.
  }
}

export const NO_NOTICES = "This browser shows no notifications for this page.";
export const BLOCKED = "The browser blocks them for this page. Allow notifications next to the address, then save again.";

/** askForNotices asks the browser. It gives the reason when there will be none, or "". */
export async function askForNotices(): Promise<string> {
  if (typeof Notification === "undefined") {
    return NO_NOTICES;
  }
  return (await Notification.requestPermission()) === "granted" ? "" : BLOCKED;
}

/** showNotice shows one of the system. A newer one of the same conversation takes its place. */
export function showNotice(notice: Notice, onOpen: (id: string) => void): void {
  if (typeof Notification === "undefined" || Notification.permission !== "granted") {
    return;
  }
  try {
    const shown = new Notification(notice.title, { body: noticeWords(notice), tag: `konsolai-${notice.id}`, icon: "/favicon.ico" });
    shown.onclick = () => {
      window.focus();
      onOpen(notice.id);
      shown.close();
    };
  } catch {
    // Some phones allow them only to an installed page.
  }
}
