// v0.8 SSR: the Details scout rows and the Trajectory scout lanes.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AgentLanes, AgentRows } from "../src/components/AgentsSection";
import type { AgentLane, AgentRowView } from "../src/agents";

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
