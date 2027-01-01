// The page's side of the shell sandbox: the two questions and the folder rows.

import test from "node:test";
import assert from "node:assert/strict";

import { answerLabel, answerRequest, groupNumbers, keepReviewDraft, onSelection, reviewDraft, selectExtra, selectedExtras } from "../src/answer.ts";
import { changeSummary, mergeLiveFileChanges, readFileChanges, splitDiffs } from "../src/diff.ts";
import { buildConversation } from "../src/conversation.ts";
import type { TurnView } from "../src/conversation.ts";
import { attachActiveTurn, createLiveState, healPendingQuestion, readQuestion, reduceLive } from "../src/live.ts";
import { runningTurnViews } from "../src/turns.ts";
import type { ActiveTurn, Question, SessionDetail } from "../src/types.ts";
import { loadJSON } from "./v071/fixtures.ts";

const KEEP = readQuestion({
  question_id: "q1",
  kind: "keep_files",
  title: "Keep these files?",
  detail: "dist/a.js",
  choices: [
    { label: "Yes", decision: "approve" },
    { label: "Keep some", decision: "keep_some" },
    { label: "No", decision: "reject" },
  ],
  options: ["dist", "node_modules", "src"],
}) as Question;

test("a keep_files question keeps its groups and all three choices", () => {
  assert.deepEqual(KEEP.options, ["dist", "node_modules", "src"]);
  assert.deepEqual(KEEP.choices.map((choice) => choice.decision), ["approve", "keep_some", "reject"]);
});

test("the group numbers are sent with keep_some only", () => {
  const numbers = groupNumbers([true, false, true]);
  assert.equal(numbers, "1,3");
  assert.equal(groupNumbers([false, false]), "");
  assert.deepEqual(answerRequest(KEEP, "keep_some", numbers), { question_id: "q1", decision: "keep_some", text: "1,3" });
  assert.deepEqual(answerRequest(KEEP, "approve", numbers), { question_id: "q1", decision: "approve" });
  const host = { ...KEEP, kind: "host_command" } as Question;
  assert.deepEqual(answerRequest(host, "keep_some", numbers), { question_id: "q1", decision: "keep_some" });
  const clarify = { ...KEEP, kind: "clarify" } as Question;
  assert.deepEqual(answerRequest(clarify, "option_4", "INI"), { question_id: "q1", decision: "option_4", text: "INI" });
});

test("the answered line names what was kept", () => {
  assert.equal(answerLabel(KEEP, "keep_some", "1,3"), "keep dist, src");
  assert.equal(answerLabel({ ...KEEP, options: ["scratch/ · 2 new databases, 6 files"] }, "keep_some", "1"), "keep scratch/");
  assert.equal(answerLabel(KEEP, "approve"), "keep all of these");
  assert.equal(answerLabel(KEEP, "reject"), "keep none of these");
  assert.equal(answerLabel({ ...KEEP, kind: "host_command" } as Question, "approve"), "Yes");
});

const REVIEW = readQuestion({
  question_id: "q2",
  kind: "keep_files",
  title: "Keep these changes? 2 files (+2 -1)",
  detail: "Check, run again on exactly these files:",
  choices: [
    { label: "Yes", decision: "approve" },
    { label: "Change something", decision: "change" },
    { label: "Continue", decision: "continue" },
    { label: "No", decision: "reject" },
  ],
  diff: "diff --git a/a b.txt b/a b.txt\n--- a/a b.txt\n+++ b/a b.txt\n@@ -1 +1 @@\n-one\n+diff --git a/x b/x\ndiff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 100755\n",
}) as Question;

test("the question of a turn that worked first keeps its diffs and answers", () => {
  assert.deepEqual(REVIEW.choices.map((choice) => choice.decision), ["approve", "change", "continue", "reject"]);
  const files = splitDiffs(REVIEW.diff ?? "");
  assert.deepEqual(files.map((file) => file.path), ["a b.txt", "run.sh"]);
  assert.match(files[0]?.diff ?? "", /\+diff --git a\/x b\/x\n$/);
  assert.equal(files[1]?.diff, "old mode 100644\nnew mode 100755\n");
  assert.deepEqual(answerRequest(REVIEW, "change", "use two"), { question_id: "q2", decision: "change", text: "use two" });
  assert.deepEqual(answerRequest(REVIEW, "continue", "x"), { question_id: "q2", decision: "continue" });
  assert.equal(answerLabel(REVIEW, "change", "use two"), "change: use two");
  assert.equal(answerLabel(REVIEW, "continue"), "go on");
});

