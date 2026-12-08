// v0.8.2: the clarifying question on the page: keys, typed answer rules,
// answered label, the reader keeping the options, and the pending question of
// a reopened tab.
import test from "node:test";
import assert from "node:assert/strict";

import { CLARIFY_TEXT_MAX, clarifyAnswerLabel, clarifyKeyAction, clarifyOptions, clarifyText } from "../src/clarify.ts";
import { attachActiveTurn, readActiveTurn, readQuestion } from "../src/live.ts";
import { shouldRenderAnsweredQuestion, shouldRenderQuestion } from "../src/approval.ts";

const OPTIONS = ["rename the file", "rename the function", "rename both"];

const CLARIFY = {
  question_id: "q-clarify",
  kind: "clarify",
  title: "Which rename do you mean?",
  detail: "",
  options: OPTIONS,
  default: "skip",
  choices: [
    { label: "1", decision: "option_1" },
    { label: "2", decision: "option_2" },
    { label: "3", decision: "option_3" },
    { label: "Something else", decision: "option_4" },
    { label: "Skip", decision: "skip" },
  ],
};

test("clarify keys: 1 to 3 pick, 4 types, s skips, c cancels", () => {
  assert.deepEqual(clarifyKeyAction("1", false), { kind: "option", decision: "option_1" });
  assert.deepEqual(clarifyKeyAction("2", false), { kind: "option", decision: "option_2" });
  assert.deepEqual(clarifyKeyAction("3", false), { kind: "option", decision: "option_3" });
  assert.deepEqual(clarifyKeyAction("4", false), { kind: "type" });
  assert.deepEqual(clarifyKeyAction("s", false), { kind: "skip" });
  assert.deepEqual(clarifyKeyAction("S", false), { kind: "skip" });
  assert.deepEqual(clarifyKeyAction("c", false), { kind: "cancel" });
  for (const key of ["5", "0", "y", "Enter", "Escape", " "]) {
    assert.equal(clarifyKeyAction(key, false), null, key);
  }
});

test("clarify keys: nothing is taken over while typing or with a modifier", () => {
  for (const key of ["1", "4", "s", "c"]) {
    assert.equal(clarifyKeyAction(key, true), null, `typing ${key}`);
    assert.equal(clarifyKeyAction(key, false, true), null, `modified ${key}`);
  }
});

test("clarify text: trimmed, capped at 500, empty is not sendable", () => {
  assert.equal(clarifyText("  only the file  "), "only the file");
  assert.equal(clarifyText(""), null);
  assert.equal(clarifyText(" \n\t "), null);
  const long = clarifyText("x".repeat(CLARIFY_TEXT_MAX + 80));
  assert.equal(long?.length, CLARIFY_TEXT_MAX);
});

test("clarify answered label: the option text, the typed answer or Skipped", () => {
  assert.equal(clarifyAnswerLabel(CLARIFY, "option_2"), "rename the function");
  assert.equal(clarifyAnswerLabel(CLARIFY, "option_4", "only the test"), "only the test");
  assert.equal(clarifyAnswerLabel(CLARIFY, "skip"), "Skipped");
});

test("the question reader keeps the clarify options and choices", () => {
  const q = readQuestion(CLARIFY);
  assert.equal(q?.kind, "clarify");
  assert.deepEqual(q?.options, OPTIONS);
  assert.deepEqual(
    q?.choices.map((choice) => choice.decision),
    ["option_1", "option_2", "option_3", "option_4", "skip"],
  );
  assert.deepEqual(clarifyOptions(q ?? CLARIFY), OPTIONS);
  // Other kinds gain no options key.
  const plain = readQuestion({ question_id: "q2", kind: "plan_approval", title: "t", detail: "", choices: [] });
  assert.equal(plain?.options, undefined);
});

test("a pending clarify question appears after a reload, from the active turn", () => {
  const active = readActiveTurn({
    turn_id: "t1",
    session_id: "s1",
    status: "running",
    started_at: new Date(0).toISOString(),
    intent: "act",
    model: "test",
    pending_question: CLARIFY,
    last_event_id: 9,
  });
  assert.ok(active);
  const state = attachActiveTurn(active, 0);
  assert.equal(state.question?.question_id, "q-clarify");
  assert.equal(state.question?.kind, "clarify");
  assert.deepEqual(state.question?.options, OPTIONS);
});

test("the clarify card renders in every approval mode", () => {
  assert.equal(shouldRenderQuestion("clarify", "all_safe"), true);
  assert.equal(shouldRenderQuestion("clarify", "ask"), true);
  assert.equal(shouldRenderAnsweredQuestion("clarify", "all_safe"), true);
  assert.equal(shouldRenderQuestion("plan_approval", "all_safe"), false);
});
