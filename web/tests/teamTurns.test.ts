// The conversation of a team: one run is one turn, with what was said in it.
import test from "node:test";
import assert from "node:assert/strict";

import type { TurnView } from "../src/conversation.ts";
import { stepsOf, teamTurns, thinksOf } from "../src/teamTurns.ts";
import type { TeamRun } from "../src/teamBoard.ts";

const turn = (userSeq: number | null, userText: string, more: Partial<TurnView> = {}): TurnView =>
  ({ key: `t${userSeq}`, userSeq, userText, live: false, running: false, work: { rows: [], reasoning: "" }, answerHtml: null, answerText: "", failureReason: null, files: [], notes: [], ...more }) as unknown as TurnView;
const run = (userSeq: number | null, live = false): TeamRun => ({ turn: 1, userSeq, live, board: { line: { state: "over", why: "" } }, report: "", startedAt: null, endedAt: null }) as unknown as TeamRun;
const user = (seq: number, content: string) => ({ seq, role: "user", content }) as const;
const lead = (seq: number, content: string, name = "x") => ({ seq, role: "assistant", content, tool_calls: [{ id: "c", function: { name, arguments: "{}" } }] }) as never;

test("a message to the lead is a part of the run, not a turn of its own", () => {
  const messages = [user(1, "Build it"), lead(2, "I split it."), user(4, "Use blue"), lead(5, "Blue it is."), lead(6, "To myself."), { seq: 7, role: "assistant", content: "The report" } as never];
  const [one, ...more] = teamTurns([turn(1, "Build it"), turn(4, "Use blue", { answerHtml: "<p>The report</p>" })], [run(1)], [], messages);
  assert.equal(more.length, 0);
  assert.equal(one!.turn.userText, "Build it");
  assert.equal(one!.turn.answerHtml, "<p>The report</p>");
  assert.equal(one!.first, "I split it.");
  assert.deepEqual(one!.then, [{ by: "you", text: "Use blue" }, { by: "lead", text: "Blue it is." }, { by: "lead", text: "To myself." }]);
  assert.equal(one!.run?.userSeq, 1);
});

test("a turn with an end stays one, and so does one with its own run", () => {
  const turns = [turn(1, "a", { answerHtml: "<p>x</p>" }), turn(3, "b", { failureReason: "stopped" }), turn(5, "continue")];
  assert.equal(teamTurns(turns, [run(1), run(3), run(5)], [], []).length, 3);
  assert.equal(teamTurns([turn(1, "a"), turn(3, "continue")], [run(1), run(3)], [], []).length, 2);
});

test("a message after a paused run begins the next one, also before the list has it", () => {
  const at = (second: number): string => new Date(Date.UTC(2026, 11, 1, 10, 0, second)).toISOString();
  const over = { ...run(1), endedAt: Date.parse(at(10)) };
  const next = run(null, true);
  const parts = teamTurns([turn(1, "a", { sentAt: at(0) }), turn(3, "continue", { live: true, running: true, sentAt: at(20) })], [over, next], [], []);
  assert.deepEqual(parts.map((part) => part.run), [over, next]);
  assert.equal(teamTurns([turn(1, "a", { sentAt: at(0) }), turn(3, "Use blue", { sentAt: at(5) })], [over], [], []).length, 1, "sent while it worked");
});

test("while it works, a message that was just sent stands there once", () => {
  const live = turn(1, "a", { live: true, running: true });
  const said = (messages: readonly never[]): readonly unknown[] => teamTurns([live], [run(1, true)], ["Use blue"], messages)[0]!.then;
  assert.deepEqual(said([]), [{ by: "you", text: "Use blue" }]);
  assert.deepEqual(said([user(1, "a") as never, user(2, "Use blue") as never]), [{ by: "you", text: "Use blue" }]);
});

