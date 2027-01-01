// WEB-32 A1/B5: the readable-answer model. One pure model feeds the live SSE
// view and the stored session view, so both render through the same path.
//
// It also owns the display-command sanitizer: tool arguments are machine data
// (run_shell {"cmd":"ls -la","timeout_ms":30000}) and must never be printed
// verbatim in the UI. Rows always show a human command/path instead.

import { previewText } from "./markdown.ts";
import { isMCPTool } from "./transcript.ts";
import type { RateLimitSpanLike } from "./transcript.ts";
import type { CommandPlace, SessionAction, TurnOutcome } from "./types.ts";
import { isRecord } from "./read.ts";
import { START_APP_TOOL } from "./apps.ts";
import { SHOW_PLAN_TOOL } from "./shownPlan.ts";

/** The tool of a designer that opens its page in a browser. */
const SEE_PAGE_TOOL = "see_page";

/** ActionKind is the colour/verb family of one work row. */
export type ActionKind = "read" | "list" | "search" | "web" | "edit" | "create" | "run" | "ask" | "other";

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
  web_search: "web",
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
  [START_APP_TOOL]: "run",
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
  web: "Searched the web",
  edit: "Edited",
  create: "Created",
  run: "Ran",
  ask: "Asked",
  other: "Used",
};

const RUNNING_VERBS: Readonly<Record<ActionKind, string>> = {
  read: "Reading",
  list: "Listing",
  search: "Searching",
  web: "Searching the web",
  edit: "Editing",
  create: "Creating",
  run: "Running",
  ask: "Asking",
  other: "Using",
};

/** doneVerb is the verb of a row that ended. A search that failed or that the user refused is not called a search. */
function doneVerb(kind: ActionKind, status: WorkRowStatus, wrote: boolean): string {
  if (status === "not_run") {
    return "Tried";
  }
  if (kind === "web" && status !== "ok" && status !== "running") {
    return "Tried to search the web";
  }
  return wrote ? "Wrote" : actionVerb(kind);
}

