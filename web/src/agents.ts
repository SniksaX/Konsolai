// v0.8 read-only scouts in the page: the pure view model behind the Details
// agent rows and the Trajectory agent lanes. Live frames (agent_started,
// agent_ended and the tool frames that carry an "agent" id) and the stored
// agent_runs of a reloaded session both become the same LiveAgent values, so
// a reload shows the same rows and lanes as the live turn.

import { isRecord, readArray, readBool, readNumber, readTrimmed } from "./read.ts";
import { answerHtmlFromMarkdown, previewText } from "./markdown.ts";

export type AgentStatus = "running" | "done" | "partial" | "failed" | "stopped";

export type AgentStepStatus = "running" | "ok" | "error" | "rejected";

/** One tool step of a scout. */
export interface AgentStep {
  readonly id: string;
  readonly tool: string;
  readonly target: string;
  readonly path: string;
  readonly status: AgentStepStatus;
  readonly startedAtMs: number | null;
  readonly durationMs: number | null;
  readonly result: string;
  /** WEB-33 agents-3b: the stored call's full JSON arguments (the reloaded
   *  agent_runs step carries them; a live step has none). */
  readonly arguments?: string;
}

/** One tool call of a stored agent transcript (the llm.Message tool_calls). */
export interface AgentTranscriptToolCall {
  readonly id: string;
  readonly name: string;
  readonly arguments: string;
}

/**
 * One message of a stored agent transcript (agent_runs.transcript, the masked
 * llm.Message history of the scout). The page rebuilds the same v0.8.3 Work
 * rows from it that the lead's finished turns build from their actions.
 */
export interface AgentTranscriptMessage {
  readonly role: string;
  readonly content: string;
  readonly toolCalls: readonly AgentTranscriptToolCall[];
  readonly toolCallId: string;
  readonly reasoning: string;
}

/** One scout of a turn, live or stored. */
export interface LiveAgent {
  readonly id: string;
  /** v0.9.0: the readable name ("" when the frames carry none); the id stays the key. */
  readonly name: string;
  readonly callId: string;
  readonly task: string;
  readonly model: string;
  /** v0.9.0: the effort preset (low, medium or max; "" when unknown). */
  readonly effort: string;
  /** v0.9.0: what the agent is doing now: its latest step's description. */
  readonly step: string;
  /** v0.9.0: the stored turn of a reloaded run (0 for a live one). */
  readonly turn: number;
  readonly status: AgentStatus;
  readonly startedAtMs: number | null;
  readonly durationMs: number | null;
  readonly summary: string;
  readonly error: string;
  readonly tokensIn: number;
  readonly tokensOut: number;
  readonly steps: readonly AgentStep[];
  /** WEB-33 agents-3b: the stored transcript (empty for a live scout or an old
   *  row recorded before the transcript reached the page). */
  readonly transcript?: readonly AgentTranscriptMessage[];
  /** v0.10.0 additive: the stored run id when the row carries one (the task
   *  board's agent_run_id links to it). */
  readonly runID?: number;
  /** v0.10.0 additive: the task key this run worked, when the run row carries it. */
  readonly taskKey?: string;
  /** v0.10.0 additive: the task keys this run waited on. */
  readonly dependsOn?: readonly string[];
  /** The page asked to stop it and the scout has not ended yet. */
  readonly stopping: boolean;
}

/** The frame types this module reduces. */
export const AGENT_FRAME_TYPES: ReadonlySet<string> = new Set([
  "agent_started",
  "agent_ended",
  "tool_started",
  "tool_finished",
  "tool_rejected",
  "tool_output",
  "model_call",
  "reasoning_delta",
]);

const AGENT_ID = /^a[0-9]{1,4}$/;
const AGENT_LIMIT = 50;
const STEP_LIMIT = 100;
const TEXT_LIMIT = 2000;

/** frameAgent is the scout id a frame carries, or "" for the main agent. */
export function frameAgent(data: unknown): string {
  if (!isRecord(data)) {
    return "";
  }
  const id = readTrimmed(data["agent"]);
  return AGENT_ID.test(id) ? id : "";
}

/** isAgentFrame tells the reducer to route a frame here instead of the main rows. */
export function isAgentFrame(type: string, data: unknown): boolean {
  if (type === "agent_started" || type === "agent_ended") {
    return frameAgent(data) !== "";
  }
  return AGENT_FRAME_TYPES.has(type) && frameAgent(data) !== "";
}

