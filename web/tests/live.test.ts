// Unit tests for the pure live-view reducer and its defensive readers. Run
// with the package script (node --test + type stripping); no React, no DOM.
// Track T's recorded replay tests reuse the same exports from src/live.ts.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

import {
  abandonTurn,
  KNOWN_FRAME_TYPES,
  attachActiveTurn,
  beginTurn,
  clearActiveTurn,
  clearQuestion,
  createLiveState,
  logUnknownFrameType,
  markTurnId,
  readNotice,
  mergeTrajectoryEvents,
  readActiveTurn,
  readPlan,
  readQuestion,
  readQuestionLoose,
  readStats,
  readActiveTurns,
  readModelState,
  readRegenerateInfo,
  readRunningTool,
  readTurnEnd,
  recordAnswer,
  TOOL_OUTPUT_LIMIT,
  reduceLive,
  replayFrames,
  resetUnknownFrameLog,
  sanitizeReason,
  setReconnecting,
  settleStoredTurn,
  setStopping,
  shouldRestartStream,
  toolCallLines,
  healPendingQuestion,
  visibleTrajectory,
  planPreviewAddsDetail,
} from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { AGENT_FRAME_TYPES } from "../src/agents.ts";

const NOW = 1_700_000_000_000;

interface AnyFrame {
  readonly id: string | null;
  readonly type: string;
  readonly data: unknown;
}

function frame(type: string, data: unknown, id: string | null = null): AnyFrame {
  return { id, type, data };
}

function replay(frames: readonly AnyFrame[], now = NOW): LiveState {
  return replayFrames(frames, { now });
}

const QUESTION = {
  question_id: "q1",
  kind: "plan_approval",
  title: "Apply the plan?",
  detail: "write internal/upload/worker.go",
  choices: [
    { label: "Approve", decision: "approve" },
    { label: "Reject", decision: "reject" },
  ],
};

test("reduceLive: every known frame type is accepted", () => {
  const dataFor: Record<string, unknown> = {
    turn_started: { session: "s1", intent: "act", model: "main" },
    turn_flow: { try_first: true },
    busy: { id: "t1", label: "working", on: true },
    text_delta: { text: "hello" },
    answer_ended: { text: "hello there", kind: "final" },
    tool_started: { id: "call1", tool: "read_file", summary: "read_file a.go" },
    tool_finished: { id: "call1", ok: true, summary: "read_file a.go", duration_ns: 4_000_000 },
    tool_rejected: { id: "call2", tool: "write_file", reason: "not approved", args: "a.go" },
    plan_shown: { plan: { summary: "fix it", steps: ["read", "write"] } },
    confirm_required: { question: QUESTION },
    diff_stat: { files: ["a.go | 2 +-"] },
    file_changed: { path: "a.go", kind: "write", additions: 1, deletions: 1 },
    stats_ready: { stats: { steps: 3, rejects: 0, outside_plan: 0, max_step_ns: 1, serving: {}, pricing: {} } },
    notice: { level: "info", text: "a notice" },
    turn_ended: { status: "finished", exit_code: 0 },
    model_status: { phase: "streaming", tokens: 3, elapsed_ms: 200 },
  model_call: { model: "main", duration_ms: 1 },
    tool_output: { id: "call1", delta: "out", truncated: false },
    agent_started: { agent: "a1", call_id: "call-scout", task: "find main", started_at: "2026-12-06T10:00:00Z" },
    agent_ended: { agent: "a1", status: "done", summary: "found", tokens_in: 10, tokens_out: 5, duration_ms: 1000 },
    agent_spawn: { agent: "a1", task: "t1", depends_on: [] },
    agent_wait: { agent: "a1", task: "t2", on: "t1" },
    reasoning_delta: { delta: "thinking about it" },
    model_retry: { reason: "the connection to the provider dropped", attempt: 1, of: 3, wait_ms: 2000 },
    plan_progress: { step: 1, status: "in_progress" },
    team_run: { board: { line: { state: "works", working: 1, workers: 2, spent: 0.1, money: 5 } } },
    agent_now: { agent: "api", phase: "thinking", tokens: 4, text: "First the routes." },
    question: QUESTION,
    question_ended: { question_id: "q0" },
    context_reset: { reason: "stream restarted" },
    stream_closed: { reason: "turn_ended" },
  };
  assert.deepEqual([...KNOWN_FRAME_TYPES].sort(), Object.keys(dataFor).sort());
  let state = createLiveState(NOW);
  for (const type of KNOWN_FRAME_TYPES) {
    state = reduceLive(state, frame(type, dataFor[type]), { now: NOW });
    assert.equal(state.nowMs, NOW, type);
    assert.equal(state.reconnecting, false, type);
  }
  assert.equal(state.turn, null);
  assert.equal(state.tryFirst, true, "turn_flow reaches the state");
  assert.equal(state.teamBoard?.line.working, 1, "team_run reaches the state");
  assert.equal(state.membersNow["api"]?.phase, "thinks", "agent_now reaches the state");
});

test("STREAM_EVENT_TYPES lets every frame type through that the reducer uses", () => {
  // The stream reader drops a type that is not in its list, and nothing on the
  // page shows it: turn_flow was lost like this.
  const source = readFileSync(new URL("../src/live.ts", import.meta.url), "utf8");
  const start = source.indexOf("function applyFrame(");
  const body = source.slice(start, source.indexOf("\n}\n", start));
  const handled = [...body.matchAll(/^    case "([a-z_]+)"/gm)].map((match) => match[1] as string);
  assert.ok(start > 0 && handled.includes("turn_flow") && handled.includes("stream_closed"), "the cases of applyFrame were not found");
  // api.ts has imports that only the bundler resolves, so the list is read.
  const api = readFileSync(new URL("../src/api.ts", import.meta.url), "utf8");
  const list = /export const STREAM_EVENT_TYPES[^=]*= \[([^\]]*)\];/.exec(api)?.[1] ?? "";
  const passed = [...list.replace(/\/\/.*$/gm, "").matchAll(/"([a-z_]+)"/g)].map((match) => match[1] as string);
  assert.match(api, /return \(STREAM_EVENT_TYPES as readonly string\[\]\)\.includes\(value\);/, "the reader filters with the list");
  const needed = new Set([...handled, ...AGENT_FRAME_TYPES]);
  assert.deepEqual([...needed].filter((type) => !passed.includes(type)), [], "the reader drops these frames");
  assert.equal(new Set(passed).size, passed.length, "a type is listed twice");
  // Both lists agree, but for two types that no server sends and no case reads.
  assert.deepEqual(passed.filter((type) => !(KNOWN_FRAME_TYPES as readonly string[]).includes(type)), []);
  const onlyKnown = KNOWN_FRAME_TYPES.filter((type) => !passed.includes(type));
  assert.deepEqual([...onlyKnown].sort(), ["agent_spawn", "agent_wait"]);
  assert.deepEqual(onlyKnown.filter((type) => needed.has(type)), []);
});

