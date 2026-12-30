// History management (WEB-18 H): the page's clear-dialog metadata readers and
// the pure sidebar/project-list updates for delete and rename. The server is
// authoritative; these helpers let the sidebar update immediately and keep a
// deleted/renamed session from flashing back until the next refresh.

import type {
  ClearCounts,
  WorkspacesResponse,
  ClearMetadata,
  ClearScope,
  ClearScopeInfo,
  ProjectGroup,
  SessionSummary,
} from "./types.ts";
import { splitQuote } from "./quote.ts";
import { readArray, readBool, readNumber, readRecord, readTrimmed, readText } from "./read.ts";
import { chatsGroup, withChats, workspacesToProjects } from "./workspace.ts";

function normalizeScope(value: unknown): ClearScope | null {
  const scope = readTrimmed(value).toLowerCase();
  if (scope === "project") {
    return "project";
  }
  if (scope === "all") {
    return "all";
  }
  return null;
}

/** readClearScopeInfo reads one {scope, confirm} pair from the metadata. */
export function readClearScopeInfo(value: unknown): ClearScopeInfo | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const scope = normalizeScope(record["scope"]);
  const confirm = readText(record["confirm"]);
  if (scope === null || confirm.length === 0) {
    return null;
  }
  return { scope, confirm };
}

/**
 * readClearMetadata reads GET /api/sessions/clear. A missing scope or an
 * unknown shape keeps only the valid scopes; null means the route is absent.
 */
export function readClearMetadata(value: unknown): ClearMetadata | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const scopes: ClearScopeInfo[] = [];
  for (const raw of readArray(record["scopes"])) {
    const info = readClearScopeInfo(raw);
    if (info !== null && !scopes.some((existing) => existing.scope === info.scope)) {
      scopes.push(info);
    }
  }
  if (scopes.length === 0) {
    return null;
  }
  return {
    scopes,
    includeFactsDefault: readBool(record["include_facts_default"]) === true,
    factsNote: readText(record["facts"]),
  };
}

function countOf(record: Record<string, unknown> | null, names: readonly string[]): number | null {
  if (record === null) {
    return null;
  }
  for (const name of names) {
    const parsed = readNumber(record[name]);
    if (parsed !== null) {
      return Math.max(0, Math.trunc(parsed));
    }
  }
  return null;
}

/** readClearCounts reads POST /api/sessions/clear's deleted counts. */
export function readClearCounts(value: unknown): ClearCounts {
  const record = readRecord(value);
  const nested = record !== null ? record["deleted"] : null;
  const counts = readRecord(nested) ?? readRecord(record) ?? null;
  return {
    sessions: countOf(counts, ["sessions"]),
    messages: countOf(counts, ["messages"]),
    actions: countOf(counts, ["actions"]),
    fileChanges: countOf(counts, ["file_changes"]),
    turnStats: countOf(counts, ["turn_stats"]),
    userFacts: countOf(counts, ["user_facts"]),
    projectFacts: countOf(counts, ["project_facts"]),
  };
}

function sessionsOf(project: ProjectGroup): readonly SessionSummary[] {
  return Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : [];
}

function sessionName(session: SessionSummary): string {
  return readTrimmed(session.title).length > 0 ? session.title : "Untitled session";
}

/** findProjectOfSession returns the project id containing the session. */
export function findProjectOfSession(projects: readonly ProjectGroup[], sessionId: string): string | null {
  for (const project of projects) {
    for (const session of sessionsOf(project)) {
      if (session !== null && typeof session === "object" && session.id === sessionId) {
        return project.id;
      }
    }
  }
  return null;
}

export function findSession(projects: readonly ProjectGroup[], sessionId: string): SessionSummary | null {
  for (const project of projects) {
    for (const session of sessionsOf(project)) {
      if (session !== null && typeof session === "object" && session.id === sessionId) {
        return session;
      }
    }
  }
  return null;
}

export function countSessions(projects: readonly ProjectGroup[]): number {
  return projects.reduce((count, project) => count + sessionsOf(project).length, 0);
}

/** removeSessionFromProjects removes one row; empty projects disappear too. */
export function removeSessionFromProjects(
  projects: readonly ProjectGroup[],
  sessionId: string,
): readonly ProjectGroup[] {
  const next: ProjectGroup[] = [];
  for (const project of projects) {
    const sessions = sessionsOf(project).filter((session) => session.id !== sessionId);
    if (sessions.length === 0) {
      continue;
    }
    next.push({ ...project, sessions });
  }
  return next;
}

