// Tests for the client-side long-text collapse policy.

import test from "node:test";
import assert from "node:assert/strict";

import { collapsedPreview, needsClientCollapse } from "../src/collapse.ts";

test("needsClientCollapse is false for short and server-capped text", () => {
  assert.equal(needsClientCollapse("short", false), false);
  assert.equal(needsClientCollapse("", false), false);
  assert.equal(needsClientCollapse(null, false), false);
  assert.equal(needsClientCollapse("x".repeat(5000), false), true);
  // The server already capped it: never collapse again, the marker is final.
  assert.equal(needsClientCollapse("x".repeat(5000), true), false);
});

test("needsClientCollapse respects line and character limits", () => {
  const lines = Array.from({ length: 30 }, (_, index) => `line ${index}`).join("\n");
  assert.equal(needsClientCollapse(lines, false), true);
  assert.equal(needsClientCollapse(lines, false, { maxLines: 100 }), false);
  assert.equal(needsClientCollapse("x".repeat(200), false, { maxChars: 100 }), true);
});

test("collapsedPreview cuts at a line boundary and reports the hidden size", () => {
  const lines = Array.from({ length: 30 }, (_, index) => `line ${index}`).join("\n");
  const preview = collapsedPreview(lines, { maxLines: 5 });
  assert.equal(preview.text.split("\n").length, 5);
  assert.equal(preview.text.startsWith("line 0\n"), true);
  assert.equal(preview.hiddenChars > 0, true);
  // A short text is returned unchanged.
  assert.deepEqual(collapsedPreview("short"), { text: "short", hiddenChars: 0 });
  assert.deepEqual(collapsedPreview(null), { text: "", hiddenChars: 0 });
});
