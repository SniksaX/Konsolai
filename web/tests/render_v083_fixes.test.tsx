// v0.8.3 hand-check fixes: "done with warnings" and the visible reason of a
// blocked or rejected row (chat and Trajectory).

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { buildConversation } from "../src/conversation";
import { attachActiveTurn, beginTurn, recordAnswer, reduceLive, tickLive } from "../src/live";
import type { LiveState } from "../src/live";
import type { ActiveTurn, SessionDetail } from "../src/types";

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
  ["repeated command", { blocked: true, decision: "invalid", reason: "this command already ran at step 4 with exit 0, and it is not run again while nothing changed", command: "pytest -q" }],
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
      // The turn goes on, so this try is only a note: its text opens on a click.
      ["not_run", undefined],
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

// --- a refused try that the model solved by itself -----------------------------

const BAD_ARGS = "invalid arguments for run_shell; check the tool schema";
const TRIED = { seq: 3, call_id: "c3", tool: "run_shell", kind: "mutating", decision: "invalid", is_error: true, output: `error: ${BAD_ARGS}`, reason: BAD_ARGS, started_at: NOW_ISO, command: "npm test" };

/** liveTry is a turn with a refused try, and with the call that then worked. */
function liveTry(solved: boolean, end: Record<string, unknown> | null): LiveState {
  let live = beginTurn("s1", NOW);
  const frame = (type: string, data: Record<string, unknown>): void => {
    live = reduceLive(live, { type, data }, { now: NOW });
  };
  frame("turn_started", { session: "s1", intent: "act", model: "m" });
  frame("tool_rejected", { id: "c3", tool: "run_shell", reason: BAD_ARGS, args: "npm test", target: "npm test" });
  if (solved) {
    frame("tool_started", { id: "c4", tool: "run_shell", summary: "npm test", target: "npm test" });
    frame("tool_finished", { id: "c4", name: "run_shell", ok: true, exit_code: 0, duration_ns: 1 });
  }
  if (end !== null) {
    frame("turn_ended", end);
  }
  return live;
}

