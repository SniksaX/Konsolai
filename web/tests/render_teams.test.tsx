// SSR of the teams: the switch, the sidebar, the run in its conversation, the board, the choices of a general lead and the cards.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { QuestionCard } from "../src/components/QuestionCards";
import { Sidebar } from "../src/components/Sidebar";
import { SideSwitch } from "../src/components/SideSwitch";
import { TeamCardPage } from "../src/components/TeamCard";
import { TeamNew } from "../src/components/TeamNew";
import { GeneralChoices, TeamPlanCard, TeamRunCard, TeamTalk, WaitingList } from "../src/components/TeamRun";
import { MemberPartView, TeamMember } from "../src/components/TeamMember";
import { TeamWork } from "../src/components/TeamWork";
import { readQuestion } from "../src/live";
import { readBoard, whoAsks } from "../src/teamBoard";
import { workOf } from "../src/news";
import { conversationState, mayStart, newCard, questionsOf, readTeams, waitingRows } from "../src/teams";

const nothing = (): void => undefined;
const draw = (kind: unknown, props: Record<string, unknown>): string => renderToString(React.createElement(kind as never, props as never)).replace(/<!--.*?-->/g, "");
const words = (html: string): string => html.replace(/<[^>]+>/g, "|").replace(/\|+/g, "|").replaceAll("&#x27;", "'");

const START = Date.UTC(2026, 11, 1, 10, 0);
const at = (minute: number): string => new Date(START + minute * 60_000).toISOString();
const member = (name: string, title: string, state: string, task = "", files: readonly string[] = []): unknown => ({ name, title, model: "m", effort: "high", spent: 0.31, state, task, files, added: files.length, removed: 0 });
const RAW = {
  line: { state: "works", working: 1, workers: 2, spent: 1.13, money: 5 },
  members: [member("lead", "Lead", "working"), member("api", "API", "working", "routes", ["server/a.go"]), member("page", "Page", "waiting", "screen")],
  tasks: [
    { id: "routes", title: "The routes", worker: "api", status: "working", spans: [{ from: at(1) }] },
    { id: "screen", title: "The product page", worker: "page", status: "waiting", needs: ["routes"] },
  ],
  lead: [{ what: "agreement", from: at(0), to: at(1) }],
  began: at(0),
};
const run = (line: Record<string, unknown> = {}, live = true): unknown => ({ turn: 1, userSeq: 1, live, board: readBoard({ ...RAW, line: { ...RAW.line, ...line } }), report: "", startedAt: START, endedAt: null });

const LIMITS = { money: 5, workers: 4, tries: 3 };
const CARD = { title: "App", goal: "Build the shop.", lead: { model: "near", effort: "high" }, workers: [{ name: "api", title: "API", role: "Writes the server.", model: "near", effort: "high", may: "changes", mcp: ["db"] }], limits: LIMITS };
const STATE = readTeams({
  on: true, defaults: LIMITS, max_workers: 8, hosts: { far: "models.example" }, servers: [{ name: "db", on: true, strangers: false }, { name: "mail", on: true, strangers: true }],
  teams: [
    { id: 1, project_id: 7, name: "App", card: CARD, updated_at: "u", conversations: 1, sessions: [{ id: "s1", title: "Search", updated_at: at(0), line: RAW.line, needs: "keep" }] },
    { id: 2, project_id: null, name: "Texts", card: { ...CARD, title: "Texts" }, updated_at: "u", conversations: 0 },
  ],
})!;
const SHOP = { id: 7, name: "Shop", named: true, folder: "/work/shop", rules: "", notes: [], hosts: [], sessions: 0, files: 0 };

test("switch: three sides, the name of a hidden one and what waits are read out", () => {
  const html = draw(SideSwitch, { side: "code", waiting: { chat: 0, code: 0, team: 2 }, teams: true, onSide: nothing });
  assert.equal((html.match(/role="radio"/g) ?? []).length, 3);
  assert.match(html, /aria-label="Teams \(beta\), 2 questions for you"/);
  assert.equal((html.match(/side-switch__wait/g) ?? []).length, 1);
  const off = draw(SideSwitch, { side: "code", waiting: { chat: 0, code: 0, team: 2 }, onSide: nothing });
  assert.doesNotMatch(off, /Teams/);
  assert.equal((off.match(/role="radio"/g) ?? []).length, 2);
});

