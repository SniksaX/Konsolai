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

// ---------------------------------------------------------------------------
// WEB-18 Q1: recorded page request/response scenarios (web/tests/fixtures/live/
// api/*.json). The T1 fixtures above are SSE frame sequences replayed through
// the live reducer; these are the page's non-stream exchanges (commands, session
// rename/delete, history clear, later bounded pages) recorded through the real
// server. Here the recorded bodies are replayed through the same defensive
// readers the page uses, so a server contract change that the page cannot read
// fails this test even before the SSR render tests run.
// ---------------------------------------------------------------------------

const API_FIXTURES = join(HERE, "..", "fixtures", "live", "api");

interface APIStep {
  readonly method: string;
  readonly path: string;
  readonly status: number;
  readonly body?: unknown;
}

interface APIFixture {
  readonly version: number;
  readonly scenario: string;
  readonly description: string;
  readonly steps: readonly APIStep[];
  readonly expect: { readonly cards: readonly string[] };
}

function loadAPIFixtures(): APIFixture[] {
  return readdirSync(API_FIXTURES)
    .filter((name) => name.endsWith(".json"))
    .sort()
    .map((name) => JSON.parse(readFileSync(join(API_FIXTURES, name), "utf8")) as APIFixture);
}

function apiFixture(scenario: string): APIFixture {
  const fixture = loadAPIFixtures().find((item) => item.scenario === scenario);
  assert.ok(fixture !== undefined, `API fixture ${scenario} is missing`);
  return fixture;
}

function record(value: unknown): Record<string, unknown> {
  assert.ok(value !== null && typeof value === "object" && !Array.isArray(value));
  return value as Record<string, unknown>;
}

function rows(value: unknown): readonly unknown[] {
  assert.ok(Array.isArray(value));
  return value as readonly unknown[];
}

test("the recorded API fixture set covers the WEB-18 page contract", () => {
  const fixtures = loadAPIFixtures();
  assert.ok(fixtures.length >= 8, `expected the page API matrix, found ${fixtures.length} fixtures`);
  const names = new Set(fixtures.map((fixture) => fixture.scenario));
  for (const required of [
    "commands-list",
    "command-history",
    "command-refusals",
    "session-rename",
    "session-delete",
    "history-clear-metadata",
    "history-clear-project",
    "history-clear-all",
    "session-paging",
    "session-changes",
  ]) {
    assert.ok(names.has(required), `the ${required} API fixture is missing`);
  }
  for (const fixture of fixtures) {
    assert.equal(fixture.version, 2, `${fixture.scenario}: fixture version`);
    assert.ok(fixture.steps.length > 0, `${fixture.scenario}: no steps`);
    assert.ok(fixture.expect.cards.length > 0, `${fixture.scenario}: no expected cards`);
    for (const step of fixture.steps) {
      assert.ok(typeof step.method === "string" && step.method.length > 0);
      assert.ok(step.path.startsWith("/api/"), `${fixture.scenario}: step path ${step.path}`);
      assert.ok(step.status >= 200 && step.status < 600, `${fixture.scenario}: step status ${step.status}`);
    }
  }
});

test("the command list fixture is the documented class split and only data runs", () => {
  const listing = apiFixture("commands-list");
  assert.equal(listing.steps.length, 1);
  const body = record(listing.steps[0]?.body);
  const commands = rows(body["commands"]).map((item) => record(item));
  assert.ok(commands.length > 30, `command list has ${commands.length} rows`);
  const counts: Record<string, number> = {};
  const byName = new Map<string, Record<string, unknown>>();
  for (const command of commands) {
    const name = typeof command["name"] === "string" ? command["name"] : "";
    const className = typeof command["class"] === "string" ? command["class"] : "";
    assert.ok(name.length > 0 && typeof command["summary"] === "string");
    counts[className] = (counts[className] ?? 0) + 1;
    byName.set(name, command);
    if (command["runnable"] === true) {
      assert.equal(className, "data", `runnable command ${name} has class ${className}`);
    }
  }
  assert.equal(counts["data"], 20);
  assert.equal(counts["interactive"], 11);
  assert.equal(counts["terminal_only"], 11);
  assert.equal(byName.get("set")?.["runnable"], false);
  assert.equal(byName.get("exit")?.["runnable"], false);
  assert.equal(byName.get("history")?.["runnable"], true);
  assert.equal(byName.get("agents")?.["class"], "data");
  assert.equal(byName.get("agents")?.["runnable"], true);
});

test("the data command fixture replays as a table result the page can render", () => {
  const run = apiFixture("command-history");
  assert.equal(run.steps.length, 1);
  assert.equal(run.steps[0]?.status, 200);
  const body = record(run.steps[0]?.body);
  assert.equal(body["command"], "history");
  assert.equal(body["exit_code"], 0);
  const result = record(body["result"]);
  assert.equal(result["version"], 1);
  const items = rows(result["items"]).map((item) => record(item));
  assert.ok(items.length > 0);
  for (const item of items) {
    assert.equal(item["version"], 1);
    assert.equal(item["type"], "table");
    const data = record(item["data"]);
    const tableRows = rows(data["rows"]);
    assert.ok(tableRows.length > 0, "the history result table has no rows");
    for (const row of tableRows) {
      assert.ok(rows(row).length > 0);
      for (const cell of rows(row)) {
        const value = record(cell);
        assert.ok(typeof value["text"] === "string");
      }
    }
  }
});

