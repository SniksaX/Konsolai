// Teams: what the page reads of them, what it says, and what stands where.
import test from "node:test";
import assert from "node:assert/strict";

import { nextSide, onSide, readSide, waitingWords } from "../src/side.ts";
import {
  anyTeamWorks, cardGap, cardHosts, cardSaves, cardsSaved, conversationState, dollars, findTeams, keepCard, minutes, newCard, newWorker, withWorker, NO_PLACE, placeRows, projectLine, questionsOf, readCard, readKeptCard, readLine, readPlace, readTeams, serverNote,
  dropTeamWords, keepTeamWords, readTeamWords, teamOf, teamsAt, waitingRows, writePlace, dayWarning } from "../src/teams.ts";
import type { TeamsState } from "../src/teams.ts";
import type { SharedProject } from "../src/shared.ts";
import type { ProjectGroup } from "../src/types.ts";

const LIMITS = { money: 5, workers: 4, tries: 3 };
const line = (state: string, more: Record<string, unknown> = {}): Record<string, unknown> => ({ state, working: 0, workers: 3, spent: 0.4, money: 5, ...more });
const card = (title: string): Record<string, unknown> => ({
  name: title.toLowerCase(), title, goal: "Do it.", lead: { model: "far", effort: "high" }, workers: [{ name: "one", title: "One", role: "r", model: "near", may: "changes" }], limits: LIMITS,
});

const ANSWER = {
  on: true,
  defaults: LIMITS,
  max_workers: 8,
  hosts: { far: "models.example", odd: 3 },
  servers: [{ name: "db", on: true, strangers: false }, { name: "mail", on: true }, { name: "" }],
  teams: [
    { id: 1, project_id: 7, to_general: true, name: "App", card: card("App"), updated_at: "u1", conversations: 2, sessions: [
      { id: "s1", title: "Search", updated_at: "2026-12-02T10:00:00Z", line: line("works", { working: 2 }) },
      { id: "s2", title: "Login", updated_at: "2026-12-01T10:00:00Z", line: line("over"), needs: "keep" },
    ] },
    { id: 2, project_id: 7, name: "Data", card: card("Data"), updated_at: "u2", conversations: 1, sessions: [{ id: "s3", title: "", updated_at: "2026-12-03T10:00:00Z", line: line("paused", { why: "the daily limit is reached" }), needs: "go_on" }] },
    { id: 3, project_id: 7, general: true, name: "The lead", card: { title: "The lead" }, updated_at: "u3", conversations: 0 },
    { id: 4, project_id: null, name: "Texts", card: card("Texts"), updated_at: "u4", conversations: 0 },
    { id: 0, name: "no team" },
  ],
};
const STATE = readTeams(ANSWER) as TeamsState;
const PROJECTS = [{ id: 9, name: "Attic" }, { id: 7, name: "Shop" }] as unknown as readonly SharedProject[];

test("teams: the list is read, and what is no team is left out", () => {
  assert.equal(readTeams(null), null);
  assert.equal(readTeams({ on: true }), null);
  assert.deepEqual(STATE.teams.map((team) => [team.id, team.projectId, team.general, team.toGeneral]), [[1, 7, false, true], [2, 7, false, false], [3, 7, true, false], [4, null, false, false]]);
  assert.deepEqual(STATE.hosts, { far: "models.example" });
  // A server that does not say what it is counts as one that strangers write in.
  assert.deepEqual(STATE.servers, [{ name: "db", on: true, strangers: false }, { name: "mail", on: true, strangers: true }]);
  assert.equal(STATE.teams[1]!.sessions[0]!.title, "New conversation");
  assert.equal(readLine({ state: "other" }), null);
  // An unknown "may" is the weakest one.
  assert.equal(readCard({ workers: [{ title: "x", may: "all" }] }).workers[0]!.may, "reads");
  assert.deepEqual(readTeams({ on: false, teams: [] })?.on, false);
});

test("teams: a project has its own teams, the general lead first", () => {
  assert.deepEqual(teamsAt(STATE.teams, 7).map((team) => team.name), ["The lead", "App", "Data"]);
  assert.deepEqual(teamsAt(STATE.teams, NO_PLACE).map((team) => team.name), ["Texts"]);
  assert.deepEqual(teamsAt(STATE.teams, 9), []);
  assert.deepEqual(placeRows(STATE.teams, PROJECTS), [
    { place: 7, name: "Shop", note: "1 team works, 2 questions for you" },
    { place: 0, name: "No project", note: "1 team, texts only" },
    { place: 9, name: "Attic", note: "No team yet" },
  ]);
  assert.equal(projectLine(teamsAt(STATE.teams, 7).filter((team) => team.general), false), "1 team");
  assert.equal(questionsOf(STATE.teams), 2);
  assert.equal(anyTeamWorks(STATE.teams), true);
  assert.equal(teamOf(STATE.teams, "s3")?.name, "Data");
  assert.equal(teamOf(STATE.teams, null), null);
});

