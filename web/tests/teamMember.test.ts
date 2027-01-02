// The conversation with one worker: its tasks, the words of the user, its answers.
import test from "node:test";
import assert from "node:assert/strict";

import type { LiveAgent } from "../src/agents.ts";
import { storedAgentAnswerView } from "../src/conversation.ts";
import { readBoard } from "../src/teamBoard.ts";
import type { BoardMember, TeamRun } from "../src/teamBoard.ts";
import { memberParts, saidText, toMember, wordsFor } from "../src/teamMember.ts";
import type { MemberPart } from "../src/teamMember.ts";
import type { Message } from "../src/types.ts";

const START = Date.UTC(2026, 11, 1, 10, 0);
const at = (minute: number): string => new Date(START + minute * 60_000).toISOString();
const user = (content: string) => ({ role: "user", content });
const call = (name: string, args: unknown, id = "c1") => ({ role: "assistant", content: "", tool_calls: [{ id, type: "function", function: { name, arguments: JSON.stringify(args) } }] });
const result = (content: string, id = "c1") => ({ role: "tool", content, tool_call_id: id });
const board = (state: string, tasks: readonly (readonly [string, number])[]) =>
  readBoard({ line: { state: "over" }, members: [{ name: "page", title: "Page", state }], began: at(0), tasks: tasks.map(([id, minute]) => ({ id, worker: "page", status: "joined", spans: [{ from: at(minute), to: at(minute + 1) }] })) })!;
const run = (turn: number, minute: number, tasks: readonly (readonly [string, number])[], more: Partial<TeamRun> = {}): TeamRun =>
  ({ turn, userSeq: turn * 10, live: false, board: { ...board("done", tasks), began: START + minute * 60_000 }, report: "", startedAt: START + minute * 60_000, endedAt: START + (minute + 5) * 60_000, ...more });
const message = (seq: number, content: string, minute: number): Message => ({ seq, role: "user", content, created_at: at(minute) }) as unknown as Message;
const page = (state = "done"): BoardMember => board(state, []).members[0]!;
const short = (parts: readonly MemberPart[]): readonly string[] => parts.map((part) => (part.by === "member" ? `page: ${part.answer}${part.running ? "..." : ""}` : `${part.by}: ${part.text}`));
const FIRST = [user("Your task one: Make the page.\n\nThe agreement of the team, version 1:\n## API"), call("write_file", { path: "a.html" }), result("ok"), user("The user wrote to you: Make it blue."), call("finish", { summary: "It is **blue**." }, "c2"), result("It is **blue**.", "c2")];

test("a message to a worker is found by its name", () => {
  assert.deepEqual(wordsFor("Page", toMember("Page", "Do it")), { text: "Do it", reads: false });
  assert.deepEqual(wordsFor("Page", "To Page, who reads it now: Do it"), { text: "Do it", reads: true });
  assert.equal(wordsFor("Page", "To Pager: Do it"), null);
  assert.equal(saidText("To Page, who reads it now: Do it: now"), "To Page: Do it: now");
  assert.equal(saidText("Ask Ada, who reads it now: today"), "Ask Ada, who reads it now: today");
  assert.equal(saidText("Do it"), "Do it");
});

test("words about an element of its page stand without what Konsolai added", () => {
  const block = `\n\n<picked_element note="data">\n{"element":"button","text":"Save it"}\n</picked_element>`;
  const transcript = [user("Your task one: Make the page."), user(`The user wrote to you: Make it blue.${block}`), call("finish", { summary: "Done." }), result("Done.")];
  const parts = memberParts({ member: page(), talks: [{ turn: 1, started_at: at(0), transcript }], runs: [run(1, 0, [["one", 1]])], messages: [message(12, "To Page, who reads it now: Make it blue.", 2)], said: ["To Page, who reads it now: Make it blue."] });
  assert.deepEqual(short(parts), ["lead: Make the page.", "you: Make it blue.", "page: Done."]);
});

