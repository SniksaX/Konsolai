// R5 workspace/file-browser contract readers and pure UI helpers.

import type { FsEntry, FsListResponse, ProjectGroup, SessionSummary, WorkspaceInfo, WorkspacesResponse } from "./types.ts";
import { isRecord, readArray, readBool, readNumber, readText, readTrimmed } from "./read.ts";

export function readSessions(value: unknown): readonly SessionSummary[] {
  return readArray(value).map(readSessionSummary).filter((session): session is SessionSummary => session !== null);
}

function readSessionSummary(value: unknown): SessionSummary | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const id = readTrimmed(record["id"]);
  if (id.length === 0) {
    return null;
  }
  const status = readTrimmed(record["status"]);
  const sessionStatus = status === "active" || status === "failed" ? status : "finished";
  return {
    id,
    ...(record["kind"] === "chat" ? { kind: "chat" as const } : {}),
    title: readText(record["title"]),
    status: sessionStatus,
    age_ms: readNumber(record["age_ms"]),
    updated_at: typeof record["updated_at"] === "string" ? (record["updated_at"] as string) : null,
    // B7: a restarted server sends these persisted fields in the same session
    // row (GET /api/workspaces); dropping them emptied the failed tooltip.
    ...(typeof record["approval_mode"] === "string" ? { approval_mode: record["approval_mode"] as SessionSummary["approval_mode"] } : {}),
    ...(typeof record["cwd"] === "string" ? { cwd: record["cwd"] } : {}),
    ...(typeof record["last_reason"] === "string" ? { last_reason: record["last_reason"] } : {}),
    ...(typeof record["project_id"] === "number" ? { project_id: record["project_id"] } : {}),
    ...(typeof record["project_home"] === "number" ? { project_home: record["project_home"] } : {}),
  };
}

/** readWorkspace normalizes one workspace row (sessions keep the list shape). */
export function readWorkspace(value: unknown): WorkspaceInfo | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const path = readTrimmed(record["path"]);
  if (path.length === 0) {
    return null;
  }
  const id = readTrimmed(record["id"]);
  return {
    ...(id.length > 0 ? { id } : {}),
    path,
    name: readTrimmed(record["name"]) || basename(path),
    last_activity: readText(record["last_activity"]),
    current: readBool(record["current"]) === true,
    sessions: readSessions(record["sessions"]),
  };
}

/** readWorkspaces accepts {current,workspaces} or a bare array. */
export function readWorkspaces(value: unknown): WorkspacesResponse | null {
  const record = isRecord(value) ? value : null;
  const source = record !== null ? record["workspaces"] : value;
  if (!Array.isArray(source)) {
    return null;
  }
  const workspaces: WorkspaceInfo[] = [];
  for (const raw of source) {
    const workspace = readWorkspace(raw);
    if (workspace !== null) {
      workspaces.push(workspace);
    }
  }
  const current = record !== null ? readTrimmed(record["current"]) : "";
  return {
    current: current.length > 0 ? current : (workspaces[0]?.path ?? ""),
    workspaces,
    ...(record !== null && Array.isArray(record["chats"]) ? { chats: readSessions(record["chats"]) } : {}),
  };
}

/** The localStorage key of the folders this viewer opened (0.7.1 A12). */
export const OPENED_FOLDERS_KEY = "konsolai.openedFolders";
const OPENED_FOLDERS_CAP = 20;

/** readOpenedFolders returns the opened folders, most recent first; [] when storage fails. */
export function readOpenedFolders(storage: Storage | null | undefined): readonly string[] {
  try {
    const raw = storage?.getItem(OPENED_FOLDERS_KEY) ?? null;
    if (raw === null) {
      return [];
    }
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      return [];
    }
    const paths = parsed.filter((item): item is string => typeof item === "string" && item.startsWith("/")).map((item) => item.trim());
    return [...new Set(paths)].slice(0, OPENED_FOLDERS_CAP);
  } catch {
    return [];
  }
}