function readStatus(value: unknown): AgentStatus {
  const text = readTrimmed(value);
  return text === "done" || text === "partial" || text === "failed" || text === "stopped" ? text : "failed";
}

const NAME_LIMIT = 64;

/** readName is a frame's agent name, or the current one when the frame has none. */
function readName(value: unknown, current: string): string {
  const name = readTrimmed(value);
  return name.length === 0 ? current : name.slice(0, NAME_LIMIT);
}

function timeMs(value: unknown): number | null {
  const text = readTrimmed(value);
  if (text.length === 0) {
    return null;
  }
  const ms = Date.parse(text);
  return Number.isFinite(ms) ? ms : null;
}

function clip(text: string): string {
  return text.length > TEXT_LIMIT ? text.slice(0, TEXT_LIMIT) : text;
}

function count(value: unknown): number {
  const n = readNumber(value);
  return n === null || n < 0 ? 0 : Math.trunc(n);
}

function newAgent(id: string): LiveAgent {
  return {
    id,
    name: "",
    callId: "",
    task: "",
    model: "",
    effort: "",
    step: "",
    turn: 0,
    status: "running",
    startedAtMs: null,
    durationMs: null,
    summary: "",
    error: "",
    tokensIn: 0,
    tokensOut: 0,
    steps: [],
    stopping: false,
  };
}

function updateAgent(agents: readonly LiveAgent[], id: string, change: (agent: LiveAgent) => LiveAgent): readonly LiveAgent[] {
  const index = agents.findIndex((agent) => agent.id === id);
  if (index < 0) {
    const next = [...agents, change(newAgent(id))];
    return next.length > AGENT_LIMIT ? next.slice(next.length - AGENT_LIMIT) : next;
  }
  const next = agents.slice();
  next[index] = change(agents[index] as LiveAgent);
  return next;
}

function updateStep(agent: LiveAgent, id: string, change: (step: AgentStep) => AgentStep, create: boolean): LiveAgent {
  const index = agent.steps.findIndex((step) => step.id === id);
  if (index < 0) {
    if (!create) {
      return agent;
    }
    const fresh: AgentStep = { id, tool: "", target: "", path: "", status: "running", startedAtMs: null, durationMs: null, result: "" };
    const steps = [...agent.steps, change(fresh)];
    return { ...agent, steps: steps.length > STEP_LIMIT ? steps.slice(steps.length - STEP_LIMIT) : steps };
  }
  const steps = agent.steps.slice();
  steps[index] = change(agent.steps[index] as AgentStep);
  return { ...agent, steps };
}

/**
 * reduceAgents applies one scout frame. A frame without a valid agent id, or a
 * kind this view does not show, returns the same array.
 */
