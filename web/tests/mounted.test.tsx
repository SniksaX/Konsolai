// The team pages with typing, clicks and late answers, on the small DOM of fakeDom.ts.
import { click, find, has, on, page, tick, type } from "./fakeDom";
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { createRoot } from "react-dom/client";

import { ApiError } from "../src/api";
import { Composer } from "../src/components/Composer";
import { PlaceMenu, TeamGroups } from "../src/components/TeamsSide";
import { ContextMenuHost, leavesToBrowser, openMenu } from "../src/components/ContextMenu";
import { DesignView } from "../src/components/DesignView";
import { HOLD_MS, HoldButton } from "../src/components/HoldButton";
import { ProjectPage } from "../src/components/ProjectPage";
import { SettingsPage } from "../src/components/SettingsPage";
import { SideTabs } from "../src/components/SideTabs";
import { TeamCardPage } from "../src/components/TeamCard";
import { TeamNew } from "../src/components/TeamNew";
import { TeamWork } from "../src/components/TeamWork";
import { GeneralChoices, TeamRunCard } from "../src/components/TeamRun";
import { keep, readKept } from "../src/kept";
import { readBoard } from "../src/teamBoard";
import { ToastHost, toast } from "../src/components/Toast";
import { tabsOf } from "../src/sideTabs";
import { newCard, readTeams } from "../src/teams";
import { useTeams } from "../src/useTeams";

const nothing = (): void => undefined;
const LIMITS = { money: 5, workers: 4, tries: 3 };
const CARD = { title: "App", goal: "Build the shop.", lead: { model: "near", effort: "high" }, workers: [{ name: "api", title: "API", role: "Writes the server.", model: "near", effort: "high", may: "reads", mcp: [] }], limits: LIMITS };
const teamRow = (more: Record<string, unknown> = {}): Record<string, unknown> => ({ id: 1, project_id: null, name: "App", card: CARD, updated_at: "a1", conversations: 0, sessions: [], ...more });
const state = (teams: readonly unknown[]): any => readTeams({ on: true, defaults: LIMITS, max_workers: 8, hosts: {}, servers: [], teams })!;
const SHOP = { id: 7, name: "Shop", named: true, folder: "/work/shop", rules: "", notes: [], hosts: [], sessions: 0, files: 0 };

async function mount(element: React.ReactElement): Promise<{ readonly show: (next: React.ReactElement) => Promise<void>; readonly end: () => Promise<void> }> {
  const box = page.createElement("div");
  page.body.appendChild(box);
  const root = createRoot(box as never);
  root.render(element);
  await tick();
  return {
    show: async (next) => { root.render(next); await tick(); },
    end: async () => { root.unmount(); await tick(); page.body.removeChild(box); },
  };
}

const cardPage = (props: Record<string, unknown>): React.ReactElement =>
  React.createElement(TeamCardPage as never, { client: {}, state: state([]), projects: [SHOP], models: [], place: 0, team: null, draft: null, sidebarOpen: false, onSaved: nothing, onChanged: nothing, onLost: nothing, onDeleted: nothing, onCopied: nothing, onPlace: nothing, onProjects: nothing, onPickFolder: nothing, onStart: nothing, onOpenServers: nothing, onClose: nothing, ...props } as never);

const tab = (): { readonly getItem: (name: string) => string | null; readonly setItem: (name: string, text: string) => void; readonly removeItem: (name: string) => void; readonly size: () => number } => {
  const stored = new Map<string, string>();
  return { getItem: (name) => stored.get(name) ?? null, setItem: (name, text) => void stored.set(name, text), removeItem: (name) => void stored.delete(name), size: () => stored.size };
};

test("a change of a saved card is sent with Save and not before", async () => {
  const sent: any[] = [];
  const client = { changeTeam: async (_id: number, change: any) => { sent.push(change); return teamRow({ card: change.card, updated_at: "a2" }); } };
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client, state: teams, team: teams.teams[0] }));
  const clean = has("button", "Save");
  await type(find('textarea[placeholder="What is its job?"]'), "Writes all of it");
  await click(find('button[role="switch"]', "The lead may change the team"));
  await tick(700);
  const before = { sent: sent.length, starts: on(find("button", "New conversation")).disabled };
  await click(find("button", "Save"));
  await tick();
  const after = { save: has("button", "Save"), starts: on(find("button", "New conversation")).disabled };
  await view.end();
  assert.deepEqual({ clean, before, after }, { clean: false, before: { sent: 0, starts: true }, after: { save: false, starts: false } });
  assert.equal(sent.length, 1);
  assert.deepEqual([sent[0].card.workers[0].role, sent[0].card.fixed], ["Writes all of it", true]);
});

test("Discard gives the saved card back, and a change that is taken back is none", async () => {
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client: { changeTeam: () => assert.fail("nothing is sent") }, state: teams, team: teams.teams[0] }));
  const job = (): any => find('textarea[placeholder="What is its job?"]');
  const first = on(job()).value as string;
  await type(job(), "Another job");
  await click(find("button", "Discard"));
  const back = on(job()).value as string;
  await type(job(), "Another job");
  await type(job(), first);
  const asks = has("button", "Save");
  await view.end();
  assert.deepEqual({ back, asks }, { back: first, asks: false });
});

test("changes that are not saved are there again, and the user hears that they are not saved", async () => {
  const storage = tab();
  const lost: string[] = [];
  const teams = state([teamRow()]);
  const page1 = { client: {}, state: teams, team: teams.teams[0], storage, onLost: (team: any) => lost.push(team.name) };
  const view = await mount(cardPage(page1));
  await type(find('textarea[placeholder="What is its job?"]'), "A long new job");
  await view.end();
  const again = await mount(cardPage(page1));
  const text = on(find('textarea[placeholder="What is its job?"]')).value as string;
  await click(find("button", "Discard"));
  await again.end();
  assert.deepEqual({ lost: lost.length, text, left: storage.size() }, { lost: 1, text: "A long new job", left: 0 });
});

