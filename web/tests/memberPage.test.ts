// The page of a designer: which element lies under a click, and what goes with the words.

import test from "node:test";
import assert from "node:assert/strict";

import { partAt, pickOf, placeOf, readPage, readParts, screenNote, viewOf } from "../src/memberPage.ts";

const VIEW = { name: "phone", width: 390, hash: "ab", across: 780, down: 1688 };
const PARTS = readParts({
  parts: [
    { element: "main", x: 0, y: 0, width: 390, height: 844 },
    { element: "div", name: ".card", x: 20, y: 100, width: 200, height: 100 },
    { element: "button", name: "#save", text: "Save it", x: 30, y: 110, width: 80, height: 40 },
    { element: "span", text: "Save it", x: 30, y: 110, width: 80, height: 40 },
  ],
});

test("a click finds the smallest element, and the inner one of two with one size", () => {
  assert.equal(partAt(PARTS, VIEW, 40 / 390, 120 / 844)?.element, "span");
  assert.equal(partAt(PARTS, VIEW, 200 / 390, 190 / 844)?.name, ".card");
  assert.equal(partAt(PARTS, VIEW, 0.9, 0.9)?.element, "main");
  assert.equal(partAt(PARTS.slice(1), VIEW, 0.9, 0.9), null);
});

test("an element that goes beyond the picture is marked up to its edge", () => {
  assert.deepEqual(placeOf({ element: "div", name: "", text: "", x: 195, y: 422, width: 9000, height: 9000 }, VIEW), { left: "50%", top: "50%", width: "50%", height: "50%" });
  assert.deepEqual(placeOf({ element: "div", name: "", text: "", x: 5, y: 5, width: 5, height: 5 }, { ...VIEW, width: 0, across: 0 }), { left: "0%", top: "0%", width: "0%", height: "0%" });
});

test("the element goes with the words", () => {
  assert.deepEqual(pickOf(PARTS[2]!), { element: "button", text: "Save it", selector: "button#save" });
  assert.deepEqual(pickOf(PARTS[0]!), { element: "main" });
});

test("a page without a look, or with a strange one, is read", () => {
  assert.equal(readPage(undefined), null);
  assert.deepEqual(readPage({ why: "it took too long", views: [3, { name: "phone" }] }), { at: null, path: "", why: "it took too long", found: [], notes: [], views: [{ name: "phone", width: 0, hash: "", across: 0, down: 0, old: false }] });
  assert.deepEqual(readParts(null), []);
});

test("the chosen screen is shown, and the page says when it is another or an older one", () => {
  const page = readPage({ path: "/", views: [{ name: "desktop", width: 1280, hash: "d" }, { name: "phone", width: 390, hash: "p", old: true }] });
  assert.equal(viewOf(page, "phone")?.hash, "p");
  assert.equal(screenNote(viewOf(page, "desktop"), "desktop", true), "");
  assert.equal(screenNote(viewOf(page, "phone"), "phone", true), "The last look did not show a phone. This picture is a little older.");
  const wide = readPage({ path: "/", views: [{ name: "desktop", width: 1280, hash: "d" }] });
  assert.equal(screenNote(viewOf(wide, "phone"), "phone", true), "There is no picture on a phone yet. This is a desktop.");
  assert.equal(screenNote(viewOf(readPage({}), "phone"), "phone", true), "");
});