/** renameSessionInProjects replaces one title without a network round trip. */
export function renameSessionInProjects(
  projects: readonly ProjectGroup[],
  sessionId: string,
  title: string,
): readonly ProjectGroup[] {
  const trimmed = readTrimmed(title);
  if (trimmed.length === 0) {
    return projects;
  }
  return projects.map((project) => ({
    ...project,
    sessions: sessionsOf(project).map((session) => (session.id === sessionId ? { ...session, title: trimmed } : session)),
  }));
}

/** firstSessionId is the sessions-list selection fallback. */
export function firstSessionId(projects: readonly ProjectGroup[]): string | null {
  for (const project of projects) {
    for (const session of sessionsOf(project)) {
      if (session !== null && typeof session === "object" && typeof session.id === "string" && session.id.length > 0) {
        return session.id;
      }
    }
  }
  return null;
}

/**
 * sessionIdAfterDelete picks the row to select after deleting `deletedId`:
 * the current selection when it survived, else the next row after the deleted
 * one, else the previous row, else null.
 */
export function sessionIdAfterDelete(
  projects: readonly ProjectGroup[],
  deletedId: string,
  selectedId: string | null,
): string | null {
  const ids: string[] = [];
  for (const project of projects) {
    for (const session of sessionsOf(project)) {
      if (session !== null && typeof session === "object" && typeof session.id === "string") {
        ids.push(session.id);
      }
    }
  }
  if (selectedId !== null && selectedId !== deletedId && ids.includes(selectedId)) {
    return selectedId;
  }
  const index = ids.indexOf(deletedId);
  if (index < 0) {
    return firstSessionId(projects);
  }
  const next = ids[index + 1];
  if (next !== undefined) {
    return next;
  }
  const previous = ids[index - 1];
  return previous !== undefined ? previous : null;
}

/** sessionTitleOf is a readable label for a confirmation dialog. */
export function sessionTitleOf(session: SessionSummary | null): string {
  return session === null ? "" : sessionName(session);
}

export interface TitleCheck {
  readonly ok: boolean;
  /** The trimmed title the page would send. */
  readonly value: string;
  /** A readable reason when ok is false. */
  readonly error: string | null;
}

/**
 * validateTitle mirrors the server's PATCH title rules: control runes are
 * stripped, the title is trimmed, and a rune length of 1..120 is accepted.
 * The server is still authoritative; this only prevents an obvious 400.
 */
export function validateTitle(value: unknown): TitleCheck {
  const raw = readText(value);
  let cleaned = "";
  for (const character of raw) {
    const code = character.codePointAt(0) ?? 0;
    if (code < 0x20 || (code >= 0x7f && code < 0xa0) || code === 0x7f) {
      continue;
    }
    cleaned += character;
  }
  cleaned = cleaned.trim();
  const length = [...cleaned].length;
  if (length === 0) {
    return { ok: false, value: cleaned, error: "A title is required (1-120 characters)." };
  }
  if (length > 120) {
    return { ok: false, value: cleaned, error: "The title is too long (max 120 characters)." };
  }
  return { ok: true, value: cleaned, error: null };
}

/**
 * readRenamedTitle reads the PATCH echo {"id","title"}. The server normalizes
 * the title (control runes stripped, trimmed), so the sidebar should show the
 * stored value, not the draft.
 */
export function readRenamedTitle(value: unknown, fallback: string): string {
  const record = readRecord(value);
  if (record === null) {
    return fallback;
  }
  const title = readTrimmed(record["title"]);
  return title.length > 0 ? title : fallback;
}

/** clearSummaryText is the readable banner after a successful clear. */
export function clearSummaryText(
  scope: ClearScope,
  counts: ClearCounts,
): string {
  const which = scope === "project" ? "this project" : "all sessions";
  const parts: string[] = [];
  if (counts.sessions !== null) {
    parts.push(`${counts.sessions} session${counts.sessions === 1 ? "" : "s"}`);
  }
  const facts = (counts.userFacts ?? 0) + (counts.projectFacts ?? 0);
  if (counts.userFacts !== null || counts.projectFacts !== null) {
    parts.push(`${facts} remembered fact${facts === 1 ? "" : "s"}`);
  }
  return parts.length > 0 ? `Cleared ${parts.join(" and ")} from ${which}.` : `Cleared history from ${which}.`;
}

