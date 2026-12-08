// v0.8.3: the clean transcript helpers. Pure functions behind the Work card:
// grouping of consecutive same-kind rows, the search filter, keyboard steps,
// the Thinking headline, the 429 summary and MCP JSON tables.

import type { ActionKind, WorkRow } from "./answerView.ts";

/** A run of consecutive same-kind rows shown as one line ("Read 4 files"). */
export interface WorkRowGroup {
  readonly group: true;
  readonly id: string;
  readonly kind: ActionKind;
  readonly label: string;
  readonly rows: readonly WorkRow[];
}

export type WorkItem = WorkRow | WorkRowGroup;

export function isWorkGroup(item: WorkItem): item is WorkRowGroup {
  return (item as WorkRowGroup).group === true;
}

const NOUNS: Readonly<Record<ActionKind, readonly [string, string]>> = {
  read: ["file", "files"],
  list: ["folder", "folders"],
  search: ["search", "searches"],
  edit: ["file", "files"],
  create: ["file", "files"],
  run: ["command", "commands"],
  ask: ["question", "questions"],
  other: ["tool call", "tool calls"],
};

const VERBS: Readonly<Record<ActionKind, string>> = {
  read: "Read",
  list: "Listed",
  search: "Ran",
  edit: "Edited",
  create: "Created",
  run: "Ran",
  ask: "Asked",
  other: "Made",
};

/** groupLabel names a run of rows: "Read 4 files", "Ran 3 commands". */
export function groupLabel(kind: ActionKind, count: number): string {
  const [one, many] = NOUNS[kind];
  return `${VERBS[kind]} ${count} ${count === 1 ? one : many}`;
}

// Only look-around rows group (reads, listings, searches). A row joins a
// group only when it finished cleanly: a running, failed or refused row always
// stays on its own line, so an error is never folded away; commands, edits and
// questions keep their own line (folder chip, Copy, inline diff, answer).
const GROUPED_KINDS: ReadonlySet<ActionKind> = new Set<ActionKind>(["read", "list", "search"]);

function groupable(row: WorkRow): boolean {
  return row.narration !== true && row.status === "ok" && !row.running && GROUPED_KINDS.has(row.kind);
}

/**
 * groupWorkRows folds runs of at least min consecutive finished rows of the
 * same kind into one group; every other row stays as it is, in order.
 */
export function groupWorkRows(rows: readonly WorkRow[], min = 2): readonly WorkItem[] {
  const out: WorkItem[] = [];
  let run: WorkRow[] = [];
  const close = (): void => {
    if (run.length >= min) {
      const first = run[0] as WorkRow;
      out.push({ group: true, id: `group-${rowKey(first)}`, kind: first.kind, label: groupLabel(first.kind, run.length), rows: run });
    } else {
      out.push(...run);
    }
    run = [];
  };
  for (const row of rows) {
    if (groupable(row) && run.length > 0 && (run[0] as WorkRow).kind === row.kind) {
      run.push(row);
      continue;
    }
    close();
    if (groupable(row)) {
      run.push(row);
    } else {
      out.push(row);
    }
  }
  close();
  return out;
}

/**
 * rowKey names a row the same way live and stored: the tool call id when the
 * row has one, so a reloaded turn keeps its anchors.
 */
export function rowKey(row: WorkRow): string {
  return row.callId !== undefined && row.callId.length > 0 ? row.callId : row.id;
}

/** rowSearchText is everything a search inside the turn matches. */
function rowSearchText(row: WorkRow): string {
  return [row.description ?? "", row.verb, row.target, row.command, row.detail, row.cwd ?? ""].join("\n").toLowerCase();
}

/** filterWorkRows keeps the rows whose text contains the query (any case). */
export function filterWorkRows(rows: readonly WorkRow[], query: string): readonly WorkRow[] {
  const needle = query.trim().toLowerCase();
  if (needle.length === 0) {
    return rows;
  }
  return rows.filter((row) => rowSearchText(row).includes(needle));
}

const FAILED: ReadonlySet<string> = new Set(["error", "timeout"]);

/** firstFailedRow is the first step that failed, or null. */
export function firstFailedRow(rows: readonly WorkRow[]): WorkRow | null {
  return rows.find((row) => row.narration !== true && FAILED.has(row.status)) ?? null;
}

/** rowFailed reports a row that opens by itself (an error or a timeout). */
export function rowFailed(row: WorkRow): boolean {
  return FAILED.has(row.status);
}

