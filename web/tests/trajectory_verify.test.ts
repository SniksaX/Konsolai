// WEB-25 Track T: adversarial verification of the G3 Trajectory page model.
// The shipped readers/renderers must never invent data (every absent or null
// field is "not recorded"), the composed filters and search must agree with the
// rows, live model_call frames must merge without duplicating persisted events,
// the Turn·Step labels must stay honest, and malformed/partial payloads must
// never crash the tab.

import test from "node:test";
import assert from "node:assert/strict";

import {
  DEFAULT_TRAJECTORY_FILTERS,
  detailTabsFor,
  eventKindLabel,
  filterEvents,
  hasSubcalls,
  laneRows,
  NOT_RECORDED,
  payloadText,
  previewText,
  readTrajectoryEvent,
  readTrajectoryResponse,
  reasoningText,
  resultText,
  schemaText,
  timelineWindow,
  timingRows,
  tokenRows,
  turnOptions,
  turnStepLabel,
} from "../src/trajectory.ts";
import { createLiveState, mergeTrajectoryEvents, reduceLive, visibleTrajectory } from "../src/live.ts";
import type { TrajectoryEvent } from "../src/types.ts";

const START = "2026-01-01T00:00:00Z";

function event(overrides: Partial<TrajectoryEvent>): TrajectoryEvent {
  return {
    id: "e1",
    kind: "USER",
    lane: "input",
    summary: "Fix the retry",
    detail: null,
    start: START,
    duration_ms: null,
    tokens: null,
    result: null,
    ...overrides,
  };
}

test("G3 an event with no recorded extension invents nothing", () => {
  const bare = readTrajectoryEvent({ id: "b1", kind: "TOOL", lane: "tools", summary: "ran" }, 0);
  assert.notEqual(bare, null);
  assert.equal(bare?.turn, null);
  assert.equal(bare?.step, null);
  assert.equal(bare?.schema, null);
  assert.equal(bare?.result_preview, null);
  assert.equal(bare?.timing, null);
  assert.equal(bare?.tokens, null);
  assert.equal(bare?.reasoning, null);
  assert.deepEqual(bare?.tool_calls, []);
  assert.equal(turnStepLabel(bare as TrajectoryEvent), "Turn not recorded · Step not recorded");
  assert.equal(schemaText(bare as TrajectoryEvent), NOT_RECORDED);
  assert.equal(reasoningText(bare as TrajectoryEvent), NOT_RECORDED);
  assert.equal(resultText(bare as TrajectoryEvent), NOT_RECORDED);
  assert.equal(payloadText(bare as TrajectoryEvent), NOT_RECORDED);
  assert.equal(previewText(bare as TrajectoryEvent), "ran");
  const rows = [...timingRows(bare as TrajectoryEvent), ...tokenRows(bare as TrajectoryEvent)];
  assert.ok(rows.length > 0);
  for (const row of rows) {
    assert.equal(row.missing, true, `${row.label} invented a value: ${row.value}`);
    assert.match(row.value, /not recorded/i);
  }
});

test("G3 blank/malformed extension values are absent, not zero or empty strings", () => {
  assert.equal(readTrajectoryEvent({ id: "b" }, 0), null, "an event with no summary and no detail is not a row");
  // Blank text is kept as recorded (no invented fallback fields); only a truly
  // empty payload is dropped.
  const blank = readTrajectoryEvent({ id: " ", summary: "  ", detail: "\n" }, 4);
  assert.notEqual(blank, null);
  assert.equal(blank?.turn, null);
  assert.equal(blank?.timing, null);
  assert.equal(schemaText(blank as TrajectoryEvent), NOT_RECORDED);

  const event = readTrajectoryEvent(
    {
      id: "",
      summary: "tool call",
      turn: "2",
      step: -3,
      schema: "   ",
      result_preview: "  ",
      reasoning: " ",
      timing: "not-an-object",
      tokens: [1, 2, 3],
      tool_calls: [null, 5, { id: 7 }, { id: "c", name: "" }],
    },
    0,
  );
  assert.notEqual(event, null);
  assert.equal(event?.id, "event-0", "the synthetic row id is only an index fallback");
  assert.equal(event?.turn, null, "a string turn is not a number");
  assert.equal(event?.step, -3, "a negative step is kept, the label must show it honestly");
  assert.equal(turnStepLabel(event as TrajectoryEvent), "Turn not recorded · Step not recorded");
  assert.equal(schemaText(event as TrajectoryEvent), NOT_RECORDED);
  assert.equal(resultText(event as TrajectoryEvent), NOT_RECORDED);
  assert.equal(reasoningText(event as TrajectoryEvent), NOT_RECORDED);
  assert.equal(event?.timing, null);
  assert.equal(event?.tokens, null);
  assert.deepEqual(event?.tool_calls, [{ id: "c", name: "tool", arguments: "" }]);
});

