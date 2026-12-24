// Tests for the unified-diff reader used by the Changes view.

import test from "node:test";
import assert from "node:assert/strict";

import {
  changeSummary,
  diffLinePrefix,
  mergeLiveFileChanges,
  parseUnifiedDiff,
  readFileChange,
  readFileChanges,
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
