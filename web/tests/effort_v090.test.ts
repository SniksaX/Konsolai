// v0.9.0 effort presets in the page: the composer value read back safely.

import test from "node:test";
import assert from "node:assert/strict";

import { DEFAULT_EFFORT, EFFORT_PRESETS, effortNote, readEffort } from "../src/effort.ts";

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
