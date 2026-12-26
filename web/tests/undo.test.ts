// The undo of a turn: the reader of its answer, the steps of the dialog, and
// what the page says about the last turn.

import test from "node:test";
import assert from "node:assert/strict";

import { readFileChanges } from "../src/diff.ts";
import { UNDO_START, asksFirst, lastTurn, changedTurnSeq, lastTurnSeq, ofLastTurn, readUndoAnswer, undoAgreed, undoErrorText, undoReducer } from "../src/undo.ts";
import type { UndoAnswer } from "../src/undo.ts";
import type { ReviewedQuestion } from "../src/live.ts";
import type { Decision, SessionDetail } from "../src/types.ts";

const EMPTY = { undone: false, changed: [], restored: [], removed: [], already: [], skipped: [], not_covered: "undo covers files" };

function answer(more: Record<string, unknown>): UndoAnswer {
  const read = readUndoAnswer({ ...EMPTY, ...more });
  assert.ok(read !== null);
  return read;
}

test("readUndoAnswer reads every list of the server", () => {
  assert.deepEqual(
    readUndoAnswer({
      undone: true,
      changed: [],
      restored: ["a.js"],
      removed: [{ path: "node_modules", files: 601 }, { path: "b.js" }],
      already: ["c.js"],
      skipped: [{ path: "d.bin", reason: "too large" }],
      not_covered: "undo covers files",
    }),
    {
      undone: true,
      nothing: false,
      changed: [],
      restored: ["a.js"],
      removed: [{ path: "node_modules", files: 601 }, { path: "b.js", files: 0 }],
      already: ["c.js"],
      skipped: [{ path: "d.bin", reason: "too large" }],
      notCovered: "undo covers files",
    },
  );
  assert.equal(answer({ nothing: true }).nothing, true);
  assert.deepEqual(answer({ changed: [{ path: "x", folder: true }, { path: "y", folder: false }] }).changed, [
    { path: "x", folder: true },
    { path: "y", folder: false },
  ]);
});

test("readUndoAnswer refuses what could hide a file", () => {
  const { skipped: _skipped, ...without } = EMPTY;
  for (const bad of [null, 1, "x", [], {}, without, { ...EMPTY, undone: "yes" }, { ...EMPTY, restored: [1] }, { ...EMPTY, skipped: [{ reason: "x" }] }, { ...EMPTY, removed: null }]) {
    assert.equal(readUndoAnswer(bad), null, JSON.stringify(bad));
  }
});

test("the dialog asks first, then about changed files, then shows the result", () => {
  assert.equal(undoAgreed(UNDO_START), undefined, "the first call lets the server ask");
  let state = undoReducer(UNDO_START, { type: "send" });
  assert.equal(state.busy, true);
  const asks = answer({ changed: [{ path: "a.js", folder: false }, { path: "b.js", folder: false }] });
  assert.equal(asksFirst(asks), true);
  state = undoReducer(state, { type: "answer", answer: asks });
  assert.deepEqual([state.step, state.busy, state.picked], ["changed", false, []]);
  assert.deepEqual(undoAgreed(state), [], "an empty list is an answer too");
  state = undoReducer(state, { type: "pick", path: "a.js" });
  state = undoReducer(state, { type: "pick", path: "b.js" });
  state = undoReducer(state, { type: "pick", path: "a.js" });
  assert.deepEqual(undoAgreed(state), ["b.js"]);
  state = undoReducer(state, { type: "send" });
  assert.deepEqual(undoReducer(state, { type: "pick", path: "a.js" }).picked, ["b.js"], "nothing changes while it runs");
  const failed = undoReducer(state, { type: "fail", error: "no" });
  assert.deepEqual([failed.step, failed.busy, failed.error, failed.picked], ["changed", false, "no", ["b.js"]]);
  state = undoReducer(failed, { type: "answer", answer: answer({ undone: true, restored: ["b.js"], skipped: [{ path: "a.js", reason: "changed since" }] }) });
  assert.deepEqual([state.step, state.error], ["done", ""]);
  assert.equal(undoReducer(UNDO_START, { type: "answer", answer: answer({ nothing: true }) }).step, "done");
});

test("an error says only what is known about the files", () => {
  assert.match(undoErrorText({ status: 409, message: "a turn is running" }), /turn is running.*nothing was undone/i);
  assert.match(undoErrorText({ status: 404, message: "turn not found" }), /^Nothing was undone: turn not found\.$/);
  for (const status of [405, 501]) {
    assert.match(undoErrorText({ status, message: "x" }), /cannot undo from the page\. Nothing was undone/);
  }
  assert.match(undoErrorText({ status: 500, message: "the undo stopped after 3 files; the rest stays as it is" }), /stopped after 3 files; the rest stays as it is\. Look at the files/);
  for (const unknown of [{ status: 0, message: "Could not reach the server" }, new Error("x"), null, undefined]) {
    assert.match(undoErrorText(unknown), /not known what was undone/);
    assert.doesNotMatch(undoErrorText(unknown), /nothing was undone/i);
  }
});