export function reduceAgents(agents: readonly LiveAgent[], type: string, data: unknown, now: number): readonly LiveAgent[] {
  const id = frameAgent(data);
  if (id === "" || !isRecord(data)) {
    return agents;
  }
  switch (type) {
    case "agent_started":
      return updateAgent(agents, id, (agent) => ({
        ...agent,
        name: readName(data["name"], agent.name),
        callId: readTrimmed(data["call_id"]),
        task: clip(readTrimmed(data["task"])),
        model: readTrimmed(data["model"]),
        effort: readEffort(data["effort"]),
        status: "running",
        startedAtMs: timeMs(data["started_at"]) ?? now,
      }));
    case "agent_ended":
      return updateAgent(agents, id, (agent) => ({
        ...agent,
        name: readName(data["name"], agent.name),
        status: readStatus(data["status"]),
        summary: clip(readTrimmed(data["summary"])),
        error: clip(readTrimmed(data["error"])),
        // The server's totals replace the live sums; a frame without them
        // keeps what the model_call frames added.
        tokensIn: count(data["tokens_in"]) || agent.tokensIn,
        tokensOut: count(data["tokens_out"]) || agent.tokensOut,
        durationMs: readNumber(data["duration_ms"]),
        stopping: false,
        steps: agent.steps.map((step) => (step.status === "running" ? { ...step, status: "error" } : step)),
      }));
    case "tool_started": {
      const stepId = readTrimmed(data["id"]);
      if (stepId === "") {
        return agents;
      }
      const description = readTrimmed(data["description"]);
      return updateAgent(agents, id, (agent) =>
        updateStep(
          { ...agent, step: clip(description || `${readTrimmed(data["tool"])} ${readTrimmed(data["target"])}`.trim()) },
          stepId,
          (step) => ({
            ...step,
            tool: readTrimmed(data["tool"]),
            target: readTrimmed(data["target"]),
            path: readTrimmed(data["path"]),
            status: "running",
            startedAtMs: timeMs(data["started_at"]) ?? now,
          }),
          true,
        ),
      );
    }
    case "tool_finished": {
      const stepId = readTrimmed(data["id"]);
      const ns = readNumber(data["duration_ns"]);
      const ok = readBool(data["ok"]) === true;
      return updateAgent(agents, id, (agent) =>
        updateStep(
          agent,
          stepId,
          (step) => ({
            ...step,
            status: ok ? "ok" : "error",
            durationMs: ns === null ? null : Math.max(0, Math.round(ns / 1e6)),
            result: clip(readTrimmed(data["error"]) || readTrimmed(data["summary"])),
          }),
          false,
        ),
      );
    }
    case "tool_rejected": {
      const stepId = readTrimmed(data["id"]);
      if (stepId === "") {
        return agents;
      }
      return updateAgent(agents, id, (agent) =>
        updateStep(
          agent,
          stepId,
          (step) => ({
            ...step,
            tool: step.tool || readTrimmed(data["tool"]),
            target: step.target || readTrimmed(data["target"]),
            status: "rejected",
            startedAtMs: step.startedAtMs ?? timeMs(data["started_at"]) ?? now,
            result: clip(readTrimmed(data["reason"])),
          }),
          true,
        ),
      );
    }
    case "model_call": {
      // v0.9.0: live tokens, summed per call until agent_ended gives totals.
      const prompt = count(data["prompt_tokens"]);
      const completion = count(data["completion_tokens"]);
      if (prompt === 0 && completion === 0) {
        return agents;
      }
      return updateAgent(agents, id, (agent) =>
        agent.status === "running" ? { ...agent, tokensIn: agent.tokensIn + prompt, tokensOut: agent.tokensOut + completion } : agent,
      );
    }
    case "reasoning_delta":
      // The text itself feeds the agent's own view (live.ts agentLive).
      return updateAgent(agents, id, (agent) => (agent.step === "" && agent.status === "running" ? { ...agent, step: "thinking" } : agent));
    default:
      return agents;
  }
}

const EFFORTS: ReadonlySet<string> = new Set(["low", "medium", "max"]);

/** readEffort is a known effort preset, or "". */
function readEffort(value: unknown): string {
  const text = readTrimmed(value);
  return EFFORTS.has(text) ? text : "";
}

/** markAgentStopping flags one running scout after the page asked to stop it. */
export function markAgentStopping(agents: readonly LiveAgent[], id: string, stopping: boolean): readonly LiveAgent[] {
  if (!agents.some((agent) => agent.id === id && agent.status === "running")) {
    return agents;
  }
  return updateAgent(agents, id, (agent) => ({ ...agent, stopping }));
}

/** markAgentRenamed shows a rename the server accepted (POST .../rename). */
export function markAgentRenamed(agents: readonly LiveAgent[], id: string, name: string): readonly LiveAgent[] {
  if (!agents.some((agent) => agent.id === id)) {
    return agents;
  }
  return updateAgent(agents, id, (agent) => ({ ...agent, name: readName(name, agent.name) }));
}

