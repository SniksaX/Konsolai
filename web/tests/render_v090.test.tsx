// v0.9.0: the effort preset in the composer and the status line.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { StatusBar } from "../src/components/StatusBar";
import { statusView } from "../src/status";

const NOW = Date.parse("2026-12-09T12:00:00Z");
const NOW_ISO = new Date(NOW).toISOString();

function props(extra: Record<string, unknown>): ChatViewProps {
  return {
    bootstrap: { version: "v1", app: "0.9.0", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
    session: { id: "s1", title: "t", status: "done", messages: [], turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 1, model: "m", actions: 0, files_changed: 0 }] },
    loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
    turnActive: false, history: "saved", now: NOW,
    onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
    ...extra,
  } as unknown as ChatViewProps;
}

test("v0.9.0 the composer has an Effort select next to Approval and the status line shows the effort", () => {
  const html = renderToString(React.createElement(ChatView, props({ effort: "max", onEffortChange: () => undefined })));
  const approval = html.indexOf("<span>Approval</span>");
  const effort = html.indexOf("<span>Effort</span>");
  assert.ok(approval > 0 && effort > approval, "Effort follows Approval");
  assert.match(html, /<option value="low">Low<\/option><option value="medium">Medium<\/option><option value="max"[^>]*>Max<\/option>/);
  assert.match(html, /status-bar__effort[^>]*>effort <!-- -->max</);
  assert.doesNotMatch(html, / style="/);
});

test("v0.9.0 without an effort handler the composer and status line are as before", () => {
  const html = renderToString(React.createElement(ChatView, props({})));
  assert.doesNotMatch(html, /<span>Effort<\/span>/);
  assert.doesNotMatch(html, /status-bar__effort/);
  const bar = renderToString(React.createElement(StatusBar, { view: statusView([{ turn: 1, model_calls: 1, prompt_tokens: 10, completion_tokens: 2 } as never], null, false) }));
  assert.doesNotMatch(bar, /effort/);
});

// ---------------------------------------------------------------------------
// v0.9.0 group 3: the agents panel, the agent's own view and the chat row.
// ---------------------------------------------------------------------------

import { AgentChatLine, AgentRowItem, AgentRows } from "../src/components/AgentsSection";
import { AgentView } from "../src/components/AgentView";
import { RightPanel } from "../src/components/RightPanel";
import { TrajectoryView } from "../src/components/TrajectoryView";
import { agentChatRow, agentRowView } from "../src/agents";
import type { AgentRowView, LiveAgent } from "../src/agents";
import { beginTurn, createLiveState, reduceLive } from "../src/live";
import type { LiveState } from "../src/live";

type AnyElement = React.ReactElement<Record<string, unknown>>;

/** findAll walks a rendered element tree (host elements only) for a match. */
function findAll(node: unknown, match: (element: AnyElement) => boolean, out: AnyElement[] = []): AnyElement[] {
  if (Array.isArray(node)) {
    node.forEach((child) => findAll(child, match, out));
    return out;
  }
  if (!React.isValidElement(node)) {
    return out;
  }
  const element = node as AnyElement;
  if (match(element)) {
    out.push(element);
  }
  findAll(element.props["children"], match, out);
  return out;
}

function byLabel(label: string): (element: AnyElement) => boolean {
  return (element) => element.props["aria-label"] === label;
}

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

test("v0.9.0 the Agents section: name, effort, status, current step, live tokens, elapsed, Stop, rename", () => {
  const state = liveAgents();
  const rows = state.agents.map((agent) => agentRowView(agent, NOW + 10_000, true));
  const html = renderToString(React.createElement(RightPanel, {
    open: true, plan: null, live: state, views: [], onFocus: () => undefined, onStop: () => undefined, onClose: () => undefined,
    agents: rows, onStopAgent: () => undefined, onRenameAgent: () => undefined, onOpenAgent: () => undefined,
  } as unknown as Parameters<typeof RightPanel>[0]));
  assert.match(html, /id="right-panel-agents"[^>]*>Agents</);
  assert.match(html, /agent-popover-row/);
  assert.match(html, /agent-popover-row__name[^>]*>repo-scan</);
  assert.match(html, /List the packages/);
  assert.match(html, /1\.5k/);
  assert.match(html, /agent-dot--running/);
  assert.match(html, /aria-label="Stop agent repo-scan"/);
  assert.match(html, /aria-label="Rename agent repo-scan"/);
  assert.match(html, /data-agent-id="a1"/);
  assert.doesNotMatch(html, /aria-label="Stop agent deps-check"/, "a finished agent has no Stop");
  assert.doesNotMatch(html, /style=/, "no inline style under the strict CSP");
});

test("v0.9.0 Stop and rename from the panel call the handlers with the agent", () => {
  const row: AgentRowView = { id: "a1", name: "repo-scan", title: "scan", effort: "max", step: "List", status: "running", statusLabel: "running", elapsedMs: 1000, tokens: 10, steps: 1, canStop: true, stopping: false, canRename: true };
  const calls: string[] = [];
  const base = {
    row, draft: "", onStop: (id: string) => calls.push(`stop:${id}`), onRename: (name: string) => calls.push(`rename:${name}`),
    onOpen: (id: string) => calls.push(`open:${id}`), onEdit: (on: boolean) => calls.push(`edit:${on}`), onDraft: () => undefined,
  };
  const closed = AgentRowItem({ ...base, editing: false });
  (findAll(closed, byLabel("Stop scout a1"))[0]?.props["onClick"] as () => void)();
  (findAll(closed, byLabel("Rename scout a1"))[0]?.props["onClick"] as () => void)();
  (findAll(closed, byLabel("Open agent repo-scan"))[0]?.props["onClick"] as () => void)();
  const open = AgentRowItem({ ...base, editing: true, draft: "  scanner  " });
  const input = findAll(open, byLabel("New name for scout a1"))[0];
  assert.ok(input !== undefined, "the inline editor is open");
  (input.props["onKeyDown"] as (event: unknown) => void)({ key: "Enter", preventDefault: () => undefined });
  assert.deepEqual(calls, ["stop:a1", "edit:true", "open:a1", "rename:scanner", "edit:false"]);
  // AgentRows wires the row's rename to the panel handler with the id.
  const html = renderToString(React.createElement(AgentRows, { rows: [row], onStop: () => undefined, onRename: () => undefined }));
  assert.match(html, /aria-label="Rename scout a1"/);
});

test("v0.9.0 the agent's own view shows its rows, Thinking and command output, and goes back to the lead", () => {
  const state = liveAgents();
  const agent = state.agents[0] as LiveAgent;
  const sub = state.agentLive["a1"] ?? null;
  const html = renderToString(React.createElement(AgentView, { agent, live: sub, now: NOW + 10_000, onBack: () => undefined, onStop: () => undefined }));
  assert.match(html, /Back to lead/);
  assert.match(html, /repo-scan/);
  assert.match(html, /List the packages/);
  assert.match(html, /Thinking/);
  assert.match(html, /Show the output of/, "the command row carries the agent's live output, behind its toggle as on the lead's rows");
  assert.doesNotMatch(html, /deps-check/, "only this agent's activity");
  const calls: string[] = [];
  const tree = AgentView({ agent, live: sub, now: NOW, onBack: () => calls.push("back"), onStop: (id: string) => calls.push(`stop:${id}`) });
  (findAll(tree, (element) => element.props["className"] === "button button--ghost agent-view__back")[0]?.props["onClick"] as () => void)();
  (findAll(tree, byLabel("Stop agent repo-scan"))[0]?.props["onClick"] as () => void)();
  assert.deepEqual(calls, ["back", "stop:a1"]);
  // A stored run (no live state) shows the same Work rows, not the lane list.
  const stored = renderToString(React.createElement(AgentView, { agent: { ...agent, status: "done" }, live: null, now: NOW, onBack: () => undefined }));
  // A stored run uses the lead TurnView body (collapsed finished Work card),
  // never the reduced lane list.
  assert.match(stored, /class="turn/);
  assert.match(stored, /class="work/);
  assert.doesNotMatch(stored, /agent-lane__steps/);
  assert.doesNotMatch(stored, /Stop agent/);
});

test("v0.9.0 the lead's chat shows one compact clickable row for the turn's agents", () => {
  const state = liveAgents();
  const html = renderToString(React.createElement(ChatView, props({ live: state, turnActive: true, agents: state.agents, onOpenAgent: () => undefined })));
  assert.match(html, /2 agents:/);
  assert.match(html, /data-agent-id="a1"[^>]*>repo-scan running</);
  assert.match(html, /data-agent-id="a2"[^>]*>deps-check done</);
  const opened: string[] = [];
  const row = agentChatRow(state.agents);
  assert.ok(row !== null);
  const tree = AgentChatLine({ row, onOpen: (id: string) => opened.push(id) });
  findAll(tree, (element) => element.props["data-agent-id"] === "a2").forEach((element) => (element.props["onClick"] as () => void)());
  assert.deepEqual(opened, ["a2"]);
  const quiet = renderToString(React.createElement(ChatView, props({ live: createLiveState(NOW) })));
  assert.doesNotMatch(quiet, /agent-chat-line/);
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
