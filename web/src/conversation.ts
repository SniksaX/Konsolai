// 0.7.1 A2/A3/A4/A8/A20-A22: the conversation as a list of turns. Pure.
//
// A turn starts at each stored user message and owns the messages, actions and
// file changes recorded after it and before the next one (seq ranges), plus
// the server's per-turn stats keyed by the user message seq. The running (or
// just finished, not yet stored) turn comes from the live state and is always
// the last one, so a new message never lands above older work. Live and stored
// turns go through the same row builder (answerView), so a row reads the same
// while the turn runs and after a reload.

import {
  CLARIFY_TOOL,
  answerFooterFacts,
  buildAnswerView,
  narrationEntriesFromMessages,
} from "./answerView.ts";
import { clarifyAnswerFromOutput } from "./clarify.ts";
import { storedFlow } from "./turnEnd.ts";
import type { AnswerFooterFacts, FileChangeLike, LiveActivityLike, NarrationEntry, TurnAnswerView } from "./answerView.ts";
import { TOOL_OUTPUT_LIMIT } from "./live.ts";
import type { LiveState } from "./live.ts";
import type { AgentStep, AgentTranscriptMessage, LiveAgent } from "./agents.ts";
import type { FileChange, Message, SessionAction, SessionDetail, TurnFlow, TurnOutcome, TurnStatsDetail } from "./types.ts";
import { previewText } from "./markdown.ts";
import { isSuppressedFinishReplyText } from "./turnSummary.ts";
import { mergeSummaryFiles, summaryCommands } from "./workSummary.ts";
import type { SummaryCommand, SummaryFile } from "./workSummary.ts";

export interface ConversationInput {
  readonly session: SessionDetail | null;
  readonly live?: LiveState | undefined;
  /** The selected session owns the running turn. */
  readonly turnActive: boolean;
  /** Wall clock for the running header (ticks once a second). */
  readonly now: number;
}

/** StoredClarify is the answered clarifying question of a stored turn (v0.8.3). */
export interface StoredClarify {
  readonly question: string;
  readonly answer: string;
}

/** StoredPlan is the plan line of a stored turn (from its propose_plan row). */
export interface StoredPlan {
  readonly summary: string;
  readonly decision: "approved" | "rejected" | "proposed";
}

export interface TurnView {
  readonly key: string;
  /** Seq of the turn's user message; null for the head of a paged session. */
  readonly userSeq: number | null;
  readonly userText: string;
  /** Built from the live state (running, or finished and not yet stored). */
  readonly live: boolean;
  readonly running: boolean;
  readonly work: TurnAnswerView;
  /** Server-rendered answer HTML (stored turns), else null. */
  readonly answerHtml: string | null;
  readonly answerText: string;
  /** The answer is a summary generated from the recorded actions. */
  readonly answerGenerated: boolean;
  readonly streaming: boolean;
  readonly failureReason: string | null;
  /** The turn stopped after its last check passed ("done with warnings"). */
  readonly warningReason?: string | null;
  readonly files: readonly SummaryFile[];
  readonly commands: readonly SummaryCommand[];
  /** The footer under the answer; null while running and without an answer. */
  readonly footer: AnswerFooterFacts | null;
  readonly plan: StoredPlan | null;
  /** v0.8.3: the answered clarifying question, for its line after a reload. */
  readonly clarify: StoredClarify | null;
  /** Muted notes of the turn (an internal reminder sent to the agent). */
  readonly notes: readonly string[];
  /** The last turn of the conversation (Regenerate lives there). */
  readonly last: boolean;
  /** It works, or worked, in a sealed copy and asks at the end; null: not known. */
  readonly tryFirst?: boolean | null;
  /** The stored end of the turn. */
  readonly flow?: TurnFlow;
}

interface StoredTurn {
  readonly userSeq: number | null;
  readonly userText: string;
  readonly messages: readonly Message[];
  readonly actions: readonly SessionAction[];
  readonly changes: readonly FileChange[];
  readonly stats: TurnStatsDetail | null;
  readonly notes: readonly string[];
}

/** How the stored line about the changes of a turn that worked first begins. */
const OUTCOME_PREFIX = "Changes of this turn: ";

/** isOutcome recognises a line that says what became of a turn's changes. */
function isOutcome(message: Message): boolean {
  return message.role === "system" && text(message.content).startsWith(OUTCOME_PREFIX);
}

/** An internal reminder is never the user's words: it is one muted note. */
function reminderNote(message: Message): string {
  if (isOutcome(message)) {
    return text(message.content);
  }
  return text(message.content).includes("propose_plan")
    ? "the agent was reminded to propose a plan"
    : "an internal reminder was sent to the agent";
}

