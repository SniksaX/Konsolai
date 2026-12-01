// Contract replay tests: every recorded SSE fixture the shipped server produced
// (internal/web/e2e_web17_test.go writes web/tests/fixtures/live/*.json) is
// replayed through the pure live reducer from src/live.ts. This is the guard
// between the server contract and the page: the frames are not synthesised here,
// they are the exact order and payloads a browser receives, so a reducer that
// throws, drops a card, invents an outcome or duplicates state on a replay fails.
//
// Run by `npm test` through tests/run-optional-tests.mjs; no React, no DOM.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  attachActiveTurn,
  createLiveState,
  readActiveTurn,
  reduceLive,
  replayFrames,
} from "../../src/live.ts";
import type { LiveState } from "../../src/live.ts";
import { createDeduper } from "../../src/stream.ts";

// A fixed wall clock keeps running durations and trajectory timestamps stable.
const NOW = 1_700_000_000_000;
const HERE = dirname(fileURLToPath(import.meta.url));
const FIXTURES = join(HERE, "..", "fixtures", "live");

interface FixtureFinal {
  readonly status: string;
  readonly exit_code: number;
  readonly reason?: string;
}

interface FixtureExpect {
  readonly final: FixtureFinal;
  readonly cards: readonly string[];
}

interface FixtureFrame {
  readonly id: string;
  readonly event: string;
  readonly data: unknown;
}

interface Fixture {
  readonly version: number;
  readonly scenario: string;
  readonly description: string;
  readonly segments: number;
  readonly keepalives?: number;
  readonly reconnect_after_id?: string;
  readonly frames: readonly FixtureFrame[];
  readonly expect: FixtureExpect;
}

/** One normalised frame as src/api.ts hands it to the reducer. */
interface ReplayFrame {
  readonly id: string;
  readonly type: string;
  readonly data: unknown;
}

function loadFixtures(): Fixture[] {
  const names = readdirSync(FIXTURES)
    .filter((name) => name.endsWith(".json"))
    .sort();
  return names.map((name) => JSON.parse(readFileSync(join(FIXTURES, name), "utf8")) as Fixture);
}

function fixtureByName(name: string): Fixture {
  const fixture = loadFixtures().find((item) => item.scenario === name);
  assert.ok(fixture !== undefined, `fixture ${name}.json is missing`);
  return fixture;
}

/**
 * innerPayload strips the versioned SSE envelope: the real client's parseFrame
 * stores parsed["data"] as the frame data, so the reducer sees the inner object.
 * stream_closed carries no envelope on the wire and passes through unchanged.
 */
function innerPayload(envelope: unknown): unknown {
  if (envelope !== null && typeof envelope === "object" && !Array.isArray(envelope)) {
    const record = envelope as Record<string, unknown>;
    if (record["version"] === 1 && "data" in record) {
      return record["data"];
    }
  }
  return envelope;
}

function framesOf(fixture: Fixture): ReplayFrame[] {
  return fixture.frames.map((frame) => ({
    id: frame.id,
    type: frame.event,
    data: innerPayload(frame.data),
  }));
}

function finalReason(fixture: Fixture): string {
  return fixture.expect.final.reason ?? "";
}

test("the recorded fixture set covers the page contract", () => {
  const fixtures = loadFixtures();
  assert.ok(fixtures.length >= 10, `expected the full contract matrix, found ${fixtures.length} fixtures`);
  const names = new Set(fixtures.map((fixture) => fixture.scenario));
  for (const required of [
    "answer",
    "lookup-tool-lines",
    "build-plan-approved",
    "build-plan-rejected",
    "sensitive-write",
    "run-written-file",
    "remote-confirm-yes",
    "remote-confirm-no",
    "cancel-silent-model-call",
    "cancel-pending-question",
    "failed-provider",
    "long-silence",
    "reattach-after-drop",
  ]) {
    assert.ok(names.has(required), `the ${required} fixture is missing`);
  }
  for (const fixture of fixtures) {
    assert.equal(fixture.version, 1, `${fixture.scenario}: fixture version`);
    assert.ok(fixture.frames.length >= 2, `${fixture.scenario}: too few frames`);
    assert.equal(fixture.frames[0]?.event, "turn_started", `${fixture.scenario}: first frame`);
    const tail = fixture.frames.slice(-2).map((frame) => frame.event);
    assert.deepEqual(tail, ["turn_ended", "stream_closed"], `${fixture.scenario}: stream tail`);
  }
});

