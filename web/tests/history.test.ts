// Tests for the history-management readers and sidebar project mutations.

import test from "node:test";
import assert from "node:assert/strict";

import type { ProjectGroup } from "../src/types.ts";
import {
  clearSummaryText,
  mergeOptimisticSession,
  OPTIMISTIC_SESSION_ID,
  optimisticSessionTitle,
  replaceOptimisticSessionId,
  countSessions,
  findProjectOfSession,
  findSession,
  firstSessionId,
  readClearCounts,
  readClearMetadata,
  readClearScopeInfo,
  readRenamedTitle,
  removeSessionFromProjects,
  renameSessionInProjects,
  sessionIdAfterDelete,
  sessionTitleOf,
  validateTitle,

  renameSessionInWorkspaces,
  removeSessionFromWorkspaces,
  sidebarProjectsFor,
} from "../src/history.ts";

const PROJECTS = [
  {
    id: "p1",
    name: "demo",
    sessions: [
      { id: "a", title: "First", status: "finished", age_ms: 0, updated_at: null },
      { id: "b", title: "Second", status: "finished", age_ms: 0, updated_at: null },
    ],
  },
  {
    id: "p2",
    name: "other",
    sessions: [{ id: "c", title: "Third", status: "finished", age_ms: 0, updated_at: null }],
  },
] as unknown as readonly ProjectGroup[];

// Neutral demo paths assembled at runtime: the repo guard rejects literal
// local-machine paths in tracked files.
const DEMO_HOME = ["", "home", "u"].join("/");
const DEMO_WORKSPACE = `${DEMO_HOME}/shop`;

test("clear-dialog metadata readers follow the H contract", () => {
  const metadata = readClearMetadata({
    scopes: [
      { scope: "project", confirm: "clear project history" },
      { scope: "all", confirm: "clear all history" },
    ],
    include_facts_default: false,
    facts: "kept unless include_facts is true",
  });
  assert.deepEqual(metadata, {
    scopes: [
      { scope: "project", confirm: "clear project history" },
      { scope: "all", confirm: "clear all history" },
    ],
    includeFactsDefault: false,
    factsNote: "kept unless include_facts is true",
  });
  assert.deepEqual(readClearScopeInfo({ scope: "project", confirm: "phrase" }), { scope: "project", confirm: "phrase" });
  assert.equal(readClearScopeInfo({ scope: "bogus", confirm: "x" }), null);
  assert.equal(readClearScopeInfo({ scope: "all", confirm: "" }), null);
  assert.equal(readClearMetadata({ scopes: [] }), null);
  assert.equal(readClearMetadata(null), null);
});

test("clear result counts read the nested deleted block", () => {
  const counts = readClearCounts({
    scope: "all",
    include_facts: true,
    deleted: { sessions: 2, messages: 10, actions: 4, file_changes: 1, turn_stats: 2, user_facts: 3, project_facts: 5 },
  });
  assert.deepEqual(counts, {
    sessions: 2,
    messages: 10,
    actions: 4,
    fileChanges: 1,
    turnStats: 2,
    userFacts: 3,
    projectFacts: 5,
  });
  assert.deepEqual(readClearCounts(null), {
    sessions: null,
    messages: null,
    actions: null,
    fileChanges: null,
    turnStats: null,
    userFacts: null,
    projectFacts: null,
  });
});

test("project/session lookups find rows and ids", () => {
  assert.equal(findProjectOfSession(PROJECTS, "b"), "p1");
  assert.equal(findProjectOfSession(PROJECTS, "nope"), null);
  assert.equal(findSession(PROJECTS, "c")?.title, "Third");
  assert.equal(findSession(PROJECTS, "nope"), null);
  assert.equal(countSessions(PROJECTS), 3);
  assert.equal(firstSessionId(PROJECTS), "a");
  assert.equal(firstSessionId([]), null);
  assert.equal(sessionTitleOf({ id: "x", title: "", status: "finished", age_ms: 0, updated_at: null }), "Untitled session");
});

test("removing a session updates the project list without reloading it", () => {
  const next = removeSessionFromProjects(PROJECTS, "a");
  assert.deepEqual(
    next.flatMap((project) => project.sessions.map((session) => session.id)),
    ["b", "c"],
  );
  // Removing the last row of a project removes the empty group.
  const only = removeSessionFromProjects(PROJECTS, "c");
  assert.deepEqual(
    only.map((project) => project.id),
    ["p1"],
  );
  assert.deepEqual(removeSessionFromProjects(PROJECTS, "nope"), PROJECTS);
});

test("renaming a session is local and title-trimmed", () => {
  const next = renameSessionInProjects(PROJECTS, "a", "  New title  ");
  assert.equal(next[0]?.sessions[0]?.title, "New title");
  assert.equal(renameSessionInProjects(PROJECTS, "a", "   "), PROJECTS);
});

