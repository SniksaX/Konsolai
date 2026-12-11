// v0.9.0 agents panel: an agent's model_call, tool_output and reasoning frames
// reach its row and its own view, the Trajectory has an agent filter, and the
// lead's chat has a compact row per spawned agent.

import test from "node:test";
import assert from "node:assert/strict";

import { agentChatRow, agentChatText, agentMessageURL, agentResumeURL, agentRowView, agentTurnViewProps, readAgentRuns } from "../src/agents.ts";
import { answerHtmlFromMarkdown, previewText } from "../src/markdown.ts";
import type { LiveAgent } from "../src/agents.ts";
import { agentAnswerView, storedAgentAnswerView } from "../src/conversation.ts";
import { beginTurn, createLiveState, liveAgentTrajectory, reduceLive } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { agentFilterOptions, filterEvents, DEFAULT_TRAJECTORY_FILTERS, readTrajectoryEvent } from "../src/trajectory.ts";
import type { TrajectoryEvent, TrajectoryResponse, SessionDetail } from "../src/types.ts";
import { selectScopeData } from "../src/scope.ts";
import { agentTaskRows, filterAgentTaskRows, readAgentTasks, spawnTaskFields, taskForAgent } from "../src/tasks.ts";
import { scoutSpawnView } from "../src/trajectory_agents.ts";
import { todoView } from "../src/todo.ts";
import type { ScopeInputs } from "../src/scope.ts";

const T0 = Date.parse("2026-12-09T10:00:00Z");

function feed(state: LiveState, frames: readonly { type: string; data: Record<string, unknown> }[]): LiveState {
  let next = state;
  frames.forEach((frame, index) => {
    next = reduceLive(next, frame, { now: T0 + (index + 1) * 1000 });
  });
  return next;
}

function agentRun(): LiveState {
  const lead = reduceLive(beginTurn("s1", T0), { type: "turn_started", data: { session: "s1" } }, { now: T0 });
  return feed(lead, [
    { type: "agent_started", data: { agent: "a1", name: "repo-scan", task: "scan the repo", effort: "max", started_at: new Date(T0).toISOString() } },
    { type: "reasoning_delta", data: { agent: "a1", delta: "checking the module file" } },
    { type: "model_call", data: { agent: "a1", model: "m", prompt_tokens: 120, completion_tokens: 30, tool_calls: [{ id: "c1", name: "run_shell", arguments: "{\"command\":\"ls\"}" }] } },
    { type: "tool_started", data: { agent: "a1", id: "c1", tool: "run_shell", summary: "ls", description: "List the files", target: "ls" } },
    { type: "tool_output", data: { agent: "a1", id: "c1", delta: "go.mod\nmain.go\n" } },
  ]);
}

test("v0.9.0 agent frames reach the agent row and its own view, never the lead's", () => {
  const state = agentRun();
  const agent = state.agents[0];
  assert.ok(agent !== undefined);
  assert.equal(agent.effort, "max");
  assert.equal(agent.step, "List the files");
  assert.equal(agent.tokensIn + agent.tokensOut, 150, "live tokens from model_call");
  const sub = state.agentLive["a1"];
  assert.ok(sub !== undefined, "the agent has its own live state");
  assert.match(sub.reasoning, /checking the module file/);
  assert.equal(sub.activity.length, 1);
  assert.equal(sub.activity[0]?.tool, "run_shell");
  assert.match(sub.toolOutputs["c1"]?.text ?? "", /main\.go/);
  // The lead saw none of it.
  assert.equal(state.activity.length, 0);
  assert.equal(state.reasoning, "");
  assert.deepEqual(Object.keys(state.toolOutputs), []);
  const view = agentAnswerView(sub, T0 + 10_000);
  assert.ok(view.header.running);
  assert.equal(view.rows.length, 1);
  const row = agentRowView(agent, T0 + 10_000, true);
  assert.equal(row.step, "List the files");
  assert.equal(row.effort, "max");
  assert.equal(row.tokens, 150);
});

test("v0.9.0 agent_ended closes the agent's view with its status and totals", () => {
  const ended = feed(agentRun(), [
    { type: "tool_finished", data: { agent: "a1", id: "c1", ok: true, duration_ns: 2e8 } },
    { type: "agent_ended", data: { agent: "a1", status: "failed", error: "budget spent", tokens_in: 200, tokens_out: 40, duration_ms: 4000 } },
  ]);
  const sub = ended.agentLive["a1"];
  assert.ok(sub !== undefined);
  assert.equal(sub.turn, null);
  assert.equal(sub.outcome?.status, "failed");
  assert.equal(ended.agents[0]?.tokensIn, 200);
  const view = agentAnswerView(sub, T0 + 20_000);
  assert.equal(view.header.running, false);
  assert.equal(view.header.chip, "failed");
});