function notesIn(reminders: readonly Message[], from: number | null, to: number | null): readonly string[] {
  const own = reminders.filter((message) => inRange(seqOf(message), from, to));
  // Only the last outcome counts. "proposed" is over once the user answered,
  // and the agent is told so in a later line.
  let outcome = own.filter(isOutcome).at(-1);
  if (outcome !== undefined && outcome !== own.at(-1) && text(outcome.content).startsWith(`${OUTCOME_PREFIX}proposed`)) {
    outcome = undefined;
  }
  return own.filter((message) => !isOutcome(message) || message === outcome).map(reminderNote);
}

function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function list<T>(value: readonly T[] | null | undefined): readonly T[] {
  return Array.isArray(value) ? value : [];
}

function seqOf(value: { readonly seq?: unknown }): number | null {
  return typeof value.seq === "number" && Number.isFinite(value.seq) ? value.seq : null;
}

function inRange(seq: number | null, from: number | null, to: number | null): boolean {
  if (seq === null) {
    return false;
  }
  return (from === null || seq > from) && (to === null || seq < to);
}

/** splitStoredTurns cuts the stored page into turns at each user message. */
function splitStoredTurns(session: SessionDetail): readonly StoredTurn[] {
  const all = list(session.messages).filter((message) => message !== null && typeof message === "object");
  const messages = all.filter((message) => message.role !== "system");
  const reminders = all.filter((message) => message.role === "system");
  const actions = list(session.actions).filter((action) => action !== null && typeof action === "object");
  const changes = list(session.file_changes).filter((change) => change !== null && typeof change === "object");
  const stats = list(session.turns).filter((entry) => entry !== null && typeof entry === "object");
  const userIndexes: number[] = [];
  messages.forEach((message, index) => {
    if (message.role === "user") {
      userIndexes.push(index);
    }
  });
  const turns: StoredTurn[] = [];
  const firstUserSeq = userIndexes.length > 0 ? seqOf(messages[userIndexes[0] as number] as Message) : null;
  // A paged session can start inside a turn: its rows form a head turn.
  if (messages.length > 0 && (userIndexes.length === 0 || (userIndexes[0] as number) > 0)) {
    const head = messages.slice(0, userIndexes.length > 0 ? userIndexes[0] : messages.length);
    turns.push({
      userSeq: null,
      userText: "",
      messages: head,
      actions: actions.filter((action) => inRange(seqOf(action), null, firstUserSeq)),
      changes: changes.filter((change) => inRange(seqOf(change), null, firstUserSeq)),
      stats: null,
      notes: notesIn(reminders, null, firstUserSeq),
    });
  }
  userIndexes.forEach((index, position) => {
    const user = messages[index] as Message;
    const from = seqOf(user);
    const nextIndex = userIndexes[position + 1];
    const to = nextIndex !== undefined ? seqOf(messages[nextIndex] as Message) : null;
    const last = position === userIndexes.length - 1;
    const turnStats =
      stats.find((entry) => entry.user_seq === from) ??
      (last && session.turn_stats !== null && session.turn_stats !== undefined && session.turn_stats.user_seq === undefined
        ? session.turn_stats
        : null);
    // Old servers send file changes without seq: they belong to the last turn.
    const ownChanges = changes.filter((change) => (seqOf(change) === null ? last : inRange(seqOf(change), from, to)));
    turns.push({
      userSeq: from,
      userText: text(user.content),
      messages: messages.slice(index + 1, nextIndex ?? messages.length),
      actions: actions.filter((action) => inRange(seqOf(action), from, to)),
      changes: ownChanges,
      stats: turnStats,
      notes: notesIn(reminders, from, to),
    });
  });
  return turns;
}

/** finalAnswer is the turn's last assistant message with text and no tool call. */
function finalAnswer(messages: readonly Message[]): Message | null {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message === undefined || message.role !== "assistant") {
      continue;
    }
    if (Array.isArray(message.tool_calls) && message.tool_calls.length > 0) {
      return null;
    }
    const body = text(message.content).trim();
    if (body.length === 0 && text(message.html).trim().length === 0) {
      continue;
    }
    if (isSuppressedFinishReplyText(body)) {
      return null;
    }
    return message;
  }
  return null;
}

function storedChangeLike(change: FileChange): FileChangeLike {
  return {
    path: text(change.path),
    ...(typeof change.added === "number" ? { added: change.added } : {}),
    ...(typeof change.removed === "number" ? { removed: change.removed } : {}),
    isNew: change.is_new === true || change.existed === false,
    isDeleted: change.is_deleted === true,
    ...(typeof change.file_count === "number" ? { fileCount: change.file_count } : {}),
    ...(typeof change.diff === "string" && change.diff.length > 0 ? { diff: change.diff } : {}),
    ...(change.diff_truncated === true ? { diffTruncated: true } : {}),
  };
}

function storedClarify(actions: readonly SessionAction[]): StoredClarify | null {
  const call = actions.find((action) => text(action.tool).trim() === CLARIFY_TOOL && action.is_error !== true);
  if (call === undefined) {
    return null;
  }
  return { question: text(call.target).trim(), answer: clarifyAnswerFromOutput(call.output) };
}

