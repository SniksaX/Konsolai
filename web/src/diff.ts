// Unified-diff reader for the Changes view. The diff text comes from stored
// sessions (already redacted and possibly capped by the server), so parsing is
// line-based, tolerant of unknown headers and never throws.

import { readArray, readBool, readNumber, readRecord, readText, readTrimmed } from "./read.ts";

export type DiffLineKind = "add" | "del" | "context" | "hunk" | "meta";

export interface DiffLine {
  readonly kind: DiffLineKind;
  readonly text: string;
}

export interface ParsedDiff {
  readonly lines: readonly DiffLine[];
  readonly added: number;
  readonly removed: number;
  readonly hasHunks: boolean;
}

const HUNK_PREFIX = "@@";
const META_PREFIXES = [
  "diff ",
  "index ",
  "+++",
  "---",
  "new file mode",
  "deleted file mode",
  "old mode",
  "new mode",
  "similarity index",
  "rename ",
  "copy ",
  "\\ No newline",
];

// classify sorts one line. inHunk says the last hunk still expects lines: such
// a line is told by its place, because the added line "++ b/x" reads "+++ b/x".
function classify(line: string, inHunk: boolean): DiffLineKind {
  if (line.startsWith(HUNK_PREFIX)) {
    return "hunk";
  }
  if (inHunk && !line.startsWith("\\")) {
    return line.startsWith("+") ? "add" : line.startsWith("-") ? "del" : "context";
  }
  for (const prefix of META_PREFIXES) {
    if (line.startsWith(prefix)) {
      return "meta";
    }
  }
  if (line.startsWith("+")) {
    return "add";
  }
  if (line.startsWith("-")) {
    return "del";
  }
  return "context";
}

/** hunkSize reads the line counts of "@@ -1,2 +3,4 @@"; one line is the default. */
function hunkSize(line: string): [number, number] {
  const match = /^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@/.exec(line);
  return match === null ? [0, 0] : [Number(match[1] ?? 1), Number(match[2] ?? 1)];
}

/** parseUnifiedDiff splits a unified diff into highlighted lines and counts. */
export function parseUnifiedDiff(value: unknown): ParsedDiff {
  const diff = readText(value);
  if (diff.trim().length === 0) {
    return { lines: [], added: 0, removed: 0, hasHunks: false };
  }
  const rawLines = diff.split("\n");
  // A trailing newline produces one empty final cell; drop only that one.
  if (rawLines.length > 0 && rawLines[rawLines.length - 1] === "") {
    rawLines.pop();
  }
  const lines: DiffLine[] = [];
  let added = 0;
  let removed = 0;
  let hasHunks = false;
  let left = 0;
  let right = 0;
  for (const raw of rawLines) {
    const kind = classify(raw, left > 0 || right > 0);
    if (kind === "add") {
      added += 1;
      right -= 1;
    } else if (kind === "del") {
      removed += 1;
      left -= 1;
    } else if (kind === "hunk") {
      hasHunks = true;
      [left, right] = hunkSize(raw);
    } else if (raw.startsWith(" ")) {
      left -= 1;
      right -= 1;
    }
    lines.push({ kind, text: raw });
  }
  return { lines, added, removed, hasHunks };
}

/** splitDiffs cuts a text of several git diffs into one per file. */
export function splitDiffs(value: string): readonly { readonly path: string; readonly diff: string }[] {
  return value
    .split(/^(?=diff --git )/m)
    .filter((part) => part.trim().length > 0)
    .map((part) => {
      const end = part.indexOf("\n");
      const head = end < 0 ? part : part.slice(0, end);
      // Both names are the same, so the second one starts in the middle.
      const names = head.slice("diff --git ".length);
      return { path: names.slice(Math.ceil(names.length / 2) + "b/".length), diff: end < 0 ? "" : part.slice(end + 1) };
    });
}

/** One file change as the Changes view renders it. */
export interface FileChangeView {
  readonly path: string;
  readonly existed: boolean;
  readonly deleted: boolean;
  /** Above 0 when path is a new folder kept as one change. */
  readonly fileCount: number;
  /** R2 cap marker is part of the text; the view must not cap it again. */
  readonly diff: string | null;
  /** The server already capped this diff (R2). */
  readonly truncated: boolean;
  /** Original byte size when the server reports one. */
  readonly bytes: number | null;
  readonly parsed: ParsedDiff;
}

