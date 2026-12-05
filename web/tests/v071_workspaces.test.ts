// 0.7.1 A12: an opened folder is a sidebar project at once, before its first
// session, and stays after a reload; the launch folder too. The server list is
// a REAL /api/workspaces answer captured from a running server (sanitized).
import test from "node:test";
import assert from "node:assert/strict";

import { mergeOpenedFolders, readOpenedFolders, rememberOpenedFolder, OPENED_FOLDERS_KEY } from "../src/workspace.ts";
import { readWorkspaces } from "../src/workspace.ts";
import { loadJSON } from "./v071/fixtures.ts";

function memoryStorage(): Storage {
  const values = new Map<string, string>();
  return {
    get length() {
      return values.size;
    },
    clear: () => values.clear(),
    getItem: (key: string) => values.get(key) ?? null,
    key: (index: number) => [...values.keys()][index] ?? null,
    removeItem: (key: string) => {
      values.delete(key);
    },
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
  };
}

const throwing: Storage = {
  length: 0,
  clear: () => undefined,
  getItem: () => {
    throw new Error("storage disabled");
  },
  key: () => null,
  removeItem: () => undefined,
  setItem: () => {
    throw new Error("storage disabled");
  },
};

test("v071 workspaces: the launch folder is a project with no session yet", () => {
  const response = readWorkspaces(loadJSON("workspaces.json"));
  assert.ok(response !== null);
  const merged = mergeOpenedFolders(response, [], null);
  const launch = merged.workspaces.find((workspace) => workspace.path === "/work/launch");
  assert.ok(launch !== undefined);
  assert.equal(launch.sessions.length, 0);
  assert.equal(merged.current, "/work/launch");
});

test("v071 workspaces: an opened folder appears at once and becomes current", () => {
  const response = readWorkspaces(loadJSON("workspaces.json"));
  const merged = mergeOpenedFolders(response, ["/work/projz"], "/work/projz");
  assert.equal(merged.current, "/work/projz");
  const opened = merged.workspaces.find((workspace) => workspace.path === "/work/projz");
  assert.ok(opened !== undefined);
  assert.equal(opened.name, "projz");
  assert.equal(opened.current, true);
  assert.deepEqual(opened.sessions, []);
  assert.equal(merged.workspaces.filter((workspace) => workspace.current).length, 1, "one current folder");
  // A folder the server already lists keeps its sessions, not a second row.
  const known = mergeOpenedFolders(response, ["/work/projy"], "/work/projy");
  assert.equal(known.workspaces.filter((workspace) => workspace.path === "/work/projy").length, 1);
  assert.equal(known.workspaces.find((workspace) => workspace.path === "/work/projy")?.sessions.length, 1);
});

test("v071 workspaces: a server refresh keeps the opened folders", () => {
  const response = readWorkspaces(loadJSON("workspaces.json"));
  const merged = mergeOpenedFolders(response, ["/work/projz", "/work/projw"], "/work/projz");
  assert.deepEqual(
    merged.workspaces.map((workspace) => workspace.path).filter((path) => path.startsWith("/work/proj")).sort(),
    ["/work/projw", "/work/projy", "/work/projz"],
  );
  // Before the server answered at all, the opened folders still show.
  assert.deepEqual(mergeOpenedFolders(null, ["/work/projz"], "/work/projz").workspaces.map((workspace) => workspace.path), ["/work/projz"]);
});

test("v071 workspaces: opened folders persist per viewer and survive a broken storage", () => {
  const storage = memoryStorage();
  assert.deepEqual(readOpenedFolders(storage), []);
  rememberOpenedFolder(storage, "/work/projz");
  rememberOpenedFolder(storage, "/work/projw");
  rememberOpenedFolder(storage, "/work/projz");
  assert.deepEqual(readOpenedFolders(storage), ["/work/projz", "/work/projw"], "most recent first, no duplicate");
  storage.setItem(OPENED_FOLDERS_KEY, "{not json");
  assert.deepEqual(readOpenedFolders(storage), []);
  storage.setItem(OPENED_FOLDERS_KEY, JSON.stringify(["relative/path", 7, "/work/ok"]));
  assert.deepEqual(readOpenedFolders(storage), ["/work/ok"], "only absolute paths");
  assert.deepEqual(readOpenedFolders(throwing), []);
  assert.doesNotThrow(() => rememberOpenedFolder(throwing, "/work/projz"));
  for (let index = 0; index < 30; index += 1) {
    rememberOpenedFolder(storage, `/work/p${index}`);
  }
  assert.equal(readOpenedFolders(storage).length, 20, "capped");
});
