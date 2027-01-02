// The pure live-view reducer: SSE frames in, everything the chat and
// trajectory views render out. No React and no DOM; App.tsx only dispatches
// frames and side effects. Track T's replay tests call reduceLive/replayFrames
// with recorded fixtures; the malformed-frame behaviour below is the contract
// the render tests and the replay tests share.

import { humanKind, reveal } from "./format.ts";
import { rateLimitTotalMs, readTrajectoryRateLimits } from "./trajectory.ts";
import { frameAgent, isAgentFrame, isWorkerFrame, reduceAgents } from "./agents.ts";
import type { LiveAgent } from "./agents.ts";
import { withMemberNow } from "./memberNow.ts";
import type { MembersNow } from "./memberNow.ts";
import { readBoard } from "./teamBoard.ts";
import type { Board } from "./teamBoard.ts";
import { displayCommandText, isWorkRowTool } from "./answerView.ts";
import type { Picked } from "./pick.ts";
import type { Picture } from "./pictures.ts";
import { readAppStart, readStartApp } from "./apps.ts";
import { readAccess, readMatters, readPlace, readReview } from "./review.ts";
import { SHOW_PLAN_TOOL, answeredPlan, planResult, readShowPlan, withShownPlan } from "./shownPlan.ts";
import type { PlanAnswer, ShownPlan } from "./shownPlan.ts";
import type {
  ActivePlanStep,
  ActiveTurn,
  AppStart,
  CommandPlace,
  Decision,
  KeptData,
  NoticeData,
  NoticeLevel,
  PlanData,
  PlanStepStatus,
  Question,
  QuestionChoice,
  QuestionKind,
  RegenerateInfo,
  RunningTool,
  StreamEventType,
  TrajectoryEvent,
  TrajectoryToolCall,
  TurnOutcome,
  TurnStats,
  UseModel,
} from "./types";
import { readUseModel } from "./useModel.ts";
import { readSharedCard } from "./shared.ts";
import { readTeamsPlan } from "./teams.ts";

/** One live tool line. */
export interface LiveActivity {
  readonly id: string;
  readonly tool: string;
  readonly summary: string;
  /**
   * 0.7.1 A15/A16: a refused call is "blocked" (safety rule or outside write),
   * "waiting" (the plan gate: it runs once a plan is approved) or "denied" (the
   * user said no); "timeout" is a shell call killed at its time limit.
   */
  readonly status: "running" | "ok" | "error" | "rejected" | "waiting" | "blocked" | "denied" | "timeout";
  readonly meta: string | null;
  readonly durationNs: number | null;
  readonly reason: string | null;
  readonly inPlan: boolean;
  /** The command already succeeded in this turn, so it was not repeated. */
  readonly repeated?: boolean;
  /** Wall-clock start of a running tool (the server's start time when sent). */
  readonly startedAtMs?: number | null;
  /** 0.7.1 A5: the server display target (path, command, pattern or URL). */
  readonly target?: string;
  /** 0.7.1 A5: workspace-relative file the row links to ("" when none). */
  readonly path?: string;
  /** 0.7.1 A15: the process exit status reported by tool_finished. */
  readonly exitCode?: number | null;
  /** v0.8.3: the model's short description of the call. */
  readonly description?: string;
  /** v0.8.3: the folder a shell call named (from the frame's arguments). */
  readonly cwd?: string;
  /** Where a finished shell command ran. */
  readonly place?: CommandPlace;
  /** The lines of exactly this edit; absent when they are not known. */
  readonly added?: number;
  readonly removed?: number;
}

/** A question this tab has already answered in the live view. */
export interface AnsweredQuestionView {
  readonly question: Question;
  readonly label: string;
}

/** v0.8 R13: the coalesced model-call phase of one running turn in the page. */
export interface LiveModelState {
  readonly phase: string;
  readonly tokens: number | null;
  readonly elapsedMs: number | null;
}

/** v0.8 R13: live stdout/stderr accumulated for one running tool. */
export interface LiveToolOutput {
  readonly text: string;
  readonly truncated: boolean;
}

/** v0.8 R6: one file changed by the running turn, from a live file_changed frame. */
export interface LiveFileChange {
  readonly path: string;
  readonly isNew: boolean;
  readonly isDeleted: boolean;
  readonly linesAdded: number;
  readonly linesRemoved: number;
  readonly diff: string;
  readonly truncated: boolean;
  readonly originalBytes: number | null;
  /** Above 0 when path is a new folder kept as one change. */
  readonly fileCount?: number;
}

/** The turn this tab is following, locally started or reattached. */
export interface LiveTurn {
  readonly id: string;
  readonly sessionId: string;
  /** True between the POST and the turn id in its answer. */
  readonly pending: boolean;
}

/** The question at the end of a turn after its answer. */
export interface ReviewedQuestion {
  readonly question: Question;
  readonly decision: Decision | null;
}

export interface LiveState {
  readonly turn: LiveTurn | null;
  readonly stopping: boolean;
  readonly reconnecting: boolean;
  readonly activity: readonly LiveActivity[];
  readonly trajectory: readonly TrajectoryEvent[];
  readonly plan: PlanData | null;
  readonly question: Question | null;
  readonly answered: readonly AnsweredQuestionView[];
  readonly streamText: string;
  /** v0.8.3: the main agent's reasoning this turn (reasoning_delta), capped. */
  readonly reasoning: string;
  /** v0.8.3: the next reasoning piece starts a new paragraph (a tool ran). */
  readonly reasoningBreak: boolean;
  /** How long reasoning was before the call that runs now. */
  readonly reasoningBefore: number;
  /** v0.8.3: the reported steps of the approved plan, for the to-do panel. */
  readonly planProgress: readonly PlanStepProgress[];
  /** v0.8.3: the turn that owns planProgress ended (unreported steps say so). */
  readonly planEnded: boolean;
  /** v0.8.3: the model's context window and the last call's prompt tokens,
   * for the status bar's context fill; null until a model_call says. */
  readonly contextWindow: number | null;
  readonly lastPromptTokens: number | null;
  readonly busyLabel: string | null;
  readonly stats: TurnStats | null;
  readonly notices: readonly NoticeData[];
  /** The turn works in a sealed copy and asks at the end; null until the server says. */
  readonly tryFirst: boolean | null;
  /** The last question of the turn and its answer, kept until the next turn. */
  readonly review: ReviewedQuestion | null;
  /** What a yes at the end kept. */
  readonly kept: KeptData | null;
  /** The plans that this turn has asked about. */
  readonly shownPlans: readonly ShownPlan[];
  readonly outcome: TurnOutcome | null;
  /** WEB-32b: generated fallback summary from turn_ended (null when none). */
  readonly fallbackSummary: string | null;
  readonly optimisticUser: string | null;
  /** The pictures sent with it, until the stored message is there. */
  readonly optimisticPictures?: readonly Picture[];
  readonly optimisticPick?: Picked;
  /** The turn has no message of its own: it goes on with the work of the turn before. */
  readonly broughtBack?: boolean;
  /** It starts the app of the turn before, so what that turn kept still counts. */
  readonly startsApp?: boolean;
  /**
   * Set while a reattached replay is running: the only question frame the ring
   * may contain is the pending one from the active-turn snapshot. A frame with
   * another id is stale replay and is ignored; the marker clears at the first
   * match so later, live questions are not affected.
   */
  readonly reattachedPendingId: string | null;
  /**
   * The active-turn snapshot's newest ring id. While set, frames at or below
   * it are replay: question frames among them are stale unless they are the
   * snapshot's pending question, which the server replays exactly once.
   */
  readonly reattachLastEventId: number | null;
  /** Wall clock of the last applied frame, used for running durations. */
  readonly nowMs: number;
  /** v0.8 R13: wall-clock start of the followed turn (for elapsing labels). */
  readonly turnStartedAt: number | null;
  /** When the last piece of the answer came. */
  readonly answerAt?: number;
  /** How long the turn waited for the user until nowMs. It is not the turn's time. */
  readonly waitedMs: number;
  /** The id of the question that ended last. */
  readonly endedQuestion: string | null;
  /** v0.8 R13: coalesced model-call phase, updated by model_status frames. */
  readonly modelState: LiveModelState | null;
  /**
   * v0.7.2: provider calls reported in this turn (model_call frames). It is the
   * live step: a model call is step N, the tools it asked for share step N,
   * the same numbering as the stored trajectory.
   */
  readonly liveStep: number;
  /** v0.8 R13: accumulated live output per running tool id. */
  readonly toolOutputs: Readonly<Record<string, LiveToolOutput>>;
  /** v0.8 R6: files changed by the running turn, from live frames. */
  readonly liveFileChanges: readonly LiveFileChange[];
  /** 0.7.1 A22: the model id that served the turn's provider calls. */
  readonly servedModel: string | null;
  /**
   * 0.7.1 A3: text the model wrote before a tool call, placed before the Work
   * row it preceded (beforeRow counts the Work rows already shown), exactly as
   * the stored turn places the same message.
   */
  readonly narration: readonly { readonly text: string; readonly beforeRow: number }[];
  /**
   * v0.8: the read-only scouts of the turn. Their frames carry an agent id
   * and never reach the main Work rows, the step counter or the trajectory.
   */
  readonly agents: readonly LiveAgent[];
  /**
   * v0.9.0: each agent's own live state, keyed by agent id: its model calls,
   * tool rows, command output and reasoning, fed from the frames that carry
   * its id, so the page can show one agent's activity like a turn's.
   */
  readonly agentLive: Readonly<Record<string, LiveState>>;
  /** What the team does, when a team works on the turn. */
  readonly teamBoard: Board | null;
  /** What each worker of the team does between two steps, by its name. */
  readonly membersNow: MembersNow;
}

export interface ReduceOptions {
  /** Wall clock to record; defaults to Date.now so production is pure enough. */
  readonly now?: number;
  /** Injected sink for the once-per-type unknown-frame log (tests spy here). */
  readonly onUnknownType?: (type: string) => void;
}

/** The frame types reduceLive knows. Anything else is ignored and logged once. */
export const KNOWN_FRAME_TYPES: readonly StreamEventType[] = [
  "turn_started",
  "turn_flow",
  "busy",
  "text_delta",
  "answer_ended",
  "tool_started",
  "tool_finished",
  "tool_rejected",
  "plan_shown",
  "confirm_required",
  "diff_stat",
  "file_changed",
  "stats_ready",
  "notice",
  "turn_ended",
  "model_status",
  "tool_output",
  "model_call",
  "agent_started",
  "agent_ended",
  "agent_spawn",
  "agent_wait",
  "reasoning_delta",
  "model_retry",
  "plan_progress",
  "team_run",
  "agent_now",
  "question",
  "question_ended",
  "context_reset",
  "stream_closed",
];

const KNOWN_FRAME_SET: ReadonlySet<string> = new Set(KNOWN_FRAME_TYPES);

