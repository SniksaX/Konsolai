// WEB-25 G3: trajectory readers, composed filters, turn/step labels, timeline
// zoom and the detail-panel model.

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
    duration_ms: 100,
    tokens: 5,
    result: null,
    ...overrides,
  };
}

const EVENTS: readonly TrajectoryEvent[] = [
  event({ id: "u1", kind: "USER", lane: "input", turn: 1, step: 0, summary: "Fix the retry", detail: "failing test" }),
  event({
    id: "m1",
    kind: "ASSISTANT",
    lane: "model",
    turn: 1,
    step: 1,
    summary: "model call",
    duration_ms: 2000,
    tokens: { prompt: 100, completion: 40, reasoning: 10 },
    timing: {
      started_at: START,
      duration_ms: 2000,
      first_token_ms: 400,
      generation_ms: 1600,
      throughput_tps: 25,
    },
    reasoning: "think about it",
    tool_calls: [{ id: "call-1", name: "read_file", arguments: '{"path":"a.go"}' }],
    result_preview: "read a.go",
  }),
  event({
    id: "t1",
    kind: "TOOL",
    lane: "tools",
    turn: 1,
    step: 2,
    summary: "read_file a.go",
    detail: "payload detail",
    duration_ms: 50,
    result: "file content",
    result_preview: "preview: file",
    schema: "read_file",
    tokens: 3,
  }),
  event({ id: "m2", kind: "ASSISTANT", lane: "model", turn: 2, step: 1, summary: "second call", duration_ms: 6000 }),
];

test("G3 readTrajectoryResponse normalizes extended fields and legacy tokens", () => {
  const response = readTrajectoryResponse({
    events: [
      {
        id: "x1",
        kind: "TOOL",
        lane: "tools",
        summary: "go build",
        turn: 3,
        step: 4,
        schema: "run_shell",
        result_preview: "ok",
        timing: { started_at: START, duration_ms: 12.5, first_token_ms: null, generation_ms: null, throughput_tps: null },
        tokens: { prompt: 1, completion: 2, reasoning: null },
        reasoning: "r",
        tool_calls: [{ id: "c", name: "run_shell", arguments: "{}" }],
      },
      { id: "x2", summary: "legacy", tokens: 7 },
      { id: "x3" },
      null,
    ],
  });
  assert.equal(response.events.length, 2, "the malformed entry is dropped");
  const first = response.events[0];
  assert.equal(first?.turn, 3);
  assert.equal(first?.step, 4);
  assert.equal(first?.schema, "run_shell");
  assert.equal(first?.timing?.duration_ms, 12.5);
  assert.deepEqual(first?.tokens, { prompt: 1, completion: 2, reasoning: null });
  assert.equal(first?.tool_calls?.[0]?.name, "run_shell");
  assert.deepEqual(response.events[1]?.tokens, { prompt: null, completion: 7, reasoning: null });
  // Duplicate ids are dropped, malformed entries skipped.
  assert.equal(readTrajectoryResponse({ events: [event({ id: "a" }), event({ id: "a" })] }).events.length, 1);
  assert.equal(readTrajectoryEvent({}, 0), null);
});

test("G3 Turn N · Step M and honest not-recorded labels", () => {
  assert.equal(turnStepLabel(EVENTS[1] as TrajectoryEvent), "Turn 1 · Step 1");
  assert.equal(turnStepLabel(event({ turn: null, step: null })), `Turn ${NOT_RECORDED} · Step ${NOT_RECORDED}`);
  assert.equal(eventKindLabel(EVENTS[2] as TrajectoryEvent), "TOOL");
  assert.equal(eventKindLabel(EVENTS[1] as TrajectoryEvent), "MODEL");
});

