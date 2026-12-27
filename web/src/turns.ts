// Multi-turn page helpers (WEB-22 R8/R13). Pure functions only: the App owns
// the effects and the client, these decide which session a turn belongs to,
// how the sidebar/top-bar markers look and how the server's running snapshot
// merges with the frames the page already reduced.

import type { ActiveTurn, ApprovalPolicy, Question } from "./types.ts";
import type { LiveState } from "./live.ts";
import { isRecord, readNumber, readText, readTrimmed } from "./read.ts";

/** The page's live-state map is keyed by session; the draft has no id yet. */
export const DRAFT_SESSION_KEY = "";

export type SessionLiveMap = Readonly<Record<string, LiveState>>;

export function sessionKey(sessionId: string | null | undefined): string {
  return typeof sessionId === "string" && sessionId.length > 0 ? sessionId : DRAFT_SESSION_KEY;
}

/** withState updates one session's live state without touching the others. */
export function withState(
  states: SessionLiveMap,
  key: string,
  update: (previous: LiveState) => LiveState,
  create: () => LiveState,
): SessionLiveMap {
  const previous = states[key] ?? create();
  const next = update(previous);
  if (next === previous && states[key] !== undefined) {
    return states;
  }
  return { ...states, [key]: next };
}

/** moveState key-migrates a live state (draft key -> real session id). */
export function moveState(states: SessionLiveMap, fromKey: string, toKey: string): SessionLiveMap {
  if (fromKey === toKey) {
    return states;
  }
  const from = states[fromKey];
  if (from === undefined) {
    return states;
  }
  const next: Record<string, LiveState> = { ...states, [toKey]: states[toKey] ?? from };
  delete next[fromKey];
  return next;
}

/** turnForSession is the running-turn snapshot row of one session. */
export function turnForSession(turns: readonly ActiveTurn[], sessionId: string | null | undefined): ActiveTurn | null {
  if (typeof sessionId !== "string" || sessionId.length === 0) {
    return null;
  }
  for (const turn of turns) {
    if (turn.session_id === sessionId) {
      return turn;
    }
  }
  return null;
}

/** turnById finds one running turn in the snapshot. */
export function turnById(turns: readonly ActiveTurn[], turnId: string | null | undefined): ActiveTurn | null {
  if (typeof turnId !== "string" || turnId.length === 0) {
    return null;
  }
  for (const turn of turns) {
    if (turn.turn_id === turnId) {
      return turn;
    }
  }
  return null;
}

/** upsertActiveTurn replaces by id (or appends), keeping started order. */
export function upsertActiveTurn(turns: readonly ActiveTurn[], next: ActiveTurn): readonly ActiveTurn[] {
  const out: ActiveTurn[] = [];
  let replaced = false;
  for (const turn of turns) {
    if (turn.turn_id === next.turn_id) {
      out.push(next);
      replaced = true;
    } else {
      out.push(turn);
    }
  }
  if (!replaced) {
    out.push(next);
  }
  return out;
}

/** removeActiveTurn drops the settled turn; unknown ids are a no-op. */
export function removeActiveTurn(turns: readonly ActiveTurn[], turnId: string): readonly ActiveTurn[] {
  const out = turns.filter((turn) => turn.turn_id !== turnId);
  return out.length === turns.length ? turns : out;
}

/** sameTurnIds reports whether two snapshots name the same running turns. */
export function sameTurnIds(left: readonly ActiveTurn[], right: readonly ActiveTurn[]): boolean {
  if (left.length !== right.length) {
    return false;
  }
  for (let index = 0; index < left.length; index += 1) {
    if (left[index]?.turn_id !== right[index]?.turn_id) {
      return false;
    }
  }
  return true;
}

/** workspaceHasRunningTurn finds a running turn started in one directory. */
export function workspaceHasRunningTurn(turns: readonly ActiveTurn[], workspace: string | null | undefined): ActiveTurn | null {
  const needle = readTrimmed(workspace);
  if (needle.length === 0) {
    return null;
  }
  for (const turn of turns) {
    if (readTrimmed(turn.workspace) === needle) {
      return turn;
    }
  }
  return null;
}

/** runningSessionIds marks every session with a server-side running turn. */
export function runningSessionIds(turns: readonly ActiveTurn[]): ReadonlySet<string> {
  const ids = new Set<string>();
  for (const turn of turns) {
    if (turn.session_id.length > 0) {
      ids.add(turn.session_id);
    }
  }
  return ids;
}

