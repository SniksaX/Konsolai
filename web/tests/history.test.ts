// Tests for the history-management readers and sidebar project mutations.

import test from "node:test";
import assert from "node:assert/strict";

import type { ProjectGroup } from "../src/types.ts";
import {
  clearSummaryText,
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
