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

// ---------------------------------------------------------------------------
// WEB-32 A1: the readable-answer work/answer model (pure; one model feeds the
// live SSE view and the stored session view).
// ---------------------------------------------------------------------------

import {
  actionKind,
  narrationEntriesFromMessages,
  actionVerb,
  answerFooterFacts,
  buildAnswerView,
  buildWorkHeader,
  defaultWorkOpen,
  displayCommandText,
  visibleWorkRows,
} from "../src/answerView.ts";

const ACTIONS = [
  {
    seq: 1,
    tool: "read_file",
    kind: "read",
    decision: "allow",
    is_error: false,
    duration_ms: 20,
    output: "package x",
    command: "src/main.ts",
  },
  {
    seq: 2,
    tool: "run_shell",
    kind: "run",
    decision: "allow",
    is_error: false,
    duration_ms: 1200,
    output: "ok",
    command: "go test ./...",
    exit_code: 0,
  },
  {
    seq: 3,
    tool: "write_file",
    kind: "edit",
    decision: "allow",
    is_error: false,
    duration_ms: 30,
    output: "",
    command: "src/new.ts",
  },
];

test("WEB-32 A1 action kinds map to the one-line verbs", () => {
  assert.equal(actionKind("read_file"), "read");
  assert.equal(actionKind("list_files"), "list");
  assert.equal(actionKind("grep"), "search");
  assert.equal(actionKind("edit_file"), "edit");
  assert.equal(actionKind("write_file"), "create");
  assert.equal(actionKind("run_shell"), "run");
  assert.equal(actionKind("ask_user"), "ask");
  assert.equal(actionKind("mcp_unknown"), "other");
  assert.equal(actionVerb("read"), "Read");
  assert.equal(actionVerb("list"), "Listed");
  assert.equal(actionVerb("search"), "Searched");
  assert.equal(actionVerb("edit"), "Edited");
  assert.equal(actionVerb("create"), "Created");
  assert.equal(actionVerb("run"), "Ran");
  assert.equal(actionVerb("ask"), "Asked");
});