test("v0.9.0 a new turn starts with no agent views", () => {
  assert.deepEqual(beginTurn("s1", T0).agentLive, {});
});

test("v0.9.0 Trajectory: live agent events carry the agent and the filter splits lead and agents", () => {
  const state = agentRun();
  const agentEvents = liveAgentTrajectory(state);
  assert.ok(agentEvents.length > 0);
  assert.ok(agentEvents.every((event) => event.agent === "a1" && event.id.startsWith("a1:")));
  const lead: TrajectoryEvent = { id: "m2", kind: "ASSISTANT", lane: "model", summary: "lead", detail: null, start: null, duration_ms: null, tokens: null, result: null };
  const stored = readTrajectoryEvent({ id: "c4", kind: "TOOL", lane: "tools", summary: "read_file go.mod", agent: "a2" }, 0);
  assert.equal(stored?.agent, "a2");
  const bogus = readTrajectoryEvent({ id: "c5", kind: "TOOL", lane: "tools", summary: "x", agent: "lead; drop" }, 1);
  assert.equal(bogus?.agent, undefined, "only an agent id is kept");
  const events = [lead, ...agentEvents, stored as TrajectoryEvent];
  const options = agentFilterOptions(events, { a1: "repo-scan" });
  assert.deepEqual(options.map((option) => option.value), ["all", "lead", "a1", "a2"]);
  assert.equal(options[2]?.label, "repo-scan (a1)");
  assert.deepEqual(filterEvents(events, { ...DEFAULT_TRAJECTORY_FILTERS, agent: "lead" }).map((event) => event.id), ["m2"]);
  assert.ok(filterEvents(events, { ...DEFAULT_TRAJECTORY_FILTERS, agent: "a1" }).every((event) => event.agent === "a1"));
  assert.equal(filterEvents(events, { ...DEFAULT_TRAJECTORY_FILTERS, agent: "all" }).length, events.length);
  assert.equal(filterEvents(events, DEFAULT_TRAJECTORY_FILTERS).length, events.length);
  assert.deepEqual(agentFilterOptions([lead]), [], "no agent, no filter");
});

test("v0.9.0 the lead's compact row names each spawned agent with its status", () => {
  const state = feed(agentRun(), [
    { type: "agent_started", data: { agent: "a2", name: "deps-check", task: "check deps" } },
    { type: "agent_ended", data: { agent: "a2", status: "done" } },
  ]);
  const row = agentChatRow(state.agents);
  assert.ok(row !== null);
  assert.equal(agentChatText(row), "2 agents: repo-scan running, deps-check done");
  assert.equal(agentChatRow([]), null);
});

test("v0.9.0 a reloaded run keeps its name, effort and turn", () => {
  const [run] = readAgentRuns([{ agent: "a3", name: "loader", effort: "low", turn: 2, status: "done", steps: [{ call_id: "c1", tool: "read_file", target: "go.mod", ok: true }] }]);
  assert.equal(run?.name, "loader");
  assert.equal(run?.effort, "low");
  assert.equal(run?.turn, 2);
  assert.equal(run?.step, "read_file go.mod");
  const [bad] = readAgentRuns([{ agent: "a4", effort: "turbo" }]);
  assert.equal(bad?.effort, "");
});

// ---- WEB-33 agents-3b B: stored agent Work rows -----------------------------

/** The live agent view of one read and one shell call, with narration and
 *  Thinking, as the server frames build it. */
function liveStoredParityAgent(): LiveState {
  const lead = reduceLive(beginTurn("s1", T0), { type: "turn_started", data: { session: "s1" } }, { now: T0 });
  return feed(lead, [
    { type: "agent_started", data: { agent: "a1", name: "repo-scan", call_id: "call-1", task: "scan the repo", started_at: new Date(T0).toISOString() } },
    { type: "reasoning_delta", data: { agent: "a1", delta: "checking the retry helper" } },
    { type: "tool_started", data: { agent: "a1", id: "c1", tool: "read_file", summary: "read_file src/a.ts", target: "src/a.ts", path: "src/a.ts", description: "Read the retry helper" } },
    { type: "tool_finished", data: { agent: "a1", id: "c1", ok: true, duration_ns: 1.2e9 } },
    { type: "tool_started", data: { agent: "a1", id: "c2", tool: "run_shell", summary: "bun -e 'import { x } from \"./a.ts\"'", target: "bun -e 'import { x } from \"./a.ts\"'", description: "Run the inline import" } },
    { type: "tool_finished", data: { agent: "a1", id: "c2", ok: false, exit_code: 1, duration_ns: 5e8, error: "exit 1" } },
    { type: "agent_ended", data: { agent: "a1", status: "done", summary: "src/a.ts has the helper", tokens_in: 10, tokens_out: 5, duration_ms: 2000 } },
  ]);
}