// ---- WEB-24 F6: the optimistic row for a brand-new session ----------------

/** The synthetic id of the not-yet-created session row in the sidebar. */
export const OPTIMISTIC_SESSION_ID = "optimistic:new-session";

export interface OptimisticSession {
  readonly id: string;
  readonly title: string;
  /** The workspace directory the new session starts in. */
  readonly workspace: string;
  /** A chat has no workspace and stands with the chats. */
  readonly chat?: boolean;
  /** The project that it was started in. */
  readonly project?: number;
}

/** optimisticSessionTitle keeps the row/top-bar title from the first message. */
export function optimisticSessionTitle(text: string): string {
  // A quote is no title when there is a question below it.
  const { text: said } = splitQuote(readTrimmed(text));
  const trimmed = said.length > 0 ? said : readTrimmed(text);
  if (trimmed.length === 0) {
    return "New session";
  }
  // The same cut as on the server: after a whole word, with an ellipsis.
  const letters = Array.from(trimmed);
  const cut = letters.slice(0, 80).join("");
  const word = cut.replace(/\s+\S*$/, "");
  return letters.length <= 80 || word === cut ? cut : `${word}…`;
}

/**
 * mergeOptimisticSession adds the pending first-message row to the sidebar
 * immediately. Once the server's row is present (same id), nothing is added,
 * so the optimistic row is replaced by the real one without a duplicate.
 */
export function mergeOptimisticSession(
  projects: readonly ProjectGroup[],
  optimistic: OptimisticSession | null,
): readonly ProjectGroup[] {
  if (optimistic === null) {
    return projects;
  }
  if (findSession(projects, optimistic.id) !== null) {
    return projects;
  }
  const summary: SessionSummary = {
    id: optimistic.id,
    title: optimistic.title,
    status: "active",
    age_ms: 0,
    updated_at: null,
    ...(optimistic.project !== undefined ? { project_id: optimistic.project } : {}),
  };
  if (optimistic.chat === true) {
    const chats = projects.find((project) => project.chats === true);
    return [chatsGroup([{ ...summary, kind: "chat" }, ...(chats?.sessions ?? [])]), ...projects.filter((project) => project !== chats)];
  }
  const workspace = optimistic.workspace;
  if (workspace.length > 0) {
    for (const project of projects) {
      if (project.workspace === workspace || project.id === workspace) {
        return projects.map((item) => (item === project ? { ...item, sessions: [summary, ...sessionsOf(item)] } : item));
      }
    }
    return [
      {
        id: workspace,
        name: workspace.split("/").filter((part) => part.length > 0).pop() ?? workspace,
        sessions: [summary],
        workspace,
      },
      ...projects,
    ];
  }
  const first = projects[0];
  if (first !== undefined) {
    return projects.map((project) => (project === first ? { ...project, sessions: [summary, ...sessionsOf(project)] } : project));
  }
  return [{ id: "", name: "New session", sessions: [summary] }];
}

/** replaceOptimisticSessionId turns the synthetic row into the created one. */
export function replaceOptimisticSessionId(
  optimistic: OptimisticSession | null,
  sessionId: string,
  title?: string,
): OptimisticSession | null {
  if (optimistic === null || sessionId.length === 0) {
    return optimistic;
  }
  return { ...optimistic, id: sessionId, ...(title !== undefined && title.length > 0 ? { title } : {}) };
}

// ---- WEB-28 Q1: keep every project source in sync -------------------------

/**
 * renameSessionInWorkspaces renames one session title in the workspaces source
 * (the sidebar's preferred source), keeping group and session order; every
 * other workspace/session is untouched.
 */
export function renameSessionInWorkspaces(
  workspaces: WorkspacesResponse | null,
  sessionId: string,
  title: string,
): WorkspacesResponse | null {
  if (workspaces === null) {
    return null;
  }
  const trimmed = readTrimmed(title);
  if (trimmed.length === 0) {
    return workspaces;
  }
  return {
    ...workspaces,
    workspaces: workspaces.workspaces.map((workspace) => ({
      ...workspace,
      sessions: workspace.sessions.map((session) => (session.id === sessionId ? { ...session, title: trimmed } : session)),
    })),
  };
}

