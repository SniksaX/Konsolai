// The board of a run: who does what in words, and where it stands on the time line.
import test from "node:test";
import assert from "node:assert/strict";

import { boardTitle, caughtLine, filesLine, memberLine, memberState, needsOf, pageNow, pathOf, readBoard, readRuns, runFoot, timeLine, withLive, withModelNames, workersOf } from "../src/teamBoard.ts";
import type { Board, TeamRun } from "../src/teamBoard.ts";

const at = (minute: number): string => new Date(Date.UTC(2026, 11, 1, 10) + minute * 60_000).toISOString();
const ms = (minute: number): number => Date.parse(at(minute));

const member = (name: string, state: string, task = "", more: Record<string, unknown> = {}): Record<string, unknown> => ({ name, title: name.toUpperCase(), model: "m", spent: 0.1, state, task, ...more });
const RAW = {
  line: { state: "works", working: 1, workers: 3, spent: 1.13, money: 5 },
  members: [member("lead", "working"), member("data", "done", "tables", { files: ["db/a.sql", "db/b.sql"] }), member("api", "working", "routes"), member("page", "waiting", "screen")],
  tasks: [
    { id: "tables", title: "The tables", worker: "data", status: "joined", caught: 1, spans: [{ from: at(1), to: at(3), red: true }, { from: at(4), to: at(5) }] },
    { id: "routes", title: "The routes", worker: "api", status: "working", needs: ["tables"], spans: [{ from: at(6) }] },
    { id: "screen", title: "The page", worker: "page", status: "waiting", needs: ["routes"] },
  ],
  lead: [{ what: "agreement", from: at(0), to: at(1) }, { what: "check", task: "tables", from: at(3), to: at(4), red: true }, { what: "check", task: "tables", from: at(5), to: at(6) }],
  began: at(0),
};
const board = (more: Record<string, unknown> = {}): Board => readBoard({ ...RAW, ...more }) as Board;
const run = (of: Board, live: boolean): TeamRun => ({ turn: 1, userSeq: 1, live, board: of, report: "", startedAt: ms(0), endedAt: live ? null : ms(11) });
const text = (of: Board, name: string): string => memberLine(of, of.members.find((one) => one.name === name)!).text;

test("board: what is no board is null, and a run without one is left out", () => {
  assert.equal(readBoard({}), null);
  assert.equal(readRuns({ team: null }), null);
  const runs = readRuns({ team: { id: 4, name: "App" }, hears: true, runs: [{ turn: 1, user_seq: 3, live: true, board: RAW, started_at: at(0) }, { turn: 2 }] });
  assert.equal(runs?.runs.length, 1);
  assert.equal(runs?.runs[0]!.userSeq, 3);
  assert.equal(runs?.hears, true);
});

test("board: each worker in a few words", () => {
  const now = board();
  assert.deepEqual(workersOf(now).map((one) => one.name), ["data", "api", "page"]);
  assert.equal(text(now, "api"), "The routes");
  assert.equal(text(now, "page"), "Sleeps, needs API");
  assert.deepEqual(needsOf(now, now.tasks[1]!), [], "a joined task is no reason to wait");
  assert.equal(boardTitle(now), "1 worker at work, 1 sleeps");
  assert.equal(caughtLine(now), "it caught one mistake on the way");
  const memory = board({ tasks: [{ id: "screen", title: "The page", worker: "page", status: "waiting", memory: true }] });
  assert.equal(text(memory, "page"), "Sleeps, waits for free memory");
  const failed = board({ members: [member("lead", "working"), member("api", "failed", "routes")], tasks: [{ id: "routes", title: "The routes", worker: "api", status: "failed", why: "The server db does not answer" }] });
  assert.equal(text(failed, "api"), "Failed: The server db does not answer");
  assert.equal(boardTitle(failed), "The lead works");
  const blocked = board({ members: [member("page", "failed", "screen")], tasks: [{ id: "screen", title: "The page", worker: "page", status: "blocked" }] });
  assert.equal(text(blocked, "page"), "Did not start");
  for (const [state, title] of [["queued", "Waits for another team"], ["paused", "The team is paused"], ["over", "The team is done"]] as const) {
    assert.equal(boardTitle(board({ line: { ...RAW.line, state } })), title);
  }
});

