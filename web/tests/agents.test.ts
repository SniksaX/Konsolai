// v0.8 scouts in the page: the pure view model behind the Details agent rows
// and the Trajectory lanes. Live frames and the stored agent_runs of a reload
// must give the same rows and lanes, and a scout's frames must never reach the
// main agent's Work rows.

import test from "node:test";
import assert from "node:assert/strict";

import {
  agentLanes,
  agentRenameURL,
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
  assert.equal(state.liveActions, 1);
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

test("agents: the Details row stops only a running scout of a running turn, once", () => {
  let agents: readonly LiveAgent[] = [];
  for (const f of liveScoutFrames()) {
    const record = f as { type: string; data: unknown };
    agents = reduceAgents(agents, record.type, record.data, NOW);
  }
  const done = agentRowView(agents[0] as LiveAgent, NOW, true);
  assert.equal(done.canStop, false);
  assert.equal(done.statusLabel, "done");
  assert.equal(done.elapsedMs, 2000);
  assert.equal(done.tokens, 150);
  const running = agentRowView(agents[1] as LiveAgent, NOW, true);
  assert.equal(running.canStop, true);
  assert.equal(running.elapsedMs, 10_000);
  assert.equal(agentRowView(agents[1] as LiveAgent, NOW, false).canStop, false, "no Stop once the turn ended");
  const stopping = markAgentStopping(agents, "a2", true);
  const row = agentRowView(stopping[1] as LiveAgent, NOW, true);
  assert.equal(row.canStop, false);
  assert.equal(row.statusLabel, "stopping");
  assert.equal(markAgentStopping(agents, "a1", true), agents, "a finished scout is not marked");
  const ended = reduceAgents(stopping, "agent_ended", { agent: "a2", status: "stopped", tokens_in: 0, tokens_out: 0, duration_ms: 500 }, NOW);
  assert.equal(ended[1]?.status, "stopped");
  assert.equal(ended[1]?.stopping, false);
});

test("agents: a reload rebuilds the same lanes as the live turn", () => {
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
    agentLanes(agents).map((lane) => ({ id: lane.id, label: lane.label, steps: lane.steps.map((step) => [step.tool, step.target, step.path]) }));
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

test("agents v0.9.0: the name from the frames shows on the row and lane, and a rename updates it", () => {
  let agents: readonly LiveAgent[] = [];
  agents = reduceAgents(agents, "agent_started", { agent: "a1", name: "config-loader", task: "find the config loader", started_at: "2026-12-06T10:00:00Z" }, NOW);
  agents = reduceAgents(agents, "agent_started", { agent: "a2", task: "x" }, NOW);
  assert.equal(agents[0]?.name, "config-loader");
  assert.equal(agents[1]?.name, "");
  const row = agentRowView(agents[0] as LiveAgent, NOW, true);
  assert.equal(row.name, "config-loader");
  assert.equal(row.canRename, true);
  assert.equal(agentRowView(agents[0] as LiveAgent, NOW, false).canRename, false);
  assert.equal(agentLanes(agents)[0]?.label, "config-loader · find the config loader");
  assert.equal(agentLanes(agents)[1]?.label, "a2 · x");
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
