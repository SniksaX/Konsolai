// v0.8.2 SSR: the clarifying question card, from a live frame and from the
// pending question of a reopened tab.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ClarifyCard } from "../src/components/ChatView";
import { attachActiveTurn, readActiveTurn, readQuestionLoose } from "../src/live";

const CLARIFY = {
  question_id: "q-clarify",
  kind: "clarify",
  title: "Which rename do you mean?",
  detail: "",
  options: ["rename the file", "rename the function", "rename both"],
  choices: [
    { label: "1", decision: "option_1" },
    { label: "2", decision: "option_2" },
    { label: "3", decision: "option_3" },
    { label: "Something else", decision: "option_4" },
    { label: "Skip", decision: "skip" },
  ],
};

function render(question: unknown, extra: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(ClarifyCard, {
      question: readQuestionLoose(question),
      answering: false,
      onAnswer: () => {},
      onCancel: () => {},
      ...extra,
    }),
  );
}

test("v0.8.2 ClarifyCard: question, options 1 to 3, something else, skip and cancel with their keys", () => {
  const html = render(CLARIFY);
  assert.match(html, /aria-label="Clarifying question"/);
  assert.match(html, /Which rename do you mean\?/);
  assert.match(html, /rename the file/);
  assert.match(html, /rename the function/);
  assert.match(html, /rename both/);
  assert.match(html, /Something else/);
  assert.match(html, /<kbd class="clarify-key">s<\/kbd> Skip</);
  assert.match(html, /<kbd class="clarify-key">c<\/kbd> Cancel</);
  const keys = [...html.matchAll(/<kbd class="clarify-key">([^<]+)<\/kbd>/g)].map((m) => m[1]);
  assert.deepEqual(keys, ["1", "2", "3", "4", "c", "s"]);
  assert.doesNotMatch(html, /clarify-other__input/);
});

test("v0.8.2 ClarifyCard: option 4 opens a text field capped at 500 characters", () => {
  const html = render(CLARIFY, { initialTyping: true });
  assert.match(html, /class="clarify-other__input"/);
  assert.match(html, /maxLength="500"|maxlength="500"/);
  assert.match(html, /aria-label="Something else"/);
});

test("v0.8.2 ClarifyCard: answering disables every choice", () => {
  const html = render(CLARIFY, { answering: true });
  const buttons = html.match(/<button[^>]*>/g) ?? [];
  assert.ok(buttons.length >= 6);
  for (const button of buttons) {
    assert.match(button, /disabled/);
  }
});

test("v0.8.2 ClarifyCard: a reopened tab renders the pending question from the active turn", () => {
  const active = readActiveTurn({
    turn_id: "t1",
    session_id: "s1",
    status: "running",
    started_at: new Date(0).toISOString(),
    intent: "act",
    model: "test",
    pending_question: CLARIFY,
    last_event_id: 4,
  });
  assert.ok(active);
  const state = attachActiveTurn(active, 0);
  assert.ok(state.question);
  const html = render(state.question);
  assert.match(html, /Which rename do you mean\?/);
  assert.match(html, /rename the function/);
});