test("a question says when its detail is no numbered file", () => {
  const card = { question_id: "q3", kind: "sensitive_write", title: "keep this part?", detail: "node_modules/a  1 file", choices: [{ label: "Yes", decision: "approve" }] };
  assert.equal(readQuestion({ ...card, plain: true })?.plain, true);
  assert.equal(readQuestion(card)?.plain, undefined);
  assert.equal(readQuestion({ ...card, plain: "yes" })?.plain, undefined);
});

test("the card of the last check goes away with the check, and nothing else does", () => {
  const card = (kind: string): Record<string, unknown> => ({
    question_id: "c", kind, title: "Checking the result again", detail: "go test ./...", choices: [{ label: "Skip", decision: "skip" }],
  });
  const off = (id: string): Record<string, unknown> => ({ id, on: false });
  const started = reduceLive(createLiveState(), { type: "question", data: card("check_running") });
  assert.equal(started.question?.kind, "check_running");
  assert.equal(reduceLive(started, { type: "busy", data: off("agent-step") }).question?.kind, "check_running");
  assert.equal(reduceLive(started, { type: "busy", data: off("last-check") }).question, null);
  const other = reduceLive(createLiveState(), { type: "question", data: card("sensitive_write") });
  assert.equal(reduceLive(other, { type: "busy", data: off("last-check") }).question?.kind, "sensitive_write");
});

test("a question that ended elsewhere goes away and no older snapshot brings it back", () => {
  const data = (id: string, kind: string): Record<string, unknown> => ({
    question_id: id, kind, title: "t", detail: "d", choices: [{ label: "No", decision: "reject" }],
  });
  const snapshot = {
    turn_id: "t1", session_id: "s1", status: "running", started_at: "2026-12-05T14:57:09Z", intent: "act", model: "m", last_event_id: 5,
    pending_question: data("c", "check_running"),
  };
  const checking = reduceLive(createLiveState(), { type: "question", data: data("c", "check_running") });
  const ended = reduceLive(checking, { type: "question_ended", data: { question_id: "c" } });
  assert.equal(ended.question, null);
  assert.equal(healPendingQuestion(ended, snapshot).question, null);
  const review = reduceLive(ended, { type: "question", data: data("r", "keep_files") });
  assert.equal(healPendingQuestion(review, snapshot).question?.question_id, "r");
  assert.equal(reduceLive(review, { type: "question_ended", data: { question_id: "c" } }).question?.question_id, "r");
  // A page that missed the question still gets it from the snapshot.
  assert.equal(healPendingQuestion(createLiveState(), snapshot).question?.question_id, "c");
});

test("a gap in the stream takes the question with it, and the snapshot brings it back", () => {
  const review = { ...createLiveState(), question: REVIEW };
  const after = reduceLive(review, { type: "context_reset", data: { reason: "last event id was evicted" } });
  assert.equal(after.question, null);
  const snapshot = {
    turn_id: "t1", session_id: "s1", status: "running", started_at: "2026-12-05T14:57:09Z", intent: "act", model: "m", last_event_id: 5,
    pending_question: REVIEW,
  };
  assert.equal(healPendingQuestion(after, { ...snapshot, pending_question: null }).question, null);
  assert.equal(healPendingQuestion(after, snapshot).question?.question_id, "q2");
});

test("each review question keeps its own typed text", () => {
  keepReviewDraft("a", { typing: true, text: "use two" });
  keepReviewDraft("b", { typing: false, text: "" });
  assert.deepEqual(reviewDraft("a"), { typing: true, text: "use two" });
  assert.deepEqual(reviewDraft("b"), { typing: false, text: "" });
  keepReviewDraft("a", { typing: false, text: "" });
  assert.deepEqual(reviewDraft("a"), { typing: false, text: "" });
});