const NOTICE_LIMIT = 60;
const ACTIVITY_LIMIT = 200;
const MAX_REASON_LENGTH = 240;
/** Defensive client cap for accumulated tool output (the server caps at 256 KiB). */
export const TOOL_OUTPUT_LIMIT = 256 * 1024;
/** v0.8.3: the reasoning kept for the Thinking block (its head). */
const REASONING_LIMIT = 64 * 1024;
const FILE_CHANGE_LIMIT = 100;

const loggedUnknownTypes = new Set<string>();

/**
 * logUnknownFrameType logs an ignored event type once per type. An unknown
 * frame must never crash the page, but silently dropping it makes a version
 * skew impossible to see, so it is logged to the console exactly once.
 */
export function logUnknownFrameType(type: string): void {
  if (loggedUnknownTypes.has(type)) {
    return;
  }
  loggedUnknownTypes.add(type);
  if (typeof console !== "undefined" && typeof console.warn === "function") {
    console.warn(`web: ignoring unknown event type ${JSON.stringify(type)}`);
  }
}

/** resetUnknownFrameLog makes the once-per-type rule testable. */
export function resetUnknownFrameLog(): void {
  loggedUnknownTypes.clear();
}


export function createLiveState(now = Date.now()): LiveState {
  return {
    turn: null,
    stopping: false,
    reconnecting: false,
    activity: [],
    trajectory: [],
    plan: null,
    question: null,
    answered: [],
    streamText: "",
    reasoning: "",
    reasoningBreak: false,
    reasoningBefore: 0,
    planProgress: [],
    planEnded: false,
    contextWindow: null,
    lastPromptTokens: null,
    busyLabel: null,
    stats: null,
    notices: [],
    tryFirst: null,
    review: null,
    kept: null,
    shownPlans: [],
    outcome: null,
    fallbackSummary: null,
    optimisticUser: null,
    reattachedPendingId: null,
    reattachLastEventId: null,
    nowMs: now,
    turnStartedAt: null,
    waitedMs: 0,
    endedQuestion: null,
    modelState: null,
    liveStep: 0,
    toolOutputs: {},
    liveFileChanges: [],
    servedModel: null,
    narration: [],
    agents: [],
    agentLive: {},
    teamBoard: null,
    membersNow: {},
  };
}