test("teams: the search finds a conversation by its title and by its team", () => {
  const found = (wanted: string): unknown => findTeams(STATE.teams, wanted).map((team) => [team.name, team.sessions.map((session) => session.title)]);
  assert.deepEqual(found("login"), [["App", ["Login"]]]);
  assert.deepEqual(found("app"), [["App", ["Search", "Login"]]]);
  assert.deepEqual(found("heron"), []);
});

test("teams: the last project is remembered, and a deleted one is not", () => {
  const store = (value: string | null) => {
    let kept = value;
    return { getItem: () => kept, setItem: (_key: string, next: string) => void (kept = next) };
  };
  assert.equal(readPlace(STATE.teams, PROJECTS, store("9")), 9);
  assert.equal(readPlace(STATE.teams, PROJECTS, store("0")), NO_PLACE);
  assert.equal(readPlace(STATE.teams, PROJECTS, store("44")), 7, "the first one with a team");
  assert.equal(readPlace([], PROJECTS, store("x")), 9);
  assert.equal(readPlace([], [], null), NO_PLACE);
  const kept = store(null);
  writePlace(9, kept);
  assert.equal(readPlace(STATE.teams, PROJECTS, kept), 9);
  const closed = { getItem: () => { throw new Error("closed"); }, setItem: () => { throw new Error("closed"); } };
  assert.equal(readPlace(STATE.teams, PROJECTS, closed), 7);
  assert.doesNotThrow(() => writePlace(7, closed));
});

test("teams: what waits stands with its project, the newest first", () => {
  assert.deepEqual(waitingRows(STATE.teams, PROJECTS), [
    { sessionId: "s3", team: "Data", text: "Paused, can go on: New conversation. The daily limit is reached.", project: "Shop" },
    { sessionId: "s2", team: "App", text: "Asks to keep the work: Login", project: "Shop" },
  ]);
});

test("teams: a conversation says its state in words, not only with a mark", () => {
  const say = (of: Record<string, unknown> | null, general = false): readonly string[] => {
    const state = conversationState({ line: readLine(of), needs: null }, general);
    return [state.label, state.text];
  };
  assert.deepEqual(say(line("works", { working: 1 })), ["1 of 3 works", "1 of 3 works"]);
  assert.deepEqual(say(line("works", { working: 2 })), ["2 of 3 work", "2 of 3 work"]);
  assert.deepEqual(say(line("works")), ["The lead works", "The lead works"]);
  assert.deepEqual(say(line("works"), true), ["Reads the reports", "Reads the reports"]);
  assert.deepEqual(say(line("queued")), ["Waits for a free place", "Waits for a free place"]);
  assert.deepEqual(say(line("paused")), ["Stopped", ""]);
  assert.deepEqual(say(line("over")), ["Finished", ""]);
  assert.deepEqual(say(null), ["No work yet", ""]);
});

test("teams: money and time in words", () => {
  assert.deepEqual([0, 0.001, 1.126, 5, 12.5].map(dollars), ["$0", "<$0.01", "$1.13", "$5", "$12.50"]);
  assert.deepEqual([1000, 42_000, 60_000, 660_000, 3_600_000, 5_400_000].map(minutes), ["1 second", "42 seconds", "1 minute", "11 minutes", "1 h", "1 h 30 min"]);
});

test("cards: a new one, a new worker, and what is still missing", () => {
  const empty = newCard(false, "near", "high", LIMITS, "Build it");
  assert.equal(cardGap(empty, false), "The team needs a name.");
  assert.equal(empty.goal, "Build it");
  const named = { ...empty, title: "App" };
  assert.equal(cardGap(named, false), "");
  assert.equal(cardGap({ ...named, goal: " " }, false), "The team needs a goal.");
  assert.equal(cardGap({ ...named, workers: [] }, false), "The team needs a worker.");
  assert.equal(cardGap({ ...named, workers: [{ ...named.workers[0]!, title: "" }] }, false), "Every worker needs a name.");
  assert.equal(cardGap({ ...named, workers: [named.workers[0]!, { ...named.workers[0]!, title: " Worker 1" }] }, false), "Two workers have the name Worker 1.");
  const writes = { ...named, workers: [{ ...named.workers[0]!, may: "changes" as const }] };
  assert.equal(cardGap(writes, false, true), "These workers write files. Choose a project first.");
  assert.equal(cardGap(writes, false), "");
  assert.equal(newWorker([{ ...named.workers[0]!, title: "Worker 2" }], "m", "").title, "Worker 3");
  assert.equal(newWorker([], "m", "").may, "reads", "a new worker can do the least");
  const lead = newCard(true, "near", "", LIMITS);
  assert.equal(cardGap(lead, true), "");
  assert.deepEqual(lead.workers, []);
});

test("cards: a new worker raises the number of workers, up to the most that a team can have", () => {
  let card = newCard(false, "near", "high", { money: 5, workers: 2, tries: 3 });
  for (let n = 0; n < 9; n += 1) {
    card = withWorker(card, 8, "near");
  }
  assert.equal(card.workers.length, 8);
  assert.equal(card.limits.workers, 8);
  assert.equal(withWorker(newCard(false, "near", "high", { money: 5, workers: 4, tries: 3 }), 8, "near").limits.workers, 4, "room is left");
});

