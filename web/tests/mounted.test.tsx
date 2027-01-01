// The team pages with typing, clicks and late answers, on the small DOM of fakeDom.ts.
import { click, find, has, on, page, tick, type } from "./fakeDom";
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { createRoot } from "react-dom/client";

import { ApiError } from "../src/api";
import { Composer } from "../src/components/Composer";
import { ProjectPage } from "../src/components/ProjectPage";
import { SettingsPage } from "../src/components/SettingsPage";
import { TeamCardPage } from "../src/components/TeamCard";
import { TeamNew } from "../src/components/TeamNew";
import { TeamWork } from "../src/components/TeamWork";
import { TeamRunCard } from "../src/components/TeamRun";
import { readBoard } from "../src/teamBoard";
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
  React.createElement(TeamCardPage as never, { client: {}, state: state([]), projects: [SHOP], models: [], place: 0, team: null, draft: null, sidebarOpen: false, onSaved: nothing, onChanged: nothing, onLost: nothing, onDeleted: nothing, onCopied: nothing, onPlace: nothing, onPickFolder: nothing, onStart: nothing, onOpenServers: nothing, onClose: nothing, ...props } as never);

test("a typed change of a saved card is sent", async () => {
  const sent: any[] = [];
  const client = { changeTeam: async (_id: number, change: any) => { sent.push(change); return teamRow({ card: change.card, updated_at: "a2" }); } };
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client, state: teams, team: teams.teams[0] }));
  await type(find('textarea[placeholder="What is its job?"]'), "Writes all of it");
  await tick(700);
  assert.equal(sent[0]?.card.workers[0].role, "Writes all of it");
  await view.end();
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

test("a project that is chosen keeps the text that was typed before and since", async () => {
  let answer: () => void = nothing;
  const client = { changeTeam: (_id: number, change: any) => new Promise((done) => { answer = () => done(teamRow({ project_id: change.project_id, card: change.card ?? CARD, updated_at: "a2" })); }) };
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client, state: teams, team: teams.teams[0] }));
  const goal = (): any => find('textarea[placeholder="What is done when the team is done?"]');
  await click(find('button[aria-haspopup="menu"]', "No project"));
  await click(find('button[role="menuitemradio"]', "Shop"));
  await type(goal(), "Build the shop with a search and a filter.");
  answer();
  await tick();
  const text = goal().value as string;
  await view.end();
  assert.equal(text, "Build the shop with a search and a filter.");
});

