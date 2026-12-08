// v0.8.1: 429 waits are spans inside the model call step, with the wait shown
// apart from the model time; a call with no 429 and an old row are unchanged.

import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState, reduceLive } from "../src/live.ts";
import { rateLimitSpanText, readTrajectoryEvent, timingRows } from "../src/trajectory.ts";

const START = "2026-12-08T12:00:00Z";

function wire(extra: Record<string, unknown>, timingExtra: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    id: "m1",
    kind: "ASSISTANT",
    lane: "model",
    summary: "model call",
    detail: "",
    start: START,
    duration_ms: 900,
    tokens: { prompt: 10, completion: 5, reasoning: null },
    turn: 1,
    step: 1,
    timing: { started_at: START, duration_ms: 900, first_token_ms: null, generation_ms: null, throughput_tps: null, ...timingExtra },
    ...extra,
  };
}

test("two 429 waits give two spans and a wait row apart from the model time", () => {
  const event = readTrajectoryEvent(
    wire(
      {
        rate_limits: [
          { attempt: 1, retry_after_s: 2, waited_ms: 2001 },
          { attempt: 2, retry_after_s: 3, waited_ms: 3002 },
        ],
      },
      { rate_limit_wait_ms: 5003 },
    ),
    0,
  );
  assert.equal(event?.rate_limits?.length, 2);
  assert.match(rateLimitSpanText(event!.rate_limits![0]!), /^429 · attempt 1 · Retry-After 2 s · waited /);
  assert.match(rateLimitSpanText(event!.rate_limits![1]!), /^429 · attempt 2 · Retry-After 3 s · waited /);
  const rows = timingRows(event!);
  const total = rows.find((row) => row.label === "Total duration");
  const wait = rows.find((row) => row.label === "Rate limit wait");
  assert.notEqual(wait, undefined);
  assert.notEqual(total?.value, wait?.value, "the wait is shown apart from the model time");
});

test("a normal call and an old NULL row read exactly as before", () => {
  const plain = readTrajectoryEvent(wire({}), 0);
  const nulled = readTrajectoryEvent(wire({ rate_limits: null }), 0);
  assert.equal("rate_limits" in (plain ?? {}), false);
  assert.deepEqual(nulled, plain);
  assert.equal("rate_limit_wait_ms" in (plain?.timing ?? {}), false);
  assert.equal(timingRows(plain!).some((row) => row.label === "Rate limit wait"), false);
});

test("a live model_call frame with two 429 waits carries two spans; without, none", () => {
  const now = Date.parse(START);
  let state = createLiveState(now);
  state = reduceLive(state, { id: "1", type: "turn_started", data: { session: "s1" } } as never, { now });
  state = reduceLive(
    state,
    {
      id: "2",
      type: "model_call",
      data: {
        model: "main",
        started_at: START,
        duration_ms: 900,
        rate_limits: [
          { attempt: 1, retry_after_s: 2, waited_ms: 2001 },
          { attempt: 2, retry_after_s: 0, waited_ms: 4000 },
        ],
      },
    } as never,
    { now: now + 7000 },
  );
  state = reduceLive(state, { id: "3", type: "model_call", data: { model: "main", duration_ms: 300 } } as never, { now: now + 8000 });
  const calls = state.trajectory.filter((event) => event.id.startsWith("live-model-call-"));
  assert.equal(calls.length, 2);
  assert.equal(calls[0]?.rate_limits?.length, 2);
  assert.equal(calls[0]?.timing?.rate_limit_wait_ms, 6001);
  assert.equal(calls[0]?.duration_ms, 900);
  assert.match(rateLimitSpanText(calls[0]!.rate_limits![1]!), /no Retry-After/);
  assert.equal("rate_limits" in (calls[1] ?? {}), false);
});