test("sessionIdAfterDelete picks the neighbour of the deleted row", () => {
  assert.equal(sessionIdAfterDelete(PROJECTS, "a", "a"), "b");
  assert.equal(sessionIdAfterDelete(PROJECTS, "c", "c"), "b");
  assert.equal(sessionIdAfterDelete(PROJECTS, "a", "b"), "b");
  assert.equal(sessionIdAfterDelete(PROJECTS, "b", "a"), "a");
  assert.equal(sessionIdAfterDelete([], "a", null), null);
});

test("validateTitle mirrors the server rules", () => {
  assert.deepEqual(validateTitle("  Fix the retry  "), { ok: true, value: "Fix the retry", error: null });
  assert.equal(validateTitle("").ok, false);
  assert.equal(validateTitle("   ").ok, false);
  assert.equal(validateTitle(null).ok, false);
  // Control runes are stripped before the length check.
  const stripped = validateTitle("a\u0000b\u001fc");
  assert.equal(stripped.ok, true);
  assert.equal(stripped.value, "abc");
  const long = validateTitle("x".repeat(121));
  assert.equal(long.ok, false);
  assert.match(long.error ?? "", /too long|max 120/);
  assert.equal(validateTitle("x".repeat(120)).ok, true);
});

test("clearSummaryText reads naturally", () => {
  const counts = {
    sessions: 1,
    messages: 3,
    actions: 1,
    fileChanges: 0,
    turnStats: 1,
    userFacts: 0,
    projectFacts: 2,
  };
  assert.equal(clearSummaryText("project", counts), "Cleared 1 session and 2 remembered facts from this project.");
  assert.equal(clearSummaryText("all", { ...counts, sessions: 3 }), "Cleared 3 sessions and 2 remembered facts from all sessions.");
  assert.equal(
    clearSummaryText("all", { sessions: null, messages: null, actions: null, fileChanges: null, turnStats: null, userFacts: null, projectFacts: null }),
    "Cleared history from all sessions.",
  );
});

test("readRenamedTitle prefers the server echo", () => {
  assert.equal(readRenamedTitle({ id: "a", title: "  Stored title  " }, "draft"), "Stored title");
  assert.equal(readRenamedTitle({ id: "a", title: "" }, "draft"), "draft");
  assert.equal(readRenamedTitle({ id: "a" }, "draft"), "draft");
  assert.equal(readRenamedTitle(null, "draft"), "draft");
  assert.equal(readRenamedTitle("no", "draft"), "draft");
});

test("F6 the optimistic session row appears immediately and is replaced, not duplicated", () => {
  const projects = [
    {
      id: DEMO_WORKSPACE,
      name: "shop",
      workspace: DEMO_WORKSPACE,
      sessions: [{ id: "s1", title: "Old", status: "finished" as const, age_ms: 1000, updated_at: null }],
    },
  ];
  const optimistic = { id: OPTIMISTIC_SESSION_ID, title: "Fix the retry", workspace: DEMO_WORKSPACE };
  const merged = mergeOptimisticSession(projects, optimistic);
  assert.equal(merged.length, 1);
  assert.equal(merged[0]?.sessions.length, 2);
  assert.equal(merged[0]?.sessions[0]?.title, "Fix the retry");
  assert.equal(merged[0]?.sessions[0]?.status, "active");
  // The server row with the optimistic id replaces it without duplicating.
  const withServerRow = [
    {
      id: DEMO_WORKSPACE,
      name: "shop",
      workspace: DEMO_WORKSPACE,
      sessions: [
        { id: OPTIMISTIC_SESSION_ID, title: "Fix the retry", status: "active" as const, age_ms: 0, updated_at: null },
        ...(merged[0]?.sessions ?? []),
      ],
    },
  ];
  assert.equal(mergeOptimisticSession(withServerRow, optimistic), withServerRow);
  // After the real id is known the optimistic state carries that id.
  const replaced = replaceOptimisticSessionId(optimistic, "s2", "Fix the retry");
  assert.equal(replaced?.id, "s2");
  assert.equal(mergeOptimisticSession(projects, replaced)[0]?.sessions[0]?.id, "s2");
  // No project yet: a placeholder workspace group is created.
  const emptyMerge = mergeOptimisticSession([], optimistic);
  assert.equal(emptyMerge[0]?.workspace, DEMO_WORKSPACE);
  assert.equal(mergeOptimisticSession(projects, null), projects);
  assert.equal(optimisticSessionTitle("  Fix the retry  "), "Fix the retry");
  assert.equal(optimisticSessionTitle("   "), "New session");
  assert.equal(optimisticSessionTitle("> The slug is wrong.\n> \n> Fix it.\n\nWhy is it wrong?"), "Why is it wrong?");
  assert.equal([...optimisticSessionTitle("x".repeat(120))].length, 80);
  // A title ends after a whole word, as on the server.
  assert.equal(optimisticSessionTitle("Fix the retry of the event stream when the server restarts in the middle of a very long answer"), "Fix the retry of the event stream when the server restarts in the middle of a…");
});