test("a try that did not run is muted and opens its text, live and after a reload", () => {
  const empty = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  const views = [
    buildConversation({ session: empty, live: liveTry(true, null), turnActive: true, now: NOW }),
    buildConversation({ session: empty, live: liveTry(true, { status: "finished", exit_code: 0 }), turnActive: false, now: NOW }),
    buildConversation({ session: session([TRIED, { ...PASSED, seq: 5, call_id: "c4" }]), turnActive: false, now: NOW }),
  ];
  for (const turns of views) {
    const work = turns[turns.length - 1]?.work;
    assert.ok(work);
    const row = work.rows[0];
    assert.deepEqual([row?.status, row?.verb, row?.chip, row?.detail, row?.reason, row?.exitCode], ["not_run", "Tried", "not run", BAD_ARGS, undefined, undefined]);
    const html = renderToString(React.createElement(WorkCard, { view: work, live: false, defaultOpen: true }));
    assert.match(html, /work-row--not-run/);
    assert.match(html, /glyph--dot[^>]*aria-label="not run"/);
    assert.match(html, /work-row__side--not_run"><span>not run</);
    assert.match(html, /aria-label="Show the output of npm test"/);
    assert.doesNotMatch(html, /glyph--bad|work-row__reason|invalid arguments/);
  }
});

test("a command that already ran says so, also when it ended the turn, live and after a reload", () => {
  const REASON = "this command already ran at step 2 with exit 0, and it is not run again while nothing changed";
  const empty = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  let live = beginTurn("s1", NOW);
  for (const [type, data] of [
    ["turn_started", { session: "s1", intent: "act", model: "m" }],
    ["tool_rejected", { id: "c4", tool: "run_shell", reason: REASON, args: "npm test", target: "npm test", repeated: true }],
    ["turn_ended", { status: "failed", exit_code: 5 }],
  ] as const) {
    live = reduceLive(live, { type, data }, { now: NOW });
  }
  const stored = { ...TRIED, repeated: true, output: REASON, reason: REASON };
  for (const turns of [
    buildConversation({ session: empty, live, turnActive: false, now: NOW }),
    buildConversation({ session: session([stored]), turnActive: false, now: NOW }),
  ]) {
    const row = turns[turns.length - 1]?.work?.rows[0];
    assert.deepEqual([row?.status, row?.chip], ["not_run", "already ran, not repeated"]);
  }
});

test("the refused call that ended the turn stays an error with its reason, live and after a reload", () => {
  const empty = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  const first = { ...TRIED, seq: 2, call_id: "c2" };
  const views = [
    buildConversation({ session: empty, live: liveTry(false, { status: "failed", exit_code: 5, reason: "3 rejected calls" }), turnActive: false, now: NOW }),
    buildConversation({ session: session([first, TRIED], { status: "failed", last_reason: "3 rejected calls" }), turnActive: false, now: NOW }),
  ];
  for (const turns of views) {
    const work = turns[turns.length - 1]?.work;
    assert.ok(work);
    const row = work.rows[work.rows.length - 1];
    assert.deepEqual([row?.status, row?.reason], ["error", BAD_ARGS]);
    const html = renderToString(React.createElement(WorkCard, { view: work, live: false, defaultOpen: true }));
    assert.match(html, new RegExp(`class="work-row__reason">${BAD_ARGS}<`));
  }
  assert.equal(views[1]?.[0]?.work.rows[0]?.status, "not_run", "the try before it is a note");
});

// --- the turn's time -----------------------------------------------------------

test("the time of a turn stands still while a question waits, and leaves the wait out", () => {
  const detail = { ...session([]), messages: [], turns: [] } as unknown as SessionDetail;
  const time = (live: LiveState, now: number): number | null | undefined => {
    const turns = buildConversation({ session: detail, live, turnActive: live.turn !== null, now });
    return turns[turns.length - 1]?.work.header.durationMs;
  };
  const question = { question_id: "q1", kind: "host_command", title: "Use the network?", detail: "npm ci", choices: [{ label: "Yes", decision: "approve" }] };
  let live = beginTurn("s1", NOW);
  live = reduceLive(live, { type: "turn_started", data: { session: "s1", started_at: NOW_ISO } }, { now: NOW });
  live = reduceLive(live, { type: "question", data: question }, { now: NOW + 5000 });
  assert.equal(time(live, NOW + 9000), 5000);
  live = tickLive(live, NOW + 60_000);
  assert.equal(time(live, NOW + 61_000), 5000);
  // A page that is opened now takes the wait from the server.
  const attached = attachActiveTurn({ turn_id: "t1", session_id: "s1", status: "active", started_at: NOW_ISO, intent: "act", model: "m", pending_question: question, last_event_id: "4", waited_ms: 55_000 } as unknown as ActiveTurn, NOW + 60_000);
  const replayed = reduceLive(attached, { id: "1", type: "turn_started", data: { session: "s1", started_at: NOW_ISO } }, { now: NOW + 61_000 });
  assert.equal(time(replayed, NOW + 62_000), 5000);

  const asked = live.question;
  assert.ok(asked);
  live = recordAnswer(live, asked, "Yes", NOW + 65_000, "approve");
  assert.equal(time(live, NOW + 68_000), 8000);
  const ended = reduceLive(live, { type: "turn_ended", data: { status: "finished", exit_code: 0 } }, { now: NOW + 70_000 });
  assert.equal(time(ended, NOW + 90_000), 10_000);
  assert.equal(ended.trajectory.find((event) => event.id === "live-turn-end")?.duration_ms, 10_000);
  const told = reduceLive(live, { type: "turn_ended", data: { status: "finished", exit_code: 0, duration_ms: 9900 } }, { now: NOW + 70_000 });
  assert.equal(time(told, NOW + 90_000), 9900);

  // Nobody has to answer the card of a running check, so its time counts.
  let check = beginTurn("s1", NOW);
  check = reduceLive(check, { type: "turn_started", data: { session: "s1", started_at: NOW_ISO } }, { now: NOW });
  check = reduceLive(check, { type: "question", data: { ...question, kind: "check_running" } }, { now: NOW + 1000 });
  assert.equal(time(tickLive(check, NOW + 4000), NOW + 4000), 4000);
});
