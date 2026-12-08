// v0.8.3 group 5 web fixes: the answered Clarify row, the activity line and
// the repeated notices.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { buildConversation } from "../src/conversation";
import { beginTurn, readQuestionLoose, recordAnswer, reduceLive } from "../src/live";
import type { LiveState } from "../src/live";
import { noticesOncePerSession, onceKey } from "../src/notices";
import type { NoticeMemory } from "../src/notices";
import { activityLine, todoView } from "../src/todo";
import type { NoticeData, SessionDetail } from "../src/types";

const NOW = Date.parse("2026-12-08T12:00:00Z");
const NOW_ISO = new Date(NOW).toISOString();

const CLARIFY = {
  question_id: "q-clarify",
  kind: "clarify",
  title: "Which database should the service use?",
  detail: "",
  options: ["Postgres", "SQLite", "MySQL"],
  choices: [
    { label: "1", decision: "option_1" },
    { label: "2", decision: "option_2" },
    { label: "3", decision: "option_3" },
    { label: "Something else", decision: "option_4" },
    { label: "Skip", decision: "skip" },
  ],
};

function session(actions: readonly Record<string, unknown>[]): SessionDetail {
  return {
    id: "s1",
    title: "group 5",
    status: "finished",
    created_at: NOW_ISO,
    updated_at: NOW_ISO,
    messages: [
      { seq: 1, role: "user", content: "add a store", html: null, tool_calls: null, tool_call_id: null, cwd: "/work/app" },
      { seq: 9, role: "assistant", content: "done", html: "<p>done</p>", tool_calls: null, tool_call_id: null, cwd: null },
    ],
    actions,
    file_changes: [],
    turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 2, model: "m", actions: actions.length, files_changed: 0 }],
  } as unknown as SessionDetail;
}

function chatProps(detail: SessionDetail, live: LiveState | undefined, turnActive: boolean, notices: readonly NoticeData[] = []): ChatViewProps {
  return {
    bootstrap: { version: "v1", app: "0.8.3", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
    session: detail, loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices,
    turnActive, history: "saved", now: NOW + 3000, ...(live !== undefined ? { live } : {}),
    onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
  } as unknown as ChatViewProps;
}

function clarifyRows(live: LiveState): readonly { readonly verb: string; readonly target: string }[] {
  const detail = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  const turns = buildConversation({ session: detail, live, turnActive: true, now: NOW });
  const last = turns[turns.length - 1];
  assert.ok(last);
  return last.work.rows.filter((row) => row.verb === "Asked");
}

// --- fix 1: the answered Clarify row ---------------------------------------

test("v0.8.3 group 5: an answered Clarify removes the pending Asked row, the answered Clarify line stays", () => {
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "act", model: "m" } }, { now: NOW });
  live = reduceLive(live, { id: "2", type: "tool_started", data: { id: "cq", tool: "ask_clarification", summary: CLARIFY.title, target: CLARIFY.title } }, { now: NOW });
  live = reduceLive(live, { id: "3", type: "question", data: CLARIFY }, { now: NOW });
  const pending = clarifyRows(live);
  assert.equal(pending.length, 1, "the pending question keeps its Asked row");
  assert.equal(pending[0]?.target, CLARIFY.title, "the row names the question, not the tool");

  live = recordAnswer(live, readQuestionLoose(CLARIFY), "SQLite", NOW + 1000);
  assert.equal(clarifyRows(live).length, 0, "answered: the Asked row is gone");
  live = reduceLive(live, { id: "4", type: "tool_finished", data: { id: "cq", name: "ask_clarification", ok: true, meta: "option 2: SQLite", duration_ns: 1_000_000_000 } }, { now: NOW + 1000 });
  assert.equal(clarifyRows(live).length, 0, "finished: still no Asked row");

  const html = renderToString(React.createElement(ChatView, chatProps({ ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live, true)));
  assert.match(html, /class="answered-line" aria-label="Answered: Clarify"/);
  assert.match(html, /answered-line__title">Which database should the service use\?</);
  assert.match(html, /You answered: <!-- -->SQLite/);
  assert.doesNotMatch(html, />Asked</);
});

