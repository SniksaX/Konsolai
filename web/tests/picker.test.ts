// WEB-27 P7 pure helpers for the two-pane folder picker: pane geometry, the
// breadcrumb centred on the selection and the keyboard reducer (arrows move the
// highlight/descend/ascend, Enter opens the workspace). No DOM.

import test from "node:test";
import assert from "node:assert/strict";

import {
  cleanPickerPath,
  pickerCrumbs,
  pickerKeyReducer,
  pickerPanes,
  pickerSlideDirection,
} from "../src/workspace.ts";
import type { FsEntry } from "../src/types.ts";

const HOME = ["", "home", "u"].join("/");
const SHOP = `${HOME}/shop`;
const EMPTY: readonly FsEntry[] = [];
const SUBS: readonly FsEntry[] = [
  { name: "a", path: "/tmp/a" },
  { name: "b", path: "/tmp/b" },
  { name: "c", path: "/tmp/c" },
];

test("P7 cleanPickerPath makes picker paths absolute without trailing slashes", () => {
  assert.equal(cleanPickerPath(""), "/");
  assert.equal(cleanPickerPath("   "), "/");
  assert.equal(cleanPickerPath("/"), "/");
  assert.equal(cleanPickerPath("////"), "/");
  assert.equal(cleanPickerPath("/tmp/a/"), "/tmp/a");
  assert.equal(cleanPickerPath("tmp/a"), "/tmp/a");
});

test("P7 pickerPanes puts the parent left and the selected folder right", () => {
  assert.deepEqual(pickerPanes("/tmp/a/b"), { left: "/tmp/a", right: "/tmp/a/b" });
  assert.deepEqual(pickerPanes("/tmp/a/"), { left: "/tmp", right: "/tmp/a" });
  assert.deepEqual(pickerPanes("/tmp"), { left: "/", right: "/tmp" });
  assert.deepEqual(pickerPanes(SHOP), { left: HOME, right: SHOP });
  // A folder equal to HOME keeps its parent as the left pane.
  assert.deepEqual(pickerPanes(HOME), { left: "/home", right: HOME });
  assert.deepEqual(pickerPanes("/a/b/c/d/e"), { left: "/a/b/c/d", right: "/a/b/c/d/e" });
});

test("P7 pickerPanes root case is left / and right /", () => {
  assert.deepEqual(pickerPanes("/"), { left: "/", right: "/" });
  // An empty or relative path has no parent: the root panes are the fallback.
  assert.deepEqual(pickerPanes(""), { left: "/", right: "/" });
  assert.deepEqual(pickerPanes("relative/path"), { left: "/relative", right: "/relative/path" });
});

test("P7 pickerCrumbs list /, Home and the segments under HOME", () => {
  assert.deepEqual(pickerCrumbs(SHOP, HOME), [
    { label: "/", path: "/" },
    { label: "Home", path: HOME },
    { label: "shop", path: SHOP },
  ]);
  assert.deepEqual(pickerCrumbs(HOME, HOME), [
    { label: "/", path: "/" },
    { label: "Home", path: HOME },
  ]);
  // Trailing slashes normalize.
  assert.deepEqual(pickerCrumbs(`${SHOP}/`, `${HOME}/`), [
    { label: "/", path: "/" },
    { label: "Home", path: HOME },
    { label: "shop", path: SHOP },
  ]);
});

test("P7 pickerCrumbs outside HOME start at the root", () => {
  assert.deepEqual(pickerCrumbs("/tmp/w/x", HOME), [
    { label: "/", path: "/" },
    { label: "tmp", path: "/tmp" },
    { label: "w", path: "/tmp/w" },
    { label: "x", path: "/tmp/w/x" },
  ]);
  assert.deepEqual(pickerCrumbs("/", HOME), [{ label: "/", path: "/" }]);
});

test("P7 clicking any breadcrumb re-centres the panes on that folder", () => {
  for (const crumb of pickerCrumbs(SHOP, HOME)) {
    const panes = pickerPanes(crumb.path);
    assert.equal(panes.right, crumb.path === "/" ? "/" : crumb.path);
    assert.ok(panes.left.length > 0);
  }
  // The root crumb shows the root's subfolders in the right pane.
  assert.deepEqual(pickerPanes(pickerCrumbs("/", HOME)[0]?.path ?? ""), { left: "/", right: "/" });
});

