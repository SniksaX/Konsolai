// Tests for the decision on a plan.

import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState, recordAnswer, readQuestion } from "../src/live.ts";
import { planApprovedFromLive } from "../src/plan.ts";

test("R4 planApprovedFromLive reads the last plan_approval answer", () => {
  assert.equal(planApprovedFromLive(undefined), null);
  const base = createLiveState(1);
  const question = readQuestion({
    question_id: "q1",
    kind: "plan_approval",
    title: "Apply the plan?",
    detail: "",
    choices: [
      { label: "Approve", decision: "approve" },
      { label: "Reject", decision: "reject" },
    ],
  });
  assert.notEqual(question, null);
  const approved = recordAnswer(base, question as never, "Approve", 2);
  assert.equal(planApprovedFromLive(approved), true);
  const rejected = recordAnswer(base, question as never, "Reject", 2);
  assert.equal(planApprovedFromLive(rejected), false);
  // A non-plan answer does not decide the plan state.
  const other = readQuestion({
    question_id: "q2",
    kind: "sensitive_write",
    title: "Write?",
    detail: "",
    choices: [{ label: "Approve", decision: "approve" }],
  });
  assert.equal(planApprovedFromLive(recordAnswer(base, other as never, "Approve", 2)), null);
});