test("WEB-32 B5 a raw JSON tool argument never reaches the row text", () => {
  const raw = 'run_shell {"cmd":"ls -la","timeout_ms":30000}';
  assert.equal(displayCommandText(raw), "ls -la");
  assert.equal(displayCommandText('{"path":"src/a.ts","line":42}'), "src/a.ts");
  assert.equal(displayCommandText("go build ./..."), "go build ./...");
  assert.doesNotMatch(displayCommandText('{"unknown":{"deep":true}}'), /[{}"]/);
  const view = buildAnswerView({
    sessionId: "s",
    actions: [
      { seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: null, command: "" },
    ],
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: null,
    model: "qwen",
    finishedAt: null,
    answerMarkdown: "",
  });
  assert.doesNotMatch(JSON.stringify(view.rows), /\{"cmd"/);
});

test("WEB-32 A1 the finished header counts actions and files", () => {
  const header = buildWorkHeader({
    rows: [],
    actionCount: 2,
    fileCount: 1,
    running: false,
    durationMs: 2000,
    outcome: { status: "finished", exitCode: 0 },
    currentAction: "",
  });
  assert.match(header.title, /Worked for 2\.0s/);
  assert.match(header.title, /2 actions/);
  // 0.7.1 A7: "Worked for 2.0s · 2 actions · 1 file".
  assert.match(header.title, /· 1 file$/);
  assert.equal(header.chip, "ok");
});

test("WEB-32 A1 the running header shows elapsed, actions and the current action", () => {
  const header = buildWorkHeader({
    rows: [],
    actionCount: 3,
    fileCount: 0,
    running: true,
    durationMs: 1200,
    outcome: null,
    currentAction: "go test ./...",
  });
  assert.match(header.title, /Working for 1\.2s/);
  assert.match(header.title, /3 actions/);
  assert.equal(header.currentAction, "go test ./...");
  assert.equal(header.chip, "running");
});

test("WEB-32 A1 failed and cancelled turns get their chip", () => {
  const failed = buildWorkHeader({
    rows: [],
    actionCount: 1,
    fileCount: 0,
    running: false,
    durationMs: 500,
    outcome: { status: "failed", exitCode: 2, reason: "the build failed" },
    currentAction: "",
  });
  assert.equal(failed.chip, "failed");
  // 0.7.1: the failure reason is shown under the turn; the header keeps the facts.
  assert.equal(failed.title, "Worked for 500ms · 1 action");
  const cancelled = buildWorkHeader({
    rows: [],
    actionCount: 1,
    fileCount: 0,
    running: false,
    durationMs: 500,
    outcome: { status: "aborted", exitCode: 130 },
    currentAction: "",
  });
  assert.equal(cancelled.chip, "cancelled");
});

test("WEB-32 A1 running work shows the last four rows and collapses at the end", () => {
  const rows = Array.from({ length: 7 }, (_, index) => ({
    id: `r${index}`,
    kind: "run" as const,
    verb: "Ran",
    target: `cmd ${index}`,
    command: `cmd ${index}`,
    status: "ok" as const,
    detail: "",
    running: false,
  }));
  assert.deepEqual(visibleWorkRows(rows, true).map((row) => row.id), ["r3", "r4", "r5", "r6"]);
  assert.equal(visibleWorkRows(rows, false).length, 7);
  assert.equal(defaultWorkOpen(true, null), true);
  assert.equal(defaultWorkOpen(false, { status: "finished", exitCode: 0 }), false);
  assert.equal(defaultWorkOpen(false, { status: "failed", exitCode: 1 }), true);
});

test("WEB-32 A1 a failed turn puts its reason first in the answer", () => {
  const view = buildAnswerView({
    sessionId: "s",
    actions: ACTIONS,
    liveActivity: [],
    turnActive: false,
    outcome: { status: "failed", exitCode: 2, reason: "the build failed on main.go" },
    turnSummary: null,
    model: "qwen",
    finishedAt: null,
    answerMarkdown: "## Result\n\nAll checks failed.",
  });
  assert.equal(view.failureReason, "the build failed on main.go");
  assert.match(view.answerMarkdown, /All checks failed/);
  assert.equal(view.rows.length, 3);
});

test("WEB-32 A1 the answer footer carries model, tokens, duration and time", () => {
  const facts = answerFooterFacts({
    model: "qwen3-coder",
    stats: { steps: 2, rejects: 0, outside_plan: 0, max_step_ns: 0, prompt_tokens: 1200, completion_tokens: 300 },
    durationMs: 4200,
    finishedAt: new Date("2026-01-02T03:04:05Z"),
    answerMarkdown: "the answer",
  });
  assert.equal(facts.model, "qwen3-coder");
  assert.equal(facts.promptTokens, 1200);
  assert.equal(facts.completionTokens, 300);
  assert.equal(facts.durationLabel, "4.2s");
  assert.match(facts.time, /2026-01-02/);
  assert.equal(facts.markdownSource, "the answer");
});

test("WEB-32 live and stored turns build the same readable model", () => {
  const stored = buildAnswerView({
    sessionId: "s",
    actions: ACTIONS,
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: { files: [{ path: "src/main.ts" }], durationMs: 2000 },
    model: "qwen",
    finishedAt: null,
    answerMarkdown: "done",
  });
  const live = buildAnswerView({
    sessionId: "s",
    actions: [],
    liveActivity: ACTIONS.map((action) => ({
      id: `live-${action.seq}`,
      tool: action.tool,
      summary: action.command ?? "",
      status: action.is_error ? "error" : "ok",
      durationNs: (action.duration_ms ?? 0) * 1_000_000,
      reason: null,
    })),
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: { files: [{ path: "src/main.ts" }], durationMs: 2000 },
    model: "qwen",
    finishedAt: null,
    answerMarkdown: "done",
  });
  assert.deepEqual(
    stored.rows.map((row) => [row.verb, row.target]),
    live.rows.map((row) => [row.verb, row.target]),
  );
  assert.deepEqual(stored.header.chip, live.header.chip);
  assert.deepEqual(stored.footer, live.footer);
});


test("WEB-32b narration sits between the work rows in order and never repeats the final answer", () => {
  const actions = [
    { seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: "go build" },
    { seq: 3, tool: "read_file", kind: "read", decision: "allow", is_error: false, duration_ms: 5, output: "", command: "src/x.ts" },
  ];
  const messages = [
    { seq: 0, role: "user", content: "do it", html: null },
    { seq: 2, role: "assistant", content: "NARRATION_ONE", html: null },
    { seq: 4, role: "assistant", content: "FINAL_ANSWER", html: null },
    { seq: 5, role: "summary", content: "wrote x", html: null },
  ];
  const entries = narrationEntriesFromMessages(messages, actions);
  assert.deepEqual(entries, [{ text: "NARRATION_ONE", beforeRow: 1 }]);
  const view = buildAnswerView({
    sessionId: "s",
    actions: actions as never,
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: null,
    model: "qwen",
    finishedAt: null,
    answerMarkdown: "FINAL_ANSWER",
    narration: entries,
  });
  assert.deepEqual(view.rows.map((row) => (row.narration === true ? `N:${row.target}` : `R:${row.verb}`)), [
    "R:Ran",
    "N:NARRATION_ONE",
    "R:Read",
  ]);
  assert.equal(view.rows.some((row) => row.target === "FINAL_ANSWER"), false, "the final answer is never narration");
});

test("WEB-32b live and stored fixtures build the same narration order", () => {
  const entries = [{ text: "NARR_ONE", beforeRow: 1 }, { text: "NARR_TWO", beforeRow: 2 }];
  const base = {
    sessionId: "s",
    turnActive: false,
    outcome: { status: "finished" as const, exitCode: 0 },
    turnSummary: null,
    model: "qwen",
    finishedAt: null,
    answerMarkdown: "ANSWER",
    narration: entries,
  };
  const stored = buildAnswerView({ ...base, actions: [
    { seq: 1, tool: "run_shell", kind: "run", command: "go build" } as never,
    { seq: 2, tool: "read_file", kind: "read", command: "src/x.ts" } as never,
  ], liveActivity: [] });
  const live = buildAnswerView({ ...base, actions: [], liveActivity: [
    { id: "a1", tool: "run_shell", summary: "go build", status: "ok", durationNs: 1, reason: null },
    { id: "a2", tool: "read_file", summary: "src/x.ts", status: "ok", durationNs: 1, reason: null },
  ] });
  const order = (rows: readonly { narration?: boolean; target: string }[]): readonly string[] =>
    rows.map((row) => (row.narration === true ? `N:${row.target}` : `R:${row.target}`));
  assert.deepEqual(order(stored.rows), order(live.rows));
  assert.deepEqual(order(live.rows), ["R:go build", "N:NARR_ONE", "R:src/x.ts", "N:NARR_TWO"]);
});


// ---------------------------------------------------------------------------
// WEB-33: exact commands, real outcomes, merged file lines and the footer.
// ---------------------------------------------------------------------------

test("WEB-33 the display command is exact: quotes, $vars and spaces stay", () => {
  const e = 'bun -e \'import { x } from "./a.ts"\'';
  const tmp = 'TMPROOT="$tmp"';
  assert.equal(displayCommandText(e), e);
  assert.equal(displayCommandText(tmp), tmp);
  const view = buildAnswerView({
    sessionId: "s",
    actions: [{ seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: e } as never],
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: null,
    model: "m",
    finishedAt: null,
    answerMarkdown: "",
  });
  assert.equal(view.rows[0]?.target, e);
});

test("WEB-33 blocked, denied and timeout rows carry their chip and reason, never exit not recorded", () => {
  const view = buildAnswerView({
    sessionId: "s",
    actions: [
      { seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: "x", blocked: true, reason: "needs approval" } as never,
      { seq: 2, tool: "write_file", kind: "write", decision: "deny", is_error: false, duration_ms: 5, output: "", command: "src/a.ts" } as never,
      { seq: 3, tool: "run_shell", kind: "run", decision: "allow", is_error: true, duration_ms: 9000, output: "", command: "sleep 9", timed_out: true } as never,
      { seq: 4, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: "old" } as never,
    ],
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: null,
    model: "m",
    finishedAt: null,
    answerMarkdown: "",
  });
  assert.deepEqual(view.rows.map((row) => [row.status, row.chip ?? ""]), [
    ["blocked", "blocked"],
    ["denied", "denied"],
    ["timeout", "timeout"],
    ["ok", "exit not recorded"],
  ]);
  assert.equal(view.rows[0]?.reason, "needs approval");
  assert.notEqual(view.rows[0]?.chip, "exit not recorded");
});

test("WEB-33 finish and propose_plan are not rows; MCP tools read Used <tool> <arg>", () => {
  const actions = [
    { seq: 1, tool: "propose_plan", kind: "plan", decision: "allow", is_error: false, duration_ms: 1, output: "", command: "" },
    { seq: 2, tool: "mcp_jira_search", kind: "tool", decision: "allow", is_error: false, duration_ms: 1, output: "", command: '{"query":"retry"}' },
    { seq: 3, tool: "finish", kind: "finish", decision: "allow", is_error: false, duration_ms: 1, output: "", command: "" },
  ];
  const view = buildAnswerView({
    sessionId: "s", actions: actions as never, liveActivity: [], turnActive: false,
    outcome: { status: "finished", exitCode: 0 }, turnSummary: null, model: "m", finishedAt: null, answerMarkdown: "",
  });
  assert.deepEqual(view.rows.map((row) => [row.verb, row.target]), [["Used", "mcp_jira_search retry"]]);
});

test("WEB-33 two changes to the same path merge into one summed line", () => {
  const summary = buildTurnSummary({
    fileChanges: [
      { path: "src/routes.ts", existed: true, before_hash: "a", after_hash: "b", diff: "--- a\n+++ b\n+1\n-0\n" },
      { path: "src/routes.ts", existed: true, before_hash: "b", after_hash: "c", diff: "--- a\n+++ b\n+2\n-1\n" },
    ] as never,
    actions: [],
    events: [],
    stats: null,
  });
  assert.equal(summary.files.length, 1);
  assert.equal(summary.files[0]?.path, "src/routes.ts");
  assert.equal(summary.files[0]?.added, 2);
  assert.equal(summary.files[0]?.removed, 2);
});

test("WEB-33 the footer uses the wall duration and non-zero summed tokens", () => {
  const facts = answerFooterFacts({
    model: "qwen",
    stats: { steps: 2, rejects: 0, outside_plan: 0, max_step_ns: 4_200_000_000, prompt_tokens: 1200, completion_tokens: 300 },
    durationMs: 0,
    finishedAt: null,
    answerMarkdown: "a",
  });
  assert.equal(facts.durationLabel, "4.2s");
  assert.equal(facts.promptTokens, 1200);
  assert.equal(facts.completionTokens, 300);
});


test("WEB-33 Created and Edited rows carry the merged file-change counts", () => {
  const adds = Array.from({ length: 22 }, (_, index) => `+line ${index}`).join("\n");
  const summary = buildTurnSummary({
    fileChanges: [
      { path: "src/db.ts", existed: false, before_hash: null, after_hash: "a", diff: `--- /dev/null\n+++ b/src/db.ts\n${adds}` },
      { path: "src/routes.ts", existed: true, before_hash: "a", after_hash: "b", diff: "--- a\n+++ b\n-old1" },
      { path: "src/routes.ts", existed: true, before_hash: "b", after_hash: "c", diff: "--- a\n+++ b\n-old2" },
    ] as never,
    actions: [],
    events: [],
    stats: null,
  });
  assert.equal(summary.files.find((file) => file.path === "src/routes.ts")?.removed, 2);
  const view = buildAnswerView({
    sessionId: "s",
    actions: [
      { seq: 1, tool: "write_file", kind: "write", decision: "allow", is_error: false, duration_ms: 1, output: "", command: "src/db.ts" },
      { seq: 2, tool: "edit_file", kind: "edit", decision: "allow", is_error: false, duration_ms: 1, output: "", command: "./src/routes.ts" },
      { seq: 3, tool: "edit_file", kind: "edit", decision: "allow", is_error: false, duration_ms: 1, output: "", command: "src/other.ts" },
    ] as never,
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: null,
    model: "m",
    finishedAt: null,
    answerMarkdown: "",
    fileChanges: summary.files,
  });
  const created = view.rows.find((row) => row.verb === "Created");
  const edited = view.rows.find((row) => row.target.includes("routes"));
  const unrecorded = view.rows.find((row) => row.target.includes("other"));
  assert.equal(created?.added, 22);
  assert.equal(edited?.removed, 2);
  // 0.7.1 A5: an edit row shows both counts (+0 −2).
  assert.equal(edited?.added, 0);
  assert.equal(unrecorded?.added, undefined);
  assert.equal(unrecorded?.removed, undefined);
});
