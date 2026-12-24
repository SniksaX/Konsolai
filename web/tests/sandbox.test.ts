// The page's side of the shell sandbox: the two questions and the folder rows.

import test from "node:test";
import assert from "node:assert/strict";

import { answerLabel, answerRequest, groupNumbers } from "../src/answer.ts";
import { changeSummary, mergeLiveFileChanges, readFileChanges, splitDiffs } from "../src/diff.ts";
import { reduceLive, createLiveState, readQuestion } from "../src/live.ts";
import { mergeSummaryFiles, openablePath } from "../src/workSummary.ts";
import type { Question } from "../src/types.ts";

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
  assert.equal(answerLabel(KEEP, "approve"), "keep all");
  assert.equal(answerLabel(KEEP, "reject"), "keep nothing");
  assert.equal(answerLabel({ ...KEEP, kind: "host_command" } as Question, "approve"), "Yes");
});

const REVIEW = readQuestion({
  question_id: "q2",
  kind: "keep_files",
  title: "Keep these changes? 2 files, +2 -1",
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

test("the files table knows a folder", () => {
  const [folder] = mergeSummaryFiles([{ path: "node_modules", isNew: true, fileCount: 4312 }]);
  assert.equal(folder?.fileCount, 4312);
});

test("a changed file opens below the session's folder only", () => {
  assert.equal(openablePath("a.go"), "a.go");
  assert.equal(openablePath("sub/a.go", "sub"), "a.go");
  assert.equal(openablePath("sub/sub/a.go", "sub"), "sub/a.go");
  assert.equal(openablePath("subway/a.go", "sub"), null);
  assert.equal(openablePath("a.go", "sub"), null);
  assert.equal(openablePath("/etc/notes"), null);
});
