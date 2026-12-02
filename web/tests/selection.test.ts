// WEB-24 F5: selection changes only on a user action.

import test from "node:test";
import assert from "node:assert/strict";

import { isUserSelectionSource, nextSelectedSession } from "../src/selection.ts";

test("F5 a frame or poll never moves the selected session", () => {
  for (const source of ["frame", "poll", "turn-end", "background"] as const) {
    assert.equal(nextSelectedSession("session-a", "session-b", source), "session-a", source);
    assert.equal(isUserSelectionSource(source), false, source);
  }
});

test("F5 a user click switches; boot only picks a default when nothing is selected", () => {
  assert.equal(nextSelectedSession("session-a", "session-b", "user"), "session-b");
  assert.equal(isUserSelectionSource("user"), true);
  assert.equal(nextSelectedSession(null, "session-a", "boot"), "session-a");
  assert.equal(nextSelectedSession("session-a", "session-b", "boot"), "session-a");
  assert.equal(nextSelectedSession(null, "session-a", "frame"), null);
  assert.equal(nextSelectedSession(null, null, "user"), null);
});

test("F5 interleaved two-session turn end keeps the selected session on A", () => {
  let selected: string | null = "session-a";
  // session B's turn end / refresh / poll all go through the selection policy.
  selected = nextSelectedSession(selected, "session-b", "turn-end");
  selected = nextSelectedSession(selected, "session-b", "frame");
  selected = nextSelectedSession(selected, "session-b", "poll");
  assert.equal(selected, "session-a");
  // Only the click changes it.
  assert.equal(nextSelectedSession(selected, "session-b", "user"), "session-b");
});
