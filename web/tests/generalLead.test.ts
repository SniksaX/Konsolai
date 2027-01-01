import test from "node:test";
import assert from "node:assert/strict";

import { alsoAtWork, followed, leadCost, leadTitle, newsOf, newsText, readAsks, sentFrom, underLead } from "../src/generalLead.ts";
import { workOf } from "../src/news.ts";
import { readTeams, waitingRows } from "../src/teams.ts";
import type { Team } from "../src/teams.ts";
import type { TeamRun } from "../src/teamBoard.ts";

const LIMITS = { money: 5, workers: 4, tries: 3 };
const line = (state: string, spent = 0.5): unknown => ({ state, working: 1, workers: 2, spent });
const team = (id: number, name: string, sessions: readonly unknown[], more: Readonly<Record<string, unknown>> = {}): unknown => ({ id, project_id: 7, name, updated_at: "a", conversations: 1, to_general: true, sessions, card: { title: name, goal: "g", lead: { model: "m", effort: "high" }, workers: [], limits: LIMITS }, ...more });
const session = (id: string, more: Readonly<Record<string, unknown>> = {}): unknown => ({ id, title: `Talk ${id}`, updated_at: "2027-01-01T00:00:00Z", line: line("over"), ...more });
const teams: readonly Team[] = readTeams({ on: true, defaults: LIMITS, max_workers: 8, hosts: {}, servers: [], teams: [
  team(1, "App", [session("a1"), session("a2", { needs: "yes", line: line("works") })]),
  team(2, "Texts", [session("t1", { line: line("works", 0.25) })]),
  team(3, "Alone", [session("x1")], { to_general: false }),
  team(4, "General lead", [session("g1", { needs: "yes", asks_for: ["a2"] })], { general: true }),
] })!.teams;

test("the message of Konsolai is told apart from one of the user", () => {
  assert.deepEqual(newsOf('> <team_news>"App", "Te\\"xts" ended a run.</team_news>'), ["App", 'Te"xts']);
  assert.equal(newsOf("App ended a run."), null);
  assert.equal(newsOf('> <team_news>"App" ended a run.</team_news>\nWhat now?'), null);
  assert.deepEqual([newsText(["App"]), newsText(["App", "Texts"]), newsText([])], ["App is over", "App and Texts are over", "A team is over"]);
});

test("the teams below it stand with those that need the user first", () => {
  const rows = underLead(teams);
  assert.deepEqual(rows.map((row) => [row.team.name, row.session?.id]), [["App", "a2"], ["Texts", "t1"]]);
  assert.deepEqual([leadTitle(rows), leadTitle([]), leadCost(rows)], ["1 team needs you, 1 works", "No team works now", "2 teams, $0.75 in their last runs"]);
});

test("a conversation begun from there says how it stands, and a deleted one is gone", () => {
  const rows = followed([{ team: "App", teamId: 1, sessionId: "a2" }, { team: "Old", teamId: 9, sessionId: "gone" }], teams);
  assert.deepEqual(rows.map((row) => [row.team, row.text, row.tone]), [["App", "Waits for your yes", "warn"]]);
});

test("a question that the general lead shows is told once", () => {
  assert.deepEqual(waitingRows(teams, [{ id: 7, name: "Shop" }] as never).map((row) => row.sessionId), ["g1"]);
  const states = new Map(workOf([], teams).map((one) => [one.id, one.state]));
  assert.deepEqual([states.get("a2"), states.get("g1")], ["works", "asks"]);
});

test("an open question of a team is read like its own", () => {
  const question = { question_id: "q1", kind: "clarify", title: "Which color?", detail: "", choices: [], options: ["Red", "Blue"] };
  const asks = readAsks({ asks: [{ team: "App", session_id: "a2", turn_id: "t9", question, board: null }, { team: "Broken", turn_id: "", question }, 4] });
  assert.deepEqual(asks.map((ask) => [ask.team, ask.sessionId, ask.turnId, ask.question.title]), [["App", "a2", "t9", "Which color?"]]);
});

test("a team that the user wrote to twice stands once, below the newest answer", () => {
  const sent = (...ids: readonly string[]): unknown => ({ board: { sent: ids.map((id) => ({ team: id, teamId: 1, sessionId: id })) } });
  const runs = [sent("a", "b"), sent("a"), sent()] as never as readonly TeamRun[];
  assert.deepEqual(runs.map((run) => sentFrom(run.board, runs).map((one) => one.sessionId)), [["b"], ["a"], []]);
});

test("a team that works stands there too when the user began it elsewhere", () => {
  const ids = (place: number | null, known: readonly string[]): readonly string[] => alsoAtWork(teams, place, known.map((id) => ({ team: "", teamId: 0, sessionId: id }))).map((one) => one.sessionId);
  assert.deepEqual([ids(7, []), ids(7, ["a2"]), ids(null, [])], [["a2", "t1"], ["t1"], []]);
});