// ---------------------------------------------------------------------------
// Defensive readers. Every value below comes from the wire or from stored
// history, so it is treated as unknown and normalized; malformed input returns
// null and the caller ignores that frame/data instead of throwing.
// ---------------------------------------------------------------------------

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function str(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function num(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

function strArray(value: unknown): readonly string[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const out: string[] = [];
  for (const item of value) {
    if (typeof item === "string") {
      out.push(item);
    }
  }
  return out;
}

function iso(ms: number): string {
  return new Date(ms).toISOString();
}

function startTimeMs(event: TrajectoryEvent): number | null {
  if (event.start === null || event.start.length === 0) {
    return null;
  }
  const parsed = new Date(event.start).getTime();
  return Number.isNaN(parsed) ? null : parsed;
}

/**
 * sanitizeReason keeps a server reason readable: control characters and
 * newlines collapse to single spaces and the text is capped. React escapes it
 * at render time, so this is display hygiene, not HTML handling.
 */
export function sanitizeReason(value: unknown): string {
  const raw = str(value);
  if (raw.length === 0) {
    return "";
  }
  const cleaned = raw
    .replace(/[\u0000-\u001f\u007f]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  if (cleaned.length <= MAX_REASON_LENGTH) {
    return cleaned;
  }
  return `${cleaned.slice(0, MAX_REASON_LENGTH - 1)}…`;
}

// yes/no are the remote_confirm and mcp_private choices; the server maps them
// onto approve/reject, so they must stay selectable on the page.
// option_1 to option_4 and skip are the clarifying question's choices (v0.8.2),
// keep_some, change and continue belong to keep_files.
const DECISIONS: ReadonlySet<string> = new Set([
  "approve",
  "reject",
  "approve_all",
  "quit",
  "yes",
  "no",
  "option_1",
  "option_2",
  "option_3",
  "option_4",
  "skip",
  "keep_some",
  "change",
  "continue",
  "always",
  "Start it and retry",
  "Continue without this check",
  "Stop",
]);
/** The busy id of the check that runs before the question at the end. */
const LAST_CHECK = "last-check";
const NOTICE_LEVELS: ReadonlySet<string> = new Set(["info", "warn", "error", "muted"]);

function readChoice(value: unknown): QuestionChoice | null {
  if (!isRecord(value)) {
    return null;
  }
  const label = str(value["label"]).trim();
  const decision = str(value["decision"]).trim();
  if (label.length === 0 || !DECISIONS.has(decision)) {
    return null;
  }
  return { label, decision: decision as Decision };
}

/**
 * readQuestion normalizes one confirmation question. A question without an id
 * cannot be answered and is dropped (null); an unknown kind is kept so the
 * renderer can fall back to a generic card; malformed choices are dropped; an
 * empty choice list is valid and renders the "no choices" note.
 */
export function readQuestion(value: unknown): Question | null {
  if (!isRecord(value)) {
    return null;
  }
  const id = str(value["question_id"]).trim();
  if (id.length === 0) {
    return null;
  }
  const kind = str(value["kind"]).trim();
  const rawChoices = value["choices"];
  const choices: QuestionChoice[] = [];
  if (Array.isArray(rawChoices)) {
    for (const raw of rawChoices) {
      const choice = readChoice(raw);
      if (choice !== null) {
        choices.push(choice);
      }
    }
  }
  const question: Question = {
    question_id: id,
    kind: (kind.length > 0 ? kind : "unknown") as QuestionKind,
    title: str(value["title"]),
    detail: str(value["detail"]),
    choices,
  };
  const rawOptions = value["options"];
  const options = Array.isArray(rawOptions)
    ? rawOptions.filter((option): option is string => typeof option === "string")
    : [];
  const diff = str(value["diff"]);
  const base: Question = value["plain"] === true ? { ...question, plain: true } : question;
  const withDiff: Question = diff.length > 0 ? { ...base, diff } : base;
  const withOptions: Question = options.length > 0 ? { ...withDiff, options } : withDiff;
  const fallback = str(value["default"]).trim();
  // The facts of the questions that a card draws. Without them it shows the text.
  const review = kind === "keep_files" ? readReview(value["review"]) : null;
  const matters = kind === "keep_files" ? readMatters(value["matters"]) : [];
  const access = kind === "host_command" ? readAccess(value["access"]) : null;
  const plan = kind === "show_plan" ? readShowPlan(value["plan"]) : null;
  const app = kind === "start_app" ? readStartApp(value["app"]) : null;
  const teams = kind === "start_teams" ? readTeamsPlan(value["teams"]) : null;
  const shared = kind === "remote_confirm" ? readSharedCard(value["shared"]) : null;
  return {
    ...withOptions,
    ...(fallback.length > 0 ? { default: fallback } : {}),
    ...(review !== null ? { review } : {}),
    ...(matters.length > 0 ? { matters } : {}),
    ...(access !== null ? { access } : {}),
    ...(plan !== null ? { plan } : {}),
    ...(app !== null ? { app } : {}),
    ...(teams !== null ? { teams } : {}),
    ...(shared !== null ? { shared } : {}),
  };
}

/**
 * readQuestionLoose is the renderer-side reader: it never returns null and
 * fills placeholders so a malformed question still renders a generic card.
 */
export function readQuestionLoose(value: unknown): Question {
  return (
    readQuestion(value) ?? {
      question_id: "question",
      kind: "unknown" as QuestionKind,
      title: "",
      detail: "",
      choices: [],
    }
  );
}

/**
 * planPreviewAddsDetail reports whether the question detail carries anything
 * the plan grid (summary, steps, files, commands, MCP tools) does not already
 * show, so the plan card never renders the same content twice. Free text beyond
 * the grid still gets the preview block.
 */
export function planPreviewAddsDetail(detail: string, plan: PlanData | null): boolean {
  const text = detail.trim();
  if (text.length === 0) {
    return false;
  }
  if (plan === null) {
    return true;
  }
  const known = new Set<string>();
  const add = (value: string): void => {
    const clean = value.trim().toLowerCase();
    if (clean.length > 0) {
      known.add(clean);
    }
  };
  add(plan.summary);
  for (const step of plan.steps ?? []) add(step);
  for (const file of plan.files ?? []) add(file);
  for (const command of plan.commands ?? []) add(command);
  for (const tool of plan.mcp_tools ?? []) add(tool);
  // The preview writes each list in one line, and a command can hold a comma.
  for (const list of [plan.files, plan.commands, plan.mcp_tools]) add((list ?? []).join(", "));
  for (const line of text.split("\n")) {
    let body = line.trim();
    if (body.length === 0) {
      continue;
    }
    body = body.replace(/^\d+[.)]\s*/, "");
    const lower = body.toLowerCase();
    const labelled = lower.match(/^(steps?|files?|commands?|mcp tools?)\s*:\s*(.*)$/);
    if (labelled !== null) {
      // The plan says beside a file that it runs code later.
      const rest = (labelled[2] ?? "").replaceAll(" (runs code later: asks separately)", "").trim();
      if (rest.length === 0 || known.has(rest)) {
        continue;
      }
      const items = rest.split(/\s*,\s*/).filter((item) => item.length > 0);
      if (items.every((item) => known.has(item.toLowerCase()))) {
        continue;
      }
      return true;
    }
    if (known.has(lower)) {
      continue;
    }
    return true;
  }
  return false;
}

export function readPlan(value: unknown): PlanData | null {
  if (!isRecord(value)) {
    return null;
  }
  const list = (key: string): readonly string[] => strArray(value[key]).map(reveal);
  const summary = reveal(str(value["summary"])).trim();
  const preview = reveal(str(value["preview"]));
  const steps = list("steps");
  const files = list("files");
  const commands = list("commands");
  const mcpTools = list("mcp_tools");
  const absolutePaths = list("absolute_paths");
  const later = list("later");
  if (
    summary.length === 0 &&
    preview.length === 0 &&
    steps.length === 0 &&
    files.length === 0 &&
    commands.length === 0 &&
    mcpTools.length === 0 &&
    absolutePaths.length === 0
  ) {
    return null;
  }
  const plan: PlanData = {
    summary,
    ...(preview.length > 0 ? { preview } : {}),
    ...(steps.length > 0 ? { steps } : {}),
    ...(files.length > 0 ? { files } : {}),
    ...(commands.length > 0 ? { commands } : {}),
    ...(mcpTools.length > 0 ? { mcp_tools: mcpTools } : {}),
    ...(absolutePaths.length > 0 ? { absolute_paths: absolutePaths } : {}),
    ...(later.length > 0 ? { later } : {}),
    ...(value["sealed"] === true ? { sealed: true } : {}),
  };
  return plan;
}

export function readNotice(value: unknown): NoticeData | null {
  if (!isRecord(value)) {
    return null;
  }
  const text = str(value["text"]).trim();
  if (text.length === 0) {
    return null;
  }
  const level = str(value["level"]).trim();
  const kept = readKept(value["kept"]);
  return { text, level: (NOTICE_LEVELS.has(level) ? level : "info") as NoticeLevel, ...(kept !== null ? { kept } : {}) };
}

function readKept(value: unknown): KeptData | null {
  if (!isRecord(value)) {
    return null;
  }
  const size = strArray(value["size"]);
  return size.length === 0 ? null : { size, commit: value["commit"] === true, undo: value["undo"] === true };
}

export function readStats(value: unknown): TurnStats | null {
  if (!isRecord(value)) {
    return null;
  }
  const steps = num(value["steps"]);
  if (steps === null) {
    return null;
  }
  const serving = isRecord(value["serving"]) ? value["serving"] : {};
  const pricing = isRecord(value["pricing"]) ? value["pricing"] : {};
  const rawName = str(serving["name"]);
  const rawId = str(serving["id"]);
  const rawRole = str(serving["role"]);
  const rawServing: TurnStats["serving"] = {
    ...(rawName.length > 0 ? { name: rawName } : {}),
    ...(rawId.length > 0 ? { id: rawId } : {}),
    ...(rawRole.length > 0 ? { role: rawRole } : {}),
    ...(typeof serving["remote"] === "boolean" ? { remote: serving["remote"] } : {}),
  };
  const rawPricing: TurnStats["pricing"] = {
    ...(typeof pricing["remote"] === "boolean" ? { remote: pricing["remote"] } : {}),
    ...(num(pricing["price_in"]) !== null ? { price_in: num(pricing["price_in"]) as number } : {}),
    ...(num(pricing["price_out"]) !== null ? { price_out: num(pricing["price_out"]) as number } : {}),
  };
  const stats: {
    -readonly [K in keyof TurnStats]: TurnStats[K];
  } = {
    steps: Math.max(0, Math.trunc(steps)),
    rejects: Math.max(0, Math.trunc(num(value["rejects"]) ?? 0)),
    outside_plan: Math.max(0, Math.trunc(num(value["outside_plan"]) ?? 0)),
    max_step_ns: Math.max(0, num(value["max_step_ns"]) ?? 0),
    serving: rawServing,
    pricing: rawPricing,
  };
  for (const key of [
    "mcp_calls",
    "reasoning_tokens",
    "prompt_tokens",
    "completion_tokens",
    "model_time_ns",
    "tool_time_ns",
  ] as const) {
    const parsed = num(value[key]);
    if (parsed !== null) {
      stats[key] = Math.max(0, parsed);
    }
  }
  const intent = str(value["intent"]);
  if (intent.length > 0) {
    stats.intent = intent;
  }
  return stats;
}

/** readActiveTurn normalizes GET /api/turns/active (or the embedded snapshot). */
export function readActiveTurn(value: unknown): ActiveTurn | null {
  if (!isRecord(value)) {
    return null;
  }
  const turnId = str(value["turn_id"]).trim();
  const sessionId = str(value["session_id"]).trim();
  if (turnId.length === 0) {
    return null;
  }
  // The server sends last_event_id as a JSON number; older prompts described a
  // string, so both are accepted and normalized to a decimal string.
  const rawLastEventId = value["last_event_id"];
  const lastEventId =
    typeof rawLastEventId === "number" && Number.isFinite(rawLastEventId)
      ? String(Math.max(0, Math.trunc(rawLastEventId)))
      : str(rawLastEventId);
  return {
    turn_id: turnId,
    session_id: sessionId.length > 0 ? sessionId : "",
    status: str(value["status"]).trim() || "active",
    started_at: str(value["started_at"]),
    intent: str(value["intent"]),
    model: str(value["model"]),
    pending_question: readQuestion(value["pending_question"]),
    last_event_id: lastEventId,
    workspace: str(value["workspace"]),
    running: value["running"] !== false,
    ...(readModelState(value["model_state"]) !== null
      ? {
          model_state: (() => {
            const modelState = readModelState(value["model_state"]) as LiveModelState;
            return { phase: modelState.phase, tokens: modelState.tokens, elapsed_ms: modelState.elapsedMs };
          })(),
        }
      : {}),
    ...(readRunningTools(value["running_tools"]).length > 0
      ? { running_tools: readRunningTools(value["running_tools"]) }
      : {}),
    ...readActivePlan(value),
    ...(typeof value["try_first"] === "boolean" ? { try_first: value["try_first"] } : {}),
    ...(num(value["waited_ms"]) !== null ? { waited_ms: Math.max(0, num(value["waited_ms"]) as number) } : {}),
  };
}

/** readActivePlan reads the v0.8.3 plan and plan_progress snapshot fields. */
function readActivePlan(value: Record<string, unknown>): Pick<ActiveTurn, "plan" | "plan_progress"> {
  const plan = value["plan"];
  const progress = value["plan_progress"];
  if (!isRecord(plan) || !Array.isArray(progress)) {
    return {};
  }
  const steps: ActivePlanStep[] = [];
  for (const item of progress) {
    if (!isRecord(item)) {
      continue;
    }
    const step = num(item["step"]);
    const status = str(item["status"]);
    if (step === null || step < 1 || !isStepStatus(status)) {
      continue;
    }
    const note = str(item["note"]).trim();
    const startedAt = str(item["started_at"]);
    const endedAt = str(item["ended_at"]);
    const agent = str(item["agent"]).trim();
    const task = str(item["task"]).trim() || str(item["task_id"]).trim();
    steps.push({
      step: Math.trunc(step),
      status,
      ...(note.length > 0 ? { note } : {}),
      ...(agent.length > 0 ? { agent } : {}),
      ...(task.length > 0 ? { task } : {}),
      ...(startedAt.length > 0 ? { started_at: startedAt } : {}),
      ...(endedAt.length > 0 ? { ended_at: endedAt } : {}),
    });
  }
  return steps.length > 0 ? { plan: { summary: str(plan["summary"]), steps: strArray(plan["steps"]) }, plan_progress: steps } : {};
}

/** One reported plan step in the live state (v0.8.3). */
export interface PlanStepProgress {
  readonly step: number;
  readonly status: PlanStepStatus;
  readonly note?: string;
  /** v0.10.0 additive: the agent id that worked this step. */
  readonly agent?: string;
  /** v0.10.0 additive: the task key/id that worked this step. */
  readonly task?: string;
  readonly startedAtMs?: number;
  readonly endedAtMs?: number;
}

function isStepStatus(value: string): value is PlanStepStatus {
  return value === "in_progress" || value === "done" || value === "failed" || value === "skipped";
}

function readStepProgress(data: Record<string, unknown>, at: number): (PlanStepProgress & { readonly at: number }) | null {
  const step = num(data["step"]);
  const status = str(data["status"]);
  if (step === null || step < 1 || !isStepStatus(status)) {
    return null;
  }
  const note = str(data["note"]).trim();
  const agent = str(data["agent"]).trim();
  const task = (str(data["task"]).trim() || str(data["task_id"]).trim());
  return {
    step: Math.trunc(step),
    status,
    ...(note.length > 0 ? { note } : {}),
    ...(agent.length > 0 ? { agent } : {}),
    ...(task.length > 0 ? { task } : {}),
    at,
  };
}

/** applyStepProgress records one report: an in-progress step keeps its first start, an end stamps it. */
function applyStepProgress(list: readonly PlanStepProgress[], report: PlanStepProgress & { readonly at: number }): readonly PlanStepProgress[] {
  const existing = list.find((item) => item.step === report.step);
  const note = report.note ?? existing?.note;
  const agent = report.agent ?? existing?.agent;
  const task = report.task ?? existing?.task;
  const startedAtMs = report.status === "in_progress" ? existing?.startedAtMs ?? report.at : existing?.startedAtMs;
  const next: PlanStepProgress = {
    step: report.step,
    status: report.status,
    ...(note !== undefined ? { note } : {}),
    ...(agent !== undefined ? { agent } : {}),
    ...(task !== undefined ? { task } : {}),
    ...(startedAtMs !== undefined ? { startedAtMs } : {}),
    ...(report.status !== "in_progress" ? { endedAtMs: report.at } : {}),
  };
  const rest = list.filter((item) => item.step !== report.step);
  return [...rest, next].sort((a, b) => a.step - b.step);
}

function snapshotStepProgress(item: ActivePlanStep): PlanStepProgress {
  const started = serverTimeMs(item.started_at);
  const ended = serverTimeMs(item.ended_at);
  return {
    step: item.step,
    status: item.status,
    ...(item.note !== undefined ? { note: item.note } : {}),
    ...(item.agent !== undefined ? { agent: item.agent } : {}),
    ...(item.task !== undefined ? { task: item.task } : {}),
    ...(started !== null ? { startedAtMs: started } : {}),
    ...(ended !== null ? { endedAtMs: ended } : {}),
  };
}

/** parseEventId reads a decimal ring id; anything else is no marker (null). */
function parseEventId(value: string): number | null {
  if (value.length === 0 || !/^\d+$/.test(value)) {
    return null;
  }
  const parsed = Number(value);
  return Number.isSafeInteger(parsed) ? parsed : null;
}

/** readModelState normalizes the model-call phase of one frame/snapshot row. */
export function readModelState(value: unknown): LiveModelState | null {
  if (!isRecord(value)) {
    return null;
  }
  const phase = str(value["phase"]).trim();
  if (phase.length === 0) {
    return null;
  }
  const tokens = num(value["tokens"]);
  const elapsedMs = num(value["elapsed_ms"]);
  return {
    phase,
    tokens: tokens === null ? null : Math.max(0, Math.trunc(tokens)),
    elapsedMs: elapsedMs === null ? null : Math.max(0, Math.trunc(elapsedMs)),
  };
}

/** readRunningTool normalizes one running-tools snapshot row. */
export function readRunningTool(value: unknown): RunningTool | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const id = str(record["id"]).trim();
  if (id.length === 0) {
    return null;
  }
  return {
    id,
    tool: str(record["tool"]).trim() || "tool",
    summary: str(record["summary"]).trim(),
    started_at: str(record["started_at"]),
    elapsed_ms: num(record["elapsed_ms"]),
    waiting_for_answer: record["waiting_for_answer"] === true,
    output: str(record["output"]),
    truncated: record["truncated"] === true,
  };
}

/** readRunningTools normalizes the running-tools snapshot rows. */
export function readRunningTools(value: unknown): readonly RunningTool[] {
  const tools: RunningTool[] = [];
  for (const raw of Array.isArray(value) ? value : []) {
    const tool = readRunningTool(raw);
    if (tool !== null) {
      tools.push(tool);
    }
  }
  return tools;
}

/**
 * readActiveTurns normalizes GET /api/turns/active from the v0.8 list shape
 * ({"turns":[...]}, idle {"turns":[]}), the older single-object/204 shape, and
 * a bare array, so the page works across the server track landing.
 */
export function readActiveTurns(value: unknown): readonly ActiveTurn[] {
  if (value === null || value === undefined) {
    return [];
  }
  const record = isRecord(value) ? value : null;
  const source = record !== null ? record["turns"] : value;
  const rows = Array.isArray(source) ? source : [];
  const turns: ActiveTurn[] = [];
  for (const row of rows) {
    const turn = readActiveTurn(row);
    if (turn !== null) {
      turns.push(turn);
    }
  }
  // Older adapter: one bare object (or {turn:...}) instead of a list.
  if (turns.length === 0 && record !== null && record["turn_id"] === undefined && isRecord(record["turn"])) {
    const single = readActiveTurn(record["turn"]);
    return single === null ? [] : [single];
  }
  if (turns.length === 0 && record !== null && record["turn_id"] !== undefined) {
    const single = readActiveTurn(record);
    return single === null ? [] : [single];
  }
  return turns;
}

/** readRegenerateInfo normalizes GET /api/sessions/{id}/regenerate. */
export function readRegenerateInfo(value: unknown): RegenerateInfo | null {
  if (!isRecord(value)) {
    return null;
  }
  const filesChanged = num(value["files_changed"]);
  return {
    can_regenerate: value["can_regenerate"] === true,
    running: value["running"] === true,
    last_user_message: str(value["last_user_message"]),
    files_changed: filesChanged === null ? 0 : Math.max(0, Math.trunc(filesChanged)),
  };
}

/** The normalized end of a turn: status, exit code and a readable reason. */
export interface TurnEnd {
  readonly status: TurnOutcome["status"];
  readonly exitCode: number;
  readonly reason: string;
  /** WEB-33 C: wall time and summed tokens sent by the turn_ended frame. */
  readonly durationMs: number | null;
  readonly promptTokens: number | null;
  readonly completionTokens: number | null;
  readonly start: AppStart | null;
  readonly useModel: UseModel | null;
  readonly goOn: boolean;
}

export function readTurnEnd(value: unknown): TurnEnd {
  const data: Record<string, unknown> | null = isRecord(value) ? value : null;
  const rawStatus = data !== null ? str(data["status"]).trim() : "";
  const status: TurnEnd["status"] =
    rawStatus === "finished" ||
    rawStatus === "aborted" ||
    rawStatus === "failed" ||
    rawStatus === "refused" ||
    rawStatus === "done_with_warnings"
      ? rawStatus
      : "failed";
  const exitCode = data !== null ? num(data["exit_code"]) : null;
  const reason =
    data !== null && str(data["reason"]).length > 0
      ? sanitizeReason(data["reason"])
      : data !== null
        ? ""
        : "the server sent no turn detail";
  const duration = data !== null ? num(data["duration_ms"]) : null;
  const promptTokens = data !== null ? num(data["prompt_tokens"]) : null;
  const completionTokens = data !== null ? num(data["completion_tokens"]) : null;
  return {
    status,
    exitCode: exitCode === null ? -1 : Math.trunc(exitCode),
    reason,
    durationMs: duration === null ? null : Math.max(0, Math.trunc(duration)),
    promptTokens: promptTokens === null ? null : Math.max(0, Math.trunc(promptTokens)),
    completionTokens: completionTokens === null ? null : Math.max(0, Math.trunc(completionTokens)),
    start: data !== null ? readAppStart(data["start"]) : null,
    useModel: data !== null ? readUseModel(data["use_model"]) : null,
    goOn: data !== null && data["go_on"] === true,
  };
}

/**
 * visibleTrajectory is what the Trajectory tab shows: while the live turn is
 * running its SSE events own the view (replay from the ring gives the whole
 * turn), so an in-flight GET cannot duplicate rows; after turn_ended App passes
 * active=false and the reconciled stored trajectory is shown. With no live
 * events yet the stored events keep the tab useful while the stream connects.
 */
export function visibleTrajectory(
  stored: readonly TrajectoryEvent[],
  live: readonly TrajectoryEvent[],
  active: boolean,
): readonly TrajectoryEvent[] {
  if (active && live.length > 0) {
    const offset = storedTurnsBefore(stored, live);
    return offset === 0 ? [...live] : live.map((event) => ({ ...event, turn: (event.turn ?? 1) + offset }));
  }
  return [...stored];
}

/**
 * stampTurnStep gives every new live event its turn (1, the running turn; the
 * view adds the stored turns before it) and its step: the turn start is step
 * 0, the streaming answer is the call in progress (step + 1), and every other
 * row belongs to the current provider call. A row that already has its turn
 * and step keeps them.
 */
function stampTurnStep(events: readonly TrajectoryEvent[], step: number): readonly TrajectoryEvent[] {
  let changed = false;
  const out = events.map((event) => {
    if (typeof event.turn === "number" && typeof event.step === "number") {
      return event;
    }
    changed = true;
    const own = event.id === "live-turn-start" ? 0 : event.id === "live-answer" ? step + 1 : step;
    return { ...event, turn: 1, step: own };
  });
  return changed ? out : events;
}

/**
 * storedTurnsBefore counts the stored turns that precede the running one: the
 * stored user messages sent before the live turn started (both times are the
 * server's, compared to the second). Without those times it falls back to the
 * newest stored turn number.
 */
function storedTurnsBefore(stored: readonly TrajectoryEvent[], live: readonly TrajectoryEvent[]): number {
  const startEvent = live.find((event) => event.id === "live-turn-start");
  const liveStart = startEvent !== undefined ? startTimeMs(startEvent) : null;
  const users = stored.filter((event) => event.kind === "USER");
  const userStarts = users.map((event) => startTimeMs(event));
  if (liveStart !== null && userStarts.every((value) => value !== null)) {
    const liveSecond = Math.floor(liveStart / 1000);
    return userStarts.filter((value) => value !== null && Math.floor(value / 1000) < liveSecond).length;
  }
  let newest = 0;
  for (const event of stored) {
    if (typeof event.turn === "number" && Number.isFinite(event.turn) && event.turn > newest) {
      newest = Math.trunc(event.turn);
    }
  }
  return newest;
}

/**
 * shouldRestartStream tells App whether a same-turn reattach must reopen the
 * event stream: after a gave-up close the stream is offline and the stream
 * effect (keyed by the turn id) would otherwise never run again.
 */
export function shouldRestartStream(phase: string): boolean {
  return phase === "idle" || phase === "offline";
}

// ---------------------------------------------------------------------------
// Trajectory helpers. Live events get deterministic ids so a replay test and
// a render test see the same list, and so text deltas update one event.
// ---------------------------------------------------------------------------

function upsertTrajectory(events: readonly TrajectoryEvent[], next: TrajectoryEvent): readonly TrajectoryEvent[] {
  const index = events.findIndex((event) => event.id === next.id);
  if (index < 0) {
    return [...events, next];
  }
  return events.map((event, position) => (position === index ? next : event));
}

export function mergeTrajectoryEvents(
  stored: readonly TrajectoryEvent[],
  live: readonly TrajectoryEvent[],
): readonly TrajectoryEvent[] {
  if (live.length === 0) {
    return [...stored];
  }
  const seen = new Set(stored.map((event) => event.id));
  const extra = live.filter((event) => !seen.has(event.id));
  return extra.length === 0 ? [...stored] : [...stored, ...extra];
}

function trajectoryEvent(
  id: string,
  kind: TrajectoryEvent["kind"],
  lane: TrajectoryEvent["lane"],
  summary: string,
  detail: string | null,
  start: string,
): TrajectoryEvent {
  return { id, kind, lane, summary, detail, start, duration_ms: null, tokens: null, result: null };
}

function finishRunning(events: readonly TrajectoryEvent[], now: number, result: string): readonly TrajectoryEvent[] {
  return events.map((event) => {
    if (event.duration_ms !== null || event.start === null) {
      return event;
    }
    const start = startTimeMs(event);
    if (start === null) {
      return event;
    }
    return { ...event, duration_ms: Math.max(0, now - start), result: event.result ?? result };
  });
}

/**
 * Reading a stored session message. A tool-call-only assistant message carries
 * its calls in tool_calls and an empty content: it renders as compact tool
 * lines, never as an empty assistant bubble.
 */
export function toolCallLines(value: unknown): readonly { readonly id: string; readonly name: string; readonly summary: string }[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const lines: { id: string; name: string; summary: string }[] = [];
  value.forEach((raw, index) => {
    if (!isRecord(raw)) {
      return;
    }
    const fn = isRecord(raw["function"]) ? raw["function"] : null;
    if (fn === null) {
      return;
    }
    const name = str(fn["name"]).trim();
    if (name.length === 0) {
      return;
    }
    const id = str(raw["id"]).trim() || `tool-call-${index}`;
    const summary = summarizeToolArguments(fn["arguments"]);
    lines.push({ id, name, summary });
  });
  return lines;
}

function summarizeToolArguments(value: unknown): string {
  // B5: the summary is human text on a tool line. Raw JSON (or a key=value
  // dump of it) must never reach the page: displayCommandText extracts the
  // command/path for shell and other tools and strips machine syntax.
  if (typeof value !== "string" || value.trim().length === 0) {
    return "";
  }
  return truncate(displayCommandText(value), 90);
}

function truncate(text: string, max: number): string {
  return text.length <= max ? text : `${text.slice(0, max - 1)}…`;
}

// ---------------------------------------------------------------------------
// State transitions used by App for the parts that are not a frame.
// ---------------------------------------------------------------------------

function withNotice(state: LiveState, notice: NoticeData): LiveState {
  if (state.notices.length >= NOTICE_LIMIT) {
    return { ...state, notices: [...state.notices.slice(state.notices.length - NOTICE_LIMIT + 1), notice] };
  }
  return { ...state, notices: [...state.notices, notice] };
}

/** beginTurn clears the previous live view and starts a locally sent turn. */
export function beginTurn(sessionId: string, now = Date.now()): LiveState {
  const fresh = createLiveState(now);
  return { ...fresh, turn: { id: "pending", sessionId, pending: true } };
}

/** beginBringBack starts the turn that opens the last question again. No message of the user leads it. */
export function beginBringBack(sessionId: string, now = Date.now()): LiveState {
  return { ...beginTurn(sessionId, now), broughtBack: true };
}

/** beginStartApp starts the turn that starts the app of the turn before. No message of the user leads it. */
export function beginStartApp(sessionId: string, before: LiveState, now = Date.now()): LiveState {
  const { review, kept, contextWindow, lastPromptTokens } = before;
  return { ...beginBringBack(sessionId, now), startsApp: true, review, kept, contextWindow, lastPromptTokens };
}

export function setOptimisticUser(state: LiveState, text: string | null, pictures: readonly Picture[] = [], pick: Picked | null = null): LiveState {
  return { ...state, optimisticUser: text, ...(pictures.length > 0 ? { optimisticPictures: pictures } : {}), ...(pick !== null ? { optimisticPick: pick } : {}) };
}

/** markTurnId records the POST answer that names the running turn. */
export function markTurnId(state: LiveState, turnId: string, sessionId: string): LiveState {
  const current = state.turn;
  if (current === null) {
    return { ...state, turn: { id: turnId, sessionId, pending: false } };
  }
  return {
    ...state,
    turn: {
      id: turnId.length > 0 ? turnId : current.id,
      sessionId: sessionId.length > 0 ? sessionId : current.sessionId,
      pending: false,
    },
  };
}

/** attachActiveTurn rebuilds the live view from one GET /api/turns/active snapshot. */
export function attachActiveTurn(active: ActiveTurn, now = Date.now()): LiveState {
  const fresh = createLiveState(now);
  return {
    ...fresh,
    turn: { id: active.turn_id, sessionId: active.session_id, pending: false },
    question: active.pending_question,
    review: reviewed(active.pending_question, null),
    shownPlans: active.pending_question === null ? [] : asksPlan([], active.pending_question),
    tryFirst: active.try_first ?? null,
    turnStartedAt: Number.isFinite(Date.parse(active.started_at)) ? Date.parse(active.started_at) : null,
    waitedMs: active.waited_ms ?? 0,
    ...(active.plan !== undefined && active.plan_progress !== undefined && active.plan_progress.length > 0
      ? {
          plan: { summary: active.plan.summary, ...(active.plan.steps.length > 0 ? { steps: active.plan.steps } : {}) },
          planProgress: active.plan_progress.map(snapshotStepProgress),
        }
      : {}),
    reattachedPendingId: active.pending_question !== null ? active.pending_question.question_id : null,
    reattachLastEventId: parseEventId(active.last_event_id),
  };
}

/** clearActiveTurn ends the local following state without inventing an outcome. */
export function clearActiveTurn(state: LiveState, reason: string | null = null): LiveState {
  const next: LiveState = {
    ...state,
    turn: null,
    stopping: false,
    reconnecting: false,
    busyLabel: null,
    question: null,
  };
  if (reason === null || reason.length === 0) {
    return next;
  }
  return withNotice(next, { level: "warn", text: reason });
}

/**
 * F4: a send that fails before the server started a turn keeps no phantom
 * prompt: the optimistic user bubble and the pending turn are removed.
 */
export function abandonTurn(state: LiveState): LiveState {
  return createLiveState(state.nowMs);
}

/**
 * F10: once the stored conversation is reloaded after a turn, the per-session
 * live activity/trajectory/outcome is cleared so the stored messages cannot be
 * shown twice. The plan and answered questions are kept because the approved
 * plan still collapses in place (R4).
 */
export function settleStoredTurn(state: LiveState): LiveState {
  const fresh = createLiveState(state.nowMs);
  return { ...fresh, plan: state.plan, answered: state.answered, planProgress: state.planProgress, planEnded: state.planProgress.length > 0 || state.planEnded, tryFirst: state.tryFirst, review: state.review, kept: state.kept, contextWindow: state.contextWindow, lastPromptTokens: state.lastPromptTokens };
}

export function setStopping(state: LiveState, value: boolean): LiveState {
  return { ...state, stopping: value };
}

export function setReconnecting(state: LiveState, value: boolean): LiveState {
  if (state.reconnecting === value) {
    return state;
  }
  if (!value) {
    return { ...state, reconnecting: false };
  }
  return withNotice({ ...state, reconnecting: true }, {
    level: "warn",
    text: "the event stream dropped; reconnecting to the running turn",
  });
}

export function clearQuestion(state: LiveState, questionID?: string): LiveState {
  if (questionID !== undefined) {
    // Only the answered/expired question is cleared; a newer pending question
    // that reached the page during the POST stays on screen.
    if (state.question === null || state.question.question_id !== questionID) {
      return state;
    }
    return { ...state, question: null };
  }
  return { ...state, question: null };
}

/**
 * healPendingQuestion renders the active-turn snapshot's pending question when
 * the page shows none (the self-healing path); it is a no-op when the turn does
 * not match, the question is already shown or answered.
 */
export function healPendingQuestion(state: LiveState, active: unknown): LiveState {
  const snapshot = readActiveTurn(active);
  if (snapshot === null || snapshot.pending_question === null) {
    return state;
  }
  const pending = snapshot.pending_question;
  if (state.answered.some((item) => item.question.question_id === pending.question_id) || state.endedQuestion === pending.question_id) {
    return state;
  }
  if (state.question !== null && state.question.question_id === pending.question_id) {
    return state;
  }
  const turn: LiveTurn =
    state.turn ?? { id: snapshot.turn_id, sessionId: snapshot.session_id, pending: false };
  return {
    ...state,
    turn,
    question: pending,
    review: reviewed(pending, state.review),
    shownPlans: asksPlan(state.shownPlans, pending),
    reattachedPendingId: pending.question_id,
    reattachLastEventId: parseEventId(snapshot.last_event_id),
    notices: state.notices,
  };
}

/** waitsForUser says whether a question is open. The card of a running check is none. */
export function waitsForUser(state: LiveState): boolean {
  return state.question !== null && state.question.kind !== "check_running";
}

/** waitedUntil is how long the turn has waited for the user at that time. */
function waitedUntil(state: LiveState, now: number): number {
  return state.waitedMs + (waitsForUser(state) ? Math.max(0, now - state.nowMs) : 0);
}

/** tickLive advances the clock of the running turn, and the time a question waits. */
export function tickLive(state: LiveState, now: number): LiveState {
  return { ...state, waitedMs: waitedUntil(state, now), nowMs: now };
}

/**
 * recordAnswer marks one question answered: the card is replaced by the
 * answered line and the trajectory shows the question and its answer.
 */
export function recordAnswer(
  state: LiveState,
  question: Question,
  label: string,
  now = Date.now(),
  decision: Decision | null = null,
  text = "",
): LiveState {
  if (state.answered.some((item) => item.question.question_id === question.question_id)) {
    return state;
  }
  const answered: AnsweredQuestionView[] = [...state.answered, { question, label }];
  const updatedQuestionEvent = (event: TrajectoryEvent): TrajectoryEvent => {
    if (event.id !== `live-question-${question.question_id}`) {
      return event;
    }
    const start = startTimeMs(event);
    return {
      ...event,
      duration_ms: event.duration_ms ?? (start === null ? 0 : Math.max(0, now - start)),
      result: `answered: ${label}`,
    };
  };
  const withQuestion = state.trajectory.map(updatedQuestionEvent);
  const answerEvent = trajectoryEvent(
    `live-answer-${question.question_id}`,
    "ASSISTANT",
    "model",
    `answered: ${label}`,
    question.title,
    iso(now),
  );
  // Clear only the question this answer answered: the core may already have
  // emitted the next question, and that newer card must survive.
  const nextQuestion =
    state.question !== null && state.question.question_id === question.question_id
      ? null
      : state.question;
  const waitingId = state.activity.filter((item) => item.status === "waiting").map((item) => item.id);
  const activity = state.activity.map((item) =>
    waitingId.includes(item.id) ? { ...item, status: "running" as const } : item,
  );
  // The user stopped it, so the text so far is no answer when the work goes on.
  const goesOn = (question.review?.by_user === true || (question.review?.part ?? "").length > 0) && (decision === "continue" || decision === "change");
  return {
    ...state,
    ...(goesOn ? narrated(state) : {}),
    question: nextQuestion,
    waitedMs: waitedUntil(state, now),
    nowMs: now,
    ...(state.review?.question.question_id === question.question_id ? { review: { question, decision } } : {}),
    shownPlans: answeredPlan(state.shownPlans, question.question_id, planAnswer(decision), text),
    activity,
    reattachedPendingId: null,
    reattachLastEventId: null,
    answered,
    trajectory: upsertTrajectory(withQuestion, answerEvent),
  };
}

/**
 * flushNarration moves the text streamed so far into a narration line before
 * the next Work row: the model wrote it beside the tool call that follows, so
 * it is not the answer.
 */
function flushNarration(state: LiveState, tool: string): LiveState {
  const text = state.streamText.trim();
  if (text.length === 0 || !isWorkRowTool(tool)) {
    return text.length === 0 ? state : { ...state, streamText: "" };
  }
  return { ...state, ...narrated(state) };
}

/** narrated is the text streamed so far as a line between the steps. */
function narrated(state: LiveState): Pick<LiveState, "streamText" | "narration"> {
  const text = state.streamText.trim();
  const beforeRow = state.activity.filter((item) => isWorkRowTool(item.tool)).length;
  return { streamText: "", narration: text.length === 0 ? state.narration : [...state.narration, { text: text.slice(0, 400), beforeRow }] };
}

/** withoutRetry takes the line about an extra try away: the call went through, or the turn ended. */
function withoutRetry(state: LiveState): LiveState {
  return state.notices.some((notice) => notice.retry === true) ? { ...state, notices: state.notices.filter((notice) => notice.retry !== true) } : state;
}

function markWaiting(state: LiveState): LiveState {
  let target = -1;
  for (let index = state.activity.length - 1; index >= 0; index--) {
    const item = state.activity[index];
    if (item !== undefined && (item.status === "running" || item.status === "waiting")) {
      target = index;
      break;
    }
  }
  if (target < 0) {
    return state;
  }
  const activity = state.activity.map((item, index) =>
    index === target ? { ...item, status: "waiting" as const } : item,
  );
  return { ...state, activity };
}

/** reviewed keeps the question at the end of a turn past its answer; another question changes nothing. */
function reviewed(question: Question | null, before: ReviewedQuestion | null): ReviewedQuestion | null {
  return question?.kind === "keep_files" && (question.options ?? []).length === 0 ? { question, decision: null } : before;
}

/** asksPlan keeps the plan of a question past its answer. */
function asksPlan(plans: readonly ShownPlan[], question: Question): readonly ShownPlan[] {
  return withShownPlan(plans, question.question_id, question.plan);
}

function planAnswer(decision: Decision | null): PlanAnswer {
  return decision === "approve" ? "approved" : decision === "change" ? "changed" : decision === "reject" ? "stopped" : "shown";
}

function applyQuestion(before: LiveState, question: Question, now: number, frameId: number): LiveState {
  if (before.answered.some((item) => item.question.question_id === question.question_id)) {
    return before;
  }
  // The plan of an older question is a part of the turn, also when it is replayed.
  const state = question.plan === undefined ? before : { ...before, shownPlans: asksPlan(before.shownPlans, question) };
  const replaying =
    state.reattachLastEventId !== null && frameId <= state.reattachLastEventId;
  if (replaying && question.question_id !== state.reattachedPendingId) {
    // Stale ring replay of an older question: the active-turn snapshot named
    // the only question that is still pending.
    return state;
  }
  if (
    state.reattachLastEventId === null &&
    state.reattachedPendingId !== null &&
    state.reattachedPendingId !== question.question_id &&
    frameId < 0
  ) {
    return state;
  }
  const clearedReplay: LiveState = {
    ...state,
    review: reviewed(question, state.review),
    reattachedPendingId: null,
    reattachLastEventId: replaying ? null : state.reattachLastEventId,
  };
  const questionEvent = trajectoryEvent(
    `live-question-${question.question_id}`,
    "ASSISTANT",
    "model",
    `question: ${question.title.length > 0 ? question.title : humanKind(question.kind)}`,
    question.detail.length > 0 ? question.detail : null,
    iso(now),
  );
  return markWaiting({
    ...clearedReplay,
    question,
    trajectory: upsertTrajectory(clearedReplay.trajectory, questionEvent),
  });
}

function upsertActivity(items: readonly LiveActivity[], next: LiveActivity): readonly LiveActivity[] {
  const index = items.findIndex((item) => item.id === next.id);
  if (index < 0) {
    if (items.length >= ACTIVITY_LIMIT) {
      return [...items.slice(items.length - ACTIVITY_LIMIT + 1), next];
    }
    return [...items, next];
  }
  return items.map((item, position) => (position === index ? next : item));
}

function activityFromTool(data: Record<string, unknown>): LiveActivity | null {
  const id = str(data["id"]).trim();
  if (id.length === 0) {
    return null;
  }
  const tool = str(data["tool"]).trim() || "tool";
  const summary = str(data["summary"]).trim() || tool;
  const target = str(data["target"]).trim();
  const path = str(data["path"]).trim();
  const description = str(data["description"]).trim();
  const cwd = tool === "run_shell" ? argumentCwd(data["arguments"]) : "";
  return {
    id,
    tool,
    summary,
    status: "running",
    meta: null,
    durationNs: null,
    reason: null,
    inPlan: data["in_plan"] === true,
    ...(target.length > 0 ? { target } : {}),
    ...(path.length > 0 ? { path } : {}),
    ...(description.length > 0 ? { description } : {}),
    ...(cwd.length > 0 ? { cwd } : {}),
  };
}

/** argumentCwd reads a shell call's own folder from the frame's arguments. */
function argumentCwd(value: unknown): string {
  if (typeof value !== "string" || value.length === 0) {
    return "";
  }
  try {
    const parsed: unknown = JSON.parse(value);
    if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
      const cwd = str((parsed as Record<string, unknown>)["cwd"]).trim();
      return cwd === "." || cwd === "./" ? "" : cwd;
    }
  } catch {
    // Capped or malformed arguments carry no folder.
  }
  return "";
}

