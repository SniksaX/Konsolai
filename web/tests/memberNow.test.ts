// What a worker does between two steps.
import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState, reduceLive } from "../src/live.ts";
import { nowLine, withMemberNow } from "../src/memberNow.ts";

test("now: the newest state of each worker, and none when no call runs", () => {
  const one = withMemberNow({}, { agent: "api", phase: "thinking", tokens: 1200, text: " First the routes. " });
  assert.deepEqual(one, { api: { phase: "thinks", tokens: 1200, text: "First the routes." } });
  const two = withMemberNow(one, { agent: "page", phase: "waiting_first_token", tokens: 0, text: "" });
  assert.deepEqual(Object.keys(two).sort(), ["api", "page"]);
  assert.deepEqual(Object.keys(withMemberNow(two, { agent: "api", phase: "", tokens: 0, text: "" })), ["page"]);
  assert.equal(withMemberNow(two, { phase: "thinking" }), two);
  assert.equal(withMemberNow(two, null), two);
});

test("now: the line", () => {
  assert.equal(nowLine({ phase: "waits", tokens: 0, text: "" }), "Waits for the model");
  assert.match(nowLine({ phase: "thinks", tokens: 1200, text: "" }), /^Thinks, 1.*tokens so far$/);
  assert.match(nowLine({ phase: "writes", tokens: 300, text: "" }), /^Writes its next step, 300 tokens so far$/);
});

test("now: the stream of a turn brings it, and it is not what the lead does", () => {
  const state = reduceLive(createLiveState(0), { type: "agent_now", data: { agent: "api", phase: "streaming", tokens: 5, text: "" } }, { now: 1 });
  assert.equal(state.membersNow["api"]?.phase, "writes");
  assert.equal(state.modelState, null);
  assert.equal(state.reasoning, "");
});