test("reduceLive: unknown frame types are ignored and logged once", () => {
  resetUnknownFrameLog();
  const logged: string[] = [];
  const options = { now: NOW, onUnknownType: (type: string) => logged.push(type) };
  const state = createLiveState(NOW);
  const first = reduceLive(state, frame("mystery_event", { a: 1 }), options);
  const second = reduceLive(first, frame("mystery_event", { a: 2 }), options);
  assert.equal(first, state);
  assert.equal(second, state);
  assert.deepEqual(logged, ["mystery_event"]);
});

test("reduceLive: the default unknown log fires once per type", () => {
  resetUnknownFrameLog();
  const warnings: string[] = [];
  const original = console.warn;
  console.warn = (message: unknown) => {
    warnings.push(String(message));
  };
  try {
    logUnknownFrameType("brand_new_event");
    logUnknownFrameType("brand_new_event");
    logUnknownFrameType("another_new_event");
  } finally {
    console.warn = original;
    resetUnknownFrameLog();
  }
  assert.equal(warnings.length, 2);
  assert.match(warnings[0] ?? "", /brand_new_event/);
});

test("reduceLive: malformed frames never throw and never change the state", () => {
  const state = createLiveState(NOW);
  const malformed: unknown[] = [
    null,
    undefined,
    42,
    "turn_started",
    [],
    {},
    { type: "" },
    { type: 42, data: {} },
    { type: "text_delta" },
    { type: "text_delta", data: { text: 42 } },
    { type: "busy", data: { on: "yes" } },
    { type: "tool_started", data: { id: 42, tool: "x" } },
    { type: "tool_started", data: { id: "", tool: "x" } },
    { type: "tool_finished", data: null },
    { type: "tool_rejected", data: null },
    { type: "tool_rejected", data: { id: 7 } },
    { type: "tool_finished", data: { id: "" } },
    { type: "plan_shown", data: { plan: "not-a-plan" } },
    { type: "plan_shown", data: { plan: { summary: 42 } } },
    { type: "confirm_required", data: { question: { kind: "plan_approval" } } },
    { type: "question", data: { choices: "no" } },
    { type: "question", data: null },
    { type: "diff_stat", data: { files: "a.go" } },
    { type: "file_changed", data: { path: 7 } },
    { type: "stats_ready", data: { stats: "nope" } },
    { type: "notice", data: { level: "info", text: "" } },
    { type: "stream_closed", data: { reason: 42 } },
  ];
  for (const bad of malformed) {
    const next = reduceLive(state, bad, { now: NOW });
    assert.deepEqual(next, state, JSON.stringify(bad));
  }
});

test("reduceLive: a malformed turn_ended still ends the turn without throwing", () => {
  const started = replay([frame("turn_started", { session: "s1" })]);
  assert.notEqual(started.turn, null);
  const ended = reduceLive(started, frame("turn_ended", null), { now: NOW });
  assert.equal(ended.turn, null);
  assert.notEqual(ended.outcome, null);
  assert.equal(ended.outcome?.status, "failed");
});

test("reduceLive: text deltas build one running answer event", () => {
  const state = replay([
    frame("turn_started", { session: "s1", intent: "answer", model: "main" }),
    frame("text_delta", { text: "Found " }),
    frame("text_delta", { text: "it." }),
  ]);
  assert.equal(state.streamText, "Found it.");
  const answers = state.trajectory.filter((event) => event.id === "live-answer");
  assert.equal(answers.length, 1);
  assert.equal(answers[0]?.detail, "Found it.");
  assert.equal(answers[0]?.duration_ms, 0);
  assert.equal(answers[0]?.result, null);
  const ended = reduceLive(state, frame("answer_ended", { text: "Found it.", kind: "final" }), { now: NOW + 2500 });
  const answer = ended.trajectory.find((event) => event.id === "live-answer");
  assert.equal(answer?.duration_ms, 2500);
  assert.equal(answer?.result, "final answer");
  assert.equal(ended.streamText, "Found it.");
});

test("reduceLive: tool frames group into one trajectory event with duration", () => {
  const running = replay([
    frame("turn_started", { session: "s1", intent: "act", model: "main" }),
    frame("tool_started", { id: "c1", tool: "read_file", summary: "read_file a.go", in_plan: true }),
  ]);
  assert.equal(running.activity.length, 1);
  assert.equal(running.activity[0]?.status, "running");
  const finished = reduceLive(
    running,
    frame("tool_finished", { id: "c1", ok: true, summary: "read_file a.go", meta: "42 lines", duration_ns: 9_000_000 }),
    { now: NOW + 9000 },
  );
  assert.equal(finished.activity[0]?.status, "ok");
  const toolEvents = finished.trajectory.filter((event) => event.id === "live-tool-c1");
  assert.equal(toolEvents.length, 1);
  assert.equal(toolEvents[0]?.duration_ms, 9);
  assert.equal(toolEvents[0]?.result, "ok");
  assert.equal(toolEvents[0]?.kind, "TOOL");
});

test("reduceLive: a finished call keeps its place and the lines of its own edit", () => {
  const state = replay([
    frame("turn_started", { session: "s1" }),
    frame("tool_finished", { id: "w1", ok: true, duration_ns: 1, added: 12, removed: 0 }),
    frame("tool_finished", { id: "w2", ok: true, duration_ns: 1, added: 3 }),
    frame("tool_finished", { id: "s1", ok: true, duration_ns: 1, place: "host" }),
    frame("tool_finished", { id: "s2", ok: true, duration_ns: 1, place: "moon", added: "7", removed: "1" }),
  ]);
  assert.deepEqual(
    state.activity.map((item) => [item.id, item.place, item.added, item.removed]),
    [["w1", undefined, 12, 0], ["w2", undefined, undefined, undefined], ["s1", "host", undefined, undefined], ["s2", undefined, undefined, undefined]],
  );
});

test("reduceLive: a rejected tool is a compact rejected line", () => {
  const state = replay([
    frame("turn_started", { session: "s1" }),
    frame("tool_rejected", { id: "c9", tool: "write_file", reason: "the plan was rejected", args: "b.go" }),
  ]);
  assert.equal(state.activity[0]?.status, "rejected");
  assert.equal(state.activity[0]?.reason, "the plan was rejected");
  const event = state.trajectory.find((item) => item.id === "live-tool-c9");
  assert.equal(event?.duration_ms, 0);
  assert.match(event?.result ?? "", /rejected/);
  assert.equal(state.activity[0]?.repeated, undefined);
});

test("reduceLive: a command that already ran says that it was not repeated", () => {
  const state = replay([
    frame("turn_started", { session: "s1" }),
    frame("tool_rejected", { id: "c9", tool: "run_shell", reason: "this command already ran at step 2 with exit 0, and it is not run again while nothing changed", args: "npm test", repeated: true }),
  ]);
  assert.equal(state.activity[0]?.repeated, true);
});