/**
 * liveToolTitle is the trajectory title of a live tool row, by the server's
 * rule (toolSummary): the tool and its display target, or the tool alone. The
 * frame carries no raw arguments, so a call without a target shows its name.
 */
export function liveToolTitle(tool: string, target: string): string {
  const name = tool.trim().length > 0 ? tool.trim() : "tool";
  const shown = target.trim();
  return shown.length > 0 ? `${name} ${shown}` : name;
}

/** serverTimeMs reads an RFC 3339 time sent by the server, or null. */
function serverTimeMs(value: unknown): number | null {
  const text = str(value).trim();
  if (text.length === 0) {
    return null;
  }
  const ms = Date.parse(text);
  return Number.isFinite(ms) ? ms : null;
}

/** refusedStatus maps the tool_rejected outcome (0.7.1 A15/A16). */
function refusedStatus(outcome: string): LiveActivity["status"] {
  switch (outcome) {
    case "waiting":
    case "blocked":
    case "denied":
      return outcome;
    default:
      return "rejected";
  }
}

// ---------------------------------------------------------------------------
// The reducer.
// ---------------------------------------------------------------------------

/**
 * reduceLive applies one SSE frame. It never throws and never mutates: an
 * unknown type is logged once and ignored, malformed data is dropped, and the
 * active turn is only ended by turn_ended (the stream close alone is handled
 * by App with the server's active-turn answer).
 */
