// v0.8.3: the clean transcript helpers. Pure functions behind the steps of a
// turn: the list of steps with its groups and agents, the Thinking headline, the
// 429 summary and MCP JSON tables.

import type { LiveAgent } from "./agents.ts";
import type { ActionKind, WorkRow } from "./answerView.ts";

/** A run of consecutive same-kind rows shown as one line ("Read 4 files"). */
export interface WorkRowGroup {
  readonly group: true;
  readonly id: string;
  readonly kind: ActionKind;
  readonly label: string;
  readonly rows: readonly WorkRow[];
}

/** The agents that one call started, in the place of that call. */
export interface AgentItem {
  readonly id: string;
  readonly agents: readonly LiveAgent[];
}

export type WorkItem = WorkRow | WorkRowGroup;
export type StepItem = WorkItem | AgentItem;

export function isWorkGroup(item: StepItem): item is WorkRowGroup {
  return (item as WorkRowGroup).group === true;
}

export function isAgentItem(item: StepItem): item is AgentItem {
  return (item as AgentItem).agents !== undefined;
}

const NOUNS: Readonly<Record<ActionKind, readonly [string, string]>> = {
  read: ["file", "files"],
  list: ["folder", "folders"],
  search: ["search", "searches"],
  web: ["web search", "web searches"],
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
  web: "Ran",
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

/**
 * stepItems is the list of steps as it is shown. The agents of one call are one
 * step, in the place of the call. A step that waits for the user's answer is left out: the
 * open question shows it.
 */
export function stepItems(rows: readonly WorkRow[], agents: readonly LiveAgent[] = []): readonly StepItem[] {
  const shown = rows.filter((row) => !(row.status === "waiting" && row.reason === undefined));
  const calls = new Map<string, LiveAgent[]>();
  for (const agent of agents) {
    calls.set(agent.callId, [...(calls.get(agent.callId) ?? []), agent]);
  }
  const step = (started: readonly LiveAgent[]): AgentItem => ({ id: `agents-${started[0]?.callId}-${started[0]?.id}`, agents: started });
  const out = groupWorkRows(shown).map((item): StepItem => {
    const callId = isWorkGroup(item) ? undefined : item.callId;
    const started = callId === undefined ? undefined : calls.get(callId);
    if (callId === undefined || started === undefined) {
      return item;
    }
    calls.delete(callId);
    return step(started);
  });
  return [...out, ...[...calls.values()].map(step)];
}

/** stepCount counts the steps of that list; what the model said is none. */
export function stepCount(items: readonly StepItem[]): number {
  return items.filter((item) => isAgentItem(item) || isWorkGroup(item) || item.narration !== true).length;
}

/** One thing that a worker said, and the steps that it did after it. */
export interface StepPart {
  readonly id: string;
  /** What it said, or null for the steps before its first words. */
  readonly said: WorkRow | null;
  /** Steps that are folded into one line. */
  readonly folded: readonly StepItem[];
  readonly shown: readonly StepItem[];
}

/** How many of the newest steps stay open while a worker works. */
const OPEN_STEPS = 4;

/**
 * stepParts cuts the steps at the words of the worker. The steps of a part that is over are
 * folded; of the one it works on, the newest stay open. One step alone is never folded.
 */
export function stepParts(items: readonly StepItem[], live: boolean): readonly StepPart[] {
  const cut: { readonly said: WorkRow | null; readonly items: StepItem[] }[] = [];
  for (const item of items) {
    const said = !isAgentItem(item) && !isWorkGroup(item) && item.narration === true ? item : null;
    const last = cut.at(-1);
    if (said !== null || last === undefined) {
      cut.push({ said, items: said === null ? [item] : [] });
    } else {
      last.items.push(item);
    }
  }
  return cut.map((part, index) => {
    const open = live && index === cut.length - 1 ? OPEN_STEPS : 0;
    const at = Math.max(0, part.items.length - open);
    const folds = at > 1;
    return {
      id: part.said?.id ?? part.items[0]?.id ?? String(index),
      said: part.said,
      folded: folds ? part.items.slice(0, at) : [],
      shown: folds ? part.items.slice(at) : part.items,
    };
  });
}

function countWords(count: number, [one, many]: readonly [string, string]): string {
  return `${count} ${count === 1 ? one : many}`;
}

/** foldedLabel says what folded steps did: "Edited 2 files, ran 1 command, 1 failed". */
export function foldedLabel(items: readonly StepItem[]): string {
  const rows = items.flatMap((item): readonly WorkRow[] => (isAgentItem(item) ? [] : isWorkGroup(item) ? item.rows : [item]));
  const agents = items.reduce((sum, item) => sum + (isAgentItem(item) ? item.agents.length : 0), 0);
  const kinds = [...new Set(rows.filter((row) => row.look !== true).map((row) => row.kind))];
  const words = kinds.map((kind) => {
    const same = rows.filter((row) => row.kind === kind && row.look !== true);
    // The same file again is not one more file.
    return groupLabel(kind, kind === "edit" || kind === "create" || kind === "read" ? new Set(same.map((row) => row.filePath ?? row.target)).size : same.length);
  });
  const looks = rows.filter((row) => row.look === true).length;
  if (looks > 0) {
    words.push(looks === 1 ? "Looked at its page" : `Looked at its page ${looks} times`);
  }
  if (agents > 0) {
    words.push(`Started ${countWords(agents, ["agent", "agents"])}`);
  }
  const failed = rows.filter((row) => row.status !== "ok" && !row.running).length;
  if (failed > 0) {
    words.push(`${failed} did not work`);
  }
  return words.map((word, index) => (index === 0 ? word : word.charAt(0).toLowerCase() + word.slice(1))).join(", ");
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