test("reduceLive: questions show, dedupe and survive a replay", () => {
  const state = replay([
    frame("turn_started", { session: "s1" }),
    frame("confirm_required", { question: QUESTION }, "12"),
    frame("question", QUESTION, "13"),
  ]);
  assert.equal(state.question?.question_id, "q1");
  assert.equal(state.trajectory.filter((event) => event.id === "live-question-q1").length, 1);

  const answered = recordAnswer(state, state.question ?? readQuestion(QUESTION)!, "Approve", NOW + 1000);
  assert.equal(answered.question, null);
  assert.equal(answered.answered.length, 1);
  assert.equal(answered.trajectory.some((event) => event.id === "live-answer-q1"), true);

  // The ring replay on a reconnect repeats the question frame: it must not
  // resurrect a question this tab already answered.
  const replayed = reduceLive(answered, frame("question", QUESTION, "14"), { now: NOW + 2000 });
  assert.equal(replayed.question, null);
});

test("reduceLive: a reattached replay ignores an older question and keeps the pending one", () => {
  const active = readActiveTurn({
    turn_id: "turn-1",
    session_id: "s1",
    pending_question: { ...QUESTION, question_id: "pending" },
    last_event_id: 10,
  });
  assert.notEqual(active, null);
  const attached = attachActiveTurn(active as never, NOW);
  assert.equal(attached.question?.question_id, "pending");

  // Ring replay of an already answered question (id at or below the snapshot).
  const stale = reduceLive(attached, frame("confirm_required", { question: { ...QUESTION, question_id: "old" } }, "4"), {
    now: NOW + 1,
  });
  assert.equal(stale.question?.question_id, "pending");

  // The snapshot's pending question is replayed exactly once.
  const pending = reduceLive(stale, frame("question", { ...QUESTION, question_id: "pending" }, "10"), { now: NOW + 2 });
  assert.equal(pending.question?.question_id, "pending");

  // Once the snapshot's question has arrived, a later live question is shown.
  const next = reduceLive(pending, frame("question", { ...QUESTION, question_id: "next" }, "11"), { now: NOW + 3 });
  assert.equal(next.question?.question_id, "next");
});

test("reduceLive: a replay with no pending question ignores its old question frames", () => {
  const active = readActiveTurn({ turn_id: "turn-1", session_id: "s1", pending_question: null, last_event_id: 7 });
  assert.notEqual(active, null);
  const attached = attachActiveTurn(active as never, NOW);
  assert.equal(attached.question, null);
  const stale = reduceLive(attached, frame("confirm_required", { question: { ...QUESTION, question_id: "old" } }, "3"), {
    now: NOW + 1,
  });
  assert.equal(stale.question, null);
  const live = reduceLive(stale, frame("question", { ...QUESTION, question_id: "fresh" }, "8"), { now: NOW + 2 });
  assert.equal(live.question?.question_id, "fresh");
});

test("reduceLive: empty choices are valid and an unknown kind is kept", () => {
  const state = replay([
    frame("turn_started", { session: "s1" }),
    frame("question", {
      question_id: "q2",
      kind: "some_new_kind",
      title: "New thing",
      detail: "",
      choices: [],
    }),
  ]);
  assert.equal(state.question?.kind, "some_new_kind");
  assert.deepEqual(state.question?.choices, []);
});

test("reduceLive: turn_ended records the reason in the outcome and the end event, not in a notice", () => {
  const state = replay([
    frame("turn_started", { session: "s1", intent: "act", model: "main" }),
    frame("tool_started", { id: "c1", tool: "read_file", summary: "read_file a.go" }),
    frame("turn_ended", { status: "failed", exit_code: 1, reason: "model endpoint answered 500\nafter one retry" }),
  ]);
  assert.equal(state.turn, null);
  assert.equal(state.outcome?.status, "failed");
  assert.equal(state.outcome?.exitCode, 1);
  assert.equal(state.outcome?.reason, "model endpoint answered 500 after one retry");
  assert.deepEqual(state.notices, []);
  const endEvent = state.trajectory.find((event) => event.id === "live-turn-end");
  assert.match(endEvent?.result ?? "", /failed: model endpoint/);
  // The running tool is not left "running" after the turn ended.
  assert.equal(state.activity[0]?.status, "error");
});

test("reduceLive: stream_closed alone never ends the active turn", () => {
  // S3: the old client settled the turn when the stream ended. Only
  // turn_ended or GET /api/turns/active may end it now.
  const state = replay([
    frame("turn_started", { session: "s1" }),
    frame("stream_closed", { reason: "socket closed" }),
  ]);
  assert.notEqual(state.turn, null);
  assert.equal(state.outcome, null);
});

test("reduceLive: a terminal turn_ended clears a reconnecting notice", () => {
  const reconnecting = setReconnecting(replay([frame("turn_started", { session: "s1" })]), true);
  assert.equal(reconnecting.reconnecting, true);
  assert.match(reconnecting.notices.at(-1)?.text ?? "", /reconnect/);
  const ended = reduceLive(reconnecting, frame("turn_ended", { status: "finished", exit_code: 0 }), { now: NOW });
  assert.equal(ended.reconnecting, false);
  assert.equal(ended.turn, null);
});

test("readActiveTurn: parses the contract snapshot and rejects malformed ones", () => {
  const active = readActiveTurn({
    turn_id: "turn-1",
    session_id: "session-1",
    status: "running",
    started_at: "2026-12-01T20:00:00Z",
    intent: "build",
    model: "main",
    pending_question: QUESTION,
    last_event_id: "42",
  });
  assert.equal(active?.turn_id, "turn-1");
  assert.equal(active?.session_id, "session-1");
  assert.equal(active?.pending_question?.question_id, "q1");
  assert.equal(active?.last_event_id, "42");

  // The Go server marshals last_event_id as a JSON number.
  const numeric = readActiveTurn({ turn_id: "turn-3", session_id: "s3", last_event_id: 42 });
  assert.equal(numeric?.last_event_id, "42");

  const idleQuestion = readActiveTurn({
    turn_id: "turn-2",
    session_id: "session-2",
    pending_question: null,
  });
  assert.equal(idleQuestion?.pending_question, null);
  assert.equal(readActiveTurn(null), null);
  assert.equal(readActiveTurn({}), null);
  assert.equal(readActiveTurn({ turn_id: "" }), null);
  assert.equal(readActiveTurn("nope"), null);
});

test("attachActiveTurn: rebuilds the running turn and its pending question", () => {
  const active = readActiveTurn({
    turn_id: "turn-7",
    session_id: "session-7",
    pending_question: QUESTION,
    last_event_id: "9",
  });
  assert.notEqual(active, null);
  const state = attachActiveTurn(active as never, NOW);
  assert.equal(state.turn?.id, "turn-7");
  assert.equal(state.turn?.sessionId, "session-7");
  assert.equal(state.turn?.pending, false);
  assert.equal(state.question?.question_id, "q1");
  assert.equal(state.outcome, null);
});