export function reduceLive(state: LiveState, frame: unknown, options: ReduceOptions = {}): LiveState {
  const now = options.now;
  if (!isRecord(frame)) {
    return state;
  }
  const type = str(frame["type"]).trim();
  if (type.length === 0) {
    return state;
  }
  if (!KNOWN_FRAME_SET.has(type)) {
    if (!loggedUnknownTypes.has(type)) {
      loggedUnknownTypes.add(type);
      if (options.onUnknownType !== undefined) {
        options.onUnknownType(type);
      } else {
        logUnknownFrameType(type);
      }
    }
    return state;
  }
  const at = typeof now === "number" && Number.isFinite(now) ? now : Date.now();
  const data: Record<string, unknown> | null = isRecord(frame["data"]) ? frame["data"] : null;
  const rawId = str(frame["id"]).trim();
  const frameId = /^\d+$/.test(rawId) ? Number(rawId) : null;
  // F6c: a frame means the stream is delivering again; drop the stale
  // "reconnecting" notice instead of leaving it in the conversation.
  const base =
    state.reconnecting && type !== "stream_closed"
      ? {
          ...state,
          reconnecting: false,
          notices: state.notices.filter((notice) => !notice.text.includes("event stream dropped")),
        }
      : state;
  // v0.8: a scout's frames feed its own row and lane only.
  if (isAgentFrame(type, data)) {
    const agents = reduceAgents(base.agents, type, data, at);
    const agentLive = reduceAgentLive(base.agentLive, type, data, at);
    if (agents === base.agents && agentLive === base.agentLive && base === state) {
      return state;
    }
    return { ...base, agents, agentLive, reconnecting: false, waitedMs: waitedUntil(state, at), nowMs: at };
  }
  if (isWorkerFrame(type, data)) {
    return { ...base, reconnecting: false, waitedMs: waitedUntil(state, at), nowMs: at };
  }
  const applied = applyFrame(base, type as StreamEventType, data, at, frameId);
  if (applied === state) {
    return state;
  }
  const next = applied.trajectory === state.trajectory ? applied : { ...applied, trajectory: stampTurnStep(applied.trajectory, applied.liveStep) };
  const replayMarker =
    next.reattachLastEventId !== null && frameId !== null && frameId > next.reattachLastEventId
      ? null
      : next.reattachLastEventId;
  const waitedMs = next.waitedMs + waitedUntil(state, at) - state.waitedMs;
  return { ...next, reconnecting: false, reattachLastEventId: replayMarker, waitedMs, nowMs: at };
}

