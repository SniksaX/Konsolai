// The texts of the home page and the order of the recent sessions.
import test from "node:test";
import assert from "node:assert/strict";

import { STARTERS, flowLine, readFlow, recentSessions } from "../src/home.ts";
import type { RunningTurnView } from "../src/turns.ts";
import type { ProjectGroup, Question, SessionSummary } from "../src/types.ts";

const MINUTE = 60_000;

function session(id: string, ageMs: number | null, more: Partial<SessionSummary> = {}): SessionSummary {
  return { id, title: `Title ${id}`, status: "finished", age_ms: ageMs, updated_at: null, ...more };
}

function project(id: string, sessions: readonly SessionSummary[]): ProjectGroup {
  return { id, name: id, sessions };
}

function turn(sessionId: string, more: Partial<RunningTurnView> = {}): RunningTurnView {
  return {
    turnId: `t-${sessionId}`,
    sessionId,
    workspace: "/work/a",
    model: "m",
    phase: "thinking",
    tokens: null,
    elapsedMs: 0,
    waitingForAnswer: false,
    pendingQuestion: null,
    stopping: false,
    tools: [],
    ...more,
  };
}

function tool(summary: string, name = "run_command"): RunningTurnView["tools"][number] {
  return { id: "c1", tool: name, summary, elapsedMs: 0, waitingForAnswer: false, output: "", truncated: false };
}

function question(kind: string, more: Record<string, unknown> = {}): Question {
  return { id: "q", kind, title: "", ...more } as unknown as Question;
}

test("readFlow keeps the two known values only", () => {
  assert.equal(readFlow("try_first"), "try_first");
  assert.equal(readFlow("plan_first"), "plan_first");
  for (const value of [undefined, null, "", "Try first", 1, ["try_first"]]) {
    assert.equal(readFlow(value), null);
  }
});

test("flowLine: one promise for each flow, a warning without a sandbox, nothing when unknown", () => {
  assert.deepEqual(flowLine("try_first", ""), { text: "It tries in a sealed copy. You keep what already works.", tone: "muted" });
  assert.deepEqual(flowLine("plan_first", ""), { text: "You approve the plan. Linux keeps every command inside it.", tone: "muted" });
  assert.equal(flowLine(null, ""), null);
  for (const flow of ["try_first", "plan_first", null] as const) {
    assert.deepEqual(flowLine(flow, "no sandbox"), { text: "No sandbox: commands run on your machine", tone: "warn" });
    const container = flowLine(flow, "container, no inner sandbox");
    assert.equal(container?.tone, "warn");
    assert.match(container?.text ?? "", /the container is the only wall/);
    assert.doesNotMatch(container?.text ?? "", /your machine/);
  }
});

test("three starters, each with a text to send", () => {
  assert.deepEqual(
    STARTERS.map((starter) => starter.title),
    ["Fix a failing test", "Add tests to a file", "Explain this project"],
  );
  assert.ok(STARTERS.every((starter) => starter.note.length > 0 && starter.text.length > 20));
});

test("recentSessions: waiting, running, failed, rest; the newest first in each group", () => {
  const list = recentSessions(
    [
      project("a", [
        session("rest-new", MINUTE),
        session("failed-old", 90 * MINUTE, { status: "failed", last_reason: "ran out of\n tokens" }),
        session("run", 5 * MINUTE, { status: "active" }),
      ]),
      project("b", [session("failed-new", 10 * MINUTE, { status: "failed" }), session("wait", 300 * MINUTE, { status: "active" })]),
    ],
    [turn("run", { tools: [tool("make lint")] }), turn("wait", { waitingForAnswer: true, pendingQuestion: question("plan_approval") })],
  );
  assert.deepEqual(
    list.map((row) => [row.id, row.state, row.text, row.age, row.action]),
    [
      ["wait", "waiting", "Plan ready for you", "5h ago", "Review"],
      ["run", "running", "Running make lint", "5m ago", "Watch"],
      ["failed-new", "failed", "Failed", "10m ago", "Open"],
      ["failed-old", "failed", "ran out of tokens", "1h ago", "Open"],
      ["rest-new", "rest", "", "1m ago", "Open"],
    ],
  );
});

test("recentSessions: five at most, and a waiting session is never the one that is cut", () => {
  const many = Array.from({ length: 9 }, (_, index) => session(`s${index}`, index * MINUTE));
  const views = [turn("s8", { waitingForAnswer: true })];
  assert.deepEqual(recentSessions([project("a", many)], views).map((row) => row.id), ["s8", "s0", "s1", "s2", "s3"]);
  assert.equal(recentSessions([project("a", many)], views, 0, 2).length, 2);
  assert.deepEqual(recentSessions([], []), []);
});

test("recentSessions: what a waiting session asks for", () => {
  const ask = (pendingQuestion: Question | null): string | undefined =>
    recentSessions([project("a", [session("s", 0)])], [turn("s", { waitingForAnswer: true, pendingQuestion })])[0]?.text;
  assert.equal(
    ask(question("keep_files", { review: { files: [1, 2, 3].map((n) => ({ path: `f${n}`, kind: "changed" })) } })),
    "3 files wait for your yes",
  );
  assert.equal(ask(question("host_command", { access: { network: true } })), "Asks for the network");
  assert.equal(ask(question("other", { title: "Write\n here?" })), "Write here?");
  assert.equal(ask(null), "Waits for your answer");
});

test("recentSessions: the running check waits for nobody; without a tool the phase speaks", () => {
  const text = (more: Partial<RunningTurnView>): readonly [string, string] => {
    const row = recentSessions([project("a", [session("s", 0)])], [turn("s", more)])[0];
    assert.ok(row !== undefined);
    return [row.state, row.text];
  };
  assert.deepEqual(text({ pendingQuestion: question("check_running") }), ["running", "Thinking"]);
  assert.deepEqual(text({ phase: "waiting_first_token" }), ["running", "Waiting for the first token"]);
  assert.deepEqual(text({ phase: "streaming" }), ["running", "Writing the answer"]);
  assert.deepEqual(text({ phase: "something_new" }), ["running", "Running"]);
  assert.deepEqual(text({ tools: [tool("", "read_file")] }), ["running", "Running read_file"]);
  assert.deepEqual(text({ stopping: true, waitingForAnswer: true }), ["running", "Stopping…"]);
});

test("recentSessions: one row for a session, also when it is in two projects or not in the list yet", () => {
  const twice = session("s", MINUTE);
  const list = recentSessions([project("a", [twice]), project("b", [twice])], [turn("new", { waitingForAnswer: true }), turn("")]);
  assert.deepEqual(
    list.map((row) => [row.id, row.title, row.age]),
    [
      ["new", "Untitled session", ""],
      ["s", "Title s", "1m ago"],
    ],
  );
});

test("recentSessions: the age comes from updated_at when age_ms is missing, unknown ages go last", () => {
  const now = Date.parse("2026-01-01T12:00:00Z");
  const list = recentSessions(
    [project("a", [session("unknown", null), session("dated", null, { updated_at: "2026-01-01T10:00:00Z" }), session("old", 180 * MINUTE)])],
    [],
    now,
  );
  assert.deepEqual(
    list.map((row) => [row.id, row.age]),
    [
      ["dated", "2h ago"],
      ["old", "3h ago"],
      ["unknown", ""],
    ],
  );
});
