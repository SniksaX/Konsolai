// What a worker does between two steps.
import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState, reduceLive } from "../src/live.ts";
import { longLine, nowLine, withMemberNow } from "../src/memberNow.ts";

test("now: the newest state of each worker, and none when no call runs", () => {
  const one = withMemberNow({}, { agent: "api", phase: "thinking", tokens: 1200, text: " First the routes. " });
  assert.deepEqual(one, { api: { phase: "thinks", tokens: 1200, text: "First the routes.", since: 0 } });
  const two = withMemberNow(one, { agent: "page", phase: "waiting_first_token", tokens: 0, text: "" });
  assert.deepEqual(Object.keys(two).sort(), ["api", "page"]);
  assert.deepEqual(Object.keys(withMemberNow(two, { agent: "api", phase: "", tokens: 0, text: "" })), ["page"]);
  assert.equal(withMemberNow(two, { phase: "thinking" }), two);
  assert.equal(withMemberNow(two, null), two);
});

test("now: the line", () => {
  assert.equal(nowLine({ phase: "waits", tokens: 0, text: "", since: 0 }, 0), "Waits for the model");
  assert.match(nowLine({ phase: "thinks", tokens: 1200, text: "", since: 0 }, 0), /^Thinks, 1.*tokens so far$/);
  assert.match(nowLine({ phase: "writes", tokens: 300, text: "", since: 0 }, 0), /^Writes its next step, 300 tokens so far$/);
});

test("now: a command says how long it runs, and one that hangs stands in the card", () => {
  const now = withMemberNow({}, { agent: "api", phase: "command", tokens: 0, text: "npm test", since: 10_000 })["api"];
  assert.ok(now !== undefined);
  assert.equal(nowLine(now, 10_200), "Runs a command");
  assert.equal(nowLine(now, 130_000), "Runs a command, for 2 minutes");
  assert.equal(longLine(now, 40_000), "");
  assert.equal(longLine(now, 130_000), "One command runs for 2 minutes: npm test");
  assert.equal(longLine(undefined, 130_000), "");
  assert.equal(nowLine({ phase: "looks", tokens: 0, text: "", since: 10_000 }, 30_000), "Looks at its page in the browser, for 20 seconds");
});

test("now: the stream of a turn brings it, and it is not what the lead does", () => {
  const state = reduceLive(createLiveState(0), { type: "agent_now", data: { agent: "api", phase: "streaming", tokens: 5, text: "" } }, { now: 1 });
  assert.equal(state.membersNow["api"]?.phase, "writes");
  assert.equal(state.modelState, null);
  assert.equal(state.reasoning, "");
});
