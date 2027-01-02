// The numbers and words of the steps of a turn: the lines of each edit, the
// times, the line over the steps and the list itself.

import test from "node:test";
import assert from "node:assert/strict";

import type { LiveAgent } from "../src/agents.ts";
import { actionVerb, buildAnswerView } from "../src/answerView.ts";
import type { FileChangeLike, WorkRow } from "../src/answerView.ts";
import { buildConversation } from "../src/conversation.ts";
import { foldedLabel, isAgentItem, isWorkGroup, stepCount, stepItems, stepParts } from "../src/transcript.ts";
import type { SessionAction, SessionDetail } from "../src/types.ts";
import { changedPaths, stepsLine, turnTime, workingLine } from "../src/workSummary.ts";
import { loadJSON } from "./v071/fixtures.ts";

function action(seq: number, tool: string, target: string, more: Partial<SessionAction> = {}): SessionAction {
  const path = tool === "run_shell" ? {} : { path: target };
  return { seq, tool, kind: "k", decision: "allow", is_error: false, duration_ms: 5, output: "", command: target, target, call_id: `c${seq}`, ...path, ...more } as SessionAction;
}

function rows(actions: readonly SessionAction[], fileChanges: readonly FileChangeLike[] = []): readonly WorkRow[] {
  return buildAnswerView({ actions, turnActive: false, outcome: { status: "finished" }, fileChanges }).rows;
}

test("each edit has its own lines, not the total of the file", () => {
  const edits = [action(1, "write_file", "a.ts", { added: 14, removed: 0 }), action(2, "edit_file", "a.ts", { added: 1, removed: 1 })];
  const total: FileChangeLike = { path: "a.ts", added: 15, removed: 1, diff: "+total" };
  assert.deepEqual(rows(edits, [total]).map((row) => [row.added, row.removed, row.diff]), [[14, 0, undefined], [1, 1, undefined]]);
});

test("an edit whose lines nobody recorded shows none", () => {
  const [row] = rows([action(1, "edit_file", "a.ts")], [{ path: "a.ts", added: 9, removed: 3, diff: "+x" }]);
  assert.deepEqual([row?.added, row?.removed, row?.diff], [undefined, undefined, undefined]);
  assert.equal(rows([action(1, "run_shell", "make", { added: 3, removed: 1 })])[0]?.added, undefined, "only an edit has lines");
});

test("an edit opens its own diff only when the recorded change is that edit", () => {
  const edits = [action(1, "edit_file", "a.ts", { added: 2, removed: 0 }), action(2, "edit_file", "a.ts", { added: 1, removed: 1 })];
  const own: readonly FileChangeLike[] = [{ path: "a.ts", added: 2, removed: 0, diff: "+one" }, { path: "a.ts", added: 1, removed: 1, diff: "+two" }];
  assert.deepEqual(rows(edits, own).map((row) => row.diff), ["+one", "+two"]);
  const other = [own[0] as FileChangeLike, { path: "a.ts", added: 3, removed: 1, diff: "+all" }];
  assert.deepEqual(rows(edits, other).map((row) => row.diff), ["+one", undefined]);
  // A failed edit changed nothing.
  const failed = [action(1, "edit_file", "a.ts", { is_error: true, output: "no match" }), action(2, "edit_file", "a.ts", { added: 2, removed: 0 })];
  assert.deepEqual(rows(failed, own.slice(0, 1)).map((row) => row.diff), [undefined, "+one"]);
});

test("a live edit has the same lines as the stored one", () => {
  const live = buildAnswerView({
    liveActivity: [{ id: "c1", tool: "edit_file", summary: "a.ts", target: "a.ts", path: "a.ts", status: "ok", reason: null, added: 4, removed: 1 }],
    turnActive: true,
    outcome: null,
  }).rows[0];
  const stored = rows([action(1, "edit_file", "a.ts", { added: 4, removed: 1 })])[0];
  assert.deepEqual([live?.added, live?.removed], [stored?.added, stored?.removed]);
});