/** rememberOpenedFolder records one opened folder first; storage errors are ignored. */
export function rememberOpenedFolder(storage: Storage | null | undefined, path: string): readonly string[] {
  const clean = path.trim();
  const next = clean.startsWith("/") ? [clean, ...readOpenedFolders(storage).filter((item) => item !== clean)].slice(0, OPENED_FOLDERS_CAP) : [...readOpenedFolders(storage)];
  try {
    storage?.setItem(OPENED_FOLDERS_KEY, JSON.stringify(next));
  } catch {
    // A private window or a full quota: the folder still shows this visit.
  }
  return next;
}

/**
 * mergeOpenedFolders adds the folders this viewer opened to the server's list
 * (as projects with no session yet) so an opened folder is in the sidebar at
 * once, before its first turn, and after a refresh. chosen is the folder new
 * sessions start in; without one the server's current folder stays current.
 */
export function mergeOpenedFolders(
  response: WorkspacesResponse | null,
  opened: readonly string[],
  chosen: string | null,
): WorkspacesResponse {
  const listed = response?.workspaces ?? [];
  const known = new Set(listed.map((workspace) => workspace.path));
  const added: WorkspaceInfo[] = opened
    .filter((path) => !known.has(path))
    .map((path) => ({ path, name: basename(path), last_activity: "", current: false, sessions: [] }));
  const current = chosen !== null && chosen.length > 0 ? chosen : (response?.current ?? opened[0] ?? "");
  const workspaces = [...added, ...listed].map((workspace) => ({ ...workspace, current: workspace.path === current }));
  return { current, workspaces, ...(response?.chats !== undefined ? { chats: response.chats } : {}) };
}

/** chatsGroup is the one group of the chats: it has no folder, so nothing can start in it. */
export function chatsGroup(sessions: readonly SessionSummary[]): ProjectGroup {
  return { id: "chats", name: "Chats", chats: true, sessions };
}

/** withChats takes the chats out of the groups of GET /api/sessions and puts them first, as one group. */
export function withChats(projects: readonly ProjectGroup[]): readonly ProjectGroup[] {
  const isChat = (session: SessionSummary | null): boolean => session?.kind === "chat";
  const chats = projects.flatMap((project) => (Array.isArray(project?.sessions) ? project.sessions.filter(isChat) : []));
  if (chats.length === 0) {
    return projects;
  }
  const others = projects.flatMap((project) => {
    if (!Array.isArray(project?.sessions) || !project.sessions.some(isChat)) {
      return [project];
    }
    const sessions = project.sessions.filter((session) => !isChat(session));
    return sessions.length > 0 ? [{ ...project, sessions }] : [];
  });
  return [chatsGroup(chats), ...others];
}

/** workspacesToProjects reuses the sidebar project/session list grouping. */
export function workspacesToProjects(response: WorkspacesResponse | null): readonly ProjectGroup[] {
  if (response === null) {
    return [];
  }
  const chats = response.chats ?? [];
  return [
    ...(chats.length > 0 ? [chatsGroup(chats)] : []),
    ...response.workspaces.map((workspace) => ({
      id: workspace.path,
      name: workspace.name.length > 0 ? workspace.name : basename(workspace.path),
      sessions: workspace.sessions,
      workspace: workspace.path,
      ...(workspace.id !== undefined ? { workspaceId: workspace.id } : {}),
    })),
  ];
}

/**
 * projectIdFor is the server's id for a listed folder, or null. The @ routes
 * take this id and never a path, so a folder the server did not list (or has
 * not been told about) has none.
 */
export function projectIdFor(projects: readonly ProjectGroup[], path: string): string | null {
  if (path.length === 0) {
    return null;
  }
  const project = projects.find((item) => item !== null && typeof item === "object" && item.workspace === path);
  const id = project?.workspaceId ?? "";
  return id.length > 0 ? id : null;
}

/** OpenedWorkspace is the answer of POST /api/workspaces/open. */
export interface OpenedWorkspace {
  readonly id: string;
  readonly path: string;
  readonly name: string;
}