test("P7 a left-pane sibling selection keeps the same parent pane", () => {
  const sibling = pickerCrumbs(`${HOME}/beta`, HOME).pop();
  assert.ok(sibling);
  const panes = pickerPanes(sibling.path);
  assert.equal(panes.left, HOME);
  assert.equal(pickerSlideDirection(SHOP, sibling.path), "none");
});

test("P7 pickerSlideDirection names the pane transition", () => {
  assert.equal(pickerSlideDirection("/a", "/a/b"), "left");
  assert.equal(pickerSlideDirection("/", "/etc"), "left");
  assert.equal(pickerSlideDirection("/a/b", "/a"), "right");
  assert.equal(pickerSlideDirection("/etc", "/"), "right");
  assert.equal(pickerSlideDirection("/a/b", "/a/c"), "none");
  assert.equal(pickerSlideDirection("/a/b", "/a/b"), "none");
  // A shared string prefix is not a parent: /a/b is not an ancestor of /a/bc.
  assert.equal(pickerSlideDirection("/a/b", "/a/bc"), "none");
});

test("P7 the arrow reducer moves the highlight through the right pane", () => {
  const focus = { selected: "/tmp", active: "" };
  const down = pickerKeyReducer(focus, "ArrowDown", SUBS);
  assert.deepEqual(down, { focus: { selected: "/tmp", active: "/tmp/a" }, action: "none" });
  const downAgain = pickerKeyReducer(down.focus, "ArrowDown", SUBS);
  assert.equal(downAgain.focus.active, "/tmp/b");
  const atEnd = pickerKeyReducer({ selected: "/tmp", active: "/tmp/c" }, "ArrowDown", SUBS);
  assert.equal(atEnd.focus.active, "/tmp/c");
  const up = pickerKeyReducer({ selected: "/tmp", active: "/tmp/c" }, "ArrowUp", SUBS);
  assert.equal(up.focus.active, "/tmp/b");
  const first = pickerKeyReducer({ selected: "/tmp", active: "/tmp/a" }, "ArrowUp", SUBS);
  assert.equal(first.focus.active, "/tmp/a");
  // ArrowUp from no highlight jumps to the last entry.
  const last = pickerKeyReducer({ selected: "/tmp", active: "" }, "ArrowUp", SUBS);
  assert.equal(last.focus.active, "/tmp/c");
  // Nothing to move in an empty pane.
  assert.deepEqual(pickerKeyReducer(focus, "ArrowDown", EMPTY), { focus, action: "none" });
});

test("P7 ArrowRight descends and ArrowLeft ascends", () => {
  const right = pickerKeyReducer({ selected: "/tmp", active: "/tmp/b" }, "ArrowRight", SUBS);
  assert.deepEqual(right, { focus: { selected: "/tmp/b", active: "" }, action: "slide-left" });
  // With no highlight ArrowRight enters the first subfolder.
  const first = pickerKeyReducer({ selected: "/tmp", active: "" }, "ArrowRight", SUBS);
  assert.deepEqual(first, { focus: { selected: "/tmp/a", active: "" }, action: "slide-left" });
  // An empty pane has nothing to descend into.
  assert.deepEqual(pickerKeyReducer({ selected: "/tmp", active: "" }, "ArrowRight", EMPTY), {
    focus: { selected: "/tmp", active: "" },
    action: "none",
  });
  // Up one level, including the root edge case.
  const up = pickerKeyReducer({ selected: "/tmp/a/b", active: "" }, "ArrowLeft", EMPTY);
  assert.deepEqual(up, { focus: { selected: "/tmp/a", active: "" }, action: "slide-right" });
  const toRoot = pickerKeyReducer({ selected: "/tmp", active: "" }, "ArrowLeft", EMPTY);
  assert.deepEqual(toRoot, { focus: { selected: "/", active: "" }, action: "slide-right" });
  assert.deepEqual(pickerKeyReducer({ selected: "/", active: "" }, "ArrowLeft", EMPTY), {
    focus: { selected: "/", active: "" },
    action: "none",
  });
});

test("P7 Enter opens the selected folder", () => {
  const open = pickerKeyReducer({ selected: SHOP, active: `${SHOP}/docs` }, "Enter", SUBS);
  assert.deepEqual(open, { focus: { selected: SHOP, active: `${SHOP}/docs` }, action: "open" });
  // Unknown keys and focus normalization.
  assert.equal(pickerKeyReducer({ selected: "/tmp/a/", active: "" }, "x", SUBS).action, "none");
  assert.equal(pickerKeyReducer({ selected: "/tmp/a/", active: "" }, "Enter", SUBS).focus.selected, "/tmp/a");
});