/** rowDomId is the element id of a row, for jump-to-error and the to-do panel. */
export function rowDomId(id: string): string {
  return `work-row-${id.replace(/[^A-Za-z0-9_-]/g, "-")}`;
}

/**
 * nextNavIndex moves the keyboard focus: j goes down, k goes up, both stop at
 * the ends. From no focus (-1) j starts at the first row and k at the last.
 */
export function nextNavIndex(current: number, count: number, key: string): number {
  if (count <= 0) {
    return -1;
  }
  if (key === "j") {
    return current < 0 ? 0 : Math.min(count - 1, current + 1);
  }
  if (key === "k") {
    return current < 0 ? count - 1 : Math.max(0, current - 1);
  }
  return current;
}

const HEADLINE_MAX = 120;

/** thinkingHeadline is the first non-empty line of the reasoning, shortened. */
export function thinkingHeadline(text: string): string {
  const line =
    text
      .split("\n")
      .map((part) => part.trim())
      .find((part) => part.length > 0) ?? "";
  const chars = Array.from(line);
  return chars.length > HEADLINE_MAX ? `${chars.slice(0, HEADLINE_MAX - 1).join("")}…` : line;
}

export interface RateLimitSpanLike {
  readonly attempt: number;
  readonly retry_after_s: number;
  readonly waited_ms: number;
}

/** rateLimitSummary is the collapsed 429 row text: "Rate limited 2× · waited 5.0s". */
export function rateLimitSummary(spans: readonly RateLimitSpanLike[]): string {
  const total = spans.reduce((sum, span) => sum + (Number.isFinite(span.waited_ms) ? span.waited_ms : 0), 0);
  return `Rate limited ${spans.length}× · waited ${(total / 1000).toFixed(1)}s`;
}

/** isMCPTool reports an MCP tool's exposed name (server__tool). */
export function isMCPTool(tool: string): boolean {
  return /^[A-Za-z0-9_.-]+__[A-Za-z0-9_.-]+$/.test(tool.trim());
}

export interface JsonTable {
  readonly columns: readonly string[];
  readonly rows: readonly (readonly string[])[];
  /** Rows beyond the shown cap. */
  readonly hidden: number;
}

const TABLE_MAX_ROWS = 50;
const TABLE_MAX_COLUMNS = 8;

function cellText(value: unknown): string {
  if (value === null || value === undefined) {
    return "";
  }
  if (typeof value === "string") {
    return value;
  }
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  return JSON.stringify(value);
}

/**
 * jsonRows reads an MCP result that is a JSON array of objects (or an object
 * holding one such array) as a table; anything else is null and shows as text.
 */
export function jsonRows(text: string): JsonTable | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith("[") && !trimmed.startsWith("{")) {
    return null;
  }
  let value: unknown;
  try {
    value = JSON.parse(trimmed);
  } catch {
    return null;
  }
  if (value !== null && typeof value === "object" && !Array.isArray(value)) {
    const arrays = Object.values(value as Record<string, unknown>).filter(Array.isArray);
    value = arrays.length === 1 ? arrays[0] : null;
  }
  if (!Array.isArray(value) || value.length === 0) {
    return null;
  }
  if (!value.every((item) => item !== null && typeof item === "object" && !Array.isArray(item))) {
    return null;
  }
  const columns: string[] = [];
  for (const item of value as Record<string, unknown>[]) {
    for (const key of Object.keys(item)) {
      if (!columns.includes(key) && columns.length < TABLE_MAX_COLUMNS) {
        columns.push(key);
      }
    }
  }
  const shown = (value as Record<string, unknown>[]).slice(0, TABLE_MAX_ROWS);
  return {
    columns,
    rows: shown.map((item) => columns.map((column) => cellText(item[column]))),
    hidden: value.length - shown.length,
  };
}

export type TextKind = "json" | "diff" | "text";

/**
 * textKind tells how the Trajectory shows a text: a JSON object or array as a
 * code block, a unified diff as a diff block, anything else as plain text.
 */
export function textKind(text: string): TextKind {
  const trimmed = text.trim();
  if ((trimmed.startsWith("{") && trimmed.endsWith("}")) || (trimmed.startsWith("[") && trimmed.endsWith("]"))) {
    try {
      JSON.parse(trimmed);
      return "json";
    } catch {
      return "text";
    }
  }
  if (/^(--- |\+\+\+ |diff --git )/m.test(trimmed) && /^@@ /m.test(trimmed)) {
    return "diff";
  }
  return "text";
}

/** prettyJson indents a JSON text; text that does not parse is returned as is. */
export function prettyJson(text: string): string {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}
