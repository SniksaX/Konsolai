// v0.7.2 trajectory rules: a value that exists is shown, a field that cannot
// exist for the row type is hidden, and "not recorded" is kept only for a
// value that should exist but is missing. Table-driven over the row types.
import { test } from "node:test";
import assert from "node:assert/strict";

import type { TrajectoryEvent } from "../src/types.ts";
import {
  decisionRow,
  detailTabsFor,
  exitCodeRow,
  hasDuration,
  hasReasoning,
  hasStart,
  listResultText,
  NOT_RECORDED,
  OLDER_SESSIONS,
  olderSessionRow,
  readTrajectoryEvent,
  rowClass,
  timingRows,
  tokenRows,
  turnStepLabel,
} from "../src/trajectory.ts";
import { createLiveState, liveToolTitle, reduceLive, visibleTrajectory } from "../src/live.ts";

const START = "2026-12-05T09:00:00Z";
const STREAMED = { started_at: START, duration_ms: 111, first_token_ms: 3, generation_ms: 62, throughput_tps: 1290 };
const NOT_STREAMED = { started_at: START, duration_ms: 90, first_token_ms: null, generation_ms: null, throughput_tps: null };

function read(raw: Record<string, unknown>): TrajectoryEvent {
  const event = readTrajectoryEvent(raw, 0);
  assert.notEqual(event, null);
  return event as TrajectoryEvent;
}

interface RowCase {
  readonly name: string;
  readonly event: TrajectoryEvent;
  readonly kind: ReturnType<typeof rowClass>;
  readonly timing: readonly string[];
  readonly tokens: readonly string[];
  readonly tabs: readonly string[];
  readonly duration: boolean;
  readonly start: boolean;
  readonly exitCode: string | null;
  readonly decision: string | null;
  readonly older: boolean;
  readonly listResult: "text" | "none";
}

const CASES: readonly RowCase[] = [
  {
    name: "shell tool row shows its exit code and only tool timing",
    event: read({ id: "a17", kind: "TOOL", lane: "tools", summary: "run_shell echo ok", start: START, duration_ms: 2,
      exit_code: 0, schema: "run_shell", result_preview: "exit_code: 0", timing: { started_at: START, duration_ms: 2 } }),
    kind: "tool", timing: ["Started", "Total duration"], tokens: [], tabs: ["summary", "payload", "result", "schema", "timing"],
    duration: true, start: true, exitCode: "0", decision: null, older: false, listResult: "text",
  },
  {
    name: "non-shell tool row has no exit code row",
    event: read({ id: "a3", kind: "TOOL", lane: "tools", summary: "list_dir .", start: START, duration_ms: 0,
      schema: "list_dir", result_preview: "README.md", timing: { started_at: START, duration_ms: 0 } }),
    kind: "tool", timing: ["Started", "Total duration"], tokens: [], tabs: ["summary", "payload", "result", "schema", "timing"],
    duration: true, start: true, exitCode: null, decision: null, older: false, listResult: "text",
  },
  {
    name: "user row: no tokens, no schema, no empty result",
    event: read({ id: "m1", kind: "USER", lane: "input", summary: "add a db module", start: START }),
    kind: "input", timing: [], tokens: [], tabs: ["summary", "payload"],
    duration: false, start: true, exitCode: null, decision: null, older: false, listResult: "none",
  },
  {
    name: "refused row: decision, no start, duration, timing or exit code",
    event: read({ id: "a24", kind: "TOOL", lane: "tools", summary: "run_shell sudo ls", schema: "run_shell",
      result_preview: "error: denied by rule privilege: sudo ls", decision: "denied: denied by rule privilege: sudo ls" }),
    kind: "refused", timing: [], tokens: [], tabs: ["summary", "payload", "result", "schema"],
    duration: false, start: false, exitCode: null, decision: "denied: denied by rule privilege: sudo ls", older: false, listResult: "text",
  },
  {
    name: "final assistant row with no model call: no tokens, timing, duration or tool calls",
    event: read({ id: "m31", kind: "ASSISTANT", lane: "model", summary: "Added a db module.", detail: "Added a db module.", start: START }),
    kind: "model_no_call", timing: [], tokens: [], tabs: ["summary", "preview"],
    duration: false, start: true, exitCode: null, decision: null, older: false, listResult: "none",
  },
  {
    name: "streamed model call without reasoning tokens",
    event: read({ id: "m2", kind: "ASSISTANT", lane: "model", summary: "Looking first.", start: START, duration_ms: 111,
      tokens: { prompt: 1200, completion: 80, reasoning: null }, timing: STREAMED }),
    kind: "model", timing: ["Started", "Total duration", "Time to first token", "Generation time", "Throughput"],
    tokens: ["Prompt tokens", "Completion tokens"], tabs: ["summary", "preview", "raw"],
    duration: true, start: true, exitCode: null, decision: null, older: false, listResult: "none",
  },
  {
    name: "non-streamed model call: no first token, generation or throughput",
    event: read({ id: "m5", kind: "ASSISTANT", lane: "model", summary: "calls write_file", start: START, duration_ms: 90,
      tokens: { prompt: 10, completion: 5, reasoning: 2 }, timing: NOT_STREAMED, reasoning: "thought" }),
    kind: "model", timing: ["Started", "Total duration"], tokens: ["Prompt tokens", "Completion tokens", "Reasoning tokens"],
    tabs: ["summary", "preview", "raw"], duration: true, start: true, exitCode: null, decision: null, older: false, listResult: "none",
  },
  {
    name: "old tool row: one older-session label, no timing tab",
    event: read({ id: "a7", kind: "TOOL", lane: "tools", summary: "list_dir .", schema: "list_dir", result_preview: "a", legacy: true }),
    kind: "tool", timing: [], tokens: [], tabs: ["summary", "payload", "result", "schema"],
    duration: false, start: false, exitCode: null, decision: null, older: true, listResult: "text",
  },
  {
    name: "old shell row: exit code hidden, never parsed from output",
    event: read({ id: "a8", kind: "TOOL", lane: "tools", summary: "run_shell ls", schema: "run_shell", result_preview: "exit_code: 2", legacy: true }),
    kind: "tool", timing: [], tokens: [], tabs: ["summary", "payload", "result", "schema"],
    duration: false, start: false, exitCode: null, decision: null, older: true, listResult: "text",
  },
  {
    name: "old model row keeps its message time and the older-session label",
    event: read({ id: "m9", kind: "ASSISTANT", lane: "model", summary: "old answer", start: START, legacy: true }),
    kind: "model_no_call", timing: [], tokens: [], tabs: ["summary", "preview"],
    duration: false, start: true, exitCode: null, decision: null, older: true, listResult: "none",
  },
];

