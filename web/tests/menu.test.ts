// Where a menu stands, and what the keys do in it.
import test from "node:test";
import assert from "node:assert/strict";

import { menuPlace, menuTarget } from "../src/menu.ts";

const MENU = { width: 336, height: 280 };

function button(left: number, top: number) {
  return { left, right: left + 100, top, bottom: top + 36 };
}

test("a menu opens below its button when it fits there", () => {
  assert.deepEqual(menuPlace(button(520, 457), MENU, { width: 1440, height: 900 }), { left: 520, top: 501, bottom: null, maxHeight: 391 });
});

test("a menu opens above its button when there is no room below", () => {
  assert.deepEqual(menuPlace(button(520, 830), MENU, { width: 1440, height: 900 }), { left: 520, top: null, bottom: 78, maxHeight: 814 });
});

test("a menu at the right side ends with its button", () => {
  assert.equal(menuPlace(button(1030, 830), MENU, { width: 1440, height: 900 }, "right").left, 1130 - 336);
});

test("a menu never leaves a window of 390 by 600: it moves, and it gets lower and scrolls", () => {
  const view = { width: 390, height: 600 };
  for (const left of [0, 20, 150, 280]) {
    for (const align of ["left", "right"] as const) {
      for (const top of [8, 200, 300, 400, 550]) {
        const at = button(left, top);
        const place = menuPlace(at, { width: 336, height: 420 }, view, align);
        assert.ok(place.left >= 8 && place.left + 336 <= 382, `left ${place.left}`);
        const height = Math.min(420, place.maxHeight);
        const start = place.top ?? view.height - (place.bottom ?? 0) - height;
        assert.ok(start >= 8 && start + height <= 592, `${top}: ${start} to ${start + height}`);
        assert.ok(start >= at.bottom || start + height <= at.top, "it does not cover its button");
        assert.ok(place.maxHeight >= 200, "it takes the side with more room");
      }
    }
  }
});

test("arrow keys go round, Home and End go to the ends", () => {
  const names = ["Low", "Medium", "Max"];
  assert.equal(menuTarget("ArrowDown", 0, names), 1);
  assert.equal(menuTarget("ArrowDown", 2, names), 0);
  assert.equal(menuTarget("ArrowUp", 0, names), 2);
  assert.equal(menuTarget("ArrowUp", 2, names), 1);
  assert.equal(menuTarget("Home", 2, names), 0);
  assert.equal(menuTarget("End", 0, names), 2);
  // Nothing has the focus yet.
  assert.equal(menuTarget("ArrowDown", -1, names), 0);
  assert.equal(menuTarget("ArrowUp", -1, names), 2);
});

test("a letter goes to the next entry that starts with it", () => {
  const names = ["Low", "Medium", "Max"];
  assert.equal(menuTarget("m", 0, names), 1);
  assert.equal(menuTarget("M", 1, names), 2);
  assert.equal(menuTarget("m", 2, names), 1);
  assert.equal(menuTarget("l", 0, names), 0);
  assert.equal(menuTarget("x", 0, names), null);
});

test("other keys stay with the browser: Enter and Space press the entry", () => {
  for (const key of ["Enter", " ", "Tab", "Shift", "F5", "PageDown"]) {
    assert.equal(menuTarget(key, 0, ["Page", "Tab", "Find", "Enter"]), null, key);
  }
  assert.equal(menuTarget("ArrowDown", -1, []), null);
});