test("beginTurn, markTurnId and clearActiveTurn follow the POST lifecycle", () => {
  const pending = beginTurn("session-1", NOW);
  assert.equal(pending.turn?.id, "pending");
  assert.equal(pending.turn?.pending, true);
  assert.equal(pending.turn?.sessionId, "session-1");

  const named = markTurnId(pending, "turn-9", "");
  assert.equal(named.turn?.id, "turn-9");
  assert.equal(named.turn?.pending, false);
  assert.equal(named.turn?.sessionId, "session-1");

  const cleared = clearActiveTurn(named, "the server reported no active turn");
  assert.equal(cleared.turn, null);
  assert.equal(cleared.notices.length, 1);
});

test("markTurnId and setStopping keep the turn while the cancel is in flight", () => {
  const started = markTurnId(beginTurn("s1", NOW), "t1", "s1");
  const stopping = setStopping(started, true);
  assert.equal(stopping.stopping, true);
  assert.equal(stopping.turn?.id, "t1");
});

test("sanitizeReason collapses control characters and caps the text", () => {
  assert.equal(sanitizeReason("boom\n\nbad\tthing"), "boom bad thing");
  assert.equal(sanitizeReason(""), "");
  const long = sanitizeReason("x".repeat(400));
  assert.equal(long.endsWith("…"), true);
  assert.equal(long.length, 240);
});

test("readTurnEnd reads failed turns readably", () => {
  const end = readTurnEnd({ status: "failed", exit_code: 1, reason: "exit 1: no model reply" });
  assert.deepEqual(end, {
    status: "failed",
    exitCode: 1,
    reason: "exit 1: no model reply",
    durationMs: null,
    promptTokens: null,
    completionTokens: null,
    start: null, useModel: null, goOn: false,
  });

  // The shipped server reports exit 6 as status "refused" with no reason.
  const refused = readTurnEnd({ status: "refused", exit_code: 6 });
  assert.deepEqual(refused, {
    status: "refused",
    exitCode: 6,
    reason: "",
    durationMs: null,
    promptTokens: null,
    completionTokens: null,
    start: null, useModel: null, goOn: false,
  });
});

test("readPlan, readStats and readNotice normalize or reject malformed data", () => {
  assert.equal(readPlan(null), null);
  assert.equal(readPlan({ steps: [] }), null);
  const plan = readPlan({ summary: "fix", steps: ["a", 2, "b"], files: ["x.go"] });
  assert.deepEqual(plan?.steps, ["a", "b"]);
  assert.deepEqual(plan?.files, ["x.go"]);

  assert.equal(readStats({ steps: "many" }), null);
  const stats = readStats({
    steps: 2,
    rejects: -1,
    outside_plan: 0,
    max_step_ns: 5,
    prompt_tokens: 10,
    serving: { name: "main", id: "q", remote: false },
    pricing: { remote: true, price_in: 0.1 },
  });
  assert.equal(stats?.steps, 2);
  assert.equal(stats?.rejects, 0);
  assert.equal(stats?.serving.name, "main");
  assert.equal(stats?.pricing.price_in, 0.1);

  assert.equal(readNotice(null), null);
  assert.equal(readNotice({ text: "hi", level: "shout" })?.level, "info");
});

test("readQuestion: unknown kind, empty choices and malformed choices", () => {
  const question = readQuestion({
    question_id: "q9",
    kind: "",
    title: "Generic?",
    detail: 42,
    choices: [{ label: "OK", decision: "approve" }, { label: "", decision: "reject" }, { label: "Bad", decision: "nope" }],
  });
  assert.equal(question?.kind, "unknown");
  assert.equal(question?.detail, "");
  assert.equal(question?.choices.length, 1);
  assert.equal(readQuestion({}), null);

  // Remote and MCP confirmations offer yes/no, which the server maps onto
  // approve/reject: dropping them would leave the page unanswerable.
  const yesNo = readQuestion({
    question_id: "q10",
    kind: "remote_confirm",
    title: "Send to the remote host?",
    detail: "0.0.0.0",
    choices: [
      { label: "yes", decision: "yes" },
      { label: "no", decision: "no" },
    ],
  });
  assert.deepEqual(yesNo?.choices, [
    { label: "yes", decision: "yes" },
    { label: "no", decision: "no" },
  ]);
});

test("replayFrames: a recorded sequence is deterministic", () => {
  const frames = [
    frame("turn_started", { session: "s1", intent: "build", model: "main" }, "1"),
    frame("busy", { id: "t1", label: "working", on: true }, "2"),
    frame("plan_shown", { plan: { summary: "Do it", steps: ["read"] } }, "3"),
    frame("confirm_required", { question: QUESTION }, "4"),
    frame("question", QUESTION, "5"),
    frame("text_delta", { text: "Done" }, "6"),
    frame("turn_ended", { status: "finished", exit_code: 0 }, "7"),
    frame("stream_closed", { reason: "turn_ended" }, "8"),
  ];
  const once = replay(frames);
  const twice = replay(frames);
  assert.deepEqual(once, twice);
  assert.equal(once.turn, null);
  assert.equal(once.outcome?.status, "finished");
  assert.deepEqual(once.notices, []);
});

test("toolCallLines: stored tool calls become compact lines", () => {
  const lines = toolCallLines([
    { id: "c1", type: "function", function: { name: "read_file", arguments: '{"path":"internal/upload/worker.go"}' } },
    { id: "c2", type: "function", function: { name: "run_shell", arguments: '{"command":"go test ./..."}' } },
    { id: "c3", type: "function", function: { name: "", arguments: "{}" } },
    "nope",
  ]);
  assert.equal(lines.length, 2);
  assert.equal(lines[0]?.name, "read_file");
  assert.equal(lines[0]?.summary, "internal/upload/worker.go");
  assert.equal(lines[1]?.summary, "go test ./...");
  assert.deepEqual(toolCallLines(undefined), []);
});

test("visibleTrajectory prefers the live turn and falls back to stored events", () => {
  const stored = [{ id: "stored-1", kind: "USER", lane: "input", summary: "hi", detail: null, start: null, duration_ms: 0, tokens: null, result: null }];
  const live = [{ id: "live-turn-start", kind: "ASSISTANT", lane: "model", summary: "turn started", detail: null, start: null, duration_ms: 0, tokens: null, result: null }];
  assert.deepEqual(visibleTrajectory(stored as never, live as never, true).map((event) => event.id), ["live-turn-start"]);
  assert.deepEqual(visibleTrajectory(stored as never, live as never, false).map((event) => event.id), ["stored-1"]);
  assert.deepEqual(visibleTrajectory(stored as never, [], true).map((event) => event.id), ["stored-1"]);
});

test("shouldRestartStream reopens only a stream that stopped for good", () => {
  assert.equal(shouldRestartStream("idle"), true);
  assert.equal(shouldRestartStream("offline"), true);
  for (const phase of ["connecting", "live", "reconnecting", "something-else"]) {
    assert.equal(shouldRestartStream(phase), false, phase);
  }
});