test("the running check waits for nobody", () => {
  const turn = {
    turn_id: "t1", session_id: "s1", status: "running", started_at: "2026-12-05T14:57:09Z", intent: "act", model: "m", last_event_id: "5",
    pending_question: { ...KEEP, kind: "check_running" },
  } as ActiveTurn;
  const waits = (active: ActiveTurn): boolean | undefined => runningTurnViews([active], {}, 0, new Set())[0]?.waitingForAnswer;
  assert.equal(waits(turn), false);
  assert.equal(waits({ ...turn, pending_question: KEEP }), true);
});

const STARTED = "2026-12-05T14:57:09Z";

/** A stored turn that worked first; every row has its own seq. */
function storedSession(rows: readonly (readonly [string, string])[], turns: readonly (readonly [number, string])[]): SessionDetail {
  return {
    ...loadJSON<SessionDetail>("build-detail.json"),
    status: "failed", last_reason: "", actions: [], file_changes: [], turn_stats: null,
    messages: rows.map(([role, content], index) => ({ seq: index + 1, role, content, html: null, tool_calls: null, tool_call_id: null, cwd: null })),
    turns: turns.map(([user_seq, started_at], index) => ({ turn: index + 1, user_seq, started_at })),
  } as unknown as SessionDetail;
}

test("a stored turn says what became of its changes", () => {
  const rows = (last: string): readonly (readonly [string, string])[] => [
    ["user", "fix it"], ["assistant", "I fixed it."], ["system", "Changes of this turn: proposed a.txt. Nothing is in the project yet."], ["system", `Changes of this turn: ${last}`],
  ];
  const view = (last: string): TurnView => buildConversation({ session: storedSession(rows(last), [[1, STARTED]]), turnActive: false, now: 0 })[0] as TurnView;
  const dropped = view("dropped. The user did not keep them.");
  // The line under the answer says it, so the note does not.
  assert.deepEqual(dropped.notes, []);
  assert.equal(dropped.flow?.outcome, "dropped");
  const kept = view("kept. These files are in the project now: a.txt.");
  assert.deepEqual(kept.notes, ["Changes of this turn: kept. These files are in the project now: a.txt."]);
  assert.equal(kept.work.header.chip, "ok");
});

test("a typed change ends what was proposed before it", () => {
  const session = storedSession([
    ["user", "fix it"], ["assistant", "I fixed it."], ["system", "Changes of this turn: proposed a.txt. Nothing is in the project yet."],
    ["system", "The user saw the changes and wants something changed."],
    ["user", "use two"], ["assistant", "Done."], ["system", "Changes of this turn: proposed a.txt. Nothing is in the project yet."],
    ["system", "Changes of this turn: kept. These files are in the project now: a.txt."],
  ], [[1, STARTED], [5, STARTED]]);
  const notes = buildConversation({ session, turnActive: false, now: 0 }).map((turn) => turn.notes.filter((note) => note.startsWith("Changes")));
  assert.deepEqual(notes, [[], ["Changes of this turn: kept. These files are in the project now: a.txt."]]);
  // Without an answer it still says that nothing was kept.
  const open = storedSession([["user", "fix it"], ["assistant", "I fixed it."], ["system", "Changes of this turn: proposed a.txt. Nothing is in the project yet."], ["user", "hello"]], [[1, STARTED], [4, STARTED]]);
  assert.match(buildConversation({ session: open, turnActive: false, now: 0 })[0]?.notes[0] ?? "", /proposed a.txt/);
});