test("every recorded sequence replays to its recorded outcome", () => {
  for (const fixture of loadFixtures()) {
    let state: LiveState;
    assert.doesNotThrow(() => {
      state = replayFrames(framesOf(fixture), { now: NOW });
    }, `${fixture.scenario}: replay threw`);
    state = replayFrames(framesOf(fixture), { now: NOW });
    assert.notEqual(state.outcome, null, `${fixture.scenario}: no outcome`);
    assert.equal(state.outcome?.status, fixture.expect.final.status, `${fixture.scenario}: outcome status`);
    assert.equal(state.outcome?.exitCode, fixture.expect.final.exit_code, `${fixture.scenario}: exit code`);
    assert.equal(state.outcome?.reason ?? "", finalReason(fixture), `${fixture.scenario}: reason`);
    assert.equal(state.turn, null, `${fixture.scenario}: a finished turn is still followed`);
    assert.equal(state.question, null, `${fixture.scenario}: a finished turn still has a question`);
    assert.equal(state.stopping, false, `${fixture.scenario}: stopping is stuck on`);
  }
});

test("the stop control is available for every live frame and gone after the outcome", () => {
  for (const fixture of loadFixtures()) {
    let state = createLiveState(NOW);
    let liveFrames = 0;
    for (const frame of framesOf(fixture)) {
      if (frame.type === "turn_ended") {
        assert.notEqual(state.turn, null, `${fixture.scenario}: the turn vanished before turn_ended`);
        state = reduceLive(state, frame, { now: NOW });
        assert.equal(state.turn, null, `${fixture.scenario}: the turn is still followed after turn_ended`);
        continue;
      }
      state = reduceLive(state, frame, { now: NOW });
      if (frame.type === "stream_closed") {
        continue;
      }
      assert.notEqual(state.turn, null, `${fixture.scenario}: no turn while frame ${frame.id} (${frame.type}) is live`);
      liveFrames += 1;
    }
    assert.ok(liveFrames > 0, `${fixture.scenario}: no live frame at all`);
  }
});

interface Evidence {
  plan: boolean;
  questions: Set<string>;
  tools: Set<string>;
  streaming: boolean;
  finalAnswer: boolean;
}

test("every expected card appears in the replayed state", () => {
  for (const fixture of loadFixtures()) {
    const evidence: Evidence = {
      plan: false,
      questions: new Set<string>(),
      tools: new Set<string>(),
      streaming: false,
      finalAnswer: false,
    };
    let state = createLiveState(NOW);
    const note = (next: LiveState): void => {
      if (next.plan !== null) {
        evidence.plan = true;
      }
      if (next.question !== null) {
        evidence.questions.add(next.question.kind);
      }
      for (const item of next.activity) {
        evidence.tools.add(item.tool);
      }
      if (next.streamText.length > 0) {
        evidence.streaming = true;
      }
      if (next.trajectory.some((event) => event.id === "live-answer" && event.result === "final answer")) {
        evidence.finalAnswer = true;
      }
    };
    for (const frame of framesOf(fixture)) {
      state = reduceLive(state, frame, { now: NOW });
      note(state);
    }
    for (const card of fixture.expect.cards) {
      if (card === "plan") {
        assert.ok(evidence.plan, `${fixture.scenario}: the plan card never appeared`);
      } else if (card.startsWith("question:")) {
        const kind = card.slice("question:".length);
        assert.ok(evidence.questions.has(kind), `${fixture.scenario}: the ${kind} question card never appeared`);
      } else if (card.startsWith("tool:")) {
        const name = card.slice("tool:".length);
        assert.ok(evidence.tools.has(name), `${fixture.scenario}: the ${name} tool line never appeared`);
      } else if (card === "answer:stream") {
        assert.ok(evidence.streaming, `${fixture.scenario}: no streamed answer text appeared`);
      } else if (card === "answer:final") {
        assert.ok(evidence.finalAnswer, `${fixture.scenario}: no final answer block appeared`);
      } else {
        assert.fail(`${fixture.scenario}: unknown card token ${card}`);
      }
    }
  }
});