for (const tc of CASES) {
  test(`v072 rows: ${tc.name}`, () => {
    const event = tc.event;
    assert.equal(rowClass(event), tc.kind);
    assert.deepEqual(timingRows(event).map((row) => row.label), [...tc.timing]);
    assert.deepEqual(tokenRows(event).map((row) => row.label), [...tc.tokens]);
    assert.deepEqual(detailTabsFor(event).map((tab) => tab.id), [...tc.tabs]);
    assert.equal(hasDuration(event), tc.duration);
    assert.equal(hasStart(event), tc.start);
    assert.equal(exitCodeRow(event)?.value ?? null, tc.exitCode);
    assert.equal(decisionRow(event)?.value ?? null, tc.decision);
    assert.equal(olderSessionRow(event)?.value ?? null, tc.older ? OLDER_SESSIONS : null);
    assert.equal(listResultText(event) === null ? "none" : "text", tc.listResult);
    // Every row that exists has a value: no "not recorded" for these rows.
    for (const row of [...timingRows(event), ...tokenRows(event)]) {
      assert.notEqual(row.value, NOT_RECORDED, `${tc.name}: ${row.label}`);
    }
    assert.notEqual(listResultText(event), NOT_RECORDED);
  });
}

test("v072 rows: a value that should exist but is missing still reads not recorded", () => {
  const tool = read({ id: "a1", kind: "TOOL", lane: "tools", summary: "write_file a.txt", schema: "write_file", timing: { started_at: START } });
  assert.deepEqual(timingRows(tool).map((row) => [row.label, row.value]), [
    ["Started", timingRows(tool)[0]?.value ?? ""],
    ["Total duration", NOT_RECORDED],
  ]);
  assert.equal(listResultText(tool), NOT_RECORDED, "a tool should have a result");
  const noUsage = read({ id: "m1", kind: "ASSISTANT", lane: "model", summary: "call", timing: NOT_STREAMED });
  assert.deepEqual(tokenRows(noUsage).map((row) => row.value), [NOT_RECORDED, NOT_RECORDED]);
  assert.equal(hasReasoning(noUsage), false);
});

const NOW = Date.parse("2026-12-05T09:00:05Z");

