// v0.9.0 agents panel: an agent's model_call, tool_output and reasoning frames
// reach its row and its own view, the Trajectory has an agent filter, and the
// lead's chat has a compact row per spawned agent.

import test from "node:test";
import assert from "node:assert/strict";

import { agentChatRow, agentChatText, agentRowView, readAgentRuns } from "../src/agents.ts";
import { agentAnswerView } from "../src/conversation.ts";
import { beginTurn, liveAgentTrajectory, reduceLive } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { agentFilterOptions, filterEvents, DEFAULT_TRAJECTORY_FILTERS, readTrajectoryEvent } from "../src/trajectory.ts";
import type { TrajectoryEvent } from "../src/types.ts";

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
