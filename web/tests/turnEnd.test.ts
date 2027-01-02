// What became of a turn's files: the line under its answer, from this page and
// after a reload.

import test from "node:test";
import assert from "node:assert/strict";

import { storedFlow, turnEnd } from "../src/turnEnd.ts";
import type { TurnEndInput } from "../src/turnEnd.ts";
import type { KeptData, TurnFlow } from "../src/types.ts";

const KEPT: KeptData = { size: ["3 files", "35 packages"], commit: true, undo: true };

function flow(outcome: string, more: Partial<TurnFlow> = {}): TurnFlow {
  return { flow: "try_first", outcome, ...more };
}

function end(input: Partial<TurnEndInput>) {
  return turnEnd({ changes: 0, ...input });
}

test("stored flow: every field is read, and only what the server can mean", () => {
  const full = { flow: "try_first", outcome: "kept", kept: 2, check: "exit 0", steps: 4, undone: true };
  assert.deepEqual(storedFlow({ flow: full }), full);
  assert.deepEqual(storedFlow({ flow: { flow: "plan_first", outcome: "", kept: 0, steps: 0 } }), { flow: "plan_first", outcome: "", kept: 0, steps: 0 });
  assert.deepEqual(storedFlow({ flow: { flow: "try_first", outcome: "kept", kept: -1, check: 3, steps: "4", undone: "yes" } }), { flow: "try_first", outcome: "kept" });
  for (const bad of [undefined, null, {}, { flow: null }, { flow: "try_first" }, { flow: { flow: "other", outcome: "kept" } }, { flow: { flow: "try_first" } }]) {
    assert.equal(storedFlow(bad), undefined);
  }
});

test("the app of a turn: Start it stands beside Undo and Commit, or alone, and not after an undo", () => {
  const start = { command: "npm run dev", port: 3000 };
  assert.deepEqual(storedFlow({ flow: { flow: "auto", outcome: "kept", start: { command: "npm run dev", port: 3000 } } }), { flow: "auto", outcome: "kept", start });
  assert.deepEqual(end({ kept: KEPT, changes: 3, start }), { kind: "kept", text: "Kept in your project", commit: true, undo: true, start });
  assert.deepEqual(end({ start }), { kind: "ready", text: "The app can be started", commit: false, undo: false, start });
  assert.equal(end({ flow: flow("kept", { undone: true }), changes: 3, start })?.start, undefined);
  assert.equal(end({ flow: flow("dropped"), start })?.start, undefined);
});

test("Auto ends like Try first, and a stop at the plan has no line of its own", () => {
  assert.equal(end({ flow: { flow: "auto", outcome: "dropped" } })?.kind, "dropped");
  assert.equal(end({ flow: { flow: "auto", outcome: "stopped" }, atPlan: true }), null);
  assert.equal(end({ atPlan: true, changes: 1 })?.kind, "changed");
});

test("kept in this page: Undo, and Commit only in a git repository", () => {
  assert.deepEqual(end({ kept: KEPT, changes: 3 }), { kind: "kept", text: "Kept in your project", commit: true, undo: true });
  assert.equal(end({ kept: { ...KEPT, commit: false }, changes: 3 })?.commit, false);
  assert.equal(end({ kept: KEPT, changes: 0 })?.undo, false, "without a recorded change there is nothing to take back");
  // The page knows more than the stored end that comes later.
  assert.equal(end({ kept: KEPT, flow: flow("kept", { kept: 3 }), changes: 3 })?.commit, true);
  assert.equal(end({ kept: { ...KEPT, size: [] } }), null);
});

test("kept after a reload: the same words, and never Commit", () => {
  assert.deepEqual(end({ flow: flow("kept", { kept: 1 }), changes: 1 }), { kind: "kept", text: "Kept in your project", commit: false, undo: true });
  assert.equal(end({ flow: flow("kept"), changes: 0 })?.undo, false);
});