test("a turn that waits at its last question shows once", () => {
  const earlier: readonly (readonly [string, string])[] = [["user", "hello"], ["assistant", "hi"]];
  const now = Date.parse(STARTED) + 60_000;
  const active = { turn_id: "t1", session_id: "s1", status: "running", started_at: STARTED, user_seq: 3, intent: "act", model: "m", last_event_id: "5", pending_question: null } as ActiveTurn;
  const live = attachActiveTurn(active, now);
  const check = (rows: readonly (readonly [string, string])[], own: readonly (readonly [number, string])[], state = live): void => {
    const session = { ...storedSession([...earlier, ...rows], [[1, "2026-12-05T14:57:08Z"], ...own]), active_turn: active };
    const turns = buildConversation({ session, live: state, turnActive: true, now });
    assert.deepEqual(turns.map((turn) => [turn.userText, turn.live]), [["hello", false], ["fix it", true]]);
  };
  const first: readonly (readonly [string, string])[] = [["user", "fix it"], ["assistant", "done"]];
  check(first, [[3, STARTED]]);
  check(first, [[3, STARTED]], { ...live, optimisticUser: "fix it" });
  // A change typed at the question is a part of the same turn.
  check([...first, ["user", "use two"], ["assistant", "done again"]], [[3, STARTED], [5, "2026-12-05T14:58:00Z"]]);
  // A regenerated turn keeps its old user message.
  check(first, [[3, "2026-12-05T09:00:00Z"]]);
  // Its user message can be older than the loaded page.
  const long = storedSession([["user", "fix it"], ["assistant", "one"], ["assistant", "two"], ["user", "use two"], ["assistant", "three"]], [[4, STARTED]]);
  const tail = { ...long, messages: long.messages.slice(2), active_turn: { ...active, user_seq: 1 } } as SessionDetail;
  assert.deepEqual(buildConversation({ session: tail, live, turnActive: true, now }).map((turn) => [turn.userText, turn.live]), [["", true]]);
  const older = buildConversation({ session: { ...tail, active_turn: { ...active, user_seq: 4 } }, live, turnActive: true, now });
  assert.deepEqual(older.map((turn) => [turn.userText, turn.live]), [["", false], ["use two", true]]);
  // The next turn does not swallow the one before it, however short that was.
  const next = buildConversation({ session: { ...storedSession(earlier, [[1, STARTED]]), active_turn: { ...active, turn_id: "t0", user_seq: 1 } }, live, turnActive: true, now });
  assert.deepEqual(next.map((turn) => [turn.userText, turn.live]), [["hello", false], ["", true]]);
});

const FOLDER_DIFF = "new folder: 4312 files, contents not stored\n";

test("a folder and a deleted file read the same live and stored", () => {
  const stored = readFileChanges([
    { path: "node_modules", existed: false, after_hash: "folder:v1:4312:ab", diff: FOLDER_DIFF, is_new: true, is_deleted: false, file_count: 4312 },
    { path: "old.go", existed: true, after_hash: "", diff: "--- a/old.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", is_new: false, is_deleted: true },
  ]);
  let live = createLiveState();
  for (const data of [
    { path: "node_modules", is_new: true, is_deleted: false, lines_added: 0, lines_removed: 0, diff: FOLDER_DIFF, file_count: 4312 },
    { path: "old.go", is_new: false, is_deleted: true, lines_added: 0, lines_removed: 1, diff: "--- a/old.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n" },
  ]) {
    live = reduceLive(live, { type: "file_changed", data } as never);
  }
  const want = ["new folder, 4312 files", "deleted"];
  assert.deepEqual(stored.map(changeSummary), want);
  assert.deepEqual(mergeLiveFileChanges([], live.liveFileChanges).map(changeSummary), want);
});

test("the selected extras of a question: every view hears it, and the answer names them", () => {
  const heard: string[] = [];
  const end = onSelection(() => { heard.push(selectedExtras("last")); });
  selectExtra("last", 2, true);
  selectExtra("last", 1, true);
  selectExtra("last", 2, false);
  end();
  selectExtra("last", 2, true);
  assert.deepEqual(heard, ["2", "1,2", "1"]);
  assert.deepEqual([selectedExtras("last"), selectedExtras("other")], ["1,2", ""]);
  const extras = [{ folder: ".next", files: 2, command: "", names: [] }, { folder: "out", files: 1, command: "", names: [] }];
  const last: Question = { ...KEEP, options: [], review: { added: 0, removed: 0, packages: 0, extras } };
  assert.deepEqual(answerRequest(last, "keep_some", "1,2"), { question_id: "q1", decision: "keep_some", text: "1,2" });
  assert.equal(answerLabel(last, "keep_some", "1,2"), "keep all, also .next, out");
  assert.equal(answerLabel({ ...last, choices: last.choices.filter((choice) => choice.decision !== "approve") }, "keep_some", "2"), "keep out");
});