test("v0.8.3 group 5: after a reload the Asked row stays gone and the answered Clarify line is shown", () => {
  const stored = session([
    { seq: 3, call_id: "cq", tool: "ask_clarification", kind: "readonly", decision: "approved", is_error: false, duration_ms: 900, output: "The user chose option 2: SQLite", started_at: NOW_ISO, target: CLARIFY.title },
    { seq: 5, call_id: "c5", tool: "read_file", kind: "readonly", decision: "auto", is_error: false, duration_ms: 20, output: "ok", started_at: NOW_ISO, target: "go.mod", path: "go.mod" },
  ]);
  const [turn] = buildConversation({ session: stored, turnActive: false, now: NOW });
  assert.ok(turn);
  assert.equal(turn.work.rows.filter((row) => row.verb === "Asked").length, 0);
  assert.deepEqual(turn.clarify, { question: CLARIFY.title, answer: "SQLite" });
  const html = renderToString(React.createElement(ChatView, chatProps(stored, undefined, false)));
  assert.match(html, /class="answered-line" aria-label="Answered: Clarify"/);
  assert.match(html, /answered-line__title">Which database should the service use\?</);
  assert.match(html, /You answered: <!-- -->SQLite/);
  assert.doesNotMatch(html, />Asked</);

  const typed = buildConversation({
    session: session([{ seq: 3, tool: "ask_clarification", kind: "readonly", decision: "approved", is_error: false, output: "The user answered: a JSON file", target: "Where?" }]),
    turnActive: false,
    now: NOW,
  })[0];
  assert.deepEqual(typed?.clarify, { question: "Where?", answer: "a JSON file" });
  const skipped = buildConversation({
    session: session([{ seq: 3, tool: "ask_clarification", kind: "readonly", decision: "auto", is_error: false, output: "The user skipped the question. Proceed with your best guess.", target: "Where?" }]),
    turnActive: false,
    now: NOW,
  })[0];
  assert.deepEqual(skipped?.clarify, { question: "Where?", answer: "Skipped" });
});

test("v0.8.3 group 5: a cancelled Clarify keeps its error row", () => {
  const stored = session([
    { seq: 3, tool: "ask_clarification", kind: "readonly", decision: "rejected", is_error: true, output: "cancelled by the user", target: "Where?" },
  ]);
  const [turn] = buildConversation({ session: stored, turnActive: false, now: NOW });
  assert.equal(turn?.work.rows.filter((row) => row.verb === "Asked").length, 1);
  assert.equal(turn?.clarify, null);
});

// --- fix 2: the activity line -------------------------------------------------

const STEPS = ["write loader.go", "write loader_test.go", "run the tests"];

test("v0.8.3 group 5: the activity line names the running call and its elapsed time", () => {
  const view = todoView(STEPS, [{ step: 1, status: "in_progress", startedAtMs: NOW }], false, NOW + 5000);
  assert.ok(view);
  const described = activityLine(view, [
    { tool: "read_file", summary: "read_file go.mod", status: "ok", startedAtMs: NOW },
    { tool: "run_shell", summary: "run_shell go build ./...", status: "running", description: "Build the module", startedAtMs: NOW + 2000 },
  ]);
  assert.deepEqual(described, { text: "Build the module", startedAtMs: NOW + 2000 });
  const summary = activityLine(view, [{ tool: "run_shell", summary: "go vet ./...", status: "running", startedAtMs: NOW + 1000 }]);
  assert.deepEqual(summary, { text: "go vet ./...", startedAtMs: NOW + 1000 });
});

test("v0.8.3 group 5: the activity line is hidden when it would only repeat the step in progress", () => {
  const view = todoView(STEPS, [{ step: 1, status: "in_progress", note: "Create the loader", startedAtMs: NOW }], false, NOW + 5000);
  assert.ok(view);
  assert.equal(activityLine(view, []), null, "no running call");
  assert.equal(activityLine(view, [{ tool: "run_shell", summary: "x", status: "ok" }]), null, "nothing running");
  assert.equal(activityLine(view, [{ tool: "write_file", summary: "write_file loader.go", status: "running", description: "write  Loader.go" }]), null, "same as the step text");
  assert.equal(activityLine(view, [{ tool: "write_file", summary: "write_file loader.go", status: "running", description: "create the loader" }]), null, "same as the step note");
  assert.equal(activityLine(view, [{ tool: "plan_progress", summary: "step 1", status: "running" }]), null, "plan_progress is not an action");

  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "build", model: "m" } }, { now: NOW });
  live = reduceLive(live, { id: "2", type: "plan_shown", data: { plan: { summary: "add the loader", steps: STEPS } } }, { now: NOW });
  live = reduceLive(live, { id: "3", type: "plan_progress", data: { step: 1, status: "in_progress", started_at: NOW_ISO } }, { now: NOW });
  live = reduceLive(live, { id: "4", type: "tool_started", data: { id: "c1", tool: "write_file", summary: "write_file loader.go", target: "loader.go", description: "Write loader.go" } }, { now: NOW + 1000 });
  const detail = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  const html = renderToString(React.createElement(ChatView, chatProps(detail, live, true)));
  assert.match(html, /class="todo"/);
  assert.doesNotMatch(html, /todo__activity/, "the running call repeats step 1, so the line is hidden");
});