test("G3 partial and wrong-typed payloads never throw and never invent", () => {
  const inputs: readonly unknown[] = [
    null,
    undefined,
    0,
    "text",
    [],
    {},
    { events: null },
    { events: "nope" },
    { events: [null, {}, [1], { summary: "" }] },
    {
      events: [
        { id: "a", summary: "row", timing: { started_at: 4, duration_ms: "9" } },
        { id: "b", summary: "row", tool_calls: "no" },
        { id: "c", summary: "row", tokens: { prompt: "1", completion: 2 } },
      ],
    },
  ];
  for (const input of inputs) {
    const response = readTrajectoryResponse(input);
    assert.ok(Array.isArray(response.events));
    for (const item of response.events) {
      assert.equal(typeof item.summary, "string");
      assert.ok(item.tool_calls === null || Array.isArray(item.tool_calls));
      assert.ok(item.timing === null || typeof item.timing === "object");
      assert.doesNotThrow(() => turnStepLabel(item));
      assert.doesNotThrow(() => timingRows(item));
      assert.doesNotThrow(() => tokenRows(item));
      assert.doesNotThrow(() => filterEvents([item], DEFAULT_TRAJECTORY_FILTERS));
      assert.doesNotThrow(() => timelineWindow([item], 2));
      assert.doesNotThrow(() => laneRows(timelineWindow([item], 1).bars));
      assert.doesNotThrow(() => detailTabsFor(item));
      assert.doesNotThrow(() => eventKindLabel(item));
    }
  }
});

test("G3 filters compose as one intersection over the recorded fields", () => {
  const events: readonly TrajectoryEvent[] = [
    event({ id: "u", kind: "USER", lane: "input", summary: "fix the retry", turn: 1, step: 0 }),
    event({
      id: "m1",
      kind: "ASSISTANT",
      lane: "model",
      summary: "model call",
      detail: "reasoning about retries",
      turn: 1,
      step: 1,
      timing: { started_at: START, duration_ms: 1500, first_token_ms: 300, generation_ms: 1200, throughput_tps: 20 },
      tokens: { prompt: 10, completion: 5, reasoning: null },
      tool_calls: [{ id: "c1", name: "read_file", arguments: '{"path":"retry.go"}' }],
    }),
    event({
      id: "t1",
      kind: "TOOL",
      lane: "tools",
      summary: "go test ./...",
      turn: 2,
      step: 1,
      duration_ms: 40,
      schema: "run_shell",
      result_preview: "ok  internal/retry",
    }),
    event({ id: "t2", kind: "TOOL", lane: "tools", summary: "unrelated", turn: 2, step: 1, result_preview: "PASS" }),
  ];
  const ids = (filters: Partial<typeof DEFAULT_TRAJECTORY_FILTERS>): readonly string[] =>
    filterEvents(events, { ...DEFAULT_TRAJECTORY_FILTERS, ...filters }).map((item) => item.id);

  assert.deepEqual(ids({}), ["u", "m1", "t1", "t2"], "an empty filter matches every row");
  assert.deepEqual(ids({ turn: 1 }), ["u", "m1"]);
  assert.deepEqual(ids({ minDurationMs: 100 }), ["m1"], "null durations never pass a duration floor");
  assert.deepEqual(ids({ calls: "model" }), ["m1"]);
  assert.deepEqual(ids({ calls: "tool" }), ["t1", "t2"]);
  assert.deepEqual(ids({ subcallsOnly: true }), ["m1", "t1", "t2"], "tool rows count as subcalls");
  assert.deepEqual(ids({ search: "retry" }), ["u", "m1", "t1"], "search covers arguments, payload and result preview");
  assert.deepEqual(ids({ search: "PASS" }), ["t2"], "search is case-insensitive");
  assert.deepEqual(ids({ turn: 2, calls: "tool", search: "test" }), ["t1"], "the filters intersect");
  assert.deepEqual(ids({ turn: 2, minDurationMs: 100 }), [], "no row satisfies both");
  assert.deepEqual(ids({ search: "   " }), ["u", "m1", "t1", "t2"], "a blank search is no filter");

  assert.deepEqual(turnOptions(events), [1, 2]);
  assert.equal(hasSubcalls(event({ lane: "tools" })), true);
  assert.equal(hasSubcalls(event({ lane: "tools", tool_calls: null })), true);
  assert.equal(hasSubcalls(event({ lane: "input", tool_calls: [] })), false);
});

