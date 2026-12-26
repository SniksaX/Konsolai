// Tests for the unified-diff reader used by the Changes view.

import test from "node:test";
import assert from "node:assert/strict";

import {
  FIRST_LINES,
  changeSummary,
  diffLinePrefix,
  diffRows,
  diffWords,
  firstRows,
  lineName,
  mergeLiveFileChanges,
  noteText,
  parseUnifiedDiff,
  plainName,
  readFileChange,
  readFileChanges,
  splitDiffs,
} from "../src/diff.ts";

const DIFF = [
  "diff --git a/worker.go b/worker.go",
  "index 123..456 100644",
  "--- a/worker.go",
  "+++ b/worker.go",
  "@@ -10,3 +10,4 @@",
  " context",
  "-old line",
  "+new line",
  "+added line",
  "\\ No newline at end of file",
].join("\n");

test("parseUnifiedDiff classifies lines and counts additions/removals", () => {
  const parsed = parseUnifiedDiff(DIFF);
  assert.equal(parsed.added, 2);
  assert.equal(parsed.removed, 1);
  assert.equal(parsed.hasHunks, true);
  assert.deepEqual(
    parsed.lines.map((line) => line.kind),
    ["meta", "meta", "meta", "meta", "hunk", "context", "del", "add", "add", "meta"],
  );
  assert.equal(parsed.lines[6]?.text, "-old line");
  assert.equal(parsed.lines[7]?.text, "+new line");
  assert.equal(parsed.lines[8]?.text, "+added line");
});

test("parseUnifiedDiff tells a file header by its place", () => {
  const parsed = parseUnifiedDiff("--- a/x.js\n+++ b/x.js\n@@ -1,2 +1,2 @@\n--- a/1;\n+++ b/1; <300 spaces>evil()\n ok\n--- a/y.js\n+++ b/y.js\n@@ -1 +1 @@\n-a\n+b\n");
  assert.deepEqual(
    parsed.lines.map((line) => line.kind),
    ["meta", "meta", "hunk", "del", "add", "context", "meta", "meta", "hunk", "del", "add"],
  );
  assert.deepEqual([parsed.added, parsed.removed], [2, 2]);
});

test("parseUnifiedDiff handles empty, missing and odd input", () => {
  for (const value of [null, undefined, "", "   ", 42, {}, []]) {
    const parsed = parseUnifiedDiff(value);
    assert.deepEqual(parsed.lines, []);
    assert.equal(parsed.added, 0);
    assert.equal(parsed.removed, 0);
    assert.equal(parsed.hasHunks, false);
  }
  const noTrailingNewline = parseUnifiedDiff("+one\n-two");
  assert.deepEqual(
    noTrailingNewline.lines.map((line) => line.kind),
    ["add", "del"],
  );
  // A single trailing newline must not add a phantom context line.
  assert.equal(parseUnifiedDiff("+one\n").lines.length, 1);
});

test("readFileChange normalizes a stored file change", () => {
  const change = readFileChange({
    path: "internal/upload/worker.go",
    existed: true,
    before_hash: "aaa",
    after_hash: "bbb",
    diff: DIFF,
  });
  assert.equal(change?.path, "internal/upload/worker.go");
  assert.equal(change?.existed, true);
  assert.equal(change?.truncated, false);
  assert.equal(change?.bytes, null);
  assert.equal(change?.parsed.added, 2);
  assert.equal(changeSummary(change as never), "+2 −1");

  const newFile = readFileChange({ path: "new.go", existed: false, diff: "+only" });
  assert.equal(changeSummary(newFile as never), "new file");
});

test("readFileChange keeps the R2 cap marker and flags, and never throws", () => {
  const capped = readFileChange({
    path: "big.go",
    existed: true,
    diff: "+a\n\n[diff truncated: showing the first 65536 of 200000 bytes]",
    diff_truncated: true,
    diff_bytes: 200000,
  });
  assert.equal(capped?.truncated, true);
  assert.equal(capped?.bytes, 200000);
  assert.match(capped?.diff ?? "", /diff truncated/);

  const noDiff = readFileChange({ path: "a.go", existed: true, diff: null });
  assert.equal(noDiff?.diff, null);
  assert.equal(noDiff?.parsed.lines.length, 0);

  assert.equal(readFileChange({ path: "" }), null);
  assert.equal(readFileChange(null), null);
  assert.equal(readFileChange("a.go"), null);
});