/** startedAtMs parses the RFC3339 start time of one running turn. */
export function startedAtMs(turn: ActiveTurn): number | null {
  const text = readTrimmed(turn.started_at);
  if (text.length === 0) {
    return null;
  }
  const parsed = new Date(text).getTime();
  return Number.isNaN(parsed) ? null : parsed;
}

export interface RunningToolView {
  readonly id: string;
  readonly tool: string;
  readonly summary: string;
  readonly elapsedMs: number;
  readonly waitingForAnswer: boolean;
  readonly output: string;
  readonly truncated: boolean;
}

export interface RunningTurnView {
  readonly turnId: string;
  readonly sessionId: string;
  readonly workspace: string;
  readonly model: string;
  readonly phase: string;
  readonly tokens: number | null;
  readonly elapsedMs: number;
  readonly waitingForAnswer: boolean;
  readonly pendingQuestion: Question | null;
  readonly stopping: boolean;
  readonly tools: readonly RunningToolView[];
}

function finite(value: unknown): number | null {
  const parsed = readNumber(value);
  return parsed === null ? null : Math.max(0, Math.trunc(parsed));
}

/**
 * runningToolViews merges the server snapshot's running tools with the page's
 * live tool_output frames: the snapshot names the tool, the frames own the
 * output stream (which is fresher than the snapshot's capped copy).
 */
/** needsAnswer: the card of the running check waits for nobody. */
export function needsAnswer(question: Question | null | undefined): boolean {
  return question !== null && question !== undefined && question.kind !== "check_running";
}

/**
 * stopIsOver: the last question came after Stop, or the one that was open then
 * has its answer. The turn goes on after "Go on", so Stop must work again.
 * before is the id of the question that was open at the stop, or "".
 */
export function stopIsOver(live: LiveState | undefined, before: string): boolean {
  if (live?.question?.kind === "keep_files" && live.question.question_id !== before) {
    return true;
  }
  return before.length > 0 && live?.review?.question.question_id === before && live.review.decision !== null;
}

export function runningToolViews(turn: ActiveTurn, live: LiveState | undefined, now: number): readonly RunningToolView[] {
  const tools: RunningToolView[] = [];
  const seen = new Set<string>();
  const start = startedAtMs(turn) ?? now;
  for (const tool of Array.isArray(turn.running_tools) ? turn.running_tools : []) {
    if (tool === null || typeof tool !== "object" || tool.id.length === 0 || seen.has(tool.id)) {
      continue;
    }
    seen.add(tool.id);
    const liveOutput = live?.toolOutputs[tool.id];
    tools.push({
      id: tool.id,
      tool: tool.tool,
      summary: tool.summary,
      elapsedMs: liveOutput === undefined ? (finite(tool.elapsed_ms) ?? Math.max(0, now - start)) : Math.max(0, now - start),
      waitingForAnswer: tool.waiting_for_answer === true || needsAnswer(live?.question),
      output: liveOutput !== undefined ? liveOutput.text : tool.output,
      truncated: liveOutput !== undefined ? liveOutput.truncated : tool.truncated,
    });
  }
  // Frames can start a tool before the next snapshot: derive those too.
  for (const item of live?.activity ?? []) {
    if (item.status !== "running" && item.status !== "waiting") {
      continue;
    }
    if (seen.has(item.id)) {
      continue;
    }
    seen.add(item.id);
    const liveOutput = live?.toolOutputs[item.id];
    const itemStart = item.startedAtMs ?? start;
    tools.push({
      id: item.id,
      tool: item.tool,
      summary: item.summary,
      elapsedMs: Math.max(0, now - itemStart),
      waitingForAnswer: needsAnswer(live?.question),
      output: liveOutput?.text ?? "",
      truncated: liveOutput?.truncated ?? false,
    });
  }
  return tools;
}

/**
 * runningTurnViews builds the top-bar/Running-panel rows: snapshot fields are
 * the baseline and the per-session reducer state overlays the phases and the
 * live tool output. `stopping` marks turns whose cancel request is in flight.
 */