function storedPlan(actions: readonly SessionAction[]): StoredPlan | null {
  const plan = [...actions].reverse().find((action) => text(action.tool).trim() === "propose_plan");
  if (plan === undefined) {
    return null;
  }
  const decision = plan.decision === "approved" ? "approved" : plan.decision === "rejected" ? "rejected" : "proposed";
  return { summary: text(plan.target).trim(), decision };
}

function timeMs(value: unknown): number | null {
  const ms = typeof value === "string" && value.length > 0 ? Date.parse(value) : Number.NaN;
  return Number.isFinite(ms) ? ms : null;
}

function sanitize(reason: unknown): string {
  return text(reason).replace(/[\u0000-\u001f]+/g, " ").trim().slice(0, 400);
}

function numberOrNull(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

function storedTurnView(session: SessionDetail, turn: StoredTurn, index: number, last: boolean): TurnView {
  const answer = finalAnswer(turn.messages);
  const answerHtml = answer !== null && text(answer.html).length > 0 ? text(answer.html) : null;
  let answerText = answer !== null ? text(answer.content) : "";
  let answerGenerated = false;
  if (answer === null && last) {
    const fallback = text(session.answer_fallback?.text).trim();
    if (fallback.length > 0) {
      answerText = fallback;
      answerGenerated = true;
    }
  }
  const flow = storedFlow(turn.stats);
  // The answer of a failed turn can sound done. Its own record must say so: the
  // session can have failed in a later turn that is not on the page.
  const unfinished = answer === null || flow?.outcome === "not finished";
  const failureReason = last && unfinished && session.status === "failed" ? sanitize(session.last_reason) || null : null;
  // A finished session keeps a reason only when the turn ended done with
  // warnings (stopped after its last check passed).
  const warningReason = last && session.status === "finished" ? sanitize(session.last_reason) || null : null;
  const durationMs = numberOrNull(turn.stats?.duration_ms);
  const outcome: Pick<TurnOutcome, "status" | "exitCode" | "reason"> =
    failureReason !== null
      ? { status: "failed", exitCode: 1, reason: failureReason }
      : warningReason !== null
        ? { status: "done_with_warnings", exitCode: 7, reason: warningReason }
        : { status: "finished", exitCode: 0 };
  // The answer of the model can sound done although nothing was kept.
  const dropped = turn.notes.some((note) => note.startsWith(`${OUTCOME_PREFIX}dropped`));
  const messagesForNarration = turn.messages.map((message) => ({
    seq: message.seq,
    role: message.role,
    content: message.content,
    html: message.html,
    toolCalls: message.tool_calls,
  }));
  const fileChanges = turn.changes.map(storedChangeLike);
  const built = buildAnswerView({
    sessionId: text(session.id),
    actions: turn.actions,
    turnActive: false,
    outcome,
    turnSummary: null,
    model: "",
    finishedAt: null,
    narration: narrationEntriesFromMessages(messagesForNarration, turn.actions),
    fileChanges,
    durationMs,
    rateLimits: Array.isArray(turn.stats?.rate_limits) ? turn.stats.rate_limits : [],
  });
  const work = dropped && built.header.chip === "ok" ? { ...built, header: { ...built.header, chip: "cancelled" as const } } : built;
  const started = timeMs(turn.stats?.started_at);
  const finishedAt = started !== null && durationMs !== null ? started + durationMs : last ? timeMs(session.updated_at) : null;
  const hasAnswer = answerText.trim().length > 0 || answerHtml !== null;
  return {
    key: turn.userSeq !== null ? `turn-${turn.userSeq}` : `turn-head-${index}`,
    userSeq: turn.userSeq,
    userText: turn.userText,
    live: false,
    running: false,
    work,
    answerHtml,
    answerText,
    answerGenerated,
    streaming: false,
    failureReason,
    warningReason,
    files: mergeSummaryFiles(fileChanges.map((change) => ({ ...change }))),
    commands: summaryCommands(work.rows),
    footer: hasAnswer
      ? answerFooterFacts({
          model: text(turn.stats?.model),
          stats: {
            ...(numberOrNull(turn.stats?.prompt_tokens) !== null ? { prompt_tokens: turn.stats?.prompt_tokens as number } : {}),
            ...(numberOrNull(turn.stats?.completion_tokens) !== null ? { completion_tokens: turn.stats?.completion_tokens as number } : {}),
          },
          durationMs,
          finishedAt,
          answerMarkdown: answerText,
        })
      : null,
    plan: storedPlan(turn.actions),
    clarify: storedClarify(turn.actions),
    notes: turn.notes,
    last,
    ...(flow !== undefined ? { tryFirst: flow.flow === "try_first", flow } : {}),
  };
}

/** liveWorkView is the Work card view of one live state (the lead's turn, or an agent's own run). */
function liveWorkView(
  live: LiveState,
  running: boolean,
  outcome: LiveState["outcome"],
  fileChanges: FileChangeLike[],
  durationMs: number | null,
  sessionId: string,
): TurnAnswerView {
  return buildAnswerView({
    sessionId,
    liveActivity: live.activity.map((item) => ({
      id: item.id,
      tool: item.tool,
      summary: item.summary,
      status: item.status,
      durationNs: item.durationNs,
      reason: item.reason,
      ...(item.target !== undefined ? { target: item.target } : {}),
      ...(item.path !== undefined ? { path: item.path } : {}),
      ...(item.exitCode !== undefined ? { exitCode: item.exitCode } : {}),
      ...(live.toolOutputs[item.id] !== undefined ? { output: live.toolOutputs[item.id]?.text ?? "" } : {}),
      ...(item.description !== undefined ? { description: item.description } : {}),
      ...(item.cwd !== undefined ? { cwd: item.cwd } : {}),
      ...(item.place !== undefined ? { place: item.place } : {}),
      ...(typeof item.startedAtMs === "number" ? { startedAtMs: item.startedAtMs } : {}),
    })),
    turnActive: running,
    outcome: outcome !== null ? { status: outcome.status, exitCode: outcome.exitCode, ...(outcome.reason !== undefined ? { reason: outcome.reason } : {}) } : null,
    turnSummary: null,
    model: "",
    finishedAt: null,
    fileChanges,
    durationMs,
    narration: live.narration ?? [],
    currentAction: text(live.busyLabel),
    busyLabel: live.busyLabel,
    rateLimits: live.trajectory.flatMap((event) => event.rate_limits ?? []),
    reasoning: live.reasoning,
  });
}

/**
 * agentAnswerView is one agent's own Work view (v0.9.0): its tool rows,
 * command blocks, Thinking and errors from the agent's live state only.
 */
export function agentAnswerView(live: LiveState, now: number): TurnAnswerView {
  const running = live.turn !== null;
  const outcome = running ? null : live.outcome;
  const started = live.turnStartedAt;
  const durationMs = running
    ? started !== null
      ? Math.max(0, Math.max(now, live.nowMs) - started)
      : null
    : typeof outcome?.durationMs === "number"
      ? outcome.durationMs
      : started !== null
        ? Math.max(0, live.nowMs - started)
        : null;
  return liveWorkView(live, running, outcome, [], durationMs, "");
}

function liveTurnView(live: LiveState, base: StoredTurn | null, turnActive: boolean, now: number, last: boolean, sessionId: string): TurnView {
  const running = turnActive || live.turn !== null;
  const outcome = running ? null : live.outcome;
  const started = live.turnStartedAt;
  const durationMs = running
    ? started !== null
      ? Math.max(0, Math.max(now, live.nowMs) - started)
      : null
    : typeof outcome?.durationMs === "number"
      ? outcome.durationMs
      : started !== null
        ? Math.max(0, live.nowMs - started)
        : null;
  const fileChanges: FileChangeLike[] = live.liveFileChanges.map((change) => ({
    path: change.path,
    added: change.linesAdded,
    removed: change.linesRemoved,
    isNew: change.isNew,
    isDeleted: change.isDeleted,
    ...(change.fileCount !== undefined ? { fileCount: change.fileCount } : {}),
    ...(change.diff.length > 0 ? { diff: change.diff } : {}),
    ...(change.truncated ? { diffTruncated: true } : {}),
  }));
  const work = liveWorkView(live, running, outcome, fileChanges, durationMs, sessionId);
  const streamText = text(live.streamText);
  const fallback = text(live.fallbackSummary).trim();
  const answerText = streamText.length > 0 ? streamText : !running ? fallback : "";
  const failed = outcome !== null && (outcome.status === "failed" || outcome.status === "refused");
  const failureReason = failed ? sanitize(outcome?.reason) || `the turn ended with exit ${outcome?.exitCode ?? 1}` : null;
  const warningReason = outcome !== null && outcome.status === "done_with_warnings" ? sanitize(outcome.reason) || null : null;
  const servedModel = text(live.servedModel).trim() || text(live.stats?.serving?.id).trim() || text(live.stats?.serving?.name).trim();
  const promptTokens = typeof outcome?.promptTokens === "number" ? outcome.promptTokens : numberOrNull(live.stats?.prompt_tokens);
  const completionTokens = typeof outcome?.completionTokens === "number" ? outcome.completionTokens : numberOrNull(live.stats?.completion_tokens);
  return {
    key: base?.userSeq !== null && base?.userSeq !== undefined ? `turn-${base.userSeq}` : "turn-live",
    userSeq: base?.userSeq ?? null,
    userText: live.optimisticUser ?? base?.userText ?? "",
    live: true,
    running,
    work,
    answerHtml: null,
    answerText,
    answerGenerated: streamText.length === 0 && answerText.length > 0,
    streaming: running && streamText.length > 0,
    failureReason,
    warningReason,
    files: mergeSummaryFiles(fileChanges.map((change) => ({ ...change }))),
    commands: summaryCommands(work.rows),
    footer:
      !running && answerText.trim().length > 0
        ? answerFooterFacts({
            model: servedModel,
            stats: {
              ...(promptTokens !== null ? { prompt_tokens: promptTokens } : {}),
              ...(completionTokens !== null ? { completion_tokens: completionTokens } : {}),
            },
            durationMs,
            finishedAt: live.nowMs,
            answerMarkdown: answerText,
          })
        : null,
    plan: null,
    clarify: null,
    notes: [],
    last,
    tryFirst: live.tryFirst,
  };
}

/** liveTurnPending is true while the live state holds a turn the stored page lacks. */
function liveTurnPending(live: LiveState | undefined, turnActive: boolean): live is LiveState {
  if (live === undefined) {
    return false;
  }
  return turnActive || live.turn !== null || live.outcome !== null || live.optimisticUser !== null;
}

/**
 * runningFrom is the index of the first stored turn that belongs to the running
 * one, or -1. A turn that worked first stores its answer before the last
 * question, and a change the user typed there is one more user message.
 */
function runningFrom(stored: readonly StoredTurn[], session: SessionDetail, live: LiveState): number {
  const active = session.active_turn;
  if (active === null || active === undefined || typeof active.user_seq !== "number" || active.turn_id !== live.turn?.id) {
    return -1;
  }
  const first = active.user_seq;
  // The user message can be older than the loaded page. The page then begins
  // inside the running turn.
  const head = stored[0];
  if (head !== undefined && head.userSeq === null && (seqOf(head.messages[0] ?? {}) ?? 0) > first) {
    return 0;
  }
  return stored.findIndex((turn) => turn.userSeq !== null && turn.userSeq >= first);
}

/**
 * buildConversation returns the turns in chronological order. The live turn
 * replaces the last stored turn when that stored turn is the same turn (a
 * reattach after a reload, or a page refreshed while the turn ran); otherwise
 * it is appended after every stored turn.
 */
export function buildConversation(input: ConversationInput): readonly TurnView[] {
  const session = input.session;
  if (session === null) {
    return [];
  }
  const stored = splitStoredTurns(session);
  const live = input.live;
  if (!liveTurnPending(live, input.turnActive)) {
    return stored.map((turn, index) => storedTurnView(session, turn, index, index === stored.length - 1));
  }
  const lastStored = stored.length > 0 ? (stored[stored.length - 1] as StoredTurn) : null;
  const running = input.turnActive || live.turn !== null;
  // A finished turn whose stored rows already reached the page: the stored
  // turn renders, with the live outcome's failure reason when it failed.
  if (
    !running &&
    live.optimisticUser === null &&
    lastStored !== null &&
    (finalAnswer(lastStored.messages) !== null || lastStored.actions.length > 0)
  ) {
    const views = stored.map((turn, index) => storedTurnView(session, turn, index, index === stored.length - 1));
    const outcome = live.outcome;
    const failed = outcome !== null && (outcome.status === "failed" || outcome.status === "refused");
    const lastView = views[views.length - 1] as TurnView;
    if (failed && lastView.failureReason === null) {
      views[views.length - 1] = {
        ...lastView,
        failureReason: sanitize(outcome?.reason) || `the turn ended with exit ${outcome?.exitCode ?? 1}`,
        work: { ...lastView.work, header: { ...lastView.work.header, chip: "failed" } },
      };
    }
    const warningReason = outcome !== null && outcome.status === "done_with_warnings" ? sanitize(outcome.reason) || null : null;
    if (warningReason !== null && !failed && (lastView.warningReason ?? null) === null) {
      views[views.length - 1] = {
        ...lastView,
        warningReason,
        work: { ...lastView.work, header: { ...lastView.work.header, chip: "warnings" } },
      };
    }
    return views;
  }
  const isPrompt = (turn: StoredTurn): boolean => live.optimisticUser === null || live.optimisticUser.trim() === turn.userText.trim();
  let own = running ? runningFrom(stored, session, live) : -1;
  if (own < 0 && lastStored !== null && lastStored.userSeq !== null && finalAnswer(lastStored.messages) === null && isPrompt(lastStored)) {
    own = stored.length - 1;
  }
  const before = own >= 0 ? stored.slice(0, own) : stored;
  const views = before.map((turn, index) => storedTurnView(session, turn, index, false));
  views.push(liveTurnView(live, own >= 0 ? (stored[own] as StoredTurn) : null, input.turnActive, input.now, true, text(session.id)));
  return views;
}

// ---- WEB-33 agents-3b B: the stored agent Work rows -------------------------
//
// A finished (or old-turn) scout has no live state, but its stored transcript
// still has the tool calls and tool results. These helpers rebuild the SAME
// v0.8.3 Work rows the lead's finished turns build: the stored calls become
// LiveActivityLike items and go through buildAnswerView, so kinds, verbs,
// targets, descriptions, command blocks, grouped reads and errors are one code
// path. The reloaded agent_runs steps are the transcript-derived tool calls and
// result previews; a raw transcript, when the row carries one, is preferred.

/** STORED_DESCRIPTION_MAX mirrors the server's tools.DescriptionMax. */
const STORED_DESCRIPTION_MAX = 80;
/** STORED_TARGET_MAX mirrors the server's toolCallView caps. */
const STORED_TARGET_MAX = 120;
const STORED_NARRATION_MAX = 400;
const STORED_REASON_MAX = 240;
const STORED_REASONING_LIMIT = 64 * 1024;

function storedText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

/** storedCleanDescription mirrors tools.CleanDescription: one line, 80 chars. */
function storedCleanDescription(value: unknown): string {
  const text = storedText(value).replace(/\s+/g, " ").trim();
  return text.length <= STORED_DESCRIPTION_MAX ? text : text.slice(0, STORED_DESCRIPTION_MAX).trimEnd();
}

function storedArgs(raw: unknown): Record<string, unknown> {
  const text = storedText(raw).trim();
  if (text.length === 0) {
    return {};
  }
  try {
    const parsed: unknown = JSON.parse(text);
    if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // Capped or malformed arguments carry no display fields.
  }
  return {};
}

function storedArg(args: Record<string, unknown>, key: string): string {
  return typeof args[key] === "string" ? (args[key] as string).trim() : "";
}

/** storedCapTarget caps a display target like the server's truncateRunes. */
function storedCapTarget(text: string): string {
  const runes = Array.from(text);
  if (runes.length <= STORED_TARGET_MAX) {
    return text;
  }
  return `${runes.slice(0, STORED_TARGET_MAX - 1).join("")}…`;
}

const STORED_FILE_ARGS = ["path", "file", "file_path", "filename", "filepath", "source", "destination", "target"];
const STORED_STRING_ARGS = ["query", "pattern", "url", "name", "command", "cmd"];

/** storedFileLink is the workspace-relative link path of a stored call: an
 *  absolute path outside the known workspace is shown but not linked. */
function storedFileLink(path: string, workspace: string): string {
  const value = path.trim();
  if (value === "" || value.startsWith("/") || value.startsWith("~")) {
    if (workspace !== "" && value.startsWith(workspace + "/")) {
      return value.slice(workspace.length + 1);
    }
    return "";
  }
  return value.replace(/^\.\//, "");
}

/** storedDisplayCommand mirrors the server display command: workspace root as
 *  ".", one line, the 120-rune cap; quotes, $vars and spaces stay exact. */
function storedDisplayCommand(command: string, workspace: string): string {
  let text = command.trim();
  if (text === "") {
    return "";
  }
  if (workspace !== "" && workspace !== "/") {
    text = text.split(workspace).join(".");
  }
  return storedCapTarget(text);
}

/** storedToolView is the display form of one stored tool call (the subset of
 *  the server's toolCallView the read-only scouts use). */
function storedToolView(tool: string, args: Record<string, unknown>, workspace: string): { target: string; path: string } {
  const str = (key: string): string => storedArg(args, key);
  switch (tool) {
    case "run_shell": {
      const command = str("cmd") || str("command");
      return { target: storedDisplayCommand(command, workspace), path: "" };
    }
    case "read_file": {
      const path = str("path");
      const link = storedFileLink(path, workspace);
      let target = link.length > 0 ? link : path;
      const start = typeof args["start_line"] === "number" ? Math.trunc(args["start_line"]) : 0;
      const end = typeof args["end_line"] === "number" ? Math.trunc(args["end_line"]) : 0;
      if (start > 0 || end > 0) {
        if (start > 0 && end > 0) {
          target += `:${start}-${end}`;
        } else if (start > 0) {
          target += `:${start}`;
        } else {
          target += `:1-${end}`;
        }
      }
      return { target: storedCapTarget(target), path: link };
    }
    case "write_file":
    case "edit_file":
    case "outline":
    case "export_doc": {
      const path = str("path");
      const link = storedFileLink(path, workspace);
      return { target: storedCapTarget(link.length > 0 ? link : path), path: link };
    }
    case "list_dir": {
      const path = storedFileLink(str("path"), workspace);
      return { target: storedCapTarget(path.length > 0 ? path : "."), path: "" };
    }
    case "search": {
      const pattern = str("pattern") || str("query");
      const dir = storedFileLink(str("path"), workspace);
      return { target: storedCapTarget(dir.length > 0 && dir !== "." ? `${pattern} in ${dir}` : pattern), path: "" };
    }
    case "find_files": {
      const glob = str("glob") || str("pattern");
      const dir = storedFileLink(str("path"), workspace);
      return { target: storedCapTarget(dir.length > 0 && dir !== "." ? `${glob} in ${dir}` : glob), path: "" };
    }
    case "web_fetch":
      return { target: storedCapTarget(str("url")), path: "" };
    case "recall":
      return { target: storedCapTarget(str("query")), path: "" };
    case "remember":
      return { target: storedCapTarget(storedText(args["fact"])), path: "" };
    default: {
      for (const key of STORED_FILE_ARGS) {
        const value = str(key);
        if (value !== "") {
          const link = storedFileLink(value, workspace);
          return { target: storedCapTarget(link.length > 0 ? link : value), path: link };
        }
      }
      for (const key of STORED_STRING_ARGS) {
        const value = str(key);
        if (value !== "") {
          return { target: storedCapTarget(value), path: "" };
        }
      }
      return { target: "", path: "" };
    }
  }
}

const STORED_SKIP_TOOLS: ReadonlySet<string> = new Set(["finish", "final", "scout", "propose_plan", "plan_progress", "summary"]);

/** storedShellOutcome reads a shell result preview: its exit code, error line
 *  and timeout marker (the page shows the same chips as a stored lead row). */
function storedShellOutcome(result: string): { exitCode: number | null; status: "ok" | "error" | "timeout"; reason: string } {
  const text = result.trim();
  const exitMatch = /(?:^|\n)exit_code:\s*(-?\d+)/.exec(text);
  const exitCode = exitMatch !== null ? Number.parseInt(exitMatch[1] as string, 10) : null;
  const timedOut = /^timed out\b/i.test(text) || /\btimed out\b/i.test(text.split("\n")[0] ?? "");
  const firstLine = text.split("\n").find((line) => line.trim().length > 0) ?? "";
  const reason = firstLine.replace(/^error:\s*/i, "").trim().slice(0, STORED_REASON_MAX);
  if (timedOut) {
    return { exitCode, status: "timeout", reason: reason || "timed out" };
  }
  const ok = exitCode === null ? true : exitCode === 0;
  return { exitCode, status: ok ? "ok" : "error", reason: ok ? "" : reason };
}

/** storedActivityFromStep converts one reloaded agent_runs step (a tool call
 *  plus its result preview) into the activity shape the row builder reads. */
function storedActivityFromStep(step: AgentStep, workspace: string, agentRunning: boolean): LiveActivityLike | null {
  const tool = step.tool.trim();
  if (tool === "" || STORED_SKIP_TOOLS.has(tool.toLowerCase())) {
    return null;
  }
  const args = storedArgs(step.arguments);
  const view = storedToolView(tool, args, workspace);
  const target = step.target.trim().length > 0 ? step.target.trim() : view.target;
  const path = step.path.trim().length > 0 ? step.path.trim() : view.path;
  const result = step.result.slice(0, TOOL_OUTPUT_LIMIT);
  const shell = storedShellOutcome(result);
  // A step that never finished when the run ended is an error, exactly like
  // agent_ended marks a still-running scout step.
  const stepStatus = step.status === "running" && !agentRunning ? "error" : step.status;
  const status: LiveActivityLike["status"] =
    stepStatus === "running" ? "running" : stepStatus === "rejected" ? "denied" : shell.status === "ok" ? "ok" : shell.status;
  const cwd = storedArg(args, "cwd");
  return {
    id: step.id.length > 0 ? step.id : `stored-${tool}`,
    tool,
    summary: target.length > 0 ? target : tool,
    status,
    durationNs: step.durationMs !== null ? Math.max(0, step.durationMs) * 1_000_000 : null,
    reason: shell.status === "ok" ? null : shell.reason,
    target,
    ...(path.length > 0 ? { path } : {}),
    ...(shell.exitCode !== null ? { exitCode: shell.exitCode } : {}),
    ...(result.length > 0 ? { output: result } : {}),
    ...(storedCleanDescription(args["description"]).length > 0 ? { description: storedCleanDescription(args["description"]) } : {}),
    ...(tool === "run_shell" && cwd !== "" && cwd !== "." && cwd !== "./" ? { cwd } : {}),
    ...(step.startedAtMs !== null ? { startedAtMs: step.startedAtMs } : {}),
  };
}

interface StoredAgentActivity {
  readonly activity: readonly LiveActivityLike[];
  readonly narration: readonly NarrationEntry[];
  readonly reasoning: string;
}

/** storedAgentActivityFromSteps is the current agent_runs path: the reduced
 *  steps still carry the tool call (arguments) and the result preview, so the
 *  page can build the full Work rows instead of the old lane list. */
function storedAgentActivityFromSteps(agent: LiveAgent, workspace: string): StoredAgentActivity {
  const activity: LiveActivityLike[] = [];
  const agentRunning = agent.status === "running";
  for (const step of agent.steps) {
    const item = storedActivityFromStep(step, workspace, agentRunning);
    if (item !== null) {
      activity.push(item);
    }
  }
  return { activity: activity.slice(-200), narration: [], reasoning: "" };
}

/** storedAgentActivityFromTranscript converts the raw stored transcript: each
 *  assistant tool call is one running row and its tool message closes it; the
 *  intermediate assistant text is narration and the reasoning_content is the
 *  Thinking block. The scout's finish call and final report are not rows. */
function storedAgentActivityFromTranscript(messages: readonly AgentTranscriptMessage[], workspace: string): StoredAgentActivity {
  const activity: LiveActivityLike[] = [];
  const byCall = new Map<string, number>();
  const narration: NarrationEntry[] = [];
  const reasoningParts: string[] = [];
  const lastIndex = messages.length - 1;
  messages.forEach((message, index) => {
    if (message.reasoning.trim().length > 0 && reasoningParts.join("").length < STORED_REASONING_LIMIT) {
      reasoningParts.push(message.reasoning.trim());
    }
    if (message.role === "assistant") {
      const text = message.content.trim();
      // The final content message is the scout's report (shown once as the
      // summary), never narration; any earlier text is the model's narration.
      if (text.length > 0 && index !== lastIndex) {
        narration.push({ text: previewText(text, STORED_NARRATION_MAX), beforeRow: activity.length });
      }
      for (const call of message.toolCalls) {
        const tool = call.name.trim();
        if (tool === "" || STORED_SKIP_TOOLS.has(tool.toLowerCase())) {
          continue;
        }
        const args = storedArgs(call.arguments);
        const view = storedToolView(tool, args, workspace);
        const indexInActivity = activity.length;
        if (call.id.length > 0) {
          byCall.set(call.id, indexInActivity);
        }
        const cwd = storedArg(args, "cwd");
        activity.push({
          id: call.id.length > 0 ? call.id : `stored-${activity.length}`,
          tool,
          summary: view.target.length > 0 ? view.target : tool,
          status: "running",
          durationNs: null,
          reason: null,
          ...(view.target.length > 0 ? { target: view.target } : {}),
          ...(view.path.length > 0 ? { path: view.path } : {}),
          ...(storedCleanDescription(args["description"]).length > 0
            ? { description: storedCleanDescription(args["description"]) }
            : {}),
          ...(tool === "run_shell" && cwd !== "" && cwd !== "." && cwd !== "./" ? { cwd } : {}),
        });
      }
      return;
    }
    if (message.role === "tool") {
      const at = byCall.get(message.toolCallId);
      if (at === undefined) {
        return;
      }
      const result = message.content.slice(0, TOOL_OUTPUT_LIMIT);
      const shell = storedShellOutcome(result);
      const current = activity[at] as LiveActivityLike;
      activity[at] = {
        ...current,
        status: shell.status,
        reason: shell.status === "ok" ? null : shell.reason,
        ...(result.trim().length > 0 ? { output: result } : {}),
        ...(shell.exitCode !== null ? { exitCode: shell.exitCode } : {}),
      };
    }
  });
  return {
    activity: activity.slice(0, 200),
    narration,
    reasoning: reasoningParts.join("\n\n").slice(0, STORED_REASONING_LIMIT),
  };
}

/** storedAgentActivity reads the stored activity of one scout, preferring the
 *  raw transcript over the reduced steps when the row carries one. */
export function storedAgentActivity(agent: LiveAgent, workspace = ""): StoredAgentActivity {
  const transcript = agent.transcript ?? [];
  if (transcript.length > 0) {
    return storedAgentActivityFromTranscript(transcript, workspace);
  }
  return storedAgentActivityFromSteps(agent, workspace);
}

/** storedAgentOutcome is the Work header outcome of a stored scout run. */
function storedAgentOutcome(agent: LiveAgent): Pick<TurnOutcome, "status" | "exitCode"> | null {
  switch (agent.status) {
    case "done":
      return { status: "finished", exitCode: 0 };
    case "partial":
      return { status: "done_with_warnings", exitCode: 7 };
    case "stopped":
      return { status: "aborted", exitCode: 3 };
    case "failed":
      return { status: "failed", exitCode: 1 };
    default:
      return null;
  }
}

/**
 * storedAgentAnswerView is one stored scout's own Work view (v0.9.0 + WEB-33
 * agents-3b B): the same rows, Thinking, command blocks and errors a live
 * scout's view shows, rebuilt from the stored transcript/tool steps. The run's
 * final summary stays the separate agent-view summary (the Work view never
 * carries it as an answer, so it is not duplicated).
 */
export function storedAgentAnswerView(agent: LiveAgent, now: number, workspace = ""): TurnAnswerView {
  const running = agent.status === "running";
  const outcome = running ? null : storedAgentOutcome(agent);
  const source = storedAgentActivity(agent, workspace);
  const durationMs =
    agent.durationMs !== null
      ? agent.durationMs
      : running && agent.startedAtMs !== null
        ? Math.max(0, now - agent.startedAtMs)
        : null;
  return buildAnswerView({
    sessionId: "",
    liveActivity: source.activity,
    turnActive: running,
    outcome,
    turnSummary: null,
    model: "",
    finishedAt: null,
    fileChanges: [],
    durationMs,
    narration: source.narration,
    currentAction: "",
    busyLabel: null,
    rateLimits: [],
    reasoning: source.reasoning,
  });
}
