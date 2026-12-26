// The sidebar rows without markup: which sessions stand under "Now", and the
// mark, the words and the cut title of a row.

import type { GlyphName } from "./glyphs.tsx";
import { waitingText } from "./review.ts";
import { needsAnswer } from "./turns.ts";
import type { RunningTurnView } from "./turns.ts";
import type { ProjectGroup, SessionKind, SessionSummary } from "./types.ts";

export type NowKind = "waiting" | "running";

/** One session under "Now". */
export interface NowRow {
  readonly sessionId: string;
  readonly kind: NowKind;
  readonly mark: GlyphName;
  /** What it waits for, "Working", or "Stopping". */
  readonly text: string;
  readonly title: string;
  /** The name of its project, because the row does not stand under it. */
  readonly folder: string;
  readonly side: SessionKind;
  /** Null when the list does not have the session: it can be opened and stopped, not renamed. */
  readonly session: SessionSummary | null;
  /** The turn that Stop ends; null when no turn is known. */
  readonly turnId: string | null;
  /** Stop was asked for, so it cannot be asked again. */
  readonly stopping: boolean;
}

export interface NowSources {
  readonly projects: readonly ProjectGroup[];
  readonly views: readonly RunningTurnView[];
  /** Sessions with a running turn that has no view yet. */
  readonly runningIds?: ReadonlySet<string>;
  /** Session id to its first message, for a running session that is not stored. */
  readonly titles?: Readonly<Record<string, string>>;
  /** With a search the projects hold only the hits, so a session outside them is no hit. */
  readonly search?: string;
}

export function sessionsOf(project: ProjectGroup): readonly SessionSummary[] {
  return Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : [];
}

export function sessionTitle(session: SessionSummary): string {
  return typeof session.title === "string" && session.title.trim().length > 0 ? session.title.trim() : "Untitled session";
}

export function projectName(project: ProjectGroup): string {
  return project.label !== undefined && project.label.trim().length > 0 ? project.label : project.name;
}

/** sessionMark is the mark of a session that is not under "Now". */
export function sessionMark(status: string): GlyphName {
  return status === "failed" ? "bad" : "dot";
}

function oneLine(value: string): string {
  return value.replace(/\s+/g, " ").trim();
}

function questionText(view: RunningTurnView): string {
  const question = view.pendingQuestion;
  return question !== null && needsAnswer(question) ? oneLine(waitingText(question)) : "Waits for your answer";
}

function lastPart(path: string): string {
  return path.split("/").filter((part) => part.length > 0).pop() ?? "";
}

/** nowRows lists the sessions that wait for the user, then those that run. */
export function nowRows({ projects, views, runningIds, titles = {}, search = "" }: NowSources): readonly NowRow[] {
  const known = new Map<string, { readonly session: SessionSummary; readonly folder: string; readonly side: SessionKind }>();
  for (const project of projects) {
    for (const session of sessionsOf(project)) {
      if (!known.has(session.id)) {
        known.set(session.id, { session, folder: projectName(project), side: project.chats === true ? "chat" : "code" });
      }
    }
  }
  const rows = new Map<string, NowRow>();
  const add = (sessionId: string, kind: NowKind, text: string, view?: RunningTurnView): void => {
    const entry = known.get(sessionId);
    if (rows.has(sessionId) || (entry === undefined && (view === undefined || search.trim().length > 0))) {
      return;
    }
    const folder = entry?.folder ?? lastPart(view?.workspace ?? "");
    rows.set(sessionId, {
      sessionId,
      kind,
      mark: kind === "waiting" ? "warn" : "run",
      text,
      title: entry !== undefined ? sessionTitle(entry.session) : (titles[sessionId] ?? "").length > 0 ? titles[sessionId]! : folder.length > 0 ? `Session in ${folder}` : "Untitled session",
      folder,
      // A turn of a chat has no folder.
      side: entry?.side ?? ((view?.workspace ?? "").length > 0 ? "code" : "chat"),
      session: entry?.session ?? null,
      turnId: view?.turnId ?? null,
      stopping: view?.stopping === true,
    });
  };
  // A turn that stops waits for nobody any more.
  for (const view of views.filter((item) => item.waitingForAnswer && !item.stopping)) {
    add(view.sessionId, "waiting", questionText(view), view);
  }
  for (const view of views) {
    add(view.sessionId, "running", view.stopping ? "Stopping" : "Working", view);
  }
  for (const id of runningIds ?? []) {
    add(id, "running", "Working");
  }
  return [...rows.values()];
}

/**
 * cutTitle shortens a title that does not fit: it ends after a whole word, with
 * an ellipsis. A first word that is too long stays, the style breaks it.
 */
export function cutTitle(title: string, fits: (text: string) => boolean): string {
  if (fits(title)) {
    return title;
  }
  const words = title.split(/\s+/);
  const upTo = (count: number): string => `${words.slice(0, count).join(" ").replace(/[,.;:]+$/, "")}\u2026`;
  let low = 0;
  let high = words.length - 1;
  while (low < high) {
    const middle = Math.ceil((low + high) / 2);
    if (fits(upTo(middle))) {
      low = middle;
    } else {
      high = middle - 1;
    }
  }
  return low === 0 ? title : upTo(low);
}
