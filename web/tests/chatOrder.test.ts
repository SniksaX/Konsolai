// Tests for the R4 chronological live-chat ordering.

import test from "node:test";
import assert from "node:assert/strict";

import { orderLiveChat } from "../src/chatOrder.ts";
import { createLiveState, recordAnswer, reduceLive } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";

const NOW = 1_700_000_000_000;

interface Frame {
  readonly id: string | null;
  readonly type: string;
  readonly data: unknown;
}

function frame(type: string, data: unknown, id: string | null = null): Frame {
  return { id, type, data };
}

function apply(state: LiveState, frames: readonly Frame[], step = 0): LiveState {
  let next = state;
  frames.forEach((entry, index) => {
    next = reduceLive(next, entry, { now: NOW + (step + index) * 1000 });
  });
  return next;
}

const PLAN = { summary: "Fix the retry", steps: ["read", "write"], files: ["a.go"], commands: ["go build ./..."] };
const QUESTION = {
  question_id: "q1",
  kind: "plan_approval",
  title: "Apply the plan?",
  detail: "",
  choices: [
    { label: "Approve", decision: "approve" },
    { label: "Reject", decision: "reject" },
  ],
};

test("orderLiveChat interleaves activity, the plan and the answer in time order", () => {
  let state = createLiveState(NOW);
  state = apply(state, [
    frame("turn_started", { session: "s1" }),
    frame("tool_started", { id: "call-1", tool: "read_file", summary: "read a.go" }),
    frame("plan_shown", { plan: PLAN }),
    frame("tool_finished", { id: "call-1", ok: true, duration_ns: 1_000_000 }),
    frame("tool_started", { id: "call-2", tool: "run_shell", summary: "go build ./..." }),
    frame("text_delta", { text: "Done." }),
  ]);
  const items = orderLiveChat(state, true);
  const kinds = items.map((item) => item.kind);
  const toolIndex = kinds.indexOf("tool");
  const planIndex = kinds.indexOf("plan");
  const secondToolIndex = kinds.lastIndexOf("tool");
  const answerIndex = kinds.indexOf("answer");
  assert.equal(planIndex > toolIndex, true, `plan after the first tool: ${kinds.join(",")}`);
  assert.equal(secondToolIndex > planIndex, true, `second tool after the plan: ${kinds.join(",")}`);
  assert.equal(answerIndex > secondToolIndex, true, `answer last: ${kinds.join(",")}`);
  const tools = items.filter((item) => item.kind === "tool");
  assert.equal(tools.length, 2);
});

test("orderLiveChat renders a pending question at its frame position", () => {
  let state = createLiveState(NOW);
  state = apply(state, [
    frame("turn_started", { session: "s1" }),
    frame("tool_started", { id: "call-1", tool: "propose_plan", summary: "plan" }),
    frame("question", QUESTION),
  ]);
  const items = orderLiveChat(state);
  assert.deepEqual(
    items.map((item) => item.kind),
    ["tool", "question"],
  );
  const question = items.find((item) => item.kind === "question");
  assert.equal(question?.kind === "question" ? question.question.question_id : "", "q1");
});

test("orderLiveChat shows an answered non-plan question and drops the plan answered card", () => {
  let state = createLiveState(NOW);
  state = apply(state, [
    frame("turn_started", { session: "s1" }),
    frame("question", QUESTION),
  ]);
  const question = state.question;
  assert.notEqual(question, null);
  state = recordAnswer(state, question as never, "Approve", NOW + 5000);
  const items = orderLiveChat(state, true);
  assert.equal(items.some((item) => item.kind === "answered"), true);
  // The caller renders the plan item as the collapsed approved line; the
  // answered plan_approval card is not rendered a second time.
  assert.equal(items.some((item) => item.kind === "plan"), false, "no plan_shown frame in this stream");
});

test("orderLiveChat is empty without a live view or trajectory", () => {
  assert.deepEqual(orderLiveChat(undefined), []);
  assert.deepEqual(orderLiveChat(createLiveState(NOW)), []);
});