const sidebar = (place: number, props: Record<string, unknown> = {}): string =>
  draw(Sidebar, {
    projects: [{ id: "/work/shop", name: "shop", workspace: "/work/shop", sessions: [{ id: "c1", title: "A coding session", status: "finished", kind: "code", updated_at: null }] }],
    shared: [SHOP], openProject: null, onOpenProject: nothing, onMoveSession: nothing, onRenameSession: nothing, onDeleteSession: nothing,
    side: "team", onSide: nothing, selectedId: null, search: "", onSearch: nothing, onSelect: nothing, onNewSession: nothing, onClose: nothing, onOpenHome: nothing, onOpenUsage: nothing, onOpenSettings: nothing, page: null,
    team: { teams: STATE.teams, projects: [SHOP], place, onPlace: nothing, openCard: null, onOpenCard: nothing, onNewTeam: nothing },
    ...props,
  });

test("sidebar: only the teams of the chosen project, with the state in words", () => {
  const shop = words(sidebar(7));
  assert.match(shop, /\|Shop\|/);
  assert.match(shop, /\|App\|/);
  assert.match(shop, /\|Search\|/);
  assert.match(shop, /Asks to keep the work/);
  assert.doesNotMatch(shop, /Texts|A coding session/);
  const none = words(sidebar(0));
  assert.match(none, /\|No project\|/);
  assert.match(none, /\|Texts\|/);
  assert.doesNotMatch(none, /\|App\|/);
});

const runCard = (props: Record<string, unknown> = {}): string => draw(TeamRunCard, { run: run(), now: START + 660_000, live: true, stopping: false, onStop: nothing, onWatch: nothing, ...props });

test("run: who does what, the cost and the time", () => {
  const text = words(runCard());
  assert.match(text, /\|API\|The routes\|\$0\.31\|/);
  assert.match(text, /\|Page\|Sleeps, needs API\|/);
  assert.match(text, /\|\$1\.13 of \$5 with the lead, 11 minutes\|Stop all\|Watch the work\|/);
  const html = runCard();
  assert.match(html, /aria-label="Works"/);
});

test("run: the lead is always the first line, and its sign moves while it works", () => {
  const first = (html: string): string => /<li class="team-run__member">.*?<\/li>/.exec(html)?.[0] ?? "";
  assert.match(first(runCard()), /glyph--work[^>]*aria-label="Watches and joins"[\s\S]*>Lead</);
  const begins = { ...(run() as object), board: readBoard({ ...RAW, tasks: [], members: [member("lead", "Lead", "working"), member("api", "API", "idle")] }) };
  assert.match(first(runCard({ run: begins })), /glyph--work[^>]*aria-label="Makes the plan"/);
  assert.match(first(runCard({ run: run({ state: "over" }, false), live: false })), />Lead</);
});

test("run: only members that had something to do, and no card when only the lead worked", () => {
  const idle = [member("lead", "Lead", "working"), member("api", "API", "done", "routes"), member("page", "Page", "idle")];
  const board = (tasks: readonly unknown[], line: Record<string, unknown> = {}) => ({ ...(run({}, false) as object), board: readBoard({ ...RAW, members: idle, tasks, line: { ...RAW.line, state: "over", ...line } }) });
  assert.doesNotMatch(words(runCard({ run: board(RAW.tasks.slice(0, 1)), live: false })), /\|Page\|/);
  const alone = runCard({ run: board([]), live: false });
  assert.doesNotMatch(words(alone), /Lead|API|No job yet|Show the work/);
  assert.match(alone, /team-run--alone/);
  assert.match(words(alone), /\|\$1\.13 of \$5 with the lead, 1 minute\|/);
  assert.match(words(runCard({ run: board([], { state: "paused", why: "the money is used up" }), live: false, onGoOn: nothing })), /The money is used up\.\|[\s\S]*Go on/);
});

test("question: it belongs to the worker that it names, else to the lead", () => {
  const board = readBoard(RAW)!;
  assert.equal(whoAsks(board, null), "");
  assert.equal(whoAsks(board, "API wants to use mail.send"), "api");
  assert.equal(whoAsks(board, "API asks: Search the web with Exa?"), "api");
  assert.equal(whoAsks(board, "API wants to open a page of example.org. The address can hold what it knows."), "api");
  assert.equal(whoAsks(board, "The team App wants to use models.example. The files go there."), "lead");
  assert.equal(whoAsks(board, "Keep the work of the team?"), "lead");
});

