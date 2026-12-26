// The finish replies that are no answer, and the model of the steps of a turn.

import test from "node:test";
import assert from "node:assert/strict";

import {
  FINISH_INTERRUPTED_REPLY,
  isInterruptedFinishReply,
  isSyntheticFinishSummary,
  isSuppressedFinishReplyText,
  SYNTHETIC_FINISH_MARKER,
} from "../src/turnSummary.ts";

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

// ---------------------------------------------------------------------------
// WEB-32 A1: the readable-answer work/answer model (pure; one model feeds the
// live SSE view and the stored session view).
// ---------------------------------------------------------------------------

import {
  actionKind,
  narrationEntriesFromMessages,
  actionVerb,
  buildAnswerView,
  buildWorkHeader,
  displayCommandText,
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
    actions: [
      { seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: null, command: "" },
    ],
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished" },
  });
  assert.doesNotMatch(JSON.stringify(view.rows), /\{"cmd"/);
});

test("WEB-32 A1 the end of a turn sets its chip, and only a running one says what it does", () => {
  const header = (running: boolean, status?: "finished" | "failed" | "aborted" | "done_with_warnings") =>
    buildWorkHeader({ running, durationMs: 500, outcome: status === undefined ? null : { status }, currentAction: "thinking" });
  assert.deepEqual(header(true), { chip: "running", running: true, currentAction: "thinking", durationMs: 500 });
  assert.deepEqual(header(false, "finished"), { chip: "ok", running: false, currentAction: "", durationMs: 500 });
  assert.equal(header(false, "failed").chip, "failed");
  assert.equal(header(false, "aborted").chip, "cancelled");
  assert.equal(header(false, "done_with_warnings").chip, "warnings");
});

test("WEB-32 live and stored turns build the same readable model", () => {
  const stored = buildAnswerView({
    actions: ACTIONS,
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished" },
  });
  const live = buildAnswerView({
    actions: [],
    liveActivity: ACTIONS.map((action) => ({
      id: `live-${action.seq}`,
      tool: action.tool,
      summary: action.command ?? "",
      status: action.is_error ? "error" : "ok",
      reason: null,
    })),
    turnActive: false,
    outcome: { status: "finished" },
  });
  assert.deepEqual(
    stored.rows.map((row) => [row.verb, row.target]),
    live.rows.map((row) => [row.verb, row.target]),
  );
  assert.deepEqual(stored.header.chip, live.header.chip);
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
    actions: actions as never,
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished" },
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
    turnActive: false,
    outcome: { status: "finished" as const },
    narration: entries,
  };
  const stored = buildAnswerView({ ...base, actions: [
    { seq: 1, tool: "run_shell", kind: "run", command: "go build" } as never,
    { seq: 2, tool: "read_file", kind: "read", command: "src/x.ts" } as never,
  ], liveActivity: [] });
  const live = buildAnswerView({ ...base, actions: [], liveActivity: [
    { id: "a1", tool: "run_shell", summary: "go build", status: "ok", reason: null },
    { id: "a2", tool: "read_file", summary: "src/x.ts", status: "ok", reason: null },
  ] });
  const order = (rows: readonly { narration?: boolean; target: string }[]): readonly string[] =>
    rows.map((row) => (row.narration === true ? `N:${row.target}` : `R:${row.target}`));
  assert.deepEqual(order(stored.rows), order(live.rows));
  assert.deepEqual(order(live.rows), ["R:go build", "N:NARR_ONE", "R:src/x.ts", "N:NARR_TWO"]);
});


// ---------------------------------------------------------------------------
// WEB-33: exact commands and real outcomes.
// ---------------------------------------------------------------------------

test("WEB-33 the display command is exact: quotes, $vars and spaces stay", () => {
  const e = 'bun -e \'import { x } from "./a.ts"\'';
  const tmp = 'TMPROOT="$tmp"';
  assert.equal(displayCommandText(e), e);
  assert.equal(displayCommandText(tmp), tmp);
  const view = buildAnswerView({
    actions: [{ seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: e } as never],
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished" },
  });
  assert.equal(view.rows[0]?.target, e);
});

test("WEB-33 blocked, denied and timeout rows carry their chip and reason, never exit not recorded", () => {
  const view = buildAnswerView({
    actions: [
      { seq: 1, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: "x", blocked: true, reason: "needs approval" } as never,
      { seq: 2, tool: "write_file", kind: "write", decision: "deny", is_error: false, duration_ms: 5, output: "", command: "src/a.ts" } as never,
      { seq: 3, tool: "run_shell", kind: "run", decision: "allow", is_error: true, duration_ms: 9000, output: "", command: "sleep 9", timed_out: true } as never,
      { seq: 4, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: "old" } as never,
    ],
    liveActivity: [],
    turnActive: false,
    outcome: { status: "finished" },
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
    actions: actions as never, liveActivity: [], turnActive: false,
    outcome: { status: "finished" },
  });
  assert.deepEqual(view.rows.map((row) => [row.verb, row.target]), [["Used", "mcp_jira_search retry"]]);
});