/** readOpenedWorkspace reads that answer; an error body or a partial one is null. */
export function readOpenedWorkspace(value: unknown): OpenedWorkspace | null {
  if (!isRecord(value)) {
    return null;
  }
  const id = readTrimmed(value["id"]);
  const path = readTrimmed(value["path"]);
  if (id.length === 0 || path.length === 0) {
    return null;
  }
  return { id, path, name: readTrimmed(value["name"]) || basename(path) };
}

/** homePath writes a path from the home folder, such as "~/shop". Without a known home it stays whole. */
export function homePath(path: string, home: string): string {
  const root = home.replace(/\/+$/, "");
  if (root.length === 0) {
    return path;
  }
  return path === root ? "~" : path.startsWith(`${root}/`) ? `~${path.slice(root.length)}` : path;
}

/** pathParts splits a path before its last name: a long one is cut there, in the middle, and the name stays. */
export function pathParts(path: string): readonly [string, string] {
  const at = path.lastIndexOf("/");
  return at <= 0 ? ["", path] : [path.slice(0, at), path.slice(at)];
}

/** basename is the last path segment, for labels. */
export function basename(path: string): string {
  const parts = path.split("/").filter((part) => part.length > 0);
  const last = parts[parts.length - 1];
  return last === undefined ? path : last;
}

export interface BreadcrumbPart {
  readonly label: string;
  readonly path: string;
}

/**
 * breadcrumbFor builds Home > a > b. A path outside HOME starts with the root
 * crumb instead (the fs routes only list HOME and /tmp).
 */
export function breadcrumbFor(path: string, home: string): readonly BreadcrumbPart[] {
  const clean = path.replace(/\/+$/, "") || "/";
  const cleanHome = home.replace(/\/+$/, "") || "/";
  const crumbs: BreadcrumbPart[] = [];
  if (clean === cleanHome || clean.startsWith(`${cleanHome}/`)) {
    crumbs.push({ label: "Home", path: cleanHome });
    const rest = clean === cleanHome ? "" : clean.slice(cleanHome.length + 1);
    let current = cleanHome;
    for (const segment of rest.split("/")) {
      if (segment.length === 0) {
        continue;
      }
      current = `${current}/${segment}`;
      crumbs.push({ label: segment, path: current });
    }
    return crumbs;
  }
  crumbs.push({ label: "/", path: "/" });
  let current = "";
  for (const segment of clean.split("/")) {
    if (segment.length === 0) {
      continue;
    }
    current = `${current}/${segment}`;
    crumbs.push({ label: segment, path: current });
  }
  return crumbs;
}

/** readFsListing normalizes GET /api/fs/list. */
export function readFsListing(value: unknown): FsListResponse | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const path = readTrimmed(record["path"]);
  const entries: FsEntry[] = [];
  for (const raw of readArray(record["entries"])) {
    const entry = isRecord(raw) ? raw : null;
    if (entry === null) {
      continue;
    }
    const name = readTrimmed(entry["name"]);
    const entryPath = readTrimmed(entry["path"]);
    if (name.length === 0 || entryPath.length === 0) {
      continue;
    }
    entries.push({ name, path: entryPath });
  }
  return { path: path.length > 0 ? path : "", entries, truncated: readBool(record["truncated"]) === true };
}

/** validateFolderName mirrors the POST /api/fs/mkdir name rules. */
export function validateFolderName(value: unknown): string | null {
  const name = typeof value === "string" ? value : "";
  const length = [...name].length;
  if (length === 0) {
    return "A folder name is required.";
  }
  if (length > 64) {
    return "The folder name is too long (max 64 characters).";
  }
  if (name === "." || name === ".." || /[/\\]/.test(name)) {
    return "The folder name must be one plain segment without slashes.";
  }
  for (const character of name) {
    const code = character.codePointAt(0) ?? 0;
    if (code < 0x20 || code === 0x7f) {
      return "The folder name must not contain control characters.";
    }
  }
  return null;
}

/** mkdirErrorText maps the documented mkdir statuses to readable text. */
export function mkdirErrorText(status: number, message: string): string {
  if (status === 403) {
    return "That folder is blocked by the server's read denylist.";
  }
  if (status === 409) {
    return "A file or folder with that name already exists.";
  }
  if (status === 400) {
    return message.length > 0 ? message : "That folder name is not allowed.";
  }
  return message.length > 0 ? message : "The folder could not be created.";
}

