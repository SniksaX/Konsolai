// The flow setting and the starters of the home page.
import test from "node:test";
import assert from "node:assert/strict";

import { STARTERS, readFlow } from "../src/home.ts";

test("readFlow keeps the two known values only", () => {
  assert.equal(readFlow("try_first"), "try_first");
  assert.equal(readFlow("plan_first"), "plan_first");
  for (const value of [undefined, null, "", "Try first", 1, ["try_first"]]) {
    assert.equal(readFlow(value), null);
  }
});

test("three starters, each with a text to send", () => {
  assert.deepEqual(
    STARTERS.map((starter) => starter.title),
    ["Fix a failing test", "Add tests to a file", "Explain this project"],
  );
  assert.ok(STARTERS.every((starter) => starter.note.length > 0 && starter.text.length > 20));
});
