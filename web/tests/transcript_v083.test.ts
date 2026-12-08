// v0.8.3 group 2: the clean transcript helpers and the reasoning reducer.

import test from "node:test";
import assert from "node:assert/strict";

import type { WorkRow } from "../src/answerView.ts";
import { beginTurn, reduceLive } from "../src/live.ts";
import {
  filterWorkRows,
  firstFailedRow,
  groupWorkRows,
  isWorkGroup,
  jsonRows,
  nextNavIndex,
  prettyJson,
  rateLimitSummary,
  rowDomId,
  rowKey,
  textKind,
  thinkingHeadline,
} from "../src/transcript.ts";

const NOW = Date.parse("2026-12-08T12:00:00Z");

function row(id: string, kind: WorkRow["kind"], extra: Partial<WorkRow> = {}): WorkRow {
  return { id, kind, verb: "Read", target: id, command: id, status: "ok", detail: "", running: false, ...extra };
}

test("v0.8.3 consecutive reads fold into one group; errors, commands and lone rows stay", () => {
  const items = groupWorkRows([
    row("a", "read"),
    row("b", "read"),
    row("c", "read"),
    row("d", "run"),
    row("e", "run"),
    row("f", "read", { status: "error" }),
    row("g", "list"),
  ]);
  assert.equal(items.length, 5);
  const first = items[0]!;
  assert.ok(isWorkGroup(first));
  assert.equal(first.label, "Read 3 files");
  assert.deepEqual(first.rows.map((item) => item.id), ["a", "b", "c"]);
  assert.deepEqual(items.slice(1).map((item) => (isWorkGroup(item) ? "group" : item.id)), ["d", "e", "f", "g"]);
});

test("v0.8.3 the search inside a turn matches description, target, command and output", () => {
  const rows = [row("a", "read", { description: "Inspect repo layout" }), row("b", "run", { detail: "PASS ok" }), row("c", "read")];
  assert.deepEqual(filterWorkRows(rows, "repo").map((item) => item.id), ["a"]);
  assert.deepEqual(filterWorkRows(rows, "pass").map((item) => item.id), ["b"]);
  assert.equal(filterWorkRows(rows, "  ").length, 3);
});

test("v0.8.3 the first failed row is the jump target and j/k move between rows", () => {
  const rows = [row("a", "read"), row("b", "run", { status: "timeout" }), row("c", "run", { status: "error" })];
  assert.equal(firstFailedRow(rows)?.id, "b");
  assert.equal(firstFailedRow([row("a", "read")]), null);
  assert.equal(nextNavIndex(-1, 3, "j"), 0);
  assert.equal(nextNavIndex(0, 3, "j"), 1);
  assert.equal(nextNavIndex(2, 3, "j"), 2);
  assert.equal(nextNavIndex(0, 3, "k"), 0);
  assert.equal(nextNavIndex(2, 3, "k"), 1);
  assert.equal(rowKey(row("action-3", "read", { callId: "call_1" })), "call_1");
  assert.match(rowDomId("call 1/x"), /^work-row-[A-Za-z0-9_-]+$/);
});

test("v0.8.3 the Thinking headline is the first line, the 429 row sums the waits", () => {
  assert.equal(thinkingHeadline("\n\n  First idea.\nSecond line"), "First idea.");
  assert.equal(Array.from(thinkingHeadline("x".repeat(300))).length, 120);
  assert.equal(rateLimitSummary([{ attempt: 1, retry_after_s: 2, waited_ms: 2000 }, { attempt: 2, retry_after_s: 0, waited_ms: 1500 }]), "Rate limited 2× · waited 3.5s");
});

test("v0.8.3 an MCP result of JSON rows is a table, anything else stays text", () => {
  const table = jsonRows('{"rows":[{"id":1,"name":"a"},{"id":2,"tags":["x"]}]}');
  assert.deepEqual(table?.columns, ["id", "name", "tags"]);
  assert.deepEqual(table?.rows, [["1", "a", ""], ["2", "", '["x"]']]);
  assert.equal(jsonRows("plain text"), null);
  assert.equal(jsonRows("[1,2]"), null);
  assert.equal(jsonRows('{"a":[{"x":1}],"b":[{"y":2}]}'), null);
  assert.equal(jsonRows(JSON.stringify(Array.from({ length: 60 }, (_, index) => ({ index }))))?.hidden, 10);
});

test("v0.8.3 the Trajectory picks a code block for JSON and a diff block for diffs", () => {
  assert.equal(textKind('{"path":"a.go"}'), "json");
  assert.equal(textKind("--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y"), "diff");
  assert.equal(textKind("{not json"), "text");
  assert.equal(textKind("plain"), "text");
  assert.equal(prettyJson('{"a":1}'), '{\n  "a": 1\n}');
});

test("v0.8.3 reasoning_delta builds the Thinking text; a scout's reasoning and a new turn drop it", () => {
  let state = beginTurn("s1", NOW);
  state = reduceLive(state, { id: "1", type: "reasoning_delta", data: { delta: "Look at " } }, { now: NOW });
  state = reduceLive(state, { id: "2", type: "reasoning_delta", data: { delta: "the layout." } }, { now: NOW });
  state = reduceLive(state, { id: "3", type: "reasoning_delta", data: { delta: "scout thoughts", agent: "a1" } }, { now: NOW });
  assert.equal(state.reasoning, "Look at the layout.");
  state = reduceLive(state, { id: "4", type: "tool_started", data: { id: "t1", tool: "list_dir", target: "." } }, { now: NOW });
  state = reduceLive(state, { id: "5", type: "reasoning_delta", data: { delta: "Now read go.mod." } }, { now: NOW });
  assert.equal(state.reasoning, "Look at the layout.\n\nNow read go.mod.");
  state = reduceLive(state, { id: "6", type: "turn_started", data: { session: "s1", intent: "act", model: "m" } }, { now: NOW });
  assert.equal(state.reasoning, "");
});