test("G3 filters compose: duration, turn, calls, subcalls and search", () => {
  const all = filterEvents(EVENTS, DEFAULT_TRAJECTORY_FILTERS);
  assert.equal(all.length, EVENTS.length);
  const slow = filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, minDurationMs: 1000 });
  assert.deepEqual(slow.map((item) => item.id), ["m1", "m2"]);
  const turnTwo = filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, turn: 2 });
  assert.deepEqual(turnTwo.map((item) => item.id), ["m2"]);
  const models = filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, calls: "model" });
  assert.deepEqual(models.map((item) => item.id), ["m1", "m2"]);
  const tools = filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, calls: "tool" });
  assert.deepEqual(tools.map((item) => item.id), ["t1"]);
  const subcalls = filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, subcallsOnly: true });
  assert.deepEqual(subcalls.map((item) => item.id), ["m1", "t1"]);
  // Search matches summary, detail, schema, result preview, reasoning and args.
  for (const [query, expected] of [
    ["fix", ["u1"]],
    ["failing", ["u1"]],
    ["a.go", ["m1", "t1"]],
    ["preview", ["t1"]],
    ["think", ["m1"]],
    ["read_file", ["m1", "t1"]],
  ] as const) {
    assert.deepEqual(
      filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, search: query }).map((item) => item.id),
      [...expected],
      query,
    );
  }
  // Filters compose (slow + model + search).
  assert.deepEqual(
    filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, minDurationMs: 1000, calls: "model", search: "second" }).map((item) => item.id),
    ["m2"],
  );
  assert.equal(filterEvents(EVENTS, { ...DEFAULT_TRAJECTORY_FILTERS, search: "nothing-matches" }).length, 0);
  assert.equal(turnOptions(EVENTS).length, 2);
  assert.equal(hasSubcalls(EVENTS[0] as TrajectoryEvent), false);
});

test("G3 payload/result/schema/reasoning/timing rows never invent data", () => {
  const tool = EVENTS[2] as TrajectoryEvent;
  const model = EVENTS[1] as TrajectoryEvent;
  assert.equal(payloadText(tool), "payload detail");
  assert.equal(payloadText(model), '{"path":"a.go"}');
  assert.equal(payloadText(event({ detail: null })), NOT_RECORDED);
  assert.equal(resultText(tool), "preview: file");
  assert.equal(resultText(event({ result: "raw result" })), "raw result");
  assert.equal(resultText(event({})), NOT_RECORDED);
  assert.equal(schemaText(tool), "read_file");
  assert.equal(schemaText(EVENTS[0] as TrajectoryEvent), NOT_RECORDED);
  assert.equal(reasoningText(model), "think about it");
  assert.equal(reasoningText(tool), NOT_RECORDED);

  const timing = timingRows(model);
  assert.deepEqual(
    timing.map((row) => [row.label, row.missing]),
    [
      ["Started", false],
      ["Total duration", false],
      ["Time to first token", false],
      ["Generation time", false],
      ["Throughput", false],
    ],
  );
  assert.match(timing[0]?.value ?? "", /2026/);
  // A tool row should have a start and a duration: missing ones are "not
  // recorded"; it never has the model-only rows.
  const missingTiming = timingRows(event({ kind: "TOOL", lane: "tools", start: null, duration_ms: null }));
  assert.equal(missingTiming[1]?.value, NOT_RECORDED);
  assert.equal(missingTiming.length, 2);
  // A user message has no timing rows at all.
  assert.deepEqual(timingRows(event({ start: null, duration_ms: null })), []);
  const tokenRowsModel = tokenRows(model);
  assert.deepEqual(tokenRowsModel.map((row) => row.value), ["100", "40", "10"]);
  // A model call whose provider sent no usage: prompt/completion should exist.
  assert.equal(tokenRows(event({ kind: "ASSISTANT", lane: "model", tokens: null, timing: model.timing ?? null }))[0]?.missing, true);
  assert.deepEqual(tokenRows(event({ tokens: null })), []);
  assert.equal(previewText(model).includes("read_file"), true);
});

test("G3 detail tabs differ for tool, model and plain events", () => {
  assert.deepEqual(detailTabsFor(EVENTS[2] as TrajectoryEvent).map((tab) => tab.label), [
    "Summary",
    "Payload",
    "Result",
    "Schema",
    "Timing",
  ]);
  assert.deepEqual(detailTabsFor(EVENTS[1] as TrajectoryEvent).map((tab) => tab.label), [
    "Summary",
    "Preview",
    "Raw",
  ]);
  // A user message with no result has no Result tab.
  assert.deepEqual(detailTabsFor(EVENTS[0] as TrajectoryEvent).map((tab) => tab.label), [
    "Summary",
    "Payload",
  ]);
  assert.deepEqual(detailTabsFor(null), []);
});

test("G3 the timeline window zooms and places bars relatively per lane", () => {
  const whole = timelineWindow(EVENTS, 1);
  assert.equal(whole.bars.length, EVENTS.length);
  assert.equal(laneRows(whole.bars).length, 3);
  assert.equal(laneRows(whole.bars)[1]?.lane, "model");
  assert.equal(laneRows(whole.bars)[1]?.bars.length, 2);
  for (const bar of whole.bars) {
    assert.ok(bar.left >= 0 && bar.left <= 1, "left in range");
    assert.ok(bar.width > 0 && bar.width <= 1, "width in range");
  }
  const zoomed = timelineWindow(EVENTS, 2);
  assert.ok(zoomed.end > zoomed.start);
  assert.equal(zoomed.bars.length, EVENTS.length);
  assert.deepEqual(timelineWindow([], 1), { start: 0, end: 1, bars: [], mode: "time" });
});

