// The flow setting and the starters of the home page.
import test from "node:test";
import assert from "node:assert/strict";

import { HOME_KIND_KEY, STARTERS, readFlow, readHomeKind, writeHomeKind } from "../src/home.ts";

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

test("the switch on Home remembers the last choice, and starts with Code", () => {
  const values = new Map<string, string>();
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => void values.set(key, value) };
  assert.equal(readHomeKind(storage), "code");
  writeHomeKind(storage, "chat");
  assert.equal(readHomeKind(storage), "chat");
  writeHomeKind(storage, "code");
  assert.equal(readHomeKind(storage), "code");
  values.set(HOME_KIND_KEY, "other");
  assert.equal(readHomeKind(storage), "code");
});

test("the switch on Home works without storage", () => {
  const broken = { getItem: () => { throw new Error("no storage"); }, setItem: () => { throw new Error("no storage"); } };
  assert.equal(readHomeKind(broken), "code");
  assert.equal(readHomeKind(null), "code");
  assert.doesNotThrow(() => writeHomeKind(broken, "chat"));
});
