// 0.7.1 A7: the facts of the run summary inside a turn's Work card. Pure: the
// files table (merged per path, grouped by folder above eight files) and the
// command list (duration plus one exit, blocked, timeout or waiting chip),
// built from the same rows and file changes for a live and a stored turn.

import type { WorkRow } from "./answerView.ts";

export interface SummaryFile {
  readonly path: string;
  readonly added: number;
  readonly removed: number;
  readonly isNew: boolean;
  readonly isDeleted: boolean;
  /** Above 0 when path is a new folder kept as one change. */
  readonly fileCount: number;
}

export interface SummaryFileInput {
  readonly path: string;
  readonly added?: number;
  readonly removed?: number;
  readonly isNew?: boolean;
  readonly isDeleted?: boolean;
  readonly fileCount?: number;
}

/** A file inside a folder group: name is the part shown under the folder. */
export interface SummaryFileEntry extends SummaryFile {
  readonly name: string;
}

export interface SummaryFileGroup {
  /** The folder ("" for the flat list, "." for files at the workspace root). */
  readonly folder: string;
  readonly files: readonly SummaryFileEntry[];
}

export interface GroupedFiles {
  readonly grouped: boolean;
  readonly total: number;
  readonly groups: readonly SummaryFileGroup[];
}

/**
 * openablePath turns the path of a changed file, which starts at the project
 * root, into one the file view opens, which starts at the session's folder.
 * null: the file is outside that folder and cannot be opened.
 */
export function openablePath(path: string, folder = ""): string | null {
  if (path.startsWith("/")) {
    return null;
  }
  if (folder === "") {
    return path;
  }
  return path.startsWith(`${folder}/`) ? path.slice(folder.length + 1) : null;
}

/** Above this many files the table groups them by folder. */
export const FILE_GROUP_THRESHOLD = 8;

function count(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? Math.trunc(value) : 0;
}

function cleanPath(path: unknown): string {
  return typeof path === "string" ? path.trim().replace(/^\.\//, "") : "";
}

/**
 * mergeSummaryFiles merges the changes of one turn per path, in the order the
 * paths first changed: counts add up, a file is new only when its first change
 * created it, and deleted when its last change removed it.
 */
export function mergeSummaryFiles(changes: readonly SummaryFileInput[]): readonly SummaryFile[] {
  const order: string[] = [];
  const merged = new Map<string, SummaryFile>();
  for (const change of changes) {
    const path = cleanPath(change?.path);
    if (path.length === 0) {
      continue;
    }
    const previous = merged.get(path);
    if (previous === undefined) {
      order.push(path);
    }
    merged.set(path, {
      path,
      added: (previous?.added ?? 0) + count(change.added),
      removed: (previous?.removed ?? 0) + count(change.removed),
      isNew: previous === undefined ? change.isNew === true : previous.isNew,
      isDeleted: change.isDeleted === true,
      fileCount: count(change.fileCount),
    });
  }
  return order.map((path) => merged.get(path) as SummaryFile);
}

function splitPath(path: string): { readonly folder: string; readonly name: string } {
  const index = path.lastIndexOf("/");
  return index < 0 ? { folder: ".", name: path } : { folder: path.slice(0, index), name: path.slice(index + 1) };
}

/** groupSummaryFiles groups the table by folder once it has more than eight files. */
export function groupSummaryFiles(files: readonly SummaryFile[], threshold = FILE_GROUP_THRESHOLD): GroupedFiles {
  if (files.length <= threshold) {
    return { grouped: false, total: files.length, groups: [{ folder: "", files: files.map((file) => ({ ...file, name: file.path })) }] };
  }
  const order: string[] = [];
  const byFolder = new Map<string, SummaryFileEntry[]>();
  for (const file of files) {
    const { folder, name } = splitPath(file.path);
    let bucket = byFolder.get(folder);
    if (bucket === undefined) {
      bucket = [];
      byFolder.set(folder, bucket);
      order.push(folder);
    }
    bucket.push({ ...file, name });
  }
  return { grouped: true, total: files.length, groups: order.map((folder) => ({ folder, files: byFolder.get(folder) ?? [] })) };
}

export interface SummaryCommand {
  readonly id: string;
  readonly command: string;
  /** "exit 0", "exit 2", "blocked", "timeout", "denied", "waiting for plan approval" or "". */
  readonly chip: string;
  readonly tone: "ok" | "bad" | "muted";
  /** Formatted duration, "" when the command never ran. */
  readonly duration: string;
  readonly reason: string;
  /** Blocked, denied or rejected before it ran: the reason is shown beside it. */
  readonly refused?: boolean;
}

/** summaryCommands lists the turn's shell commands in order. */
export function summaryCommands(rows: readonly WorkRow[]): readonly SummaryCommand[] {
  return rows
    .filter((row) => row.kind === "run" && row.narration !== true)
    .map((row) => ({
      id: row.id,
      command: row.target,
      chip: row.chip ?? (row.status === "running" ? "running" : ""),
      tone: row.status === "ok" ? "ok" : row.status === "waiting" || row.status === "running" ? "muted" : "bad",
      duration: row.meta ?? "",
      reason: row.reason ?? "",
      ...(row.status === "blocked" || row.status === "denied" || (row.status === "error" && row.exitCode === undefined && (row.reason ?? "").length > 0)
        ? { refused: true }
        : {}),
    }));
}
