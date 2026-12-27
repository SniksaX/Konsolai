// Tests for the multi-turn page helpers (R8/R13): no cross-session bleed, the
// running markers, and the snapshot/frame merge of the running UI.

import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import {
  moveState,
  removeActiveTurn,
  runningCount,
  runningSessionIds,
  approvalForTurn,
  isTerminalTurn,
  rememberTerminalTurn,
  runningTurnViews,
  sameTurnIds,
  sessionActivityLabel,
  sessionKey,
  shownOnly,
  stopIsOver,
  streamTargetsOf,
  turnById,
  turnForSession,
  upsertActiveTurn,
  withState,
  workspaceHasRunningTurn,
} from "../src/turns.ts";
import type { ActiveTurn, Question } from "../src/types.ts";

function activeTurn(overrides: Partial<ActiveTurn> = {}): ActiveTurn {
  return {
    turn_id: "turn-1",
    session_id: "session-1",
    workspace: "/tmp/u/shop",
    status: "running",
    started_at: "2026-12-02T10:00:00Z",
    intent: "build",
    model: "main",
    pending_question: null,
    last_event_id: "17",
    running: true,
    model_state: { phase: "thinking", tokens: 0, elapsed_ms: 1500 },
    running_tools: [
      {
        id: "call-1",
        tool: "run_shell",
        summary: "go test ./...",
        started_at: "2026-12-02T10:00:01Z",
        elapsed_ms: 800,
        waiting_for_answer: false,
        output: "snapshot output",
        truncated: false,
      },
    ],
    ...overrides,
  };
}

function liveStateWith(overrides: Partial<LiveState> = {}): LiveState {
  return { ...createLiveState(1_000), ...overrides };
}

test("sessionKey maps the draft and real sessions distinctly", () => {
  assert.equal(sessionKey(null), "");
  assert.equal(sessionKey(undefined), "");
  assert.equal(sessionKey(""), "");
  assert.equal(sessionKey("s1"), "s1");
});

test("withState and moveState only touch their own session", () => {
  const a = liveStateWith({ streamText: "a" });
  const states = { s1: a };
  const next = withState(states, "s2", (previous) => ({ ...previous, streamText: "b" }), () => createLiveState(2));
  assert.equal(next.s1, a);
  assert.equal(next.s2?.streamText, "b");
  // Unchanged updates return the same map.
  assert.equal(withState(next, "s1", (previous) => previous, () => createLiveState(3)), next);

  const moved = moveState({ "": a, s1: a }, "", "s1");
  assert.equal(moved[""], undefined);
  assert.equal(moved.s1, a);
});

test("turn lookup helpers follow the session and the workspace", () => {
  const one = activeTurn();
  const two = activeTurn({ turn_id: "turn-2", session_id: "session-2", workspace: "/tmp/other" });
  const turns = [one, two];
  assert.equal(turnForSession(turns, "session-2")?.turn_id, "turn-2");
  assert.equal(turnForSession(turns, "nope"), null);
  assert.equal(turnForSession(turns, null), null);
  assert.equal(turnById(turns, "turn-1")?.session_id, "session-1");
  assert.equal(turnById(turns, "nope"), null);
  assert.equal(workspaceHasRunningTurn(turns, "/tmp/u/shop")?.turn_id, "turn-1");
  assert.equal(workspaceHasRunningTurn(turns, "/tmp/u"), null);
  assert.deepEqual([...runningSessionIds(turns)].sort(), ["session-1", "session-2"]);
});

test("upsertActiveTurn, removeActiveTurn and sameTurnIds keep the list stable", () => {
  const one = activeTurn();
  const turns = upsertActiveTurn([], one);
  assert.equal(turns.length, 1);
  const replaced = upsertActiveTurn(turns, { ...one, model: "fast" });
  assert.equal(replaced.length, 1);
  assert.equal(replaced[0]?.model, "fast");
  const added = upsertActiveTurn(replaced, activeTurn({ turn_id: "turn-2", session_id: "session-2" }));
  assert.equal(added.length, 2);
  assert.equal(removeActiveTurn(added, "turn-1").length, 1);
  assert.equal(removeActiveTurn(added, "nope"), added);
  assert.equal(sameTurnIds(added, [one, activeTurn({ turn_id: "turn-2" })]), true);
  assert.equal(sameTurnIds(added, [one]), false);
});