// ---- WEB-24 F2/F3: picker navigation and workspace open safety ------------

/**
 * columnsAfterSelect keeps the Miller columns aligned with the picked path:
 * an ancestor (or "/") replaces the trail, a child is appended, and a sibling
 * anywhere replaces the trail with that path. This fixes clicking a breadcrumb
 * from a deep starting folder (Home must replace, not append).
 */
export function columnsAfterSelect(columns: readonly string[], path: string): readonly string[] {
  const target = path.replace(/\/+$/, "") || "/";
  if (target.length === 0 || target === "/") {
    return ["/"];
  }
  let best = -1;
  for (let index = 0; index < columns.length; index += 1) {
    const column = (columns[index] ?? "").replace(/\/+$/, "") || "/";
    if (column === target) {
      best = index;
      break;
    }
    if (column.startsWith(`${target}/`) || target.startsWith(`${column}/`)) {
      best = index;
    }
  }
  if (best >= 0) {
    const column = (columns[best] ?? "").replace(/\/+$/, "") || "/";
    if (column === target) {
      return columns.slice(0, best + 1);
    }
    if (column.startsWith(`${target}/`)) {
      // An ancestor (e.g. Home while in home/u/shop): replace the trail.
      return [target];
    }
    // A child of an existing column.
    return [...columns.slice(0, best + 1), target];
  }
  return [target];
}

/** readFsWorkspace normalizes GET /api/fs/workspace. */
export function readFsWorkspace(value: unknown): { readonly path: string; readonly allowed: boolean } | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const path = readTrimmed(record["path"]);
  if (path.length === 0) {
    return null;
  }
  return { path, allowed: readBool(record["allowed"]) === true };
}

/** fsWorkspaceRefusalText surfaces the server's plain refusal message. */
export function fsWorkspaceRefusalText(error: unknown): string {
  if (typeof error === "object" && error !== null) {
    const status = Number((error as { status?: unknown }).status ?? 0);
    const message = String((error as { message?: unknown }).message ?? "").trim();
    if (status === 403) {
      return message.length > 0 ? message : "This folder cannot be opened as a workspace.";
    }
    if (status === 400) {
      return message.length > 0 ? message : "This folder cannot be opened as a workspace.";
    }
  }
  return error instanceof Error && error.message.length > 0
    ? error.message
    : "This folder cannot be opened as a workspace.";
}

// ---- WEB-27 P7: two-pane folder picker ------------------------------------

/** cleanPickerPath normalizes one picker path: trimmed, absolute, no trailing
 * slash; an empty or relative value becomes the root. */
export function cleanPickerPath(raw: string): string {
  const trimmed = (typeof raw === "string" ? raw : "").trim();
  const absolute = trimmed.startsWith("/") ? trimmed : `/${trimmed}`;
  const cleaned = absolute.replace(/\/+$/, "");
  return cleaned.length === 0 ? "/" : cleaned;
}

export interface ListingKeys {
  /** The cleaned requested path: the key the pane reads. */
  readonly requestedKey: string;
  /** The cleaned path the server resolved and echoed back. */
  readonly resolvedKey: string;
}

/**
 * listingKeys gives the two map keys one listing must be stored under. The
 * panes read the cleaned path they requested (which may be a symlink name or a
 * path with a trailing slash), while the server answers with the resolved path
 * it actually read; storing the same listing under both keys means a pane
 * always finds its own listing, and a folder that resolves to itself has one
 * shared key instead of two copies.
 */
export function listingKeys(requested: string, resolved: string): ListingKeys {
  return { requestedKey: cleanPickerPath(requested), resolvedKey: cleanPickerPath(resolved) };
}

export interface PickerPanes {
  readonly left: string;
  readonly right: string;
}

/**
 * pickerPanes gives the two panes of the selected folder: right is that folder
 * itself (the right pane lists its subfolders) and left is the folder that
 * contains the selection (the left pane lists its siblings and highlights the
 * selection). The filesystem root is the one special case: left and right are
 * both "/" and the root's subfolders fill the right pane with the root marked
 * selected. An empty or relative path normalizes to the root, so a picker that
 * has not loaded yet renders the root panes.
 */