test("no time is shown when none was measured", () => {
  for (const none of [null, 0, -1, Number.NaN]) {
    assert.equal(turnTime(none), "");
  }
  assert.equal(turnTime(300), "under 1 s");
  assert.equal(turnTime(14_200), "14 s");
  assert.equal(turnTime(59_700), "1 min 0 s");
  assert.equal(turnTime(125_000), "2 min 5 s");
});

const command = (place?: "sealed" | "network" | "host", more: Partial<SessionAction> = {}): SessionAction =>
  action(1, "run_shell", "npm test", { exit_code: 0, ...(place !== undefined ? { place } : {}), ...more });

test("the folded line says where the steps ran, and only what is known", () => {
  const line = (actions: readonly SessionAction[], facts: { tryFirst?: boolean | null; noSandbox?: boolean } = {}) =>
    stepsLine({ steps: 7, rows: rows(actions), ...facts });
  assert.deepEqual(line([command("sealed"), command("network")], { tryFirst: true }), { text: "7 steps in a sealed copy", warn: false });
  assert.deepEqual(line([command("sealed"), command("host")], { tryFirst: true }), { text: "7 steps, 1 on your machine", warn: true });
  assert.deepEqual(line([command("host")], { tryFirst: true, noSandbox: true }), { text: "7 steps on your machine", warn: false });
  // A row from before the place was stored.
  assert.deepEqual(line([command("sealed"), command()], { tryFirst: true }), { text: "7 steps", warn: false });
  assert.equal(line([command("sealed")]).text, "7 steps", "nobody knows that it worked in a copy");
  assert.equal(line([command("sealed")], { tryFirst: false }).text, "7 steps");
  // A refused command ran nowhere.
  assert.equal(line([command("sealed"), command(undefined, { decision: "deny" })], { tryFirst: true }).text, "7 steps in a sealed copy");
  assert.equal(stepsLine({ steps: 1, rows: [], tryFirst: true }).text, "1 step in a sealed copy");
});

test("the line of a running turn says where it works", () => {
  const sealed = rows([command("sealed")]);
  assert.equal(workingLine({ rows: sealed, tryFirst: true }).text, "Working in a sealed copy");
  assert.deepEqual(workingLine({ rows: rows([command("host")]), tryFirst: true }), { text: "Working in a sealed copy, 1 step on your machine", warn: true });
  assert.equal(workingLine({ rows: sealed, tryFirst: false }).text, "Working in your project");
  assert.equal(workingLine({ rows: sealed, noSandbox: true }).text, "Working on your machine");
  assert.equal(workingLine({ rows: [], tryFirst: null }).text, "Working");
  assert.equal(actionVerb("run", true), "Running");
  assert.equal(actionVerb("run"), "Ran");
});

function agent(id: string, callId: string): LiveAgent {
  return { id, callId, name: id, task: "look", status: "done" } as LiveAgent;
}

test("the list: reads are one step, so are the agents of a call, an open question is no step", () => {
  const list = rows([
    action(1, "read_file", "a.ts"), action(2, "read_file", "b.ts"),
    action(3, "scout", "two tasks"), action(4, "run_shell", "make"),
  ]);
  const waiting: WorkRow = { ...(list[3] as WorkRow), id: "w", callId: "w", status: "waiting" };
  const said: WorkRow = { ...(list[3] as WorkRow), id: "n", narration: true };
  const items = stepItems([...list, waiting, said], [agent("a1", "c3"), agent("a2", "c3"), agent("a3", "gone")]);
  assert.deepEqual(items.map((item) => (isAgentItem(item) ? item.agents.map((one) => one.id).join("+") : isWorkGroup(item) ? item.label : item.id)), ["Read 2 files", "a1+a2", "action-4", "n", "a3"]);
  assert.equal(stepCount(items), 4, "what the model said is no step");
  // A step that the plan gate refused stays, with its reason.
  assert.equal(stepItems([{ ...waiting, reason: "no plan yet" }]).length, 1);
});

