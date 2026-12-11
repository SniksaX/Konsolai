// WEB-33 group 3c item 4: one Spawn event per scout agent in the Trajectory.
//
// The stored trajectory of a turn that spawned read-only scouts contains the
// lead's raw `scout` TOOL call (its summary prints the call's JSON arguments)
// and the `<scout_result …>` tool result. The Trajectory view must read as the
// rest of the page: ONE "Spawn" row per agent with its name, effort, task,
// status, tokens, elapsed time and short outcome, and no raw markup/JSON. This
// adapter trims those raw rows out of the visible events and derives the Spawn
// rows from the existing data only: the stored agent runs (rich: name, effort,
// task, status, tokens, duration, summary/error) and, for a live/lane-only
// session, the agent lanes plus the agent-tagged trajectory events. No new
// frame type or API field is added.

import { readAgentRuns } from "./agents.ts";
import { previewText } from "./markdown.ts";
import { readAgentTasks, spawnTaskFields, taskForAgent } from "./tasks.ts";
import type { AgentTask } from "./types.ts";
import type { AgentLane } from "./agents.ts";
import type { SessionDetail, TrajectoryEvent, TrajectoryTokens } from "./types.ts";

/** SpawnEvent is one agent's single row in the Trajectory view. */
export interface SpawnEvent {
  /** Stable view id ("spawn-a1"). */
  readonly id: string;
  readonly agent: string;
  readonly name: string;
  readonly effort: string;
  /** The spawn task, one line. */
  readonly task: string;
  readonly status: string;
  /** prompt + completion (+ reasoning when reported) over the agent's calls. */
  readonly tokens: number;
  readonly elapsedMs: number | null;
  /** The short outcome (error when failed, else the summary), one line. */
  readonly outcome: string;
  readonly turn: number | null;
  /** v0.10.0 additive: the task key this agent worked ("t1"), "" when unknown. */
  readonly taskId: string;
  /** v0.10.0 additive: task keys this task waited for ("t1"). */
  readonly dependsOn: readonly string[];
}

export interface SpawnView {
  /** One Spawn row per agent, in first-appearance order. */
  readonly spawns: readonly SpawnEvent[];
  /** The events the view may render: raw scout TOOL rows removed and any
   *  leftover `<scout_result …>` / `scout {…}` markup scrubbed. */
  readonly events: readonly TrajectoryEvent[];
}