function applyFrame(
  state: LiveState,
  type: StreamEventType,
  data: Record<string, unknown> | null,
  now: number,
  frameId: number | null,
): LiveState {
  switch (type) {
    case "turn_started": {
      const session = data !== null ? str(data["session"]).trim() : "";
      const intent = data !== null ? str(data["intent"]) : "";
      const model = data !== null ? str(data["model"]) : "";
      // 0.7.1 A8: the server start time keeps the clock right after a reattach.
      const serverStart = data !== null ? serverTimeMs(data["started_at"]) : null;
      const turn: LiveTurn =
        state.turn === null
          ? { id: "pending", sessionId: session, pending: true }
          : { ...state.turn, sessionId: session.length > 0 ? session : state.turn.sessionId };
      const startEvent = trajectoryEvent(
        "live-turn-start",
        "ASSISTANT",
        "model",
        "turn started",
        [intent, model].filter((part) => part.length > 0).join(" · ") || null,
        iso(serverStart ?? now),
      );
      return {
        ...state,
        turn,
        liveStep: 0,
        activity: [],
        outcome: null,
        stopping: false,
        busyLabel: null,
        turnStartedAt: serverStart ?? now,
        // A turn that the page attached to brought its own time.
        waitedMs: state.turn === null ? 0 : state.waitedMs,
        modelState: null,
        toolOutputs: {},
        liveFileChanges: [],
        servedModel: null,
        narration: [],
        tryFirst: null,
        review: state.startsApp === true ? state.review : null,
        kept: state.startsApp === true ? state.kept : null,
        // A turn that the page attached to can have its open question already.
        shownPlans: state.shownPlans.filter((shown) => shown.id === state.question?.question_id),
        reasoning: "",
        reasoningBreak: false,
        reasoningBefore: 0,
        planProgress: [],
        planEnded: false,
        teamBoard: null,
        membersNow: {},
        trajectory: upsertTrajectory(state.trajectory, startEvent),
      };
    }
    case "team_run": {
      const board = data === null ? null : readBoard(data["board"]);
      return board === null ? state : { ...state, teamBoard: board };
    }
    case "agent_now":
      return { ...state, membersNow: withMemberNow(state.membersNow, data) };
    case "turn_flow":
      return data !== null && typeof data["try_first"] === "boolean" ? { ...state, tryFirst: data["try_first"] } : state;
    case "busy": {
      const on = data !== null && data["on"] === true;
      const label = data !== null ? str(data["label"]).trim() : "";
      // Nobody has to answer the check card: it ends with the check.
      const checked = !on && data?.["id"] === LAST_CHECK && state.question?.kind === "check_running";
      return { ...state, ...(checked ? { question: null } : {}), busyLabel: on ? label.length > 0 ? label : "working" : null };
    }
    case "plan_progress": {
      // v0.8.3: the to-do panel. Step is the 1-based index in plan.steps.
      const progress = data !== null ? readStepProgress(data, serverTimeMs(data["started_at"]) ?? now) : null;
      return progress === null ? state : { ...state, planProgress: applyStepProgress(state.planProgress, progress) };
    }
    case "reasoning_delta": {
      // v0.8.3: the Thinking block. A scout's reasoning never reaches it.
      const chunk = data !== null && str(data["agent"]).trim().length === 0 ? str(data["delta"]) : "";
      if (chunk.length === 0 || state.reasoning.length >= REASONING_LIMIT) {
        return state;
      }
      const joined = state.reasoning.length > 0 && state.reasoningBreak ? `${state.reasoning}\n\n${chunk.replace(/^\s+/, "")}` : state.reasoning + chunk;
      return {
        ...state,
        reasoning: joined.slice(0, REASONING_LIMIT),
        reasoningBreak: false,
        ...(state.reasoningBreak ? { reasoningBefore: state.reasoning.length } : {}),
      };
    }
    case "model_retry": {
      // Without a connection everybody waits, so this is said whoever noticed it.
      const offline = data !== null && data["offline"] === true ? "There is no connection to the provider. The work goes on by itself as soon as it is back. After a minute it stops." : "";
      if (offline.length > 0 && str(data?.["agent"]).trim().length > 0) {
        return withNotice(withoutRetry(state), { level: "warn", text: offline, retry: true });
      }
      // A sub-agent tries again by itself; its row stays as it is.
      const reason = data !== null && str(data["agent"]).trim().length === 0 ? str(data["reason"]).trim() : "";
      if (data === null || reason.length === 0) {
        return state;
      }
      const before = state.reasoningBreak ? state.reasoning.length : state.reasoningBefore;
      const text = offline.length > 0 ? offline : `${reason.charAt(0).toUpperCase()}${reason.slice(1)}. Trying again (${num(data["attempt"]) ?? 1} of ${num(data["of"]) ?? 1}).`;
      return withNotice(
        {
          ...withoutRetry(state),
          streamText: "",
          reasoning: state.reasoning.slice(0, before),
          reasoningBreak: before > 0,
          trajectory: state.trajectory.filter((event) => event.id !== "live-answer"),
        },
        { level: "warn", text, retry: true },
      );
    }
    case "text_delta": {
      const chunk = data !== null ? str(data["text"]) : "";
      if (chunk.length === 0) {
        return state;
      }
      state = withoutRetry(state);
      const text = state.streamText + chunk;
      const existing = state.trajectory.find((event) => event.id === "live-answer");
      const start = existing !== undefined ? startTimeMs(existing) : null;
      const answerEvent =
        existing !== undefined
          ? { ...existing, detail: text, duration_ms: start === null ? null : Math.max(0, now - start) }
          : trajectoryEvent("live-answer", "ASSISTANT", "model", "streaming answer", text, iso(now));
      return { ...state, streamText: text, answerAt: now, trajectory: upsertTrajectory(state.trajectory, answerEvent) };
    }
    case "answer_ended": {
      if (data === null) {
        return state;
      }
      const text = str(data["text"]);
      const kind = str(data["kind"]);
      const existing = state.trajectory.find((event) => event.id === "live-answer");
      const start = existing !== undefined ? startTimeMs(existing) : null;
      const answerEvent: TrajectoryEvent =
        existing !== undefined
          ? {
              ...existing,
              detail: text.length > 0 ? text : existing.detail,
              duration_ms: start === null ? existing.duration_ms ?? 0 : Math.max(0, now - start),
              result: kind === "final" ? "final answer" : kind.length > 0 ? kind : "answer ended",
            }
          : {
              ...trajectoryEvent(
                "live-answer",
                "ASSISTANT",
                "model",
                "answer",
                text.length > 0 ? text : null,
                iso(now),
              ),
              duration_ms: 0,
              result: kind === "final" ? "final answer" : kind.length > 0 ? kind : "answer ended",
            };
      return {
        ...state,
        streamText: text.length > 0 ? text : state.streamText,
        answerAt: now,
        trajectory: upsertTrajectory(state.trajectory, answerEvent),
      };
    }
    case "tool_started": {
      if (data === null) {
        return state;
      }
      const activity = activityFromTool(data);
      if (activity === null) {
        return state;
      }
      const started = { ...activity, startedAtMs: serverTimeMs(data["started_at"]) ?? now };
      const flushed = state.activity.some((item) => item.id === activity.id) ? state : flushNarration(state, activity.tool);
      const toolEvent: TrajectoryEvent = {
        ...trajectoryEvent(
          `live-tool-${activity.id}`,
          "TOOL",
          "tools",
          liveToolTitle(activity.tool, activity.target ?? ""),
          activity.summary,
          iso(started.startedAtMs),
        ),
        schema: activity.tool,
        ...(activity.description !== undefined ? { description: activity.description } : {}),
      };
      return {
        ...flushed,
        activity: upsertActivity(state.activity, started),
        trajectory: upsertTrajectory(state.trajectory, toolEvent),
        reasoningBreak: state.reasoning.length > 0,
      };
    }
    case "tool_finished": {
      if (data === null) {
        return state;
      }
      const id = str(data["id"]).trim();
      if (id.length === 0) {
        return state;
      }
      const durationNs = num(data["duration_ns"]);
      const summary = str(data["summary"]).trim();
      const meta = str(data["meta"]).trim();
      const ok = data["ok"] === true;
      const existing = state.activity.find((item) => item.id === id);
      const exitCode = num(data["exit_code"]);
      const place = readPlace(data["place"]);
      const added = num(data["added"]);
      const removed = num(data["removed"]);
      const error = str(data["error"]).trim();
      const timedOut = !ok && (/^timed out\b/i.test(meta) || /^timed out\b/i.test(error));
      // A code-running or written-file run the user (or auto-approve) refused.
      const refused = !ok && !timedOut && /^(approval refused|refused:)/i.test(error);
      const activity: LiveActivity = {
        id,
        tool: existing?.tool ?? "tool",
        summary: summary.length > 0 ? summary : existing?.summary ?? "tool",
        status: ok ? "ok" : timedOut ? "timeout" : refused ? "denied" : "error",
        meta: meta.length > 0 ? meta : null,
        durationNs,
        // A timeout reads like the stored row: the server's "timed out 1s" meta.
        reason: timedOut && /^timed out\b/i.test(meta) ? meta : !ok && error.length > 0 ? error : null,
        inPlan: existing?.inPlan ?? false,
        startedAtMs: existing?.startedAtMs ?? null,
        ...(existing?.target !== undefined ? { target: existing.target } : {}),
        ...(existing?.path !== undefined ? { path: existing.path } : {}),
        ...(exitCode !== null && !timedOut ? { exitCode: Math.trunc(exitCode) } : {}),
        // The finished row keeps what the started one said about the call.
        ...(existing?.description !== undefined ? { description: existing.description } : {}),
        ...(existing?.cwd !== undefined ? { cwd: existing.cwd } : {}),
        ...(place !== null ? { place } : {}),
        ...(added !== null && removed !== null ? { added, removed } : {}),
      };
      const existingEvent = state.trajectory.find((event) => event.id === `live-tool-${id}`);
      const start = existingEvent !== undefined ? startTimeMs(existingEvent) : null;
      const durationMs =
        durationNs !== null ? Math.max(0, durationNs / 1_000_000) : start !== null ? Math.max(0, now - start) : 0;
      const baseEvent =
        existingEvent ??
        trajectoryEvent(`live-tool-${id}`, "TOOL", "tools", activity.summary, activity.summary, iso(now));
      const toolName = str(data["name"]).trim();
      const toolEvent: TrajectoryEvent = {
        ...baseEvent,
        start: start !== null ? baseEvent.start : iso(Math.max(0, now - durationMs)),
        summary: existingEvent?.summary ?? liveToolTitle(toolName.length > 0 ? toolName : activity.tool, activity.target ?? ""),
        schema: existingEvent?.schema ?? (toolName.length > 0 ? toolName : activity.tool),
        detail: meta.length > 0 ? meta : existingEvent?.detail ?? activity.summary,
        duration_ms: durationMs,
        result: ok ? "ok" : "error",
        ...(exitCode !== null ? { exit_code: Math.trunc(exitCode) } : {}),
      };
      const result = planResult(meta);
      return {
        ...state,
        // Answered in another tab, or before this page came to the turn.
        ...(activity.tool === SHOW_PLAN_TOOL ? { shownPlans: answeredPlan(state.shownPlans, null, result.answer, result.text) } : {}),
        activity: upsertActivity(state.activity, activity),
        trajectory: upsertTrajectory(state.trajectory, toolEvent),
      };
    }
    case "tool_rejected": {
      if (data === null) {
        return state;
      }
      const id = str(data["id"]).trim();
      if (id.length === 0) {
        return state;
      }
      const tool = str(data["tool"]).trim() || "tool";
      const reason = str(data["reason"]).trim();
      const args = str(data["args"]).trim();
      const target = str(data["target"]).trim();
      const path = str(data["path"]).trim();
      const existing = state.activity.find((item) => item.id === id);
      const activity: LiveActivity = {
        id,
        tool,
        summary: args.length > 0 ? args : tool,
        status: refusedStatus(str(data["outcome"]).trim()),
        meta: null,
        durationNs: null,
        reason: reason.length > 0 ? reason : null,
        inPlan: false,
        ...(data["repeated"] === true ? { repeated: true } : {}),
        startedAtMs: existing?.startedAtMs ?? now,
        ...(target.length > 0 ? { target } : {}),
        ...(path.length > 0 ? { path } : {}),
      };
      const toolEvent: TrajectoryEvent = {
        ...trajectoryEvent(
          `live-tool-${id}`,
          "TOOL",
          "tools",
          liveToolTitle(tool, target),
          reason.length > 0 ? reason : null,
          iso(now),
        ),
        schema: tool,
        duration_ms: 0,
        result: reason.length > 0 ? `rejected: ${reason}` : "rejected",
        // v0.7.2: the same decision line as the stored refused row; the reason
        // is the one the chat row already shows.
        decision: reason.length > 0 ? `denied: ${reason}` : "denied",
      };
      const flushed = existing === undefined ? flushNarration(state, tool) : state;
      return {
        ...flushed,
        activity: upsertActivity(state.activity, activity),
        trajectory: upsertTrajectory(state.trajectory, toolEvent),
      };
    }
    case "plan_shown": {
      if (data === null) {
        return state;
      }
      const plan = readPlan(data["plan"]);
      if (plan === null) {
        return state;
      }
      const planEvent = trajectoryEvent(
        "live-plan",
        "ASSISTANT",
        "model",
        `plan: ${plan.summary.length > 0 ? plan.summary : "proposed"}`,
        plan.preview ?? plan.summary,
        iso(now),
      );
      // A new plan starts a fresh to-do list.
      return { ...state, plan, planProgress: [], planEnded: false, trajectory: upsertTrajectory(state.trajectory, planEvent) };
    }
    case "confirm_required": {
      if (data === null) {
        return state;
      }
      const question = readQuestion(data["question"]);
      return question === null ? state : applyQuestion(state, question, now, frameId === null ? -1 : frameId);
    }
    case "question": {
      const question = readQuestion(data);
      return question === null ? state : applyQuestion(state, question, now, frameId === null ? -1 : frameId);
    }
    case "question_ended": {
      // Answered in another tab, or over by itself. A snapshot taken before
      // must not bring it back.
      const ended = data === null ? "" : str(data["question_id"]);
      return ended.length === 0 ? state : { ...clearQuestion(state, ended), endedQuestion: ended };
    }
    case "diff_stat": {
      if (data === null) {
        return state;
      }
      // 0.7.1 A5: the changed files are the summary's files table (from
      // file_changed); a diff_stat is never a work row of its own.
      return state;
    }
    case "file_changed": {
      if (data === null) {
        return state;
      }
      const path = str(data["path"]).trim();
      if (path.length === 0) {
        return state;
      }
      const additions = num(data["additions"]);
      const deletions = num(data["deletions"]);
      const linesAdded = num(data["lines_added"]) ?? additions;
      const linesRemoved = num(data["lines_removed"]) ?? deletions;
      const isNew = data["is_new"] === true;
      const isDeleted = data["is_deleted"] === true;
      // 0.7.1 A5: a file change is never a work row of its own; its +N -M
      // counts attach to the write row with the same path.
      // v0.8 R6: the live Changes view appends the file with its diff at once.
      const liveChange: LiveFileChange = {
        path,
        isNew,
        isDeleted,
        linesAdded: linesAdded === null ? 0 : Math.max(0, Math.trunc(linesAdded)),
        linesRemoved: linesRemoved === null ? 0 : Math.max(0, Math.trunc(linesRemoved)),
        diff: str(data["diff"]),
        truncated: data["truncated"] === true,
        originalBytes: num(data["original_bytes"]),
        ...((num(data["file_count"]) ?? 0) > 0 ? { fileCount: num(data["file_count"]) ?? 0 } : {}),
      };
      const changes: LiveFileChange[] = [];
      let replaced = false;
      for (const change of state.liveFileChanges) {
        if (change.path === path) {
          changes.push(liveChange);
          replaced = true;
        } else {
          changes.push(change);
        }
      }
      if (!replaced) {
        changes.push(liveChange);
      }
      return {
        ...state,
        liveFileChanges: changes.slice(Math.max(0, changes.length - FILE_CHANGE_LIMIT)),
      };
    }
    case "model_status": {
      if (data === null) {
        return state;
      }
      const modelState = readModelState(data);
      return modelState === null ? state : { ...state, modelState };
    }
    case "model_call": {
      if (data === null) {
        return state;
      }
      state = withoutRetry(state);
      const model = str(data["model"]).trim() || "model";
      const startedAt = str(data["started_at"]).trim();
      const duration = num(data["duration_ms"]);
      const firstToken = num(data["first_token_ms"]);
      const generation = num(data["generation_ms"]);
      const promptTokens = num(data["prompt_tokens"]);
      const completionTokens = num(data["completion_tokens"]);
      const reasoningTokens = num(data["reasoning_tokens"]);
      const cachedTokens = num(data["cached_tokens"]);
      const contextWindow = num(data["context_window"]);
      const reasoning = str(data["reasoning"]);
      const rawCalls = data["tool_calls"];
      const toolCalls: TrajectoryToolCall[] = [];
      if (Array.isArray(rawCalls)) {
        for (const raw of rawCalls) {
          if (!isRecord(raw)) {
            continue;
          }
          const callId = str(raw["id"]).trim();
          const name = str(raw["name"]).trim();
          if (callId.length === 0 && name.length === 0) {
            continue;
          }
          toolCalls.push({ id: callId, name: name.length > 0 ? name : "tool", arguments: str(raw["arguments"]) });
        }
      }
      const rateLimits = readTrajectoryRateLimits(data["rate_limits"]);
      const existing = state.trajectory.filter((event) => event.id.startsWith("live-model-call-")).length;
      const eventId = `live-model-call-${existing + 1}`;
      const started = startedAt.length > 0 ? startedAt : iso(now);
      const step = state.liveStep + 1;
      // Same rule as the server: completion tokens over generation seconds.
      const throughput =
        generation !== null && generation > 0 && completionTokens !== null && completionTokens > 0
          ? completionTokens / (generation / 1000)
          : null;
      const callEvent: TrajectoryEvent = {
        ...trajectoryEvent(eventId, "ASSISTANT", "model", `${model} call`, "", started),
        start: started,
        duration_ms: duration,
        tokens: { prompt: promptTokens, completion: completionTokens, reasoning: reasoningTokens, ...(cachedTokens !== null ? { cached: cachedTokens } : {}) },
        timing: {
          started_at: started,
          duration_ms: duration,
          first_token_ms: firstToken,
          generation_ms: generation,
          throughput_tps: throughput,
          ...(rateLimits.length > 0 ? { rate_limit_wait_ms: rateLimitTotalMs(rateLimits) } : {}),
        },
        turn: 1,
        step,
        reasoning: reasoning.length > 0 ? reasoning : null,
        tool_calls: toolCalls.length > 0 ? toolCalls : null,
        ...(rateLimits.length > 0 ? { rate_limits: rateLimits } : {}),
      };
      const served = str(data["model"]).trim();
      return {
        ...state,
        liveStep: step,
        trajectory: upsertTrajectory(state.trajectory, callEvent),
        servedModel: served.length > 0 ? served : state.servedModel,
        ...(contextWindow !== null && contextWindow > 0 ? { contextWindow } : {}),
        ...(promptTokens !== null && promptTokens > 0 ? { lastPromptTokens: promptTokens } : {}),
      };
    }
    case "tool_output": {
      if (data === null) {
        return state;
      }
      const id = str(data["id"]).trim();
      if (id.length === 0) {
        return state;
      }
      const delta = str(data["delta"]);
      const flagged = data["truncated"] === true;
      const previous = state.toolOutputs[id] ?? { text: "", truncated: false };
      if (previous.truncated) {
        return state;
      }
      let text = previous.text + delta;
      let truncated = flagged;
      if (text.length > TOOL_OUTPUT_LIMIT) {
        text = text.slice(0, TOOL_OUTPUT_LIMIT);
        truncated = true;
      }
      const next: LiveToolOutput = { text, truncated };
      return { ...state, toolOutputs: { ...state.toolOutputs, [id]: next } };
    }
    case "stats_ready": {
      if (data === null) {
        return state;
      }
      const stats = readStats(data["stats"]);
      if (stats === null) {
        return state;
      }
      // 0.7.1 A22: the serving model id, unless a model_call already named it.
      const serving = isRecord(data["stats"]) && isRecord(data["stats"]["serving"]) ? data["stats"]["serving"] : null;
      const servedId = serving !== null ? str(serving["id"]).trim() || str(serving["name"]).trim() : "";
      return { ...state, stats, servedModel: state.servedModel ?? (servedId.length > 0 ? servedId : null) };
    }
    case "notice": {
      const notice = readNotice(data);
      if (notice === null) {
        return state;
      }
      // What was kept is a row of its own with its buttons, so no line repeats it.
      return notice.kept !== undefined ? { ...state, kept: notice.kept } : withNotice(state, notice);
    }
    case "turn_ended": {
      state = withoutRetry(state);
      const end = readTurnEnd(data);
      const outcome: TurnOutcome = {
        status: end.status,
        exitCode: end.exitCode,
        ...(end.reason.length > 0 ? { reason: end.reason } : {}),
        ...(end.durationMs !== null ? { durationMs: end.durationMs } : {}),
        ...(end.promptTokens !== null ? { promptTokens: end.promptTokens } : {}),
        ...(end.completionTokens !== null ? { completionTokens: end.completionTokens } : {}),
        ...(end.start !== null ? { start: end.start } : {}),
        ...(end.useModel !== null ? { useModel: end.useModel } : {}),
        ...(end.goOn ? { goOn: true } : {}),
      };
      const activity = state.activity.map((item) =>
        item.status === "running"
          ? { ...item, status: "error" as const, reason: item.reason ?? "the turn ended" }
          : item,
      );
      // Without its connection the last answer is a half one, and that is none.
      const shown = end.goOn ? state.trajectory.filter((event) => event.id !== "live-answer") : state.trajectory;
      const finishedTrajectory = finishRunning(shown, now, "interrupted");
      const startEvent = finishedTrajectory.find((event) => event.id === "live-turn-start");
      const start = startEvent !== undefined ? startTimeMs(startEvent) : null;
      const endEvent: TrajectoryEvent = {
        ...trajectoryEvent(
          "live-turn-end",
          "ASSISTANT",
          "model",
          `turn ${end.status}`,
          end.reason.length > 0 ? end.reason : null,
          iso(now),
        ),
        duration_ms: end.durationMs ?? (start === null ? 0 : Math.max(0, now - start - waitedUntil(state, now))),
        result: end.reason.length > 0 ? `${end.status}: ${end.reason}` : end.status,
      };
      // The turn itself says how it ended, so there is no notice for it.
      return {
        ...state,
        ...(end.goOn ? { streamText: "" } : {}),
        turn: null,
        stopping: false,
        reconnecting: false,
        busyLabel: null,
        question: null,
        modelState: null,
        // 0.7.1 A3: the finished turn's rows keep their command output until
        // the next turn starts, like the stored rows that replace them.
        reattachedPendingId: null,
        reattachLastEventId: null,
        outcome,
        planEnded: true,
        fallbackSummary:
          data !== null && data["generated"] === true && str(data["fallback_summary"]).trim().length > 0
            ? str(data["fallback_summary"]).trim().slice(0, 8000)
            : state.fallbackSummary,
        activity,
        trajectory: upsertTrajectory(finishedTrajectory, endEvent),
      };
    }
    case "context_reset": {
      // The end of the open question may be among the lost frames. One that
      // still waits comes back with the next snapshot.
      const reason = data !== null ? str(data["reason"]).trim() : "";
      return withNotice({ ...state, question: null }, {
        level: "warn",
        text: reason.length > 0 ? reason : "the event stream restarted; resynchronising the session",
      });
    }
    case "stream_closed": {
      // The stream ending is not the turn ending: App asks the active-turn
      // endpoint and only that answer may settle the turn.
      return { ...state, busyLabel: null };
    }
    default:
      return state;
  }
}