// WEB-29 T2: timelines without timing are laid out by sequence, and mixed
// timelines place an untimed event right after the previous timed one.
type WindowMode = "time" | "sequence";

function windowMode(window: ReturnType<typeof timelineWindow>): WindowMode | undefined {
  return (window as unknown as { mode?: WindowMode }).mode;
}

function untimed(id: string, overrides: Partial<TrajectoryEvent> = {}): TrajectoryEvent {
  return event({ id, start: null, duration_ms: null, turn: 1, step: 1, ...overrides });
}

test("W29 timelineWindow lays all-untimed events out by sequence", () => {
  const events = [untimed("a"), untimed("b"), untimed("c"), untimed("d")];
  const window = timelineWindow(events, 1);
  assert.equal(windowMode(window), "sequence", "all-untimed timelines must report sequence mode");
  assert.equal(window.bars.length, events.length);
  const n = events.length;
  window.bars.forEach((bar, index) => {
    assert.ok(Math.abs(bar.left - index / n) < 1e-9, `bar ${index} left ${bar.left}, want ${index}/${n}`);
    assert.ok(bar.width > 0, `bar ${index} width ${bar.width}`);
    assert.ok(bar.width < 1 / n, `bar ${index} width ${bar.width} leaves a gap`);
    if (index > 0) {
      const previous = window.bars[index - 1];
      assert.ok(previous !== undefined && previous.left + previous.width <= bar.left + 1e-9, `bars ${index - 1}/${index} overlap`);
    }
  });
  // Zoom buttons cannot rescale an untimed sequence; the window is the same.
  for (const zoom of [1, 2, 4] as const) {
    assert.equal(windowMode(timelineWindow(events, zoom)), "sequence");
  }
});

test("W29 timelineWindow places an untimed event right after the previous timed one", () => {
  const events = [
    event({ id: "t1", start: "2026-01-01T00:00:00Z", duration_ms: 1000 }),
    untimed("u1"),
    untimed("u2"),
    event({ id: "t2", start: "2026-01-01T00:00:05Z", duration_ms: 1000 }),
  ];
  const window = timelineWindow(events, 1);
  assert.equal(windowMode(window), "time", "a mixed timeline stays in time mode");
  const [t1, u1, u2] = window.bars;
  assert.ok(t1 !== undefined && u1 !== undefined && u2 !== undefined);
  assert.ok(u1.left >= t1.left + t1.width - 1e-9, `u1 ${u1.left} not after t1 end ${t1.left + t1.width}`);
  assert.ok(u1.width > 0 && u1.width <= 0.0301, `u1 width ${u1.width}, want the minimum width`);
  assert.ok(u1.left > 0, "an untimed event must never be pinned at left 0");
  assert.ok(u2.left > u1.left, "consecutive untimed events advance by sequence");
});

test("W29 timelineWindow keeps all-timed events in time mode unchanged", () => {
  const window = timelineWindow(EVENTS, 1);
  assert.equal(windowMode(window), "time");
  assert.equal(window.bars.length, EVENTS.length);
  const first = window.bars[0];
  assert.ok(first !== undefined && first.left === 0, "the first timed event starts the window");
});

test("W29 readTrajectoryResponse carries total_count when the server sends it", () => {
  const response = readTrajectoryResponse({ events: [{ id: "x1", kind: "USER", lane: "input" }], total_count: 60 });
  assert.equal((response as unknown as { total_count?: number }).total_count, 60);
});


test("W29 readTrajectoryResponse keeps a provider call with no text content", () => {
  // A tool-call-only assistant message has an empty summary/detail on the wire;
  // WEB-29 T1 requires it to still be one ASSISTANT model event.
  const response = readTrajectoryResponse({
    events: [
      {
        id: "m2",
        kind: "ASSISTANT",
        lane: "model",
        summary: "",
        detail: "",
        turn: 1,
        step: 1,
        start: "2026-01-01T00:00:00Z",
        duration_ms: 40,
        tokens: { prompt: 4, completion: 2, reasoning: null },
        tool_calls: [{ id: "l1", name: "list_dir", arguments: "{}" }],
      },
    ],
  });
  assert.equal(response.events.length, 1, "an empty assistant event with a recorded call must not be dropped");
  assert.equal(response.events[0]?.kind, "ASSISTANT");
  assert.equal(response.events[0]?.lane, "model");
});

