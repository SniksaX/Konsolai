// The stages of a turn in the side column: a turn in the sealed copy, one with
// a plan, and the stored end of the last one.

import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { turnStages } from "../src/stages.ts";
import type { Question, Review, SessionDetail, TurnFlow } from "../src/types.ts";

const TURN = { id: "t1", sessionId: "s1", pending: false };

function live(more: Partial<LiveState>): LiveState {
  return { ...createLiveState(0), turn: TURN, tryFirst: true, ...more };
}

function question(kind: string, review?: Partial<Review>): Question {
  return { question_id: "q", kind, title: "", detail: "", choices: [], ...(review !== undefined ? { review: { added: 0, removed: 0, packages: 0, ...review } } : {}) } as Question;
}

function did(...tools: string[]): LiveState["activity"] {
  return tools.map((tool, index) => ({ id: `c${index}`, tool })) as unknown as LiveState["activity"];
}

function stored(flow: Partial<TurnFlow>): SessionDetail {
  return { turns: [{ user_seq: 1, flow: { flow: "plan_first", outcome: "old" } }, { user_seq: 5, flow }] } as unknown as SessionDetail;
}

/** One line per stage: its name, its state, and its note. */
function lines(state: LiveState | undefined, session: SessionDetail | null = null, active = false): readonly string[] | null {
  const stages = turnStages(session, state, active);
  return stages === null ? null : stages.map((stage) => [stage.label, stage.state, ...(stage.note.length > 0 ? [stage.note] : [])].join(" | "));
}

const PASSED = { command: "npm test", again: true, result: "passed" as const, text: "passed", exit: 0, millis: 1200 };

test("sealed: it works, then asks for more, then goes on", () => {
  assert.deepEqual(lines(live({ activity: did("read_file", "propose_plan", "run_shell") })), [
    "Your request | done", "Sealed copy | now | 2 steps", "Check again | next", "Your yes | next", "Your project | next",
  ]);
  assert.deepEqual(lines(live({ question: question("host_command"), activity: did("run_shell") })), [
    "Your request | done", "Sealed copy | you | asks you", "Check again | next", "Your yes | next", "Your project | next",
  ]);
  assert.equal(lines(live({ activity: did("run_shell") }))?.[1], "Sealed copy | now | 1 step");
});

test("sealed: the last check runs, then the question waits", () => {
  assert.deepEqual(lines(live({ question: question("check_running"), activity: did("run_shell") })), [
    "Your request | done", "Sealed copy | done | 1 step", "Check again | now | running", "Your yes | next", "Your project | next",
  ]);
  const asks = (check: Partial<Review>): string | undefined => {
    const asked = question("keep_files", check);
    const shown = lines(live({ question: asked, review: { question: asked, decision: null } }));
    assert.equal(shown?.[1], "Sealed copy | done");
    assert.equal(shown?.[3], "Your yes | you");
    assert.equal(shown?.[4], "Your project | next");
    return shown?.[2];
  };
  assert.equal(asks({ check: PASSED }), "Check again | done | 1.2 s");
  assert.equal(asks({ check: { ...PASSED, result: "failed", exit: 1 } }), "Check again | bad | 1.2 s");
  assert.equal(asks({ check: { ...PASSED, result: "unclear" } }), "Check again | warn | 1.2 s");
  assert.equal(asks({ check: { ...PASSED, again: false, result: "unclear" } }), "Check again | warn | not run again");
  assert.equal(asks({}), "Check again | warn | no check");
});

test("sealed: after Change something the check of before says nothing about the new work", () => {
  const review = { question: question("keep_files", { check: PASSED }), decision: "change" as const };
  assert.deepEqual(lines(live({ review })), ["Your request | done", "Sealed copy | now", "Check again | next", "Your yes | next", "Your project | next"]);
});

