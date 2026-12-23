// The page's side of the shell sandbox: the two questions and the folder rows.

import test from "node:test";
import assert from "node:assert/strict";

import { answerLabel, answerRequest, groupNumbers } from "../src/answer.ts";
import { changeSummary, mergeLiveFileChanges, readFileChanges } from "../src/diff.ts";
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