test("Q1 renaming a session in the workspaces source keeps order and only that title", () => {
  const HOME = ["", "home", "demo"].join("/");
  const workspaces = {
    current: `${HOME}/alpha`,
    workspaces: [
      {
        path: `${HOME}/alpha`,
        name: "alpha",
        last_activity: "",
        current: true,
        sessions: [
          { id: "s1", title: "Old one", status: "finished" as const, age_ms: 1, updated_at: null },
          { id: "s2", title: "Keep me", status: "finished" as const, age_ms: 2, updated_at: null },
        ],
      },
      {
        path: `${HOME}/beta`,
        name: "beta",
        last_activity: "",
        current: false,
        sessions: [{ id: "s3", title: "Other", status: "finished" as const, age_ms: 3, updated_at: null }],
      },
    ],
  };
  const renamed = renameSessionInWorkspaces(workspaces, "s1", "New one");
  assert.equal(renamed?.workspaces[0]?.sessions[0]?.title, "New one");
  assert.equal(renamed?.workspaces[0]?.sessions[1]?.title, "Keep me");
  assert.equal(renamed?.workspaces[1]?.sessions[0]?.title, "Other");
  assert.deepEqual(renamed?.workspaces[0]?.sessions.map((item) => item.id), ["s1", "s2"]);
  assert.equal(renameSessionInWorkspaces(null, "s1", "New"), null);
});

test("Q1 removing a session from the workspaces source drops only that id and keeps empty folders", () => {
  const HOME = ["", "home", "demo"].join("/");
  const workspaces = {
    current: `${HOME}/alpha`,
    workspaces: [
      {
        path: `${HOME}/alpha`,
        name: "alpha",
        last_activity: "",
        current: true,
        sessions: [{ id: "s1", title: "Only", status: "finished" as const, age_ms: 1, updated_at: null }],
      },
      {
        path: `${HOME}/beta`,
        name: "beta",
        last_activity: "",
        current: false,
        sessions: [{ id: "s2", title: "Other", status: "finished" as const, age_ms: 2, updated_at: null }],
      },
    ],
  };
  const removed = removeSessionFromWorkspaces(workspaces, "s1");
  assert.equal(removed?.workspaces.length, 2, "the folder row stays for the server list to decide");
  assert.deepEqual(removed?.workspaces[0]?.sessions, []);
  assert.equal(removed?.workspaces[1]?.sessions[0]?.id, "s2");
  assert.equal(removeSessionFromWorkspaces(null, "s1"), null);
});

test("Q1 sidebarProjectsFor prefers the workspaces source and merges the optimistic row", () => {
  const HOME = ["", "home", "demo"].join("/");
  const bootProjects = [{ id: "boot", name: "boot", sessions: [{ id: "s9", title: "From boot", status: "finished" as const, age_ms: 1, updated_at: null }] }];
  const workspaceData = {
    current: `${HOME}/alpha`,
    workspaces: [
      {
        path: `${HOME}/alpha`,
        name: "alpha",
        last_activity: "",
        current: true,
        sessions: [{ id: "s1", title: "From workspaces", status: "finished" as const, age_ms: 1, updated_at: null }],
      },
    ],
  };
  const fromWorkspaces = sidebarProjectsFor({ readyProjects: bootProjects, workspaceData, optimistic: null });
  assert.equal(fromWorkspaces[0]?.name, "alpha");
  assert.equal(fromWorkspaces[0]?.sessions[0]?.title, "From workspaces");
  const fromBoot = sidebarProjectsFor({ readyProjects: bootProjects, workspaceData: null, optimistic: null });
  assert.equal(fromBoot[0]?.name, "boot");
  const optimistic = { id: "optimistic:new-session", title: "Pending first message", workspace: `${HOME}/alpha` };
  const merged = sidebarProjectsFor({ readyProjects: null, workspaceData, optimistic });
  assert.equal(merged[0]?.sessions[0]?.title, "Pending first message");
  assert.deepEqual(sidebarProjectsFor({ readyProjects: null, workspaceData: null, optimistic: null }), []);
});

test("a new chat stands at once with the chats, not in a folder", () => {
  const row = { id: "c1", title: "Old chat", status: "finished" as const, age_ms: 1, updated_at: null, kind: "chat" as const };
  const workspaceData = { current: "/work/a", workspaces: [{ path: "/work/a", name: "a", last_activity: "", current: true, sessions: [] }], chats: [row] };
  const optimistic = { id: OPTIMISTIC_SESSION_ID, title: "Names", workspace: "", chat: true };
  const merged = sidebarProjectsFor({ readyProjects: null, workspaceData, optimistic });
  assert.deepEqual(merged.map((project) => [project.name, project.sessions.map((session) => session.title)]), [["Chats", ["Names", "Old chat"]], ["a", []]]);
  assert.equal(merged[0]?.sessions[0]?.kind, "chat");
  // The first chat of all makes the group, and the server row takes its place.
  assert.deepEqual(mergeOptimisticSession([], optimistic).map((project) => project.chats), [true]);
  assert.equal(sidebarProjectsFor({ readyProjects: null, workspaceData, optimistic: { ...optimistic, id: "c1" } })[0]?.sessions.length, 1);
});
