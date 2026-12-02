// R5 workspace/file-browser contract readers and pure UI helpers.

import type { FsEntry, FsListResponse, ProjectGroup, SessionSummary, WorkspaceInfo, WorkspacesResponse } from "./types.ts";
import { isRecord, readArray, readBool, readNumber, readText, readTrimmed } from "./read.ts";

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
    title: readText(record["title"]),
    status: sessionStatus,
    age_ms: readNumber(record["age_ms"]),
    updated_at: typeof record["updated_at"] === "string" ? (record["updated_at"] as string) : null,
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
  const sessions: SessionSummary[] = [];
  for (const raw of readArray(record["sessions"])) {
    const session = readSessionSummary(raw);
    if (session !== null) {
      sessions.push(session);
    }
  }
  return {
    path,
    name: readTrimmed(record["name"]) || basename(path),
    last_activity: readText(record["last_activity"]),
    current: readBool(record["current"]) === true,
    sessions,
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
  };
}

/** workspacesToProjects reuses the sidebar project/session list grouping. */
export function workspacesToProjects(response: WorkspacesResponse | null): readonly ProjectGroup[] {
  if (response === null) {
    return [];
  }
  return response.workspaces.map((workspace) => ({
    id: workspace.path,
    name: workspace.name.length > 0 ? workspace.name : basename(workspace.path),
    sessions: workspace.sessions,
    workspace: workspace.path,
  }));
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
