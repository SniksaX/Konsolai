// The two sides, Chat and Code: what is remembered, what stands where, what waits.
import test from "node:test";
import assert from "node:assert/strict";

import { SIDE_KEY, chatDays, onSide, readSide, sideOf, waitingBySide, waitingWords, writeSide } from "../src/side.ts";
import { nowRows } from "../src/sessionRows.ts";
import type { RunningTurnView } from "../src/turns.ts";
import type { ProjectGroup, SessionSummary } from "../src/types.ts";

function store(value?: string) {
  const values = new Map<string, string>(value === undefined ? [] : [[SIDE_KEY, value]]);
  return { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, next: string) => void values.set(key, next) };
}

const row = (id: string, more: Partial<SessionSummary> = {}): SessionSummary => ({ id, title: id, status: "finished", age_ms: 0, updated_at: null, ...more });

const GROUPS: readonly ProjectGroup[] = [
  { id: "chats", name: "Chats", chats: true, sessions: [row("c1", { kind: "chat" })] },
  { id: "/w/shop", name: "shop", workspace: "/w/shop", sessions: [row("s1"), row("s2")] },
];

test("the last side is remembered: that of the tab before that of the browser, Code at first", () => {
  assert.equal(readSide(store(), store()), "code");
  assert.equal(readSide(store("code"), store("chat")), "code");
  assert.equal(readSide(store(), store("chat")), "chat");
  assert.equal(readSide(store("other"), null, undefined), "code");
  const tab = store();
  const browser = store();
  writeSide("chat", tab, browser, null);
  assert.equal(readSide(tab), "chat");
  assert.equal(readSide(browser), "chat");
  const broken = { getItem: () => { throw new Error("closed"); }, setItem: () => { throw new Error("closed"); } };
  assert.equal(readSide(broken, store("chat")), "chat");
  assert.doesNotThrow(() => writeSide("chat", broken));
});

test("a session has the side of its group", () => {
  assert.equal(sideOf(GROUPS, "c1"), "chat");
  assert.equal(sideOf(GROUPS, "s2"), "code");
  assert.equal(sideOf(GROUPS, "gone"), null);
  assert.deepEqual(onSide(GROUPS, "chat").map((group) => group.id), ["chats"]);
  assert.deepEqual(onSide(GROUPS, "code").map((group) => group.id), ["/w/shop"]);
});

test("what waits is counted for each side, also a session that the list does not have yet", () => {
  const view = (sessionId: string, waitingForAnswer: boolean, workspace: string): RunningTurnView =>
    ({ turnId: `t-${sessionId}`, sessionId, workspace, model: "m", phase: "", tokens: null, elapsedMs: 0, waitingForAnswer, pendingQuestion: null, stopping: false, tools: [] }) as RunningTurnView;
  const rows = nowRows({ projects: GROUPS, views: [view("c1", true, ""), view("s1", true, "/w/shop"), view("s2", false, "/w/shop"), view("new", true, "/w/other"), view("new-chat", true, "")] });
  assert.deepEqual(waitingBySide(rows), { chat: 2, code: 2 });
  assert.equal(waitingWords("code", 1), "1 session waits for you");
  assert.equal(waitingWords("code", 2), "2 sessions wait for you");
  assert.equal(waitingWords("chat", 2), "2 chats wait for you");
});

test("chats by day: the days of the calendar, not stretches of 24 hours", () => {
  const now = new Date(2026, 11, 9, 0, 30).getTime();
  const at = (...time: [number, number, number, number]): string => new Date(...time).toISOString();
  const days = chatDays(
    [
      row("now", { age_ms: 1000 }),
      row("late", { updated_at: at(2026, 11, 8, 23), age_ms: 0 }),
      row("early", { updated_at: at(2026, 11, 8, 0) }),
      row("before", { updated_at: at(2026, 11, 7, 23) }),
      row("unknown", { age_ms: null }),
    ],
    now,
  );
  assert.deepEqual(
    days.map((day) => [day.name, day.sessions.map((session) => session.id)]),
    [["Today", ["now"]], ["Yesterday", ["late", "early"]], ["Earlier", ["before", "unknown"]]],
  );
  assert.deepEqual(chatDays([], now), []);
});