const SHELL_COMMAND = `bun -e 'import { x } from "./a.ts"'`;

/** agentBeforeFinish is the same agent mid-run (running rows keep the model's
 *  description; the parity check compares the recorded row shape). */
function agentBeforeFinish(state: LiveState): LiveState["agentLive"][string] {
  const lead = reduceLive(beginTurn("s1", T0), { type: "turn_started", data: { session: "s1" } }, { now: T0 });
  const running = feed(lead, [
    { type: "agent_started", data: { agent: "a1", name: "repo-scan", call_id: "call-1", task: "scan the repo", started_at: new Date(T0).toISOString() } },
    { type: "reasoning_delta", data: { agent: "a1", delta: "checking the retry helper" } },
    { type: "tool_started", data: { agent: "a1", id: "c1", tool: "read_file", summary: "read_file src/a.ts", target: "src/a.ts", path: "src/a.ts", description: "Read the retry helper" } },
    { type: "tool_started", data: { agent: "a1", id: "c2", tool: "run_shell", summary: SHELL_COMMAND, target: SHELL_COMMAND, description: "Run the inline import" } },
  ]);
  const view = running.agentLive["a1"];
  assert.ok(view !== undefined);
  return view;
}

/** The same activity as the reloaded agent_runs JSON of the current server:
 *  transcript-derived steps with their full arguments and the result preview. */
function storedParityRun(): unknown {
  return {
    agent: "a1",
    name: "repo-scan",
    call_id: "call-1",
    turn: 1,
    task: "scan the repo",
    status: "done",
    model: "m",
    tokens_in: 10,
    tokens_out: 5,
    started_at: new Date(T0).toISOString(),
    ended_at: new Date(T0 + 2000).toISOString(),
    duration_ms: 2000,
    summary: "src/a.ts has the helper",
    steps: [
      { call_id: "c1", tool: "read_file", target: "src/a.ts", path: "src/a.ts", arguments: '{"path":"src/a.ts","description":"Read the retry helper"}', ok: true, result_preview: "package a" },
      { call_id: "c2", tool: "run_shell", target: SHELL_COMMAND, path: "", arguments: JSON.stringify({ cmd: SHELL_COMMAND, description: "Run the inline import" }), ok: false, result_preview: "exit_code: 1" },
    ],
  };
}

interface RowShape {
  readonly kind: string;
  readonly verb: string;
  readonly target: string;
  readonly command: string;
  readonly status: string;
  readonly description: string;
  readonly chip: string;
  readonly reason: string;
  readonly exitCode: number | null;
  readonly filePath: string;
}

function rowShapes(view: { readonly rows: readonly { readonly kind: string; readonly verb: string; readonly target: string; readonly command: string; readonly status: string; readonly description?: string; readonly chip?: string; readonly reason?: string; readonly exitCode?: number | null; readonly filePath?: string }[] }): readonly RowShape[] {
  return view.rows.map((row) => ({
    kind: row.kind,
    verb: row.verb,
    target: row.target,
    command: row.command,
    status: row.status,
    description: row.description ?? "",
    chip: row.chip ?? "",
    reason: row.reason ?? "",
    exitCode: row.exitCode ?? null,
    filePath: row.filePath ?? "",
  }));
}

test("v0.9.0 stored agent: the Work rows equal the live agent's rows", () => {
  const live = liveStoredParityAgent();
  const liveState = live.agentLive["a1"];
  assert.ok(liveState !== undefined);
  const stored = readAgentRuns([storedParityRun()])[0];
  assert.ok(stored !== undefined);
  const liveRows = rowShapes(agentAnswerView(agentBeforeFinish(liveStoredParityAgent()), T0 + 10_000));
  const storedRows = rowShapes(storedAgentAnswerView(stored, T0 + 10_000));
  const shape = (rows: readonly RowShape[]): readonly Pick<RowShape, "kind" | "verb" | "target" | "command" | "description" | "filePath">[] =>
    rows.map((row) => ({ kind: row.kind, verb: row.verb, target: row.target, command: row.command, description: row.description, filePath: row.filePath }));
  assert.deepEqual(shape(storedRows), shape(liveRows), "the stored rows are the same Work rows as the live frames");
  const descriptions = storedRows.map((row) => row.description);
  assert.deepEqual(descriptions, ["Read the retry helper", "Run the inline import"]);
  // The shell command is the exact recorded command, quotes and spaces kept.
  assert.equal(storedRows[1]?.command, SHELL_COMMAND);
  assert.equal(storedRows[1]?.exitCode, 1);
  assert.equal(storedRows[1]?.status, "error");
});

