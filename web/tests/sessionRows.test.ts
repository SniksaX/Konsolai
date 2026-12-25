// The rows of the sidebar without markup: who stands under "Now", in which
// order, with which mark and words.

import test from "node:test";
import assert from "node:assert/strict";

import { nowRows, runningText, sessionMark } from "../src/sessionRows.ts";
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

test("now: waiting sessions first, then running, then the turns that ended here", () => {
  const rows = nowRows({
    projects: PROJECTS,
    views: [view("a"), waits("d", question("plan_approval"))],
    kept: { e: "Kept, 3 files", b: "Nothing kept" },
  });
  assert.deepEqual(
    rows.map((row) => [row.sessionId, row.kind, row.mark, row.text, row.folder, row.turnId]),
    [
      ["d", "waiting", "warn", "Plan ready for you", "site", "turn-d"],
      ["a", "running", "run", "Thinking", "The shop", "turn-a"],
      ["e", "kept", "ok", "Kept, 3 files", "site", null],
      ["b", "kept", "dot", "Nothing kept", "The shop", null],
    ],
  );
});

test("now: a session has one row, and a new turn replaces the end of the last one", () => {
  const rows = nowRows({ projects: PROJECTS, views: [view("a"), view("a")], runningIds: new Set(["a"]), kept: { a: "Kept, 1 file" } });
  assert.deepEqual(rows.map((row) => [row.sessionId, row.kind]), [["a", "running"]]);
});

test("now: nothing runs, nothing ended", () => {
  assert.deepEqual(nowRows({ projects: PROJECTS, views: [] }), []);
  assert.deepEqual(nowRows({ projects: PROJECTS, views: [], kept: { a: " ", gone: "Kept, 1 file" } }), []);
});

test("now: what a session waits for, with and without the facts of the server", () => {
  const file = (path: string) => ({ path, kind: "new" as const, added: 1, removed: 0 });
  const review = { added: 1, removed: 0, packages: 0 };
  const cases: readonly (readonly [Question | null, string])[] = [
    [question("keep_files", { review: { ...review, files: [file("a"), file("b"), file("c")] } }), "3 files wait for your yes"],
    [question("keep_files", { review: { ...review, files: [file("a")] } }), "1 file waits for your yes"],
    [question("keep_files", { review: { ...review, packages: 2 } }), "2 packages wait for your yes"],
    [question("keep_files"), "Changes wait for your yes"],
    [question("host_command", { access: { command: "npm i", network: true } }), "Asks for the network"],
    [question("host_command", { access: { command: "npm i", network: true, host: true } }), "Asks to run a command outside the sandbox"],
    [question("host_command"), "Asks about a command"],
    [question("plan_approval"), "Plan ready for you"],
    [question("clarify"), "Asks what you mean"],
    [question("sensitive_write", { title: "Write .env?\nIt has keys" }), "Write .env? It has keys"],
    [question("sensitive_write"), "Waits for your answer"],
    [null, "Waits for your answer"],
  ];
  for (const [asked, text] of cases) {
    const [row] = nowRows({ projects: PROJECTS, views: [waits("a", asked)] });
    assert.equal(row?.text, text);
    assert.equal(row?.mark, "warn");
  }
});

test("now: what a running turn does", () => {
  assert.equal(runningText(view("a", { tools: [tool("run: make lint"), tool("read a.go")] })), "Running make lint");
  assert.equal(runningText(view("a", { tools: [tool("write a.go\n  (3 B)")] })), "Running write a.go (3 B)");
  assert.equal(runningText(view("a", { tools: [tool("", "read_file")] })), "Running read_file");
  assert.equal(runningText(view("a", { phase: "waiting_first_token" })), "Waiting for the first token");
  assert.equal(runningText(view("a", { phase: "streaming" })), "Streaming");
  assert.equal(runningText(view("a", { phase: "some_new_phase" })), "Some new phase");
  assert.equal(runningText(view("a", { phase: "" })), "Running");
});

test("now: the check that runs by itself waits for nobody", () => {
  const [row] = nowRows({
    projects: PROJECTS,
    views: [view("a", { pendingQuestion: question("check_running", { title: "Checking the result again" }) })],
  });
  assert.equal(row?.kind, "running");
  assert.equal(row?.text, "Checking the result again");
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
  assert.deepEqual([row?.kind, row?.text, row?.turnId], ["running", "Running", null]);
});

test("a plain row: failed has its own mark", () => {
  assert.equal(sessionMark("failed"), "bad");
  assert.equal(sessionMark("finished"), "dot");
  assert.equal(sessionMark("active"), "dot");
});
