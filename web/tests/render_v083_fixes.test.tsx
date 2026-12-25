// v0.8.3 hand-check fixes: "done with warnings" and the visible reason of a
// blocked or rejected row (chat and Trajectory).

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { buildConversation } from "../src/conversation";
import { beginTurn, reduceLive } from "../src/live";
import type { LiveState } from "../src/live";
import type { SessionDetail } from "../src/types";

const NOW = Date.parse("2026-12-08T12:00:00Z");
const NOW_ISO = new Date(NOW).toISOString();
const WARNING = "stopped after steps with no new result · last check passed: python todo.py add x (exit 0)";

function session(actions: readonly Record<string, unknown>[], extra: Record<string, unknown> = {}): SessionDetail {
  return {
    id: "s1",
    title: "fixes",
    status: "finished",
    created_at: NOW_ISO,
    updated_at: NOW_ISO,
    messages: [{ seq: 1, role: "user", content: "build the cli", html: null, tool_calls: null, tool_call_id: null, cwd: "/work/app" }],
    actions,
    file_changes: [],
    turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 2, model: "m", actions: actions.length, files_changed: 0 }],
    ...extra,
  } as unknown as SessionDetail;
}

function chatProps(detail: SessionDetail, live: LiveState | undefined, turnActive: boolean): ChatViewProps {
  return {
    bootstrap: { version: "v1", app: "0.8.3", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
    session: detail, loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
    turnActive, history: "saved", now: NOW + 3000, ...(live !== undefined ? { live } : {}),
    onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
  } as unknown as ChatViewProps;
}

const PASSED = { seq: 3, call_id: "c3", tool: "run_shell", kind: "mutating", decision: "auto", is_error: false, exit_code: 0, duration_ms: 40, output: "ok", started_at: NOW_ISO, command: "python todo.py add x" };

// --- item 1: done with warnings ------------------------------------------------

test("v0.8.3 fixes: a turn that stopped after a passing check ends done with warnings (live)", () => {
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "act", model: "m" } }, { now: NOW });
  live = reduceLive(live, { id: "2", type: "turn_ended", data: { status: "done_with_warnings", exit_code: 7, reason: WARNING } }, { now: NOW + 2000 });
  assert.equal(live.outcome?.status, "done_with_warnings");
  const turns = buildConversation({ session: { ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live, turnActive: false, now: NOW + 2000 });
  const last = turns[turns.length - 1];
  assert.ok(last);
  assert.equal(last.failureReason, null, "not a failure");
  assert.equal(last.warningReason, WARNING);
  assert.equal(last.work.header.chip, "warnings");
  const html = renderToString(React.createElement(ChatView, chatProps({ ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live, false)));
  assert.match(html, /answer__failure--warning/);
  assert.match(html, /Done with warnings/);
  assert.match(html, /last check passed: python todo\.py add x \(exit 0\)/);
  assert.doesNotMatch(html, /Turn failed/);
});

test("v0.8.3 fixes: after a reload the stored warning (finished + reason) is still shown", () => {
  const stored = session([PASSED], { last_reason: WARNING });
  const [turn] = buildConversation({ session: stored, turnActive: false, now: NOW });
  assert.ok(turn);
  assert.equal(turn.failureReason, null);
  assert.equal(turn.warningReason, WARNING);
  assert.equal(turn.work.header.chip, "warnings");
  const html = renderToString(React.createElement(ChatView, chatProps(stored, undefined, false)));
  assert.match(html, /Done with warnings/);

  const clean = buildConversation({ session: session([PASSED]), turnActive: false, now: NOW })[0];
  assert.equal(clean?.warningReason, null, "a clean finish has no warning");
  assert.equal(clean?.work.header.chip, "ok");
});

test("v0.8.3 fixes: a stop after a failed check is still a failure", () => {
  const stored = session([], { status: "failed", last_reason: "stopped after steps with no new result · last check failed: pytest (exit 1)" });
  const [turn] = buildConversation({ session: stored, turnActive: false, now: NOW });
  assert.equal(turn?.warningReason, null);
  assert.match(turn?.failureReason ?? "", /last check failed: pytest \(exit 1\)/);
});

