// v0.9.0: the agents in the chat and in the trajectory.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";

const NOW = Date.parse("2026-12-09T12:00:00Z");
const NOW_ISO = new Date(NOW).toISOString();

function props(extra: Record<string, unknown>): ChatViewProps {
  return {
    bootstrap: { version: "v1", app: "0.9.0", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
    session: { id: "s1", title: "t", status: "done", messages: [{ seq: 1, role: "user", content: "look around", html: null, tool_calls: null, tool_call_id: null, cwd: null }], turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 1, model: "m", actions: 0, files_changed: 0 }] },
    loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
    turnActive: false, history: "saved", now: NOW,
    onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
    ...extra,
  } as unknown as ChatViewProps;
}

// ---------------------------------------------------------------------------
// v0.9.0 group 3: the agents of a turn.
// ---------------------------------------------------------------------------

import { TrajectoryView } from "../src/components/TrajectoryView";
import { beginTurn, createLiveState, reduceLive } from "../src/live";
import type { LiveState } from "../src/live";

function liveAgents(): LiveState {
  let state = reduceLive(beginTurn("s1", NOW), { type: "turn_started", data: { session: "s1" } }, { now: NOW });
  const frames = [
    { type: "agent_started", data: { agent: "a1", name: "repo-scan", task: "scan the repo", effort: "max", started_at: NOW_ISO } },
    { type: "reasoning_delta", data: { agent: "a1", delta: "reading the module file" } },
    { type: "model_call", data: { agent: "a1", model: "m", prompt_tokens: 1200, completion_tokens: 300 } },
    { type: "tool_started", data: { agent: "a1", id: "c1", tool: "run_shell", summary: "go list ./...", description: "List the packages", target: "go list ./..." } },
    { type: "tool_output", data: { agent: "a1", id: "c1", delta: "example/internal/app\n" } },
    { type: "agent_started", data: { agent: "a2", name: "deps-check", task: "check deps" } },
    { type: "agent_ended", data: { agent: "a2", status: "done", summary: "no drift" } },
  ];
  frames.forEach((frame, index) => {
    state = reduceLive(state, frame, { now: NOW + (index + 1) * 1000 });
  });
  return state;
}

test("v0.9.0 the lead's chat lists the turn's agents as steps", () => {
  const state = liveAgents();
  const html = renderToString(React.createElement(ChatView, props({ live: state, turnActive: true, agents: state.agents, onOpenAgent: () => undefined, onStopAgent: () => undefined, onRenameAgent: () => undefined })));
  assert.match(html, /data-agent-id="a1"[\s\S]*>repo-scan<[\s\S]*>List the packages<[\s\S]*>running</);
  assert.match(html, /data-agent-id="a2"[\s\S]*>deps-check<[\s\S]*>check deps<[\s\S]*>done</);
  for (const label of ["Open repo-scan", "Stop repo-scan", "Rename repo-scan"]) {
    assert.ok(html.includes(`aria-label="${label}"`), label);
  }
  assert.doesNotMatch(html, /aria-label="Stop deps-check"/, "a finished agent has no Stop");
  assert.doesNotMatch(html, /1\.5k/, "no tokens in the chat");
  assert.doesNotMatch(html, /style=/, "no inline style under the strict CSP");
  const quiet = renderToString(React.createElement(ChatView, props({ live: createLiveState(NOW) })));
  assert.doesNotMatch(quiet, /data-agent-id/);
});

test("v0.9.0 the Trajectory has an agent filter when events carry an agent", () => {
  const events = [
    { id: "m2", kind: "ASSISTANT", lane: "model", summary: "lead call", detail: null, start: null, duration_ms: null, tokens: null, result: null, turn: 1, step: 1 },
    { id: "c3", kind: "ASSISTANT", lane: "model", summary: "scout call", detail: null, start: null, duration_ms: null, tokens: null, result: null, turn: 1, step: 1, agent: "a1" },
  ];
  const html = renderToString(React.createElement(TrajectoryView, {
    trajectory: { events }, session: null, loading: false, error: null, onRefresh: () => undefined, onBackToChat: () => undefined, agentNames: { a1: "repo-scan" },
  } as unknown as Parameters<typeof TrajectoryView>[0]));
  assert.match(html, /aria-label="Agent"/);
  assert.match(html, /<option value="lead"[^>]*>Lead</);
  assert.match(html, /repo-scan \(a1\)/);
  const filtered = renderToString(React.createElement(TrajectoryView, {
    trajectory: { events }, session: null, loading: false, error: null, onRefresh: () => undefined, onBackToChat: () => undefined,
    initialFilters: { minDurationMs: 0, turn: null, calls: "all", subcallsOnly: false, search: "", agent: "lead" },
  } as unknown as Parameters<typeof TrajectoryView>[0]));
  assert.match(filtered, /lead call/);
  assert.doesNotMatch(filtered, /event-row__summary[^>]*>scout call/);
  const plain = renderToString(React.createElement(TrajectoryView, {
    trajectory: { events: [events[0]] }, session: null, loading: false, error: null, onRefresh: () => undefined, onBackToChat: () => undefined,
  } as unknown as Parameters<typeof TrajectoryView>[0]));
  assert.doesNotMatch(plain, /aria-label="Agent"/);
});
