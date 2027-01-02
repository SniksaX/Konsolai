import test from "node:test";
import assert from "node:assert/strict";

import { MAX_UNSENT, dropUnsent, isNewOwner, keepUnsent, readUnsent } from "../src/unsent.ts";

const memory = (): { getItem: (name: string) => string | null; setItem: (name: string, text: string) => void; removeItem: (name: string) => void; size: () => number } => {
  const stored = new Map<string, string>();
  return { getItem: (name) => stored.get(name) ?? null, setItem: (name, text) => void stored.set(name, text), removeItem: (name) => void stored.delete(name), size: () => stored.size };
};

test("each conversation keeps its own words", async () => {
  const storage = memory();
  keepUnsent(storage, "one", "half a thought");
  keepUnsent(storage, "two", "another");
  keepUnsent(storage, "one", "half a thought more");
  assert.deepEqual([readUnsent(storage, "one"), readUnsent(storage, "two"), readUnsent(storage, "three")], ["half a thought more", "another", ""]);
  await dropUnsent(storage, (owner) => owner === "two");
  assert.deepEqual([readUnsent(storage, "one"), readUnsent(storage, "two")], ["half a thought more", ""]);
  keepUnsent(storage, "one", "");
  assert.equal(storage.size(), 0);
});

test("the oldest words go first, and a broken storage is empty", () => {
  const storage = memory();
  for (let n = 0; n <= MAX_UNSENT; n += 1) {
    keepUnsent(storage, `s${n}`, `words ${n}`);
  }
  assert.deepEqual([readUnsent(storage, "s0"), readUnsent(storage, "s1")], ["", "words 1"]);
  for (const bad of ["{", "3", '[["a"],["b",1],null,["c","yes"]]']) {
    storage.setItem("konsolai.web.unsent", bad);
    assert.equal(readUnsent(storage, "a"), "");
  }
  assert.equal(readUnsent(storage, "c"), "yes");
  assert.equal(readUnsent(null, "c"), "");
});

test("a conversation is new until the server knows it", () => {
  assert.deepEqual(["", "draft", "optimistic:new-session", "s1"].map(isNewOwner), [true, true, true, false]);
});