test("mergeTrajectoryEvents appends live events and skips duplicate ids", () => {
  const stored = [
    { id: "s1", kind: "USER", lane: "input", summary: "hi", detail: null, start: null, duration_ms: 0, tokens: null, result: null },
  ];
  const live = [
    { id: "s1", kind: "USER", lane: "input", summary: "dup", detail: null, start: null, duration_ms: 0, tokens: null, result: null },
    { id: "l1", kind: "TOOL", lane: "tools", summary: "read", detail: null, start: null, duration_ms: 1, tokens: null, result: "ok" },
  ];
  const merged = mergeTrajectoryEvents(stored as never, live as never);
  assert.deepEqual(
    merged.map((event) => event.id),
    ["s1", "l1"],
  );
});

// --- WEB-19 B4: the plan card shows its preview only when it adds something ---
test("planPreviewAddsDetail hides a preview fully covered by the plan grid", () => {
  const plan = readPlan({
    summary: "create the shop module",
    steps: ["add main.go"],
    files: ["main.go"],
    commands: ["go build ./..."],
    mcp_tools: [],
  });
  assert.notEqual(plan, null);
  const covered = "1. add main.go\nfiles: main.go\ncommands: go build ./...";
  assert.equal(planPreviewAddsDetail(covered, plan), false);
  assert.equal(planPreviewAddsDetail("create the shop module", plan), false);
  assert.equal(planPreviewAddsDetail("", plan), false);
  const comma = readPlan({ summary: "s", files: ["Makefile"], commands: ["sort -t, -k2 a.csv", "make"] });
  assert.equal(planPreviewAddsDetail("files: Makefile (runs code later: asks separately)\ncommands: sort -t, -k2 a.csv, make", comma), false);
  assert.equal(planPreviewAddsDetail("commands: sort -t, -k2 b.csv, make", comma), true);
});

test("planPreviewAddsDetail keeps free text the grid does not show", () => {
  const plan = readPlan({
    summary: "create the shop module",
    steps: ["add main.go"],
    files: ["main.go"],
    commands: [],
    mcp_tools: [],
  });
  assert.notEqual(plan, null);
  assert.equal(planPreviewAddsDetail("1. add main.go\nthe test is optional", plan), true);
  assert.equal(planPreviewAddsDetail("write a second helper file", plan), true);
});

// --- WEB-20 B6: finish is the turn summary, not a skipped tool -------------
test("toolCallLines shows the finish summary text", () => {
  const lines = toolCallLines([{ id: "f1", function: { name: "finish", arguments: '{"summary":"wrote main.go"}' } }]);
  assert.equal(lines.length, 1);
  assert.equal(lines[0]?.name, "finish");
  assert.equal(lines[0]?.summary, "wrote main.go");
});

// --- WEB-21: the answer/next-question race and self-healing -----------------
function questionA(id: string): unknown {
  return {
    question_id: id,
    kind: "confirm_action",
    title: "write_file package.json",
    detail: "new file",
    choices: [
      { label: "Yes", decision: "approve" },
      { label: "No", decision: "reject" },
      { label: "Yes for all", decision: "approve_all" },
      { label: "Quit", decision: "quit" },
    ],
  };
}

test("an answer success clears only its own question, never a newer one", () => {
  let state = beginTurn("s1", NOW);
  const a = readQuestion(questionA("qa"));
  const b = readQuestion(questionA("qb"));
  assert.notEqual(a, null);
  assert.notEqual(b, null);
  state = reduceLive(state, frame("question", a), { now: NOW });
  state = reduceLive(state, frame("question", b), { now: NOW });
  state = recordAnswer(state, a as never, "Yes", NOW);
  assert.equal(state.question?.question_id, "qb", "the answered old question erased the newer pending one");
});

test("clearing an expired question keeps a newer pending one", () => {
  let state = beginTurn("s1", NOW);
  const a = readQuestion(questionA("qa"));
  const b = readQuestion(questionA("qb"));
  state = reduceLive(state, frame("question", a), { now: NOW });
  state = reduceLive(state, frame("question", b), { now: NOW });
  state = clearQuestion(state, "qa");
  assert.equal(state.question?.question_id, "qb");
});

test("healPendingQuestion renders the server's pending question exactly once", () => {
  const pending = readQuestionLoose(questionA("heal-1"));
  const active = {
    turn_id: "t1",
    session_id: "s1",
    status: "running",
    started_at: new Date(NOW).toISOString(),
    intent: "build",
    model: "qwen",
    pending_question: pending,
    last_event_id: 12,
  };
  let state = attachActiveTurn({ ...active, pending_question: null }, NOW);
  state = healPendingQuestion(state, active);
  assert.equal(state.question?.question_id, "heal-1");
  const again = healPendingQuestion(state, active);
  assert.equal(again.question?.question_id, "heal-1");
  assert.equal(again.answered.length, 0);
});

test("a pending question marks the running tool as waiting for the answer", () => {
  let state = beginTurn("s1", NOW);
  state = reduceLive(state, frame("tool_started", { id: "w1", tool: "write_file", summary: "write package.json" }), { now: NOW });
  state = reduceLive(state, frame("question", readQuestionLoose(questionA("q-wait"))), { now: NOW });
  const waiting = state.activity.find((item) => item.id === "w1");
  assert.equal(waiting?.status, "waiting");
});

// ---------------------------------------------------------------------------
// v0.8 contract: running turns list, model/tool live frames, regenerate info.
// ---------------------------------------------------------------------------

const MODEL_STATE = { phase: "streaming", tokens: 42, elapsed_ms: 2500 };
const RUNNING_TOOL = {
  id: "call-1",
  tool: "run_shell",
  summary: "run_shell go test ./...",
  started_at: "2026-12-02T10:00:00Z",
  elapsed_ms: 1200,
  waiting_for_answer: false,
  output: "ok  \tpkg\t0.2s\n",
  truncated: false,
};

function activeTurnJSON(overrides: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    turn_id: "turn-1",
    session_id: "session-1",
    workspace: "/tmp/u/shop",
    status: "running",
    started_at: "2026-12-02T09:59:50Z",
    intent: "build",
    model: "main",
    pending_question: null,
    last_event_id: 17,
    running: true,
    model_state: MODEL_STATE,
    running_tools: [RUNNING_TOOL, { id: "", tool: "bad" }, null],
    ...overrides,
  };
}