/**
 * replayFrames is the convenience entry point for recorded fixtures: apply the
 * frames in order from an empty (or given) live state.
 */
export function replayFrames(
  frames: readonly unknown[],
  options: ReduceOptions & { readonly initial?: LiveState } = {},
): LiveState {
  const now = options.now;
  let state = options.initial ?? createLiveState(now);
  for (const frame of frames) {
    state = reduceLive(state, frame, options);
  }
  return state;
}

/** The most agent views one turn keeps (oldest dropped), like the agent rows. */
const AGENT_LIVE_LIMIT = 50;

/** agentEndStatus maps agent_ended's status to the turn status its view shows. */
function agentEndStatus(status: string): { readonly status: string; readonly exitCode: number } {
  switch (status) {
    case "done":
      return { status: "finished", exitCode: 0 };
    case "partial":
      return { status: "done_with_warnings", exitCode: 7 };
    case "stopped":
      return { status: "aborted", exitCode: 3 };
    default:
      return { status: "failed", exitCode: 1 };
  }
}

function startAgentLive(startedAt: unknown, now: number): LiveState {
  return reduceLive(beginTurn("", now), { type: "turn_started", data: { started_at: startedAt } }, { now });
}

/**
 * reduceAgentLive feeds one agent frame to that agent's own live state
 * (v0.9.0): agent_started opens it as a turn, agent_ended closes it, and every
 * other frame is applied without its agent id, so the agent's model calls,
 * tool rows, command output and reasoning build the same view a turn does.
 */
