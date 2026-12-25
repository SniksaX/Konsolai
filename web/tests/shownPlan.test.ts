// The plan that Auto shows before the first change: read from the question and
// from the stored turn, with its answer.

import test from "node:test";
import assert from "node:assert/strict";

import { answerLabel, answerRequest } from "../src/answer.ts";
import { shouldRenderAnsweredQuestion, shouldRenderQuestion } from "../src/approval.ts";
import { attachActiveTurn, beginTurn, readActiveTurn, recordAnswer, reduceLive } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { waitingText } from "../src/review.ts";
import { askReason, livePlans, planNote, readShowPlan, storedPlans } from "../src/shownPlan.ts";
import type { Message, Question, SessionAction } from "../src/types.ts";

const PLAN = { title: "To-do app", steps: [{ what: "Server", how: "Express" }, { what: "Tests", how: "" }], why: "One server is enough", needs_network: true, because: "this is a new project" };
const ASK = {
  question_id: "q1", kind: "show_plan", title: "Build it like this?", detail: "the plan as text", plan: PLAN,
  choices: [{ label: "Build it", decision: "approve" }, { label: "Change something", decision: "change" }, { label: "Stop", decision: "reject" }], default: "reject",
};
const frame = (state: LiveState, id: number, type: string, data: unknown): LiveState => reduceLive(state, { id: String(id), type, data }, { now: 1000 });
const asked = (): LiveState => frame(beginTurn("s1", 0), 5, "question", ASK);

test("a plan needs a step; hidden characters are shown", () => {
  assert.deepEqual(readShowPlan(PLAN), PLAN);
  for (const bad of [null, "x", {}, { steps: [] }, { steps: [{ how: "only how" }, 3] }]) {
    assert.equal(readShowPlan(bad), null);
  }
  const hidden = readShowPlan({ steps: [{ what: "a\u202Eb" }] });
  assert.equal(hidden?.steps[0]?.what.includes("\u202E"), false);
  assert.deepEqual({ title: hidden?.title, why: hidden?.why, network: hidden?.needs_network, because: hidden?.because }, { title: "", why: "", network: false, because: "" });
});

test("why it asks, and the text under the steps", () => {
  assert.equal(askReason("this is a new project"), "Auto asks because this is a new project");
  assert.equal(askReason("the plan of the turn before"), "This is the plan of the turn before");
  assert.equal(askReason(""), "");
  assert.equal(planNote(readShowPlan(PLAN)!), "One server is enough. It needs packages from the network, and asks before it gets them.");
  assert.equal(planNote({ ...PLAN, why: "", needs_network: false }), "");
});

test("the question carries the plan, always asks, and its text answer is sent", () => {
  const { question } = asked();
  assert.deepEqual(question?.plan, PLAN);
  for (const mode of ["ask", "all_safe"] as const) {
    assert.equal(shouldRenderQuestion("show_plan", mode), true);
    assert.equal(shouldRenderQuestion("start_app", mode), true);
  }
  assert.equal(shouldRenderAnsweredQuestion("show_plan", "ask"), false, "the plan line says it");
  assert.match(waitingText(question as Question), /plan/);
  assert.deepEqual(answerRequest(question as Question, "change", "use Go"), { question_id: "q1", decision: "change", text: "use Go" });
  assert.match(answerLabel(question as Question, "change", "use Go"), /use Go/);
});

test("a live plan: open in its card, then with its answer", () => {
  const live = asked();
  const question = live.question as Question;
  assert.deepEqual(livePlans(live.shownPlans, "q1", true), []);
  const answer = (decision: "approve" | "change" | "reject", text = "") =>
    livePlans(recordAnswer(live, question, "", 0, decision, text).shownPlans, null, true).map((shown) => [shown.answer, shown.text]);
  assert.deepEqual(answer("approve"), [["approved", ""]]);
  assert.deepEqual(answer("change", "use Go"), [["changed", "use Go"]]);
  assert.deepEqual(answer("reject"), [["stopped", ""]]);
  // The turn was stopped while the question was open.
  assert.equal(livePlans(live.shownPlans, null, false)[0]?.answer, "stopped");
});

test("an answer in another tab comes with the end of the call", () => {
  const ended = (meta: string): unknown =>
    frame(frame(asked(), 6, "tool_started", { id: "c1", tool: "show_plan" }), 7, "tool_finished", { id: "c1", tool: "show_plan", ok: true, meta }).shownPlans.map((shown) => [shown.answer, shown.text]);
  assert.deepEqual(ended("approved"), [["approved", ""]]);
  assert.deepEqual(ended("changed: use Go"), [["changed", "use Go"]]);
  assert.deepEqual(ended("stopped"), [["stopped", ""]]);
  assert.deepEqual(ended("nobody can answer"), [["shown", ""]]);
});

test("a page that attaches to the turn has the plan of the open question once", () => {
  const active = readActiveTurn({ turn_id: "t1", session_id: "s1", status: "active", started_at: "2026-12-08T12:00:00Z", pending_question: ASK });
  assert.ok(active !== null);
  const attached = attachActiveTurn(active!, 1000);
  assert.deepEqual(attached.shownPlans.map((shown) => shown.id), ["q1"]);
  const replayed = frame(frame(attached, 1, "turn_started", { session: "s1", intent: "act", model: "m" }), 2, "question", ASK);
  assert.deepEqual(replayed.shownPlans.map((shown) => shown.id), ["q1"]);
});

test("stored plans: the words come from the call, the answer from the action", () => {
  const messages = [
    { seq: 2, role: "assistant", content: "", html: null, tool_call_id: null, cwd: null, tool_calls: ["c1", "c2", "c3", "c4"].map((id) => ({ id, type: "function", function: { name: "show_plan", arguments: id === "c4" ? "{" : JSON.stringify(PLAN) } })) },
  ] as unknown as readonly Message[];
  const action = (id: string, decision: string, output = "", is_error = false) => ({ seq: 3, tool: "show_plan", target: "", call_id: id, decision, output, is_error }) as unknown as SessionAction;
  const plans = storedPlans(
    [
      action("c1", "rejected", "The user wants another plan. He says: use Go"),
      action("c2", "invalid", "a plan needs steps", true),
      action("c2", "rejected", "The user stopped the turn at this plan."),
      action("c3", "approved"),
      action("c4", "approved"),
    ],
    messages,
  );
  assert.deepEqual(plans.map((shown) => [shown.id, shown.answer, shown.text, shown.plan.title]), [["c1", "changed", "use Go", "To-do app"], ["c2", "stopped", "", "To-do app"], ["c3", "approved", "", "To-do app"]]);
});
