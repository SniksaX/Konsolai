// WEB-27 P6: collapsed project storage/toggle helpers and the ignored hidden flag.

import test from "node:test";
import assert from "node:assert/strict";

import {
  applyProjectPrefs,
  collapseAllProjects,
  COLLAPSED_PROJECTS_STORAGE_KEY,
  expandAllProjects,
  isProjectCollapsed,
  readCollapsedProjects,
  toggleCollapsed,
  writeCollapsedProjects,
} from "../src/projectPrefs.ts";
import type { ProjectGroup } from "../src/types.ts";

const HOME = ["", "home", "demo"].join("/");
const A = `${HOME}/alpha`;
const B = `${HOME}/beta`;

function project(path: string, name: string) {
  return { id: path, name, workspace: path, sessions: [] };
}

function storage(initial: Record<string, string> = {}) {
  const values = new Map(Object.entries(initial));
  return {
    values,
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
  };
}

test("P6 the stored hidden flag is ignored: every project is listed", () => {
  const prefs = {
    profile: "default",
    projects: [
      { path: A, label: "Shop", hidden: true, position: 0, parent: "" },
      { path: B, label: "", hidden: true, position: 1, parent: "" },
    ],
  };
  const merged = applyProjectPrefs([project(A, "alpha"), project(B, "beta")], prefs);
  assert.deepEqual(
    merged.map((row) => row.workspace),
    [A, B],
  );
  assert.equal(merged[0]?.label, "Shop");
  assert.equal(merged[1]?.label, undefined);
});

test("P6 collapsed storage reads/writes safely and defaults to expanded", () => {
  assert.deepEqual([...readCollapsedProjects(null)], []);
  assert.deepEqual([...readCollapsedProjects(undefined)], []);
  const values = storage();
  assert.deepEqual([...readCollapsedProjects(values)], []);
  writeCollapsedProjects(values, new Set([B, A]));
  assert.equal(values.values.get(COLLAPSED_PROJECTS_STORAGE_KEY), JSON.stringify([A, B].sort()));
  assert.deepEqual([...readCollapsedProjects(values)].sort(), [A, B].sort());
  values.values.set(COLLAPSED_PROJECTS_STORAGE_KEY, "not json");
  assert.deepEqual([...readCollapsedProjects(values)], []);
  values.values.set(COLLAPSED_PROJECTS_STORAGE_KEY, JSON.stringify([1, "x", null]));
  assert.deepEqual([...readCollapsedProjects(values)], ["x"]);
  const broken = {
    getItem: () => {
      throw new Error("blocked");
    },
    setItem: () => {
      throw new Error("blocked");
    },
  };
  assert.deepEqual([...readCollapsedProjects(broken)], []);
  writeCollapsedProjects(broken, new Set([A])); // must not throw
});

test("P6 collapse/expand/toggle helpers", () => {
  const collapsed = expandAllProjects();
  assert.equal(isProjectCollapsed(collapsed, A), false);
  const one = toggleCollapsed(collapsed, A);
  assert.equal(isProjectCollapsed(one, A), true);
  assert.equal(isProjectCollapsed(one, B), false);
  const two = toggleCollapsed(one, B);
  assert.deepEqual([...two].sort(), [A, B].sort());
  const reopened = toggleCollapsed(two, A);
  assert.equal(isProjectCollapsed(reopened, A), false);
  assert.equal(isProjectCollapsed(reopened, B), true);
  assert.deepEqual([...collapseAllProjects([A, B, ""])].sort(), [A, B].sort());
  assert.deepEqual([...expandAllProjects()], []);
  assert.equal(isProjectCollapsed(one, ""), false);
  const unchanged = toggleCollapsed(collapsed, "");
  assert.deepEqual([...unchanged], []);
});