/** readAgentRuns reads the session detail's agent_runs (a reload). */
export function readAgentRuns(value: unknown): readonly LiveAgent[] {
  const out: LiveAgent[] = [];
  for (const raw of readArray(value)) {
    if (!isRecord(raw)) {
      continue;
    }
    const id = frameAgent(raw);
    if (id === "") {
      continue;
    }
    const steps: AgentStep[] = [];
    for (const rawStep of readArray(raw["steps"])) {
      if (!isRecord(rawStep)) {
        continue;
      }
      steps.push({
        id: readTrimmed(rawStep["call_id"]),
        tool: readTrimmed(rawStep["tool"]),
        target: readTrimmed(rawStep["target"]),
        path: readTrimmed(rawStep["path"]),
        status: readBool(rawStep["ok"]) === true ? "ok" : "error",
        startedAtMs: null,
        durationMs: null,
        result: clip(readTrimmed(rawStep["result_preview"])),
        arguments: readTrimmed(rawStep["arguments"]),
      });
    }
    const turn = readNumber(raw["turn"]);
    out.push({
      id,
      name: readName(raw["name"], ""),
      callId: readTrimmed(raw["call_id"]),
      task: clip(readTrimmed(raw["task"])),
      model: readTrimmed(raw["model"]),
      effort: readEffort(raw["effort"]),
      step: steps.length > 0 ? `${steps[steps.length - 1]?.tool ?? ""} ${steps[steps.length - 1]?.target ?? ""}`.trim() : "",
      turn: turn === null || turn < 0 ? 0 : Math.trunc(turn),
      status: readStatus(raw["status"]),
      startedAtMs: timeMs(raw["started_at"]),
      durationMs: readNumber(raw["duration_ms"]),
      summary: clip(readTrimmed(raw["summary"])),
      error: clip(readTrimmed(raw["error"])),
      tokensIn: count(raw["tokens_in"]),
      tokensOut: count(raw["tokens_out"]),
      steps: steps.slice(0, STEP_LIMIT),
      transcript: readTranscript(raw["transcript"]),
      ...(readNumber(raw["agent_run_id"]) !== null
        ? { runID: Math.max(0, Math.trunc(readNumber(raw["agent_run_id"]) as number)) }
        : readNumber(raw["id"]) !== null
          ? { runID: Math.max(0, Math.trunc(readNumber(raw["id"]) as number)) }
          : {}),
      ...(readTrimmed(raw["task_key"]).length > 0
        ? { taskKey: readTrimmed(raw["task_key"]) }
        : readTrimmed(raw["task_id"]).length > 0
          ? { taskKey: readTrimmed(raw["task_id"]) }
          : {}),
      ...(readArray(raw["depends_on"]).length > 0
        ? { dependsOn: readArray(raw["depends_on"]).map((item) => readTrimmed(item)).filter((item): item is string => item.length > 0) }
        : {}),
      stopping: false,
    });
  }
  return out.slice(Math.max(0, out.length - AGENT_LIMIT));
}

/** transcriptMessageLimit bounds the messages read from one stored transcript. */
const TRANSCRIPT_MESSAGE_LIMIT = 400;

function readTranscriptToolCalls(value: unknown): readonly AgentTranscriptToolCall[] {
  const calls: AgentTranscriptToolCall[] = [];
  for (const raw of readArray(value)) {
    if (!isRecord(raw)) {
      continue;
    }
    const fn = raw["function"];
    if (!isRecord(fn)) {
      continue;
    }
    const name = readTrimmed(fn["name"]);
    if (name === "") {
      continue;
    }
    calls.push({
      id: readTrimmed(raw["id"]),
      name,
      arguments: readTrimmed(fn["arguments"]),
    });
  }
  return calls;
}

/**
 * readTranscript reads agent_runs.transcript (the stored llm.Message array).
 * The messages are masked on the server; the page keeps only the fields the
 * Work-row conversion needs and the existing caps.
 */
export function readTranscript(value: unknown): readonly AgentTranscriptMessage[] {
  const messages: AgentTranscriptMessage[] = [];
  for (const raw of readArray(value)) {
    if (!isRecord(raw)) {
      continue;
    }
    messages.push({
      role: readTrimmed(raw["role"]),
      content: clip(readTrimmed(raw["content"])),
      toolCalls: readTranscriptToolCalls(raw["tool_calls"]),
      toolCallId: readTrimmed(raw["tool_call_id"]),
      reasoning: clip(readTrimmed(raw["reasoning_content"])),
    });
    if (messages.length >= TRANSCRIPT_MESSAGE_LIMIT) {
      break;
    }
  }
  return messages;
}

/**
 * mergeAgents shows the stored scouts of earlier turns and the live scouts of
 * the running turn once each: a live scout replaces the stored row of the same
 * tool call and id.
 */
export function mergeAgents(stored: readonly LiveAgent[], live: readonly LiveAgent[]): readonly LiveAgent[] {
  if (live.length === 0) {
    return stored;
  }
  const liveKeys = new Set(live.map((agent) => `${agent.callId}/${agent.id}`));
  return [...stored.filter((agent) => !liveKeys.has(`${agent.callId}/${agent.id}`)), ...live];
}