test("sealed: the end in this page", () => {
  const asked = question("keep_files", { check: PASSED });
  const over = { turn: null, outcome: { status: "finished" as const, exitCode: 0 } };
  assert.deepEqual(lines(live({ ...over, review: { question: asked, decision: "approve" }, kept: { size: ["3 files", "35 packages"], commit: true, undo: true } })), [
    "Your request | done", "Sealed copy | done", "Check again | done | 1.2 s", "Your yes | done", "Your project | done | 3 files",
  ]);
  assert.deepEqual(lines(live({ ...over, review: { question: asked, decision: "reject" } })), [
    "Your request | done", "Sealed copy | done", "Check again | done | 1.2 s", "Your yes | done | no", "Your project | next | nothing kept",
  ]);
  for (const status of ["failed", "aborted"] as const) {
    assert.deepEqual(lines(live({ turn: null, outcome: { status, exitCode: 1 } })), [
      "Your request | done", "Sealed copy | bad", "Check again | next", "Your yes | next", "Your project | next | nothing kept",
    ]);
  }
  // An undo is known only from the stored end.
  const undone = stored({ flow: "try_first", outcome: "kept", kept: 3, check: "exit 0", steps: 2, undone: true });
  assert.equal(lines(live({ ...over, kept: { size: ["3 files"], commit: true, undo: true } }), undone)?.[4], "Your project | next | undone");
});

test("plan first: the plan, the approval, the work, the answer", () => {
  const plan = { summary: "plan: x", steps: ["a"] };
  const first = (more: Partial<LiveState>) => lines(live({ tryFirst: false, ...more }));
  assert.deepEqual(first({}), ["Your request | done", "Plan | now", "Your approval | next", "Work | next", "Answer | next"]);
  assert.deepEqual(first({ plan, question: question("plan_approval") }), ["Your request | done", "Plan | done", "Your approval | you", "Work | next", "Answer | next"]);
  assert.deepEqual(first({ plan, activity: did("propose_plan", "write_file") }), ["Your request | done", "Plan | done", "Your approval | done", "Work | now | 1 step", "Answer | next"]);
  assert.deepEqual(first({ plan, activity: did("write_file"), question: question("sensitive_write") }), ["Your request | done", "Plan | done", "Your approval | done", "Work | you | asks you", "Answer | next"]);
  assert.deepEqual(first({ plan, activity: did("write_file"), streamText: "Done" }), ["Your request | done", "Plan | done", "Your approval | done", "Work | done | 1 step", "Answer | now"]);
  assert.deepEqual(first({ plan, activity: did("write_file"), turn: null, outcome: { status: "finished", exitCode: 0 } }), [
    "Your request | done", "Plan | done", "Your approval | done", "Work | done | 1 step", "Answer | done",
  ]);
});

test("stored: the end of the last turn, not of an earlier one", () => {
  const end = (flow: Partial<TurnFlow>) => lines(undefined, stored({ flow: "try_first", ...flow }));
  assert.deepEqual(end({ outcome: "kept", kept: 1, check: "exit 0", steps: 4 }), [
    "Your request | done", "Sealed copy | done | 4 steps", "Check again | done", "Your yes | done", "Your project | done | 1 file",
  ]);
  assert.deepEqual(end({ outcome: "dropped", check: "exit 2" }), [
    "Your request | done", "Sealed copy | done", "Check again | bad | exit 2", "Your yes | done | no", "Your project | next | nothing kept",
  ]);
  assert.deepEqual(end({ outcome: "stopped", check: "none" }), [
    "Your request | done", "Sealed copy | warn", "Check again | warn | no check", "Your yes | next", "Your project | next | nothing kept",
  ]);
  assert.deepEqual(end({ outcome: "no changes" }), [
    "Your request | done", "Sealed copy | done", "Check again | next", "Your yes | next", "Your project | next | no changes",
  ]);
  assert.equal(end({ outcome: "kept", check: "not rechecked" })?.[2], "Check again | warn | not rechecked");
  assert.equal(end({ outcome: "kept", kept: 2, undone: true })?.[4], "Your project | next | undone");
  assert.deepEqual(end({ flow: "plan_first", outcome: "finished", steps: 1 }), ["Your request | done", "Plan and work | done | 1 step", "Answer | done"]);
  assert.deepEqual(end({ flow: "plan_first", outcome: "not finished" }), ["Your request | done", "Plan and work | warn", "Answer | warn | not finished"]);
});

test("no stages when nobody knows how the turn works", () => {
  assert.equal(lines(undefined), null);
  assert.equal(lines(live({ tryFirst: null })), null);
  assert.equal(lines(undefined, { turns: [{ user_seq: 1 }] } as unknown as SessionDetail), null);
  // While a new turn runs, the end of the one before is not its state.
  assert.equal(lines(live({ tryFirst: null }), stored({ flow: "try_first", outcome: "kept" })), null);
  assert.equal(lines(undefined, stored({ flow: "try_first", outcome: "kept" }), true), null);
  // A plain answer without a plan.
  assert.equal(lines(live({ tryFirst: false, turn: null, outcome: { status: "finished", exitCode: 0 } })), null);
});
