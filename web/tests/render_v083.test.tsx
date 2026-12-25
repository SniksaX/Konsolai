// v0.8.3: the clean transcript, the to-do panel and the status line.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { TodoPanel } from "../src/components/TodoPanel";
import { StatusBar, fillBucket } from "../src/components/StatusBar";
import { statusView } from "../src/status";
import { todoView } from "../src/todo";
import { TrajectoryView } from "../src/components/TrajectoryView";
import { buildConversation } from "../src/conversation";
import { beginTurn, reduceLive } from "../src/live";
import { readTrajectoryEvent } from "../src/trajectory";
import type { SessionDetail } from "../src/types";

const NOW = Date.parse("2026-12-08T12:00:00Z");
const NOW_ISO = new Date(NOW).toISOString();

function session(actions: readonly Record<string, unknown>[]): SessionDetail {
  return {
    id: "s1",
    title: "v0.8.3",
    status: "finished",
    created_at: NOW_ISO,
    updated_at: NOW_ISO,
    messages: [
      { seq: 1, role: "user", content: "look around", html: null, tool_calls: null, tool_call_id: null, cwd: "/work/app" },
      { seq: 9, role: "assistant", content: "done", html: "<p>done</p>", tool_calls: null, tool_call_id: null, cwd: null },
    ],
    actions,
    file_changes: [],
    turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 2, model: "m", actions: actions.length, files_changed: 0 }],
  } as unknown as SessionDetail;
}

function action(seq: number, tool: string, extra: Record<string, unknown> = {}): Record<string, unknown> {
  return { seq, call_id: `c${seq}`, tool, kind: "readonly", decision: "auto", is_error: false, duration_ms: 20, output: "ok", started_at: NOW_ISO, ...extra };
}

function workHTML(detail: SessionDetail): string {
  const [turn] = buildConversation({ session: detail, turnActive: false, now: NOW });
  assert.ok(turn);
  return renderToString(
    React.createElement(WorkCard, { view: turn.work, files: turn.files, commands: turn.commands, notes: [], defaultOpen: true }),
  );
}

// --- group 1: the call description --------------------------------------

test("v0.8.3 a stored row shows the call's description, a row without one keeps verb and target", () => {
  const html = workHTML(
    session([
      action(3, "list_dir", { target: ".", command: ".", description: "Inspect repo layout" }),
      action(5, "read_file", { target: "go.mod", command: "go.mod", path: "go.mod" }),
    ]),
  );
  assert.match(html, /class="work-row__desc"[^>]*>Inspect repo layout</);
  assert.match(html, />Read</);
  assert.match(html, /go\.mod/);
  assert.equal((html.match(/work-row__desc/g) ?? []).length, 1);
});

test("v0.8.3 a live tool_started frame carries the description to the row and the live Trajectory", () => {
  let state = beginTurn("s1", NOW);
  state = reduceLive(state, { id: "1", type: "tool_started", data: { id: "t1", tool: "list_dir", summary: "list .", target: ".", description: "Inspect repo layout" } }, { now: NOW });
  assert.equal(state.activity[0]?.description, "Inspect repo layout");
  const event = state.trajectory.find((item) => item.id === "live-tool-t1");
  assert.equal(event?.description, "Inspect repo layout");
  const plain = reduceLive(beginTurn("s1", NOW), { id: "1", type: "tool_started", data: { id: "t2", tool: "list_dir", target: "." } }, { now: NOW });
  assert.equal(plain.activity[0]?.description, undefined);
});

test("v0.8.3 the Trajectory row shows the description and falls back to the summary", () => {
  const described = readTrajectoryEvent({ id: "a1", kind: "TOOL", lane: "tools", summary: "list_dir .", description: "Inspect repo layout" }, 0);
  const plain = readTrajectoryEvent({ id: "a2", kind: "TOOL", lane: "tools", summary: "read_file go.mod" }, 1);
  assert.equal(described?.description, "Inspect repo layout");
  assert.equal(plain?.description, undefined);
  const html = renderToString(
    React.createElement(TrajectoryView, {
      trajectory: { events: [described, plain] },
      session: session([]),
      loading: false,
      error: null,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
      initialSelectedId: "a1",
    } as never),
  );
  assert.match(html, /class="event-row__summary"[^>]*>Inspect repo layout</);
  assert.match(html, /class="event-row__summary"[^>]*>read_file go\.mod</);
  assert.match(html, /Description/);
});