test("v0.9.0 stored agent: a raw transcript becomes the same rows, narration and Thinking", () => {
  const stored: LiveAgent = {
    ...(readAgentRuns([storedParityRun()])[0] as LiveAgent),
    steps: [],
    transcript: [
      { role: "user", content: "scan the repo", toolCalls: [], toolCallId: "", reasoning: "" },
      { role: "assistant", content: "I will inspect the retry helper", toolCalls: [{ id: "c1", name: "read_file", arguments: '{"path":"src/a.ts","description":"Read the retry helper"}' }], toolCallId: "", reasoning: "checking the retry helper" },
      { role: "tool", content: "package a", toolCalls: [], toolCallId: "c1", reasoning: "" },
      { role: "assistant", content: "src/a.ts has the helper", toolCalls: [], toolCallId: "", reasoning: "" },
    ],
  };
  const view = storedAgentAnswerView(stored, T0 + 10_000);
  const toolRows = view.rows.filter((row) => row.narration !== true);
  assert.equal(toolRows.length, 1);
  assert.equal(toolRows[0]?.kind, "read");
  assert.equal(toolRows[0]?.target, "src/a.ts");
  assert.equal(toolRows[0]?.description, "Read the retry helper");
  const narration = view.rows.filter((row) => row.narration === true).map((row) => row.target);
  assert.deepEqual(narration, ["I will inspect the retry helper"], "only the intermediate text is narration");
  assert.equal(narration.includes("src/a.ts has the helper"), false, "the final report is not narration");
  assert.match(view.reasoning, /checking the retry helper/);
});

test("v0.9.0 stored agent: without a live state the reduced steps still render as Work rows", () => {
  const stored = readAgentRuns([storedParityRun()])[0];
  assert.ok(stored !== undefined);
  const view = storedAgentAnswerView(stored, T0 + 10_000);
  assert.equal(view.header.running, false);
  assert.ok(view.rows.length >= 2);
  assert.equal(view.rows.some((row) => row.kind === "run"), true);
});


// ---- WEB-33 group 3d step 2: the agent -> lead TurnView adapter ---------------

test("v0.9.0 3d the agent adapter produces one lead TurnView", () => {
  const [agent] = readAgentRuns([
    {
      agent: "a1",
      name: "repo-scan",
      call_id: "call-1",
      turn: 1,
      task: "scan the retry helper",
      status: "done",
      model: "m",
      effort: "max",
      tokens_in: 120,
      tokens_out: 30,
      started_at: new Date(T0).toISOString(),
      ended_at: new Date(T0 + 2000).toISOString(),
      duration_ms: 2000,
      summary: "**found** the helper",
      steps: [
        {
          call_id: "c1",
          tool: "read_file",
          target: "src/a.ts",
          path: "src/a.ts",
          arguments: JSON.stringify({ path: "src/a.ts", description: "Read the retry helper" }),
          ok: true,
          result_preview: "package a",
        },
      ],
    },
  ]);
  assert.ok(agent !== undefined);
  const props = agentTurnViewProps(agent, { now: T0 + 5000 });
  assert.equal(props.turn.userText, "scan the retry helper");
  assert.equal(props.turn.answerText, "**found** the helper");
  assert.equal(props.turn.live, false);
  assert.equal(props.turn.running, false);
  assert.equal(props.turn.last, true);
  assert.ok(props.turn.work.rows.length > 0, "the transcript becomes lead Work rows");
  assert.equal(props.turn.footer?.promptTokens, 120);
  assert.equal(props.turn.footer?.completionTokens, 30);
  assert.equal(props.turn.footer?.durationLabel, "2.0s");
  assert.equal(props.index, 0);
  assert.equal(props.approvalMode, "ask");
});


test("v0.9.0 3e the agent message route matches the expected contract", () => {
  assert.equal(
    agentMessageURL("turn 1", "a/1"),
    "/api/turns/turn%201/agents/a%2F1/messages",
    "the follow-up route is /api/turns/{turn}/agents/{agent}/messages",
  );
});

// ---- WEB-33 group 3e: one chat page, lead or agent scope --------------------

function scopeEvent(base: Partial<TrajectoryEvent> & Pick<TrajectoryEvent, "id" | "kind" | "lane" | "summary">): TrajectoryEvent {
  return { detail: null, start: new Date(T0).toISOString(), duration_ms: 100, tokens: null, result: null, ...base };
}

function scopeAgentRun(turn: number, status: string): unknown {
  return {
    agent: "a1", name: "repo-scan", effort: "max", call_id: "call-1", turn,
    task: "scan the repo", status, model: "m", tokens_in: 120, tokens_out: 30,
    started_at: new Date(T0).toISOString(), ended_at: new Date(T0 + 2000).toISOString(),
    duration_ms: 2000, summary: "found it", steps: [],
  };
}