test("readActiveTurns accepts the v0.8 list, the idle list and the old shapes", () => {
  const list = readActiveTurns({ turns: [activeTurnJSON(), activeTurnJSON({ turn_id: "turn-2", session_id: "session-2" })] });
  assert.equal(list.length, 2);
  assert.equal(list[0]?.workspace, "/tmp/u/shop");
  assert.deepEqual(list[0]?.model_state, { phase: "streaming", tokens: 42, elapsed_ms: 2500 });
  assert.equal(list[0]?.running_tools?.length, 1);
  assert.equal(list[0]?.running_tools?.[0]?.waiting_for_answer, false);
  assert.equal(list[0]?.running, true);

  assert.deepEqual(readActiveTurns({ turns: [] }), []);
  // Older adapter: a single object.
  assert.equal(readActiveTurns(activeTurnJSON()).length, 1);
  assert.equal(readActiveTurns({ turn: activeTurnJSON() }).length, 1);
  // 204/null and malformed bodies are idle.
  for (const value of [null, undefined, 42, "no", {}, { turns: "no" }]) {
    assert.deepEqual(readActiveTurns(value), []);
  }
});

test("readRunningTool and readModelState normalize malformed snapshots", () => {
  assert.deepEqual(readRunningTool(RUNNING_TOOL), RUNNING_TOOL);
  assert.equal(readRunningTool({ id: "" }), null);
  assert.equal(readRunningTool("x"), null);
  assert.deepEqual(readModelState({ phase: "thinking" }), { phase: "thinking", tokens: null, elapsedMs: null });
  assert.equal(readModelState({ tokens: 3 }), null);
  assert.equal(readModelState(null), null);
});

test("readRegenerateInfo normalizes the GET contract", () => {
  assert.deepEqual(
    readRegenerateInfo({ can_regenerate: true, running: false, last_user_message: "fix it", files_changed: 2 }),
    { can_regenerate: true, running: false, last_user_message: "fix it", files_changed: 2 },
  );
  assert.deepEqual(readRegenerateInfo({ can_regenerate: true }), {
    can_regenerate: true,
    running: false,
    last_user_message: "",
    files_changed: 0,
  });
  assert.equal(readRegenerateInfo(null), null);
  assert.equal(readRegenerateInfo("no"), null);
});

test("reduceLive: model_status records the coalesced model phase", () => {
  let state = replay([frame("turn_started", { session: "s1" })], NOW);
  state = reduceLive(state, frame("model_status", { phase: "waiting_first_token", tokens: 0, elapsed_ms: 15 }), { now: NOW + 15 });
  assert.deepEqual(state.modelState, { phase: "waiting_first_token", tokens: 0, elapsedMs: 15 });
  state = reduceLive(state, frame("model_status", { phase: "streaming", tokens: 12, elapsed_ms: 900 }), { now: NOW + 900 });
  assert.deepEqual(state.modelState, { phase: "streaming", tokens: 12, elapsedMs: 900 });
  state = reduceLive(state, frame("model_status", { tokens: 99 }), { now: NOW + 1000 });
  assert.deepEqual(state.modelState, { phase: "streaming", tokens: 12, elapsedMs: 900 });
  const ended = reduceLive(state, frame("turn_ended", { status: "finished", exit_code: 0 }), { now: NOW + 2000 });
  assert.equal(ended.modelState, null);
  assert.equal(ended.toolOutputs["call-1"], undefined);
});

test("reduceLive: tool_output appends per tool, caps and marks truncation", () => {
  let state = replay([frame("turn_started", { session: "s1" })], NOW);
  state = reduceLive(state, frame("tool_output", { id: "c1", delta: "hello " }), { now: NOW + 1 });
  state = reduceLive(state, frame("tool_output", { id: "c1", delta: "world" }), { now: NOW + 2 });
  assert.equal(state.toolOutputs["c1"]?.text, "hello world");
  assert.equal(state.toolOutputs["c1"]?.truncated, false);
  state = reduceLive(state, frame("tool_output", { id: "c2", delta: "other" }), { now: NOW + 3 });
  assert.equal(state.toolOutputs["c2"]?.text, "other");

  const big = "x".repeat(TOOL_OUTPUT_LIMIT + 100);
  state = reduceLive(state, frame("tool_output", { id: "c1", delta: big }), { now: NOW + 4 });
  assert.equal(state.toolOutputs["c1"]?.text.length, TOOL_OUTPUT_LIMIT);
  assert.equal(state.toolOutputs["c1"]?.truncated, true);
  // Once capped, further deltas are dropped.
  state = reduceLive(state, frame("tool_output", { id: "c1", delta: "more" }), { now: NOW + 5 });
  assert.equal(state.toolOutputs["c1"]?.text.length, TOOL_OUTPUT_LIMIT);
  // The server's own truncation flag is honored without a delta.
  const flagged = reduceLive(state, frame("tool_output", { id: "c3", delta: "", truncated: true }), { now: NOW + 6 });
  assert.equal(flagged.toolOutputs["c3"]?.truncated, true);
  // Malformed deltas never change the state.
  const same = reduceLive(flagged, frame("tool_output", { id: "", delta: "x" }), { now: NOW + 7 });
  assert.equal(same, flagged);
});

test("reduceLive: file_changed feeds the live Changes view, not the activity rows", () => {
  let state = replay([frame("turn_started", { session: "s1" })], NOW);
  const change = {
    path: "internal/upload/worker.go",
    is_new: false,
    is_deleted: false,
    lines_added: 3,
    lines_removed: 1,
    diff: "--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new",
    truncated: false,
    original_bytes: 80,
  };
  state = reduceLive(state, frame("file_changed", change), { now: NOW + 1 });
  assert.equal(state.liveFileChanges.length, 1);
  assert.deepEqual(state.liveFileChanges[0], {
    path: "internal/upload/worker.go",
    isNew: false,
    isDeleted: false,
    linesAdded: 3,
    linesRemoved: 1,
    diff: change.diff,
    truncated: false,
    originalBytes: 80,
  });
  // 0.7.1 A5: a file change is never a work row of its own.
  assert.equal(state.activity.length, 0);
  // A second frame for the same path replaces the row instead of duplicating.
  state = reduceLive(state, frame("file_changed", { ...change, lines_added: 5 }), { now: NOW + 2 });
  assert.equal(state.liveFileChanges.length, 1);
  assert.equal(state.liveFileChanges[0]?.linesAdded, 5);
  // A new file is marked as such.
  state = reduceLive(state, frame("file_changed", { path: "docs/new.md", is_new: true, lines_added: 1 }), { now: NOW + 3 });
  assert.equal(state.liveFileChanges.length, 2);
  assert.equal(state.liveFileChanges[1]?.isNew, true);
  // Malformed frame leaves the state unchanged.
  assert.equal(reduceLive(state, frame("file_changed", null), { now: NOW + 4 }), state);
});