export function pickerPanes(selectedPath: string): PickerPanes {
  const right = cleanPickerPath(selectedPath);
  if (right === "/") {
    return { left: "/", right: "/" };
  }
  const cut = right.lastIndexOf("/");
  const left = cut <= 0 ? "/" : right.slice(0, cut);
  return { left, right };
}

export interface PickerCrumb {
  readonly label: string;
  readonly path: string;
}

/**
 * pickerCrumbs lists the two-pane picker's breadcrumb: the filesystem root
 * first, then Home when the path is under HOME, then one crumb per segment.
 * Clicking any crumb (including "/") re-centres the panes on that folder. The
 * root path itself is the single "/" crumb.
 */
export function pickerCrumbs(path: string, home: string): readonly PickerCrumb[] {
  const clean = cleanPickerPath(path);
  const crumbs: PickerCrumb[] = [{ label: "/", path: "/" }];
  if (clean === "/") {
    return crumbs;
  }
  const cleanHome = cleanPickerPath(home);
  if (cleanHome !== "/" && (clean === cleanHome || clean.startsWith(`${cleanHome}/`))) {
    crumbs.push({ label: "Home", path: cleanHome });
    let current = cleanHome;
    const rest = clean === cleanHome ? "" : clean.slice(cleanHome.length + 1);
    for (const segment of rest.split("/")) {
      if (segment.length === 0) {
        continue;
      }
      current = `${current}/${segment}`;
      crumbs.push({ label: segment, path: current });
    }
    return crumbs;
  }
  let current = "";
  for (const segment of clean.split("/")) {
    if (segment.length === 0) {
      continue;
    }
    current = `${current}/${segment}`;
    crumbs.push({ label: segment, path: current });
  }
  return crumbs;
}

/** PickerSlide names the CSS transition one selection change plays. */
export type PickerSlide = "left" | "right" | "none";

/**
 * pickerSlideDirection names the panes' slide for one selection change: selecting
 * a child slides the panes one step left, selecting an ancestor slides them one
 * step right, and a sibling selection keeps them in place.
 */
export function pickerSlideDirection(fromPath: string, toPath: string): PickerSlide {
  const from = cleanPickerPath(fromPath);
  const to = cleanPickerPath(toPath);
  if (from === to) {
    return "none";
  }
  if (from === "/") {
    return "left";
  }
  if (to === "/") {
    return "right";
  }
  if (to.startsWith(`${from}/`)) {
    return "left";
  }
  if (from.startsWith(`${to}/`)) {
    return "right";
  }
  return "none";
}

export interface PickerFocus {
  /** The folder in the right pane (chosen with a click or Enter). */
  readonly selected: string;
  /** The highlighted subfolder in the right pane, "" when none. */
  readonly active: string;
}

export type PickerKeyAction = "none" | "slide-left" | "slide-right" | "open";

export interface PickerKeyResult {
  readonly focus: PickerFocus;
  readonly action: PickerKeyAction;
}

/**
 * pickerKeyReducer is the pure keyboard model of the two panes. ArrowDown and
 * ArrowUp move the highlight through the right pane's entries; ArrowRight
 * descends into the highlighted subfolder (or the first one), ArrowLeft ascends
 * to the parent folder and Enter opens the selected folder as the workspace.
 * The slide action names the CSS transition the page plays.
 */