test("runningTurnViews overlays the live frames on the server snapshot", () => {
  const turn = activeTurn();
  const live = liveStateWith({
    turn: { id: "turn-1", sessionId: "session-1", pending: false },
    modelState: { phase: "streaming", tokens: 42, elapsedMs: 2500 },
    question: null,
    toolOutputs: { "call-1": { text: "live output so far", truncated: false } },
    activity: [],
  });
  const now = 10_000;
  const views = runningTurnViews([turn], { "session-1": live }, now, new Set());
  assert.equal(views.length, 1);
  const view = views[0];
  assert.equal(view?.turnId, "turn-1");
  assert.equal(view?.sessionId, "session-1");
  assert.equal(view?.workspace, "/tmp/u/shop");
  assert.equal(view?.phase, "streaming");
  assert.equal(view?.tokens, 42);
  // The live phase elapsed wins over the (older) snapshot elapsed.
  assert.equal(view?.elapsedMs, 2500);
  assert.equal(view?.tools.length, 1);
  assert.equal(view?.tools[0]?.output, "live output so far");
  assert.equal(view?.waitingForAnswer, false);
});

test("runningTurnViews marks waiting questions and derived frame tools", () => {
  const turn = activeTurn({ running_tools: [] });
  const live = liveStateWith({
    turn: { id: "turn-1", sessionId: "session-1", pending: false },
    activity: [
      { id: "call-9", tool: "write_file", summary: "write a.go", status: "running", meta: null, durationNs: null, reason: null, inPlan: true, startedAtMs: 9_500 },
    ],
    question: {
      question_id: "q1",
      kind: "sensitive_write",
      title: "Write a.go?",
      detail: "",
      choices: [{ label: "approve", decision: "approve" }, { label: "reject", decision: "reject" }],
    },
  });
  const views = runningTurnViews([turn], { "session-1": live }, 10_000, new Set(["turn-1"]));
  assert.equal(views[0]?.waitingForAnswer, true);
  assert.equal(views[0]?.stopping, true);
  assert.equal(views[0]?.tools[0]?.id, "call-9");
  assert.equal(views[0]?.tools[0]?.elapsedMs, 500);
  assert.equal(views[0]?.tools[0]?.waitingForAnswer, true);
});

test("runningTurnViews only reads its own session state (no bleed)", () => {
  const one = activeTurn();
  const two = activeTurn({ turn_id: "turn-2", session_id: "session-2", model: "fast" });
  const states = {
    "session-1": liveStateWith({ modelState: { phase: "thinking", tokens: 1, elapsedMs: 100 } }),
    "session-2": liveStateWith({ modelState: { phase: "streaming", tokens: 99, elapsedMs: 900 } }),
  };
  const views = runningTurnViews([one, two], states, 10_000, new Set());
  assert.equal(views[0]?.phase, "thinking");
  assert.equal(views[0]?.tokens, 1);
  assert.equal(views[1]?.phase, "streaming");
  assert.equal(views[1]?.tokens, 99);
});

test("sessionActivityLabel and runningCount describe the selected/all turns", () => {
  assert.equal(sessionActivityLabel(undefined, null), null);
  assert.equal(sessionActivityLabel(liveStateWith({ turn: { id: "t", sessionId: "s", pending: false } }), null), "running");
  const waiting = liveStateWith({
    question: {
      question_id: "q",
      kind: "plan_approval",
      title: "Approve?",
      detail: "",
      choices: [],
    },
  });
  assert.equal(sessionActivityLabel(waiting, null), "waiting for you");
  assert.equal(sessionActivityLabel(undefined, activeTurn()), "running");
  assert.equal(sessionActivityLabel(undefined, activeTurn({ pending_question: waiting.question ?? null })), "waiting for you");

  const pending = liveStateWith({ turn: { id: "pending", sessionId: "", pending: true } });
  assert.equal(runningCount([], { "": pending }), 1);
  assert.equal(runningCount([activeTurn()], { "session-1": liveStateWith({ turn: { id: "turn-1", sessionId: "session-1", pending: false } }) }), 1);
  assert.equal(runningCount([activeTurn()], {}), 1);
});

