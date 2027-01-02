// What a notification tells, and when.

import test from "node:test";
import assert from "node:assert/strict";

import { noticeWords, noticesOf, readNotices, workOf, writeNotices } from "../src/news.ts";
import type { Work } from "../src/news.ts";
import type { NowRow } from "../src/sessionRows.ts";
import type { Team } from "../src/teams.ts";

const work = (id: string, state: Work["state"]): Work => ({ id, title: `Talk ${id}`, state });

test("a conversation is told once when it begins to wait and once when its work is over", () => {
  assert.deepEqual(noticesOf(null, [work("a", "asks")]), []); // after a reload nothing is new
  assert.deepEqual(noticesOf([work("a", "works")], [work("a", "asks"), work("b", "works")]), [{ id: "a", title: "Talk a", kind: "asks" }]);
  assert.deepEqual(noticesOf([work("a", "asks")], [work("a", "asks")]), []);
  assert.deepEqual(noticesOf([work("a", "asks")], [work("a", "works")]), []);
  assert.deepEqual(noticesOf([work("a", "works")], []), [{ id: "a", title: "Talk a", kind: "over" }]);
  assert.equal(noticeWords({ id: "a", title: "", kind: "asks" }), "Waits for your answer");
});

test("the conversations of teams count with the others, and each of them once", () => {
  const row = (sessionId: string, kind: NowRow["kind"]) => ({ sessionId, kind, title: sessionId }) as NowRow;
  const session = (id: string, title: string, state: string | null, asks: boolean) => ({ id, title, line: state === null ? null : { state }, needs: asks ? { kind: "question" } : null });
  const team = { name: "Bakery", sessions: [session("t1", "", "works", false), session("t2", "Page", "works", true), session("t3", "Old", "over", false), session("t4", "New", null, false)] } as unknown as Team;
  assert.deepEqual(workOf([row("c", "waiting"), row("d", "running"), row("t1", "running")], [team]), [
    { id: "t1", title: "Bakery", state: "works" },
    { id: "t2", title: "Page", state: "asks" },
    { id: "c", title: "c", state: "asks" },
    { id: "d", title: "d", state: "works" },
  ]);
});

test("they are off until the user says yes", () => {
  const kept = new Map<string, string>();
  const storage = { getItem: (key: string) => kept.get(key) ?? null, setItem: (key: string, value: string) => void kept.set(key, value) };
  assert.equal(readNotices(storage), false);
  writeNotices(storage, true);
  assert.equal(readNotices(storage), true);
  writeNotices(storage, false);
  assert.equal(readNotices(storage), false);
});
