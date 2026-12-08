// v0.8.3: the clean transcript, the to-do panel and the status line.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { WorkCard } from "../src/components/ChatView";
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