test("a card that changed somewhere else meanwhile takes no words away", async () => {
  const sent: any[] = [];
  const client = { changeTeam: async (_id: number, change: any) => { sent.push(change); return teamRow({ card: change.card, updated_at: "a3" }); } };
  const first = state([teamRow()]);
  const view = await mount(cardPage({ client, state: first, team: first.teams[0] }));
  await type(find('textarea[placeholder="What is its job?"]'), "My words");
  const other = state([teamRow({ card: { ...CARD, goal: "Another goal" }, updated_at: "a2" })]);
  await view.show(cardPage({ client, state: other, team: other.teams[0] }));
  const said = page.body.textContent as string;
  const text = find('textarea[placeholder="What is its job?"]').value as string;
  await click(find("button", "Save"));
  await view.end();
  assert.match(said, /changed somewhere else meanwhile/);
  assert.equal(text, "My words");
  assert.equal(sent[0].updated_at, "a2");
});

test("a team card that is not saved is kept with each change", async () => {
  let kept: any = null;
  const view = await mount(cardPage({ draft: { card: newCard(false, "near", "medium", LIMITS, "A goal"), general: false, why: "" }, onDraft: (card: unknown) => { kept = card; } }));
  await type(find('input[placeholder="Name of the team"]'), "Shop team");
  await type(find('textarea[placeholder="What is its job?"]'), "A long text about the job");
  await view.end();
  assert.equal(kept?.title, "Shop team");
  assert.equal(kept?.workers[0].role, "A long text about the job");
});

test("a card that the model makes is given on also when the user looks at something else meanwhile", async () => {
  let answer: (value: unknown) => void = nothing;
  const cards: boolean[] = [];
  const client = { suggestTeam: () => new Promise((done) => { answer = done; }) };
  const props = { client, place: 0, why: "", fix: "", canLead: false, onCard: (_card: unknown, _why: string, here: boolean) => { cards.push(here); }, onEmpty: nothing, onGeneral: nothing };
  const first = await mount(React.createElement(TeamNew as never, props as never));
  await type(find("textarea"), "One makes the data, one the API.");
  await click(find("button", "Make the card"));
  await first.end(); // a click on a conversation in the sidebar
  answer({ card: CARD, why: "" });
  await tick();
  assert.deepEqual(cards, [false], "the card is given on, and the page knows that nobody looks");
});

const START = Date.UTC(2026, 11, 1, 10, 0);
const at = (minute: number): string => new Date(START + minute * 60_000).toISOString();
const member = (name: string, title: string, stateNow: string, task = ""): unknown => ({ name, title, model: "m", effort: "high", spent: 0.31, state: stateNow, task, files: [], added: 0, removed: 0 });
const RAW = {
  line: { state: "works", working: 1, workers: 1, spent: 1.13, money: 5 },
  members: [member("lead", "Lead", "working"), member("mail", "Mail", "working", "news")],
  tasks: [{ id: "news", title: "The news", worker: "mail", status: "working", spans: [{ from: at(1) }] }],
  lead: [], began: at(0),
};
const RUN = { turn: 1, userSeq: 1, live: true, board: readBoard(RAW), report: "", startedAt: START, endedAt: null };
const work = (props: Record<string, unknown>): React.ReactElement =>
  React.createElement(TeamWork as never, { client: { teamTalk: async () => ({ talk: null, talks: [] }) }, sessionId: "s1", job: "Shop", run: RUN, runs: [RUN], messages: [], said: [], asks: false, now: START + 120_000, live: true, stopping: false, noSandbox: false, hears: true, onEdit: nothing, onStop: nothing, onGoOn: nothing, onStopWorker: nothing, onTell: nothing, onTellWorker: async () => undefined, onChat: nothing, ...props } as never);

test("the words for a new team stay for the tab", async () => {
  const stored = new Map<string, string>();
  const storage = { getItem: (name: string) => stored.get(name) ?? null, setItem: (name: string, text: string) => void stored.set(name, text), removeItem: (name: string) => void stored.delete(name) };
  const element = (): React.ReactElement => React.createElement(TeamNew as never, { client: {}, place: 7, why: "", fix: "", canLead: false, storage, kept: true, onOpenKept: nothing, onCard: nothing, onEmpty: nothing, onGeneral: nothing } as never);
  const first = await mount(element());
  await type(find("textarea"), "One makes the data.");
  await first.end();
  const again = await mount(element());
  const text = find("textarea").value as string;
  const opens = has("button", "Open it");
  await again.end();
  assert.deepEqual({ text, opens }, { text: "One makes the data.", opens: true });
});

test("words to the lead stay when the lead does not read for a moment", async () => {
  const view = await mount(work({}));
  await type(find('input[placeholder="Write to the lead"]'), "Please use the blue logo");
  await view.show(work({ hears: false, asks: true })); // a question opened, or the run ended
  await view.show(work({}));
  const text = find('input[placeholder="Write to the lead"]').value as string;
  await view.end();
  assert.equal(text, "Please use the blue logo");
});

test("a message to a worker that did not go comes back, also when more was typed since", async () => {
  let refuse: (why: Error) => void = nothing;
  const view = await mount(work({ onTellWorker: () => new Promise((_done, no) => { refuse = no; }) }));
  await click(find("button", "Open conversation"));
  const field = (): any => find('input[placeholder="Write to Mail"]');
  await type(field(), "First message");
  on(find("form")).onSubmit({ preventDefault: nothing });
  await tick();
  await type(field(), "Second");
  refuse(new Error("The team does not work now."));
  await tick();
  const all = page.body.textContent + String(field().value);
  await view.end();
  assert.match(all, /First message/, "only the note is there, the first message is gone");
});