test("kept: the line says where, now and after a reload", () => {
  const folder = "~/shop";
  assert.equal(end({ kept: KEPT, folder, changes: 3 })?.text, "Kept in ~/shop");
  assert.equal(end({ flow: flow("kept", { kept: 1 }), folder, changes: 1 })?.text, "Kept in ~/shop");
  assert.equal(end({ kept: KEPT, folder: "", changes: 3 })?.text, "Kept in your project");
});

test("a paused team does not say that its work is lost", () => {
  assert.match(end({ flow: flow("stopped"), teamPaused: true })?.text ?? "", /team paused here and kept its work/);
});

test("dropped and stopped: nothing was kept", () => {
  assert.deepEqual(end({ flow: flow("dropped") }), { kind: "dropped", text: "Nothing was kept. The project is unchanged.", commit: false, undo: false });
  assert.deepEqual(end({ flow: flow("stopped") }), { kind: "dropped", text: "The turn stopped. Nothing was kept. The project is unchanged.", commit: false, undo: false });
  assert.deepEqual(end({ decision: "reject" }), { kind: "dropped", text: "Nothing was kept. The project is unchanged.", commit: false, undo: false });
  // A change that was approved on its own stays, so it can be undone.
  assert.deepEqual(end({ flow: flow("dropped"), changes: 1 }), { kind: "dropped", text: "Nothing else was kept. What you approved earlier stays.", commit: false, undo: true });
  // Nobody knows what a command on the user's machine changed.
  assert.equal(end({ flow: flow("dropped"), onMachine: true })?.text, "Nothing was kept. What ran on your machine stays.");
  assert.equal(end({ decision: "change" }), null, "the turn goes on");
});

test("undone: as before only when no path was left alone", () => {
  const before = { flow: flow("kept", { kept: 3 }), kept: KEPT, changes: 3 };
  assert.deepEqual(end({ ...before, pageUndo: { skipped: 0 } }), { kind: "undone", text: "Undone. The project is as it was before.", commit: false, undo: false });
  assert.deepEqual(end({ ...before, pageUndo: { skipped: 1 } }), { kind: "undone", text: "Undone, but 1 path was left as it is.", commit: false, undo: true });
  assert.deepEqual(end({ ...before, pageUndo: { skipped: 4 } }), { kind: "undone", text: "Undone, but 4 paths were left as they are.", commit: false, undo: true });
  // The stored end does not say what was left alone, so neither does the line.
  assert.deepEqual(end({ flow: flow("kept", { kept: 3, undone: true }), changes: 3 }), { kind: "undone", text: "Undone.", commit: false, undo: false });
  assert.equal(end({ flow: flow("kept", { undone: true }), kept: KEPT, changes: 3 })?.kind, "undone", "an undo is newer than the yes");
});

test("a turn that wrote at once, and one without changes", () => {
  assert.deepEqual(end({ flow: { flow: "plan_first", outcome: "finished" }, changes: 2 }), { kind: "changed", text: "Changed in your project", commit: false, undo: true });
  assert.equal(end({}), null);
  assert.equal(end({ flow: flow("no changes") }), null);
});

test("nothing was kept and it is still there: the same line, and it can come back", () => {
  const LINE = { kind: "dropped", text: "Nothing was kept. The project is unchanged.", commit: false, undo: false, bring: true };
  assert.deepEqual(end({ flow: flow("dropped"), bringBack: true }), LINE);
  assert.deepEqual(end({ decision: "reject", bringBack: true }), LINE);
  assert.deepEqual(end({ bringBack: true }), LINE, "also when no end is stored");
  assert.equal(end({ flow: flow("dropped"), changes: 1, bringBack: true })?.undo, true);
  assert.equal(end({ flow: flow("dropped"), bringBack: false })?.bring, undefined);
  // The last end of a turn counts: it was kept after it came back.
  assert.equal(end({ flow: flow("kept", { kept: 2 }), bringBack: true })?.bring, undefined);
});
