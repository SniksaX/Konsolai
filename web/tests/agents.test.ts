// v0.8 scouts in the page: the pure view model behind their steps in the
// chat. Live frames and the stored agent_runs of a reload must give the same
// agents, and a scout's frames must never reach the
// main agent's Work rows.

import test from "node:test";
import assert from "node:assert/strict";

import {
  agentRenameURL,
  agentCallView,
  agentRowView,
  agentStopURL,
  frameAgent,
  markAgentRenamed,
  markAgentStopping,
  mergeAgents,
  readAgentRuns,
  reduceAgents,
} from "../src/agents.ts";
import type { LiveAgent } from "../src/agents.ts";
import { createLiveState, reduceLive } from "../src/live.ts";

const NOW = Date.parse("2026-12-06T10:00:10Z");

function frame(type: string, data: unknown, id = "1"): unknown {
  return { version: 1, type, id, data };
}

function liveScoutFrames(): readonly unknown[] {
  return [
    frame("turn_started", { session: "s1", intent: "act", model: "main" }, "1"),
    frame("tool_started", { id: "call-scout", tool: "scout", summary: "scout 2 tasks" }, "2"),
    frame("agent_started", { agent: "a1", call_id: "call-scout", task: "find main", model: "main", started_at: "2026-12-06T10:00:00Z" }, "3"),
    frame("agent_started", { agent: "a2", call_id: "call-scout", task: "list files", model: "main", started_at: "2026-12-06T10:00:00Z" }, "4"),
    frame("tool_started", { agent: "a1", id: "c1", tool: "read_file", target: "main.go:1-3", path: "main.go", started_at: "2026-12-06T10:00:01Z" }, "5"),
    frame("tool_started", { agent: "a2", id: "c1", tool: "list_dir", target: ".", started_at: "2026-12-06T10:00:01Z" }, "6"),
    frame("tool_finished", { agent: "a1", id: "c1", name: "read_file", ok: true, duration_ns: 3_000_000 }, "7"),
    frame("tool_rejected", { agent: "a1", id: "c2", tool: "run_shell", target: "rm -f main.go", reason: "refused: not read-only" }, "8"),
    frame("tool_finished", { agent: "a2", id: "c1", name: "list_dir", ok: true, duration_ns: 1_000_000 }, "9"),
    frame("agent_ended", { agent: "a1", status: "done", summary: "main.go defines main", tokens_in: 120, tokens_out: 30, duration_ms: 2000 }, "10"),
  ];
}

test("agents: scout frames build their own rows and never reach the main Work rows", () => {
  let state = createLiveState(NOW);
  for (const f of liveScoutFrames()) {
    state = reduceLive(state, f, { now: NOW });
  }
  assert.equal(state.activity.length, 1, "only the main agent's scout call is a Work row");
  assert.equal(state.activity[0]?.tool, "scout");
  assert.equal(state.agents.length, 2);
  const [a1, a2] = state.agents;
  assert.equal(a1?.status, "done");
  assert.equal(a1?.summary, "main.go defines main");
  assert.deepEqual(
    a1?.steps.map((step) => [step.tool, step.target, step.status]),
    [
      ["read_file", "main.go:1-3", "ok"],
      ["run_shell", "rm -f main.go", "rejected"],
    ],
  );
  assert.equal(a1?.steps[0]?.durationMs, 3);
  assert.equal(a2?.status, "running");
  assert.deepEqual(a2?.steps.map((step) => step.tool), ["list_dir"]);
});

test("agents: the step stops only a running scout of a running turn, once", () => {
  let agents: readonly LiveAgent[] = [];
  for (const f of liveScoutFrames()) {
    const record = f as { type: string; data: unknown };
    agents = reduceAgents(agents, record.type, record.data, NOW);
  }
  const done = agentRowView(agents[0] as LiveAgent, true);
  assert.equal(done.canStop, false);
  assert.equal(done.statusLabel, "done");
  assert.equal(done.does, "", "its task is the message below it");
  const running = agentRowView(agents[1] as LiveAgent, true);
  assert.equal(running.canStop, true);
  assert.equal(agentRowView(agents[1] as LiveAgent, false).canStop, false, "no Stop once the turn ended");
  const stopping = markAgentStopping(agents, "a2", true);
  const row = agentRowView(stopping[1] as LiveAgent, true);
  assert.equal(row.canStop, false);
  assert.equal(row.statusLabel, "stopping");
  assert.equal(markAgentStopping(agents, "a1", true), agents, "a finished scout is not marked");
  const ended = reduceAgents(stopping, "agent_ended", { agent: "a2", status: "stopped", tokens_in: 0, tokens_out: 0, duration_ms: 500 }, NOW);
  assert.equal(ended[1]?.status, "stopped");
  assert.equal(ended[1]?.stopping, false);
});