const SCOUT_TOOL = "scout";
const NAME_MAX = 64;
const LINE_MAX = 200;
const RESULT_MARKUP = /<scout_result\b/i;
const SCOUT_JSON = /(^|\s)scout\s*\{/i;

function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

/** oneLine collapses whitespace and caps a display line. */
function oneLine(value: unknown, limit = LINE_MAX): string {
  const collapsed = text(value).replace(/\s+/g, " ").trim();
  if (collapsed.length <= limit) {
    return collapsed;
  }
  return `${collapsed.slice(0, limit - 1).trimEnd()}…`;
}

function callNames(event: TrajectoryEvent): readonly string[] {
  return (event.tool_calls ?? []).map((call) => text(call.name).trim());
}

/** isRawScoutEvent is the lead's raw scout TOOL call or its result row. */
function isRawScoutEvent(event: TrajectoryEvent): boolean {
  if (event.kind !== "TOOL") {
    return false;
  }
  if (text(event.schema).trim() === SCOUT_TOOL) {
    return true;
  }
  if (callNames(event).includes(SCOUT_TOOL)) {
    return true;
  }
  return new RegExp(`^${SCOUT_TOOL}(\\s|$)`).test(text(event.summary).trim());
}

/** hasScoutMarkup reports raw `<scout_result …>` or `scout {…}` text anywhere
 *  in an event's display fields. */
function hasScoutMarkup(event: TrajectoryEvent): boolean {
  const fields = [event.summary, event.detail, event.result, event.result_preview, event.description, event.schema];
  if (fields.some((field) => RESULT_MARKUP.test(text(field)) || SCOUT_JSON.test(text(field)))) {
    return true;
  }
  return (event.tool_calls ?? []).some((call) => RESULT_MARKUP.test(text(call.arguments)) || SCOUT_JSON.test(text(call.arguments)));
}

/** cleanText blanks a field that carries the raw scout markup. */
function cleanText(value: string | null | undefined): string {
  const valueText = text(value);
  if (valueText.length === 0) {
    return "";
  }
  if (RESULT_MARKUP.test(valueText) || SCOUT_JSON.test(valueText)) {
    return "";
  }
  return valueText;
}

/** scrubEvent removes the raw scout markup from an event the view still shows
 *  (a legacy row or an assistant call). The raw scout TOOL row itself is
 *  dropped by the caller. */
function scrubEvent(event: TrajectoryEvent): TrajectoryEvent {
  const calls = (event.tool_calls ?? []).filter((call) => text(call.name).trim() !== SCOUT_TOOL);
  const droppedCalls = calls.length !== (event.tool_calls ?? []).length;
  if (!droppedCalls && !hasScoutMarkup(event)) {
    return event;
  }
  const detail = cleanText(event.detail);
  const result = cleanText(event.result);
  const preview = cleanText(event.result_preview);
  const summary = cleanText(event.summary) || (droppedCalls ? "agent call" : "");
  return {
    ...event,
    detail: detail.length > 0 ? detail : event.detail === null ? null : "",
    result: result.length > 0 ? result : null,
    result_preview: preview.length > 0 ? preview : null,
    ...(event.description !== undefined && RESULT_MARKUP.test(event.description)
      ? { description: "" }
      : event.description !== undefined && SCOUT_JSON.test(event.description)
        ? { description: "" }
        : {}),
    summary,
    ...(droppedCalls ? { tool_calls: calls } : {}),
  };
}

/** visibleEvents is the scrubbed, raw-scout-free event list (input order kept). */
export function visibleTrajectoryEvents(events: readonly TrajectoryEvent[]): readonly TrajectoryEvent[] {
  const out: TrajectoryEvent[] = [];
  for (const event of events) {
    if (isRawScoutEvent(event)) {
      continue;
    }
    out.push(scrubEvent(event));
  }
  return out;
}

function tokenCount(value: unknown): number {
  if (typeof value === "number" && Number.isFinite(value) && value > 0) {
    return Math.trunc(value);
  }
  if (value === null || typeof value !== "object") {
    return 0;
  }
  const tokens = value as TrajectoryTokens;
  let out = 0;
  for (const part of [tokens.prompt, tokens.completion, tokens.reasoning]) {
    if (typeof part === "number" && Number.isFinite(part) && part > 0) {
      out += Math.trunc(part);
    }
  }
  return out;
}

function durationOf(event: TrajectoryEvent): number {
  const timing = event.timing?.duration_ms;
  if (typeof timing === "number" && Number.isFinite(timing) && timing >= 0) {
    return Math.trunc(timing);
  }
  if (typeof event.duration_ms === "number" && Number.isFinite(event.duration_ms) && event.duration_ms >= 0) {
    return Math.trunc(event.duration_ms);
  }
  return 0;
}

/** laneParts splits an agent lane's "name · task" label. */
function laneParts(lane: AgentLane, names: Readonly<Record<string, string>>): { name: string; task: string } {
  const label = oneLine(lane.label, LINE_MAX);
  const knownName = oneLine(names[lane.id] ?? "", NAME_MAX);
  const separator = label.indexOf(" · ");
  if (separator < 0) {
    return { name: knownName, task: "" };
  }
  const labelName = label.slice(0, separator).trim();
  const task = label.slice(separator + 3).trim();
  return { name: knownName.length > 0 ? knownName : labelName === lane.id ? "" : labelName, task };
}

interface SpawnDraft {
  agent: string;
  name: string;
  effort: string;
  task: string;
  status: string;
  tokens: number;
  elapsedMs: number | null;
  outcome: string;
  turn: number | null;
  fromRun: boolean;
  taskId: string;
  dependsOn: readonly string[];
}

function emptyDraft(agent: string): SpawnDraft {
  return { agent, name: "", effort: "", task: "", status: "", tokens: 0, elapsedMs: null, outcome: "", turn: null, fromRun: false, taskId: "", dependsOn: [] };
}

/**
 * scoutSpawnView builds the one Spawn row per agent and the visible event list.
 * Stored `agent_runs` carry the rich fields; a live/lane-only session falls
 * back to the lanes plus the tokens and durations of the agent-tagged events.
 */
export function scoutSpawnView(input: {
  readonly events: readonly TrajectoryEvent[];
  readonly session?: SessionDetail | null;
  readonly lanes?: readonly AgentLane[];
  readonly agentNames?: Readonly<Record<string, string>>;
  /** v0.10.0 additive: the session task board (defaults to the session rows). */
  readonly tasks?: readonly AgentTask[];
}): SpawnView {
  const events = visibleTrajectoryEvents(input.events);
  const names = input.agentNames ?? {};
  const lanes = input.lanes ?? [];
  const runs = input.session !== null && input.session !== undefined ? readAgentRuns(input.session.agent_runs) : [];
  const board = input.tasks ?? (input.session !== null && input.session !== undefined ? readAgentTasks(input.session.agent_tasks) : []);
  const drafts = new Map<string, SpawnDraft>();
  const order: string[] = [];
  const ensure = (agent: string): SpawnDraft => {
    const existing = drafts.get(agent);
    if (existing !== undefined) {
      return existing;
    }
    const draft = emptyDraft(agent);
    drafts.set(agent, draft);
    order.push(agent);
    return draft;
  };

  // The events' agent ids set the timeline order.
  const aggregate = new Map<string, { tokens: number; elapsedMs: number }>();
  for (const event of events) {
    const agent = text(event.agent).trim();
    if (agent.length === 0) {
      continue;
    }
    ensure(agent);
    const total = aggregate.get(agent) ?? { tokens: 0, elapsedMs: 0 };
    if (event.kind === "ASSISTANT") {
      total.tokens += tokenCount(event.tokens);
    }
    total.elapsedMs += durationOf(event);
    aggregate.set(agent, total);
  }

  // Stored runs first: they know the name, effort, task, status and totals.
  for (const run of runs) {
    if (run.id === "") {
      continue;
    }
    const draft = ensure(run.id);
    draft.fromRun = true;
    draft.name = previewText(run.name, NAME_MAX);
    draft.effort = oneLine(run.effort, NAME_MAX);
    draft.task = previewText(run.task);
    draft.status = oneLine(run.status, NAME_MAX);
    draft.tokens = run.tokensIn + run.tokensOut;
    draft.elapsedMs = run.durationMs;
    draft.outcome = previewText(run.error.length > 0 ? run.error : run.summary);
    draft.turn = run.turn > 0 ? run.turn : null;
    // v0.10.0: the task board row this run worked (the run's own additive
    // fields win; otherwise match the board by owner and turn).
    const task = run.taskKey !== undefined && run.taskKey.length > 0 ? null : taskForAgent(board, run);
    const fields = run.taskKey !== undefined && run.taskKey.length > 0
      ? { taskId: run.taskKey, dependsOn: run.dependsOn ?? [] }
      : spawnTaskFields(task);
    draft.taskId = fields.taskId;
    draft.dependsOn = fields.dependsOn;
  }

  // Lanes fill a live/lane-only session (and any field a stored run lacks).
  for (const lane of lanes) {
    const agent = oneLine(lane.id, NAME_MAX);
    if (agent.length === 0) {
      continue;
    }
    const draft = ensure(agent);
    const parts = laneParts(lane, names);
    if (draft.name.length === 0) {
      draft.name = parts.name;
    }
    if (draft.task.length === 0) {
      draft.task = previewText(parts.task);
    }
    if (draft.status.length === 0) {
      draft.status = oneLine(lane.status, NAME_MAX);
    }
    if (draft.outcome.length === 0) {
      draft.outcome = previewText(lane.summary);
    }
  }

  const spawns: SpawnEvent[] = [];
  for (const agent of order) {
    const draft = drafts.get(agent) as SpawnDraft;
    const totals = aggregate.get(agent);
    if (draft.name.length === 0) {
      draft.name = previewText(names[agent] ?? "", NAME_MAX) || agent;
    }
    if (draft.tokens === 0 && totals !== undefined) {
      draft.tokens = totals.tokens;
    }
    if (draft.elapsedMs === null && totals !== undefined && totals.elapsedMs > 0) {
      draft.elapsedMs = totals.elapsedMs;
    }
    spawns.push({
      id: `spawn-${agent}`,
      agent,
      name: draft.name.length > 0 ? draft.name : agent,
      effort: draft.effort,
      task: draft.task,
      status: draft.status,
      tokens: Math.max(0, Math.trunc(draft.tokens)),
      elapsedMs: draft.elapsedMs !== null && draft.elapsedMs >= 0 ? Math.trunc(draft.elapsedMs) : null,
      outcome: draft.outcome,
      turn: draft.turn,
      taskId: draft.taskId,
      dependsOn: draft.dependsOn,
    });
  }
  return { spawns, events };
}