/** The Details row of one scout. */
export interface AgentRowView {
  readonly id: string;
  readonly name: string;
  readonly title: string;
  /** v0.9.0: the effort preset, "" when unknown. */
  readonly effort: string;
  /** v0.9.0: the current (or last) step's description. */
  readonly step: string;
  readonly status: AgentStatus;
  readonly statusLabel: string;
  readonly elapsedMs: number | null;
  readonly tokens: number;
  readonly steps: number;
  readonly canStop: boolean;
  readonly stopping: boolean;
  /** v0.9.0: the rename route needs the turn still running. */
  readonly canRename: boolean;
}

const STATUS_LABEL: Readonly<Record<AgentStatus, string>> = {
  running: "running",
  done: "done",
  partial: "partial",
  failed: "failed",
  stopped: "stopped",
};

/** agentRowView is the Details row: a running scout can be stopped once. */
export function agentRowView(agent: LiveAgent, now: number, turnRunning: boolean): AgentRowView {
  const running = agent.status === "running";
  const elapsed = agent.durationMs ?? (running && agent.startedAtMs !== null ? Math.max(0, now - agent.startedAtMs) : null);
  return {
    id: agent.id,
    name: agent.name,
    title: agent.task.length > 0 ? previewText(agent.task, 120) : "scout",
    effort: agent.effort,
    step: previewText(agent.step, 120),
    status: agent.status,
    statusLabel: agent.stopping ? "stopping" : STATUS_LABEL[agent.status],
    elapsedMs: elapsed,
    tokens: agent.tokensIn + agent.tokensOut,
    steps: agent.steps.length,
    canStop: running && turnRunning && !agent.stopping,
    stopping: agent.stopping,
    canRename: turnRunning,
  };
}

/** One Trajectory lane: a scout and its steps in order. */
export interface AgentLane {
  readonly id: string;
  readonly label: string;
  readonly status: AgentStatus;
  readonly summary: string;
  readonly steps: readonly AgentStep[];
}

/** agentLanes is one lane per scout, in start order. */
export function agentLanes(agents: readonly LiveAgent[]): readonly AgentLane[] {
  return agents.map((agent) => ({
    id: agent.id,
    label: agent.task.length > 0 ? previewText(`${agent.name || agent.id} · ${agent.task}`, 160) : previewText(agent.name || agent.id, 64),
    status: agent.status,
    summary: previewText(agent.status === "failed" && agent.error.length > 0 ? agent.error : agent.summary, 160),
    steps: agent.steps,
  }));
}

/** agentStopURL is the per-scout stop route of a running turn. */
export function agentStopURL(turnId: string, agentId: string): string {
  return `/api/turns/${encodeURIComponent(turnId)}/agents/${encodeURIComponent(agentId)}/cancel`;
}

/** agentRenameURL is the per-scout rename route of a running turn (v0.9.0). */
export function agentRenameURL(turnId: string, agentId: string): string {
  return `/api/turns/${encodeURIComponent(turnId)}/agents/${encodeURIComponent(agentId)}/rename`;
}

/** agentMessageURL is the agent-chat follow-up route (group 3e; backend TBD). */
export function agentMessageURL(turnId: string, agentId: string): string {
  return `/api/turns/${encodeURIComponent(turnId)}/agents/${encodeURIComponent(agentId)}/messages`;
}

/** agentResumeURL is the finished/reloaded agent chat route (group 3f): it
 *  POSTs {"text"} to the session's agent and returns the same TurnCreated body
 *  as starting a turn, so the resumed exchange streams on the session's SSE. */
export function agentResumeURL(sessionId: string, agentId: string): string {
  return `/api/sessions/${encodeURIComponent(sessionId)}/agents/${encodeURIComponent(agentId)}/messages`;
}

/** One clickable agent in the lead's chat row (v0.9.0). */
export interface AgentChatItem {
  readonly id: string;
  readonly label: string;
  readonly status: AgentStatus;
}

/** The lead's compact chat row of the agents it spawned (v0.9.0). */
export interface AgentChatRow {
  /** "2 agents", the lead-in before the items. */
  readonly title: string;
  readonly items: readonly AgentChatItem[];
}

/**
 * agentChatRow is the lead's compact row ("2 agents: repo-scan running,
 * deps-check done"), or null when the turn spawned none.
 */