// --- item 2: blocked and rejected rows show their reason ----------------------

const REFUSED: readonly [string, Record<string, unknown>][] = [
  ["guard rule", { blocked: true, decision: "invalid", reason: "denied by rule escape: /tmp/x", command: "ls /tmp/x" }],
  ["repeated command", { blocked: true, decision: "invalid", reason: "this command already succeeded at step 4 with exit 0; if the task is done, call finish", command: "pytest -q" }],
  ["approval refused", { denied: true, decision: "rejected", reason: "approval refused", command: "rm -rf build" }],
  ["cwd rule", { blocked: true, decision: "invalid", reason: "cwd outside the project: ../x", command: "ls" }],
];

for (const [name, fields] of REFUSED) {
  test(`v0.8.3 fixes: a stored ${name} row shows its reason`, () => {
    const stored = session([{ seq: 3, call_id: "c3", tool: "run_shell", kind: "mutating", is_error: true, output: `error: ${String(fields["reason"])}`, started_at: NOW_ISO, ...fields }]);
    const row = buildConversation({ session: stored, turnActive: false, now: NOW })[0]?.work.rows[0];
    assert.equal(row?.reason, fields["reason"]);
    const [turn] = buildConversation({ session: stored, turnActive: false, now: NOW });
    assert.ok(turn);
    const html = renderToString(React.createElement(WorkCard, { view: turn.work, live: false, defaultOpen: true }));
    const shown = String(fields["reason"]).replace(/[.()/]/g, (c) => `\\${c}`);
    assert.match(html, new RegExp(`class="work-row__reason">${shown}<`));
  });
}

test("v0.8.3 fixes: live rejected rows show their reason in the chat and the Trajectory", () => {
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { id: "1", type: "turn_started", data: { session: "s1", intent: "act", model: "m" } }, { now: NOW });
  live = reduceLive(live, { id: "2", type: "tool_rejected", data: { id: "a", tool: "run_shell", reason: "denied by rule escape: /tmp/x", args: "ls /tmp/x", outcome: "blocked", target: "ls /tmp/x" } }, { now: NOW });
  live = reduceLive(live, { id: "3", type: "tool_rejected", data: { id: "b", tool: "write_file", reason: "approval refused: not that file", args: "a.txt", outcome: "denied", target: "a.txt", refused: true } }, { now: NOW });
  live = reduceLive(live, { id: "4", type: "tool_rejected", data: { id: "c", tool: "run_shell", reason: "invalid arguments for run_shell; check the tool schema", args: "", target: "" } }, { now: NOW });
  live = reduceLive(live, { id: "5", type: "tool_started", data: { id: "d", tool: "run_shell", summary: "run_shell bash run.sh", target: "bash run.sh" } }, { now: NOW });
  live = reduceLive(live, { id: "6", type: "tool_finished", data: { id: "d", name: "run_shell", ok: false, meta: "run.sh", error: "approval refused: running run.sh written earlier in this turn", duration_ns: 1_000_000 } }, { now: NOW });
  const turns = buildConversation({ session: { ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live, turnActive: true, now: NOW });
  const rows = turns[turns.length - 1]?.work.rows ?? [];
  assert.deepEqual(
    rows.map((row) => [row.status, row.reason]),
    [
      ["blocked", "denied by rule escape: /tmp/x"],
      ["denied", "approval refused: not that file"],
      ["error", "invalid arguments for run_shell; check the tool schema"],
      ["denied", "approval refused: running run.sh written earlier in this turn"],
    ],
  );
  const html = renderToString(React.createElement(ChatView, chatProps({ ...session([]), messages: [], turns: [] } as unknown as SessionDetail, live, true)));
  assert.match(html, /work-row__reason">denied by rule escape: \/tmp\/x</);
  assert.match(html, /work-row__reason">approval refused: not that file</);
  const decisions = live.trajectory.map((event) => event.decision).filter((d) => d !== undefined);
  assert.ok(decisions.includes("denied: denied by rule escape: /tmp/x"));
  assert.ok(decisions.includes("denied: approval refused: not that file"));
});