test("the steps of a worker stand below its words, and only the newest stay open", () => {
  const list = rows([
    action(1, "write_file", "a.html"), action(2, "edit_file", "a.html"), action(3, "edit_file", "a.html"), action(4, "see_page", ""), action(5, "see_page", ""), action(6, "run_shell", "make", { is_error: true, exit_code: 1 }),
  ]);
  const said = (id: string): WorkRow => ({ ...(list[0] as WorkRow), id, target: id, narration: true });
  const items = stepItems([list[0] as WorkRow, said("one"), ...list.slice(1), said("two"), ...list.slice(1)]);
  const shape = (live: boolean): readonly unknown[] => stepParts(items, live).map((part) => [part.said?.target ?? "", part.folded.length, part.shown.length]);
  assert.deepEqual(shape(true), [["", 0, 1], ["one", 5, 0], ["two", 0, 5]], "one step alone is not folded");
  assert.deepEqual(shape(false), [["", 0, 1], ["one", 5, 0], ["two", 5, 0]]);
  assert.equal(foldedLabel(stepItems(list.slice(1))), "Edited 1 file, ran 1 command, looked at its page 2 times, 1 did not work");
});

test("a web search shows its words on a line of its own, live and stored", () => {
  const stored = rows([action(1, "web_search", "go slices"), action(2, "web_search", "go maps")]);
  assert.deepEqual(stepItems(stored).map((item) => (isWorkGroup(item) || isAgentItem(item) ? "" : `${item.verb} ${item.target}`)), ["Searched the web go slices", "Searched the web go maps"]);
  assert.equal(actionVerb("web", true), "Searching the web");
});

test("a stored turn: its paths once, and that something ran on the machine", () => {
  assert.deepEqual(changedPaths([{ path: "./a.ts" }, { path: "a.ts" }, { path: "b.ts" }, { path: " " }]), ["a.ts", "b.ts"]);
  const session = loadJSON<SessionDetail>("build-detail.json");
  const [turn] = buildConversation({ session: { ...session, actions: [command("host", { seq: 3 })] }, turnActive: false, now: 0 });
  assert.equal(turn?.onMachine, true);
  assert.equal(turn?.tryFirst, undefined);
});

test("a turn that only searched the web says how often", () => {
  const line = (list: readonly WorkRow[]): string => stepsLine({ steps: list.length, rows: list, tryFirst: null }).text;
  const search = (seq: number): SessionAction => action(seq, "web_search", `words ${seq}`);
  assert.equal(line(rows([search(1), search(2)])), "2 searches");
  assert.equal(line(rows([search(1)])), "1 search");
  const refused = rows([{ ...search(2), decision: "denied", is_error: true }]);
  assert.equal(refused[0]?.verb, "Tried to search the web");
  assert.equal(line([...rows([search(1)]), ...refused]), "1 search", "a refused search does not count");
  assert.equal(line(refused), "1 step");
  const said: WorkRow = { ...(rows([search(1)])[0] as WorkRow), kind: "other", narration: true };
  assert.equal(line([...rows([search(1)]), said]), "1 search", "what the model said does not count");
  assert.match(line(rows([search(1), action(2, "read_file", "a.ts")])), /^2 steps/);
});

test("the look of a designer at its page has words, not the name of the tool", () => {
  const look = action(1, "see_page", "see_page", { path: "" });
  assert.deepEqual(rows([look, { ...look, seq: 2, is_error: true }]).map((row) => [row.description, row.target]), [["Looked at its page", ""], ["Tried to look at its page", ""]]);
});

test("the steps that start sub-agents and wait for them have words, not tool names", () => {
  const spawn = action(1, "agent_spawn", "slugs", { path: "" });
  const wait = action(2, "agent_wait", "", { path: "" });
  assert.deepEqual(rows([spawn, wait]).map((row) => [row.description, row.target]), [["Started a sub-agent", "slugs"], ["Waited for the sub-agents", ""]]);
  assert.equal(rows([{ ...spawn, is_error: true }])[0]?.description, undefined, "one that did not start is not called started");
});