test("the focus goes along when the conversation of a worker opens and closes", async () => {
  const view = await mount(work({}));
  await click(find("button", "Open conversation"));
  const inside = page.activeElement !== page.body;
  await click(find("button", "Back to the team"));
  const back = page.activeElement !== page.body;
  await view.end();
  assert.deepEqual({ inside, back }, { inside: true, back: true });
});

test("a project that is chosen goes with Save, and words that were typed since stay", async () => {
  let answer: () => void = nothing;
  const sent: any[] = [];
  const client = { changeTeam: (_id: number, change: any) => new Promise((done) => { sent.push(change); answer = () => done(teamRow({ project_id: change.project_id, card: change.card ?? CARD, updated_at: "a2" })); }) };
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client, state: teams, team: teams.teams[0] }));
  const goal = (): any => find('textarea[placeholder="What is done when the team is done?"]');
  await click(find('button[aria-haspopup="menu"]', "No project"));
  await click(find('button[role="menuitemradio"]', "Shop"));
  const before = sent.length;
  await click(find("button", "Save"));
  await type(goal(), "Build the shop with a search and a filter.");
  answer();
  await tick();
  const text = goal().value as string;
  const asks = has("button", "Save");
  await view.end();
  assert.deepEqual({ before, project: sent[0]?.project_id, text, asks }, { before: 0, project: 7, text: "Build the shop with a search and a filter.", asks: true });
});

test("a card that cannot be saved yet says why and keeps its words", async () => {
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client: { changeTeam: () => assert.fail("nothing is sent") }, state: teams, team: teams.teams[0] }));
  await type(find('textarea[placeholder="What is its job?"]'), "A long new job for this worker");
  await type(find('input[placeholder="API"]'), "");
  await click(find("button", "Save"));
  const text = find('textarea[placeholder="What is its job?"]').value as string;
  const told = has('[role="alert"]');
  await view.end();
  assert.deepEqual({ text, told }, { text: "A long new job for this worker", told: true });
});

test("a general lead is saved also when one team could not be put under it, and the user hears it", async () => {
  let made = 0;
  const notes: string[] = [];
  const client = {
    createTeam: async () => { made += 1; return teamRow({ id: 9, general: true, name: "General lead", card: { ...CARD, workers: [] } }); },
    changeTeam: async () => { throw new ApiError("changed" as never, "The card was changed somewhere else.", 409); },
  };
  const view = await mount(cardPage({ client, state: state([teamRow()]), draft: { card: newCard(true, "near", "medium", LIMITS), general: true, why: "" }, onSaved: (_team: unknown, note: string) => { notes.push(note); } }));
  await click(find("button", "Save the general lead"));
  await view.end();
  assert.equal(made, 1);
  assert.match(notes.join(), /App could not be changed/);
});

test("the list of the teams comes also when each answer takes longer than the time between two", async () => {
  const real = globalThis.setInterval;
  (globalThis as any).setInterval = (run: () => void, ms: number) => real(run, ms / 100); // 2.5 s is 25 ms
  let asked = 0;
  const seen: string[] = [];
  const working = { id: "s1", title: "x", updated_at: at(0), line: RAW.line, needs: null };
  const client = { teams: () => { asked += 1; const name = `answer ${asked}`; return new Promise((done) => setTimeout(() => done({ on: true, teams: [teamRow({ name, sessions: [working] })] }), asked === 1 ? 0 : 40)); } };
  const Probe = (): null => { const list = useTeams(client as never); const name = list.state?.teams[0]?.name; if (name !== undefined && seen.at(-1) !== name) seen.push(name); return null; };
  const view = await mount(React.createElement(Probe));
  await tick(600);
  await view.end();
  (globalThis as any).setInterval = real;
  assert.ok(seen.length > 1, `asked ${asked} times, shown: ${seen.join(", ")}`);
});

test("the cost and the time of a run are not read out each second", async () => {
  const view = await mount(React.createElement(TeamRunCard as never, { run: RUN, now: START + 30_000, live: true, stopping: false } as never));
  const quiet = has('[class="team-run__sum"][aria-live="off"]');
  await view.end();
  assert.ok(quiet, "the card stands in a log region with aria-live=polite");
});

const settings = (props: Record<string, unknown>): React.ReactElement =>
  React.createElement(SettingsPage as never, { bootstrap: null, config: null, loading: false, configError: null, savingKey: null, modelBusy: null, modelProbe: {}, profiles: null, about: null, models: null, secrets: null, onSection: nothing, onClose: nothing, ...props } as never);

test("a model is deleted with its key only when the user says so", async () => {
  const sent: unknown[] = [];
  const models = { models: [{ name: "far", model: "m", endpoint: "https://models.example/v1", remote: true, key_set: true, roles: [] }], roles: { main: "", fast: null } };
  const view = await mount(settings({ section: "models", models, onDeleteModel: (name: string, withKey: boolean) => { sent.push([name, withKey]); } }));
  const remove = async (too: boolean): Promise<void> => {
    await click(find('button[aria-label="Delete model far"]'));
    if (too) {
      on(find("label", "Delete its key too").querySelector("input")).onChange({ target: { checked: true } });
      await tick();
    }
    await click(find("button", "Confirm delete"));
  };
  await remove(true);
  await remove(false);
  await view.end();
  assert.deepEqual(sent, [["far", true], ["far", false]]);
});