test("F1 approvalForTurn carries the session mode and only falls back for drafts", () => {
  // A session's own approval_mode always wins over the process default.
  assert.equal(approvalForTurn("ask", "all_safe"), "ask");
  assert.equal(approvalForTurn("all_safe", "ask"), "all_safe");
  // A brand-new draft (no session detail yet) uses the process default.
  assert.equal(approvalForTurn(undefined, "all_safe"), "all_safe");
  assert.equal(approvalForTurn(undefined, "ask"), "ask");
  assert.equal(approvalForTurn(undefined, undefined), "ask");
  assert.equal(approvalForTurn(null, "nonsense" as never), "ask");
});

test("F11 rememberTerminalTurn keeps finished ids bounded and queryable", () => {
  const finished = new Set<string>();
  assert.equal(isTerminalTurn(finished, "turn-1"), false);
  rememberTerminalTurn(finished, "turn-1");
  assert.equal(isTerminalTurn(finished, "turn-1"), true);
  // Re-remembering moves the id to the newest position and does not duplicate.
  rememberTerminalTurn(finished, "turn-1");
  assert.deepEqual([...finished], ["turn-1"]);
  rememberTerminalTurn(finished, "", 200);
  assert.equal(finished.size, 1);
  for (let index = 0; index < 205; index += 1) {
    rememberTerminalTurn(finished, `t-${index}`, 5);
  }
  assert.equal(finished.size, 5);
  assert.equal(isTerminalTurn(finished, "turn-1"), false);
  assert.equal(isTerminalTurn(finished, "t-204"), true);
});

test("a stop is over with the last question, not with the question that was open", () => {
  const ask = (id: string, kind: string): Question => ({ question_id: id, kind, title: "", detail: "", choices: [] }) as Question;
  assert.equal(stopIsOver(undefined, ""), false);
  assert.equal(stopIsOver(liveStateWith(), ""), false, "the turn still stops");
  assert.equal(stopIsOver(liveStateWith({ question: ask("q1", "host_command") }), "q1"), false);
  assert.equal(stopIsOver(liveStateWith({ question: ask("q2", "keep_files") }), "q1"), true);
  assert.equal(stopIsOver(liveStateWith({ question: ask("q2", "keep_files") }), ""), true);
  // Stop at the last question: it comes back under a new id, or its answer was faster.
  const open = ask("q2", "keep_files");
  assert.equal(stopIsOver(liveStateWith({ question: open, review: { question: open, decision: null } }), "q2"), false);
  assert.equal(stopIsOver(liveStateWith({ question: ask("q3", "keep_files") }), "q2"), true);
  assert.equal(stopIsOver(liveStateWith({ review: { question: open, decision: "continue" } }), "q2"), true);
});

test("a tab reads the events of the chat it shows, and no others", () => {
  const running = (id: string, pending = false): LiveState => ({ ...createLiveState(), turn: { id: `turn-${id}`, sessionId: id, pending } });
  const states = { a: running("a"), b: running("b"), c: running("c", true) };
  assert.deepEqual(streamTargetsOf(states, "b"), [{ turnId: "turn-b", key: "b" }]);
  assert.deepEqual(streamTargetsOf(states, "c"), [], "the server has not named this turn yet");
  assert.deepEqual(streamTargetsOf(states, "d"), []);
});

test("the question of a chat that is not shown comes from the server", () => {
  const old = { question_id: "q-old", kind: "remote_confirm", title: "t", detail: "", choices: [] } as unknown as Question;
  const states = { "session-1": { ...createLiveState(), question: old } };
  const view = (shown: string): string | undefined =>
    runningTurnViews([activeTurn()], shownOnly(states, shown), 0, new Set())[0]?.pendingQuestion?.question_id;
  assert.equal(view("session-1"), "q-old");
  assert.equal(view("session-2"), undefined, "it was answered in another tab");
});