const CHANGES = [
  { seq: 5, path: "old.js", existed: true, diff: "+a" },
  { seq: 22, path: "new.js", existed: true, diff: "+b" },
];

function session(flow: Record<string, unknown> | undefined, changes: readonly unknown[] = CHANGES, messages: readonly unknown[] = []): SessionDetail {
  return {
    id: "s",
    title: "t",
    messages: [{ seq: 1, role: "user", content: "a" }, { seq: 20, role: "user", content: "b" }, ...messages],
    turns: [{ user_seq: 1, flow: { flow: "try_first", outcome: "kept", kept: 1 } }, { user_seq: 20, ...(flow !== undefined ? { flow } : {}) }],
    file_changes: changes,
  } as unknown as SessionDetail;
}

function turnOf(detail: SessionDetail, more: { reviewed?: ReviewedQuestion; kept?: never; turnActive?: boolean } | Record<string, unknown> = {}): "kept" | "gone" | null {
  return lastTurn({ session: detail, changes: readFileChanges(detail.file_changes), ...more });
}

function reviewed(decision: Decision | null): ReviewedQuestion {
  return { question: { question_id: "q", kind: "keep_files", title: "", detail: "", choices: [] }, decision };
}

test("the last turn is the one after the last user message", () => {
  assert.equal(lastTurnSeq(session(undefined)), 20);
  assert.equal(lastTurnSeq({ messages: [{ seq: 3, role: "user" }, { seq: 4, role: "assistant" }] } as never), 3);
  assert.equal(lastTurnSeq(null), null);
  assert.deepEqual(ofLastTurn(readFileChanges(CHANGES), 20).map((change) => change.path), ["new.js"]);
  assert.deepEqual(ofLastTurn(readFileChanges([{ path: "no-seq.js" }]), 20), []);
});

test("the last turn that changed files", () => {
  const of = (changes: readonly unknown[]): number | null => changedTurnSeq(session(undefined, changes), readFileChanges(changes));
  assert.equal(of(CHANGES), 20);
  assert.equal(of(CHANGES.slice(0, 1)), 1, "the last turn changed none");
  assert.equal(of([]), null);
  assert.equal(of([{ path: "no-seq.js" }]), null);
});

test("lastTurn says what is in the project after a reload", () => {
  const before = CHANGES.slice(0, 1);
  assert.equal(turnOf(session({ flow: "try_first", outcome: "kept", kept: 1 })), "kept");
  assert.equal(turnOf(session({ flow: "plan_first", outcome: "finished" })), "kept", "a plan-first turn wrote files");
  assert.equal(turnOf(session({ flow: "plan_first", outcome: "finished" }, before)), null, "it wrote none");
  assert.equal(turnOf(session({ flow: "try_first", outcome: "dropped", kept: 0 }, before)), "gone");
  assert.equal(turnOf(session({ flow: "try_first", outcome: "stopped", kept: 0 }, before)), "gone");
  assert.equal(turnOf(session({ flow: "try_first", outcome: "no changes", kept: 0 }, before)), null);
  assert.equal(turnOf(session({ flow: "try_first", outcome: "kept", kept: 1, undone: true }, before)), "gone");
  const note = [{ seq: 30, role: "system", content: "Changes of this turn: undone. Removed: new.js." }];
  assert.equal(turnOf(session({ flow: "plan_first", outcome: "finished" }, before, note)), "gone");
  assert.equal(turnOf(session({ flow: "plan_first", outcome: "finished" }, CHANGES, note)), "kept", "a part of it is still there");
  assert.equal(turnOf(session(undefined, before)), null);
});

test("the answer given in this page counts before the session is loaded again", () => {
  const before = CHANGES.slice(0, 1);
  assert.equal(turnOf(session(undefined, before), { reviewed: reviewed("approve") }), "kept");
  assert.equal(turnOf(session(undefined, before), { reviewed: reviewed("keep_some") }), "kept");
  assert.equal(turnOf(session(undefined, before), { kept: { size: ["3 files"], commit: true, undo: true } }), "kept");
  // The stored turns are older than this no.
  assert.equal(turnOf(session({ flow: "try_first", outcome: "kept", kept: 1 }), { reviewed: reviewed("reject") }), "gone");
  assert.equal(turnOf(session({ flow: "try_first", outcome: "kept", kept: 1, undone: true }, before), { reviewed: reviewed("approve") }), "gone");
  for (const decision of ["change", "continue", null] as const) {
    assert.equal(turnOf(session(undefined, before), { reviewed: reviewed(decision) }), null, String(decision));
  }
  assert.equal(turnOf(session({ flow: "try_first", outcome: "kept", kept: 1 }), { turnActive: true }), null, "the stored turns are earlier ones");
});
