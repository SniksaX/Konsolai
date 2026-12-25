// Unified-diff reader for the Changes view. The diff text comes from stored
// sessions (already redacted and possibly capped by the server), so parsing is
// line-based, tolerant of unknown headers and never throws.

import { readArray, readBool, readNumber, readRecord, readText, readTrimmed } from "./read.ts";

export type DiffLineKind = "add" | "del" | "context" | "hunk" | "meta";

export interface DiffLine {
  readonly kind: DiffLineKind;
  readonly text: string;
  /** The line numbers in the old and in the new file; null when the diff does not say them. */
  readonly old: number | null;
  readonly new: number | null;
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

const HUNK = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$/;

/** hunkHead reads "@@ -1,2 +3,4 @@": the first lines and the line counts; one line is the default. */
function hunkHead(line: string): { oldAt: number; newAt: number; left: number; right: number } {
  const match = HUNK.exec(line);
  return match === null
    ? { oldAt: 0, newAt: 0, left: 0, right: 0 }
    : { oldAt: Number(match[1]), left: Number(match[2] ?? 1), newAt: Number(match[3]), right: Number(match[4] ?? 1) };
}

/** How the server marks the end of a diff that it cut. */
const CUT_MARKER = "[diff truncated";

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
  let [left, right, oldAt, newAt] = [0, 0, 0, 0];
  rawLines.forEach((raw, index) => {
    const inHunk = left > 0 || right > 0;
    const kind = classify(raw, inHunk);
    let [oldNumber, newNumber]: [number | null, number | null] = [null, null];
    if (kind === "add") {
      added += 1;
      newNumber = inHunk ? newAt++ : null;
      right -= 1;
    } else if (kind === "del") {
      removed += 1;
      oldNumber = inHunk ? oldAt++ : null;
      left -= 1;
    } else if (kind === "hunk") {
      hasHunks = true;
      ({ left, right, oldAt, newAt } = hunkHead(raw));
    } else if (inHunk && (raw.startsWith(" ") || (raw === "" && rawLines[index + 1]?.startsWith(CUT_MARKER) !== true))) {
      // Some tools drop the one space of an empty context line.
      [oldNumber, newNumber] = [oldAt++, newAt++];
      left -= 1;
      right -= 1;
    }
    lines.push({ kind, text: raw, old: oldNumber, new: newNumber });
  });
  return { lines, added, removed, hasHunks };
}

/** One row of a shown diff. index is its place in ParsedDiff.lines. */
export interface DiffRow {
  readonly index: number;
  readonly line: DiffLine;
  /** The text without the sign, which has a column of its own. */
  readonly text: string;
}

/** plainName takes the quotes off a name that the server quoted for a sentence. */
export function plainName(path: string): string {
  return /^".*"$/s.test(path) && path.length > 1 ? path.slice(1, -1).replaceAll('\\"', '"') : path;
}

/**
 * diffRows leaves out only what is said elsewhere: header lines that repeat the
 * name, and the numbers of a hunk, which stand beside its lines. With named the
 * page also says next to the diff that a file is new or deleted.
 */
export function diffRows(parsed: ParsedDiff, path: string, named = false): readonly DiffRow[] {
  const name = plainName(path);
  const same = new Set([`--- a/${name}`, `+++ b/${name}`, `diff --git a/${name} b/${name}`, ...(named ? ["--- /dev/null", "+++ /dev/null"] : [])]);
  const rows: DiffRow[] = [];
  let hunks = 0;
  parsed.lines.forEach((line, index) => {
    let text = line.text;
    if (line.kind === "meta" && same.has(text.replace(/\t.*$/, ""))) {
      return;
    }
    if (line.kind === "hunk") {
      const section = HUNK.exec(text)?.[5]?.trim();
      hunks += 1;
      if (section === "" && hunks === 1) {
        return;
      }
      text = section === undefined ? text : section.length > 0 ? section : "…";
    } else if (line.kind === "add" || line.kind === "del" || line.new !== null) {
      text = text.slice(1);
    }
    rows.push({ index, line, text });
  });
  return rows.length > 0 ? rows : parsed.lines.map((line, index) => ({ index, line, text: line.text }));
}

/** A longer diff starts with this many lines. */
export const FIRST_LINES = 400;

/** firstRows cuts a long diff; hidden is above 0 when lines are left out. */
export function firstRows<T>(rows: readonly T[], all: boolean): { readonly rows: readonly T[]; readonly hidden: number } {
  return all || rows.length <= FIRST_LINES ? { rows, hidden: 0 } : { rows: rows.slice(0, FIRST_LINES), hidden: rows.length - FIRST_LINES };
}

/** lineName says which line a note is about. A removed line has only its old number. */
export function lineName(path: string, line: Pick<DiffLine, "old" | "new">): string {
  return line.new !== null ? `${path}, line ${line.new}` : line.old !== null ? `${path}, removed line ${line.old}` : path;
}

/** noteText is what a note on a line sends. */
export function noteText(name: string, text: string): string {
  return `${name}: ${text.trim()}`;
}

/** diffWords says what a diff does to its file, for a question without facts. */
export function diffWords(diff: string): string {
  const head = diff.split(/^@@/m)[0] ?? "";
  if (/^(new |--- \/dev\/null)/m.test(head) && !/^old mode/m.test(head)) {
    return "new";
  }
  if (/^(deleted |\+\+\+ \/dev\/null)/m.test(head)) {
    return "deleted";
  }
  return /^@@ -0,0 /m.test(diff) ? "new" : /^@@ -\d+(,\d+)? \+0,0 /m.test(diff) ? "deleted" : "changed";
}

/** splitDiffs cuts a text of several git diffs into one per file. */
export function splitDiffs(value: string): readonly { readonly path: string; readonly diff: string }[] {
  return value
    .split(/^(?=diff --git )/m)
    .filter((part) => part.trim().length > 0)
    .map((part) => {
      if (!part.startsWith("diff --git ")) {
        return { path: /^(?:\+\+\+ b|--- a)\/(.+)$/m.exec(part)?.[1] ?? "changes", diff: part };
      }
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
  /** Where the change stands in the session; null for a live change and an older server. */
  readonly seq: number | null;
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
    seq: readNumber(record["seq"]),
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
    seq: null,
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
