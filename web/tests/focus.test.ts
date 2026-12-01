// Tests for the palette/dialog index helpers.

import test from "node:test";
import assert from "node:assert/strict";

import { clampIndex, dialogKeyAction, FOCUSABLE_SELECTOR, nextIndex, tabIndex, wrapIndex } from "../src/focus.ts";

test("wrapIndex wraps in both directions and rejects empty lists", () => {
  assert.equal(wrapIndex(0, 3), 0);
  assert.equal(wrapIndex(2, 3), 2);
  assert.equal(wrapIndex(3, 3), 0);
  assert.equal(wrapIndex(-1, 3), 2);
  assert.equal(wrapIndex(Number.NaN, 3), -1);
  assert.equal(wrapIndex(1, 0), -1);
});

test("nextIndex moves the palette selection with wrap-around", () => {
  assert.equal(nextIndex(0, 3, 1), 1);
  assert.equal(nextIndex(2, 3, 1), 0);
  assert.equal(nextIndex(0, 3, -1), 2);
  assert.equal(nextIndex(5, 3, 2), 1);
  assert.equal(nextIndex(0, 0, 1), -1);
});

test("tabIndex traps focus forward and backward", () => {
  assert.equal(tabIndex(2, 3, false), 0);
  assert.equal(tabIndex(0, 3, true), 2);
  assert.equal(tabIndex(1, 1, false), 0);
  assert.equal(tabIndex(0, 0, false), -1);
});

test("clampIndex keeps a non-wrapping list index in range", () => {
  assert.equal(clampIndex(5, 3), 2);
  assert.equal(clampIndex(-4, 3), 0);
  assert.equal(clampIndex(Number.NaN, 3), 0);
  assert.equal(clampIndex(1, 0), -1);
});

test("the focusable selector covers the dialog controls", () => {
  for (const fragment of ["a[href]", "button:not([disabled])", "input:not([disabled])", "textarea:not([disabled])"]) {
    assert.equal(FOCUSABLE_SELECTOR.includes(fragment), true, fragment);
  }
});

test("dialogKeyAction owns Escape and Tab only", () => {
  assert.equal(dialogKeyAction("Escape"), "close");
  assert.equal(dialogKeyAction("Tab"), "tab");
  for (const key of ["Enter", "a", "ArrowDown", ""]) {
    assert.equal(dialogKeyAction(key), "none", key);
  }
});