test("run: a worker that asks, a pause with its reason, and the end", () => {
  assert.match(words(runCard({ asks: "api" })), /\|API\|Waits for your yes\|/);
  assert.match(words(runCard({ asks: "lead" })), /\|Lead\|Waits for your yes\|/);
  const paused = words(runCard({ run: run({ state: "paused", why: "the daily limit of m is reached" }, false), live: false, onGoOn: nothing }));
  assert.match(paused, /\|The daily limit of m is reached\.\|/);
  assert.match(paused, /\|Show the work\|Go on\|/);
  assert.doesNotMatch(paused, /Stop all/);
  // It goes on and asks for the new provider: the old reason is over.
  assert.doesNotMatch(words(runCard({ asks: "lead", run: run({ state: "paused", why: "the daily limit of m is reached" }) })), /daily limit/);
  assert.match(words(runCard({ run: run({ state: "queued" }) })), /It starts by itself when another one ends/);
  assert.doesNotMatch(words(runCard({ run: run({ state: "over" }, false), live: false })), /Stop all|Go on/);
});

test("run: a model that cannot be reached is a plain sentence with two buttons", () => {
  const line = { state: "paused", why: "The model far cannot be reached. If it needs a VPN, check that. Or choose another model.", trouble: true, details: "llm: chat: dial tcp 192.0.2.1:80" };
  const props = { live: false, onGoOn: nothing, onEdit: nothing };
  const html = runCard({ run: run(line, false), ...props });
  assert.match(words(html), /\|The model far cannot be reached\. If it needs a VPN, check that\. Or choose another model\.\|Details\|llm: chat: dial tcp 192\.0\.2\.1:80\|/);
  assert.match(words(html), /\|Edit team\|Go on\|/);
  assert.match(html, /<details class="team-run__details"><summary>/, "the address is closed at first");
  assert.doesNotMatch(words(runCard({ run: run({ state: "paused", why: "The money is used up" }, false), ...props })), /Edit team|Details/);
});

test("run: a pause has the button of the limit that stopped it", () => {
  const props = { live: false, onGoOn: nothing, onEdit: nothing, onLimits: nothing };
  const shows = (limit: string): string => words(runCard({ run: run({ state: "paused", why: "The money is used up", limit }, false), ...props }));
  assert.match(shows("day"), /\|Change the daily limit\|Go on\|/);
  assert.match(shows("team"), /\|Change the money\|Go on\|/);
  assert.match(shows("lead"), /\|Change the money\|Go on\|/);
  assert.doesNotMatch(shows("other"), /Change the/);
});

test("run: a command that hangs stands in the row of its worker", () => {
  const since = START + 60_000;
  const member = (run() as { board: { members: readonly { name: string; state: string }[] } }).board.members.find((one) => one.name !== "lead" && one.state === "working");
  assert.ok(member !== undefined);
  const hangs = words(runCard({ now: since + 180_000, membersNow: { [member.name]: { phase: "runs", tokens: 0, text: "npm test", since } } }));
  assert.match(hangs, /One command runs for 3 minutes: npm test/);
  assert.doesNotMatch(words(runCard()), /One command runs/);
});

test("run: one that goes on with a changed card says so", () => {
  const changed = { ...(run() as Record<string, unknown>), board: readBoard({ ...RAW, new_card: true }) };
  assert.match(words(runCard({ run: changed })), /\|Goes on with the new card\|/);
  assert.doesNotMatch(words(runCard()), /new card/);
});

test("run: whether somebody looked at the page stands in the conversation", () => {
  const look = "Nobody looked at the page: it is turned off (agent.look).";
  const looked = { ...(run() as Record<string, unknown>), board: readBoard({ ...RAW, look }) };
  assert.ok(words(runCard({ run: looked })).includes(`|${look}|`));
  assert.doesNotMatch(words(runCard()), /looked at/i);
});

test("talk: a message to the lead stands as one of the user", () => {
  const html = draw(TeamTalk, { words: [{ by: "you", text: "Use blue" }, { by: "lead", text: "Blue it is." }] });
  assert.match(html, /aria-label="Your message to the lead"/);
  assert.match(html, /Blue it is\./);
});

