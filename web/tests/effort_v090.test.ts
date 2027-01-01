// v0.9.0 effort presets in the page: the composer value read back safely.

import test from "node:test";
import assert from "node:assert/strict";

import { DEFAULT_EFFORT, EFFORT_KEY, EFFORT_PRESETS, effortNote, readEffort, readTabEffort, writeTabEffort } from "../src/effort.ts";

test("effort v0.9.0: three presets, medium by default, anything else reads as medium", () => {
  assert.deepEqual([...EFFORT_PRESETS], ["low", "medium", "max"]);
  assert.equal(DEFAULT_EFFORT, "medium");
  assert.equal(readEffort("low"), "low");
  assert.equal(readEffort("max"), "max");
  assert.equal(readEffort("high"), "medium");
  assert.equal(readEffort(undefined), "medium");
});

test("effort: each preset says in one line what it does", () => {
  assert.deepEqual(EFFORT_PRESETS.map(effortNote), ["No thinking, fewer steps.", "The normal way.", "Thinks longer, twice the steps."]);
});

test("effort: a reload of the tab keeps the choice, and a storage that fails is medium", () => {
  const kept = new Map<string, string>();
  const storage = { getItem: (key: string) => kept.get(key) ?? null, setItem: (key: string, value: string) => void kept.set(key, value) };
  assert.equal(readTabEffort(storage), "medium");
  writeTabEffort(storage, "max");
  assert.equal(readTabEffort(storage), "max");
  kept.set(EFFORT_KEY, "huge");
  assert.equal(readTabEffort(storage), "medium");
  const broken = { getItem: (): string => { throw new Error("no"); }, setItem: (): void => { throw new Error("no"); } };
  assert.equal(readTabEffort(broken), "medium");
  assert.doesNotThrow(() => writeTabEffort(broken, "low"));
  assert.equal(readTabEffort(null), "medium");
});