// ---- WEB-33 group 3c item 4: one Spawn event per scout agent -----------------

import { scoutSpawnView } from "../src/trajectory_agents.ts";
import type { SessionDetail } from "../src/types.ts";

const RAW_SCOUT_RESULT = '<scout_result>{"agents":[{"agent":"a1","summary":"found it"}]}</scout_result>';

function spawnFixture(): { events: readonly TrajectoryEvent[]; session: SessionDetail } {
  const events: readonly TrajectoryEvent[] = [
    { ...event({ id: "u1", kind: "USER", lane: "input", summary: "scan the repo" }) },
    { ...event({ id: "m1", kind: "ASSISTANT", lane: "model", summary: "calls scout", turn: 1, step: 1 }) },
    { ...event({ id: "a-scout", kind: "TOOL", lane: "tools", summary: 'scout {"tasks":[{"task":"scan the repo"}]}', detail: RAW_SCOUT_RESULT, result: RAW_SCOUT_RESULT, result_preview: RAW_SCOUT_RESULT, schema: "scout", turn: 1, step: 1, tool_calls: [{ id: "sc1", name: "scout", arguments: '{"tasks":[{"task":"scan the repo"}]}' }] }) },
    { ...event({ id: "c1", kind: "ASSISTANT", lane: "model", summary: "m", turn: 1, step: 1, agent: "a1", tokens: { prompt: 100, completion: 50, reasoning: null } }) },
    { ...event({ id: "c1t1", kind: "TOOL", lane: "tools", summary: "read_file src/a.ts", turn: 1, step: 1, agent: "a1", duration_ms: 200 }) },
    { ...event({ id: "c2", kind: "ASSISTANT", lane: "model", summary: "done", turn: 1, step: 2 }) },
  ];
  const session = {
    id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [],
    agent_runs: [
      { agent: "a1", name: "repo-scan", effort: "max", call_id: "call-1", turn: 1, task: "scan the repo", status: "done", model: "m", tokens_in: 120, tokens_out: 30, started_at: START, ended_at: START, duration_ms: 2000, summary: "found it", steps: [] },
    ],
  } as unknown as SessionDetail;
  return { events, session };
}

test("WEB-33 3c: one Spawn event per agent, raw scout rows and result markup removed", () => {
  const { events, session } = spawnFixture();
  const view = scoutSpawnView({ events, session });
  assert.equal(view.spawns.length, 1);
  const spawn = view.spawns[0];
  assert.ok(spawn !== undefined);
  assert.equal(spawn.agent, "a1");
  assert.equal(spawn.name, "repo-scan");
  assert.equal(spawn.effort, "max");
  assert.equal(spawn.task, "scan the repo");
  assert.equal(spawn.status, "done");
  assert.equal(spawn.tokens, 150);
  assert.equal(spawn.elapsedMs, 2000);
  assert.equal(spawn.outcome, "found it");
  assert.equal(spawn.turn, 1);
  // The raw scout TOOL row is gone and no visible field keeps the raw markup.
  assert.equal(view.events.some((entry) => entry.id === "a-scout"), false);
  const text = JSON.stringify(view.events);
  assert.equal(text.includes("<scout_result"), false, "no scout_result markup reaches the view");
  assert.equal(text.includes('scout {"tasks"'), false, "no raw scout JSON reaches the view");
  // The agent's own events stay, tagged with its name for the row label.
  assert.equal(view.events.some((entry) => entry.agent === "a1"), true);
});

test("WEB-33 3c: deduplicates agents across repeated scout calls and falls back to lanes", () => {
  const { events, session } = spawnFixture();
  const twice = scoutSpawnView({ events: [...events, ...events], session });
  assert.equal(twice.spawns.length, 1, "two recorded scout rows still make one Spawn event per agent");
  // Live/lane-only sessions have no agent_runs: the lane labels and the agent
  // events still give one Spawn row with the aggregate tokens and elapsed time.
  const live = scoutSpawnView({
    events,
    lanes: [{ id: "a1", label: "repo-scan · scan the repo", status: "done", summary: "found it", steps: [] }],
    agentNames: { a1: "repo-scan" },
  });
  assert.equal(live.spawns.length, 1);
  const spawn = live.spawns[0];
  assert.ok(spawn !== undefined);
  assert.equal(spawn.name, "repo-scan");
  assert.equal(spawn.task, "scan the repo");
  assert.equal(spawn.status, "done");
  assert.equal(spawn.tokens, 150);
  assert.ok(spawn.elapsedMs !== null && spawn.elapsedMs > 0, "the elapsed time aggregates the agent's events");
  assert.equal(spawn.outcome, "found it");
});