// --- group 2: the clean web transcript -----------------------------------

function withTurnStats(detail: SessionDetail, extra: Record<string, unknown>): SessionDetail {
  const turns = (detail as unknown as { turns: Record<string, unknown>[] }).turns.map((turn) => ({ ...turn, ...extra }));
  return { ...detail, turns } as unknown as SessionDetail;
}

test("v0.8.3 a failed step opens itself and the turn header offers Jump to error", () => {
  const html = workHTML(
    session([
      action(3, "read_file", { target: "go.mod", command: "go.mod", path: "go.mod" }),
      action(5, "run_shell", { kind: "mutating", target: "go test ./...", command: "go test ./...", exit_code: 1, is_error: true, output: "FAIL pkg" }),
    ]),
  );
  assert.match(html, /class="work__head"/);
  assert.match(html, /work__jump[^>]*>.*Jump to error</);
  assert.match(html, /aria-expanded="true" aria-label="Hide the output of go test \.\/\.\.\."/);
  assert.match(html, /class="collapsible__body work-row__detail">FAIL pkg</);
  const clean = workHTML(session([action(3, "read_file", { target: "go.mod", command: "go.mod" })]));
  assert.doesNotMatch(clean, /Jump to error/);
});

test("v0.8.3 a command row has the status mark, folder chip, command with Copy, exit code and duration", () => {
  const html = workHTML(
    session([
      action(4, "run_shell", { target: "npm test", command: "npm test", exit_code: 0, duration_ms: 1500, args: { command: "npm test", cwd: "web" }, cwd: "web" }),
    ]),
  );
  assert.match(html, /<svg class="glyph glyph--ok"[^>]*role="img" aria-label="done"/);
  assert.match(html, /class="work-row__cwd" title="Ran in web">.*web<\/span>/);
  assert.match(html, /<code class="work-row__command"><span class="work-row__target">npm test<\/span><\/code>/);
  assert.match(html, /aria-label="Copy command"/);
  assert.match(html, /class="work-row__meta">1\.5s</);
  assert.match(html, /work-row__chip--ok">exit 0</);
});

test("v0.8.3 consecutive reads render as one group line that opens to each row", () => {
  const html = workHTML(
    session([
      action(3, "read_file", { target: "a.go", command: "a.go" }),
      action(4, "read_file", { target: "b.go", command: "b.go" }),
      action(5, "read_file", { target: "c.go", command: "c.go" }),
      action(6, "read_file", { target: "d.go", command: "d.go" }),
    ]),
  );
  assert.match(html, /class="work-row__verb work-group__label">Read 4 files</);
  assert.match(html, /work-group__names">a\.go, b\.go, c\.go, d\.go</);
  assert.match(html, /aria-expanded="false" aria-label="Show: Read 4 files"/);
  assert.match(html, /data-row-nav=""/);
});

test("v0.8.3 the turn's 429 waits are one collapsed row in the chat", () => {
  const detail = withTurnStats(session([action(3, "read_file", { target: "go.mod", command: "go.mod" })]), {
    rate_limits: [
      { attempt: 1, retry_after_s: 2, waited_ms: 2000 },
      { attempt: 2, retry_after_s: 0, waited_ms: 1000 },
    ],
  });
  const html = workHTML(detail);
  assert.match(html, /<details class="work-limits"><summary class="work-limits__summary">.*Rate limited 2× · waited 3\.0s/);
  assert.match(html, /429 · attempt 1 · Retry-After 2 s/);
  assert.doesNotMatch(workHTML(session([action(3, "read_file", { target: "go.mod", command: "go.mod" })])), /work-limits/);
});

test("v0.8.3 live reasoning is a collapsed Thinking block with its first line, and running rows tick", () => {
  let state = beginTurn("s1", NOW - 5000);
  state = reduceLive(state, { id: "1", type: "reasoning_delta", data: { delta: "Check the layout first.\nThen run the tests." } }, { now: NOW - 4000 });
  state = reduceLive(state, { id: "2", type: "tool_started", data: { id: "t1", tool: "run_shell", target: "go test ./...", arguments: '{"command":"go test ./...","cwd":"internal"}' } }, { now: NOW - 3000 });
  const [turn] = buildConversation({ session: { ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live: state, turnActive: true, now: NOW });
  assert.ok(turn);
  const html = renderToString(React.createElement(WorkCard, { view: turn.work, files: [], commands: [], notes: [], now: NOW }));
  assert.match(html, /class="thinking__head" aria-expanded="false"/);
  assert.match(html, /thinking__label">Thinking<\/span><span class="thinking__line">Check the layout first\.</);
  assert.doesNotMatch(html, /Then run the tests/);
  assert.match(html, /class="work-row__cwd" title="Ran in internal"/);
  assert.match(html, /class="work-row__timer">3\.0s</);
});

test("v0.8.3 an edit row carries its file diff for the inline DiffBlock", () => {
  const diff = "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y";
  const detail = {
    ...session([action(3, "edit_file", { kind: "mutating", target: "a.go", command: "a.go", path: "a.go" })]),
    file_changes: [{ seq: 4, path: "a.go", action_seq: 3, added: 1, removed: 1, diff, is_new: false, is_deleted: false }],
  } as unknown as SessionDetail;
  const [turn] = buildConversation({ session: detail, turnActive: false, now: NOW });
  const edited = turn?.work.rows.find((item) => item.kind === "edit");
  assert.equal(edited?.diff, diff);
});

test("v0.8.3 an MCP result of JSON rows renders as a table, text stays text", () => {
  const html = workHTML(
    session([
      action(3, "db__query", { target: "db__query", command: "db__query", is_error: true, output: '[{"id":1,"name":"ada"},{"id":2,"name":"lin"}]' }),
    ]),
  );
  assert.match(html, /<table class="tool-table__table"><thead><tr><th scope="col">id<\/th><th scope="col">name<\/th>/);
  assert.match(html, /<td title="ada">ada<\/td>/);
});

test("v0.8.3 the Trajectory shows JSON in a CodeBlock, diffs in a DiffBlock and long text in the scroll box", () => {
  const json = readTrajectoryEvent({ id: "j", kind: "TOOL", lane: "tools", summary: "edit a.go", result: '{"ok":true,"path":"a.go"}', result_preview: '{"ok":true,"path":"a.go"}' }, 0);
  const diff = readTrajectoryEvent({ id: "d", kind: "TOOL", lane: "tools", summary: "edit b.go", result: "--- a/b.go\n+++ b/b.go\n@@ -1 +1 @@\n-x\n+y", result_preview: "--- a/b.go\n+++ b/b.go\n@@ -1 +1 @@\n-x\n+y" }, 1);
  const long = readTrajectoryEvent({ id: "l", kind: "TOOL", lane: "tools", summary: "read big", result: Array.from({ length: 200 }, (_, index) => `line ${index}`).join("\n"), result_preview: null }, 2);
  const render = (id: string): string =>
    renderToString(
      React.createElement(TrajectoryView, {
        trajectory: { events: [json, diff, long] },
        session: session([]),
        loading: false,
        error: null,
        onRefresh: () => undefined,
        onBackToChat: () => undefined,
        initialSelectedId: id,
      } as never),
    );
  assert.match(render("j"), /class="code-block[^"]*"/);
  assert.match(render("j"), /&quot;ok&quot;: true/);
  assert.match(render("d"), /class="diff__path"/);
  const big = render("l");
  assert.match(big, /class="collapsible__body inspector__body collapsible__body--cut"/);
  assert.match(big, /Show more text/);
});

// --- group 3: the to-do panel --------------------------------------------

const TODO_STEPS = ["write loader.go", "write loader_test.go with every edge case the loader has", "run go test", "update the docs"];

function todoHTML(progress: Parameters<typeof todoView>[1], ended = false, now = NOW + 10_000): string {
  const view = todoView(TODO_STEPS, progress, ended, now);
  assert.ok(view);
  return renderToString(React.createElement(TodoPanel, { view, now }));
}

test("v0.8.3 the to-do panel: counts header, spinner, done folded, failed open in red, full text on hover", () => {
  const html = todoHTML([
    { step: 1, status: "done", startedAtMs: NOW, endedAtMs: NOW + 2000 },
    { step: 2, status: "failed", note: "tests did not compile", startedAtMs: NOW + 2000, endedAtMs: NOW + 5000 },
    { step: 3, status: "in_progress", note: "Run the tests", startedAtMs: NOW + 5000 },
  ]);
  assert.match(html, /class="todo__title">1 in progress, 1 pending, 1 failed</);
  assert.match(html, /class="todo__time">10\.0s</);
  assert.match(html, /todo__done-toggle" aria-expanded="false">.*1<!-- --> done/);
  assert.doesNotMatch(html, /title="write loader\.go"/, "done steps are folded");
  assert.match(html, /todo__item todo__item--failed"><button[^>]*title="write loader_test\.go with every edge case the loader has"/);
  assert.match(html, /class="todo__note">tests did not compile</);
  assert.match(html, /todo__item--in_progress"><button[^>]*>.*<span class="todo__spinner"/);
  // v0.8.3: with no running call the activity line would only repeat the
  // step in progress, so it is hidden; a running call names the action.
  assert.doesNotMatch(html, /todo__activity/);
  assert.match(html, /todo__dot todo__dot--pending/);
  const view = todoView(TODO_STEPS, [{ step: 3, status: "in_progress", note: "Run the tests", startedAtMs: NOW + 5000 }], false, NOW + 10_000);
  assert.ok(view);
  const withCall = renderToString(React.createElement(TodoPanel, { view, now: NOW + 10_000, activity: { text: "Run go test ./...", startedAtMs: NOW + 9000 } }));
  assert.match(withCall, /class="todo__activity" aria-live="polite">.*todo__activity-text">Run go test \.\/\.\.\.<\/span><span class="todo__time">1\.0s</);
});

test("v0.8.3 the to-do panel at turn end marks unreported steps and drops the activity line", () => {
  const html = todoHTML([{ step: 1, status: "done", startedAtMs: NOW, endedAtMs: NOW + 1000 }, { step: 2, status: "in_progress", startedAtMs: NOW + 1000 }], true);
  assert.match(html, /class="todo__title">0 in progress, 0 pending, 3 not reported</);
  assert.equal((html.match(/class="todo__status">not reported</g) ?? []).length, 3);
  assert.doesNotMatch(html, /todo__activity/);
  assert.doesNotMatch(html, />done<\/span>/);
});

test("v0.8.3 the to-do panel docks above the composer while a plan is reported", () => {
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "build", model: "m" } }, { now: NOW });
  live = reduceLive(live, { id: "2", type: "plan_shown", data: { plan: { summary: "add the loader", steps: TODO_STEPS } } }, { now: NOW });
  const props = (state: typeof live): ChatViewProps =>
    ({
      bootstrap: { version: "v1", app: "0.8.3", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
      session: { ...session([]), messages: [], turns: [] }, loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
      turnActive: true, history: "saved", now: NOW + 3000, live: state,
      onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
    }) as unknown as ChatViewProps;
  assert.doesNotMatch(renderToString(React.createElement(ChatView, props(live))), /class="todo"/, "no panel before a step is reported");
  live = reduceLive(live, { id: "3", type: "plan_progress", data: { step: 1, status: "in_progress", started_at: new Date(NOW).toISOString() } }, { now: NOW });
  const html = renderToString(React.createElement(ChatView, props(live)));
  const panel = html.indexOf('class="todo"');
  const composer = html.indexOf('class="composer');
  assert.ok(panel > 0 && composer > panel, "the panel sits right above the composer");
  // v0.8.3: no call runs yet, so the line would only repeat step 1: hidden.
  assert.doesNotMatch(html, /todo__activity/);
  live = reduceLive(live, { id: "4", type: "tool_started", data: { id: "c1", tool: "write_file", summary: "write_file loader.go", target: "loader.go", description: "Create the loader skeleton" } }, { now: NOW + 1000 });
  const running = renderToString(React.createElement(ChatView, props(live)));
  assert.match(running, /todo__activity-text">Create the loader skeleton<\/span><span class="todo__time">2\.0s</);
});

// --- group 4: the status line ----------------------------------------------

test("v0.8.3 the status bar shows turns, steps, tok/s, tokens, cache and context fill without inline styles", () => {
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "model_call", data: { model: "m", started_at: NOW_ISO, duration_ms: 900, prompt_tokens: 6000, completion_tokens: 40, generation_ms: 400, cached_tokens: 4500, context_window: 8000 } }, { now: NOW });
  const view = statusView([{ turn: 1, model_calls: 2, prompt_tokens: 1000, completion_tokens: 100, generation_ms: 1000, generation_tokens: 60 } as never], live, true);
  const html = renderToString(React.createElement(StatusBar, { view }));
  assert.match(html, /role="status" aria-label="Session status"/);
  assert.match(html, />2<!-- --> turn<!-- -->s</);
  assert.match(html, />3<!-- --> step<!-- -->s</);
  assert.match(html, />71\.4<!-- --> tok\/s</);
  assert.match(html, />7\.1k<!-- --> tokens</);
  assert.match(html, /cache <!-- -->75%.*this turn <!-- -->75%/);
  assert.match(html, /status-bar__item status-bar__context status-bar__context--high" title="6,000 of 8,000 context tokens"/);
  assert.match(html, /status-bar__meter-fill status-bar__meter-fill--80/);
  assert.match(html, /context <!-- -->75%/);
  assert.doesNotMatch(html, / style="/);
  assert.equal(fillBucket(0.04), 0);
  assert.equal(fillBucket(0.96), 100);
  const quiet = renderToString(React.createElement(StatusBar, { view: statusView([{ turn: 1, model_calls: 1, prompt_tokens: 10, completion_tokens: 2 } as never], null, false) }));
  assert.doesNotMatch(quiet, /cache|context|tok\/s/);
});

test("v0.8.3 the status bar sits under the composer and the Trajectory shows each call's cache hit", () => {
  const detail = { ...session([]), turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 2, model: "m", actions: 0, files_changed: 0 }] } as unknown as SessionDetail;
  const props = {
    bootstrap: { version: "v1", app: "0.8.3", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
    session: detail, loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
    turnActive: false, history: "saved", now: NOW,
    onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
  } as unknown as ChatViewProps;
  const html = renderToString(React.createElement(ChatView, props));
  const composer = html.indexOf('class="composer"');
  const bar = html.indexOf('class="status-bar"');
  assert.ok(composer > 0 && bar > composer, "the status bar follows the composer");
  const event = readTrajectoryEvent({ id: "c1", kind: "ASSISTANT", lane: "model", summary: "m call", tokens: { prompt: 1200, completion: 8, reasoning: null, cached: 900 } }, 0);
  const trajectory = renderToString(
    React.createElement(TrajectoryView, {
      trajectory: { events: [event] },
      session: session([]),
      loading: false,
      error: null,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
      initialSelectedId: "c1",
    } as never),
  );
  assert.match(trajectory, /Cache hit/);
  assert.match(trajectory, /75% \(900 of 1,200 cached\)/);
});
