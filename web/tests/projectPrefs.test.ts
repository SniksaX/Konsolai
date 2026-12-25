// WEB-24 F4: project display preferences (label, hidden, order, one-level nest).

import test from "node:test";
import assert from "node:assert/strict";

import {
  applyProjectPrefs,
  canNestProject,
  isPathDescendant,
  prefPatchForHidden,
  prefPatchForParent,
  prefPatchForRename,
  projectLabel,
  readProjectPref,
  readProjectPrefs,
  reorderedPaths,
  topLevelOrder,
} from "../src/projectPrefs.ts";

const HOME = ["", "home", "demo"].join("/");
const A = `${HOME}/alpha`;
const B = `${HOME}/beta`;
const C = `${HOME}/gamma`;

function project(path: string, name: string) {
  return { id: path, name, workspace: path, sessions: [] };
}

test("F4 readProjectPrefs normalizes rows and tolerant bare lists", () => {
  const prefs = readProjectPrefs({
    profile: "default",
    projects: [
      { path: A, label: "Shop", hidden: true, position: 2, parent: "" },
      { path: B },
    ],
  });
  assert.equal(prefs?.profile, "default");
  assert.deepEqual(prefs?.projects[0], { path: A, label: "Shop", hidden: true, position: 2, parent: "" });
  assert.deepEqual(prefs?.projects[1], { path: B, label: "", hidden: false, position: 0, parent: "" });
  assert.equal(readProjectPrefs([{ path: A }])?.projects.length, 1);
  assert.equal(readProjectPref(null), null);
  assert.equal(readProjectPref({ path: "" }), null);
});

test("P6 merge applies label and position order and ignores the stored hidden flag", () => {
  const projects = [project(B, "beta"), project(A, "alpha"), project(C, "gamma")];
  const prefs = readProjectPrefs({
    projects: [
      { path: A, label: "Alpha shop", hidden: false, position: 0, parent: "" },
      { path: B, label: "", hidden: true, position: 1, parent: "" },
      { path: C, label: "", hidden: false, position: 2, parent: "" },
    ],
  });
  const merged = applyProjectPrefs(projects, prefs);
  assert.deepEqual(merged.map((row) => row.workspace), [A, B, C], "a stored hidden row is still listed");
  assert.equal(merged[0]?.label, "Alpha shop");
  assert.equal(projectLabel({ id: B, name: "beta", sessions: [] }, prefs), "beta");
  const bare = applyProjectPrefs(projects, null);
  assert.deepEqual(bare.map((row) => row.workspace), [A, B, C]);
});

test("F4 one-level nesting places children after their parent and enforces cycles", () => {
  assert.equal(canNestProject(A, B), true);
  assert.equal(canNestProject(A, A), false);
  assert.equal(canNestProject(A, `${A}/sub`), false);
  assert.equal(isPathDescendant(`${A}/sub`, A), true);
  assert.equal(isPathDescendant(A, A), false);
  assert.deepEqual(prefPatchForParent(A, B), { path: A, parent: B });
  assert.deepEqual(prefPatchForParent(A, ""), { path: A, parent: null });
  const prefs = readProjectPrefs({
    projects: [
      { path: A, label: "", hidden: false, position: 0, parent: "" },
      { path: B, label: "", hidden: false, position: 1, parent: A },
      { path: C, label: "", hidden: false, position: 2, parent: "" },
    ],
  });
  const merged = applyProjectPrefs([project(A, "alpha"), project(B, "beta"), project(C, "gamma")], prefs);
  assert.deepEqual(
    merged.map((row) => [row.workspace, row.depth]),
    [
      [A, 0],
      [B, 1],
      [C, 0],
    ],
  );
});

test("F4 drag order helpers reorder top-level rows without duplicating", () => {
  const prefs = readProjectPrefs({
    projects: [
      { path: A, label: "", hidden: false, position: 0, parent: "" },
      { path: B, label: "", hidden: false, position: 1, parent: "" },
      { path: C, label: "", hidden: false, position: 2, parent: "" },
    ],
  });
  const projects = [project(A, "alpha"), project(B, "beta"), project(C, "gamma")];
  assert.deepEqual(topLevelOrder(projects, prefs), [A, B, C]);
  assert.deepEqual(reorderedPaths([A, B, C], C, A), [C, A, B]);
  assert.deepEqual(reorderedPaths([A, B, C], A, C), [B, A, C]);
  assert.deepEqual(reorderedPaths([A, B, C], B, B), [A, B, C]);
  assert.deepEqual(reorderedPaths([A, B], C, A), [C, A, B]);
  assert.deepEqual(prefPatchForRename(A, "  Shop  "), { path: A, label: "Shop" });
  assert.equal(prefPatchForRename(A, "x".repeat(120)).label.length, 80);
  assert.deepEqual(prefPatchForHidden(A, true), { path: A, hidden: true });
});

test("the chats are no project that can be ordered", () => {
  const chats = { id: "chats", name: "Chats", chats: true, sessions: [] };
  assert.deepEqual(topLevelOrder([chats, project(A, "alpha"), project(B, "beta")], null), [A, B]);
});
