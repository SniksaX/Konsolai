// v0.8.3: the clean transcript and the plan of a running turn.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { TodoPanel } from "../src/components/TodoPanel";
import { todoView } from "../src/todo";
import { TrajectoryView } from "../src/components/TrajectoryView";
import { buildConversation } from "../src/conversation";
import { beginTurn, reduceLive } from "../src/live";
import { readTrajectoryEvent } from "../src/trajectory";
import type { TurnAnswerView } from "../src/answerView";
import type { SessionDetail } from "../src/types";
import { call, probe } from "./probe";
import type { AnyElement } from "./probe";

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
  return renderToString(React.createElement(WorkCard, { view: turn.work, live: false, defaultOpen: true }));
}

/** The first step of the work, after a click on its mark. */
function openedRow(view: TurnAnswerView): string {
  let row: AnyElement | undefined;
  probe(WorkCard, { view, live: false, defaultOpen: true }, (elements) => {
    row = elements.find((element) => element.props["row"] !== undefined);
  });
  assert.ok(row !== undefined);
  return probe(row.type as (props: Record<string, unknown>) => React.ReactElement, row.props, (elements) => {
    call(elements.find((element) => element.props["aria-expanded"] === false), "onClick");
  });
}

// --- group 1: the call description --------------------------------------