test("G3 straight-through filters never remove a row and composed filters are stable", () => {
  const events = Array.from({ length: 12 }, (_, index) =>
    event({
      id: `e${index}`,
      kind: index % 2 === 0 ? "TOOL" : "ASSISTANT",
      lane: index % 2 === 0 ? "tools" : "model",
      turn: Math.floor(index / 3) + 1,
      step: (index % 3) + 1,
      duration_ms: index * 100,
      result_preview: index % 2 === 0 ? "ok" : null,
    }),
  );
  const composed = filterEvents(events, {
    minDurationMs: 400,
    turn: 2,
    calls: "model",
    subcallsOnly: false,
    search: "e",
  });
  const again = filterEvents(events, {
    minDurationMs: 400,
    turn: 2,
    calls: "model",
    subcallsOnly: false,
    search: "e",
  });
  assert.deepEqual(composed.map((item) => item.id), again.map((item) => item.id), "the filter is deterministic");
  for (const item of composed) {
    assert.equal(item.turn, 2);
    assert.ok((item.timing?.duration_ms ?? item.duration_ms ?? 0) >= 400);
    assert.equal(item.lane, "model");
  }
});

test("G3 live model_call frames merge without duplicating persisted events", () => {
  const frame = (data: Record<string, unknown>) => ({ version: 1, type: "model_call", data });
  let live = createLiveState(1000);
  live = reduceLive(live, frame({
    model: "m",
    started_at: "2026-01-01T00:00:01Z",
    duration_ms: 900,
    first_token_ms: 200,
    generation_ms: 700,
    prompt_tokens: 11,
    completion_tokens: 4,
    reasoning_tokens: null,
    reasoning: "think",
    tool_calls: [{ id: "c1", name: "read_file", arguments: "{}" }],
  }), { now: 2000 });
  live = reduceLive(live, frame({
    model: "m",
    started_at: "2026-01-01T00:00:02Z",
    duration_ms: 300,
    first_token_ms: null,
    generation_ms: null,
    prompt_tokens: null,
    completion_tokens: null,
    reasoning_tokens: null,
    reasoning: "",
    tool_calls: [],
  }), { now: 3000 });
  assert.equal(live.trajectory.length, 2);
  assert.deepEqual(live.trajectory.map((item) => item.id), ["live-model-call-1", "live-model-call-2"]);
  const first = live.trajectory[0];
  assert.equal(first?.timing?.duration_ms, 900);
  assert.equal(first?.tokens?.prompt, 11);
  assert.equal(first?.reasoning, "think");
  assert.equal(first?.tool_calls?.[0]?.name, "read_file");
  const second = live.trajectory[1];
  assert.equal(second?.reasoning, null, "an empty reasoning string is no reasoning");
  assert.equal(second?.tool_calls, null, "no tool-call block is null, not an invented empty list");

  // The same frames applied to a fresh state are deterministic.
  let replay = createLiveState(1000);
  for (const data of [
    { model: "m", started_at: "2026-01-01T00:00:01Z", duration_ms: 900, reasoning: "think" },
    { model: "m", started_at: "2026-01-01T00:00:02Z", duration_ms: 300, reasoning: "" },
  ]) {
    replay = reduceLive(replay, frame(data), { now: 2000 });
  }
  assert.deepEqual(replay.trajectory.map((item) => item.id), ["live-model-call-1", "live-model-call-2"]);

  // Merging with persisted events keeps the stored rows first and adds the live
  // rows once (ids are distinct, so nothing collides); a stored event with the
  // same live id is not duplicated.
  const stored = [
    event({ id: "m1", summary: "stored one" }),
    event({ id: "live-model-call-1", summary: "already persisted" }),
  ];
  const merged = mergeTrajectoryEvents(stored, live.trajectory);
  assert.deepEqual(
    merged.map((item) => item.id),
    ["m1", "live-model-call-1", "live-model-call-2"],
  );
  const noLive = mergeTrajectoryEvents(stored, []);
  assert.deepEqual(noLive.map((item) => item.id), ["m1", "live-model-call-1"]);
  assert.deepEqual(visibleTrajectory(stored, live.trajectory, true), live.trajectory, "a running turn owns the view");
  assert.deepEqual(visibleTrajectory(stored, live.trajectory, false), stored, "a finished turn shows the stored rows");
  assert.deepEqual(visibleTrajectory(stored, [], true), stored, "an empty live list keeps the stored tab useful");
});

