// The rows of the sidebar without markup: who stands under "Now", in which
// order, with which mark and words, and where a long title ends.

import test from "node:test";
import assert from "node:assert/strict";

import { cutTitle, nowRows, sessionMark } from "../src/sessionRows.ts";
import type { RunningToolView, RunningTurnView } from "../src/turns.ts";
import type { Question } from "../src/types.ts";

function tool(summary: string, name = "run_command"): RunningToolView {
  return { id: "c1", tool: name, summary, elapsedMs: 1, waitingForAnswer: false, output: "", truncated: false };
}

function view(sessionId: string, more: Partial<RunningTurnView> = {}): RunningTurnView {
  return {
    turnId: `turn-${sessionId}`,
    sessionId,
    workspace: "/work/shop",
    model: "main",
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

function question(kind: string, more: Partial<Question> = {}): Question {
  return { question_id: "q1", kind, title: "", detail: "", choices: [], ...more } as Question;
}

function waits(sessionId: string, asked: Question | null): RunningTurnView {
  return view(sessionId, { waitingForAnswer: true, pendingQuestion: asked });
}

function session(id: string, title = `Title ${id}`, status = "finished") {
  return { id, title, status: status as "finished", age_ms: 0, updated_at: null };
}

const PROJECTS = [
  { id: "/work/shop", name: "shop", label: "The shop", sessions: [session("a"), session("b"), session("c")] },
  { id: "/work/site", name: "site", sessions: [session("d"), session("e")] },
];

test("now: waiting sessions first, then running, and no other", () => {
  const rows = nowRows({ projects: PROJECTS, views: [view("a"), waits("d", question("plan_approval"))] });
  assert.deepEqual(
    rows.map((row) => [row.sessionId, row.kind, row.mark, row.text, row.folder, row.turnId]),
    [
      ["d", "waiting", "warn", "Asks about the plan", "site", "turn-d"],
      ["a", "running", "run", "Working", "The shop", "turn-a"],
    ],
  );
  assert.deepEqual(nowRows({ projects: PROJECTS, views: [] }), []);
});

test("now: a session has one row", () => {
  const rows = nowRows({ projects: PROJECTS, views: [view("a"), view("a")], runningIds: new Set(["a"]) });
  assert.deepEqual(rows.map((row) => [row.sessionId, row.kind]), [["a", "running"]]);
});

test("now: what a session waits for", () => {
  const cases: readonly (readonly [Question | null, string])[] = [
    [question("keep_files"), "Waits for your yes"],
    [question("host_command", { access: { command: "npm i", network: true } }), "Asks for the network"],
    [question("plan_approval"), "Asks about the plan"],
    [null, "Waits for your answer"],
  ];
  for (const [asked, text] of cases) {
    const [row] = nowRows({ projects: PROJECTS, views: [waits("a", asked)] });
    assert.equal(row?.text, text);
    assert.equal(row?.mark, "warn");
  }
});

test("now: a running turn says Working, whatever it does", () => {
  const busy = [
    view("a", { tools: [tool("run: make lint"), tool("read a.go")] }),
    view("a", { phase: "waiting_first_token" }),
    // The check that runs by itself waits for nobody.
    view("a", { pendingQuestion: question("check_running", { title: "Checking the result again" }) }),
  ];
  for (const running of busy) {
    const [row] = nowRows({ projects: PROJECTS, views: [running] });
    assert.deepEqual([row?.kind, row?.text, row?.stopping], ["running", "Working", false]);
  }
});

test("now: a turn that stops says so, and asks for nothing more", () => {
  const rows = nowRows({ projects: PROJECTS, views: [view("a", { stopping: true }), { ...waits("d", question("keep_files")), stopping: true }] });
  assert.deepEqual(rows.map((row) => [row.sessionId, row.kind, row.text, row.stopping]), [
    ["a", "running", "Stopping", true],
    ["d", "running", "Stopping", true],
  ]);
});

test("now: a turn whose session is not in the list keeps a row, but not in a search", () => {
  const [row] = nowRows({ projects: [], views: [view("x")] });
  assert.deepEqual([row?.title, row?.folder, row?.session, row?.turnId], ["Session in shop", "shop", null, "turn-x"]);
  assert.equal(nowRows({ projects: [], views: [view("x", { workspace: "" })] })[0]?.title, "Untitled session");
  assert.deepEqual(nowRows({ projects: PROJECTS, views: [view("x")], search: "title" }), []);
  assert.equal(nowRows({ projects: PROJECTS, views: [view("a")], search: "title" }).length, 1);
});

test("now: a running session that is not stored shows its first message", () => {
  const titles = { x: "Fix the slug", y: "", a: "not this one" };
  const rows = nowRows({ projects: PROJECTS, views: [view("x"), waits("y", question("clarify")), view("a"), view("z", { workspace: "" })], titles });
  assert.deepEqual(rows.map((row) => [row.sessionId, row.title, row.session?.id ?? null, row.turnId]), [
    ["y", "Session in shop", null, "turn-y"],
    ["x", "Fix the slug", null, "turn-x"],
    // The stored title can be renamed, so it wins.
    ["a", "Title a", "a", "turn-a"],
    ["z", "Untitled session", null, "turn-z"],
  ]);
  // A title alone is no running session, and no hit of a search.
  assert.deepEqual(nowRows({ projects: PROJECTS, views: [], runningIds: new Set(["x"]), titles }), []);
  assert.deepEqual(nowRows({ projects: [], views: [view("x")], titles, search: "slug" }), []);
});

test("now: a running session without a view has no turn to stop", () => {
  const [row] = nowRows({ projects: PROJECTS, views: [], runningIds: new Set(["a"]) });
  assert.deepEqual([row?.kind, row?.text, row?.turnId], ["running", "Working", null]);
});

test("a plain row: failed has its own mark", () => {
  assert.equal(sessionMark("failed"), "bad");
  assert.equal(sessionMark("finished"), "dot");
  assert.equal(sessionMark("active"), "dot");
});

test("a title that does not fit ends after a whole word", () => {
  const upTo = (length: number) => (text: string): boolean => text.length <= length;
  assert.equal(cutTitle("Fix the retry", upTo(13)), "Fix the retry");
  assert.equal(cutTitle("Fix the retry", upTo(12)), "Fix the\u2026");
  assert.equal(cutTitle("Fix the retry", upTo(7)), "Fix\u2026");
  // No comma before the ellipsis.
  assert.equal(cutTitle("Fix the retry, then the timer", upTo(16)), "Fix the retry\u2026");
  // Not even the first word fits: the style breaks it.
  assert.equal(cutTitle("internal/web/a_long_path.go is wrong", upTo(10)), "internal/web/a_long_path.go is wrong");
  assert.equal(cutTitle("oneword", upTo(3)), "oneword");
  const long = "one two three four five six seven eight nine ten".split(" ");
  for (let count = 1; count < long.length; count += 1) {
    const wanted = `${long.slice(0, count).join(" ")}\u2026`;
    assert.equal(cutTitle(long.join(" "), upTo(wanted.length)), wanted);
  }
});