function scopeInputs(overrides: Partial<ScopeInputs> = {}): ScopeInputs {
  const main = createLiveState(T0);
  const lead = reduceLive(beginTurn("s1", T0), { type: "turn_started", data: { session: "s1" } }, { now: T0 });
  const withAgent = feed(lead, [
    { type: "agent_started", data: { agent: "a1", name: "repo-scan", task: "scan the repo", started_at: new Date(T0).toISOString() } },
  ]);
  const events: readonly TrajectoryEvent[] = [
    scopeEvent({ id: "u1", kind: "USER", lane: "input", summary: "go" }),
    scopeEvent({ id: "c1", kind: "ASSISTANT", lane: "model", summary: "m", agent: "a1", tokens: { prompt: 100, completion: 20, reasoning: null } }),
    scopeEvent({ id: "c1t1", kind: "TOOL", lane: "tools", summary: "read_file src/a.ts", agent: "a1" }),
    scopeEvent({ id: "m2", kind: "ASSISTANT", lane: "model", summary: "lead call" }),
  ];
  const trajectory: TrajectoryResponse = { events, total_count: events.length };
  const session = { id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [{ path: "a.go", existed: true, diff: "+x" }] } as unknown as SessionDetail;
  return {
    agents: withAgent.agents,
    agentLive: withAgent.agentLive,
    live: main,
    session,
    now: T0 + 5000,
    turnActive: true,
    approvalMode: "ask",
    agentTurnId: "turn-9",
    sendLead: () => undefined,
    sendAgentMessage: () => Promise.resolve({}),
    trajectory,
    agentNames: { a1: "repo-scan" },
    ...overrides,
  };
}

test("WEB-33 3e lead scope passes the lead data through unchanged", () => {
  const sent: string[] = [];
  const inputs = scopeInputs({ sendLead: (text) => sent.push(text) });
  const data = selectScopeData({ kind: "lead" }, inputs);
  assert.equal(data.scope.kind, "lead");
  assert.equal(data.agent, null);
  assert.equal(data.chat.turnViews, null, "the lead keeps its own conversation builder");
  assert.equal(data.chat.agents, inputs.agents);
  assert.equal(data.trajectory.trajectory, inputs.trajectory);
  assert.equal(data.changes.session, inputs.session);
  data.composer.send("hello");
  assert.deepEqual(sent, ["hello"]);
  assert.equal(data.status.agentId, null);
  assert.equal(data.status.regenerateDisabled, false);
});

test("WEB-33 3e agent scope turns the run into one lead TurnView turn", () => {
  const sent: Array<[string, string, string]> = [];
  const inputs = scopeInputs({ sendAgentMessage: (turnId, agentId, text) => { sent.push([turnId, agentId, text]); return Promise.resolve({}); } });
  const data = selectScopeData({ kind: "agent", id: "a1" }, inputs);
  assert.equal(data.agent?.id, "a1");
  assert.equal(data.chat.turnViews?.length, 1);
  const turn = data.chat.turnViews?.[0]?.turn;
  assert.equal(turn?.userText, "scan the repo", "the brief is the user bubble");
  assert.equal(turn?.running, true, "the running agent turn uses the lead TurnView shape");
  assert.equal(data.chat.agents.length, 0);
  // The trajectory keeps only this agent's attributed events.
  assert.equal(data.trajectory.trajectory?.events.length, 2);
  assert.equal(data.trajectory.trajectory?.events.every((event) => event.agent === "a1"), true);
  assert.equal(data.trajectory.live, true);
  // Scout Changes stay the normal empty state.
  assert.deepEqual(data.changes.session?.file_changes, []);
  assert.deepEqual(data.changes.liveChanges, []);
  assert.equal(data.changes.streaming, false);
  // The composer sends through the agent route with the turn and agent id.
  assert.equal(data.composer.disabled, false);
  data.composer.send("go on");
  assert.deepEqual(sent, [["turn-9", "a1", "go on"]]);
  // Regenerate is disabled via the existing disabled state, not hidden.
  assert.equal(data.status.regenerateDisabled, true);
  assert.equal(data.status.agentId, "a1");
});

test("WEB-33 3e a stored agent has a disabled composer and no agent send", () => {
  let called = 0;
  const inputs = scopeInputs({
    agents: readAgentRuns([scopeAgentRun(2, "done")]),
    agentLive: {},
    sendAgentMessage: () => { called += 1; return Promise.resolve({}); },
  });
  const data = selectScopeData({ kind: "agent", id: "a1" }, inputs);
  assert.equal(data.agent?.turn, 2);
  assert.equal(data.composer.disabled, true);
  data.composer.send("ignored");
  assert.equal(called, 0);
  assert.equal(data.chat.composerDisabled, true);
});