export function agentChatRow(agents: readonly LiveAgent[]): AgentChatRow | null {
  if (agents.length === 0) {
    return null;
  }
  return {
    title: agents.length === 1 ? "1 agent" : `${agents.length} agents`,
    items: agents.map((agent) => ({
      id: agent.id,
      label: `${previewText(agent.name || agent.id, 48)} ${agent.stopping ? "stopping" : STATUS_LABEL[agent.status]}`,
      status: agent.status,
    })),
  };
}

/** agentChatText is the row as one line of text. */
export function agentChatText(row: AgentChatRow): string {
  return `${row.title}: ${row.items.map((item) => item.label).join(", ")}`;
}


// ---------------------------------------------------------------------------
// WEB-33 group 3d step 2: adapt one stored/live agent record to the lead's
// exact TurnView props. Brief = user bubble, transcript = Work rows (through
// the existing storedAgentAnswerView conversion), summary = answer markdown,
// tokens/elapsed = footer stats. No new server fields.
// ---------------------------------------------------------------------------

import type { TurnViewProps, LinkProps } from "./components/TurnView.tsx";
import type { TurnView as LeadTurn } from "./conversation.ts";
import { agentAnswerView, storedAgentAnswerView } from "./conversation.ts";
import type { LiveState } from "./live.ts";
import { answerFooterFacts } from "./answerView.ts";

export interface AgentTurnOptions {
  readonly now: number;
  readonly workspaceRoot?: string;
  readonly approvalMode?: TurnViewProps["approvalMode"];
  readonly linkProps?: LinkProps;
  readonly onOpenTrajectory?: () => void;
  readonly onCopy?: (value: string) => void;
  readonly onOpenChanges?: () => void;
  /** The agent's own live state while it runs (null for a stored run). */
  readonly live?: LiveState | null;
}

/** agentTurnViewProps is the pure adapter: one agent record -> one lead turn. */
export function agentTurnViewProps(agent: LiveAgent, options: AgentTurnOptions): TurnViewProps {
  const now = options.now;
  const workspace = options.workspaceRoot ?? "";
  const running = agent.status === "running";
  const elapsed = agent.durationMs ?? (running && agent.startedAtMs !== null ? Math.max(0, now - agent.startedAtMs) : null);
  const work = options.live !== null && options.live !== undefined ? agentAnswerView(options.live, now) : storedAgentAnswerView(agent, now, workspace);
  const footer = answerFooterFacts({
    model: agent.model,
    stats: { prompt_tokens: agent.tokensIn, completion_tokens: agent.tokensOut },
    durationMs: elapsed,
    finishedAt: null,
    answerMarkdown: agent.summary,
  });
  const failureReason =
    agent.status === "failed" ? (agent.error.length > 0 ? agent.error : "the agent failed") : null;
  const warningReason =
    agent.status === "partial" ? "The agent stopped before finishing its work." : null;
  const turn: LeadTurn = {
    key: `agent-${agent.id}`,
    userSeq: null,
    userText: previewText(agent.task, 400),
    live: running,
    running,
    work,
    // Full agent answers use the same markdown path as the lead Answer panel
    // (the raw markdown stays in answerText for Copy answer).
    answerHtml: agent.summary.trim().length > 0 ? answerHtmlFromMarkdown(agent.summary) : null,
    answerText: agent.summary,
    answerGenerated: false,
    streaming: running,
    failureReason,
    ...(warningReason !== null ? { warningReason } : {}),
    files: [],
    commands: [],
    footer,
    plan: null,
    clarify: null,
    notes: [],
    last: true,
  };
  const linkProps: LinkProps = options.linkProps ?? (workspace.length > 0 ? { workspaceRoot: workspace } : {});
  return {
    turn,
    index: 0,
    clock: now,
    agents: [],
    hasOlder: false,
    approvalMode: options.approvalMode ?? "ask",
    regenerating: false,
    regenerateUnavailable: true,
    onRegenerate: () => undefined,
    copyValue: options.onCopy ?? (() => undefined),
    onOpenTrajectory: options.onOpenTrajectory ?? (() => undefined),
    liveTurnCards: null,
    storedLeading: () => null,
    workNotes: [],
    linkProps,
    ...(options.onOpenChanges !== undefined ? { onOpenChanges: options.onOpenChanges } : {}),
  };
}
