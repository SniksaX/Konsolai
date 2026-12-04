// WEB-24 F12: the stored turn summary card data.

import test from "node:test";
import assert from "node:assert/strict";

import {
  buildTurnSummary,
  FINISH_INTERRUPTED_REPLY,
  isInterruptedFinishReply,
  isSyntheticFinishSummary,
  isSuppressedFinishReplyText,
  SYNTHETIC_FINISH_MARKER,
} from "../src/turnSummary.ts";

const FILE = {
  path: "internal/upload/worker.go",
  existed: true,
  before_hash: "a",
  after_hash: "b",
  diff: "--- a\n+++ b\n+new\n-old",
};

const ACTION = {
  seq: 1,
  tool: "run_shell",
  kind: "command",
  decision: "allow",
  is_error: false,
  duration_ms: 120,
  command: "go test ./...",
  exit_code: 0,
  output: "go test ./...\nok  pkg 0.2s\nexit code 0",
};

const EVENT = {
  id: "e1",
  kind: "tool" as const,
  lane: "tools" as const,
  summary: "go test ./...",
  detail: "pkg",
  start: "2026-01-01T00:00:00Z",
  duration_ms: 120,
  tokens: null,
  result: "PASS",
};

const STATS = {
  steps: 2,
  rejects: 0,
  outside_plan: 0,
  max_step_ns: 1_000_000,
  prompt_tokens: 100,
  completion_tokens: 50,
  model_time_ns: 2_000_000_000,
  tool_time_ns: 500_000_000,
  serving: { model: "main", name: "main", remote: false },
  pricing: { in: 0, out: 0 },
} as never;

test("F12 the summary is built from stored files, actions, events and stats", () => {
  const summary = buildTurnSummary({
    fileChanges: [FILE, { path: "new.go", existed: false, before_hash: null, after_hash: "h", diff: "+x" }],
    actions: [ACTION, { ...ACTION, seq: 2, tool: "read_file", is_error: true, output: null }],
    events: [EVENT, { ...EVENT, id: "e2", summary: "read_file", result: "ok" }],
    stats: STATS,
  });
  assert.equal(summary.hasData, true);
  assert.deepEqual(
    summary.files.map((file) => [file.path, file.added, file.removed, file.isNew]),
    [
      ["internal/upload/worker.go", 1, 1, false],
      ["new.go", 1, 0, true],
    ],
  );
  // Only command actions become command rows.
  assert.equal(summary.commands.length, 1);
  assert.equal(summary.commands[0]?.exitCode, 0);
  assert.equal(summary.commands[0]?.failed, false);
  // Test-looking commands are listed from the stored exit code.
  assert.equal(summary.tests.length, 1);
  assert.equal(summary.tests[0]?.status, "passed");
  assert.equal(summary.tests[0]?.detail, "exit 0");
  assert.equal(summary.durationMs, 2500);
  assert.equal(summary.promptTokens, 100);
  assert.equal(summary.completionTokens, 50);
  assert.equal(summary.totalTokens, 150);
});

test("F12 missing data stays absent instead of invented", () => {
  const empty = buildTurnSummary({ fileChanges: [], actions: [], events: [], stats: null });
  assert.equal(empty.hasData, false);
  assert.equal(empty.durationMs, null);
  assert.equal(empty.totalTokens, null);
  assert.deepEqual(empty.commands, []);
  // An unknown exit code is null, not 0.
  const unknown = buildTurnSummary({
    fileChanges: [],
    actions: [{ ...ACTION, command: undefined, exit_code: null, output: "no code here", is_error: true }],
    events: [],
    stats: null,
  });
  assert.equal(unknown.commands[0]?.exitCode, null);
  assert.equal(unknown.commands[0]?.failed, true);
});

test("F12 the synthetic finish marker is detected and the real reply is not", () => {
  assert.equal(isSyntheticFinishSummary(SYNTHETIC_FINISH_MARKER), true);
  assert.equal(isSyntheticFinishSummary(`  ${SYNTHETIC_FINISH_MARKER.toUpperCase()}  `), true);
  assert.equal(isSyntheticFinishSummary("All tests pass; changed two files."), false);
  assert.equal(isSyntheticFinishSummary("not executed: turn ended, then the summary follows"), false);
  assert.equal(isSyntheticFinishSummary(null), false);
});

test("F12 the interrupted-before-finish reply is suppressed, not rendered as a summary", () => {
  assert.equal(FINISH_INTERRUPTED_REPLY, "turn ended before the finish call was executed");
  assert.equal(isInterruptedFinishReply(FINISH_INTERRUPTED_REPLY), true);
  assert.equal(isInterruptedFinishReply(` ${FINISH_INTERRUPTED_REPLY} `), true);
  assert.equal(isInterruptedFinishReply("All done, two files changed."), false);
  assert.equal(isSyntheticFinishSummary(FINISH_INTERRUPTED_REPLY), false);
  assert.equal(isSuppressedFinishReplyText(FINISH_INTERRUPTED_REPLY), true);
  assert.equal(isSuppressedFinishReplyText(SYNTHETIC_FINISH_MARKER), true);
  assert.equal(isSuppressedFinishReplyText("real summary"), false);
});


test("WEB-31 test status comes from the exit code, not the output text", () => {
  const chained = buildTurnSummary({
    fileChanges: [],
    actions: [
      {
        ...ACTION,
        command: "cd . && bun test",
        exit_code: 0,
        output: "exit_code: 0\n5 tests failed, error in output but the command passed",
      },
    ],
    events: [],
    stats: null,
  });
  assert.equal(chained.tests.length, 1);
  assert.equal(chained.tests[0]?.status, "passed", "exit 0 with fail/error text must pass");
  assert.equal(chained.tests[0]?.detail, "exit 0");

  const failed = buildTurnSummary({
    fileChanges: [],
    actions: [
      {
        ...ACTION,
        command: "cd . && bun test",
        exit_code: 1,
        output: "exit_code: 0\nall good",
      },
    ],
    events: [],
    stats: null,
  });
  assert.equal(failed.tests[0]?.status, "failed", "the stored exit code 1 wins over output text");
  assert.equal(failed.tests[0]?.detail, "exit 1");
  assert.equal(failed.commands[0]?.label, "cd . && bun test", "the server display command is shown");
});
