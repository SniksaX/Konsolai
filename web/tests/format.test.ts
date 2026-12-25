// The formatters are renderer dependencies for every stored or live field, so
// a missing/wrong-type value must produce readable text, never a throw.

import test from "node:test";
import assert from "node:assert/strict";

import {
  formatAge,
  formatMs,
  formatNs,
  formatTimestamp,
  formatTokens,
  formatVersion,
  humanKind,
  modelDisplayName,
  modelStatusLabel,
  reveal,
  sessionCountLabel,
  statsSummary,
} from "../src/format.ts";

test("formatVersion never throws on a missing or non-string app version", () => {
  assert.equal(formatVersion(undefined), "dev");
  assert.equal(formatVersion(null), "dev");
  assert.equal(formatVersion(42 as never), "dev");
  assert.equal(formatVersion("  "), "dev");
  assert.equal(formatVersion("0.7.0"), "v0.7.0");
  assert.equal(formatVersion("v0.7.0"), "v0.7.0");
});

test("the numeric formatters return placeholders for malformed values", () => {
  for (const value of [null, undefined, Number.NaN, Number.POSITIVE_INFINITY, "12", {}]) {
    assert.equal(formatAge(value as never), "unknown", String(value));
    assert.equal(formatMs(value as never), "n/a", String(value));
    assert.equal(formatNs(value as never), "n/a", String(value));
    assert.equal(formatTokens(value as never), "0", String(value));
  }
  assert.equal(formatAge(30_000), "now");
  assert.equal(formatAge(120_000), "2m ago");
  assert.equal(formatMs(1500), "1.5 s");
  assert.equal(formatNs(2_000_000), "2 ms");
  assert.equal(formatTokens(1200), "1.2k");
});

test("formatTimestamp handles missing and invalid dates", () => {
  assert.equal(formatTimestamp(undefined), "not recorded");
  assert.equal(formatTimestamp(null), "not recorded");
  assert.equal(formatTimestamp(""), "not recorded");
  assert.equal(formatTimestamp("not-a-date"), "not-a-date");
  assert.notEqual(formatTimestamp("2026-12-01T20:00:00Z"), "not recorded");
});

test("modelDisplayName falls back to the name and then a placeholder", () => {
  assert.equal(modelDisplayName({ name: "main", model: "qwen3" }), "qwen3");
  assert.equal(modelDisplayName({ name: "main", model: "" }), "main");
  assert.equal(modelDisplayName({ name: "main" }), "main");
  assert.equal(modelDisplayName({ name: "", model: "" }), "model");
  assert.equal(modelDisplayName(null), "model");
  assert.equal(modelStatusLabel("up"), "online");
  assert.equal(modelStatusLabel("unknown"), "unknown");
});

test("sessionCountLabel keeps the singular", () => {
  assert.equal(sessionCountLabel(0), "0 sessions");
  assert.equal(sessionCountLabel(1), "1 session");
  assert.equal(sessionCountLabel(2), "2 sessions");
  assert.equal(sessionCountLabel(Number.NaN as never), "0 sessions");
});

test("statsSummary guards a malformed step count", () => {
  const summary = statsSummary({ steps: "many", serving: {}, pricing: {} } as never);
  assert.match(summary, /0 steps/);
  const one = statsSummary({ steps: 1, serving: {}, pricing: {}, prompt_tokens: 10 } as never);
  assert.match(one, /1 step/);
});

test("humanKind returns a generic label for an empty or missing kind", () => {
  assert.equal(humanKind(""), "Unknown");
  assert.equal(humanKind(undefined as never), "Unknown");
  assert.equal(humanKind("sensitive_write"), "Sensitive Write");
});

test("reveal names what a page would not draw, and keeps the rest", () => {
  assert.equal(reveal("a\u202eb\u200bc\u001b[31md\u0000"), "a<U+202E>b<U+200B>c<U+001B>[31md<U+0000>");
  assert.equal(reveal("x\r\ny\rz"), "x\ny<U+000D>z");
  assert.equal(reveal("a\tb\n\u{1f469}\u200d\u{1f4bb} \u00e9"), "a\tb\n\u{1f469}\u200d\u{1f4bb} \u00e9");
  assert.equal(reveal("\u{e0041}"), "<U+E0041>");
});