test("a click beside the settings closes them, but not while something is typed", async () => {
  let closed = 0;
  const models = { models: [{ name: "far", model: "m", endpoint: "https://models.example/v1", remote: true, key_set: true, roles: [] }], roles: { main: "", fast: null } };
  const saved: unknown[] = [];
  const view = await mount(settings({ section: "models", models, onClose: () => { closed += 1; }, onSaveSecret: (name: string, value: string) => { saved.push([name, value]); } }));
  const beside = (): void => {
    const back = find(".sx-settings");
    (on(back) as unknown as { onMouseDown: (event: unknown) => void }).onMouseDown({ target: back, currentTarget: back });
  };
  await click(find('button[aria-label="Replace key far"]'));
  on(find('input[aria-label="New API key for far"]')).onChange({ target: { value: "typed" } });
  await tick();
  beside();
  assert.equal(closed, 0);
  (on(find("form.sx-secret-form")) as unknown as { onSubmit: (event: unknown) => void }).onSubmit({ preventDefault: nothing });
  await tick();
  beside();
  await view.end();
  assert.deepEqual(saved, [["far", "typed"]]);
  assert.equal(closed, 1);
});

test("a key without a model is deleted after one question", async () => {
  const sent: string[] = [];
  const view = await mount(settings({ section: "models", secrets: { secrets: [], unused: ["old"] }, onDeleteSecret: (name: string) => { sent.push(name); } }));
  await click(find('button[aria-label="Delete key old"]'));
  assert.deepEqual(sent, []);
  await click(find("button", "Confirm delete"));
  await view.end();
  assert.deepEqual(sent, ["old"]);
});

test("a card that is made or filled in by hand leaves the typed words in place", async () => {
  const stored = new Map<string, string>();
  const storage = { getItem: (name: string) => stored.get(name) ?? null, setItem: (name: string, text: string) => void stored.set(name, text), removeItem: (name: string) => void stored.delete(name) };
  const said: string[] = [];
  const client = { suggestTeam: async () => ({ card: CARD, why: "", note: "The server db could help API." }) };
  const view = await mount(React.createElement(TeamNew as never, { client, place: 7, why: "", fix: "", canLead: false, storage, onCard: (_card: unknown, why: string) => { said.push(why); }, onEmpty: nothing, onGeneral: nothing } as never));
  await type(find("textarea"), "Fifteen minutes of typing.");
  await click(find("button", "Fill in the card myself"));
  assert.deepEqual([...stored.values()], ["Fifteen minutes of typing."]);
  await click(find("button", "Make the card"));
  assert.deepEqual([...stored.values()], ["Fifteen minutes of typing."]);
  assert.deepEqual(said, ["The server db could help API."]);
  await view.end();
});

test("a question of the team is answered on its Work page", async () => {
  const view = await mount(work({ asks: "mail", question: React.createElement("button", null, "Allow it") }));
  assert.equal(has("button", "Allow it"), true);
  assert.equal(has("button", "Show the question"), false);
  await view.show(work({ asks: "" }));
  assert.equal(has("button", "Allow it"), false);
  await view.end();
});

test("the name of a project counts after Save, and one that is not saved waits in its tab", async () => {
  const stored = new Map<string, string>();
  const storage = { getItem: (name: string) => stored.get(name) ?? null, setItem: (name: string, text: string) => void stored.set(name, text), removeItem: (name: string) => void stored.delete(name) };
  const sent: unknown[] = [];
  let project = { ...SHOP, folder: "" };
  const client = {
    getProject: async () => ({ project, files: [], sessions: [], tokens: 0 }),
    changeProject: async (_id: number, change: { readonly name: string }) => { sent.push(change.name); project = { ...project, ...change }; return project; },
    createProject: async (made: { readonly name: string }) => { sent.push(`new ${made.name}`); return { ...project, id: 8, ...made }; },
    deleteProject: async () => { sent.push("delete"); },
  };
  const show = (id: number | null): Promise<Awaited<ReturnType<typeof mount>>> => mount(React.createElement(ProjectPage as never, { client, open: { id, folder: "" }, projects: [], live: new Map(), stamp: 0, sidebarOpen: true, storage, onOpenSidebar: nothing, onCreated: nothing, onOpenProject: nothing, onChanged: nothing, onDeleted: nothing, onOpenSession: nothing, onStart: nothing, onPickFolder: nothing, onMove: nothing, onClose: nothing } as never));
  const field = (): any => find('input[placeholder="Name of the project"]');
  let view = await show(7);
  await tick(20);
  const clean = has("button", "Save");
  await type(field(), "Bakery");
  await tick(700);
  await view.end();
  assert.deepEqual({ clean, sent: [...sent] }, { clean: false, sent: [] });
  view = await show(7);
  await tick(20);
  assert.equal(on(field()).value, "Bakery");
  await click(find("button", "Discard"));
  assert.deepEqual([on(field()).value, has("button", "Save"), stored.size], ["Shop", false, 0]);
  await type(field(), "");
  assert.equal(on(find("button", "Save")).disabled, true);
  await type(field(), "Bakery");
  await click(find("button", "Save"));
  await tick(20);
  assert.deepEqual([sent, has("button", "Save"), stored.size], [["Bakery"], false, 0]);
  await view.end();
  view = await show(null);
  assert.equal(on(find("button", "Create the project")).disabled, true);
  await type(field(), "Garden");
  await click(find("button", "Create the project"));
  await tick(20);
  await view.end();
  assert.deepEqual(sent, ["Bakery", "new Garden"]);
});