test("agents: the sub-agents of one call are one step that says how far they are", () => {
  const one = (status: string, name = "x"): LiveAgent => ({ id: "a1", name, status }) as LiveAgent;
  const view = (...agents: LiveAgent[]): readonly string[] => {
    const call = agentCallView(agents);
    return [call.label, call.names, call.status, call.side];
  };
  assert.deepEqual(view(one("done", "loader"), one("running", "")), ["2 sub-agents read the code", "loader, a1", "running", "1 of 2 done"]);
  assert.deepEqual(view(one("running")), ["1 sub-agent read the code", "x", "running", "running"]);
  assert.deepEqual(view(one("done"), one("done")).slice(2), ["done", ""]);
  assert.deepEqual(view(one("failed"), one("done"), one("stopped")).slice(2), ["partial", "1 failed, 1 stopped"]);
  assert.deepEqual(view(one("failed"), one("failed")).slice(2), ["failed", "2 failed"]);
  assert.deepEqual(view(one("stopped")).slice(2), ["stopped", "stopped"]);
});

test("agents: a reload rebuilds the same agents as the live turn", () => {
  let live: readonly LiveAgent[] = [];
  for (const f of liveScoutFrames()) {
    const record = f as { type: string; data: unknown };
    live = reduceAgents(live, record.type, record.data, NOW);
  }
  // The session detail's agent_runs as the server sends them.
  const stored = readAgentRuns([
    {
      agent: "a1", call_id: "call-scout", turn: 1, task: "find main", status: "done", model: "main",
      tokens_in: 120, tokens_out: 30, started_at: "2026-12-06T10:00:00Z", ended_at: "2026-12-06T10:00:02Z", duration_ms: 2000,
      summary: "main.go defines main",
      steps: [
        { call_id: "c1", tool: "read_file", target: "main.go:1-3", path: "main.go", arguments: "{}", ok: true, result_preview: "package main" },
        { call_id: "c2", tool: "run_shell", target: "rm -f main.go", arguments: "{}", ok: false, result_preview: "error: refused: not read-only" },
      ],
    },
    { agent: "a2", call_id: "call-scout", turn: 1, task: "list files", status: "done", model: "main", tokens_in: 1, tokens_out: 1,
      started_at: "2026-12-06T10:00:00Z", ended_at: null, duration_ms: null, summary: "",
      steps: [{ call_id: "c1", tool: "list_dir", target: ".", arguments: "{}", ok: true, result_preview: "main.go" }] },
  ]);
  const shape = (agents: readonly LiveAgent[]) =>
    agents.map((agent) => ({ id: agent.id, task: agent.task, steps: agent.steps.map((step) => [step.tool, step.target, step.path]) }));
  assert.deepEqual(shape(stored), shape(live));
  // The live scouts of the running turn replace their stored rows once.
  assert.equal(mergeAgents(stored, live).length, 2);
  assert.equal(mergeAgents(stored, []), stored);
});

test("agents: malformed frames and rows are ignored", () => {
  assert.equal(frameAgent({ agent: "../x" }), "");
  assert.equal(frameAgent({ agent: "a12" }), "a12");
  assert.equal(frameAgent(null), "");
  const empty: readonly LiveAgent[] = [];
  assert.equal(reduceAgents(empty, "tool_started", { agent: "<b>", id: "c1" }, NOW), empty);
  assert.equal(reduceAgents(empty, "tool_started", { agent: "a1" }, NOW), empty, "a step needs an id");
  const odd = reduceAgents(empty, "agent_ended", { agent: "a1", status: "exploded" }, NOW);
  assert.equal(odd[0]?.status, "failed", "an unknown status is never a free CSS class");
  assert.deepEqual(readAgentRuns([null, 3, { agent: "zz" }, "x"]), []);
  assert.deepEqual(readAgentRuns(undefined), []);
  // A frame without an agent id is the main agent's: the reducer keeps it there.
  let state = createLiveState(NOW);
  state = reduceLive(state, frame("tool_started", { id: "m1", tool: "read_file" }), { now: NOW });
  assert.equal(state.agents.length, 0);
  assert.equal(state.activity.length, 1);
});

test("agents: the stop route escapes its ids", () => {
  assert.equal(agentStopURL("t 1", "a1"), "/api/turns/t%201/agents/a1/cancel");
});

test("agents v0.9.0: the name from the frames shows on the step, and a rename updates it", () => {
  let agents: readonly LiveAgent[] = [];
  agents = reduceAgents(agents, "agent_started", { agent: "a1", name: "config-loader", task: "find the config loader", started_at: "2026-12-06T10:00:00Z" }, NOW);
  agents = reduceAgents(agents, "agent_started", { agent: "a2", task: "x" }, NOW);
  assert.equal(agents[0]?.name, "config-loader");
  assert.equal(agents[1]?.name, "");
  const row = agentRowView(agents[0] as LiveAgent, true);
  assert.equal(row.name, "config-loader");
  assert.equal(row.canRename, true);
  assert.equal(agentRowView(agents[0] as LiveAgent, false).canRename, false);
  agents = markAgentRenamed(agents, "a1", "reader");
  assert.equal(agents[0]?.name, "reader");
  assert.equal(markAgentRenamed(agents, "a9", "x"), agents);
  // agent_ended carries the current name; a frame without one keeps it.
  agents = reduceAgents(agents, "agent_ended", { agent: "a1", name: "loader", status: "done" }, NOW);
  assert.equal(agents[0]?.name, "loader");
  agents = reduceAgents(agents, "agent_ended", { agent: "a2", status: "done" }, NOW);
  assert.equal(agents[1]?.name, "");
  assert.equal(agentRenameURL("t/1", "a1"), "/api/turns/t%2F1/agents/a1/rename");
});
