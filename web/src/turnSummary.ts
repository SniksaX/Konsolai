// WEB-24 F12: the stored turn summary. The card is built only from data the
// page actually has (session file changes, stored actions, trajectory events,
// turn stats); anything missing is omitted, never invented.

import type { FileChange, SessionAction, TrajectoryEvent, TurnStats } from "./types.ts";
import { parseUnifiedDiff } from "./diff.ts";

/** The synthetic finish reply old servers stored when a turn ended. */
export const SYNTHETIC_FINISH_MARKER = "not executed: turn ended";

/** Track F: an interrupted-before-finish turn stores exactly this reply. */
export const FINISH_INTERRUPTED_REPLY = "turn ended before the finish call was executed";

export function isSyntheticFinishSummary(text: unknown): boolean {
  if (typeof text !== "string") {
    return false;
  }
  return text.trim().toLowerCase() === SYNTHETIC_FINISH_MARKER;
}

/** isInterruptedFinishReply reports the F12 interrupted-turn finish reply. */
export function isInterruptedFinishReply(text: unknown): boolean {
  return typeof text === "string" && text.trim().toLowerCase() === FINISH_INTERRUPTED_REPLY;
}

/** isSuppressedFinishReplyText is true for both never-rendered reply markers. */
export function isSuppressedFinishReplyText(text: unknown): boolean {
  return isSyntheticFinishSummary(text) || isInterruptedFinishReply(text);
}

export interface TurnSummaryFile {
  readonly path: string;
  readonly added: number;
  readonly removed: number;
  readonly isNew: boolean;
  readonly isDeleted: boolean;
}

export interface TurnSummaryCommand {
  readonly label: string;
  readonly exitCode: number | null;
  readonly failed: boolean;
}

export interface TurnSummaryTest {
  readonly label: string;
  readonly status: "passed" | "failed" | "unknown";
  readonly detail: string;
}

export interface TurnSummary {
  readonly files: readonly TurnSummaryFile[];
  readonly commands: readonly TurnSummaryCommand[];
  readonly tests: readonly TurnSummaryTest[];
  readonly durationMs: number | null;
  readonly promptTokens: number | null;
  readonly completionTokens: number | null;
  readonly totalTokens: number | null;
  readonly hasData: boolean;
}

const COMMAND_TOOLS: ReadonlySet<string> = new Set([
  "run_shell",
  "shell",
  "bash",
  "run_command",
  "command",
  "run_terminal",
]);

function countFile(change: FileChange): TurnSummaryFile {
  const parsed = typeof change.diff === "string" ? parseUnifiedDiff(change.diff) : { added: 0, removed: 0 };
  return {
    path: change.path,
    added: Math.max(0, parsed.added),
    removed: Math.max(0, parsed.removed),
    isNew: change.existed === false,
    isDeleted: change.is_deleted === true || (change.existed === true && change.after_hash === null),
  };
}

function exitCodeOf(text: string): number | null {
  const match = /exit(?:\s*code)?\s*[:=]?\s*(\d{1,3})/i.exec(text);
  if (match !== null && match[1] !== undefined) {
    return Number(match[1]);
  }
  const code = /code\s*[:=]\s*(\d{1,3})/i.exec(text);
  if (code !== null && code[1] !== undefined) {
    return Number(code[1]);
  }
  return null;
}

function commandOf(action: SessionAction): TurnSummaryCommand | null {
  if (!COMMAND_TOOLS.has(action.tool)) {
    return null;
  }
  // WEB-31: the stored exit code is authoritative. The output text is only a
  // fallback for old actions that predate the structured field.
  const structured = typeof action.exit_code === "number" && Number.isFinite(action.exit_code) ? Math.trunc(action.exit_code) : null;
  const label = action.command !== undefined && action.command.length > 0
    ? action.command
    : action.kind.length > 0
      ? `${action.tool} · ${action.kind}`
      : action.tool;
  return {
    label,
    exitCode: structured ?? exitCodeOf(action.output ?? ""),
    failed: structured !== null ? structured !== 0 : action.is_error === true || action.decision === "reject",
  };
}