test("board: the way through a team has who has a job, and who is open", () => {
  const now = board({ members: [...RAW.members, member("seo", "idle", "", { spent: 0 }), member("ads", "idle", "", { spent: 0 })] });
  assert.deepEqual(pathOf(now, "lead").map((one) => one.name), ["lead", "data", "api", "page"]);
  assert.deepEqual(pathOf(now, "ads").map((one) => one.name), ["lead", "data", "api", "page", "ads"]);
});

test("board: the page beside the chat is that of who works on one now", () => {
  const page = { path: "/", views: [{ name: "desktop", width: 1280, hash: "h", picture_width: 1280, picture_height: 800 }] };
  const now = (design: string, front: string, drew: boolean): Board => board({ members: [member("lead", "working"), member("design", design, "screen", { page }), member("front", front, "routes", drew ? { page } : {})] });
  assert.equal(pageNow(now("working", "waiting", false), "design"), "design");
  assert.equal(pageNow(now("done", "working", false), "design"), "design", "the next one has no picture yet");
  assert.equal(pageNow(now("done", "working", true), "design"), "front");
  assert.equal(pageNow(now("working", "working", true), "design"), "design", "both work");
  assert.equal(pageNow(now("done", "done", true), "front"), "front");
});

test("board: the lead of a paused run does not work", () => {
  const paused = board({ line: { ...RAW.line, state: "paused" } });
  assert.equal(memberState(paused, paused.members[0]!).text, "Paused");
  assert.equal(memberState(board(), board().members[0]!).text, "Watches and joins");
  const waits = { ...board().members[0]!, state: "waiting" };
  assert.deepEqual(memberState(board(), waits), { mark: "sleep", tone: "muted", text: `Waits for ${board().members[2]!.title}` });
  assert.equal(memberState(board({ tasks: [] , members: [member("lead", "waiting")] }), waits).text, "Waits for another team");
});

test("board: every state has its own word", () => {
  const states = ["working", "waiting", "paused", "failed", "stopped", "done", ""].map((state) => memberState(board({ tasks: [] }), { ...board().members[1]!, state }).text);
  assert.equal(new Set(states).size, states.length);
});

test("board: the files of a worker, and the cost with the time", () => {
  const data = board().members[1]!;
  assert.equal(filesLine(data), "2 files in db/");
  assert.equal(filesLine({ ...data, files: ["a.go"] }), "a.go");
  assert.equal(filesLine({ ...data, files: ["a.go", "db/b.sql"] }), "2 files");
  assert.equal(filesLine({ ...data, files: [], notes: true }), "Notes for the team");
  assert.equal(runFoot(run(board(), false), ms(60), true), "$1.13 of $5 with the lead, 11 minutes");
});

test("board: the newest board of the stream stands in the run that works", () => {
  const old = run(board(), true);
  const fresh = board({ check: "go test" });
  assert.equal(withLive([old], null)[0], old);
  assert.equal(withLive([old], fresh)[0]!.board, fresh);
  assert.equal(withLive([run(board(), false)], fresh).length, 2, "a run that the list does not have yet");
});

test("board: a model is called as on the card, not by its name in the settings", () => {
  const models = [{ name: "main", entry: "m", model: "/data/models/small-27b", remote: false, status: "online" as const }];
  const [named] = withModelNames([run(board(), true)], models);
  assert.equal(named!.board.members[0]!.model, "/data/models/small-27b");
  assert.equal(withModelNames([run(board(), true)], [])[0]!.board.members[0]!.model, "m", "a model that is gone keeps its name");
});