test("a look is shown at once and saved with Save, and leaving brings the saved one back", async () => {
  const saved: unknown[] = [];
  const tried: unknown[] = [];
  const props = { section: "appearance", themes: [], themeName: "amber", appearance: "dark", appearanceOptions: ["auto", "dark", "light"], onSaveLook: (look: unknown) => { saved.push(look); }, onTryLook: (look: any) => { tried.push(look === null ? null : look.appearance); } };
  const view = await mount(settings(props));
  await click(find("button", "Light"));
  assert.deepEqual([saved, tried.at(-1)], [[], "light"]);
  await click(find("button", "Discard"));
  assert.deepEqual([has("button", "Save"), tried.at(-1)], [false, null]);
  await click(find("button", "Light"));
  await click(find("button", "Save"));
  assert.deepEqual(saved, [{ appearance: "light" }]);
  await view.show(settings({ ...props, appearance: "light" }));
  assert.deepEqual([has("button", "Save"), tried.at(-1)], [false, null]);
  await click(find("button", "Auto"));
  await view.end();
  assert.equal(tried.at(-1), null);
});

test("the sound and who writes what a server shows count after Save", async () => {
  const sent: unknown[] = [];
  let view = await mount(settings({ section: "notifications", dingEnabled: true, onToggleDing: (next: boolean) => { sent.push(next); } }));
  on(find('input[role="switch"]')).onChange({ target: { checked: false } });
  await tick();
  assert.deepEqual(sent, []);
  await click(find("button", "Save"));
  await view.end();
  let strangers = true;
  const serversClient = { mcpServers: async () => ({ servers: [{ name: "db", on: true, strangers }] }), changeServer: async (name: string, next: boolean) => { strangers = next; sent.push([name, next]); } };
  view = await mount(settings({ section: "servers", serversClient }));
  await click(find("button", "No, only me or my team"));
  assert.deepEqual(sent, [false]);
  await click(find("button", "Save"));
  await tick(20);
  assert.equal(has("button", "Save"), false);
  await view.end();
  assert.deepEqual(sent, [false, ["db", false]]);
});

test("each conversation keeps what is not sent, and a sent message is gone", async () => {
  const storage = tab();
  const models = [{ name: "near", model: "near", remote: false, status: "online" }];
  const sent: string[] = [];
  let after: () => Promise<void> = async () => undefined;
  const box = (owner: string, key = "box"): React.ReactElement => React.createElement(Composer as never, { key, owner, bootstrap: { models }, models, disabled: false, active: false, stopping: false, approvalMode: "ask", onApprovalChange: nothing, onSend: (text: string) => { sent.push(text); void after(); }, onStop: nothing, storage } as never);
  const text = (): string => on(find("textarea")).value as string;
  const view = await mount(box("draft"));
  await type(find("textarea"), "Build it");
  await view.show(box("s1"));
  const other = text();
  await type(find("textarea"), "A question");
  await view.show(box("draft"));
  const back = text();
  await view.show(box("s1", "after a reload"));
  const reloaded = text();
  await view.show(box("draft", "again"));
  after = () => view.show(box("optimistic:new-session", "again"));
  await click(find("button.composer__send"));
  const empty = text();
  await type(find("textarea"), "And blue");
  await view.show(box("s2", "again"));
  const along = text();
  await view.show(box("draft", "again"));
  const home = text();
  await view.end();
  assert.deepEqual({ other, back, reloaded, empty, along, home, sent }, { other: "", back: "Build it", reloaded: "A question", empty: "", along: "And blue", home: "", sent: ["Build it"] });
});

test("the work of each message before is one line that a click opens", async () => {
  const old = { ...RUN, turn: 1, live: false, endedAt: START + 60_000, board: readBoard({ ...RAW, line: { ...RAW.line, state: "over" } }) };
  const newest = { ...RUN, turn: 2, userSeq: 5 };
  const messages = [{ seq: 1, role: "user", content: "Look at the market" }, { seq: 5, role: "user", content: "Build the best app" }];
  const view = await mount(work({ run: newest, runs: [old, newest], messages }));
  const boards = (): number => page.body.querySelectorAll('[aria-label="Who waits for what"]').length;
  const folded = boards();
  await click(find("button", "Look at the market"));
  const open = boards();
  await click(find("button", "Look at the market"));
  const again = boards();
  await view.end();
  assert.deepEqual({ folded, open, again }, { folded: 1, open: 2, again: 1 });
});

test("workers without a job take one line until a click", async () => {
  const board = readBoard({ ...RAW, members: [...RAW.members, { ...(member("seo", "Search", "idle") as any), spent: 0 }, { ...(member("ads", "Ads", "idle") as any), spent: 0 }] });
  const run = { ...RUN, board };
  const view = await mount(work({ run, runs: [run] }));
  const rows = (): number => page.body.querySelectorAll('[class="team-board__row"]').length;
  const before = rows();
  await click(find("button", "2 without a job: Search, Ads"));
  const after = rows();
  await view.end();
  assert.deepEqual({ before, after }, { before: 2, after: 4 });
});

test("the row of the lead opens its steps and thoughts, and the row of a worker its conversation", async () => {
  const opened: string[] = [];
  const view = await mount(React.createElement(TeamRunCard as never, { run: RUN, now: START + 30_000, live: true, stopping: false, thinks: "The header is too tall.", leadNow: { phase: "thinks", tokens: 40, text: "Now the footer." }, onOpenMember: (name: string) => opened.push(name) } as never));
  const closed = page.body.textContent.includes("Now the footer.");
  await click(find("button", "Lead"));
  const text = page.body.textContent as string;
  await click(find('[title="Open the conversation of Mail"]'));
  await view.end();
  assert.deepEqual({ closed, opened }, { closed: false, opened: ["mail"] });
  assert.match(text, /The header is too tall\./);
  assert.match(text, /Now the footer\./);
});