test("R8: interleaved frames from two sessions reduce into their own state only", () => {
  // The App keeps one LiveState per session and a per-turn stream handler that
  // targets only its own session's state; this pins that no frame can bleed.
  let s1 = createLiveState(NOW);
  let s2 = createLiveState(NOW);
  s1 = reduceLive(s1, frame("turn_started", { session: "s1" }, "1"), { now: NOW });
  s2 = reduceLive(s2, frame("turn_started", { session: "s2" }, "1"), { now: NOW });
  s1 = reduceLive(s1, frame("text_delta", { text: "one" }, "2"), { now: NOW + 1 });
  s2 = reduceLive(s2, frame("text_delta", { text: "two" }, "2"), { now: NOW + 1 });
  s1 = reduceLive(s1, frame("question", QUESTION, "3"), { now: NOW + 2 });
  s2 = reduceLive(s2, frame("file_changed", { path: "s2.go", diff: "+s2" }, "3"), { now: NOW + 2 });
  assert.equal(s1.streamText, "one");
  assert.equal(s2.streamText, "two");
  assert.equal(s1.question?.question_id, "q1");
  assert.equal(s2.question, null, "s2 never saw s1's question");
  assert.equal(s2.liveFileChanges.length, 1);
  assert.equal(s1.liveFileChanges.length, 0, "s1 never saw s2's file change");
  const answered = recordAnswer(s1, s1.question ?? readQuestion(QUESTION)!, "Approve", NOW + 3);
  assert.equal(answered.question, null);
  assert.equal(s1.answered.length, 0, "the old state is immutable");
  assert.equal(answered.answered.length, 1);
  assert.equal(s2.answered.length, 0);
  // A turn that ends in s2 leaves s1 running.
  s2 = reduceLive(s2, frame("turn_ended", { status: "finished", exit_code: 0 }, "4"), { now: NOW + 4 });
  assert.equal(s2.turn, null);
  assert.notEqual(s1.turn, null);
  assert.equal(s1.outcome, null);
});

test("F4 abandonTurn drops the optimistic prompt and pending turn", () => {
  const optimistic = reduceLive(createLiveState(NOW), frame("turn_started", { session: "s1" }, "1"), { now: NOW });
  const withBubble = { ...optimistic, optimisticUser: "hello", turn: { id: "pending", sessionId: "s1", pending: true } };
  const abandoned = abandonTurn(withBubble);
  assert.equal(abandoned.optimisticUser, null);
  assert.equal(abandoned.turn, null);
  assert.equal(abandoned.streamText, "");
  assert.equal(abandoned.notices.length, 0);
});

test("F10 settleStoredTurn clears live activity/outcome but keeps the approved plan", () => {
  let state = createLiveState(NOW);
  state = reduceLive(state, frame("turn_started", { session: "s1" }, "1"), { now: NOW });
  state = reduceLive(state, frame("plan_shown", { plan: { summary: "Fix", steps: [], files: [], commands: [] } }, "2"), { now: NOW + 1 });
  state = reduceLive(state, frame("tool_started", { id: "call-1", tool: "read_file", summary: "read" }, "3"), { now: NOW + 2 });
  state = reduceLive(state, frame("text_delta", { text: "answer" }, "4"), { now: NOW + 3 });
  assert.equal(state.activity.length, 1);
  const settled = settleStoredTurn(state);
  assert.equal(settled.activity.length, 0, "duplicate tool lines are cleared");
  assert.equal(settled.trajectory.length, 0);
  assert.equal(settled.streamText, "");
  assert.equal(settled.plan?.summary, "Fix", "the plan stays for the collapsed approved line");
  assert.equal(settled.turn, null);
  assert.equal(settled.optimisticUser, null);
});

test("F6c a delivered frame clears the stale reconnecting notice", () => {
  const disconnected = setReconnecting(createLiveState(NOW), true);
  assert.equal(disconnected.reconnecting, true);
  assert.equal(disconnected.notices.some((notice) => notice.text.includes("event stream dropped")), true);
  const recovered = reduceLive(disconnected, frame("text_delta", { text: "back" }, "2"), { now: NOW + 10 });
  assert.equal(recovered.reconnecting, false);
  assert.equal(recovered.notices.some((notice) => notice.text.includes("event stream dropped")), false);
  assert.equal(recovered.streamText, "back");
});

test("WEB-25 G3 model_call frames become live model-lane trajectory events", () => {
  let state = createLiveState(NOW);
  state = reduceLive(state, frame("turn_started", { session: "s1" }, "1"), { now: NOW });
  state = reduceLive(
    state,
    frame(
      "model_call",
      {
        model: "main",
        started_at: new Date(NOW).toISOString(),
        duration_ms: 1200,
        first_token_ms: 300,
        generation_ms: 900,
        prompt_tokens: 10,
        completion_tokens: 20,
        reasoning_tokens: 5,
        reasoning: "thinking",
        tool_calls: [{ id: "c1", name: "read_file", arguments: "{}" }],
      },
      "2",
    ),
    { now: NOW + 1200 },
  );
  const event = state.trajectory.find((item) => item.id.startsWith("live-model-call-"));
  assert.notEqual(event, undefined);
  assert.equal(event?.lane, "model");
  assert.equal(event?.duration_ms, 1200);
  assert.deepEqual(event?.tokens, { prompt: 10, completion: 20, reasoning: 5 });
  assert.equal(event?.timing?.first_token_ms, 300);
  // v0.7.2: computed like the server, completion tokens over generation
  // seconds (20 / 0.9 s); never invented when either is missing.
  assert.ok(Math.abs((event?.timing?.throughput_tps ?? 0) - 20 / 0.9) < 1e-9, "throughput follows the server rule");
  assert.equal(event?.reasoning, "thinking");
  assert.equal(event?.tool_calls?.[0]?.name, "read_file");
  // A later live event keeps both events (unique ids).
  state = reduceLive(state, frame("model_call", { model: "fast", duration_ms: 500 }, "3"), { now: NOW + 2000 });
  assert.equal(state.trajectory.filter((item) => item.id.startsWith("live-model-call-")).length, 2);
});