test("the task, the words of the user and the answers stand in their order", () => {
  const parts = memberParts({ member: page(), talks: [{ turn: 1, started_at: at(0), transcript: FIRST }], runs: [run(1, 0, [["one", 1]])], messages: [message(10, "Build it", 0), message(12, "To Page, who reads it now: Make it blue.", 2)], said: [] });
  assert.deepEqual(short(parts), ["lead: Make the page.", "page: ", "you: Make it blue.", "page: It is **blue**."]);
  assert.match((parts[0] as { more: string }).more, /The agreement of the team/);
  assert.equal((parts[1] as { steps: unknown }).steps === null, false);
  assert.equal((parts[3] as { steps: unknown }).steps, null, "an answer alone has no steps");
});

test("a message after the run stands before the new task, and the report of the lead ends it", () => {
  const talks = [{ turn: 1, started_at: at(0), transcript: FIRST }, { turn: 2, started_at: at(10), transcript: [user("Your task two: Make it green."), call("finish", { summary: "Green now." })] }];
  const runs = [run(1, 0, [["one", 1]], { report: "Built." }), run(2, 10, [["two", 11]], { report: "It is green." })];
  const parts = memberParts({ member: page(), talks, runs, messages: [message(10, "Build it", 0), message(20, "To Page: Make it green.", 10), message(24, "To Logic: Nothing.", 12)], said: [] });
  assert.deepEqual(short(parts).slice(4), ["you: Make it green.", "lead: Make it green.", "page: Green now.", "report: It is green."]);
});

test("while it works: the steps go on, and a message that was just sent stands there once", () => {
  const live = run(1, 0, [["one", 1]], { live: true, endedAt: null });
  const parts = (transcript: readonly unknown[], messages: readonly Message[] = []) =>
    short(memberParts({ member: page("working"), talks: [{ turn: 1, started_at: at(0), transcript }], runs: [live], messages, said: ["To Page, who reads it now: Make it blue."] }));
  assert.deepEqual(parts(FIRST.slice(0, 3)), ["lead: Make the page.", "page: ...", "you: Make it blue."]);
  assert.deepEqual(parts(FIRST.slice(0, 4)), ["lead: Make the page.", "page: ", "you: Make it blue.", "page: ..."]);
  assert.deepEqual(parts(FIRST.slice(0, 3), [message(12, "To Page, who reads it now: Make it blue.", 2)]), ["lead: Make the page.", "page: ...", "you: Make it blue."]);
});

test("a worker that has only its task works already, also before the run has its number", () => {
  const live = run(0, 0, [["one", 1]], { live: true, endedAt: null });
  assert.deepEqual(short(memberParts({ member: page("working"), talks: [{ turn: 1, started_at: at(0), transcript: FIRST.slice(0, 1) }], runs: [live], messages: [], said: [] })), ["lead: Make the page.", "page: ..."]);
});

test("a step with a whole file in it says the file, not the tool", () => {
  const cut = { role: "assistant", content: "", tool_calls: [{ id: "c9", type: "function", function: { name: "write_file", arguments: '{"path":"tip.js","content":"const a' } }] };
  const parts = memberParts({ member: page(), talks: [{ turn: 1, started_at: at(0), steps: [{ call_id: "c9", tool: "write_file", target: "tip.js", path: "tip.js", ok: true }], transcript: [FIRST[0], cut, result("ok", "c9")] }], runs: [run(1, 0, [["one", 1]])], messages: [], said: [] });
  const steps = (parts[1] as { steps: LiveAgent }).steps;
  assert.deepEqual(storedAgentAnswerView(steps, START).rows.map((row) => [row.verb, row.target]), [["Created", "tip.js"]]);
});

test("a second round of a task says why, and not the task again; strange rows change nothing", () => {
  const again = [...FIRST.slice(0, 3), user("Your last round ended early: x\nGo on.\n\nYour task one: Make the page.\n"), { role: "assistant", content: "I cannot." }];
  const parts = memberParts({ member: page(), talks: [null, { turn: 1, transcript: again }], runs: [run(1, 0, [["one", 1]])], messages: [], said: [] });
  assert.deepEqual(short(parts), ["lead: Make the page.", "page: ", "lead: ", "page: I cannot."]);
  assert.match((parts[2] as { more: string }).more, /ended early/);
});