test("Work opens the worker that the path names, and the whole team again", async () => {
  const members: (string | null)[] = [];
  const at = (to: string | null, number: number): React.ReactElement => work({ goes: { to, number }, onMember: (name: string | null) => void members.push(name) });
  const view = await mount(at("mail", 1));
  const talk = has("button", "Back to the team");
  await view.show(at(null, 2));
  const all = !has("button", "Back to the team");
  await view.show(at("mail", 3));
  const again = has("button", "Back to the team");
  await view.end();
  assert.deepEqual({ talk, all, again, members }, { talk: true, all: true, again: true, members: ["mail", null, "mail"] });
});

test("a yes that is held counts once, and a short press does not", async () => {
  let yes = 0;
  const view = await mount(React.createElement(HoldButton as never, { label: "Hold", disabled: false, onDone: () => { yes += 1; } } as never));
  const button = (): any => on(find("button"));
  const key = (name: string, repeat = false): any => ({ key: name, nativeEvent: { repeat }, preventDefault: nothing });
  button().onPointerDown({ button: 0 });
  await tick();
  button().onPointerUp();
  button().onClick();
  await tick(HOLD_MS + 100);
  const short = { yes, says: page.body.textContent.includes("Hold it for a second") };
  button().onKeyDown(key("Enter"));
  await tick();
  button().onKeyDown(key("Enter", true));
  button().onKeyUp(key("Enter"));
  await tick(HOLD_MS + 100);
  const tapped = yes;
  button().onPointerDown({ button: 0 });
  await tick(HOLD_MS + 100);
  button().onPointerUp();
  button().onClick();
  await tick();
  const held = yes;
  button().onClick(); // a screen reader, which cannot hold
  await tick();
  const once = yes;
  button().onClick();
  await tick();
  await view.end();
  assert.deepEqual({ short, tapped, held, once, twice: yes }, { short: { yes: 0, says: true }, tapped: 0, held: 1, once: 1, twice: 2 });
});

test("Undo in the words at the edge takes it back and closes them", async () => {
  let back = 0;
  const view = await mount(React.createElement(ToastHost as never, null as never));
  toast("a.png removed", () => { back += 1; });
  await tick();
  await click(find("button", "Undo"));
  const gone = !page.body.textContent.includes("a.png removed");
  toast("Settings saved");
  await tick();
  const plain = has("button", "Undo");
  await view.end();
  assert.deepEqual({ back, gone, plain }, { back: 1, gone: true, plain: false });
});

test("a choice in the settings counts only after Save", async () => {
  const sent: any[] = [];
  const model = { name: "far", model: "m", endpoint: "https://models.example/v1", remote: true, key_set: true, roles: ["fast"] };
  const view = await mount(settings({ section: "models", models: { models: [model], roles: { main: "", fast: "far" } }, onSaveModel: (next: unknown) => { sent.push(next); } }));
  const role = (): any => page.querySelector('[aria-label="Role of far"]');
  await click(role().querySelectorAll("button")[0]);
  const before = sent.length;
  await click(find("button", "Save"));
  await view.end();
  assert.deepEqual({ before, roles: sent[0]?.roles }, { before: 0, roles: ["main"] });
});

test("beside the conversation of its worker the page has no steps, and a box only for a chosen part", async () => {
  const real = globalThis.fetch;
  globalThis.fetch = (async () => new Response(new Blob(["png"], { type: "image/png" }))) as never;
  (globalThis as any).FileReader = class { result = "data:image/png;base64,cG5n"; onload = nothing; readAsDataURL(): void { setTimeout(() => this.onload(), 0); } };
  const client = { teamTalk: async () => ({ talk: null }), teamPageParts: async () => ({ parts: [{ element: "div", name: ".card", text: "Customer", x: 0, y: 0, width: 800, height: 400 }] }) };
  const board = readBoard({ ...RAW, members: [member("lead", "Lead", "waiting"), { ...(member("mail", "Mail", "working", "news") as any), page: { path: "/new", views: [{ name: "desktop", width: 1280, hash: "h1", picture_width: 1280, picture_height: 800 }] } }] }) as any;
  const pane = await mount(React.createElement(DesignView as never, { client, sessionId: "s1", run: { ...RUN, board }, member: board.members[1], now: START, doesNow: { phase: "thinks", tokens: 3, text: "The header." }, live: true, hears: true, noSandbox: false, size: "desktop", hidden: false, alone: false, besideTalk: true, onTell: async () => undefined, onClose: nothing } as never));
  await tick(20);
  const before = { box: page.querySelector("input") !== null, thinks: page.body.textContent.includes("The header.") };
  on(find(".page-shot__frame")).onClick({ clientX: 0, clientY: 0, currentTarget: { getBoundingClientRect: () => ({ left: 0, top: 0, width: 100, height: 100 }) } });
  await tick();
  const chosen = page.querySelector("input") !== null;
  await pane.end();
  globalThis.fetch = real;
  assert.deepEqual({ before, chosen }, { before: { box: false, thinks: false }, chosen: true });
});