/** The parts of the live state a duplicate replay must not change. */
function stableState(state: LiveState): unknown {
  return {
    outcome: state.outcome,
    plan: state.plan,
    question: state.question,
    streamText: state.streamText,
    busyLabel: state.busyLabel,
    stats: state.stats,
    turn: state.turn,
    stopping: state.stopping,
    reconnecting: state.reconnecting,
    activity: state.activity.map((item) => [item.id, item.tool, item.status, item.meta, item.reason]),
    trajectory: state.trajectory.map((event) => event.id),
    notices: state.notices.map((notice) => [notice.level, notice.text]),
  };
}

test("replaying the same sequence twice adds no duplicate state", () => {
  for (const fixture of loadFixtures()) {
    const frames = framesOf(fixture);
    const once = replayFrames(frames, { now: NOW });
    // The real stream path drops a repeated SSE id before the reducer sees it
    // (createDeduper in src/api.ts); replay the same sequence twice through that
    // same rule and require a byte-identical stable state.
    const dedupe = createDeduper();
    const doubled = frames.concat(frames).filter((frame) => dedupe(frame.id));
    const twice = replayFrames(doubled, { now: NOW });
    assert.deepEqual(stableState(twice), stableState(once), `${fixture.scenario}: duplicate replay changed the state`);
    const ids = twice.trajectory.map((event) => event.id);
    assert.equal(new Set(ids).size, ids.length, `${fixture.scenario}: the trajectory has duplicate ids`);
    const activityIds = twice.activity.map((item) => item.id);
    assert.equal(new Set(activityIds).size, activityIds.length, `${fixture.scenario}: duplicate activity lines`);
  }
});

test("an unknown frame is ignored without throwing", () => {
  const state = createLiveState(NOW);
  let next: LiveState;
  assert.doesNotThrow(() => {
    next = reduceLive(state, { id: "99", type: "mystery_event", data: { anything: true } }, { now: NOW });
  });
  next = reduceLive(state, { id: "99", type: "mystery_event", data: { anything: true } }, { now: NOW });
  assert.deepEqual(next, state);
});

test("the reattach fixture resumes from the active-turn snapshot and replays its question once", () => {
  const fixture = fixtureByName("reattach-after-drop");
  assert.equal(fixture.segments, 2, "the reattach fixture must be recorded across two connections");
  const frames = framesOf(fixture);
  const questionFrame = frames.find((frame) => frame.type === "question");
  assert.ok(questionFrame !== undefined, "the reattach fixture has no pending question");
  const question = questionFrame.data as { question_id: string; title: string };
  assert.ok(typeof question.question_id === "string" && question.question_id.length > 0);
  const lastEventId = Number(questionFrame.id);

  // GET /api/turns/active as the server sends it: the snapshot names the running
  // turn, the one pending question and the newest ring id at snapshot time.
  const snapshot = {
    turn_id: "turn-1",
    session_id: "session-1",
    status: "running",
    started_at: new Date(NOW).toISOString(),
    intent: "build",
    model: "test",
    pending_question: question,
    last_event_id: lastEventId,
  };
  const active = readActiveTurn(snapshot);
  assert.notEqual(active, null, "readActiveTurn dropped the snapshot");
  const attached = replayFrames(frames, { now: NOW, initial: attachActiveTurn(active as never, NOW) });
  assert.equal(attached.outcome?.status, fixture.expect.final.status, "the reattached replay ended differently");
  const accepted = attached.trajectory.filter((event) => event.id.startsWith("live-question-"));
  assert.equal(accepted.length, 1, `the pending question was replayed ${accepted.length} times, want 1`);
  assert.equal(accepted[0]?.id, `live-question-${question.question_id}`);

  // The stale-replay guard: a replayed question whose id the snapshot does not
  // name is an old ring frame and must not become the pending card.
  const stale = readActiveTurn({
    ...snapshot,
    pending_question: { ...question, question_id: "q-old" },
  });
  assert.notEqual(stale, null);
  const staleReplay = replayFrames(frames, { now: NOW, initial: attachActiveTurn(stale as never, NOW) });
  assert.equal(
    staleReplay.trajectory.filter((event) => event.id.startsWith("live-question-")).length,
    0,
    "a stale replayed question was accepted",
  );
});
