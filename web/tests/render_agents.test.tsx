// v0.8 SSR: the Details scout rows and the Trajectory scout lanes.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AgentLanes, AgentRows } from "../src/components/AgentsSection";
import { AgentView } from "../src/components/AgentView";
import { readAgentRuns } from "../src/agents";
import type { AgentLane, AgentRowView } from "../src/agents";
import type { TrajectoryEvent, TrajectoryResponse } from "../src/types";

const T0 = Date.parse("2026-12-09T10:00:00Z");

const ROWS: readonly AgentRowView[] = [
  { id: "a1", name: "", title: "find main", status: "done", statusLabel: "done", elapsedMs: 2000, tokens: 150, steps: 2, canStop: false, stopping: false, canRename: false, effort: "", step: "" },
  { id: "a2", name: "", title: "list files", status: "running", statusLabel: "running", elapsedMs: 900, tokens: 0, steps: 1, canStop: true, stopping: false, canRename: false, effort: "", step: "" },
];

test("v0.8 AgentRows: one row per scout, Stop only on the running one", () => {
  const html = renderToString(React.createElement(AgentRows, { rows: ROWS, onStop: () => {} }));
  assert.match(html, /data-agent-id="a1"/);
  assert.match(html, /data-agent-id="a2"/);
  assert.match(html, /find main/);
  assert.match(html, /150 tokens/);
  assert.equal((html.match(/agent-row__stop/g) ?? []).length, 1);
  assert.match(html, /aria-label="Stop scout a2"/);
  assert.match(html, /agent-row--running/);
});

test("v0.8 AgentRows: nothing renders without scouts", () => {
  assert.equal(renderToString(React.createElement(AgentRows, { rows: [], onStop: () => {} })), "");
});

test("v0.8 AgentLanes: steps in order with their outcome", () => {
  const lanes: readonly AgentLane[] = [
    {
      id: "a1",
      label: "a1 · find main",
      status: "done",
      summary: "main.go defines main",
      steps: [
        { id: "c1", tool: "read_file", target: "main.go", path: "main.go", status: "ok", startedAtMs: null, durationMs: null, result: "" },
        { id: "c2", tool: "run_shell", target: "rm -f main.go", path: "", status: "rejected", startedAtMs: null, durationMs: null, result: "refused" },
      ],
    },
  ];
  const html = renderToString(React.createElement(AgentLanes, { lanes }));
  assert.ok(html.indexOf("read_file") < html.indexOf("run_shell"));
  assert.match(html, /agent-step--rejected/);
  assert.match(html, /main.go defines main/);
  assert.doesNotMatch(html, /style=/, "no inline style under the strict CSP");
});

test("v0.9.0 AgentRows: the name shows next to the id, Rename only while the turn runs", () => {
  const rows: readonly AgentRowView[] = [
    { ...(ROWS[0] as AgentRowView), name: "main-finder", canRename: true },
    { ...(ROWS[1] as AgentRowView), canRename: false },
  ];
  const html = renderToString(React.createElement(AgentRows, { rows, onStop: () => {}, onRename: () => {} }));
  assert.match(html, /agent-row__name[^>]*>main-finder</);
  assert.equal((html.match(/agent-row__name/g) ?? []).length, 1);
  assert.equal((html.match(/agent-row__rename/g) ?? []).length, 1);
  assert.match(html, /aria-label="Rename scout a1"/);
  // Without a rename handler there is no Rename button.
  const plain = renderToString(React.createElement(AgentRows, { rows, onStop: () => {} }));
  assert.doesNotMatch(plain, /agent-row__rename/);
  assert.doesNotMatch(html, /style=/, "no inline style under the strict CSP");
});

// ---- WEB-33 agents-3b B: an older/finished agent's own Work view -------------

/** The current server's reloaded run: its steps carry the tool call (full
 *  arguments) and the result preview, so the page rebuilds Work rows. */
function storedRun(steps: unknown[]): ReturnType<typeof readAgentRuns>[number] {
  const runs = readAgentRuns([
    {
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
      steps,
    },
  ]);
  const agent = runs[0];
  assert.ok(agent !== undefined);
  return agent;
}

const STORED_STEPS = [
  {
    call_id: "c1",
    tool: "read_file",
    target: "src/a.ts",
    path: "src/a.ts",
    arguments: JSON.stringify({ path: "src/a.ts", description: "Read the retry helper" }),
    ok: true,
    result_preview: "package a",
  },
  {
    call_id: "c2",
    tool: "run_shell",
    target: `bun -e 'import { x } from "./a.ts"'`,
    path: "",
    arguments: JSON.stringify({ cmd: `bun -e 'import { x } from "./a.ts"'`, description: "Run the inline import" }),
    ok: false,
    result_preview: "exit_code: 1",
  },
];

test("WEB-33 agents-3b: a stored agent with no live state renders the Work rows, not AgentLanes", () => {
  const agent = storedRun(STORED_STEPS);
  const html = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  assert.match(html, /class="work-row /, "the v0.8.3 Work rows render");
  assert.match(html, /Read the retry helper/, "the model's description is the row label");
  assert.match(html, /Run the inline import/);
  assert.match(html, /src\/a\.ts/);
  assert.doesNotMatch(html, /agent-lane__steps/, "the reduced lane list is not what the old agent shows");
  assert.equal(html.split("src/a.ts has the helper").length - 1, 1, "the final summary appears once");
});

test("WEB-33 agents-3b: an old agent row without transcript data still renders its lane list", () => {
  const agent = storedRun([]);
  const html = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  assert.match(html, /class="agent-lanes"/);
  assert.match(html, /No tool steps/);
  assert.doesNotMatch(html, /class="work-row /);
});

test("WEB-33 agents-3b: Chat and Trajectory tabs, with the agent filter preset", () => {
  const agent = storedRun(STORED_STEPS);
  const events: readonly TrajectoryEvent[] = [
    {
      id: "a1:tool-1",
      kind: "TOOL",
      lane: "tools",
      summary: "read_file src/a.ts",
      detail: null,
      start: new Date(T0).toISOString(),
      duration_ms: 200,
      tokens: null,
      result: "ok",
      agent: "a1",
      description: "Read the retry helper",
    },
  ];
  const trajectory: TrajectoryResponse = { events, total_count: events.length };
  const chat = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  assert.match(chat, /role="tablist" aria-label="Agent views"/);
  assert.match(chat, />\s*Chat\s*</);
  assert.match(chat, />\s*Trajectory\s*</);
  assert.match(chat, /class="tab tab--active"[^>]*role="tab"[^>]*aria-selected="true"[^>]*>\s*Chat/);
  assert.doesNotMatch(chat, /trajectory__main/, "Chat does not render the trajectory");

  const traj = renderToString(
    React.createElement(AgentView, {
      agent,
      live: null,
      now: T0 + 5000,
      onBack: () => {},
      trajectory,
      agentNames: { a1: "repo-scan" },
      initialTab: "trajectory",
    }),
  );
  assert.match(traj, /trajectory__main/, "the Trajectory tab renders the trajectory view");
  assert.match(traj, /class="tab tab--active"[^>]*role="tab"[^>]*aria-selected="true"[^>]*>\s*Trajectory/);
  // The existing agent filter opens preset to this agent.
  assert.match(traj, /value="a1"[^>]*selected/);
  assert.match(traj, /repo-scan \(a1\)/);
  assert.doesNotMatch(traj, /src\/a\.ts has the helper/, "the summary stays on Chat only");
});