test("WEB-33 3e switching scope changes the page data and keeps one agent view", () => {
  const inputs = scopeInputs();
  const lead = selectScopeData({ kind: "lead" }, inputs);
  const agent = selectScopeData({ kind: "agent", id: "a1" }, inputs);
  assert.equal(lead.scope.kind, "lead");
  assert.equal(agent.scope.kind, "agent");
  assert.equal(agent.scope.id, "a1");
  assert.deepEqual(lead.trajectory.trajectory?.events.length, 4);
  assert.deepEqual(agent.trajectory.trajectory?.events.length, 2);
  // Unknown ids keep the page alive with one empty agent shell.
  const missing = selectScopeData({ kind: "agent", id: "zz" }, inputs);
  assert.equal(missing.agent, null);
  assert.deepEqual(missing.chat.turnViews, []);
  assert.equal(missing.composer.disabled, true);
});

// ---- WEB-33 group 3f: resumed agent chat + markdown everywhere ---------------

function agentWithTranscript(status: string, turn: number, transcript: readonly unknown[]): LiveAgent {
  const runs = readAgentRuns([
    {
      agent: "a1", name: "repo-scan", effort: "max", call_id: "call-1", turn, task: "scan **the repo**",
      status, model: "m", tokens_in: 10, tokens_out: 5,
      started_at: new Date(T0).toISOString(), ended_at: new Date(T0 + 2000).toISOString(),
      duration_ms: 2000, summary: "found it", transcript,
    },
  ]);
  const agent = runs[0];
  assert.ok(agent !== undefined);
  return agent;
}

function resumeScopeInputs(agent: LiveAgent, overrides: Partial<ScopeInputs> = {}): ScopeInputs {
  return {
    agents: [agent],
    agentLive: {},
    live: createLiveState(T0),
    session: { id: "s1", title: "t", status: "finished", messages: [], actions: [], file_changes: [] } as unknown as SessionDetail,
    now: T0 + 5000,
    turnActive: false,
    approvalMode: "ask",
    agentTurnId: null,
    sendLead: () => undefined,
    resumeAgentMessage: () => Promise.resolve({}),
    trajectory: null,
    agentNames: { a1: "repo-scan" },
    ...overrides,
  };
}