export function runningTurnViews(
  turns: readonly ActiveTurn[],
  states: SessionLiveMap,
  now: number,
  stopping: ReadonlySet<string>,
): readonly RunningTurnView[] {
  const views: RunningTurnView[] = [];
  for (const turn of turns) {
    const live = states[sessionKey(turn.session_id)];
    const modelState = live?.modelState ?? null;
    const serverModel = readServerModelState(turn);
    const start = startedAtMs(turn);
    const tools = runningToolViews(turn, live, now);
    const pendingQuestion = live?.question ?? turn.pending_question ?? null;
    views.push({
      turnId: turn.turn_id,
      sessionId: turn.session_id,
      workspace: turn.workspace ?? "",
      model: turn.model,
      phase: modelState?.phase ?? serverModel.phase,
      tokens: modelState?.tokens ?? serverModel.tokens,
      elapsedMs: Math.max(
        0,
        modelState?.elapsedMs ?? serverModel.elapsedMs ?? (start === null ? 0 : now - start),
      ),
      waitingForAnswer: needsAnswer(pendingQuestion) || tools.some((tool) => tool.waitingForAnswer),
      pendingQuestion,
      stopping: stopping.has(turn.turn_id),
      tools,
    });
  }
  return views;
}

function readServerModelState(turn: ActiveTurn): { phase: string; tokens: number | null; elapsedMs: number | null } {
  const value: unknown = turn.model_state;
  if (!isRecord(value)) {
    return { phase: "waiting_first_token", tokens: null, elapsedMs: null };
  }
  return {
    phase: readText(value["phase"]).trim() || "waiting_first_token",
    tokens: finite(value["tokens"]),
    elapsedMs: finite(value["elapsed_ms"]),
  };
}

/** sessionActivityLabel is the single top-bar status of the selected session. */
export function sessionActivityLabel(
  live: LiveState | undefined,
  turn: ActiveTurn | null,
): "running" | "waiting for you" | null {
  const question = live?.question ?? turn?.pending_question ?? null;
  if (needsAnswer(question)) {
    return "waiting for you";
  }
  if ((live?.turn ?? null) !== null || turn !== null) {
    return "running";
  }
  return null;
}

/**
 * streamTargetsOf names the turn whose events this tab reads: the one of the
 * chat it shows. A browser has six connections to one server for all its tabs.
 * With a stream for every running turn, three chats in two tabs used them all,
 * and an answer or Stop never left the page. The other turns come from the poll.
 */
export function streamTargetsOf(states: SessionLiveMap, shown: string): readonly { readonly turnId: string; readonly key: string }[] {
  const turn = states[shown]?.turn ?? null;
  return turn === null || turn.pending ? [] : [{ turnId: turn.id, key: shown }];
}

/** shownOnly keeps the live state that a stream keeps fresh. */
export function shownOnly(states: SessionLiveMap, shown: string): SessionLiveMap {
  const state = states[shown];
  return state === undefined ? {} : { [shown]: state };
}

/** runningCount union: server turns plus a local pending turn not yet listed. */
export function runningCount(turns: readonly ActiveTurn[], states: SessionLiveMap): number {
  const ids = new Set(turns.map((turn) => turn.turn_id));
  let count = turns.length;
  for (const state of Object.values(states)) {
    if (state.turn === null) {
      continue;
    }
    if (state.turn.pending) {
      count += 1;
    } else if (!ids.has(state.turn.id)) {
      count += 1;
    }
  }
  return count;
}

/**
 * F1: a turn must carry the session's own approval mode; the process default
 * only applies to a brand-new (draft) session that has no session detail yet.
 */
export function approvalForTurn(
  sessionApproval: string | null | undefined,
  processDefault: string | null | undefined,
): ApprovalPolicy {
  const value = sessionApproval ?? processDefault;
  return value === "all_safe" ? "all_safe" : "ask";
}

/**
 * F11: remember locally terminal turn ids so a poll snapshot captured before
 * the terminal frame cannot re-attach an already finished turn.
 */
export function rememberTerminalTurn(finished: Set<string>, turnId: string, limit = 200): void {
  if (turnId.length === 0) {
    return;
  }
  finished.delete(turnId);
  finished.add(turnId);
  while (finished.size > limit) {
    const oldest = finished.values().next().value;
    if (oldest === undefined) {
      break;
    }
    finished.delete(oldest);
  }
}

/** isTerminalTurn reports whether this turn id already ended locally. */
export function isTerminalTurn(finished: ReadonlySet<string>, turnId: string): boolean {
  return turnId.length > 0 && finished.has(turnId);
}