test("v0.8.3 a stored row shows the call's description, a row without one keeps verb and target", () => {
  const html = workHTML(
    session([
      action(3, "list_dir", { target: ".", command: ".", description: "Inspect repo layout" }),
      action(5, "read_file", { target: "go.mod", command: "go.mod", path: "go.mod" }),
    ]),
  );
  assert.match(html, /class="work-row__verb" title="Listed \."[^>]*>Inspect repo layout</);
  assert.match(html, />Read</);
  assert.match(html, /go\.mod/);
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

test("v0.8.3 a failed step has its mark and its exit code, and its output is one click away", () => {
  const html = workHTML(
    session([
      action(3, "read_file", { target: "go.mod", command: "go.mod", path: "go.mod" }),
      action(5, "run_shell", { kind: "mutating", target: "go test ./...", command: "go test ./...", exit_code: 1, is_error: true, output: "FAIL pkg" }),
    ]),
  );
  assert.match(html, /<svg class="glyph glyph--bad"[^>]*aria-label="failed"/);
  assert.match(html, /work-row__side--error"><span>exit 1</);
  assert.match(html, /aria-expanded="false" aria-label="Show the output of go test \.\/\.\.\."/);
  assert.doesNotMatch(html, /Jump to error|FAIL pkg/);
});

test("v0.8.3 a command row has the status mark, folder chip and command with Copy; a good one has no exit code and no time", () => {
  const html = workHTML(
    session([
      action(4, "run_shell", { target: "npm test", command: "npm test", exit_code: 0, duration_ms: 1500, args: { command: "npm test", cwd: "web" }, cwd: "web" }),
    ]),
  );
  assert.match(html, /<svg class="glyph glyph--ok"[^>]*role="img" aria-label="done"/);
  assert.match(html, /class="work-row__cwd" title="Ran in web">.*web<\/span>/);
  assert.match(html, /<code class="work-row__target">npm test<\/code>/);
  assert.match(html, /aria-label="Copy command"/);
  assert.doesNotMatch(html, /1\.5s|exit 0/);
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
  assert.match(html, /class="work-row__verb">Read 4 files</);
  assert.match(html, /aria-expanded="false" aria-label="Show: Read 4 files"/);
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

test("v0.8.3 live reasoning is a collapsed Thinking block with its first line", () => {
  let state = beginTurn("s1", NOW - 5000);
  state = reduceLive(state, { id: "1", type: "reasoning_delta", data: { delta: "Check the layout first.\nThen run the tests." } }, { now: NOW - 4000 });
  state = reduceLive(state, { id: "2", type: "tool_started", data: { id: "t1", tool: "run_shell", target: "go test ./...", arguments: '{"command":"go test ./...","cwd":"internal"}' } }, { now: NOW - 3000 });
  const [turn] = buildConversation({ session: { ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live: state, turnActive: true, now: NOW });
  assert.ok(turn);
  const html = renderToString(React.createElement(WorkCard, { view: turn.work, live: true }));
  assert.match(html, /class="thinking__head" aria-expanded="false"/);
  assert.match(html, /thinking__label">Thinking<\/span><span class="thinking__line">Check the layout first\.</);
  assert.doesNotMatch(html, /Then run the tests/);
  assert.match(html, /class="work-row__cwd" title="Ran in internal"/);
});

test("v0.8.3 an edit row carries its file diff for the inline DiffBlock", () => {
  const diff = "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y";
  const detail = {
    ...session([action(3, "edit_file", { kind: "mutating", target: "a.go", command: "a.go", path: "a.go", added: 1, removed: 1 })]),
    file_changes: [{ seq: 4, path: "a.go", action_seq: 3, added: 1, removed: 1, diff, is_new: false, is_deleted: false }],
  } as unknown as SessionDetail;
  const [turn] = buildConversation({ session: detail, turnActive: false, now: NOW });
  const edited = turn?.work.rows.find((item) => item.kind === "edit");
  assert.equal(edited?.diff, diff);
});

test("v0.8.3 an MCP result of JSON rows opens as a table, text stays text", () => {
  const [turn] = buildConversation({
    session: session([action(3, "db__query", { target: "db__query", command: "db__query", is_error: true, output: '[{"id":1,"name":"ada"},{"id":2,"name":"lin"}]' })]),
    turnActive: false,
    now: NOW,
  });
  assert.ok(turn);
  const html = openedRow(turn.work);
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

// --- group 3: the plan of a running turn ----------------------------------

const TODO_STEPS = ["write loader.go", "write loader_test.go with every edge case the loader has", "run go test", "update the docs"];

function todoHTML(progress: Parameters<typeof todoView>[1], ended = false): string {
  const view = todoView(TODO_STEPS, progress, ended);
  assert.ok(view);
  return renderToString(React.createElement(TodoPanel, { view, defaultOpen: true }));
}

test("v0.8.3 the plan: one line that says where it is, and a point for each step", () => {
  const html = todoHTML([
    { step: 1, status: "done", startedAtMs: NOW, endedAtMs: NOW + 2000 },
    { step: 2, status: "failed", note: "tests did not compile", startedAtMs: NOW + 2000, endedAtMs: NOW + 5000 },
    { step: 3, status: "in_progress", note: "Run the tests", startedAtMs: NOW + 5000 },
  ]);
  assert.match(html, /class="work__title">Plan, step 3 of 4: run go test, 1 failed</);
  assert.match(html, /todo__item todo__item--done/);
  assert.match(html, /class="todo__note">.*tests did not compile</);
  assert.match(html, /glyph--run"[^>]*aria-label="in progress"/);
  assert.equal((html.match(/<li/g) ?? []).length, 4);
  assert.doesNotMatch(html, /10\.0s/, "no times");
});

test("v0.8.3 the plan at turn end marks the steps that were not reported", () => {
  const html = todoHTML([{ step: 1, status: "done", startedAtMs: NOW, endedAtMs: NOW + 1000 }, { step: 2, status: "in_progress", startedAtMs: NOW + 1000 }], true);
  assert.match(html, /class="work__title">Plan: 1 of 4 done, 3 not reported</);
  assert.equal((html.match(/class="todo__status">not reported</g) ?? []).length, 3);
});

test("v0.8.3 the plan stands over the running steps once a step is reported", () => {
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "build", model: "m" } }, { now: NOW });
  live = reduceLive(live, { id: "2", type: "plan_shown", data: { plan: { summary: "add the loader", steps: TODO_STEPS } } }, { now: NOW });
  const props = (state: typeof live): ChatViewProps =>
    ({
      bootstrap: { version: "v1", app: "0.8.3", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
      session: { ...session([]), messages: [], turns: [] }, loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
      turnActive: true, history: "saved", now: NOW + 3000, live: state, planApproved: true,
      onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
    }) as unknown as ChatViewProps;
  assert.doesNotMatch(renderToString(React.createElement(ChatView, props(live))), /class="todo"/, "no plan line before a step is reported");
  live = reduceLive(live, { id: "3", type: "plan_progress", data: { step: 1, status: "in_progress", started_at: new Date(NOW).toISOString() } }, { now: NOW });
  live = reduceLive(live, { id: "4", type: "tool_started", data: { id: "c1", tool: "write_file", summary: "write_file loader.go", target: "loader.go", description: "Create the loader skeleton" } }, { now: NOW + 1000 });
  const html = renderToString(React.createElement(ChatView, props(live)));
  const plan = html.indexOf('class="todo"');
  assert.ok(plan > html.indexOf('class="work"') && html.indexOf("Create the loader skeleton") > plan, "the plan, then the steps");
  assert.equal(html.match(/Create the loader skeleton/g)?.length, 1);
  assert.equal(html.match(/write loader\.go/g)?.length, 1);
});

test("v0.8.3 the Trajectory shows each call's cache hit", () => {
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