test("a project that is chosen keeps changes that cannot be saved yet", async () => {
  const client = { changeTeam: async (_id: number, change: any) => teamRow({ project_id: change.project_id, card: change.card ?? CARD, updated_at: "a2" }) };
  const teams = state([teamRow()]);
  const view = await mount(cardPage({ client, state: teams, team: teams.teams[0] }));
  await type(find('textarea[placeholder="What is its job?"]'), "A long new job for this worker");
  await type(find('input[placeholder="API"]'), ""); // the name comes last
  await tick(700);
  await click(find('button[aria-haspopup="menu"]', "No project"));
  await click(find('button[role="menuitemradio"]', "Shop"));
  const text = find('textarea[placeholder="What is its job?"]').value as string;
  await view.end();
  assert.equal(text, "A long new job for this worker");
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

/** A project page on a server that remembers what it was asked. */
async function projectPage(detail: Record<string, unknown>, refuses = false): Promise<{ readonly calls: string[]; readonly name: () => string; readonly end: () => Promise<void> }> {
  const calls: string[] = [];
  const project = { ...SHOP, folder: "" };
  const client = {
    getProject: async () => ({ project, files: [], sessions: [], tokens: 0, ...detail }),
    changeProject: async () => { calls.push("change"); return project; },
    deleteProject: async () => {
      calls.push("delete");
      if (refuses) {
        throw new ApiError("conflict", "It has teams.", 409);
      }
    },
  };
  const view = await mount(React.createElement(ProjectPage as never, { client, open: { id: 7, folder: "" }, projects: [], live: new Map(), stamp: 0, sidebarOpen: true, onOpenSidebar: nothing, onCreated: nothing, onOpenProject: nothing, onChanged: nothing, onDeleted: () => calls.push("gone"), onOpenSession: nothing, onStart: nothing, onPickFolder: nothing, onMove: nothing, onClose: nothing } as never));
  const field = (): any => find('input[placeholder="Name of the project"]');
  await type(field(), "");
  on(field()).onBlur({ relatedTarget: null });
  await tick(20);
  return { calls, name: () => on(field()).value, end: view.end };
}

test("a project whose name is made empty goes when nothing is in it", async () => {
  const view = await projectPage({});
  assert.deepEqual(view.calls, ["delete", "gone"]);
  await view.end();
});

test("a project with something in it gets its name back", async () => {
  for (const detail of [{ sessions: [{ id: "s1" }] }, { files: [{ id: 1, name: "a.txt", size: 1, use: "always", pdf: false }] }, { project: { ...SHOP, folder: "/work/shop" } }, { project: { ...SHOP, folder: "", notes: ["A note."] } }]) {
    const view = await projectPage(detail);
    assert.deepEqual(view.calls, [], JSON.stringify(detail));
    assert.equal(view.name(), "Shop");
    await view.end();
  }
  const teams = await projectPage({}, true);
  assert.deepEqual(teams.calls, ["delete"]);
  assert.equal(teams.name(), "Shop");
  await teams.end();
});

test("a sent message is not in the next box, and an unsent one is", async () => {
  const stored = new Map<string, string>();
  const storage = { getItem: (name: string) => stored.get(name) ?? null, setItem: (name: string, text: string) => void stored.set(name, text), removeItem: (name: string) => void stored.delete(name) };
  const models = [{ name: "near", model: "near", remote: false, status: "online" }];
  let replace: () => void = nothing;
  const box = (key: string): React.ReactElement => React.createElement(Composer as never, { key, bootstrap: { models }, models, disabled: false, active: false, stopping: false, approvalMode: "ask", onApprovalChange: nothing, onSend: () => replace(), onStop: nothing, storage } as never);
  const holder = page.createElement("div");
  page.body.appendChild(holder);
  const root = createRoot(holder as never);
  root.render(box("one"));
  await tick();
  await type(find("textarea"), "Build it");
  root.render(box("two"));
  await tick();
  assert.equal(on(find("textarea")).value, "Build it");
  replace = () => root.render(box("three"));
  await click(find("button.composer__send"));
  assert.equal(on(find("textarea")).value, "");
  root.unmount();
  await tick();
  page.body.removeChild(holder);
});

test("the work of the messages before is one click away, and the choice stays for the tab", async () => {
  const stored = new Map<string, string>();
  const storage = { getItem: (name: string) => stored.get(name) ?? null, setItem: (name: string, text: string) => void stored.set(name, text), removeItem: (name: string) => void stored.delete(name) };
  const old = { ...RUN, turn: 1, live: false, endedAt: START + 60_000, board: readBoard({ ...RAW, line: { ...RAW.line, state: "over" } }) };
  const newest = { ...RUN, turn: 2, userSeq: 5 };
  const messages = [{ seq: 1, role: "user", content: "Look at the market" }, { seq: 5, role: "user", content: "Build the best app" }];
  const props = { run: newest, runs: [old, newest], messages, storage };
  const alone = await mount(work({ storage }));
  const choice = has("button", "All");
  await alone.end();
  const view = await mount(work(props));
  const before = has('[title="Look at the market"]');
  await click(find("button", "All"));
  const all = has('[title="Look at the market"]');
  await view.end();
  const again = await mount(work(props));
  const kept = has('[title="Look at the market"]');
  await click(find("button", "Last message"));
  const last = has('[title="Look at the market"]');
  await again.end();
  assert.deepEqual({ choice, before, all, kept, last }, { choice: false, before: false, all: true, kept: true, last: false });
});