/** actionVerb is the one-line verb shown before the row target. */
export function actionVerb(kind: ActionKind, running = false): string {
  return (running ? RUNNING_VERBS : VERBS)[kind];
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

/**
 * WorkRowStatus is the traffic-light of one work row. "not_run" is a call that
 * the core refused before it ran and that the model then made better itself:
 * wrong arguments, or a tool that is not there.
 */
export type WorkRowStatus = "ok" | "running" | "error" | "rejected" | "waiting" | "blocked" | "denied" | "timeout" | "not_run";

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
  /** What a search found: "12 matches". */
  readonly meta?: string;
  /** The lines of exactly this edit; absent when only a total is known. */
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
  /** v0.8.3: the model's short description, shown instead of verb + target. */
  readonly description?: string;
  /** v0.8.3: the working folder a command named ("" or absent: the workspace root). */
  readonly cwd?: string;
  /** The diff of exactly this edit, when it is known. */
  readonly diff?: string;
  readonly diffTruncated?: boolean;
  /** v0.8.3: an MCP tool call; its result shows as text or a table. */
  readonly mcp?: boolean;
  /** Where the command ran. An old stored row does not know it. */
  readonly place?: CommandPlace;
  /** It starts an app that goes on running. */
  readonly app?: boolean;
  /** A designer looked at the page that it makes. */
  readonly look?: boolean;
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

function rowStatus(action: SessionAction, broke: boolean): WorkRowStatus {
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
  if (action.repeated === true || (action.decision === "invalid" && !broke)) {
    return "not_run";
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
/** A refused try that the model solved by itself. */
export const NOT_RUN_CHIP = "not run";
/** A command that already ran with exit 0, and nothing changed since. */
export const REPEATED_CHIP = "already ran, not repeated";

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
    case "not_run":
      return NOT_RUN_CHIP;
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

const SKIP_ROWS: ReadonlySet<string> = new Set(["finish", "final", "propose_plan", SHOW_PLAN_TOOL, "plan_progress", "summary"]);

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
  return status !== "waiting" && status !== "error" && status !== "blocked" && status !== "denied" && status !== "timeout" && status !== "not_run";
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
  const exitCode = status === "blocked" || status === "denied" || status === "timeout" || status === "waiting" || status === "not_run" ? null : rawExit;
  const legacy = typeof action.started_at !== "string" && typeof action.call_id !== "string";
  const chip = action.repeated === true ? REPEATED_CHIP : outcomeChip(kind, status, exitCode, legacy);
  if (kind === "run") {
    return { meta: "", chip, exitCode, reason };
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
 * A refused call has none (its reason is the chip's title), but a try that did
 * not run opens the text that the model got.
 */
function rowDetail(kind: ActionKind, status: WorkRowStatus, output: string, error: string, mcp = false): string {
  if (status === "blocked" || status === "waiting" || status === "denied") {
    return "";
  }
  if (status === "not_run") {
    return error.trim().replace(/^error:\s*/, "");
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

function rowFromAction(action: SessionAction, index: number, broke: boolean): WorkRow | null {
  const tool = typeof action.tool === "string" ? action.tool.trim() : "";
  if (SKIP_ROWS.has(tool.toLowerCase())) {
    // propose_plan renders as the plan card; finish/final are the Answer.
    return null;
  }
  const kind = actionKind(tool);
  const target = rowTarget(kind, tool, action.target, displayCommandText(action.command));
  const status = rowStatus(action, broke);
  if (clarifyRowHidden(tool, status)) {
    return null;
  }
  const meta = rowMeta(action, kind, status);
  const output = typeof action.output === "string" ? action.output : "";
  const text = status === "not_run" && output.trim().length === 0 ? meta.reason : output;
  const path = rowLink(kind, action.target, action.path, target);
  const callId = typeof action.call_id === "string" ? action.call_id : "";
  return {
    id: `action-${typeof action.seq === "number" ? action.seq : index}`,
    kind,
    verb: doneVerb(kind, status, wroteOver(kind, action)),
    target,
    command: target,
    status,
    detail: rowDetail(kind, status, typeof action.output === "string" ? action.output : "", text, isMCPTool(tool)),
    running: false,
    ...(meta.meta.length > 0 ? { meta: meta.meta } : {}),
    ...(meta.chip.length > 0 ? { chip: meta.chip } : {}),
    ...(status !== "not_run" && meta.reason.length > 0 ? { reason: meta.reason } : {}),
    ...(meta.exitCode !== null ? { exitCode: meta.exitCode } : {}),
    ...(path.path.length > 0 ? { filePath: path.path, ...(path.lineStart !== undefined ? { lineStart: path.lineStart } : {}), ...(path.lineEnd !== undefined ? { lineEnd: path.lineEnd } : {}) } : {}),
    ...(callId.length > 0 ? { callId } : {}),
    ...(kind === "web" ? {} : descriptionOf(action.description)),
    ...startsApp(tool, false),
    ...agentWords(tool, target, status),
    ...(typeof action.cwd === "string" && action.cwd.trim().length > 0 ? { cwd: action.cwd.trim() } : {}),
    ...(isMCPTool(tool) ? { mcp: true } : {}),
    ...(kind === "run" && action.place !== undefined ? { place: action.place } : {}),
    ...ownLines(kind, action),
  };
}

/** wroteOver: a written file that lost lines was there before, so it was not created. */
function wroteOver(kind: ActionKind, from: { readonly removed?: number }): boolean {
  return kind === "create" && typeof from.removed === "number" && from.removed > 0;
}

/** ownLines is what one edit added and removed, when the server says it. */
function ownLines(kind: ActionKind, from: { readonly added?: number; readonly removed?: number }): { readonly added?: number; readonly removed?: number } {
  if (kind !== "edit" && kind !== "create") {
    return {};
  }
  return {
    ...(typeof from.added === "number" ? { added: from.added } : {}),
    ...(typeof from.removed === "number" ? { removed: from.removed } : {}),
  };
}

/** startsApp gives the step of start_app its words. */
function startsApp(tool: string, running: boolean): Pick<WorkRow, "description" | "app"> {
  return tool === START_APP_TOOL ? { description: running ? "Starting the app" : "Start the app", app: true } : {};
}

/** agentWords gives the steps that start sub-agents and wait for them their words. */
function agentWords(tool: string, target: string, status: WorkRowStatus): Partial<Pick<WorkRow, "description" | "target" | "look">> {
  if (tool === SEE_PAGE_TOOL) {
    return { look: true, description: status === "running" ? "Looking at its page" : status === "ok" ? "Looked at its page" : "Tried to look at its page", target: "" };
  }
  if (status !== "ok" && status !== "running") {
    return {};
  }
  const running = status === "running";
  if (tool === "agent_spawn") {
    return { description: running ? "Starting a sub-agent" : "Started a sub-agent", target: target.replace(/^agent_spawn\s*/, "") };
  }
  return tool === "agent_wait" ? { description: running ? "Waiting for the sub-agents" : "Waited for the sub-agents", target: "" } : {};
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
  readonly repeated?: boolean;
  readonly reason: string | null;
  /** 0.7.1: the server display target and link path of the call. */
  readonly target?: string;
  readonly path?: string;
  readonly exitCode?: number | null;
  /** The live output of the call (tool_output frames). */
  readonly output?: string;
  /** v0.8.3: the model's short description of the call. */
  readonly description?: string;
  /** v0.8.3: the folder a command named. */
  readonly cwd?: string;
  readonly place?: CommandPlace;
  /** The lines of exactly this edit. */
  readonly added?: number;
  readonly removed?: number;
}

const LIVE_STATUSES: ReadonlySet<string> = new Set(["ok", "running", "error", "waiting", "blocked", "denied", "timeout"]);

function rowFromActivity(item: LiveActivityLike, index: number, broke: boolean): WorkRow | null {
  const tool = typeof item.tool === "string" ? item.tool.trim() : "";
  if (SKIP_ROWS.has(tool.toLowerCase())) {
    return null;
  }
  const kind = actionKind(tool);
  const target = rowTarget(kind, tool, item.target, displayCommandText(item.summary));
  // A refused call that fits no class (an argument error) did not run. The one
  // that ended the turn is an error and shows why.
  const rejected = item.status === "rejected";
  const status: WorkRowStatus = LIVE_STATUSES.has(item.status) ? (item.status as WorkRowStatus) : rejected && (!broke || item.repeated === true) ? "not_run" : "error";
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
  const chip =
    item.repeated === true ? REPEATED_CHIP : status === "waiting" && reasonText.length === 0 ? ASKING_CHIP : outcomeChip(kind, status, exitCode, legacy);
  const reason = typeof item.reason === "string" ? item.reason.trim() : "";
  const refused = status === "blocked" || status === "waiting" || status === "denied";
  return {
    id: `activity-${typeof item.id === "string" && item.id.length > 0 ? item.id : index}`,
    kind,
    verb: doneVerb(kind, status, wroteOver(kind, item)),
    target,
    command: target,
    status,
    detail: rowDetail(kind, status, typeof item.output === "string" ? item.output : "", reason, isMCPTool(tool)),
    running: status === "running",
    ...(chip.length > 0 ? { chip } : {}),
    ...((refused || (rejected && status === "error") || status === "timeout") && reason.length > 0 ? { reason } : {}),
    ...(exitCode !== null ? { exitCode } : {}),
    ...(path.path.length > 0 ? { filePath: path.path, ...(path.lineStart !== undefined ? { lineStart: path.lineStart } : {}), ...(path.lineEnd !== undefined ? { lineEnd: path.lineEnd } : {}) } : {}),
    ...(typeof item.id === "string" && item.id.length > 0 ? { callId: item.id } : {}),
    // The verb of a web search says that its words left the machine.
    ...(kind === "web" ? {} : descriptionOf(item.description)),
    ...startsApp(tool, status === "running"),
    ...agentWords(tool, target, status),
    ...(typeof item.cwd === "string" && item.cwd.trim().length > 0 ? { cwd: item.cwd.trim() } : {}),
    ...(isMCPTool(tool) ? { mcp: true } : {}),
    ...(kind === "run" && item.place !== undefined ? { place: item.place } : {}),
    ...ownLines(kind, item),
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

/** WorkHeader is the state of a turn's work: how it goes or how it ended. */
export interface WorkHeader {
  readonly chip: "ok" | "failed" | "cancelled" | "running" | "warnings";
  readonly running: boolean;
  /** What the turn does while no step runs. */
  readonly currentAction: string;
  /** null when no time was measured. */
  readonly durationMs: number | null;
}

export interface WorkHeaderInput {
  readonly running: boolean;
  readonly durationMs: number | null;
  readonly outcome: Pick<TurnOutcome, "status"> | null;
  readonly currentAction: string;
}

/** buildWorkHeader says how the work of a turn goes or how it ended. */
export function buildWorkHeader(input: WorkHeaderInput): WorkHeader {
  const status = input.outcome?.status;
  const chip: WorkHeader["chip"] = input.running
    ? "running"
    : status === "failed" || status === "refused"
      ? "failed"
      : status === "aborted"
        ? "cancelled"
        : status === "done_with_warnings"
          ? "warnings"
          : "ok";
  return {
    chip,
    running: input.running,
    currentAction: input.running ? displayCommandText(input.currentAction) : "",
    durationMs: input.durationMs,
  };
}

export interface FileChangeLike {
  readonly path: string;
  readonly added?: number;
  readonly removed?: number;
  readonly isNew?: boolean;
  readonly isDeleted?: boolean;
  readonly diff?: string;
  readonly diffTruncated?: boolean;
  /** Above 0 when path is a new folder kept as one change. */
  readonly fileCount?: number;
}

function normaliseChangePath(path: unknown): string {
  return typeof path === "string" ? path.trim().replace(/^\.\//, "").replace(/^\/+/, "") : "";
}

/**
 * withOwnDiffs gives each edit its own diff. A recorded change can be the total
 * of a file, so it belongs to an edit only when the file has as many changes as
 * edits and the lines are the same.
 */
function withOwnDiffs(rows: readonly WorkRow[], changes: readonly FileChangeLike[]): readonly WorkRow[] {
  const byPath = new Map<string, FileChangeLike[]>();
  for (const change of changes) {
    const path = normaliseChangePath(change.path);
    byPath.set(path, [...(byPath.get(path) ?? []), change]);
  }
  // A row's path starts at the session's folder, the path of a change at the
  // project root.
  const changedPath = (row: WorkRow): string | null => {
    const target = normaliseChangePath(row.filePath ?? row.target);
    if (target.length === 0 || (row.kind !== "edit" && row.kind !== "create") || row.status !== "ok") {
      return null;
    }
    if (byPath.has(target)) {
      return target;
    }
    const matches = [...byPath.keys()].filter((path) => target.endsWith(`/${path}`) || path.endsWith(`/${target}`));
    return matches.length === 1 ? (matches[0] as string) : null;
  };
  const paths = rows.map(changedPath);
  const seen = new Map<string, number>();
  return rows.map((row, index) => {
    const path = paths[index] ?? null;
    if (path === null) {
      return row;
    }
    const at = seen.get(path) ?? 0;
    seen.set(path, at + 1);
    const own = byPath.get(path) ?? [];
    const change = own[at];
    const edits = paths.filter((other) => other === path).length;
    if (change === undefined || own.length !== edits || row.added === undefined || change.added !== row.added || (change.removed ?? 0) !== (row.removed ?? 0)) {
      return row;
    }
    return typeof change.diff === "string" && change.diff.length > 0
      ? { ...row, diff: change.diff, ...(change.diffTruncated === true ? { diffTruncated: true } : {}) }
      : row;
  });
}

export interface AnswerViewInput {
  /** Stored session actions (authoritative when present). */
  readonly actions?: readonly SessionAction[];
  /** Live reducer activity while the turn runs (or after a reattach). */
  readonly liveActivity?: readonly LiveActivityLike[];
  readonly turnActive: boolean;
  readonly outcome: Pick<TurnOutcome, "status"> | null;
  /** The turn did not come to its normal end, also when outcome does not say it. */
  readonly unfinished?: boolean;
  /** Model narration between the steps, in order. A bare string lands after
   * the last row; NarrationEntry places it before a row index. */
  readonly narration?: readonly (string | NarrationEntry)[];
  /** The turn's recorded file changes. */
  readonly fileChanges?: readonly FileChangeLike[];
  readonly currentAction?: string;
  readonly durationMs?: number | null;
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
  readonly header: WorkHeader;
  /** v0.8.3: the turn's 429 waits, one collapsed row in the chat. */
  readonly rateLimits: readonly RateLimitSpanLike[];
  /** v0.8.3: the live reasoning, the collapsed Thinking block ("" when none). */
  readonly reasoning: string;
}

/**
 * buildAnswerView builds the one readable model of a turn's work, for live and
 * stored turns: the rows with the narration between them, and their header.
 */
export function buildAnswerView(input: AnswerViewInput): TurnAnswerView {
  const stored = Array.isArray(input.actions) && input.actions.length > 0;
  const failed = !input.turnActive && (input.unfinished === true || input.outcome?.status === "failed" || input.outcome?.status === "refused");
  const calls: readonly { readonly tool: string }[] = (stored ? input.actions : input.liveActivity) ?? [];
  // The last step of a turn that failed is why it failed.
  const lastStep = failed ? calls.map((call) => isWorkRowTool(call.tool)).lastIndexOf(true) : -1;
  const rowSource: readonly WorkRow[] = stored
    ? (input.actions ?? [])
        .map((action, index) => rowFromAction(action, index, index === lastStep))
        .filter((row): row is WorkRow => row !== null)
    : (input.liveActivity ?? [])
        .map((item, index) => rowFromActivity(item, index, index === lastStep))
        .filter((row): row is WorkRow => row !== null);
  const steps = withOwnDiffs(rowSource, input.fileChanges ?? []);
  const narrationByIndex = new Map<number, WorkRow[]>();
  (input.narration ?? []).forEach((entry, index) => {
    const { text, beforeRow } = typeof entry === "string" ? { text: entry, beforeRow: steps.length } : entry;
    const row = narrationRow(text, index);
    if (row === null) {
      return;
    }
    const at = Math.max(0, Math.min(steps.length, Math.trunc(beforeRow)));
    const bucket = narrationByIndex.get(at) ?? [];
    bucket.push(row);
    narrationByIndex.set(at, bucket);
  });
  const rows: WorkRow[] = [];
  for (let index = 0; index <= steps.length; index += 1) {
    rows.push(...(narrationByIndex.get(index) ?? []));
    const step = steps[index];
    if (step !== undefined) {
      rows.push(step);
    }
  }
  const running = input.turnActive === true;
  return {
    rows,
    header: buildWorkHeader({
      running,
      durationMs: typeof input.durationMs === "number" ? input.durationMs : null,
      outcome: running ? null : input.outcome,
      currentAction: input.currentAction ?? "",
    }),
    rateLimits: input.rateLimits ?? [],
    reasoning: typeof input.reasoning === "string" ? input.reasoning : "",
  };
}
