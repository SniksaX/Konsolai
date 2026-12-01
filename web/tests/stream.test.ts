// Unit tests for the pure stream helpers. Run with the package script:
//   node --test --experimental-strip-types tests/stream.test.ts
// tests/ stays out of the tsc include list; node strips the types.

import test from "node:test";
import assert from "node:assert/strict";

import {
  ACTIVE_UNKNOWN_RETRY_LIMIT,
  createDeduper,
  decideActiveReconnect,
  decideReconnect,
  isNoiseNotice,
  isTerminalType,
  reconnectDelayMs,
} from "../src/stream.ts";

test("isTerminalType: stream_closed and turn_ended end a stream", () => {
  assert.equal(isTerminalType("stream_closed"), true);
  assert.equal(isTerminalType("turn_ended"), true);
  for (const type of ["turn_started", "busy", "text_delta", "answer_ended", "question", "notice", "context_reset"]) {
    assert.equal(isTerminalType(type), false, type);
  }
});

test("decideReconnect: a terminal end never reconnects", () => {
  assert.deepEqual(decideReconnect("terminal", 0, false), { reconnect: false, count: 0 });
  assert.deepEqual(decideReconnect("terminal", 5, true), { reconnect: false, count: 0 });
});

test("decideReconnect: a network error always reconnects and keeps the count", () => {
  assert.deepEqual(decideReconnect("error", 0, false), { reconnect: true, count: 0 });
  assert.deepEqual(decideReconnect("error", 2, false), { reconnect: true, count: 2 });
  assert.deepEqual(decideReconnect("error", 2, true), { reconnect: true, count: 2 });
});

test("decideReconnect: an unexpected end reconnects at most 3 times in a row", () => {
  assert.deepEqual(decideReconnect("unexpected", 0, false), { reconnect: true, count: 1 });
  assert.deepEqual(decideReconnect("unexpected", 1, false), { reconnect: true, count: 2 });
  assert.deepEqual(decideReconnect("unexpected", 2, false), { reconnect: true, count: 3 });
  assert.deepEqual(decideReconnect("unexpected", 3, false), { reconnect: false, count: 4 });
});

test("decideReconnect: a fresh frame restarts the unexpected count at 1", () => {
  assert.deepEqual(decideReconnect("unexpected", 3, true), { reconnect: true, count: 1 });
  assert.deepEqual(decideReconnect("unexpected", 0, true), { reconnect: true, count: 1 });
});

test("createDeduper: ids pass once and a null id always passes", () => {
  const dedupe = createDeduper();
  assert.equal(dedupe("1"), true);
  assert.equal(dedupe("1"), false);
  assert.equal(dedupe("2"), true);
  assert.equal(dedupe("2"), false);
  assert.equal(dedupe("1"), false);
  assert.equal(dedupe(null), true);
  assert.equal(dedupe(null), true);
});

test("isNoiseNotice: empty text and bare intent labels are noise", () => {
  for (const text of ["", "   ", " · answer", "◆ lookup", "• act", "* build", "> act", "- lookup", "act", "build", "ANSWER", " · "]) {
    assert.equal(isNoiseNotice(text), true, JSON.stringify(text));
  }
});

test("isNoiseNotice: a real notice is not noise", () => {
  for (const text of ["finished · exit 0", "answer this", "live", "recalled 2 memories", "aborted · exit 3", "one"]) {
    assert.equal(isNoiseNotice(text), false, text);
  }
});

test("decideActiveReconnect: terminal and idle never reconnect", () => {
  assert.deepEqual(decideActiveReconnect("terminal", "active", 3), { reconnect: false, count: 0 });
  assert.deepEqual(decideActiveReconnect("unexpected", "idle", 3), { reconnect: false, count: 0 });
  assert.deepEqual(decideActiveReconnect("error", "idle", 0), { reconnect: false, count: 0 });
});

test("decideActiveReconnect: an active server keeps reconnecting without a cap", () => {
  for (const end of ["unexpected", "error"] as const) {
    for (const count of [0, 1, 3, 50, 500]) {
      assert.deepEqual(
        decideActiveReconnect(end, "active", count),
        { reconnect: true, count },
        `${end} ${count}`,
      );
    }
  }
});

test("decideActiveReconnect: an unknown probe is bounded so a dead server stops", () => {
  assert.deepEqual(decideActiveReconnect("error", "unknown", 0), { reconnect: true, count: 1 });
  assert.deepEqual(decideActiveReconnect("error", "unknown", ACTIVE_UNKNOWN_RETRY_LIMIT - 1), {
    reconnect: true,
    count: ACTIVE_UNKNOWN_RETRY_LIMIT,
  });
  assert.deepEqual(decideActiveReconnect("unexpected", "unknown", ACTIVE_UNKNOWN_RETRY_LIMIT), {
    reconnect: false,
    count: ACTIVE_UNKNOWN_RETRY_LIMIT + 1,
  });
});

test("reconnectDelayMs: exponential backoff is capped", () => {
  assert.equal(reconnectDelayMs(1), 1000);
  assert.equal(reconnectDelayMs(2), 2000);
  assert.equal(reconnectDelayMs(3), 4000);
  assert.equal(reconnectDelayMs(4), 8000);
  assert.equal(reconnectDelayMs(5), 15000);
  assert.equal(reconnectDelayMs(30), 15000);
  assert.equal(reconnectDelayMs(0), 1000);
});
