// v0.8.3 group 4: cached tokens per call, the live context window and the
// status bar values.

import test from "node:test";
import assert from "node:assert/strict";

import { beginTurn, reduceLive, settleStoredTurn } from "../src/live.ts";
import { statusView, percent } from "../src/status.ts";
import { cacheHitText, readTrajectoryTokens, tokenRows } from "../src/trajectory.ts";
import type { TrajectoryEvent, TurnStatsDetail } from "../src/types.ts";

const NOW = Date.parse("2026-12-08T12:00:00Z");

function call(id: string, data: Record<string, unknown>): { id: string; type: "model_call"; data: Record<string, unknown> } {
  return { id, type: "model_call", data: { model: "m", started_at: new Date(NOW).toISOString(), duration_ms: 1000, ...data } };
}

test("v0.8.3 a call's cache hit rate shows in the Trajectory only when the provider reported it", () => {
  assert.deepEqual(readTrajectoryTokens({ prompt: 1200, completion: 10, reasoning: null, cached: 900 }), { prompt: 1200, completion: 10, reasoning: null, cached: 900 });
  assert.deepEqual(readTrajectoryTokens({ prompt: 1200, completion: 10, reasoning: null }), { prompt: 1200, completion: 10, reasoning: null });
  assert.equal(cacheHitText({ prompt: 1200, completion: 10, reasoning: null, cached: 900 }), "75% (900 of 1,200 cached)");
  assert.equal(cacheHitText({ prompt: 1200, completion: 10, reasoning: null, cached: 0 }), "0% (0 of 1,200 cached)");
  assert.equal(cacheHitText({ prompt: 1200, completion: 10, reasoning: null }), null);
  assert.equal(cacheHitText({ prompt: null, completion: 10, reasoning: null, cached: 5 }), null);
  const event = { id: "c1", kind: "ASSISTANT", lane: "model", summary: "m call", detail: null, start: null, duration_ms: 1, tokens: { prompt: 1000, completion: 5, reasoning: null, cached: 250 }, result: null } as unknown as TrajectoryEvent;
  assert.deepEqual(tokenRows(event).find((row) => row.label === "Cache hit"), { label: "Cache hit", value: "25% (250 of 1,000 cached)", missing: false });
});

test("v0.8.3 model_call frames carry the cached tokens, the context window and the last prompt", () => {
  let state = beginTurn("s1", NOW);
  state = reduceLive(state, call("1", { prompt_tokens: 1000, completion_tokens: 20, generation_ms: 500, cached_tokens: 600, context_window: 32768 }), { now: NOW });
  state = reduceLive(state, call("2", { prompt_tokens: 3000, completion_tokens: 30, generation_ms: 1000 }), { now: NOW });
  const calls = state.trajectory.filter((event) => event.id.startsWith("live-model-call-"));
  assert.equal(readTrajectoryTokens(calls[0]?.tokens)?.cached, 600);
  assert.equal(readTrajectoryTokens(calls[1]?.tokens)?.cached, undefined);
  assert.equal(state.contextWindow, 32768);
  assert.equal(state.lastPromptTokens, 3000);
  const settled = settleStoredTurn(state);
  assert.equal(settled.contextWindow, 32768);
  assert.equal(settled.lastPromptTokens, 3000);
});

test("v0.8.3 the status bar sums stored turns and the running turn", () => {
  const stored = [
    { turn: 1, model_calls: 3, prompt_tokens: 3000, completion_tokens: 300, generation_ms: 2000, generation_tokens: 200, cached_tokens: 1500, cache_prompt_tokens: 2000 },
    { turn: 2, model_calls: 2, prompt_tokens: 2000, completion_tokens: 100 },
  ] as TurnStatsDetail[];
  const idle = statusView(stored, null, false);
  assert.equal(idle.turns, 2);
  assert.equal(idle.steps, 5);
  assert.equal(idle.totalTokens, 5400);
  assert.equal(idle.tokensPerSecond, 100);
  assert.equal(idle.cacheHitRate, 0.75);
  assert.equal(idle.turnCacheHitRate, null);
  assert.equal(idle.contextFill, null);

  let live = beginTurn("s1", NOW);
  live = reduceLive(live, call("1", { prompt_tokens: 1000, completion_tokens: 50, generation_ms: 500, cached_tokens: 1000, context_window: 8000 }), { now: NOW });
  live = reduceLive(live, call("2", { prompt_tokens: 2000, completion_tokens: 50, generation_ms: 500, cached_tokens: 0 }), { now: NOW });
  const running = statusView(stored, live, true);
  assert.equal(running.turns, 3);
  assert.equal(running.steps, 7);
  assert.equal(running.totalTokens, 5400 + 3100);
  assert.equal(running.tokensPerSecond, 300 / 3);
  assert.equal(running.turnCacheHitRate, 1000 / 3000);
  assert.equal(running.cacheHitRate, 2500 / 5000);
  assert.equal(running.contextFill, 0.25);
  assert.equal(percent(running.contextFill ?? 0), "25%");

  const unreported = statusView([{ turn: 1, model_calls: 1, prompt_tokens: 10, completion_tokens: 1 } as TurnStatsDetail], null, false);
  assert.equal(unreported.cacheHitRate, null);
  assert.equal(unreported.tokensPerSecond, null);
});