test("the page beside the chat names what it shows, and stays while the user asks about a part of it", async () => {
  const real = globalThis.fetch;
  globalThis.fetch = (async () => new Response(new Blob(["png"], { type: "image/png" }))) as never;
  (globalThis as any).FileReader = class { result = "data:image/png;base64,cG5n"; onload = nothing; readAsDataURL(): void { setTimeout(() => this.onload(), 0); } };
  const told: unknown[] = [];
  const client = { teamTalk: async () => ({ talk: null }), teamPageParts: async () => ({ parts: [{ element: "div", name: ".card", text: "Customer", x: 0, y: 0, width: 800, height: 400 }] }) };
  const board = (path: string, hash: string): any => readBoard({ ...RAW, members: [member("lead", "Lead", "waiting"), { ...(member("mail", "Mail", "working", "news") as any), page: { path, views: hash === "" ? [] : [{ name: "desktop", width: 1280, hash, picture_width: 1280, picture_height: 800 }] } }] });
  const view = (path: string, hash: string): React.ReactElement => {
    const run = { ...RUN, board: board(path, hash) };
    return React.createElement(DesignView as never, { client, sessionId: "s1", run, member: run.board.members[1], now: START, doesNow: null, live: true, hears: true, noSandbox: false, size: "desktop", hidden: false, alone: false, besideTalk: false, onTell: async (text: string, pick: unknown) => { told.push([text, pick !== null]); }, onClose: nothing } as never);
  };
  const shows = (): string => (find("img").getAttribute("alt") as string).split(",")[0]!;
  const pane = await mount(view("/new", "h1"));
  await tick(20);
  const first = [shows(), has("span", "/new")];
  on(find(".page-shot__frame")).onClick({ clientX: 0, clientY: 0, currentTarget: { getBoundingClientRect: () => ({ left: 0, top: 0, width: 100, height: 100 }) } });
  await tick();
  const about = has("p", "About: Customer (div)");
  await pane.show(view("/sheet", "h2"));
  await tick(20);
  const held = [shows(), has(".design-view__path", "/new"), has("p", "The page changed since.")];
  await type(find("input"), "add a shadow");
  on(find("form")).onSubmit({ preventDefault: nothing });
  await tick(20);
  const after = [shows(), has(".design-view__path", "/sheet")];
  await pane.show(view("/sheet", ""));
  await tick(20);
  const over = shows();
  await pane.end();
  globalThis.fetch = real;
  assert.deepEqual({ first, about, held, told, after, over }, { first: ["/new", true], about: true, held: ["/new", true, true], told: [["add a shadow", true]], after: ["/sheet", true], over: "/sheet" });
});

test("a right click opens the menu of what is under it, and a field keeps the one of the browser", async () => {
  const picked: string[] = [];
  const ask = (label: string) => (event: any): void => openMenu(event, { label, things: [{ value: label, name: `Open ${label}` }], onPick: (value) => void picked.push(value) });
  const view = await mount(
    React.createElement("div", { onContextMenu: ask("outer") } as never,
      React.createElement("p", { onContextMenu: ask("inner") } as never, "A row"),
      React.createElement("input", { type: "text" } as never),
      React.createElement(ContextMenuHost as never)),
  );
  const right = async (target: any): Promise<boolean> => {
    let kept = true;
    on(target).onContextMenu?.({ target, currentTarget: target, clientX: 5, clientY: 5, shiftKey: false, defaultPrevented: false, preventDefault: () => { kept = false; } });
    await tick();
    return !kept;
  };
  const opened = await right(find("p"));
  const shown = has("button", "Open inner");
  await click(find("button", "Open inner"));
  const gone = !has("button", "Open inner");
  const field = leavesToBrowser({ shiftKey: false, target: find("input") }, null);
  const row = leavesToBrowser({ shiftKey: false, target: find("p") }, null);
  const shift = leavesToBrowser({ shiftKey: true, target: find("p") }, null);
  await view.end();
  assert.deepEqual({ opened, shown, gone, field, row, shift, picked }, { opened: true, shown: true, gone: true, field: true, row: false, shift: true, picked: ["inner"] });
});

test("a right click on a project of the Teams side offers to edit it, and a click still chooses it", async () => {
  const edited: number[] = [];
  const placed: number[] = [];
  const project = { id: 7, name: "Shop", folders: [], notes: "" };
  const side = { teams: [], projects: [project], place: 7, onPlace: (place: number) => void placed.push(place), onEditProject: (id: number) => void edited.push(id), openCard: null, onOpenCard: nothing, onNewTeam: nothing };
  const view = await mount(React.createElement("div", null, React.createElement(PlaceMenu as never, { side } as never), React.createElement(ContextMenuHost as never)));
  const row = async (name: string): Promise<any> => {
    await click(page.querySelector('[aria-haspopup="menu"]'));
    return page.querySelector('[role="menu"]').querySelectorAll("button").find((one: any) => one.textContent.includes(name));
  };
  const right = async (target: any): Promise<void> => {
    on(target).onContextMenu({ target, currentTarget: target, clientX: 5, clientY: 5, shiftKey: false, defaultPrevented: false, preventDefault: nothing });
    await tick();
  };
  await right(await row("Shop"));
  const stays = page.querySelector('[role="menuitemradio"]') !== null;
  await click(find("button", "Edit project"));
  const closed = page.querySelector('[role="menuitemradio"]') === null;
  await right(await row("No project"));
  const none = !has("button", "Edit project");
  await view.end();
  assert.deepEqual({ stays, closed, edited, none, placed }, { stays: true, closed: true, edited: [7], none: true, placed: [] });
});

