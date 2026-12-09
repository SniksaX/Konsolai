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
import type { AnswerFooterFacts, FileChangeLike, TurnAnswerView } from "./answerView.ts";
import type { LiveState } from "./live.ts";
import type { FileChange, Message, SessionAction, SessionDetail, TurnOutcome, TurnStatsDetail } from "./types.ts";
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

/** An internal reminder is never the user's words: it is one muted note. */
function reminderNote(message: Message): string {
  return text(message.content).includes("propose_plan")
    ? "the agent was reminded to propose a plan"
    : "an internal reminder was sent to the agent";
}

function notesIn(reminders: readonly Message[], from: number | null, to: number | null): readonly string[] {
  return reminders.filter((message) => inRange(seqOf(message), from, to)).map(reminderNote);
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
  const failureReason = last && answer === null && session.status === "failed" ? sanitize(session.last_reason) || null : null;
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
  const messagesForNarration = turn.messages.map((message) => ({
    seq: message.seq,
    role: message.role,
    content: message.content,
    html: message.html,
    toolCalls: message.tool_calls,
  }));
  const fileChanges = turn.changes.map(storedChangeLike);
  const work = buildAnswerView({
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
  const sameTurn =
    lastStored !== null &&
    lastStored.userSeq !== null &&
    finalAnswer(lastStored.messages) === null &&
    (live.optimisticUser === null || live.optimisticUser.trim() === lastStored.userText.trim());
  const before = sameTurn ? stored.slice(0, -1) : stored;
  const views = before.map((turn, index) => storedTurnView(session, turn, index, false));
  views.push(liveTurnView(live, sameTurn ? lastStored : null, input.turnActive, input.now, true, text(session.id)));
  return views;
}
