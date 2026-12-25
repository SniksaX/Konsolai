// WEB-32 A1/B5: the readable-answer model. One pure model feeds the live SSE
// view and the stored session view, so both render through the same path.
//
// It also owns the display-command sanitizer: tool arguments are machine data
// (run_shell {"cmd":"ls -la","timeout_ms":30000}) and must never be printed
// verbatim in the UI. Rows always show a human command/path instead.

import { previewText } from "./markdown.ts";
import { isMCPTool } from "./transcript.ts";
import type { RateLimitSpanLike } from "./transcript.ts";
import type { CommandPlace, SessionAction, TurnOutcome, TurnStats } from "./types.ts";
import { isRecord } from "./read.ts";

/** ActionKind is the colour/verb family of one work row. */
export type ActionKind = "read" | "list" | "search" | "edit" | "create" | "run" | "ask" | "other";

const TOOL_KINDS: Readonly<Record<string, ActionKind>> = {
  read_file: "read",
  read_files: "read",
  read: "read",
  view_file: "read",
  cat: "read",
  list_dir: "list",
  list_files: "list",
  list: "list",
  glob: "list",
  search: "search",
  grep: "search",
  ripgrep: "search",
  find: "search",
  edit_file: "edit",
  edit: "edit",
  apply_patch: "edit",
  write_file: "create",
  create_file: "create",
  mkdir: "create",
  run_shell: "run",
  shell: "run",
  bash: "run",
  run_command: "run",
  command: "run",
  terminal: "run",
  ask_user: "ask",
  question: "ask",
  ask: "ask",
};

/** actionKind classifies a tool name for the row verb and colour. */
export function actionKind(tool: unknown): ActionKind {
  const name = typeof tool === "string" ? tool.trim().toLowerCase() : "";
  const direct = TOOL_KINDS[name];
  if (direct !== undefined) {
    return direct;
  }
  if (name.startsWith("mcp_") || name.includes(":")) {
    return "other";
  }
  for (const [prefix, kind] of Object.entries(TOOL_KINDS)) {
    if (name.startsWith(prefix)) {
      return kind;
    }
  }
  return "other";
}

const VERBS: Readonly<Record<ActionKind, string>> = {
  read: "Read",
  list: "Listed",
  search: "Searched",
  edit: "Edited",
  create: "Created",
  run: "Ran",
  ask: "Asked",
  other: "Used",
};

/** actionVerb is the one-line verb shown before the row target. */
export function actionVerb(kind: ActionKind): string {
  return VERBS[kind];
}

function scalarText(value: unknown): string {
  if (typeof value === "string") {
    return value.trim();
  }
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  return "";
}