function liveRun(): ReturnType<typeof createLiveState> {
  const frames: { type: string; data: Record<string, unknown> }[] = [
    { type: "turn_started", data: { session: "s1", started_at: "2026-12-05T09:00:00Z" } },
    { type: "model_call", data: { model: "m", started_at: "2026-12-05T09:00:00Z", duration_ms: 100, first_token_ms: 5, generation_ms: 500,
      prompt_tokens: 10, completion_tokens: 50, reasoning_tokens: null, reasoning: "", tool_calls: [{ id: "c1", name: "run_shell", arguments: "{}" }] } },
    { type: "tool_started", data: { id: "c1", tool: "run_shell", summary: "run echo ok", target: "echo ok", started_at: "2026-12-05T09:00:01.250Z" } },
    { type: "tool_finished", data: { id: "c1", name: "run_shell", ok: true, meta: "exit 0", exit_code: 0, duration_ns: 2_000_000 } },
    { type: "model_call", data: { model: "m", started_at: "2026-12-05T09:00:02Z", duration_ms: 80, prompt_tokens: 12, completion_tokens: 4 } },
    { type: "tool_rejected", data: { id: "c2", tool: "run_shell", args: "sudo ls", target: "sudo ls", outcome: "blocked", reason: "denied by rule privilege: sudo ls" } },
  ];
  let state = createLiveState(NOW);
  frames.forEach((frame, index) => {
    state = reduceLive(state, { id: String(index + 1), ...frame }, { now: NOW + index });
  });
  return state;
}

test("v072 live rows: turn and step on every row, exit code, server start, throughput, titles", () => {
  const events = liveRun().trajectory;
  for (const event of events) {
    assert.doesNotMatch(turnStepLabel(event), /not recorded/, event.id);
  }
  const byId = new Map(events.map((event) => [event.id, event]));
  assert.equal(byId.get("live-turn-start")?.step, 0);
  assert.equal(byId.get("live-turn-start")?.start, "2026-12-05T09:00:00.000Z", "turn start is the server time");
  assert.equal(byId.get("live-model-call-1")?.step, 1);
  assert.equal(byId.get("live-model-call-1")?.timing?.throughput_tps, 100, "50 tokens over 0.5 s");
  assert.equal(byId.get("live-model-call-2")?.step, 2);
  assert.equal(byId.get("live-model-call-2")?.timing?.throughput_tps, null, "no generation time, no throughput");
  const shell = byId.get("live-tool-c1");
  assert.equal(shell?.step, 1, "a tool shares the step of the call that asked for it");
  assert.equal(shell?.start, "2026-12-05T09:00:01.250Z", "tool start is the server started_at");
  assert.equal(shell?.exit_code, 0);
  assert.equal(shell?.summary, "run_shell echo ok");
  assert.equal(shell?.schema, "run_shell");
  assert.equal(exitCodeRow(shell as TrajectoryEvent)?.value, "0");
  const refused = byId.get("live-tool-c2") as TrajectoryEvent;
  assert.equal(refused.step, 2);
  assert.equal(rowClass(refused), "refused");
  assert.equal(decisionRow(refused)?.value, "denied: denied by rule privilege: sudo ls");
  assert.equal(refused.summary, "run_shell sudo ls");
  // A live non-call row (turn start) has a duration but no tokens or timing tab.
  const startRow = byId.get("live-turn-start") as TrajectoryEvent;
  assert.equal(rowClass(startRow), "live_step");
  assert.deepEqual(tokenRows(startRow), []);
  assert.equal(hasDuration(startRow), true);
});

test("v072 live rows: the turn number follows the stored turns before it", () => {
  const live = liveRun().trajectory;
  const stored = [
    read({ id: "m1", kind: "USER", lane: "input", summary: "first", start: "2026-12-05T08:00:00Z", turn: 1, step: 0 }),
    read({ id: "m4", kind: "USER", lane: "input", summary: "second", start: "2026-12-05T08:30:00Z", turn: 2, step: 0 }),
    // The running turn's own message, stored in the same second the turn began.
    read({ id: "m9", kind: "USER", lane: "input", summary: "third", start: "2026-12-05T09:00:00Z", turn: 3, step: 0 }),
  ];
  const shown = visibleTrajectory(stored, live, true);
  assert.ok(shown.every((event) => event.turn === 3), "the live turn is turn 3");
  assert.ok(visibleTrajectory([], live, true).every((event) => event.turn === 1));
});

test("v072 live rows: liveToolTitle uses the target or the tool alone", () => {
  for (const [tool, target, want] of [
    ["read_file", "src/a.ts", "read_file src/a.ts"],
    ["finish", "", "finish"],
    ["", "", "tool"],
  ] as const) {
    assert.equal(liveToolTitle(tool, target), want);
  }
});
