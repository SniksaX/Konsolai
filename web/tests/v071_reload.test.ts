// 0.7.1: a reload keeps the session the tab was showing. /api/sessions sorts
// its project groups by name, and the page used to open the first session of
// the first group: with two projects a reload jumped to another project's
// session and the next message went there. The list is a REAL /api/sessions
// answer captured from a running server (sanitized).
import test from "node:test";
import assert from "node:assert/strict";

import { LAST_SESSION_KEY, initialSessionId, readLastSession, runningSessionToOpen, writeLastSession } from "../src/history.ts";
import type { ProjectGroup } from "../src/types.ts";
import { loadJSON } from "./v071/fixtures.ts";

const projects = loadJSON<{ projects: readonly ProjectGroup[] }>("sessions.json").projects;
const projz = projects.find((project) => project.name === "projz");
const projzSession = (projz?.sessions[0] as { id: string } | undefined)?.id ?? "";

test("v071 reload: the remembered session wins over the group order", () => {
  assert.notEqual(projzSession, "");
  assert.notEqual(projects[0]?.name, "projz", "the server lists projy first");
  assert.equal(initialSessionId(projects, projzSession), projzSession);
});

test("v071 reload: without a remembered session the most recent one opens, whatever the group order", () => {
  const all = projects.flatMap((project) => project.sessions as readonly { id: string; updated_at: string }[]);
  const newest = [...all].sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))[0]?.id;
  assert.equal(initialSessionId(projects, null), newest);
  assert.equal(initialSessionId([...projects].reverse(), null), newest);
  // A remembered session that no longer exists falls back the same way.
  assert.equal(initialSessionId(projects, "00000000-0000-0000-0000-000000000000"), newest);
  assert.equal(initialSessionId([], null), null);
});

test("v071 reload: the tab remembers its session and survives a broken storage", () => {
  const values = new Map<string, string>();
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => void values.set(key, value), removeItem: (key: string) => void values.delete(key) };
  assert.equal(readLastSession(storage), null);
  writeLastSession(storage, projzSession);
  assert.equal(values.get(LAST_SESSION_KEY), projzSession);
  assert.equal(readLastSession(storage), projzSession);
  writeLastSession(storage, null);
  assert.equal(readLastSession(storage), null);
  const broken = {
    getItem: () => {
      throw new Error("denied");
    },
    setItem: () => {
      throw new Error("denied");
    },
    removeItem: () => {
      throw new Error("denied");
    },
  };
  assert.equal(readLastSession(broken), null);
  assert.doesNotThrow(() => writeLastSession(broken, projzSession));
});

test("a reload keeps the chat of the tab while other chats run", () => {
  const other = "00000000-0000-0000-0000-000000000001";
  const mine = "00000000-0000-0000-0000-000000000002";
  assert.equal(runningSessionToOpen([], [other, mine], mine), mine);
  assert.equal(runningSessionToOpen(projects, [other], projzSession), projzSession);
  assert.equal(runningSessionToOpen(projects, [other, mine], null), other);
  assert.equal(runningSessionToOpen(projects, [other], "00000000-0000-0000-0000-000000000003"), other);
  assert.equal(runningSessionToOpen(projects, [], projzSession), null);
});