test("time line: work up to now, what waits after it, joins with their result", () => {
  const line = timeLine(run(board(), true), ms(8));
  assert.deepEqual(line.bars["data"]!.map((bar) => [bar.text, bar.kind]), [["The tables", "done"], ["The tables, again", "done"]]);
  assert.deepEqual(line.bars["api"]!.map((bar) => bar.kind), ["now"]);
  assert.deepEqual(line.bars["lead"]!.map((bar) => bar.text), ["Agreement"]);
  const waits = line.bars["page"]![0]!;
  assert.equal(waits.kind, "waits");
  assert.ok(waits.left > line.now && waits.left + waits.width <= 100);
  assert.deepEqual(line.joins.map((join) => join.label), ["The tables: the checks failed", "The tables joined, checks passed"]);
  assert.equal(line.ticks.at(-1)!.text, "now");
  assert.ok(line.links.startsWith("M"));
  assert.doesNotMatch(line.links, /NaN|Infinity/);
  const api = line.bars["api"]![0]!;
  assert.ok(Math.abs(api.left + api.width - line.now) < 0.01, "open work ends now");
});

test("time line: a run that is over fills the width, and a night in it is cut out", () => {
  const over = board({ line: { ...RAW.line, state: "over" }, tasks: [{ ...RAW.tasks[0]!, spans: [{ from: at(1), to: at(3) }, { from: at(603), to: at(605) }] }], lead: [], waits: [{ what: "", from: at(3), to: at(603) }] });
  const line = timeLine(run(over, false), ms(2000));
  const [first, second] = line.bars["data"]!;
  assert.ok(first!.width > 30, `the first part is ${first!.width} wide`);
  assert.ok(second!.left >= first!.left + first!.width - 0.01);
  assert.ok(second!.left + second!.width <= 98.01);
  assert.deepEqual(line.ticks.map((tick) => tick.text), ["start", "1 min", "2 min", "3 min", "4 min", "end"]);
});

test("time: what waits for the user does not count, in the words and on the line", () => {
  const tasks = [{ ...RAW.tasks[0]!, spans: [{ from: at(1), to: at(4) }] }, { ...RAW.tasks[1]!, status: "joined", spans: [{ from: at(1), to: at(2) }] }];
  const waits = [
    { what: "data", from: at(1.5), to: at(3) }, // until 2 the other one works
    { what: "", from: at(4), to: at(7) }, // it stood still
    { what: "lead", from: at(8), to: at(11) }, // the question at the end
  ];
  const over = board({ line: { ...RAW.line, state: "over" }, tasks, lead: [{ what: "agreement", from: at(0), to: at(1) }], waits });
  assert.match(runFoot(run(over, false), ms(60), true), /, 4 minutes$/);
  const line = timeLine(run(over, false), ms(60));
  assert.deepEqual(line.ticks.map((tick) => tick.text), ["start", "1 min", "2 min", "3 min", "end"]);
  const open = board({ tasks: [], lead: [{ what: "agreement", from: at(0), to: at(1) }], waits: [{ what: "lead", from: at(1) }] });
  assert.match(runFoot(run(open, true), ms(9), true), /, 1 minute$/, "it stands while the question is open");
});

test("time: what the lead does alone counts, however long it takes", () => {
  const alone = board({ line: { ...RAW.line, state: "over" }, tasks: [], lead: [] });
  assert.match(runFoot({ ...run(alone, false), endedAt: ms(12) }, ms(60), true), /, 12 minutes$/);
  const plans = run(board({ tasks: [], lead: [] }), true);
  assert.match(runFoot(plans, ms(9), true), /, 9 minutes$/);
  assert.match(runFoot(plans, ms(11), true), /, 11 minutes$/, "it never goes back");
  const last = board({ tasks: [{ ...RAW.tasks[0]!, spans: [{ from: at(1), to: at(5) }] }], lead: [{ what: "check", task: "tables", from: at(5), to: at(6) }] });
  assert.match(runFoot(run(last, true), ms(18), true), /, 18 minutes$/, "after the last join");
});

test("time line: a run without any work yet has no broken numbers", () => {
  const line = timeLine(run(board({ tasks: [], lead: [], began: null }), true), ms(0));
  assert.deepEqual(line.joins, []);
  assert.equal(line.links, "");
  assert.ok(line.ticks.every((tick) => Number.isFinite(tick.at)));
});