export function pickerKeyReducer(focus: PickerFocus, key: string, rightEntries: readonly FsEntry[]): PickerKeyResult {
  const selected = cleanPickerPath(focus.selected);
  const active = focus.active.length > 0 ? cleanPickerPath(focus.active) : "";
  const unchanged: PickerKeyResult = { focus: { selected, active }, action: "none" };
  switch (key) {
    case "ArrowDown": {
      if (rightEntries.length === 0) {
        return unchanged;
      }
      const index = rightEntries.findIndex((entry) => entry.path === active);
      const next = index < 0 ? 0 : Math.min(index + 1, rightEntries.length - 1);
      return { focus: { selected, active: rightEntries[next]?.path ?? "" }, action: "none" };
    }
    case "ArrowUp": {
      if (rightEntries.length === 0) {
        return unchanged;
      }
      const index = rightEntries.findIndex((entry) => entry.path === active);
      const next = index < 0 ? rightEntries.length - 1 : Math.max(index - 1, 0);
      return { focus: { selected, active: rightEntries[next]?.path ?? "" }, action: "none" };
    }
    case "ArrowRight": {
      const target = active.length > 0 ? active : (rightEntries[0]?.path ?? "");
      if (target.length === 0) {
        return unchanged;
      }
      return { focus: { selected: cleanPickerPath(target), active: "" }, action: "slide-left" };
    }
    case "ArrowLeft": {
      if (selected === "/") {
        return unchanged;
      }
      return { focus: { selected: pickerPanes(selected).left, active: "" }, action: "slide-right" };
    }
    case "Enter":
      return { focus: { selected, active }, action: "open" };
    default:
      return unchanged;
  }
}

// ---- New session: the user chooses where it works --------------------------

/** One project in the folder menu of a new session. */
export interface ProjectChoice {
  readonly path: string;
  readonly name: string;
  /** Age of the project's most recent session; null when it has none. */
  readonly lastAgeMs: number | null;
}

/**
 * projectChoices lists the sidebar projects that have an absolute folder, once
 * each: projects with sessions first, the most recently used first, then the
 * folders with no session yet by name.
 */
export function projectChoices(projects: readonly ProjectGroup[]): readonly ProjectChoice[] {
  const seen = new Set<string>();
  const choices: ProjectChoice[] = [];
  for (const project of projects) {
    const path = (project.workspace ?? "").trim();
    if (!path.startsWith("/") || seen.has(path)) {
      continue;
    }
    seen.add(path);
    const ages = project.sessions.map((session) => session.age_ms).filter((age): age is number => typeof age === "number" && age >= 0);
    const label = (project.label ?? "").trim();
    choices.push({
      path,
      name: label.length > 0 ? label : project.name.length > 0 ? project.name : basename(path),
      lastAgeMs: ages.length > 0 ? Math.min(...ages) : null,
    });
  }
  const used = choices.filter((choice) => choice.lastAgeMs !== null).sort((a, b) => (a.lastAgeMs ?? 0) - (b.lastAgeMs ?? 0));
  const unused = choices.filter((choice) => choice.lastAgeMs === null).sort((a, b) => a.name.localeCompare(b.name));
  return [...used, ...unused];
}

/**
 * sessionWorkspace is the folder a stored session works in, read from the
 * workspaces list: the session row's own absolute cwd, else the workspace
 * that lists it. The session detail carries no cwd, so this is the only
 * source the page has. Null for an unknown id.
 */
export function sessionWorkspace(projects: readonly ProjectGroup[], sessionId: string | null): string | null {
  if (sessionId === null) {
    return null;
  }
  for (const project of projects) {
    const sessions = Array.isArray(project.sessions) ? project.sessions : [];
    const session = sessions.find((item) => item !== null && typeof item === "object" && item.id === sessionId);
    if (session === undefined) {
      continue;
    }
    const cwd = (session.cwd ?? "").trim();
    if (cwd.startsWith("/")) {
      return cwd;
    }
    const path = (project.workspace ?? "").trim();
    return path.startsWith("/") ? path : null;
  }
  return null;
}

/**
 * newSessionWorkspace is the folder a turn is sent with. A stored session keeps
 * its own folder; a new session uses only the folder the user chose, and gets
 * none (the page must ask) when nothing was chosen.
 */
export function newSessionWorkspace(selectedId: string | null, draftWorkspace: string | null, sessionCwd: string | null | undefined): string | null {
  if (selectedId !== null) {
    const cwd = (sessionCwd ?? "").trim();
    return cwd.length > 0 ? cwd : null;
  }
  const chosen = (draftWorkspace ?? "").trim();
  return chosen.length > 0 ? chosen : null;
}
