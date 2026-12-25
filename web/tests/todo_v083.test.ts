// v0.8.3 group 3: the state of an approved plan: plan_progress frames,
// the active-turn snapshot and the view.

import test from "node:test";
import assert from "node:assert/strict";

import { attachActiveTurn, beginTurn, readActiveTurn, reduceLive, settleStoredTurn } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { todoView } from "../src/todo.ts";

const NOW = Date.parse("2026-12-08T12:00:00Z");
const STEPS = ["write loader.go", "write loader_test.go", "run go test"];

function at(ms: number): string {
  return new Date(ms).toISOString();
}

function planned(): LiveState {
  let state = beginTurn("s1", NOW);
  state = reduceLive(state, { id: "1", type: "turn_started", data: { session: "s1", intent: "build", model: "m" } }, { now: NOW });
  state = reduceLive(state, { id: "2", type: "plan_shown", data: { plan: { summary: "add the loader", steps: STEPS } } }, { now: NOW });
  return reduceLive(state, { id: "3", type: "plan_progress", data: { step: 1, status: "in_progress", started_at: at(NOW) } }, { now: NOW });
}

test("v0.8.3 plan_progress frames build the to-do list; unknown statuses and steps are ignored", () => {
  let state = planned();
  state = reduceLive(state, { id: "4", type: "plan_progress", data: { step: 1, status: "done", note: "Loader written", started_at: at(NOW + 4000) } }, { now: NOW + 4000 });
  state = reduceLive(state, { id: "5", type: "plan_progress", data: { step: 2, status: "in_progress", started_at: at(NOW + 4000) } }, { now: NOW + 4000 });
  state = reduceLive(state, { id: "6", type: "plan_progress", data: { step: 2, status: "finished" } }, { now: NOW + 5000 });
  state = reduceLive(state, { id: "7", type: "plan_progress", data: { step: 0, status: "done" } }, { now: NOW + 5000 });
  assert.deepEqual(state.planProgress, [
    { step: 1, status: "done", note: "Loader written", startedAtMs: NOW, endedAtMs: NOW + 4000 },
    { step: 2, status: "in_progress", startedAtMs: NOW + 4000 },
  ]);
  const view = todoView(STEPS, state.planProgress, state.planEnded);
  assert.equal(view?.header, "Plan, step 2 of 3: write loader_test.go");
  assert.deepEqual(view?.items.map((item) => item.status), ["done", "in_progress", "pending"]);
});

test("v0.8.3 at turn end a step never reported shows not reported, never done", () => {
  let state = planned();
  state = reduceLive(state, { id: "4", type: "plan_progress", data: { step: 1, status: "done", started_at: at(NOW + 1000) } }, { now: NOW + 1000 });
  state = reduceLive(state, { id: "5", type: "plan_progress", data: { step: 2, status: "in_progress", started_at: at(NOW + 1000) } }, { now: NOW + 1000 });
  state = reduceLive(state, { id: "6", type: "turn_ended", data: { status: "finished", exit_code: 0 } }, { now: NOW + 3000 });
  assert.equal(state.planEnded, true);
  const view = todoView(STEPS, state.planProgress, state.planEnded);
  assert.deepEqual(view?.items.map((item) => item.status), ["done", "not_reported", "not_reported"]);
  assert.equal(view?.header, "Plan: 1 of 3 done, 2 not reported");
  // The settled turn keeps the list until the next turn starts.
  const settled = settleStoredTurn(state);
  assert.equal(settled.planProgress.length, 2);
  assert.equal(settled.planEnded, true);
  const next = reduceLive(settled, { id: "7", type: "turn_started", data: { session: "s1", intent: "act", model: "m" } }, { now: NOW + 20_000 });
  assert.deepEqual(next.planProgress, []);
});

test("v0.8.3 a new plan clears the old progress", () => {
  let state = planned();
  state = reduceLive(state, { id: "5", type: "plan_shown", data: { plan: { summary: "another", steps: ["x"] } } }, { now: NOW + 2000 });
  assert.deepEqual(state.planProgress, []);
  assert.equal(todoView(["x"], state.planProgress, false), null);
});

test("v0.8.3 the active-turn snapshot rebuilds the to-do list after a reload or in a second tab", () => {
  const active = readActiveTurn({
    turn_id: "t1",
    session_id: "s1",
    status: "running",
    started_at: at(NOW),
    intent: "build",
    model: "m",
    pending_question: null,
    last_event_id: 12,
    plan: { summary: "add the loader", steps: STEPS },
    plan_progress: [
      { step: 1, status: "done", note: "Loader written", started_at: at(NOW), ended_at: at(NOW + 2000) },
      { step: 2, status: "in_progress", started_at: at(NOW + 2000) },
      { step: 3, status: "bogus" },
    ],
  });
  assert.ok(active);
  assert.equal(active.plan_progress?.length, 2);
  const state = attachActiveTurn(active, NOW + 5000);
  assert.deepEqual(state.plan?.steps, STEPS);
  const view = todoView(state.plan?.steps ?? [], state.planProgress, state.planEnded);
  assert.equal(view?.header, "Plan, step 2 of 3: write loader_test.go");
  assert.equal(view?.items[0]?.note, "Loader written");
  const plain = readActiveTurn({ turn_id: "t2", session_id: "s1", status: "running", started_at: at(NOW), intent: "act", model: "m", pending_question: null, last_event_id: 1 });
  assert.equal(plain?.plan, undefined);
  assert.deepEqual(attachActiveTurn(plain!, NOW).planProgress, []);
});