test("general lead: a choice writes and never sends, and the reports it read are links", () => {
  const board = readBoard({ ...RAW, general: true, reports: [{ team: "App", session_id: "s1", title: "Search" }, { team: "Gone", session_id: "" }, { team: "App", session_id: "s1", title: "Search" }], choices: [{ title: "Write about the search", line: "Costs one run", team: "Texts", team_id: 2, message: "Write" }] });
  const html = draw(GeneralChoices, { board, onSend: async () => undefined, onWrite: nothing, onNewTeam: nothing, onOpenReport: nothing });
  const text = words(html);
  const missing = readBoard({ ...RAW, general: true, choices: [{ title: "A team for mail", line: "Nobody answers mail yet", team_id: 0, message: "A team that answers mail." }] });
  assert.match(words(draw(GeneralChoices, { board: missing, onSend: async () => undefined, onWrite: nothing, onNewTeam: nothing, onOpenReport: nothing })), /\|A team for mail\|Nobody answers mail yet\|Make this team\|/);
  assert.match(text, /\|Write about the search\|Costs one run\|Write to Texts\|/);
  assert.match(html, /Nothing is sent yet\./);
  assert.match(text, /From the reports of\|App\|Gone\|/);
  assert.equal((html.match(/<button[^>]*team-from__report/g) ?? []).length, 1, "a deleted conversation is no link");
  assert.equal(draw(GeneralChoices, { board: readBoard(RAW), onSend: async () => undefined, onWrite: nothing, onOpenReport: nothing }), "");
});

test("waiting: one row for each question, with its project", () => {
  assert.equal(draw(WaitingList, { rows: [], onOpen: nothing }), "");
  assert.match(words(draw(WaitingList, { rows: [{ sessionId: "s1", team: "App", text: "Asks to keep the work: Search", project: "Shop" }], onOpen: nothing })), /\|Waiting for you\|App\|Asks to keep the work: Search\|Shop\|/);
});

const work = (props: Record<string, unknown> = {}): string =>
  draw(TeamWork, { client: {}, sessionId: "s1", job: "Build it", run: run(), now: START + 300_000, live: true, stopping: false, noSandbox: false, hears: true, onEdit: nothing, onStop: nothing, onGoOn: nothing, onStopWorker: nothing, onTell: nothing, runs: [run()], messages: [], said: [], asks: "", onTellWorker: nothing, onChat: nothing, ...props });

test("board: every member, the state in words, stop for one and for all", () => {
  const text = words(work());
  assert.match(text, /\|1 worker at work, 1 sleeps\|/);
  assert.match(text, /\|The product page\|/);
  assert.match(text, /Sleeps, needs API/);
  assert.match(text, /\|Stop all\|/);
  assert.match(text, /\|Stop only this one\|/);
  assert.match(text, /Message to the lead/);
  const over = words(work({ run: run({ state: "over" }, false), live: false, hears: false }));
  assert.doesNotMatch(over, /Stop all|Stop only|Message to the lead/);
  assert.doesNotThrow(() => work({ run: null, live: false }));
});

test("board: an open question stands in the title, with the way to it", () => {
  const asks = words(work({ asks: "lead", hears: false }));
  assert.match(asks, /\|1 worker at work, 1 sleeps, one question waits for you\|/);
  assert.match(asks, /\|Show the question\|/);
  const idle = readBoard({ ...RAW, members: [member("lead", "Lead", "working"), member("api", "API", "done")] });
  assert.match(words(work({ asks: "lead", hears: false, run: { ...(run() as object), board: idle } })), /\|A question waits for you\|/);
  // Who waits for the user does not look busy.
  assert.match(asks, /\|Lead\|Waits for your yes\|/);
  assert.match(words(work({ asks: "api", hears: false })), /\|API\|Waits for your yes\|/);
  assert.doesNotMatch(words(work()), /question/);
});

test("board: a title that is cut ends once", () => {
  assert.match(words(work({ job: "Build it" })), /Build it\. \$1\.13/);
  assert.match(words(work({ job: "A long title\u2026" })), /A long title\u2026 \$1\.13/);
  assert.match(words(work({ job: "Do it at once." })), /at once\. \$1\.13/);
});

test("board: at the end it shows a worker that did something", () => {
  const board = readBoard({ ...RAW, members: [member("lead", "Lead", "done"), member("api", "API", "idle"), member("page", "Page", "done", "screen")], tasks: RAW.tasks.filter((task) => task.worker === "page"), line: { ...RAW.line, state: "over" } });
  assert.match(work({ run: { ...(run({}, false) as object), board }, live: false }), /aria-pressed="true"(?:(?!<\/button>)[\s\S])*>Page</);
});

