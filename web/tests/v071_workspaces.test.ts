// 0.7.1 A12: an opened folder is a sidebar project at once, before its first
// session, and stays after a reload; the launch folder too. The server list is
// a REAL /api/workspaces answer captured from a running server (sanitized).
import test from "node:test";
import assert from "node:assert/strict";

import { mergeOpenedFolders, readOpenedFolders, rememberOpenedFolder, OPENED_FOLDERS_KEY } from "../src/workspace.ts";
import { readWorkspaces, withChats, workspacesToProjects } from "../src/workspace.ts";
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

const chatRow = (id: string): Record<string, unknown> => ({ id, title: id, status: "finished", age_ms: 1, updated_at: null, kind: "chat" });

test("chats: one group before the folders, newest first, and it stays when a folder is opened", () => {
  const response = readWorkspaces({ ...loadJSON<Record<string, unknown>>("workspaces.json"), chats: [chatRow("c2"), { title: "no id" }, chatRow("c1")] });
  assert.deepEqual(response?.chats?.map((session) => [session.id, session.kind]), [["c2", "chat"], ["c1", "chat"]]);
  const projects = workspacesToProjects(mergeOpenedFolders(response, ["/work/projz"], null));
  assert.deepEqual([projects[0]?.name, projects[0]?.chats, projects[0]?.workspace], ["Chats", true, undefined]);
  assert.deepEqual(projects[0]?.sessions.map((session) => session.id), ["c2", "c1"]);
  assert.equal(projects.filter((project) => project.chats === true).length, 1);
  assert.equal(workspacesToProjects({ current: "", workspaces: [], chats: [] }).length, 0, "no empty group");
});

test("chats: an older server without them reads as before", () => {
  const response = readWorkspaces(loadJSON("workspaces.json"));
  assert.equal(response !== null && "chats" in response, false);
});

test("chats: the ones in the list of all sessions leave their group", () => {
  const row = { id: "s1", title: "s1", status: "finished" as const, age_ms: 1, updated_at: null };
  const chat = { ...row, id: "c1", kind: "chat" as const };
  const groups = [{ id: "other", name: "Other", sessions: [chat] }, { id: "p", name: "p", sessions: [row, { ...chat, id: "c2" }] }];
  assert.deepEqual(withChats(groups).map((group) => [group.name, group.sessions.map((session) => session.id)]), [["Chats", ["c1", "c2"]], ["p", ["s1"]]]);
  const without = [{ id: "p", name: "p", sessions: [row] }];
  assert.equal(withChats(without), without);
});