test("the teams stand inside the general lead, fold, and a right click edits or deletes", async () => {
  const session = (id: string, title: string, more: Record<string, unknown> = {}): unknown => ({ id, title, updated_at: "u", ...more });
  const { teams } = state([
    teamRow({ id: 1, project_id: 7, name: "Lead", general: true, sessions: [session("g", "The launch")] }),
    teamRow({ id: 2, project_id: 7, name: "App", to_general: true, sessions: [session("a1", "Old page"), session("a2", "New page", { needs: "keep" })] }),
    teamRow({ id: 3, project_id: 7, name: "Alone", sessions: [session("b", "Notes")] }),
  ]);
  const did: string[] = [];
  const list = (folded: ReadonlySet<string>): React.ReactElement =>
    React.createElement("div", null,
      React.createElement(TeamGroups as never, { teams, openCard: null, onOpenCard: (id: number) => void did.push(`edit ${id}`), onDelete: (team: any) => void did.push(`delete ${team.id}`), onFold: (key: string) => void did.push(`fold ${key}`), folded, row: (one: any) => React.createElement("p", null, one.title) } as never),
      React.createElement(ContextMenuHost as never));
  const view = await mount(list(new Set()));
  const group = (name: string): any => find(`[aria-label="Team ${name}"]`);
  const inside = group("Lead").textContent.includes("New page") && !group("Lead").textContent.includes("Notes");
  const right = async (name: string): Promise<void> => {
    const target = group(name).querySelector(".project__title");
    on(target).onContextMenu({ target, currentTarget: target, clientX: 5, clientY: 5, shiftKey: false, defaultPrevented: false, preventDefault: nothing });
    await tick();
  };
  await right("App");
  await click(find("button", "Edit"));
  await right("App");
  await click(find("button", "Delete"));
  await click(find('[aria-label="Collapse Lead"]'));
  await view.show(list(new Set(["team:1"])));
  const shown = group("Lead").textContent;
  const says = has('[aria-label="Asks to keep the work"]');
  await view.show(list(new Set(["team:2"])));
  const app = { rows: group("App").querySelectorAll("li").length, says: has('[aria-label="Asks to keep the work"]'), lead: group("Lead").textContent.includes("The launch") };
  await view.end();
  assert.deepEqual({ inside, did, rows: ["New page", "Old page", "The launch", "App"].some((text) => shown.includes(text)), says, app }, { inside: true, did: ["edit 2", "delete 2", "fold team:1"], rows: false, says: true, app: { rows: 0, says: true, lead: true } });
});

test("notifications ask the browser on Save, and a refusal is said at the switch", async () => {
  const asked: boolean[] = [];
  let why = "Blocked here.";
  const view = await mount(settings({ section: "notifications", dingEnabled: true, noticesOn: false, onNotices: async (next: boolean) => { asked.push(next); return why; } }));
  on(find('[aria-label^="Show a notification"]')).onChange({ target: { checked: true } });
  await tick();
  const before = asked.length;
  await click(find("button", "Save"));
  await tick(20);
  const refused = has("p", "Blocked here.");
  why = "";
  await click(find("button", "Save"));
  await tick(20);
  const said = has("p", "Blocked here.");
  await view.end();
  assert.deepEqual({ before, refused, said, asked }, { before: 0, refused: true, said: false, asked: [true, true] });
});

test("a tab at the right opens with a click, and its cross and Delete close it", async () => {
  const file = (path: string) => ({ path, lineStart: null, lineEnd: null, project: null });
  const tabs = tabsOf("npm run dev", null, [file("plan.md"), file("prices.csv")]);
  const calls: string[] = [];
  const view = await mount(React.createElement(SideTabs, { tabs, front: "app", onPick: (tab) => calls.push(`open ${tab.name}`), onClose: (ids) => calls.push(`close ${ids.join(" and ")}`), more: null }));
  const front = find('[aria-selected="true"]').textContent;
  await click(find("button", "plan.md"));
  await click(find('[aria-label^="Close prices"]'));
  on(find("button", "App")).onKeyDown({ key: "Delete", preventDefault: () => undefined });
  await view.end();
  assert.deepEqual({ front, calls }, { front: "App", calls: ["open plan.md", "close file  prices.csv", "close app"] });
});

test("a choice opens its message in place, keeps what was changed, and sends it", async () => {
  const sent: any[] = [];
  let go: () => void = nothing;
  const board = { choices: [{ title: "Dark mode", line: "The site has none.", team: "App", teamId: 1, message: "Add a dark mode." }], reports: [] };
  const props = { board, name: "g1 1", onSend: (team: number, text: string) => { sent.push([team, text]); return new Promise<void>((done) => { go = done; }); }, onWrite: nothing, onNewTeam: nothing, onOpenReport: nothing };
  const view = await mount(React.createElement(GeneralChoices as never, props as never));
  await click(find("button", "Write to App"));
  const first = on(find("textarea")).value as string;
  await type(find("textarea"), "Add a dark mode, and a switch.");
  await view.end();
  const again = await mount(React.createElement(GeneralChoices as never, props as never));
  const back = on(find("textarea")).value as string;
  const before = sent.length;
  await on(find("form")).onSubmit({ preventDefault: nothing });
  await tick();
  const waits = has("button", "Sending");
  go();
  await tick(20);
  const closed = has("button", "Write to App");
  await again.end();
  assert.deepEqual({ first, back, before, waits, closed }, { first: "Add a dark mode.", back: "Add a dark mode, and a switch.", before: 0, waits: true, closed: true });
  assert.deepEqual(sent, [[1, "Add a dark mode, and a switch."]]);
});

test("a setting that is not saved is there again, and the list marks it", async () => {
  keep("settings notifications", null);
  const props = { section: "notifications", dingEnabled: true, noticesOn: false, onToggleDing: nothing };
  const box = (): any => find('[aria-label^="Play a short sound"]');
  const mark = (): boolean => page.querySelector('[aria-label^="Notifications: changed"]') !== null;
  const view = await mount(settings(props));
  const clean = mark();
  on(box()).onChange({ target: { checked: false } });
  await tick();
  const marked = mark();
  await view.end();
  const again = await mount(settings(props));
  const back = on(box()).checked as boolean;
  const still = mark();
  await click(find("button", "Discard"));
  const gone = mark();
  await again.end();
  assert.deepEqual({ clean, marked, back, still, gone, left: readKept("settings notifications") }, { clean: false, marked: true, back: false, still: true, gone: false, left: null });
});