test("G3 Turn·Step labels stay honest for every recorded or absent value", () => {
  assert.equal(turnStepLabel(event({ turn: 1, step: 0 })), "Turn 1 · Step 0");
  assert.equal(turnStepLabel(event({ turn: 2, step: 3 })), "Turn 2 · Step 3");
  assert.equal(turnStepLabel(event({ turn: 1.9, step: 2.9 })), "Turn 1 · Step 2");
  assert.equal(turnStepLabel(event({ turn: null, step: 4 })), "Turn not recorded · Step 4");
  assert.equal(turnStepLabel(event({ turn: 3, step: null })), "Turn 3 · Step not recorded");
  assert.equal(turnStepLabel(event({ turn: -1, step: -2 })), "Turn not recorded · Step not recorded");
  assert.equal(turnStepLabel(event({})), "Turn not recorded · Step not recorded");
});

test("G3 the timeline and lane chart use only recorded positions", () => {
  const events: readonly TrajectoryEvent[] = [
    event({ id: "a", start: START, lane: "input", turn: 1, step: 0 }),
    event({ id: "b", start: "2026-01-01T00:00:02Z", duration_ms: 1000, lane: "model", turn: 1, step: 1 }),
    event({ id: "c", start: null, lane: "tools", turn: 1, step: 2 }),
  ];
  const window = timelineWindow(events, 1);
  assert.equal(window.bars.length, 3);
  for (const bar of window.bars) {
    assert.ok(bar.left >= 0 && bar.left <= 1, `${bar.event.id} left ${bar.left}`);
    assert.ok(bar.width >= 0 && bar.width <= 1, `${bar.event.id} width ${bar.width}`);
  }
  const untimed = timelineWindow([event({ id: "u", start: null })], 4);
  assert.equal(untimed.bars.length, 1);
  assert.equal(untimed.bars[0]?.left, 0, "an untimed row is placed by arrival order, not invented time");
  const rows = laneRows(window.bars);
  assert.deepEqual(rows.map((row) => row.lane), ["input", "model", "tools"]);
  assert.equal(rows.reduce((count, row) => count + row.bars.length, 0), 3);
});

test("G3 detail tabs are per event class and never crash on a null event", () => {
  assert.deepEqual(detailTabsFor(null), []);
  const toolTabs = detailTabsFor(event({ lane: "tools", kind: "TOOL" })).map((tab) => tab.id);
  assert.deepEqual(toolTabs, ["summary", "payload", "result", "schema", "timing"]);
  const modelTabs = detailTabsFor(event({ lane: "model", kind: "ASSISTANT", tokens: { prompt: 1, completion: 1, reasoning: null } })).map((tab) => tab.id);
  assert.deepEqual(modelTabs, ["summary", "preview", "raw"]);
  // A model row with no recorded provider call has nothing for Raw.
  const noCallTabs = detailTabsFor(event({ lane: "model", kind: "ASSISTANT" })).map((tab) => tab.id);
  assert.deepEqual(noCallTabs, ["summary", "preview"]);
  const inputTabs = detailTabsFor(event({ lane: "input", kind: "USER" })).map((tab) => tab.id);
  assert.deepEqual(inputTabs, ["summary", "payload"]);
  const inputWithResult = detailTabsFor(event({ lane: "input", kind: "USER", result: "kept" })).map((tab) => tab.id);
  assert.deepEqual(inputWithResult, ["summary", "payload", "result"]);
  assert.equal(eventKindLabel(event({ lane: "tools", kind: "TOOL" })), "TOOL");
  assert.equal(eventKindLabel(event({ lane: "model", kind: "CONTEXT" })), "CONTEXT");
  assert.equal(eventKindLabel(event({ lane: "model", kind: "ASSISTANT" })), "MODEL");
});
