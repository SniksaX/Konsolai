// The sidebar rows without markup: which sessions stand under "Now", and the
// mark and the words of a row.

import type { GlyphName } from "./glyphs.tsx";
import { waitingText } from "./review.ts";
import { needsAnswer } from "./turns.ts";
import type { RunningTurnView } from "./turns.ts";
import type { ProjectGroup, SessionSummary } from "./types.ts";

export type NowKind = "waiting" | "running" | "kept";

/** One session under "Now". */
export interface NowRow {
  readonly sessionId: string;
  readonly kind: NowKind;
  readonly mark: GlyphName;
  /** What it waits for, what runs, or how its turn ended. */
  readonly text: string;
  readonly title: string;
  /** The name of its project, because the row does not stand under it. */
  readonly folder: string;
  /** Null when the list does not have the session: it can be opened and stopped, not renamed. */
  readonly session: SessionSummary | null;
  /** The turn that Stop ends; null when no turn is known. */
  readonly turnId: string | null;
}

export interface NowSources {
  readonly projects: readonly ProjectGroup[];
  readonly views: readonly RunningTurnView[];
  /** Sessions with a running turn that has no view yet. */
  readonly runningIds?: ReadonlySet<string>;
  /** Session id to the end of its turn, such as "Nothing kept". */
  readonly kept?: Readonly<Record<string, string>>;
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

function sentence(value: string): string {
  return value.length === 0 ? value : value[0]!.toUpperCase() + value.slice(1);
}

/** runningText says what a turn does now: its first tool, the last check, or the phase of the model. */
export function runningText(view: RunningTurnView): string {
  const tool = view.tools[0];
  if (tool !== undefined) {
    // The summary of a command is "run: make lint".
    const what = oneLine(tool.summary).replace(/^run: /, "") || oneLine(tool.tool);
    return what.length > 0 ? `Running ${what}` : "Running";
  }
  const question = view.pendingQuestion;
  if (question !== null && question.kind === "check_running" && question.title.length > 0) {
    return oneLine(question.title);
  }
  const phase = oneLine(view.phase.replace(/_/g, " "));
  return phase === "waiting first token" ? "Waiting for the first token" : sentence(phase) || "Running";
}

function questionText(view: RunningTurnView): string {
  const question = view.pendingQuestion;
  return question !== null && needsAnswer(question) ? oneLine(waitingText(question)) : "Waits for your answer";
}

function lastPart(path: string): string {
  return path.split("/").filter((part) => part.length > 0).pop() ?? "";
}

/** nowRows lists the sessions that wait for the user, then those that run, then those that ended here. */
export function nowRows({ projects, views, runningIds, kept = {}, titles = {}, search = "" }: NowSources): readonly NowRow[] {
  const known = new Map<string, { readonly session: SessionSummary; readonly folder: string }>();
  for (const project of projects) {
    for (const session of sessionsOf(project)) {
      if (!known.has(session.id)) {
        known.set(session.id, { session, folder: projectName(project) });
      }
    }
  }
  const rows = new Map<string, NowRow>();
  const add = (sessionId: string, kind: NowKind, mark: GlyphName, text: string, view?: RunningTurnView): void => {
    const entry = known.get(sessionId);
    if (rows.has(sessionId) || (entry === undefined && (view === undefined || search.trim().length > 0))) {
      return;
    }
    const folder = entry?.folder ?? lastPart(view?.workspace ?? "");
    rows.set(sessionId, {
      sessionId,
      kind,
      mark,
      text,
      title: entry !== undefined ? sessionTitle(entry.session) : (titles[sessionId] ?? "").length > 0 ? titles[sessionId]! : folder.length > 0 ? `Session in ${folder}` : "Untitled session",
      folder,
      session: entry?.session ?? null,
      turnId: view?.turnId ?? null,
    });
  };
  for (const view of views.filter((item) => item.waitingForAnswer)) {
    add(view.sessionId, "waiting", "warn", questionText(view), view);
  }
  for (const view of views) {
    add(view.sessionId, "running", "run", runningText(view), view);
  }
  for (const id of runningIds ?? []) {
    add(id, "running", "run", "Running");
  }
  for (const [id, text] of Object.entries(kept)) {
    if (text.trim().length > 0) {
      add(id, "kept", /^nothing/i.test(text) ? "dot" : "ok", oneLine(text));
    }
  }
  return [...rows.values()];
}