test("readFileChanges drops unusable entries and keeps order", () => {
  const changes = readFileChanges([
    { path: "a.go", existed: true, diff: "+a" },
    null,
    { path: 42 },
    { path: "b.go", existed: false, diff: "" },
  ]);
  assert.deepEqual(
    changes.map((change) => change.path),
    ["a.go", "b.go"],
  );
  assert.deepEqual(readFileChanges(null), []);
  assert.deepEqual(readFileChanges({ path: "a" }), []);
});

test("diffLinePrefix marks gutter signs", () => {
  assert.equal(diffLinePrefix("add"), "+");
  assert.equal(diffLinePrefix("del"), "−");
  assert.equal(diffLinePrefix("context"), " ");
  assert.equal(diffLinePrefix("hunk"), " ");
  assert.equal(diffLinePrefix("meta"), " ");
});

test("R6 mergeLiveFileChanges overlays live rows on the stored changes", () => {
  const stored = readFileChanges([
    { path: "a.go", existed: true, diff: "--- a\n+++ b\n+old" },
    { path: "b.go", existed: true, diff: "+b" },
  ]);
  const live = [
    {
      path: "a.go",
      isNew: false,
      isDeleted: false,
      linesAdded: 3,
      linesRemoved: 1,
      diff: "--- a\n+++ b\n+new",
      truncated: false,
      originalBytes: 12,
    },
    {
      path: "c.go",
      isNew: true,
      isDeleted: false,
      linesAdded: 2,
      linesRemoved: 0,
      diff: "+c\n+c",
      truncated: false,
      originalBytes: 4,
    },
  ];
  const merged = mergeLiveFileChanges(stored, live);
  assert.deepEqual(
    merged.map((change) => change.path),
    ["a.go", "b.go", "c.go"],
  );
  assert.equal(merged[0]?.parsed.added, 3, "the live diff wins and its declared line count wins");
  assert.equal(merged[2]?.existed, false, "a live new file is marked new");
  assert.deepEqual(mergeLiveFileChanges(stored, []), stored);
  assert.equal(mergeLiveFileChanges([], live).length, 2);
});

test("each line has the numbers of the old and the new file", () => {
  const numbers = (diff: string): string[] => parseUnifiedDiff(diff).lines.map((line) => `${line.kind} ${line.old ?? "."} ${line.new ?? "."}`);
  assert.deepEqual(numbers(`${DIFF}\n@@ -40 +41,2 @@ func x()\n same\n+more`), [
    "meta . .", "meta . .", "meta . .", "meta . .",
    "hunk . .", "context 10 10", "del 11 .", "add . 11", "add . 12", "meta . .",
    "hunk . .", "context 40 41", "add . 42",
  ]);
  assert.deepEqual(numbers("@@ -0,0 +1,2 @@\n+a\n+b\n(a final newline was added)"), ["hunk . .", "add . 1", "add . 2", "context . ."]);
  assert.deepEqual(numbers("+a\n-b\n c"), ["add . .", "del . .", "context . ."], "without a hunk no number is known");
  assert.deepEqual(numbers("@@ -1,3 +1,3 @@\n a\n\n-b\n+c"), ["hunk . .", "context 1 1", "context 2 2", "del 3 .", "add . 3"], "an empty line without its space");
  assert.deepEqual(
    numbers("@@ -1,9 +1,9 @@\n a\n\n[diff truncated: showing the first 9 of 99 bytes]"),
    ["hunk . .", "context 1 1", "context . .", "context . ."],
    "the marker is no line of the file",
  );
});