test("board: a worker opens its conversation, with a way back and a box", () => {
  const html = work();
  assert.equal((html.match(/title="Double click opens the conversation"/g) ?? []).length, 3);
  assert.match(words(html), /\|Open conversation\|/);
  const talk = (props: Record<string, unknown> = {}): string =>
    words(draw(TeamMember, { client: {}, sessionId: "s1", member: readBoard(RAW)!.members[2], runs: [run()], messages: [], said: ["To Page: Make it green."], now: START, live: true, noSandbox: false, asks: false, onBack: nothing, onOpenQuestion: nothing, onStopWorker: nothing, onTell: nothing, ...props }));
  assert.match(talk(), /\|Back to the team\|/);
  assert.match(talk(), /\|Make it green\.\|/);
  assert.match(talk(), /\|Message to Page\|/);
  assert.doesNotMatch(talk(), /waits for your answer/);
  assert.match(talk({ asks: true }), /The team waits for your answer\. \|Open the question\|/);
  assert.match(talk({ asks: true, asksForWork: true }), /The team asks to keep its work\. What you write to Page is a change to it\. \|Open the question\|/);
  const parts = [{ by: "lead", key: "a", text: "Make the page.", more: "The agreement" }, { by: "member", key: "b", steps: null, answer: "It is **blue**.", running: false }, { by: "report", key: "c", text: "All done." }];
  const shown = parts.map((part) => draw(MemberPartView, { part, title: "Page", noSandbox: false, now: START })).join("");
  assert.match(shown, /It is <strong>blue<\/strong>\./);
  assert.match(words(shown), /The lead gave it this\|[\s\S]*What came with it\|The agreement\|[\s\S]*The report of the lead\|/);
});

test("board: what a worker does now is there only while it works", () => {
  const doing = { phase: "thinks", tokens: 300, text: "First the routes." };
  assert.match(words(work({ membersNow: { api: doing } })), /\|Thinks, 300 tokens so far\|[\s\S]*First the routes\./);
  const talk = (at: number, props: Record<string, unknown>): string =>
    words(draw(TeamMember, { client: {}, sessionId: "s1", member: readBoard(RAW)!.members[at], runs: [run()], messages: [], said: [], now: START, live: true, noSandbox: false, asks: false, onBack: nothing, onOpenQuestion: nothing, onStopWorker: nothing, onTell: nothing, doesNow: doing, ...props }));
  assert.match(talk(1, {}), /First the routes\./);
  assert.doesNotMatch(talk(1, {}), /reads your message/);
  assert.match(talk(1, { said: ["To API: Make it blue."] }), /It reads your message right after this\./);
  assert.doesNotMatch(talk(1, { live: false }), /First the routes/);
  assert.doesNotMatch(talk(2, {}), /First the routes/);
  assert.doesNotMatch(talk(1, {}), /It is stopped/);
  const stopped = readBoard({ ...RAW, members: [member("lead", "Lead", "working"), member("api", "API", "stopped", "routes")] })!.members[1];
  const gone = readBoard({ ...RAW, members: [member("lead", "Lead", "working"), { ...(member("api", "API", "gone") as object), why: "this job has no server" }] })!.members[1];
  assert.match(talk(1, { member: gone }), /API is not in the team any more\. This job has no server\./);
  assert.doesNotMatch(talk(1, { member: gone }), /Message to API/);
  assert.match(talk(1, { member: stopped }), /It is stopped\. Write what it should do/);
});

const cardPage = (props: Record<string, unknown> = {}): string =>
  draw(TeamCardPage, {
    client: {}, state: STATE, projects: [SHOP], models: [], place: 7, team: STATE.teams[0], draft: null, sidebarOpen: true, onSaved: nothing, onChanged: nothing, onDeleted: nothing, onCopied: nothing, onStart: nothing, onOpenServers: nothing, onPlace: nothing, onPickFolder: nothing, onClose: nothing,
    ...props,
  });

test("card: a saved team, a new one, and a general lead", () => {
  const html = cardPage();
  const text = words(html);
  assert.match(html, /value="App"/);
  assert.match(html, /value="API"/);
  assert.match(text, /\|\$5\|/);
  assert.match(text, /Copy to another project/);
  assert.match(text, /\|\/work\/shop\|/);
  assert.match(words(cardPage({ home: "/work" })), /\|~\/shop\|/);
  assert.doesNotMatch(text, /Save the team/);
  const fresh = words(cardPage({ team: null, draft: { general: false, card: newCard(false, "far", "high", LIMITS, "Do it"), why: "the model gave no card" } }));
  assert.match(fresh, /Save the team/);
  assert.match(fresh, /The model gave no card\./);
  assert.match(fresh, /models\.example/, "a new provider is named");
  assert.doesNotMatch(fresh, /Copy to another project/);
  assert.doesNotThrow(() => cardPage({ team: null, draft: { general: true, card: newCard(true, "near", "high", LIMITS), why: "" } }));
});

