import assert from "node:assert/strict";
import { test } from "node:test";
import { contextOf } from "../src/status.ts";

test("the context is known only when the window and the last prompt are", () => {
  assert.deepEqual(contextOf({ contextWindow: 128000, lastPromptTokens: 8000 }), { used: 8000, window: 128000 });
  assert.equal(contextOf({ contextWindow: null, lastPromptTokens: 8000 }), null);
  assert.equal(contextOf({ contextWindow: 128000, lastPromptTokens: null }), null);
  assert.equal(contextOf(undefined), null);
});