// --- fix 3: repeated notices -------------------------------------------------

test("v0.8.3 group 5: a notice repeated every turn is shown once per session", () => {
  const memory: NoticeMemory = new Map();
  const root: NoticeData = { level: "muted", text: "MCP server docs is rooted outside this project" };
  const first = noticesOncePerSession([root, { ...root }], memory);
  assert.deepEqual(first, [root], "shown once in the first turn");
  assert.deepEqual(noticesOncePerSession([root], memory), [root], "the first turn keeps showing it on a re-render");
  const again: NoticeData = { level: "muted", text: "MCP server docs is rooted outside this project" };
  assert.deepEqual(noticesOncePerSession([again], memory), [], "a later turn does not show it again");
  const changed: NoticeData = { level: "muted", text: "MCP server wiki is rooted outside this project" };
  assert.deepEqual(noticesOncePerSession([again, changed], memory), [changed], "a notice that changed is shown");
  const perTurn: NoticeData[] = [
    { level: "muted", text: "recalled 2 memories" },
    { level: "muted", text: "· cut at 512 tokens; ask 'continue' for more" },
    { level: "warn", text: "the turn ended; reloaded the stored session" },
  ];
  assert.deepEqual(noticesOncePerSession(perTurn, memory), perTurn);
  assert.deepEqual(noticesOncePerSession(perTurn.map((notice) => ({ ...notice })), memory).length, 3, "per-turn facts repeat");
  assert.equal(onceKey({ level: "muted", text: "  " }), null);
});

test("v0.8.3 group 5: the repeated notice appears in the first turn's Work card only", () => {
  const memory: NoticeMemory = new Map();
  const detail = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  const render = (notice: NoticeData): string => {
    let live = beginTurn("s1", NOW);
    live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "act", model: "m" } }, { now: NOW });
    live = reduceLive(live, { id: "2", type: "notice", data: notice }, { now: NOW });
    return renderToString(React.createElement(ChatView, chatProps(detail, live, true, noticesOncePerSession(live.notices, memory))));
  };
  const text = "MCP server docs is rooted outside this project";
  assert.match(render({ level: "muted", text }), /rooted outside this project/);
  assert.doesNotMatch(render({ level: "muted", text }), /rooted outside this project/);
});