test("WEB-33 3f previewText strips markdown markers from every one-line label", () => {
  const text = previewText("## Build **done** with `code`\n\n- first\n- [link](https://x)\n![img](a.png)");
  assert.equal(text, "Build done with code first link img");
  assert.doesNotMatch(text, /\*|`|#|\]|\[/);
  assert.ok(previewText("x".repeat(200), 20).endsWith("…"));
  assert.equal(previewText(""), "");
});

test("WEB-33 3f the full agent answer uses the lead markdown path", () => {
  const html = answerHtmlFromMarkdown("**Bold** and `code`\n\n# Heading\n\n- one\n- two");
  assert.match(html, /<strong>Bold<\/strong>/);
  assert.match(html, /<code>code<\/code>/);
  assert.match(html, /<h3>Heading<\/h3>/);
  assert.match(html, /<ul><li>one<\/li><li>two<\/li><\/ul>/);
  assert.doesNotMatch(html, /\*\*|# Heading/);
});

test("WEB-33 3f a finished agent scope composer is enabled and resumes via the session route", () => {
  const agent = agentWithTranscript("done", 2, []);
  const resumed: Array<[string, string, string]> = [];
  const data = selectScopeData({ kind: "agent", id: "a1" }, resumeScopeInputs(agent, {
    resumeAgentMessage: (sessionId, agentId, text) => { resumed.push([sessionId, agentId, text]); return Promise.resolve({}); },
  }));
  assert.equal(data.agent?.turn, 2);
  assert.equal(data.composer.disabled, false, "a finished agent can be resumed");
  data.composer.send("why twice?");
  assert.deepEqual(resumed, [["s1", "a1", "why twice?"]]);
  assert.equal(agentResumeURL("s1", "a1"), "/api/sessions/s1/agents/a1/messages");
});

test("WEB-33 3f a running agent still uses the turn route and reports a 409", () => {
  const agent: LiveAgent = { ...(readAgentRuns([scopeAgentRun(0, "running")])[0] as LiveAgent), status: "running" };
  const errors: unknown[] = [];
  const sent: Array<[string, string, string]> = [];
  const inputs = scopeInputs({
    agents: [agent],
    agentTurnId: "turn-9",
    sendAgentMessage: (turnId, agentId, text) => {
      sent.push([turnId, agentId, text]);
      return Promise.reject(Object.assign(new Error("another turn is running"), { code: "conflict" }));
    },
    onSendError: (error) => errors.push(error),
  });
  const data = selectScopeData({ kind: "agent", id: "a1" }, inputs);
  assert.equal(data.composer.disabled, false);
  data.composer.send("next");
  return Promise.resolve().then(() => {
    assert.deepEqual(sent, [["turn-9", "a1", "next"]]);
    assert.equal(errors.length, 1, "the 409 reaches the page's existing error state");
  });
});

test("WEB-33 3f another lead turn disables the finished agent composer", () => {
  const agent = agentWithTranscript("done", 2, []);
  const data = selectScopeData({ kind: "agent", id: "a1" }, resumeScopeInputs(agent, { turnActive: true }));
  assert.equal(data.composer.disabled, true);
});

test("WEB-33 3f a reloaded resumed exchange becomes a second agent chat turn", () => {
  const transcript = [
    { role: "user", content: "scan **the repo**" },
    { role: "assistant", content: "starting", tool_calls: [{ id: "c1", type: "function", function: { name: "read_file", arguments: '{"path":"src/a.ts","description":"Read the file"}' } }] },
    { role: "tool", content: "package a", tool_call_id: "c1" },
    { role: "assistant", content: "**found** the helper" },
    { role: "user", content: "why **twice**?" },
    { role: "assistant", content: "Because **the timer** arms early.\n\n## Fix\n\n- one step\n- `code` step" },
  ];
  const agent = agentWithTranscript("done", 2, transcript);
  const data = selectScopeData({ kind: "agent", id: "a1" }, resumeScopeInputs(agent));
  assert.equal(data.chat.turnViews?.length, 2, "the resumed exchange is its own turn");
  const followUp = data.chat.turnViews?.[1]?.turn;
  assert.ok(followUp !== undefined);
  assert.equal(followUp.userText, "why twice?");
  assert.match(followUp.answerText, /\*\*the timer\*\*/, "the raw markdown stays for Copy answer");
  assert.match(followUp.answerHtml ?? "", /<strong>the timer<\/strong>/);
  assert.match(followUp.answerHtml ?? "", /<h3>Fix<\/h3>/);
  assert.match(followUp.answerHtml ?? "", /<ul><li>one step<\/li>/);
  assert.equal(followUp.last, false);
  assert.equal(data.chat.turnViews?.[0]?.turn.last, false);
});

test("WEB-33 3f narrations and row previews never carry raw markdown", () => {
  const agent = agentWithTranscript("done", 2, [
    { role: "user", content: "scan" },
    { role: "assistant", content: "**looking** at `src/a.ts`", tool_calls: [{ id: "c1", type: "function", function: { name: "read_file", arguments: '{"path":"src/a.ts"}' } }] },
    { role: "tool", content: "package a", tool_call_id: "c1" },
    { role: "assistant", content: "done" },
  ]);
  const data = selectScopeData({ kind: "agent", id: "a1" }, resumeScopeInputs(agent));
  const work = data.chat.turnViews?.[0]?.turn.work;
  assert.ok(work !== undefined);
  const narration = work.rows.filter((row) => row.narration === true).map((row) => row.target);
  assert.equal(narration.length > 0, true);
  for (const line of narration) {
    assert.doesNotMatch(line, /\*\*|`/);
  }
  const row = agentRowView(agent, T0, false);
  assert.doesNotMatch(row.title, /\*\*/);
  assert.doesNotMatch(row.step, /\*\*|`/);
});

// ---- WEB-33 group 4: the agent task board ----------------------------------

const TASK_BOARD = [
  { id: 1, key: "t1", turn: 1, title: "Inspect **the repo**", brief: "b", owner: "a1", effort: "max", targets: ["src"], depends_on: [], acceptance: "", status: "done", agent_run_id: 7, tokens: 120 },
  { id: 2, key: "t2", turn: 1, title: "Fix the retry", brief: "b", owner: "a2", effort: "low", targets: [], depends_on: ["t1"], acceptance: "", status: "running", tokens: 30 },
  { id: 3, key: "t3", turn: 1, title: "Write docs", brief: "b", owner: "a1", effort: "max", targets: [], depends_on: ["t1", "t2"], acceptance: "", status: "pending", tokens: 0 },
  { id: 4, key: "t4", turn: 1, title: "Blocked task", brief: "b", owner: "a2", effort: "low", targets: [], depends_on: ["t3"], acceptance: "", status: "blocked", tokens: 0 },
];

test("WEB-33 4 readAgentTasks tolerates missing, partial and old session data", () => {
  assert.deepEqual(readAgentTasks(undefined), []);
  assert.deepEqual(readAgentTasks(null), []);
  assert.deepEqual(readAgentTasks([null, 3, "x"]), []);
  const partial = readAgentTasks([{ title: "only a title" }, { id: 9, key: "t9", status: "weird" }]);
  assert.equal(partial.length, 2);
  assert.equal(partial[0]?.key, "1", "a row without a key gets its id");
  assert.equal(partial[0]?.status, "pending", "an unknown status never invents a new one");
  assert.equal(partial[1]?.status, "pending");
});

test("WEB-33 4 the task board rows name the owner, status, deps and tokens", () => {
  const tasks = readAgentTasks(TASK_BOARD);
  const agents = readAgentRuns([
    { agent: "a1", name: "repo-scan", turn: 1, task: "scan", status: "done", summary: "", steps: [] },
    { agent: "a2", name: "fixer", turn: 1, task: "fix", status: "running", summary: "", steps: [] },
  ]);
  const rows = agentTaskRows(tasks, agents);
  assert.equal(rows.length, 4);
  assert.equal(rows[0]?.title, "Inspect the repo", "markdown markers are stripped");
  assert.equal(rows[0]?.ownerName, "repo-scan");
  assert.equal(rows[0]?.statusLabel, "done");
  assert.equal(rows[0]?.tokens, 120);
  assert.equal(rows[1]?.dependsLabel, "after t1");
  assert.equal(rows[2]?.dependsLabel, "after t1, t2");
  assert.equal(rows[0]?.ownerAgentId, "a1", "clicking opens that agent");
  assert.equal(rows[1]?.ownerAgentId, "a2");
  assert.equal(filterAgentTaskRows(rows, "all").length, 4);
  assert.deepEqual(filterAgentTaskRows(rows, "running").map((row) => row.key), ["t2"]);
  assert.deepEqual(filterAgentTaskRows(rows, "pending").map((row) => row.key), ["t3"]);
  assert.deepEqual(filterAgentTaskRows(rows, "done").map((row) => row.key), ["t1", "t4"]);
});

test("WEB-33 4 a spawn row carries its task id and dependencies", () => {
  const session = {
    id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [],
    agent_runs: [
      { agent: "a1", name: "repo-scan", effort: "max", call_id: "c1", turn: 1, task: "scan", status: "done", model: "m", tokens_in: 120, tokens_out: 30, started_at: new Date(T0).toISOString(), duration_ms: 2000, summary: "found it", steps: [] },
    ],
    agent_tasks: TASK_BOARD,
  } as unknown as SessionDetail;
  const view = scoutSpawnView({ events: [], session, agentNames: { a1: "repo-scan" } });
  assert.equal(view.spawns.length, 1);
  assert.equal(view.spawns[0]?.taskId, "t1");
  const withDep = readAgentTasks([TASK_BOARD[2]]);
  const spawn = scoutSpawnView({ events: [], session: { ...session, agent_runs: [{ ...(session.agent_runs as unknown[])[0] as object, turn: 1 }] } as unknown as SessionDetail, agentNames: { a1: "repo-scan" } });
  assert.deepEqual(withDep[0]?.dependsOn, ["t1", "t2"]);
  assert.equal(spawnTaskFields(withDep[0] ?? null).taskId, "t3");
  assert.deepEqual(spawn.spawns[0]?.dependsOn, []);
});

test("WEB-33 4 an agent run's own additive task fields win over the board", () => {
  const agents = readAgentRuns([{ agent: "a1", name: "repo-scan", turn: 1, task: "scan", status: "done", summary: "", steps: [], task_key: "t7", depends_on: ["t5", "t6"] }]);
  assert.equal(agents[0]?.taskKey, "t7");
  assert.deepEqual(agents[0]?.dependsOn, ["t5", "t6"]);
  const tasks = readAgentTasks(TASK_BOARD);
  const match = taskForAgent(tasks, { id: "a2", name: "fixer", turn: 1 });
  assert.equal(match?.key, "t4");
});

test("WEB-33 4 a plan step shows the agent and task id from plan_progress", () => {
  let state = createLiveState(T0);
  state = reduceLive(state, { type: "plan_progress", data: { step: 1, status: "in_progress", agent: "a1", task: "t2" } }, { now: T0 + 1000 });
  assert.equal(state.planProgress[0]?.agent, "a1");
  assert.equal(state.planProgress[0]?.task, "t2");
  const view = todoView(["do it"], state.planProgress, false, T0 + 2000);
  assert.ok(view !== null);
  assert.equal(view.items[0]?.agent, "a1");
  assert.equal(view.items[0]?.task, "t2");
  // Old frames without the additive fields still render exactly as before.
  const old = reduceLive(createLiveState(T0), { type: "plan_progress", data: { step: 1, status: "done" } }, { now: T0 + 1000 });
  const oldView = todoView(["do it"], old.planProgress, false, T0 + 2000);
  assert.ok(oldView !== null);
  assert.equal(oldView.items[0]?.agent, undefined);
  assert.equal(oldView.items[0]?.task, undefined);
});