test("cards: which worker can have which server", () => {
  const mail = { name: "mail", on: true, strangers: true };
  const db = { name: "db", on: true, strangers: false };
  assert.deepEqual((["reads", "changes", "web"] as const).map((may) => serverNote(mail, may).blocked), [true, true, false]);
  assert.deepEqual((["reads", "changes", "web"] as const).map((may) => serverNote(db, may).blocked), [false, false, true]);
  assert.equal(serverNote({ ...db, on: false }, "reads").blocked, true);
  assert.match(serverNote(mail, "reads").note, /only a worker that never sees your project/);
});

test("cards: the providers that the work goes to", () => {
  assert.deepEqual(cardHosts(STATE.teams[0]!.card, STATE.hosts), ["models.example"]);
  assert.deepEqual(cardHosts({ ...STATE.teams[0]!.card, lead: { title: "", role: "", model: "near", effort: "" } }, STATE.hosts), []);
});

test("the switch goes round through three sides, and teams are in no list of the others", () => {
  const sides = ["chat", "code", "team"] as const;
  assert.equal(nextSide("team", sides, false), "chat");
  assert.equal(nextSide("chat", sides, true), "team");
  assert.equal(nextSide("code", ["chat", "code"], false), "chat");
  assert.equal(readSide({ getItem: () => "team" }), "team");
  assert.deepEqual(onSide([{ id: "/w", name: "w", workspace: "/w", sessions: [] }] as unknown as readonly ProjectGroup[], "team"), []);
  assert.equal(waitingWords("team", 1), "1 question for you");
});

test("a turn waits for the card that is on its way", async () => {
  const order: string[] = [];
  let arrives = (): void => undefined;
  cardSaves(new Promise<void>((resolve) => { arrives = resolve; }).then(() => { order.push("card"); }));
  cardSaves(Promise.reject(new Error("the second one was refused")));
  const turn = cardsSaved().then(() => { order.push("turn"); });
  await Promise.resolve();
  assert.deepEqual(order, []);
  arrives();
  await turn;
  assert.deepEqual(order, ["card", "turn"]);
});

test("a card that is not saved comes back in this tab, and goes when it is saved", () => {
  const stored = new Map<string, string>();
  const storage = {
    getItem: (name: string): string | null => stored.get(name) ?? null,
    setItem: (name: string, text: string): void => void stored.set(name, text),
    removeItem: (name: string): void => void stored.delete(name),
  };
  const card = newCard(false, "near", "medium", { money: 5, workers: 4, tries: 3 }, "Build the shop.");
  assert.equal(readKeptCard(storage), null);
  keepCard(storage, { place: 7, general: false, card });
  assert.deepEqual(readKeptCard(storage), { place: 7, general: false, card });
  keepCard(storage, { place: 7, general: false, card, job: "Build the shop with a page." });
  assert.equal(readKeptCard(storage)?.job, "Build the shop with a page.");
  keepCard(storage, null);
  assert.equal(readKeptCard(storage), null);
  stored.set("konsolai.web.team.card", "{");
  assert.equal(readKeptCard(storage), null);
  assert.equal(readKeptCard(null), null);
});

test("team: the typed words stay until the team is saved, and the box keeps its text", () => {
  const kept = new Map<string, string>();
  const storage = { getItem: (key: string) => kept.get(key) ?? null, setItem: (key: string, value: string) => void kept.set(key, value), removeItem: (key: string) => void kept.delete(key) };
  keepTeamWords(storage, 3, "Find a gap in the market. ");
  keepTeamWords(storage, 4, "Another team.");
  dropTeamWords(storage, [0, 3, 4], "Find a gap in the market.");
  assert.equal(readTeamWords(storage, 3), "");
  assert.equal(readTeamWords(storage, 4), "Another team.");
  assert.equal(readCard({ words: "As I wrote it." }).words, "As I wrote it.");
  assert.equal(newCard(false, "m", "medium", { money: 5, workers: 4, tries: 3 }, "My goal").words, "My goal");
});

test("the page says before a run that the daily limit of a model is nearly used up", () => {
  const card = { ...newCard(false, "deepseek", "", { money: 5, workers: 4, tries: 3 }) };
  const days = (spent: number): ReturnType<typeof readTeams> => readTeams({ on: true, teams: [], day_limits: { deepseek: { limit: 0.3, spent }, other: { limit: 1, spent: 1 }, bad: 3 } });
  assert.equal(dayWarning(card, days(0.1)!.days), "");
  assert.equal(dayWarning(card, days(0.29)!.days), "The daily limit of deepseek is nearly used up: $0.29 of $0.30 today. The team will stop when it is reached.");
  assert.equal(dayWarning(null, days(0.29)!.days), "");
  assert.deepEqual(readTeams({ on: true, teams: [] })!.days, {});
});