test("a long model name: the last part shows, and the whole name is on hover and read out", () => {
  const long = "/data/models/a-model-with-a-name-that-is-quite-long-27B-Q4";
  const short = "a-model-with-a-name-that-is-quite-long-27B-Q4";
  const model = { entry: "near", name: "near", model: long, status: "ready" };
  const html = cardPage({ models: [model] });
  assert.match(html, new RegExp(`aria-label="Model of [^"]*: ${long}" title="${long}"`));
  assert.match(html, new RegExp(`<span class="menu-button__text">${short}</span>`));
  const board = readBoard({ ...RAW, members: [member("lead", "Lead", "working"), { ...(member("api", "API", "working") as object), model: long }] });
  const row = work({ run: { ...(run() as object), board } });
  assert.match(row, new RegExp(`title="${long}"><span aria-hidden="true">${short}</span><span class="sr-only">${long}</span>`));
});

test("card: the project stands near the top, and workers that write files need one", () => {
  const files = { ...newCard(false, "near", "high", LIMITS, "Do it"), title: "Files", workers: STATE.teams[0]!.card.workers };
  const draft = { general: false, card: files, why: "" };
  const none = cardPage({ team: null, draft, place: 0 });
  assert.match(none, /aria-label="Project: No project"/);
  assert.match(words(none), /These workers write files\. Choose a project first\./);
  assert.match(none, /What API may do: Builds and designs/, "it is not turned into something else");
  const shop = cardPage({ team: null, draft });
  assert.match(shop, /aria-label="Project: Shop"/);
  assert.match(words(shop), /\|\/work\/shop\|/);
  assert.doesNotMatch(words(shop), /Choose a project first/);
  assert.doesNotMatch(cardPage(), /aria-label="Project: /, "a team with a conversation stays in its project");
  assert.match(words(cardPage()), /\|Project\|Shop\|\/work\/shop\|/);
});

test("new team: nothing starts, and what is missing stands there", () => {
  const props = { client: {}, place: 7, why: "", fix: "", canLead: false, onCard: nothing, onEmpty: nothing, onGeneral: nothing };
  const text = words(draw(TeamNew, props));
  assert.match(text, /You get a card to check and change\. Nothing starts yet\./);
  assert.doesNotMatch(text, /general lead/);
  const missing = words(draw(TeamNew, { ...props, why: "Teams need the sandbox.", fix: "Install bubblewrap.", canLead: true }));
  assert.match(missing, /Teams need the sandbox\. Install bubblewrap\./);
  assert.match(missing, /Create the general lead/);
});

test("what a general lead offers is no question: no warning, no count, no notice", () => {
  const card = { title: "Lead", goal: "", lead: { model: "m", effort: "medium" }, workers: [], limits: { money: 5, workers: 4, tries: 3 } };
  const teams = readTeams({ on: true, defaults: card.limits, max_workers: 8, hosts: {}, servers: [], teams: [{ id: 1, project_id: 7, name: "Lead", general: true, card, updated_at: "a", conversations: 1, sessions: [{ id: "g", title: "The launch", updated_at: "u", needs: "decision" }] }] })?.teams ?? [];
  const shown = conversationState(teams[0]!.sessions[0]!, true);
  assert.deepEqual({ text: shown.text, tone: shown.tone, count: questionsOf(teams), rows: waitingRows(teams, []).length, work: workOf([], teams).length }, { text: "Offers next steps", tone: "accent", count: 0, rows: 0, work: 0 });
});

test("question: a call that acts outside shows all of it and has no yes for all", () => {
  const command = "mail__send {\"to\":\"a@shop.example\",\"text\":\"Hello\"}";
  const question = readQuestion({
    question_id: "q1", kind: "host_command", title: "mail asks: Mail wants to use mail__send. It acts outside the sandbox and cannot be taken back.", detail: command, access: { command, why: "it acts outside the sandbox" },
    choices: [{ key: "y", label: "Yes", decision: "approve" }, { key: "n", label: "No", decision: "reject" }, { key: "q", label: "Stop", decision: "quit" }],
  });
  const text = words(draw(QuestionCard, { question, answering: false, onAnswer: nothing })).replaceAll("&quot;", '"');
  assert.match(text, /Send this message\?\|Mail wants to use mail__send\./);
  assert.ok(text.includes(command), text);
  assert.match(text, /\|Do not send\|/);
  assert.doesNotMatch(text, /all|always/i);
});

test("question: a team without a builder can get one, in plain words", () => {
  const question = readQuestion({
    question_id: "q3", kind: "host_command", title: "The team App has no worker that may change files. Add a builder?", detail: "It builds in a sealed copy of its own.\nIt works with near, the model of the lead.",
    choices: [{ key: "y", label: "Yes", decision: "approve" }, { key: "n", label: "No", decision: "reject" }, { key: "q", label: "Stop", decision: "quit" }],
  });
  const text = words(draw(QuestionCard, { question, answering: false, onAnswer: nothing }));
  for (const part of ["|Add a builder to App?|", "|It builds in a sealed copy of its own.|", "|It works with near, the model of the lead.|", "|Stop the team|", "|No, the lead builds|", "|Add the builder|"]) {
    assert.ok(text.includes(part), `${part} in ${text}`);
  }
});

test("question: a page of a web worker shows its whole address", () => {
  const question = readQuestion({
    question_id: "q2", kind: "host_command", title: "look asks: Look wants to open a page of shop.example. A yes counts for this page only.", detail: "http://shop.example/a?b=c",
    choices: [{ key: "y", label: "Yes", decision: "approve" }, { key: "n", label: "No", decision: "reject" }],
  });
  assert.match(words(draw(QuestionCard, { question, answering: false, onAnswer: nothing })), /\|Open this page\?\|Look wants to open a page of shop\.example\. A yes counts for this page only\.\|http:\/\/shop\.example\/a\?b=c\|/);
});

const step = (target: string, more: Record<string, unknown> = {}): unknown => ({ id: target, kind: "create", verb: "Wrote", target, command: "", status: "ok", detail: "", running: false, ...more });
const ALONE = { ...(run() as object), board: readBoard({ ...RAW, tasks: [], lead: [], members: [member("lead", "Lead", "working"), member("api", "API", "idle")] }) };
const turnOf = (one: unknown, steps: readonly unknown[]): unknown => ({ turn: {}, run: one, first: "", then: [], steps });

test("the lead that works alone shows its newest step, in the card and on the board", () => {
  const steps = [step("server.js"), step("app.js", { verb: "Edited", kind: "edit", status: "running", running: true })];
  assert.match(words(runCard({ run: ALONE, steps })), /\|Lead\|Editing app\.js\|/);
  assert.match(words(runCard({ run: ALONE, steps: [step("a.js", { description: "Adds the login" })] })), /\|Lead\|Adds the login\|/);
  // A worker works, or nothing was done yet: the words of the board.
  assert.match(words(runCard({ steps })), /\|Lead\|Watches and joins\|/);
  assert.match(words(runCard({ run: ALONE })), /\|Lead\|Makes the plan\|/);
  const board = words(work({ run: ALONE, runs: [ALONE], turns: [turnOf(ALONE, steps)] }));
  assert.match(board, /\|Lead\|Editing app\.js\|/);
  assert.match(board, /server\.js/, "its steps are the panel that opens first");
  assert.doesNotMatch(board, /The lead makes the plan/);
});

const PLAN = {
  money: 10, spent: 1.5,
  rows: [
    { team: "App", team_id: 1, session_id: "s1", state: "asks", spent: 1.5 },
    { team: "Texts", team_id: 2, session_id: "", state: "waits", after: ["App"], spent: 0 },
    { team: "Old", team_id: 3, session_id: "s3", state: "paused", why: "Konsolai was closed.", spent: 0 },
  ],
};

test("a plan at work: one line for each team with its state, its cost and the way to it", () => {
  const board = readBoard({ line: { state: "works", spent: 0.02, money: 1, working: 1, workers: 0 }, general: true, plan: PLAN })!;
  const html = draw(TeamPlanCard, { board, plan: board.plan, live: true, stopping: false, onStop: nothing, onOpen: nothing });
  assert.match(words(html), /App\|Waits for your yes\|\$1\.50\|Open/);
  assert.match(words(html), /Texts\|Waits for the files of App\|\$0\|Old/);
  assert.match(words(html), /Did not finish\. Konsolai was closed\./);
  assert.match(words(html), /\$1\.50 of \$10 for the teams, \$0\.02 for the general lead\|Stop all/);
  assert.equal((html.match(/aria-label="Open the conversation of/g) ?? []).length, 2);
  assert.doesNotMatch(draw(TeamPlanCard, { board, plan: board.plan, live: false, stopping: false, onOpen: nothing }), /Stop all/);
  assert.equal(readBoard(RAW)?.plan, null);
});

const ASKS = { question_id: "q", kind: "start_teams", title: "Start 2 teams?", detail: "the text", default: "reject", choices: ["approve", "change", "reject"].map((decision) => ({ decision, label: decision })) };

test("the question before teams start: every message whole, the order and the most it costs", () => {
  const teams = { parts: [{ team: "App", message: "Build\u200b it.\nWith tests.", money: 5 }, { team: "Texts", message: "Write it.", after: ["App"], money: 5 }], teams: 8, lead: 1 };
  const html = draw(QuestionCard, { question: readQuestion({ ...ASKS, teams }), answering: false, onAnswer: nothing });
  assert.match(words(html), /Start 2 teams\?/);
  assert.match(words(html), /App\|at most \$5\|Build<U\+200B> it\.|App\|at most \$5\|Build&lt;U\+200B&gt; it\./);
  assert.match(words(html), /after you kept the files of App, at most \$5\|Write it\./);
  assert.match(words(html), /at most \$8, and the general lead at most \$1\. Each team still asks you about its files\./);
  assert.match(words(html), /Don't start\|.*Change something\|.*Start\|/s);
  const back = draw(QuestionCard, { question: readQuestion({ ...ASKS, choices: ASKS.choices.filter((one) => one.decision !== "change"), teams: { ...teams, parts: teams.parts.slice(0, 1), back: true } }), answering: false, onAnswer: nothing });
  assert.match(words(back), /Don't send\|.*Send it/s);
  assert.doesNotMatch(words(back), /Change something/);
  assert.match(words(draw(QuestionCard, { question: readQuestion({ ...ASKS, teams: null }), answering: false, onAnswer: nothing })), /the text/);
});

test("the card of a general lead: the switch is off, and brings the money for all teams", () => {
  const page = (card: unknown): string => words(draw(TeamCardPage, { client: {}, state: STATE, models: [], projects: [SHOP], place: 7, team: null, draft: { general: true, card, why: "" }, onSaved: nothing, onDeleted: nothing, onStart: nothing, onReload: nothing, onOpenServers: nothing, onPickFolder: nothing, onDraft: nothing }));
  const card = newCard(true, "near", "high", LIMITS);
  assert.match(page(card), /May start teams/);
  assert.doesNotMatch(page(card), /Money for all teams/);
  assert.match(page(mayStart(card, true)), /Money for all teams\|.*\$10/s);
  assert.deepEqual(mayStart(mayStart(card, true), false), { ...card, limits: { ...card.limits, all_teams: 10 } });
});

test("the page of a designer has a button in its conversation while there are pictures, and what was found after that", () => {
  const page = (views: readonly unknown[], more: Record<string, unknown> = {}, props: Record<string, unknown> = {}): string => {
    const members = [{ ...(member("ada", "Ada", "working", "routes") as Record<string, unknown>), page: { path: "/", found: ["phone: Wider than the screen"], views, ...more } }];
    return draw(TeamMember, { client: {}, sessionId: "s1", member: readBoard({ ...RAW, members })!.members[0], runs: [run()], messages: [], said: [], now: START, live: true, noSandbox: false, asks: false, onBack: nothing, onOpenQuestion: nothing, onStopWorker: nothing, onTell: nothing, ...props });
  };
  const pictures = [{ name: "phone", width: 390, hash: "ab", picture_width: 780, picture_height: 1688 }];
  assert.match(words(page(pictures)), /\|Show the page\|/);
  assert.doesNotMatch(page(pictures), /look-picture|Its page/);
  assert.doesNotMatch(page(pictures, {}, { pageShown: true }), /Show the page|Its page/);
  const after = page([{ name: "phone", width: 390 }]);
  assert.match(words(after), /Its page \/, as it looked last\|phone: Wider than the screen/);
  assert.doesNotMatch(after, /Show the page/);
  assert.match(words(page([], { why: "it took too long" })), /Its page could not be opened\|it took too long/);
});