test("diffRows drops only what stands elsewhere", () => {
  const rows = (diff: string, path: string, named = false): string[] => diffRows(parseUnifiedDiff(diff), path, named).map((row) => `${row.index} ${row.text}`);
  const two = "--- a/x.js\n+++ b/x.js\n@@ -1 +1 @@\n-old\n+ new\n@@ -9 +9 @@\n same\n@@ -20 +20 @@ func y()\n z";
  assert.deepEqual(rows(two, "x.js"), ["3 old", "4  new", "5 …", "6 same", "7 func y()", "8 z"]);
  assert.deepEqual(rows(two, "other.js").slice(0, 2), ["0 --- a/x.js", "1 +++ b/x.js"], "another name stays");
  assert.deepEqual(rows('--- a/a b.txt\n+++ b/a b.txt\n@@ -1 +1 @@\n-a\n+b', '"a b.txt"'), ["3 a", "4 b"]);
  assert.deepEqual(rows("--- /dev/null\n+++ b/x.js\n@@ -0,0 +1 @@\n+a", "x.js"), ["0 --- /dev/null", "3 a"]);
  assert.deepEqual(rows("--- /dev/null\n+++ b/x.js\n@@ -0,0 +1 @@\n+a", "x.js", true), ["3 a"]);
  assert.deepEqual(rows("old mode 100644\nnew mode 100755\n", "run.sh", true), ["0 old mode 100644", "1 new mode 100755"]);
  assert.deepEqual(rows("new folder: 2 files, contents not stored\n", "lib", true), ["0 new folder: 2 files, contents not stored"]);
  assert.deepEqual(rows("--- a/x.js\n+++ b/x.js", "x.js"), ["0 --- a/x.js", "1 +++ b/x.js"], "never empty for a diff with text");
  assert.deepEqual(rows("@@ odd @@\n+a", "x.js"), ["0 @@ odd @@", "1 a"]);
});

test("a long diff starts with the first 400 lines", () => {
  const lines = Array.from({ length: 401 }, (_, index) => index);
  assert.equal(FIRST_LINES, 400);
  assert.deepEqual([firstRows(lines, false).rows.length, firstRows(lines, false).hidden], [400, 1]);
  assert.deepEqual([firstRows(lines, true).rows.length, firstRows(lines, true).hidden], [401, 0]);
  assert.deepEqual([firstRows(lines.slice(1), false).rows.length, firstRows(lines.slice(1), false).hidden], [400, 0]);
});

test("a note names its line, and a removed line by its old number", () => {
  const [, context, del, add] = parseUnifiedDiff("@@ -7,2 +9,2 @@\n same\n-old\n+new").lines;
  assert.equal(lineName("slug.js", context!), "slug.js, line 9");
  assert.equal(lineName("slug.js", del!), "slug.js, removed line 8");
  assert.equal(lineName("slug.js", add!), "slug.js, line 10");
  assert.equal(noteText(lineName("slug.js", add!), " Tabs too?\n"), "slug.js, line 10: Tabs too?");
  assert.equal(noteText(lineName("slug.js", del!), "Why?"), "slug.js, removed line 8: Why?");
});

test("diffWords and plainName read what the server writes", () => {
  assert.equal(diffWords("--- a/x\n+++ b/x\n@@ -0,0 +1,2 @@\n+a\n+b"), "new");
  assert.equal(diffWords("--- a/x\n+++ b/x\n@@ -1,2 +0,0 @@\n-a\n-b"), "deleted");
  assert.equal(diffWords("new empty file\n"), "new");
  assert.equal(diffWords("deleted file mode 0755\n@@ -1 +0,0 @@\n-a"), "deleted");
  assert.equal(diffWords("old mode 0644\nnew mode 0755\n"), "changed");
  assert.equal(diffWords("--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+new file"), "changed");
  assert.equal(plainName('"a \\"b\\".txt"'), 'a "b".txt');
  assert.equal(plainName("a.txt"), "a.txt");
});

test("splitDiffs keeps a diff that has no git header", () => {
  const diff = "--- a/x.js\n+++ b/x.js\n@@ -1 +1 @@\n-a\n+b\n";
  assert.deepEqual(splitDiffs(diff), [{ path: "x.js", diff }]);
});

test("a stored change keeps its place in the session, a live one has none", () => {
  assert.equal(readFileChange({ path: "a", seq: 7 })?.seq, 7);
  assert.equal(readFileChange({ path: "a" })?.seq, null);
  assert.equal(mergeLiveFileChanges([], [{ path: "a", isNew: true, isDeleted: false, linesAdded: 1, linesRemoved: 0, diff: "+a", truncated: false, originalBytes: null }])[0]?.seq, null);
});