export function readFileChange(value: unknown): FileChangeView | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const path = readTrimmed(record["path"]);
  if (path.length === 0) {
    return null;
  }
  const diff = readText(record["diff"]);
  return {
    path,
    existed: readBool(record["existed"]) === true,
    deleted: readBool(record["is_deleted"]) === true,
    fileCount: Math.max(0, Math.trunc(readNumber(record["file_count"]) ?? 0)),
    diff: diff.length > 0 ? diff : null,
    truncated: readBool(record["diff_truncated"]) === true,
    bytes: readNumber(record["diff_bytes"]) === null ? null : Math.max(0, Math.trunc(readNumber(record["diff_bytes"]) as number)),
    parsed: parseUnifiedDiff(diff),
  };
}

/** readFileChanges keeps only usable file entries, in server order. */
export function readFileChanges(value: unknown): readonly FileChangeView[] {
  const changes: FileChangeView[] = [];
  for (const raw of readArray(value)) {
    const change = readFileChange(raw);
    if (change !== null) {
      changes.push(change);
    }
  }
  return changes;
}

/** folderText is what a new folder kept as one change shows instead of counts. */
export function folderText(files: number): string {
  return `new folder, ${files} file${files === 1 ? "" : "s"}`;
}

/** changeSummary renders "new", "deleted" or the added/removed counts for one file. */
export function changeSummary(change: FileChangeView): string {
  if (change.fileCount > 0) {
    return folderText(change.fileCount);
  }
  if (!change.existed) {
    return "new file";
  }
  if (change.deleted) {
    return "deleted";
  }
  const parts: string[] = [];
  if (change.parsed.added > 0) {
    parts.push(`+${change.parsed.added}`);
  }
  if (change.parsed.removed > 0) {
    parts.push(`−${change.parsed.removed}`);
  }
  return parts.length > 0 ? parts.join(" ") : "changed";
}

/** diffLinePrefix is the gutter marker for one highlighted line. */
export function diffLinePrefix(kind: DiffLineKind): string {
  if (kind === "add") {
    return "+";
  }
  if (kind === "del") {
    return "−";
  }
  return " ";
}

/** One live file change as the Changes view receives it from the reducer. */
export interface LiveFileChangeInput {
  readonly path: string;
  readonly isNew: boolean;
  readonly isDeleted: boolean;
  readonly linesAdded: number;
  readonly linesRemoved: number;
  readonly diff: string;
  readonly truncated: boolean;
  readonly originalBytes: number | null;
  readonly fileCount?: number;
}

/**
 * mergeLiveFileChanges overlays the running turn's live file_changed rows on
 * the stored session changes (R6): a live row replaces the stored one for the
 * same path, new rows appear at once, and the stored order is kept.
 */
export function mergeLiveFileChanges(
  stored: readonly FileChangeView[],
  live: readonly LiveFileChangeInput[],
): readonly FileChangeView[] {
  if (live.length === 0) {
    return [...stored];
  }
  const liveByPath = new Map(live.map((change) => [change.path, change]));
  const merged: FileChangeView[] = [];
  for (const change of stored) {
    const liveChange = liveByPath.get(change.path);
    if (liveChange === undefined) {
      merged.push(change);
      continue;
    }
    liveByPath.delete(change.path);
    merged.push(liveChangeView(liveChange));
  }
  for (const change of liveByPath.values()) {
    merged.push(liveChangeView(change));
  }
  return merged;
}

function liveChangeView(change: LiveFileChangeInput): FileChangeView {
  const parsed = parseUnifiedDiff(change.diff);
  return {
    path: change.path,
    existed: !change.isNew,
    deleted: change.isDeleted,
    fileCount: change.fileCount ?? 0,
    diff: change.diff.length > 0 ? change.diff : null,
    truncated: change.truncated === true,
    bytes: change.originalBytes,
    // The server reports the real line counts; a capped/short diff can parse
    // lower, so the declared counts win for the summary.
    parsed: {
      lines: parsed.lines,
      hasHunks: parsed.hasHunks,
      added: Math.max(parsed.added, Math.max(0, Math.trunc(change.linesAdded))),
      removed: Math.max(parsed.removed, Math.max(0, Math.trunc(change.linesRemoved))),
    },
  };
}