test("the refused command fixture keeps the exact refusal contract", () => {
  const refusals = apiFixture("command-refusals");
  assert.equal(refusals.steps.length, 2);
  const forbidden = refusals.steps[0];
  assert.equal(forbidden?.status, 403);
  const forbiddenBody = record(record(forbidden?.body)["error"]);
  assert.equal(forbiddenBody["code"], "forbidden");
  assert.equal(forbiddenBody["message"], "command is not runnable from the web page");
  const unknown = refusals.steps[1];
  assert.equal(unknown?.status, 400);
  const unknownBody = record(record(unknown?.body)["error"]);
  assert.equal(unknownBody["code"], "bad_request");
  assert.equal(unknownBody["message"], "unknown command");
});

test("the rename fixture carries the normalized title through every read", () => {
  const rename = apiFixture("session-rename");
  assert.equal(rename.steps.length, 3);
  const patch = record(rename.steps[0]?.body);
  assert.equal(patch["title"], "Renamed title");
  const sessionID = patch["id"];
  assert.ok(typeof sessionID === "string" && sessionID.length > 0);
  const list = rows(record(rename.steps[1]?.body)["projects"]).map((project) => record(project));
  const listed = list.flatMap((project) => rows(project["sessions"]).map((row) => record(row)));
  assert.ok(listed.some((row) => row["title"] === "Renamed title"));
  const detail = record(rename.steps[2]?.body);
  assert.equal(detail["id"], sessionID);
  assert.equal(detail["title"], "Renamed title");
});

test("the delete fixture removes the session and turns its detail into a plain 404", () => {
  const remove = apiFixture("session-delete");
  assert.equal(remove.steps.length, 3);
  assert.equal(remove.steps[0]?.status, 204);
  assert.equal(remove.steps[1]?.status, 404);
  const notFound = record(record(remove.steps[1]?.body)["error"]);
  assert.equal(notFound["code"], "not_found");
  assert.equal(notFound["message"], "session not found");
  const projects = rows(record(remove.steps[2]?.body)["projects"]);
  assert.equal(projects.length, 0, "the session list still has a project after the delete");
});

test("the paging fixture keeps the bounded pages and the validated 400s", () => {
  const fixture = apiFixture("session-paging");
  assert.equal(fixture.steps.length, 4);
  const first = record(fixture.steps[0]?.body);
  const firstMessages = rows(first["messages"]).map((message) => record(message));
  assert.equal(firstMessages.length, 2);
  assert.equal(first["has_more"], true);
  assert.ok(typeof first["next_cursor"] === "string" && (first["next_cursor"] as string).length > 0);
  const second = record(fixture.steps[1]?.body);
  const older = rows(second["messages"]).map((message) => record(message));
  assert.ok(older.length > 0, "the older page is empty");
  const firstOldest = Math.min(...firstMessages.map((message) => message["seq"] as number));
  for (const message of older) {
    assert.ok((message["seq"] as number) < firstOldest, "the older page overlaps the first page");
  }
  for (const step of [fixture.steps[2], fixture.steps[3]]) {
    assert.equal(step?.status, 400);
    const error = record(record(step?.body)["error"]);
    assert.equal(error["code"], "bad_request");
    assert.ok(error["message"] === "invalid limit" || error["message"] === "invalid cursor");
  }
});

test("the changes fixture caps the oversized diff and marks it", () => {
  const fixture = apiFixture("session-changes");
  assert.equal(fixture.steps.length, 1);
  const body = record(fixture.steps[0]?.body);
  const changes = rows(body["file_changes"]).map((change) => record(change));
  assert.ok(changes.length >= 2, "the changes fixture has too few rows");
  const capped = changes.filter((change) => change["diff_truncated"] === true);
  assert.equal(capped.length, 1, "exactly one diff is oversized");
  const item = capped[0];
  assert.ok(item !== undefined);
  assert.ok((item["diff_bytes"] as number) > (item["diff"] as string).length);
  assert.match(item["diff"] as string, /diff truncated/);
  const small = changes.find((change) => change["diff_truncated"] === false);
  assert.ok(small !== undefined, "the small diff must stay untruncated");
});

test("the clear fixtures keep the scope phrases and the deleted counts", () => {
  const metadata = record(apiFixture("history-clear-metadata").steps[0]?.body);
  const scopes = rows(metadata["scopes"]).map((scope) => record(scope));
  assert.deepEqual(
    scopes.map((scope) => [scope["scope"], scope["confirm"]]),
    [
      ["project", "clear project history"],
      ["all", "clear all history"],
    ],
  );
  assert.equal(metadata["include_facts_default"], false);
  for (const name of ["history-clear-project", "history-clear-all"]) {
    const fixture = apiFixture(name);
    const body = record(fixture.steps[0]?.body);
    const deleted = record(body["deleted"]);
    assert.ok(typeof deleted["sessions"] === "number" && (deleted["sessions"] as number) > 0, `${name}: no session count`);
    assert.equal(body["include_facts"], false);
    assert.equal(deleted["user_facts"], 0);
    assert.equal(deleted["project_facts"], 0);
  }
  // clear all keeps another profile's session readable (the recorded detail).
  const clearAll = apiFixture("history-clear-all");
  assert.equal(clearAll.steps[1]?.status, 200);
  assert.equal(record(clearAll.steps[1]?.body)["title"], "Another profile session");
});