function stripMachineSyntax(text: string): string {
  return text
    .replace(/[{}[\]"]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

function commandFromRecord(record: Record<string, unknown>): string {
  for (const key of ["command", "cmd", "display", "path", "file", "file_path", "query", "pattern", "url", "name", "summary"]) {
    const text = scalarText(record[key]);
    if (text.length > 0) {
      return text;
    }
  }
  const flat: string[] = [];
  for (const [key, value] of Object.entries(record)) {
    const text = scalarText(value);
    if (text.length > 0) {
      flat.push(`${key}=${text}`);
    }
  }
  return flat.join(" ");
}

/**
 * displayCommandText turns a tool summary/argument string into one display
 * line: a plain "tool {json}" summary is reduced to its command or path and a
 * raw JSON payload never reaches the UI (B5). Plain text is kept as-is.
 */
export function displayCommandText(raw: unknown): string {
  const text = typeof raw === "string" ? raw.trim() : scalarText(raw);
  if (text.length === 0) {
    return "";
  }
  // Only an args payload at the START (optionally after a single tool label
  // like "run_shell {...}") is machine data. A shell command may contain
  // braces/quotes anywhere (bun -e 'import { x } from "./a.ts"'); interior
  // braces must never turn it into JSON, or the quotes would be stripped.
  const label = /^\s*[A-Za-z0-9_.:-]+\s+/.exec(text);
  let jsonStart = -1;
  if (text.startsWith("{") || text.startsWith("[")) {
    jsonStart = 0;
  } else if (label !== null) {
    const afterLabel = label[0].length;
    const opener = text.charAt(afterLabel);
    if (opener === "{" || opener === "[") {
      jsonStart = afterLabel;
    }
  }
  if (jsonStart < 0) {
    return text.slice(0, 160);
  }
  const payload = text.slice(jsonStart);
  let parsed: unknown = null;
  try {
    parsed = JSON.parse(payload);
  } catch {
    // A malformed args blob at the start is still machine data: strip it so raw
    // JSON never reaches the page (exact shell text never enters this branch).
    return stripMachineSyntax(payload).slice(0, 160);
  }
  if (isRecord(parsed)) {
    const extracted = commandFromRecord(parsed);
    if (extracted.length > 0) {
      // The extracted value is the exact server display command.
      return extracted.slice(0, 160);
    }
  }
  return stripMachineSyntax(payload).slice(0, 160);
}

/** WorkRowStatus is the traffic-light of one work row. */
export type WorkRowStatus = "ok" | "running" | "error" | "rejected" | "waiting" | "blocked" | "denied" | "timeout";

export interface WorkRow {
  readonly id: string;
  readonly kind: ActionKind;
  readonly verb: string;
  readonly target: string;
  readonly command: string;
  readonly status: WorkRowStatus;
  readonly detail: string;
  readonly running: boolean;
  /** Model narration rows are faint italic text inside Work, never the answer. */
  readonly narration?: boolean;
  /** One meta fragment: exit chip, matches count or duration. */
  readonly meta?: string;
  /** File-change counts matched from the turn's recorded file changes. */
  readonly added?: number;
  readonly removed?: number;
  /** blocked / denied / timeout / exit-not-recorded chip, when the row has one. */
  readonly chip?: string;
  /** Tooltip reason for a blocked/denied row. */
  readonly reason?: string;
  readonly exitCode?: number | null;
  /** A file this row touched, for the click-through file link. */
  readonly filePath?: string;
  readonly lineStart?: number;
  readonly lineEnd?: number;
  /** 0.7.1: the tool call id (the same for the live frame and the stored row). */
  readonly callId?: string;
  /** 0.7.1: the call duration in milliseconds, when recorded. */
  readonly durationMs?: number;
  /** v0.8.3: the model's short description, shown instead of verb + target. */
  readonly description?: string;
  /** v0.8.3: the working folder a command named ("" or absent: the workspace root). */
  readonly cwd?: string;
  /** v0.8.3: the file diff of an edit or create row, shown collapsed inline. */
  readonly diff?: string;
  readonly diffTruncated?: boolean;
  /** v0.8.3: an MCP tool call; its result shows as text or a table. */
  readonly mcp?: boolean;
  /** v0.8.3: wall-clock start of a running row, for its live timer. */
  readonly startedAtMs?: number;
  /** Where the command ran. A stored row does not know it. */
  readonly place?: CommandPlace;
}

function outcomeOf(action: SessionAction): {
  readonly blocked: boolean;
  readonly denied: boolean;
  readonly timeout: boolean;
  readonly waiting: boolean;
} {
  const record = action as unknown as Record<string, unknown>;
  const waiting = record["waiting"] === true || action.decision === "gate_blocked";
  const blocked = !waiting && (record["blocked"] === true || action.decision === "block");
  const denied = record["denied"] === true || action.decision === "deny" || action.decision === "reject" || action.decision === "rejected";
  const timeout = record["timeout"] === true || record["timed_out"] === true;
  return { blocked, denied, timeout, waiting };
}

function rowStatus(action: SessionAction): WorkRowStatus {
  const { blocked, denied, timeout, waiting } = outcomeOf(action);
  if (timeout) {
    return "timeout";
  }
  if (waiting) {
    return "waiting";
  }
  if (blocked) {
    return "blocked";
  }
  if (denied) {
    return "denied";
  }
  if (action.is_error === true) {
    return "error";
  }
  return "ok";
}

/** WAITING_CHIP is the muted state of a plan-gate refusal (0.7.1 A16). */
export const WAITING_CHIP = "waiting for plan approval";
/** A running call paused on a question the user has not answered yet. */
export const ASKING_CHIP = "waiting for your answer";

/**
 * outcomeChip is the one status mapping for live and stored rows (0.7.1 A15):
 * blocked, denied, timeout and waiting have their own chip; a shell call shows
 * "exit N"; "exit not recorded" only for a legacy row that predates exit codes.
 */
function outcomeChip(kind: ActionKind, status: WorkRowStatus, exitCode: number | null, legacy: boolean): string {
  switch (status) {
    case "blocked":
    case "denied":
    case "timeout":
      return status;
    case "waiting":
      return WAITING_CHIP;
    default:
      break;
  }
  if (kind !== "run" || status === "running") {
    return "";
  }
  if (exitCode !== null) {
    return `exit ${exitCode}`;
  }
  return legacy ? "exit not recorded" : "";
}

const SKIP_ROWS: ReadonlySet<string> = new Set(["finish", "final", "propose_plan", "plan_progress", "summary"]);

/** CLARIFY_TOOL is the clarifying question's tool name (v0.8.2). */
export const CLARIFY_TOOL = "ask_clarification";

/**
 * clarifyRowHidden says whether the Work row of a clarifying question is left
 * out (v0.8.3): the row shows only while the question waits for its answer or
 * when the call failed or was refused. Once answered, the answered Clarify line
 * says it, live and after a reload.
 */
export function clarifyRowHidden(tool: string, status: string): boolean {
  if (tool.trim().toLowerCase() !== CLARIFY_TOOL) {
    return false;
  }
  return status !== "waiting" && status !== "error" && status !== "blocked" && status !== "denied" && status !== "timeout";
}

/** isWorkRowTool says whether a call is a Work row (the plan and the finish are not). */
export function isWorkRowTool(tool: unknown): boolean {
  return !SKIP_ROWS.has(typeof tool === "string" ? tool.trim().toLowerCase() : "");
}

function searchMatches(output: unknown): number | null {
  if (typeof output !== "string" || output.length === 0) {
    return null;
  }
  const matches = output.split("\n").filter((line) => line.trim().length > 0).length;
  return matches > 0 ? matches : null;
}

function rowMeta(action: SessionAction, kind: ActionKind, status: WorkRowStatus): { readonly meta: string; readonly chip: string; readonly exitCode: number | null; readonly reason: string } {
  const reason = typeof action.reason === "string" ? action.reason.trim() : "";
  const rawExit = typeof action.exit_code === "number" && Number.isFinite(action.exit_code) ? Math.trunc(action.exit_code) : null;
  // A refused or timed-out call has no meaningful exit (a timeout's 124 is
  // synthetic); its chip says what happened instead.
  const exitCode = status === "blocked" || status === "denied" || status === "timeout" || status === "waiting" ? null : rawExit;
  const legacy = typeof action.started_at !== "string" && typeof action.call_id !== "string";
  const chip = outcomeChip(kind, status, exitCode, legacy);
  if (kind === "run") {
    const meta = typeof action.duration_ms === "number" && status !== "blocked" && status !== "waiting" && status !== "denied" ? formatDurationShort(action.duration_ms) : "";
    return { meta, chip, exitCode, reason };
  }
  if (kind === "search" && status === "ok") {
    const matches = searchMatches(action.output);
    return { meta: matches === null ? "" : `${matches} match${matches === 1 ? "" : "es"}`, chip, exitCode: null, reason };
  }
  return { meta: "", chip, exitCode: null, reason };
}

function looksLikePath(text: string): boolean {
  return text.length > 0 && !text.includes("\n") && (/[/.]/.test(text) && !text.startsWith("-"));
}

function pathLine(text: string): { path: string; lineStart?: number; lineEnd?: number } {
  if (!looksLikePath(text)) {
    return { path: "" };
  }
  const match = /^(.*?)(?::(\d+)(?:-(\d+))?)?$/.exec(text);
  const path = (match?.[1] ?? "").trim();
  const start = match?.[2] !== undefined ? Number(match[2]) : undefined;
  const end = match?.[3] !== undefined ? Number(match[3]) : undefined;
  return { path, ...(start !== undefined ? { lineStart: start } : {}), ...(end !== undefined ? { lineEnd: end } : {}) };
}

/**
 * rowTarget is the one display target of a row: the server's target when it
 * sent one (0.7.1), else the legacy command text. An MCP or unknown tool keeps
 * its name in front of the target.
 */
function rowTarget(kind: ActionKind, tool: string, serverTarget: unknown, legacyText: string): string {
  const target = typeof serverTarget === "string" ? serverTarget.trim().slice(0, 300) : "";
  const text = target.length > 0 ? target : legacyText;
  const toolName = tool.length > 0 ? tool : "action";
  if (kind === "other") {
    return `${toolName}${text.length > 0 ? ` ${text}` : ""}`.trim();
  }
  return text.length > 0 ? text : toolName;
}

/**
 * rowLink is the click-through file of a row. With a server target the link is
 * exactly the server's workspace-relative path (absent: no link, never the
 * display text); a legacy row without a target falls back to reading a path
 * out of its text.
 */
function rowLink(kind: ActionKind, serverTarget: unknown, serverPath: unknown, legacyTarget: string): { path: string; lineStart?: number; lineEnd?: number } {
  if (typeof serverTarget === "string") {
    const path = typeof serverPath === "string" ? serverPath.trim() : "";
    if (path.length === 0) {
      return { path: "" };
    }
    const lines = /:(\d+)(?:-(\d+))?$/.exec(serverTarget.trim());
    const start = lines?.[1] !== undefined ? Number(lines[1]) : undefined;
    const end = lines?.[2] !== undefined ? Number(lines[2]) : undefined;
    return { path, ...(start !== undefined ? { lineStart: start } : {}), ...(end !== undefined ? { lineEnd: end } : {}) };
  }
  return kind === "read" || kind === "edit" || kind === "create" ? pathLine(legacyTarget) : { path: "" };
}

/**
 * commandOutput is what a command printed, the same text live and stored: the
 * stored tool reply adds "exit_code: N" and "timed out after Ns" lines for the
 * model, which the row already shows as its chip.
 */
export function commandOutput(text: unknown): string {
  if (typeof text !== "string") {
    return "";
  }
  return withoutColors(text)
    .split("\n")
    .filter((line) => !/^exit_code: -?\d+$/.test(line.trim()) && !/^timed out after \S+$/.test(line.trim()))
    .join("\n")
    .trimEnd();
}

/** withoutColors takes out the color codes a program writes for a terminal. */
export function withoutColors(text: string): string {
  return text.replace(/\u001b\[[0-9;?]*[A-Za-z]/g, "");
}

/**
 * rowDetail is the expandable text of a row, built the same way for a live and
 * a stored row: the output, or the error of a failed non-command call. The page
 * gets the output of a live read or search only with the stored row.
 * A refused call has none (its reason is the chip's title).
 */
function rowDetail(kind: ActionKind, status: WorkRowStatus, output: string, error: string, mcp = false): string {
  if (status === "blocked" || status === "waiting" || status === "denied") {
    return "";
  }
  if (kind === "run") {
    return commandOutput(output);
  }
  if (mcp) {
    // v0.8.3: an MCP result is the row's detail, shown as text or a table.
    return output.trimEnd();
  }
  return status === "error" ? error.trim() : output.trimEnd();
}

function rowFromAction(action: SessionAction, index: number): WorkRow | null {
  const tool = typeof action.tool === "string" ? action.tool.trim() : "";
  if (SKIP_ROWS.has(tool.toLowerCase())) {
    // propose_plan renders as the plan card; finish/final are the Answer.
    return null;
  }
  const kind = actionKind(tool);
  const target = rowTarget(kind, tool, action.target, displayCommandText(action.command));
  const status = rowStatus(action);
  if (clarifyRowHidden(tool, status)) {
    return null;
  }
  const meta = rowMeta(action, kind, status);
  const path = rowLink(kind, action.target, action.path, target);
  const callId = typeof action.call_id === "string" ? action.call_id : "";
  return {
    id: `action-${typeof action.seq === "number" ? action.seq : index}`,
    kind,
    verb: actionVerb(kind),
    target,
    command: target,
    status,
    detail: rowDetail(kind, status, typeof action.output === "string" ? action.output : "", typeof action.output === "string" ? action.output : "", isMCPTool(tool)),
    running: false,
    ...(meta.meta.length > 0 ? { meta: meta.meta } : {}),
    ...(meta.chip.length > 0 ? { chip: meta.chip } : {}),
    ...(meta.reason.length > 0 ? { reason: meta.reason } : {}),
    ...(meta.exitCode !== null ? { exitCode: meta.exitCode } : {}),
    ...(path.path.length > 0 ? { filePath: path.path, ...(path.lineStart !== undefined ? { lineStart: path.lineStart } : {}), ...(path.lineEnd !== undefined ? { lineEnd: path.lineEnd } : {}) } : {}),
    ...(callId.length > 0 ? { callId } : {}),
    ...(typeof action.duration_ms === "number" && Number.isFinite(action.duration_ms) ? { durationMs: action.duration_ms } : {}),
    ...descriptionOf(action.description),
    ...(typeof action.cwd === "string" && action.cwd.trim().length > 0 ? { cwd: action.cwd.trim() } : {}),
    ...(isMCPTool(tool) ? { mcp: true } : {}),
  };
}

/** descriptionOf keeps a non-empty description string, else nothing. */
function descriptionOf(value: unknown): { readonly description?: string } {
  const text = typeof value === "string" ? value.trim() : "";
  return text.length > 0 ? { description: text } : {};
}

/** LiveActivityLike is the reducer activity shape (the component's LiveActivity). */
export interface LiveActivityLike {
  readonly id: string;
  readonly tool: string;
  readonly summary: string;
  readonly status: string;
  readonly durationNs: number | null;
  readonly reason: string | null;
  /** 0.7.1: the server display target and link path of the call. */
  readonly target?: string;
  readonly path?: string;
  readonly exitCode?: number | null;
  /** The live output of the call (tool_output frames). */
  readonly output?: string;
  /** v0.8.3: the model's short description of the call. */
  readonly description?: string;
  /** v0.8.3: the folder a command named and the call's start time. */
  readonly cwd?: string;
  readonly startedAtMs?: number | null;
  readonly place?: CommandPlace;
}

const LIVE_STATUSES: ReadonlySet<string> = new Set(["ok", "running", "error", "waiting", "blocked", "denied", "timeout"]);

function rowFromActivity(item: LiveActivityLike, index: number): WorkRow | null {
  const tool = typeof item.tool === "string" ? item.tool.trim() : "";
  if (SKIP_ROWS.has(tool.toLowerCase())) {
    return null;
  }
  const kind = actionKind(tool);
  const target = rowTarget(kind, tool, item.target, displayCommandText(item.summary));
  // A legacy "rejected" frame without an outcome is a refused call: it reads
  // as an error row, never as a running one.
  const status: WorkRowStatus = LIVE_STATUSES.has(item.status) ? (item.status as WorkRowStatus) : "error";
  // A refused call that fits no class (an argument error) still shows why.
  const rejected = item.status === "rejected";
  if (clarifyRowHidden(tool, status)) {
    return null;
  }
  const path = rowLink(kind, item.target, item.path, target);
  const exitCode =
    typeof item.exitCode === "number" && Number.isFinite(item.exitCode) && status !== "timeout" ? Math.trunc(item.exitCode) : null;
  const legacy = typeof item.target !== "string";
  const reasonText = typeof item.reason === "string" ? item.reason.trim() : "";
  // A plan-gate refusal carries the gate's reason; a call paused on a pending
  // question has none.
  const chip = status === "waiting" && reasonText.length === 0 ? ASKING_CHIP : outcomeChip(kind, status, exitCode, legacy);
  // Whole milliseconds, truncated like the stored duration_ms.
  const durationMs = typeof item.durationNs === "number" && item.durationNs > 0 ? Math.trunc(item.durationNs / 1_000_000) : null;
  const reason = typeof item.reason === "string" ? item.reason.trim() : "";
  const refused = status === "blocked" || status === "waiting" || status === "denied";
  return {
    id: `activity-${typeof item.id === "string" && item.id.length > 0 ? item.id : index}`,
    kind,
    verb: actionVerb(kind),
    target,
    command: target,
    status,
    detail: rowDetail(kind, status, typeof item.output === "string" ? item.output : "", reason, isMCPTool(tool)),
    running: status === "running",
    ...(kind === "run" && durationMs !== null && !refused ? { meta: formatDurationShort(durationMs) } : {}),
    ...(chip.length > 0 ? { chip } : {}),
    ...((refused || rejected || status === "timeout") && reason.length > 0 ? { reason } : {}),
    ...(exitCode !== null ? { exitCode } : {}),
    ...(path.path.length > 0 ? { filePath: path.path, ...(path.lineStart !== undefined ? { lineStart: path.lineStart } : {}), ...(path.lineEnd !== undefined ? { lineEnd: path.lineEnd } : {}) } : {}),
    ...(typeof item.id === "string" && item.id.length > 0 ? { callId: item.id } : {}),
    ...(durationMs !== null ? { durationMs } : {}),
    ...descriptionOf(item.description),
    ...(typeof item.cwd === "string" && item.cwd.trim().length > 0 ? { cwd: item.cwd.trim() } : {}),
    ...(isMCPTool(tool) ? { mcp: true } : {}),
    ...(kind === "run" && item.place !== undefined ? { place: item.place } : {}),
    ...(status === "running" && typeof item.startedAtMs === "number" && Number.isFinite(item.startedAtMs) ? { startedAtMs: item.startedAtMs } : {}),
  };
}

/** narrationRow wraps model narration for the Work card, never the answer. */
export function narrationRow(text: unknown, index: number): WorkRow | null {
  const value = previewText(text, 400);
  if (value.length === 0) {
    return null;
  }
  return {
    id: `narration-${index}`,
    kind: "other",
    verb: "",
    target: value.slice(0, 400),
    command: "",
    status: "ok",
    detail: "",
    running: false,
    narration: true,
  };
}

export interface WorkHeader {
  readonly title: string;
  readonly chip: "ok" | "failed" | "cancelled" | "running" | "warnings";
  readonly currentAction: string;
  readonly actionCount: number;
  readonly fileCount: number;
  readonly commandCount: number;
  readonly running: boolean;
}

/** formatDurationShort renders a duration for the work header/footer. */
export function formatDurationShort(ms: number | null): string {
  if (ms === null || !Number.isFinite(ms) || ms < 0) {
    return "0ms";
  }
  if (ms < 1000) {
    return `${Math.round(ms)}ms`;
  }
  if (ms < 60_000) {
    return `${(ms / 1000).toFixed(1)}s`;
  }
  const minutes = Math.floor(ms / 60_000);
  const seconds = Math.round((ms % 60_000) / 1000);
  return `${minutes}m ${seconds}s`;
}

function plural(count: number, singular: string, pluralWord = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : pluralWord}`;
}

export interface WorkHeaderInput {
  readonly rows: readonly WorkRow[];
  readonly actionCount: number;
  readonly fileCount: number;
  /** Shell commands of the turn (defaults to the run rows). */
  readonly commandCount?: number;
  readonly running: boolean;
  readonly durationMs: number | null;
  readonly outcome: Pick<TurnOutcome, "status" | "exitCode"> | null;
  readonly currentAction: string;
}

/** buildWorkHeader composes the one header line and its status chip. */
/**
 * buildWorkHeader composes the one header line (0.7.1 A7/A8):
 * "Working for 12s · 3 actions" while the turn runs, then
 * "Worked for 32.9s · 9 actions · 2 files · 4 commands" with a status chip.
 * Files and commands appear only when the turn had some.
 */
export function buildWorkHeader(input: WorkHeaderInput): WorkHeader {
  const duration = formatDurationShort(input.durationMs);
  const commandCount =
    typeof input.commandCount === "number" ? input.commandCount : input.rows.filter((row) => row.kind === "run" && row.narration !== true).length;
  const facts = [
    plural(input.actionCount, "action"),
    ...(input.fileCount > 0 ? [plural(input.fileCount, "file")] : []),
    ...(commandCount > 0 ? [plural(commandCount, "command")] : []),
  ].join(" · ");
  const failed = input.outcome !== null && (input.outcome.status === "failed" || input.outcome.status === "refused");
  const cancelled = input.outcome !== null && input.outcome.status === "aborted";
  const warnings = input.outcome !== null && input.outcome.status === "done_with_warnings";
  const chip: WorkHeader["chip"] = input.running
    ? "running"
    : failed
      ? "failed"
      : cancelled
        ? "cancelled"
        : warnings
          ? "warnings"
          : "ok";
  const title = input.running
    ? `Working for ${duration} · ${plural(input.actionCount, "action")}`
    : input.durationMs === null
      ? facts
      : `Worked for ${duration} · ${facts}`;
  return {
    title,
    chip,
    currentAction: input.running ? displayCommandText(input.currentAction) : "",
    actionCount: input.actionCount,
    fileCount: input.fileCount,
    commandCount,
    running: input.running,
  };
}

/** visibleWorkRows keeps the running card compact: only the last four rows. */
export function visibleWorkRows(rows: readonly WorkRow[], running: boolean): readonly WorkRow[] {
  if (!running || rows.length <= 4) {
    return rows;
  }
  return rows.slice(rows.length - 4);
}

/** defaultWorkOpen: running and failed work starts expanded, the rest collapsed. */
export function defaultWorkOpen(running: boolean, outcome: Pick<TurnOutcome, "status"> | null): boolean {
  if (running) {
    return true;
  }
  return outcome !== null && (outcome.status === "failed" || outcome.status === "refused");
}

export interface AnswerFooterFacts {
  readonly model: string;
  readonly promptTokens: number | null;
  readonly completionTokens: number | null;
  readonly durationLabel: string;
  readonly time: string;
  readonly markdownSource: string;
}

export interface AnswerFooterInput {
  readonly model: string;
  /** Provider calls of the turn; tokens are their sum. */
  readonly stats: Pick<TurnStats, "prompt_tokens" | "completion_tokens"> | null;
  /** Turn wall time; may be a summary duration or the elapsed turn clock. */
  readonly durationMs: number | null;
  readonly finishedAt: Date | number | null;
  readonly answerMarkdown: string;
}

function isoTime(value: Date | number | null): string {
  if (value === null) {
    return "";
  }
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  return date.toISOString().replace("T", " ").slice(0, 16);
}

/** answerFooterFacts collects the one footer line under the answer. */
export function answerFooterFacts(input: AnswerFooterInput): AnswerFooterFacts {
  const prompt = typeof input.stats?.prompt_tokens === "number" && Number.isFinite(input.stats.prompt_tokens) ? input.stats.prompt_tokens : null;
  const completion =
    typeof input.stats?.completion_tokens === "number" && Number.isFinite(input.stats.completion_tokens) ? input.stats.completion_tokens : null;
  const statsDurationMs =
    input.stats !== null && typeof (input.stats as { max_step_ns?: unknown }).max_step_ns === "number"
      ? Math.max(0, Number((input.stats as { max_step_ns: number }).max_step_ns / 1_000_000))
      : null;
  const wallMs = typeof input.durationMs === "number" && input.durationMs > 0 ? input.durationMs : statsDurationMs;
  return {
    model: typeof input.model === "string" ? input.model.trim() : "",
    promptTokens: prompt,
    completionTokens: completion,
    durationLabel: formatDurationShort(wallMs),
    time: isoTime(input.finishedAt),
    markdownSource: typeof input.answerMarkdown === "string" ? input.answerMarkdown : "",
  };
}

export interface FileChangeLike {
  readonly path: string;
  readonly added?: number;
  readonly removed?: number;
  readonly isNew?: boolean;
  readonly isDeleted?: boolean;
  /** v0.8.3: the unified diff, shown collapsed under its write row. */
  readonly diff?: string;
  readonly diffTruncated?: boolean;
  /** Above 0 when path is a new folder kept as one change. */
  readonly fileCount?: number;
}

function normaliseChangePath(path: unknown): string {
  return typeof path === "string" ? path.trim().replace(/^\.\//, "").replace(/^\/+/, "") : "";
}

interface MergedChange {
  added: number;
  removed: number;
  isNew: boolean;
  isDeleted: boolean;
  diff: string;
  diffTruncated: boolean;
}

function mergedFileChanges(changes: readonly FileChangeLike[] | undefined): ReadonlyMap<string, MergedChange> {
  const merged = new Map<string, MergedChange>();
  for (const change of changes ?? []) {
    const path = normaliseChangePath(change.path);
    if (path.length === 0) {
      continue;
    }
    const added = typeof change.added === "number" && Number.isFinite(change.added) ? change.added : 0;
    const removed = typeof change.removed === "number" && Number.isFinite(change.removed) ? change.removed : 0;
    const existing = merged.get(path);
    merged.set(path, {
      added: (existing?.added ?? 0) + added,
      removed: (existing?.removed ?? 0) + removed,
      isNew: (existing?.isNew ?? true) && change.isNew === true,
      isDeleted: change.isDeleted === true,
      // Several writes to one file keep every diff, in order.
      diff: [existing?.diff ?? "", typeof change.diff === "string" ? change.diff : ""].filter((part) => part.length > 0).join("\n"),
      diffTruncated: (existing?.diffTruncated ?? false) || change.diffTruncated === true,
    });
  }
  return merged;
}

function matchedCounts(
  row: WorkRow,
  changes: ReadonlyMap<string, MergedChange>,
): { readonly added?: number; readonly removed?: number; readonly diff?: string; readonly diffTruncated?: boolean } {
  if (row.kind !== "create" && row.kind !== "edit") {
    return {};
  }
  const target = normaliseChangePath(row.filePath ?? row.target);
  if (target.length === 0) {
    return {};
  }
  const direct = changes.get(target);
  const entry =
    direct ??
    [...changes.entries()].find(([path]) => target.endsWith(`/${path}`) || path.endsWith(`/${target}`))?.[1];
  if (entry === undefined) {
    // Old/unrecorded turn: omit counts rather than inventing them.
    return {};
  }
  // 0.7.1 A5: the file change attaches +N -M to its write row; v0.8.3 adds
  // the diff, shown collapsed inline.
  return {
    added: entry.added,
    ...(entry.removed > 0 || row.kind === "edit" ? { removed: entry.removed } : {}),
    ...(entry.diff.length > 0 ? { diff: entry.diff, ...(entry.diffTruncated ? { diffTruncated: true } : {}) } : {}),
  };
}

export interface AnswerTurnSummaryLike {
  readonly files?: readonly { readonly path?: string }[];
  readonly durationMs?: number | null;
}

export interface AnswerViewInput {
  readonly sessionId: string;
  /** Stored session actions (authoritative when present). */
  readonly actions?: readonly SessionAction[];
  /** Live reducer activity while the turn runs (or after a reattach). */
  readonly liveActivity?: readonly LiveActivityLike[];
  readonly turnActive: boolean;
  readonly outcome: Pick<TurnOutcome, "status" | "exitCode" | "reason"> | null;
  readonly turnSummary: AnswerTurnSummaryLike | null;
  readonly model: string;
  readonly finishedAt: Date | number | null;
  readonly answerMarkdown?: string;
  /** Model narration shown faint italic inside Work, in order. A bare string
   * lands after the last row; NarrationEntry places it before a row index. */
  readonly narration?: readonly (string | NarrationEntry)[];
  /** The turn's recorded file changes (same-path entries are merged here). */
  readonly fileChanges?: readonly FileChangeLike[];
  readonly currentAction?: string;
  readonly durationMs?: number | null;
  readonly stats?: Pick<TurnStats, "prompt_tokens" | "completion_tokens"> | null;
  readonly busyLabel?: string | null;
  /** v0.8.3: the turn's 429 waits and live reasoning. */
  readonly rateLimits?: readonly RateLimitSpanLike[];
  readonly reasoning?: string;
}

/** NarrationEntry places one narration line before a work row index. */
export interface NarrationEntry {
  readonly text: string;
  readonly beforeRow: number;
}

/** narrationEntriesFromMessages derives intermediate assistant narration. The
 * final assistant message is the Answer and never narration; finish-summary
 * roles are suppressed; a message that calls a tool is not narration (the act
 * loop does not stream that text, so the live view cannot show it either).
 * beforeRow counts the Work rows (not the plan or the finish) recorded before
 * that message, so live and stored turns place the same lines in the same
 * order. */
export function narrationEntriesFromMessages(
  messages: readonly { readonly seq?: unknown; readonly role?: unknown; readonly content?: unknown; readonly html?: unknown; readonly toolCalls?: unknown }[],
  actions: readonly { readonly seq?: unknown; readonly tool?: unknown }[],
): readonly NarrationEntry[] {
  const finalIndex = (() => {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      if (typeof messages[index]?.role === "string" && (messages[index]?.role as string) === "assistant") {
        return index;
      }
    }
    return -1;
  })();
  const actionSeqs = actions
    .filter((action) => action.tool === undefined || isWorkRowTool(action.tool))
    .map((action) => (typeof action.seq === "number" && Number.isFinite(action.seq) ? action.seq : null))
    .filter((seq): seq is number => seq !== null);
  const entries: NarrationEntry[] = [];
  messages.forEach((message, index) => {
    if (message === null || typeof message !== "object") {
      return;
    }
    if (index === finalIndex || typeof message.role !== "string" || message.role !== "assistant") {
      return;
    }
    if (Array.isArray(message.toolCalls) && message.toolCalls.length > 0) {
      return;
    }
    const content = typeof message.content === "string" ? message.content.trim() : "";
    const html = typeof message.html === "string" ? message.html : "";
    const text = content.length > 0 ? content : html.replace(/<[^>]*>/g, "").replace(/&amp;/g, "&").trim();
    if (text.length === 0) {
      return;
    }
    const seq = typeof message.seq === "number" && Number.isFinite(message.seq) ? message.seq : null;
    const before = seq === null ? 0 : actionSeqs.filter((actionSeq) => actionSeq < seq).length;
    entries.push({ text: text.slice(0, 400), beforeRow: Math.max(0, Math.trunc(before)) });
  });
  return entries;
}

export interface TurnAnswerView {
  readonly rows: readonly WorkRow[];
  readonly visibleRows: readonly WorkRow[];
  readonly header: WorkHeader;
  readonly open: boolean;
  readonly answerMarkdown: string;
  readonly failureReason: string | null;
  readonly footer: AnswerFooterFacts;
  readonly actionCount: number;
  readonly fileCount: number;
  /** v0.8.3: the turn's 429 waits, one collapsed row in the chat. */
  readonly rateLimits: readonly RateLimitSpanLike[];
  /** v0.8.3: the live reasoning, the collapsed Thinking block ("" when none). */
  readonly reasoning: string;
}

function sanitizeReason(reason: unknown): string {
  const text = typeof reason === "string" ? reason.trim() : "";
  return text.replace(/[\u0000-\u001f]+/g, " ").slice(0, 400);
}

function fileCountOf(
  rows: readonly WorkRow[],
  summary: AnswerTurnSummaryLike | null,
  changes?: ReadonlyMap<string, unknown>,
): number {
  // The session's own file changes are the "K files changed" fact when the
  // server has them (WEB-24 F12 summary); only a bare live view falls back to
  // the file paths seen in the work rows.
  const summaryPaths = new Set<string>();
  for (const file of summary?.files ?? []) {
    const path = typeof file.path === "string" ? file.path.trim() : "";
    if (path.length > 0) {
      summaryPaths.add(path);
    }
  }
  if (summaryPaths.size > 0) {
    return summaryPaths.size;
  }
  if (changes !== undefined && changes.size > 0) {
    return changes.size;
  }
  const paths = new Set<string>();
  for (const row of rows) {
    if (row.filePath !== undefined && row.filePath.length > 0) {
      paths.add(row.filePath);
    }
  }
  return paths.size;
}

/**
 * buildAnswerView builds the one readable model used for both live and stored
 * turns: work rows (last four while running), the header/status chip, the
 * answer markdown, the failure reason and the footer facts.
 */
export function buildAnswerView(input: AnswerViewInput): TurnAnswerView {
  const stored = Array.isArray(input.actions) && input.actions.length > 0;
  const rowSource: readonly WorkRow[] = stored
    ? (input.actions ?? [])
        .map((action, index) => rowFromAction(action, index))
        .filter((row): row is WorkRow => row !== null)
    : (input.liveActivity ?? [])
        .map((item, index) => rowFromActivity(item, index))
        .filter((row): row is WorkRow => row !== null);
  const fileChanges = mergedFileChanges(input.fileChanges);
  const countedRows: readonly WorkRow[] = rowSource.map((row) => ({ ...row, ...matchedCounts(row, fileChanges) }));
  const narrationEntries: NarrationEntry[] = (input.narration ?? []).map((entry) =>
    typeof entry === "string" ? { text: entry, beforeRow: countedRows.length } : entry,
  );
  const narrationByIndex = new Map<number, WorkRow[]>();
  narrationEntries.forEach((entry, index) => {
    const row = narrationRow(entry.text, index);
    if (row === null) {
      return;
    }
    const at = Math.max(0, Math.min(countedRows.length, Math.trunc(entry.beforeRow)));
    const bucket = narrationByIndex.get(at) ?? [];
    bucket.push(row);
    narrationByIndex.set(at, bucket);
  });
  const rows: WorkRow[] = [];
  for (let index = 0; index <= rowSource.length; index += 1) {
    rows.push(...(narrationByIndex.get(index) ?? []));
    if (index < countedRows.length && countedRows[index] !== undefined) {
      rows.push(countedRows[index] as WorkRow);
    }
  }
  const actionCount = countedRows.length;
  const fileCount = fileCountOf(countedRows, input.turnSummary, fileChanges);
  const running = input.turnActive === true;
  const answerMarkdown = typeof input.answerMarkdown === "string" ? input.answerMarkdown : "";
  const failed = input.outcome !== null && (input.outcome.status === "failed" || input.outcome.status === "refused");
  const reason = failed ? sanitizeReason(input.outcome?.reason) : "";
  const durationMs = running
    ? typeof input.durationMs === "number"
      ? input.durationMs
      : null
    : typeof input.turnSummary?.durationMs === "number"
      ? input.turnSummary.durationMs
      : typeof input.durationMs === "number"
        ? input.durationMs
        : null;
  const header = buildWorkHeader({
    rows,
    actionCount,
    fileCount,
    running,
    durationMs,
    outcome: input.outcome !== null && !running ? input.outcome : null,
    currentAction: input.currentAction ?? input.busyLabel ?? "",
  });
  return {
    rows,
    visibleRows: visibleWorkRows(rows, running),
    header,
    rateLimits: input.rateLimits ?? [],
    reasoning: typeof input.reasoning === "string" ? input.reasoning : "",
    open: defaultWorkOpen(running, input.outcome),
    answerMarkdown,
    failureReason: reason.length > 0 ? reason : null,
    footer: answerFooterFacts({
      model: input.model,
      stats: input.stats ?? null,
      durationMs,
      finishedAt: input.finishedAt,
      answerMarkdown,
    }),
    actionCount,
    fileCount,
  };
}
