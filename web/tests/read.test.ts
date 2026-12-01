// Tests for the shared defensive readers.

import test from "node:test";
import assert from "node:assert/strict";

import {
  readAlignment,
  readArray,
  readBool,
  readLevel,
  readNumber,
  readPositiveInt,
  readRecord,
  readStringList,
  readStyleName,
  readText,
  readTrimmed,
  truncateText,
} from "../src/read.ts";

test("readText and readTrimmed never return non-strings", () => {
  assert.equal(readText("x"), "x");
  for (const value of [null, undefined, 1, true, {}, [], ["x"]]) {
    assert.equal(readText(value), "");
    assert.equal(readTrimmed(value), "");
  }
  assert.equal(readTrimmed("  x  "), "x");
});

test("readNumber and readPositiveInt reject non-finite and non-integer values", () => {
  assert.equal(readNumber(1.5), 1.5);
  for (const value of [Number.NaN, Number.POSITIVE_INFINITY, "1", null, undefined, true, {}]) {
    assert.equal(readNumber(value), null);
  }
  assert.equal(readPositiveInt(3), 3);
  for (const value of [0, -1, 1.5, "3", null]) {
    assert.equal(readPositiveInt(value), null);
  }
});

test("readArray, readRecord and readStringList tolerate every shape", () => {
  assert.deepEqual(readArray([1, "a"]), [1, "a"]);
  for (const value of [null, undefined, "x", 3, true]) {
    assert.deepEqual(readArray(value), []);
    assert.equal(readRecord(value), null);
  }
  assert.deepEqual(readRecord({ a: 1 }), { a: 1 });
  assert.deepEqual(readStringList(["a", 2, null, "b"]), ["a", "b"]);
  assert.deepEqual(readStringList("a"), []);
});

test("readBool keeps only booleans", () => {
  assert.equal(readBool(true), true);
  assert.equal(readBool(false), false);
  for (const value of ["true", 1, null, undefined, {}]) {
    assert.equal(readBool(value), null);
  }
});

test("style, alignment and level are whitelisted", () => {
  assert.equal(readStyleName("warn"), "warn");
  assert.equal(readStyleName("rgb(0,0,0)"), "");
  assert.equal(readStyleName(null), "");
  assert.equal(readAlignment("right"), "right");
  assert.equal(readAlignment("center"), "");
  assert.equal(readLevel("fail"), "fail");
  assert.equal(readLevel("shout"), "info");
  assert.equal(readLevel(null), "info");
});

test("truncateText caps without splitting", () => {
  assert.equal(truncateText("hello", 10), "hello");
  assert.equal(truncateText("hello", 0), "");
  assert.equal(truncateText("hello world", 6), "hello…");
  assert.equal(truncateText("x".repeat(100), 10).length, 10);
});
