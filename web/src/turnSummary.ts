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
    isDeleted: change.existed === true && change.after_hash === null,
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
  const label = action.kind.length > 0 ? `${action.tool} · ${action.kind}` : action.tool;
  const output = action.output ?? "";
  return {
    label,
    exitCode: exitCodeOf(output),
    failed: action.is_error === true || action.decision === "reject",
  };
}

const TEST_HINT = /(go test|cargo test|pytest|npm test|yarn test|jest|vitest|\bFAIL\b|\bPASS\b|\bok\s+[\w./-]+)/i;

function testStatus(text: string): TurnSummaryTest["status"] {
  if (/\bFAIL(?:ED|URE)?\b|failed?/i.test(text)) {
    return "failed";
  }
  if (/\bPASS(?:ED)?\b|\bok\b/i.test(text)) {
    return "passed";
  }
  return "unknown";
}

function oneLine(text: string, limit = 160): string {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > limit ? `${flat.slice(0, limit - 1)}…` : flat;
}

function testOf(event: TrajectoryEvent): TurnSummaryTest | null {
  const text = [event.summary, event.detail ?? "", event.result ?? ""].join(" ");
  if (!TEST_HINT.test(text)) {
    return null;
  }
  const label = event.summary.length > 0 ? event.summary : event.kind;
  return {
    label: oneLine(label, 80),
    status: testStatus(text),
    detail: oneLine(event.result ?? event.detail ?? ""),
  };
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
  const files: TurnSummaryFile[] = [];
  for (const change of input.fileChanges) {
    files.push(countFile(change));
  }
  const commands: TurnSummaryCommand[] = [];
  for (const action of input.actions) {
    const command = commandOf(action);
    if (command !== null) {
      commands.push(command);
    }
  }
  const tests: TurnSummaryTest[] = [];
  const seen = new Set<string>();
  for (const event of input.events) {
    const test = testOf(event);
    if (test !== null && !seen.has(test.label)) {
      seen.add(test.label);
      tests.push(test);
    }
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