test("the live turn finds its run before the history knows the message", () => {
  const [one] = teamTurns([turn(null, "a", { live: true, running: true })], [run(1), run(null, true)], [], []);
  assert.equal(one!.run?.live, true);
});

test("just after its end the last turn keeps its run, and an older turn does not take it", () => {
  const ended = turn(3, "b", { answerHtml: "<p>x</p>" });
  const parts = teamTurns([turn(1, "a", { answerHtml: "<p>x</p>" }), ended], [run(1), run(null, true)], [], []);
  assert.equal(parts[1]!.run?.live, true);
  assert.equal(parts[0]!.run?.userSeq, 1);
  assert.equal(teamTurns([ended], [run(1)], [], [])[0]!.run, null);
});

test("the report does not stand there twice", () => {
  const messages = [user(1, "a"), lead(2, "I split it."), user(3, "And b"), lead(4, "It is ready.")];
  const [one] = teamTurns([turn(1, "a", { live: true, answerText: "It is ready." })], [run(1)], [], messages);
  assert.deepEqual(one!.then, [{ by: "you", text: "And b" }]);
});

test("the report stands only after the card, also its beginning and one that was changed", () => {
  const report = "**Done.** The page has a field for the bill.\n\n- The tip is 15 percent.";
  const messages = [user(1, "a"), lead(2, "I split it.\n\n- One\n- Two"), lead(3, "An older report.", "finish"), lead(4, "Done. The page has a fie"), lead(5, report, "finish"), { seq: 6, role: "assistant", content: report } as never];
  const row = { narration: true, target: "Done. The page has a fie" };
  const at = (more: Partial<TurnView>, ended = ""): readonly unknown[] => teamTurns([turn(1, "a", more)], [{ ...run(1), report: ended }], [], messages);
  for (const [one] of [at({ answerText: report }), at({ answerHtml: "<p>Done</p>" }, report)] as unknown as readonly { readonly first: string; readonly then: readonly unknown[] }[][]) {
    assert.equal(one!.first, "I split it.\n\n- One\n- Two", "whole");
    assert.deepEqual(one!.then, []);
  }
  const [live] = teamTurns([turn(1, "a", { live: true, running: true, work: { rows: [row], reasoning: "" } as never })], [run(1, true)], [], messages.slice(0, 2));
  assert.deepEqual(live!.then, [], "the cut words of the stream do not stand there");
});

test("a pause is no failure: the card of the run says why", () => {
  const paused = { ...run(1), board: { line: { state: "paused", why: "the daily limit of m would be passed" } } } as unknown as TeamRun;
  const failed = turn(1, "a", { failureReason: "the team is paused" });
  assert.equal(teamTurns([failed], [paused], [], [])[0]!.turn.failureReason, null);
  assert.equal(teamTurns([failed], [run(1)], [], [])[0]!.turn.failureReason, "the team is paused");
});

test("the steps of the lead stay with their run, without the tools that the board shows", () => {
  const step = (id: string, verb: string, target: string) => ({ id, verb, target });
  const did = (...rows: readonly any[]): Partial<TurnView> => ({ work: { rows, reasoning: `thought ${rows[0].id}` } as never });
  const runs = [run(1), run(5)];
  const parts = teamTurns([turn(1, "a", did(step("1", "Read", "x.md"), step("2", "Used", "team_give"))), turn(3, "more", did(step("3", "Wrote", "y.js"))), turn(5, "b", { ...did(step("4", "Ran", "npm test")), answerHtml: "<p>x</p>" })], runs, [], []);
  assert.deepEqual(stepsOf(parts, runs[0]!).map((row) => row.id), ["1", "3"]);
  assert.deepEqual(stepsOf(parts, runs[1]!).map((row) => row.id), ["4"]);
  assert.deepEqual(stepsOf(parts, run(9)), []);
  assert.deepEqual([runs[0]!, runs[1]!, run(9)].map((one) => thinksOf(parts, one)), ["thought 1\n\nthought 3", "thought 4", ""]);
});