test("WEB-32 B5 tool-call summaries never echo raw JSON or key=value machine text", () => {
  const lines = toolCallLines([
    { id: "c1", function: { name: "run_shell", arguments: '{"cmd":"go test ./...","timeout_ms":30000}' } },
    { id: "c2", function: { name: "read_file", arguments: '{"path":"src/x.ts","line":42}' } },
    { id: "c3", function: { name: "odd_tool", arguments: '{"nested":{"deep":true},"count":2}' } },
    { id: "c4", function: { name: "broken_tool", arguments: '{"cmd": "unterminated' } },
  ]);
  assert.equal(lines[0]?.summary, "go test ./...");
  assert.equal(lines[1]?.summary, "src/x.ts");
  for (const line of lines) {
    assert.doesNotMatch(line.summary, /[{}"]/, `${line.name} summary must not be raw JSON`);
    assert.doesNotMatch(line.summary, /timeout_ms=/, "no key=value machine text");
  }
});


test("WEB-32b a generated fallback summary from turn_ended reaches the live state", () => {
  const started = createLiveState(NOW);
  const ended = reduceLive(started, {
    type: "turn_ended",
    id: "1",
    data: { status: "finished", exit_code: 0, fallback_summary: "SUMMARY_OF_ACTIONS", generated: true },
  }, { now: NOW + 1000 });
  assert.equal(ended.fallbackSummary, "SUMMARY_OF_ACTIONS");
  // An ungated/old server (no generated flag) never invents a fallback.
  const plain = reduceLive(started, {
    type: "turn_ended",
    id: "2",
    data: { status: "finished", exit_code: 0, fallback_summary: "IGNORED" },
  }, { now: NOW + 1000 });
  assert.equal(plain.fallbackSummary, null);
});


test("WEB-33 C turn_ended duration and summed tokens reach the live outcome", () => {
  const ended = reduceLive(createLiveState(NOW), {
    type: "turn_ended",
    id: "1",
    data: { status: "finished", exit_code: 0, duration_ms: 4200, prompt_tokens: 1200, completion_tokens: 300 },
  }, { now: NOW + 5000 });
  assert.equal(ended.outcome?.durationMs, 4200);
  assert.equal(ended.outcome?.promptTokens, 1200);
  assert.equal(ended.outcome?.completionTokens, 300);
  // Old servers omit the fields: the outcome keeps the old shape.
  const old = reduceLive(createLiveState(NOW), {
    type: "turn_ended",
    id: "2",
    data: { status: "finished", exit_code: 0 },
  }, { now: NOW + 5000 });
  assert.equal(old.outcome?.durationMs, undefined);
  assert.equal(old.outcome?.promptTokens, undefined);
});

// --- a stop by the user, and work that comes back ---

const STOPPED = {
  question_id: "stop-1", kind: "keep_files", title: "You stopped it. What about the work so far?", detail: "",
  choices: [{ label: "Go on", decision: "continue" }, { label: "Keep anyway", decision: "approve" }, { label: "No", decision: "reject" }],
  review: { by_user: true, added: 1, removed: 0, packages: 0, files: [{ path: "a.js", kind: "changed", added: 1, removed: 0 }] },
};

test("after a stop the last question comes in the same turn, and Go on goes on in it", () => {
  let state = beginTurn("s1", NOW);
  const next = (type: string, data: unknown): void => {
    state = reduceLive(state, frame(type, data), { now: NOW });
  };
  next("turn_started", { session: "s1" });
  next("tool_started", { id: "c1", tool: "run_shell", target: "ls" });
  next("tool_finished", { id: "c1", ok: true, exit_code: 0 });
  next("question", questionA("open"));
  next("question", STOPPED);
  assert.equal(state.question?.question_id, "stop-1", "it takes the place of the question that was open");
  assert.equal(state.review?.question.review?.by_user, true);
  assert.notEqual(state.turn, null);
  next("text_delta", { text: "I will now wri" });
  state = recordAnswer(state, state.question as never, "go on", NOW, "continue");
  assert.notEqual(state.turn, null);
  assert.equal(state.question, null);
  assert.equal(state.streamText, "", "half a sentence is not the start of the answer");
  assert.deepEqual(state.narration, [{ text: "I will now wri", beforeRow: 1 }]);
  assert.equal(state.activity.length, 1, "the steps stay");
  next("text_delta", { text: "Done." });
  assert.equal(state.streamText, "Done.");
});

test("a last question that only the snapshot has is the last question too", () => {
  const active = { turn_id: "t1", session_id: "s1", started_at: new Date(NOW).toISOString(), pending_question: STOPPED, last_event_id: 3 };
  const state = healPendingQuestion(attachActiveTurn({ ...active, pending_question: null } as never, NOW), active);
  assert.equal(state.review?.question.question_id, "stop-1");
});

test("a dropped connection takes the half answer away, and the line about it goes when the next one comes", () => {
  const frames = (...list: [string, Record<string, unknown>][]) =>
    list.reduce((state, [type, data], index) => reduceLive(state, { id: String(index + 1), type: type as never, data }, { now: 1000 }), createLiveState());
  const start: [string, Record<string, unknown>][] = [
    ["reasoning_delta", { delta: "first call" }],
    ["tool_started", { id: "t1", tool: "read_file", args: "a", summary: "a" }],
    ["reasoning_delta", { delta: "half a thought" }],
    ["text_delta", { text: "half an ans" }],
    ["model_retry", { reason: "the connection to the provider dropped", attempt: 1, of: 3, wait_ms: 2000 }],
  ];
  const cut = frames(...start);
  assert.equal(cut.streamText, "");
  assert.equal(cut.reasoning, "first call");
  assert.equal(cut.trajectory.some((event) => event.id === "live-answer"), false);
  assert.deepEqual(cut.notices.map((notice) => notice.text), ["The connection to the provider dropped. Trying again (1 of 3)."]);
  const again = frames(...start, ["model_retry", { reason: "the connection to the provider dropped", attempt: 2, of: 3, wait_ms: 5000 }]);
  assert.deepEqual(again.notices.map((notice) => notice.text), ["The connection to the provider dropped. Trying again (2 of 3)."]);
  const whole = frames(...start, ["reasoning_delta", { delta: "a thought" }], ["text_delta", { text: "the answer" }]);
  assert.equal(whole.streamText, "the answer");
  assert.equal(whole.reasoning, "first call\n\na thought");
  assert.deepEqual(whole.notices, []);
  // The extra try of a sub-agent is not about this answer.
  const other = frames(["text_delta", { text: "mine" }], ["model_retry", { agent: "a1", reason: "the connection to the provider dropped", attempt: 1, of: 3, wait_ms: 1 }]);
  assert.equal(other.streamText, "mine");
  // Without a connection everybody waits: it is said, and the answer so far stays.
  const gone = frames(["text_delta", { text: "mine" }], ["model_retry", { agent: "a1", reason: "x", attempt: 1, of: 3, wait_ms: 60000, offline: true }]);
  assert.equal(gone.streamText, "mine");
  assert.match(gone.notices[0]?.text ?? "", /no connection.*goes on by itself/);
  const ended = frames(...start, ["text_delta", { text: "half again" }], ["turn_ended", { status: "failed", exit_code: 1, reason: "x", go_on: true }]);
  assert.equal(ended.streamText, "");
  assert.equal(ended.trajectory.some((event) => event.id === "live-answer"), false);
  assert.equal(ended.outcome?.goOn, true);
  assert.deepEqual(ended.notices, []);
});

test("the steps of a worker with a name are none of the lead", () => {
  const list: [string, Record<string, unknown>][] = [
    ["agent_started", { agent: "ada", name: "Ada", task: "The page" }],
    ["tool_started", { id: "w1", tool: "write_file", args: "index.html", summary: "index.html", agent: "ada" }],
    ["tool_finished", { id: "w1", ok: true, summary: "index.html", agent: "ada" }],
    ["tool_started", { id: "l1", tool: "run_shell", args: "npm test", summary: "npm test" }],
  ];
  const state = list.reduce((before, [type, data], index) => reduceLive(before, { id: String(index + 1), type: type as never, data }, { now: 1000 }), createLiveState());
  assert.deepEqual(state.activity.map((step) => step.id), ["l1"]);
  assert.deepEqual(state.agents, []);
});