/**
 * removeSessionFromWorkspaces removes only that session id from its workspace.
 * A workspace left with no sessions keeps its folder row: whether the folder is
 * still listed is the server's list to decide after refreshWorkspaces.
 */
export function removeSessionFromWorkspaces(
  workspaces: WorkspacesResponse | null,
  sessionId: string,
): WorkspacesResponse | null {
  if (workspaces === null) {
    return null;
  }
  return {
    ...workspaces,
    workspaces: workspaces.workspaces.map((workspace) => ({
      ...workspace,
      sessions: workspace.sessions.filter((session) => session.id !== sessionId),
    })),
  };
}

export interface SidebarProjectSources {
  /** boot.projects when the boot is ready, else null. */
  readonly readyProjects: readonly ProjectGroup[] | null;
  readonly workspaceData: WorkspacesResponse | null;
  readonly optimistic: OptimisticSession | null;
}

/**
 * sidebarProjectsFor is the single source of truth for the sidebar groups:
 * the workspaces response wins when present (so live rename/delete/clear and
 * approval updates must update it), otherwise boot.projects; the optimistic
 * first-message row is merged last.
 */
export function sidebarProjectsFor(sources: SidebarProjectSources): readonly ProjectGroup[] {
  const base =
    sources.workspaceData !== null ? workspacesToProjects(sources.workspaceData) : withChats(sources.readyProjects ?? []);
  return mergeOptimisticSession(base, sources.optimistic);
}

// ---- 0.7.1: a reload keeps the tab's session ------------------------------

/** The sessionStorage key of the session this tab shows. */
export const LAST_SESSION_KEY = "konsolai.web.lastSession";

type TabStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** readLastSession returns the tab's remembered session id; null when storage fails. */
export function readLastSession(storage: Pick<Storage, "getItem"> | null | undefined): string | null {
  try {
    const value = storage?.getItem(LAST_SESSION_KEY) ?? null;
    return value !== null && value.trim().length > 0 ? value.trim() : null;
  } catch {
    return null;
  }
}

/** writeLastSession remembers (or forgets, with null) the tab's session. */
export function writeLastSession(storage: TabStorage | null | undefined, id: string | null): void {
  try {
    if (id === null || id.length === 0) {
      storage?.removeItem(LAST_SESSION_KEY);
    } else {
      storage?.setItem(LAST_SESSION_KEY, id);
    }
  } catch {
    // A private window: the reload falls back to the most recent session.
  }
}

/**
 * initialSessionId is the session a fresh page opens: the one this tab was
 * showing when it still exists, else the most recently active session of any
 * project (the server sorts project groups by name, not by activity).
 */
export function initialSessionId(projects: readonly ProjectGroup[], remembered: string | null): string | null {
  const sessions = projects.flatMap((project) =>
    Array.isArray(project?.sessions) ? (project.sessions as readonly (SessionSummary | null | undefined)[]) : [],
  ).filter((item): item is SessionSummary => item !== null && item !== undefined && typeof item === "object" && typeof item.id === "string");
  if (remembered !== null && sessions.some((item) => item.id === remembered)) {
    return remembered;
  }
  let best: SessionSummary | null = null;
  let bestAt = Number.NEGATIVE_INFINITY;
  for (const item of sessions) {
    const at = typeof item.updated_at === "string" ? Date.parse(item.updated_at) : Number.NaN;
    const score = Number.isFinite(at) ? at : typeof item.age_ms === "number" ? Date.now() - item.age_ms : Number.NEGATIVE_INFINITY;
    if (best === null || score > bestAt) {
      best = item;
      bestAt = score;
    }
  }
  return best?.id ?? null;
}

/**
 * runningSessionToOpen is the session a fresh page opens while turns run: the
 * one this tab was showing, so that a reload never puts the question of another
 * chat before the user, else the first one that runs. Null when none runs.
 */
export function runningSessionToOpen(projects: readonly ProjectGroup[], running: readonly string[], remembered: string | null): string | null {
  const first = running[0];
  if (first === undefined) {
    return null;
  }
  const shown = remembered !== null && (running.includes(remembered) || initialSessionId(projects, remembered) === remembered);
  return shown ? remembered : first;
}