const TEST_HINT = /(go test|cargo test|pytest|bun test|npm test|pnpm test|yarn test|deno test|jest|vitest|\bFAIL\b|\bPASS\b|\bok\s+[\w./-]+)/i;

// testStatusOf is decided from the process exit code only: output text such as
// "fail" or "error" in a successful command must not mark a test as failed.
function testStatusOf(command: TurnSummaryCommand): TurnSummaryTest["status"] {
  if (command.exitCode === null) {
    return "unknown";
  }
  return command.exitCode === 0 ? "passed" : "failed";
}

function testDetailOf(command: TurnSummaryCommand): string {
  if (command.exitCode === null) {
    return "exit not recorded";
  }
  return `exit ${command.exitCode}`;
}

function oneLine(text: string, limit = 160): string {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > limit ? `${flat.slice(0, limit - 1)}…` : flat;
}

function tokensOf(stats: TurnStats | null): {
  readonly prompt: number | null;
  readonly completion: number | null;
  readonly total: number | null;
} {
  if (stats === null) {
    return { prompt: null, completion: null, total: null };
  }
  const prompt = typeof stats.prompt_tokens === "number" ? Math.max(0, Math.trunc(stats.prompt_tokens)) : null;
  const completion =
    typeof stats.completion_tokens === "number" ? Math.max(0, Math.trunc(stats.completion_tokens)) : null;
  const total = prompt !== null || completion !== null ? (prompt ?? 0) + (completion ?? 0) : null;
  return { prompt, completion, total };
}

function durationOf(stats: TurnStats | null): number | null {
  if (stats === null) {
    return null;
  }
  const model = typeof stats.model_time_ns === "number" ? stats.model_time_ns : 0;
  const tools = typeof stats.tool_time_ns === "number" ? stats.tool_time_ns : 0;
  const total = model + tools;
  return total > 0 ? Math.round(total / 1e6) : null;
}

/** buildTurnSummary renders the F12 card data from stored session/turn data. */
export function buildTurnSummary(input: {
  readonly fileChanges: readonly FileChange[];
  readonly actions: readonly SessionAction[];
  readonly events: readonly TrajectoryEvent[];
  readonly stats: TurnStats | null;
}): TurnSummary {
  // WEB-33: two edits to the same path are one line with summed additions and
  // deletions; a path is new only when every change created it, deleted when
  // the last change removed it.
  const mergedFiles = new Map<string, TurnSummaryFile>();
  for (const change of input.fileChanges) {
    const counted = countFile(change);
    const existing = mergedFiles.get(counted.path);
    if (existing === undefined) {
      mergedFiles.set(counted.path, counted);
      continue;
    }
    mergedFiles.set(counted.path, {
      path: counted.path,
      added: existing.added + counted.added,
      removed: existing.removed + counted.removed,
      isNew: existing.isNew && counted.isNew,
      isDeleted: counted.isDeleted,
    });
  }
  const files: TurnSummaryFile[] = [...mergedFiles.values()];
  const commands: TurnSummaryCommand[] = [];
  for (const action of input.actions) {
    const command = commandOf(action);
    if (command !== null) {
      commands.push(command);
    }
  }
  const tests: TurnSummaryTest[] = [];
  const seen = new Set<string>();
  for (const command of commands) {
    if (!TEST_HINT.test(command.label)) {
      continue;
    }
    const key = command.label;
    if (seen.has(key)) {
      continue;
    }
    seen.add(key);
    tests.push({ label: oneLine(command.label, 80), status: testStatusOf(command), detail: testDetailOf(command) });
  }
  const tokens = tokensOf(input.stats);
  const durationMs = durationOf(input.stats);
  const hasData =
    files.length > 0 || commands.length > 0 || tests.length > 0 || durationMs !== null || tokens.total !== null;
  return {
    files,
    commands,
    tests,
    durationMs,
    promptTokens: tokens.prompt,
    completionTokens: tokens.completion,
    totalTokens: tokens.total,
    hasData,
  };
}