export function reduceAgentLive(
  map: Readonly<Record<string, LiveState>>,
  type: string,
  data: Record<string, unknown> | null,
  now: number,
): Readonly<Record<string, LiveState>> {
  const id = frameAgent(data);
  if (id === "" || data === null) {
    return map;
  }
  const current = map[id];
  let next: LiveState;
  if (type === "agent_started") {
    next = startAgentLive(data["started_at"], now);
  } else if (type === "agent_ended") {
    if (current === undefined) {
      return map;
    }
    const end = agentEndStatus(str(data["status"]).trim());
    const reason = str(data["error"]).trim();
    const duration = num(data["duration_ms"]);
    next = reduceLive(
      current,
      {
        type: "turn_ended",
        data: { status: end.status, exit_code: end.exitCode, ...(reason.length > 0 ? { reason } : {}), ...(duration !== null ? { duration_ms: duration } : {}) },
      },
      { now },
    );
  } else {
    const { agent: _agent, ...rest } = data;
    next = reduceLive(current ?? startAgentLive(null, now), { type, data: rest }, { now });
  }
  if (next === current) {
    return map;
  }
  const out: Record<string, LiveState> = { ...map, [id]: next };
  const keys = Object.keys(out);
  if (keys.length > AGENT_LIVE_LIMIT) {
    for (const key of keys.slice(0, keys.length - AGENT_LIVE_LIMIT)) {
      delete out[key];
    }
  }
  return out;
}

/**
 * liveAgentTrajectory is the agents' live model and tool events (v0.9.0),
 * each tagged with its agent and given an id unique across agents, for the
 * Trajectory page's agent filter.
 */
export function liveAgentTrajectory(state: LiveState): readonly TrajectoryEvent[] {
  const out: TrajectoryEvent[] = [];
  for (const [agent, sub] of Object.entries(state.agentLive)) {
    for (const event of sub.trajectory) {
      if (event.id === "live-turn-start" || event.id === "live-turn-end") {
        continue;
      }
      out.push({ ...event, id: `${agent}:${event.id}`, agent });
    }
  }
  return out;
}
