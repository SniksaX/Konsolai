// Contract render tests: every recorded SSE fixture is replayed through the
// pure live reducer and the resulting live state is rendered with
// react-dom/server, exactly the view a browser would show. The fixtures are the
// frames the shipped server really sent (internal/web/e2e_web17_test.go writes
// them), so this test proves the page cards, the Stop control and the final
// outcome+reason survive the real event order without throwing or duplicating.
//
// Run by `npm test` through tests/run-optional-tests.mjs, which builds this TSX
// file with Vite's SSR build (Node cannot load TSX directly).

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { ChatView } from "../../src/components/ChatView";
import type { ChatViewProps } from "../../src/components/ChatView";
import { ChangesView } from "../../src/components/ChangesView";
import { CommandResultView } from "../../src/components/CommandResultView";
import { ClearHistoryDialog } from "../../src/components/HistoryDialogs";
import { Sidebar } from "../../src/components/Sidebar";
import { TrajectoryView } from "../../src/components/TrajectoryView";
import { readCommandResult } from "../../src/commands";
import { readClearMetadata } from "../../src/history";
import { createLiveState, reduceLive, replayFrames } from "../../src/live";
import type { LiveState } from "../../src/live";
import { createDeduper } from "../../src/stream";
import type { Bootstrap, ProjectGroup, SessionDetail, TrajectoryResponse } from "../../src/types";

const NOW = 1_700_000_000_000;
// The Vite bundle runs from a temporary directory, so the runner passes the
// absolute fixture directory; a direct node run falls back to the source layout.
const HERE = dirname(fileURLToPath(import.meta.url));
const FIXTURES = process.env["KONSOLAI_LIVE_FIXTURES"] ?? join(HERE, "..", "fixtures", "live");

interface FixtureFinal {
  readonly status: string;
  readonly exit_code: number;
  readonly reason?: string;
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
  readonly frames: readonly FixtureFrame[];
  readonly expect: {
    readonly final: FixtureFinal;
    readonly cards: readonly string[];
  };
}

interface ReplayFrame {
  readonly id: string;
  readonly type: string;
  readonly data: unknown;
}

// A live turn always has its session selected; the page renders the empty
// state (no composer, no Stop) when session is null.
const SESSION = {
  id: "session-1",
  title: "live contract",
  status: "active",
  created_at: new Date(NOW).toISOString(),
  updated_at: new Date(NOW).toISOString(),
  messages: [],
  actions: [],
  file_changes: [],
} as unknown as SessionDetail;

const BOOTSTRAP = {
  version: "v1",
  app: "0.7.0",
  cwd: "/tmp/project",
  history: "not-saved",
  models: [{ name: "main", model: "test", remote: false, status: "checking" }],
  approval: "ask",
  capabilities: { web: true, trajectory: true, commands: true, files: true },
} as unknown as Bootstrap;

function loadFixtures(): Fixture[] {
  return readdirSync(FIXTURES)
    .filter((name) => name.endsWith(".json"))
    .sort()
    .map((name) => JSON.parse(readFileSync(join(FIXTURES, name), "utf8")) as Fixture);
}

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
  return fixture.frames.map((frame) => ({ id: frame.id, type: frame.event, data: innerPayload(frame.data) }));
}

/** statesOf replays the fixture once and returns the state after every frame. */
function statesOf(frames: readonly ReplayFrame[]): LiveState[] {
  const states: LiveState[] = [];
  let state = createLiveState(NOW);
  for (const frame of frames) {
    state = reduceLive(state, frame, { now: NOW });
    states.push(state);
  }
  return states;
}

function escapeHtml(text: string): string {
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#x27;");
}

/** includesText matches text React may have HTML-escaped. */
function includesText(html: string, text: string): boolean {
  if (text.length === 0) {
    return false;
  }
  return html.includes(text) || html.includes(escapeHtml(text));
}

function chatProps(state: LiveState, overrides: Partial<ChatViewProps> = {}): ChatViewProps {
  return {
    bootstrap: BOOTSTRAP,
    session: SESSION,
    loading: false,
    messages: [],
    activity: state.activity,
    plan: state.plan,
    question: state.question,
    streamText: state.streamText,
    busyLabel: state.busyLabel,
    stats: state.stats,
    notices: state.notices,
    turnActive: state.turn !== null,
    stopping: state.stopping,
    outcome: state.outcome,
    history: "not-saved",
    onSend: () => undefined,
    onStop: () => undefined,
    onAnswer: () => undefined,
    onRegenerate: () => undefined,
    onOpenTrajectory: () => undefined,
    ...overrides,
  };
}

function renderChat(state: LiveState, overrides: Partial<ChatViewProps> = {}): string {
  return renderToString(React.createElement(ChatView, chatProps(state, overrides)));
}

function trajectoryResponse(state: LiveState): TrajectoryResponse {
  return { events: state.trajectory } as unknown as TrajectoryResponse;
}

function renderTrajectory(state: LiveState): string {
  return renderToString(
    React.createElement(TrajectoryView, {
      trajectory: trajectoryResponse(state),
      session: null,
      loading: false,
      error: null,
      live: state.turn !== null,
      now: NOW,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    }),
  );
}

test("every fixture renders its final state with the recorded outcome and reason", () => {
  for (const fixture of loadFixtures()) {
    const frames = framesOf(fixture);
    const state = replayFrames(frames, { now: NOW });
    let html = "";
    assert.doesNotThrow(() => {
      html = renderChat(state);
    }, `${fixture.scenario}: ChatView threw on the final state`);
    const final = fixture.expect.final;
    // How it ended stands in the turn: the reason of a failure, once.
    const reason = final.reason ?? "";
    if (final.status === "failed" && reason.length > 0) {
      assert.ok(includesText(html, reason), `${fixture.scenario}: the reason ${JSON.stringify(reason)} is missing`);
    }
    assert.doesNotMatch(html, /exit \d+ ·|stats-footer/, `${fixture.scenario}: the old footer is back`);
  }
});

const STOP = 'aria-label="Stop';

test("the Stop control renders for every live frame and never after the outcome", () => {
  for (const fixture of loadFixtures()) {
    const frames = framesOf(fixture);
    let state = createLiveState(NOW);
    let checked = 0;
    for (const frame of frames) {
      state = reduceLive(state, frame, { now: NOW });
      if (frame.type === "turn_ended" || frame.type === "stream_closed") {
        continue;
      }
      const html = renderChat(state);
      assert.ok(html.includes(STOP), `${fixture.scenario}: no Stop control while frame ${frame.id} (${frame.type}) is live`);
      checked += 1;
    }
    assert.ok(checked > 0, `${fixture.scenario}: no live frame rendered`);
    const final = replayFrames(frames, { now: NOW });
    const finalHtml = renderChat(final);
    assert.ok(!finalHtml.includes(STOP), `${fixture.scenario}: the Stop control survives the outcome`);
  }
});

test("every expected card renders from its recorded state", () => {
  for (const fixture of loadFixtures()) {
    const frames = framesOf(fixture);
    const states = statesOf(frames);
    for (const card of fixture.expect.cards) {
      if (card === "plan") {
        const index = states.findIndex((state) => state.plan !== null);
        assert.ok(index >= 0, `${fixture.scenario}: no plan state was replayed`);
        const plan = states[index]?.plan;
        const html = renderChat(states[index] as LiveState);
        // The heading says "Plan", so the "plan: " in front of the summary is left out.
        assert.ok(html.includes('<section class="plan"'), `${fixture.scenario}: no plan in the chat`);
        const facts = [(plan?.summary ?? "").replace(/^plan:\s*/i, ""), ...(plan?.steps ?? []), ...(plan?.files ?? []), ...(plan?.commands ?? []), ...(plan?.mcp_tools ?? [])];
        for (const fact of facts) {
          assert.ok(includesText(html, fact), `${fixture.scenario}: the plan is missing ${fact}`);
        }
      } else if (card.startsWith("question:")) {
        const kind = card.slice("question:".length);
        const index = states.findIndex((state) => state.question !== null && state.question.kind === kind);
        assert.ok(index >= 0, `${fixture.scenario}: no ${kind} question state was replayed`);
        const question = states[index]?.question;
        const html = renderChat(states[index] as LiveState);
        // The plan stands above its question, so the card asks with its own words.
        const asksPlan = kind === "plan_approval";
        assert.ok(
          includesText(html, asksPlan ? "Run this plan?" : (question?.title ?? "").trim()),
          `${fixture.scenario}: the ${kind} card is missing its title`,
        );
        const words: Partial<Record<string, string>> = asksPlan ? { approve: "Run plan", approve_all: "Run it and ask less", reject: "Reject", quit: "Stop" } : {};
        const shown = /<div class="question-actions">([\s\S]*?)<\/div>/.exec(html)?.[1] ?? "";
        const labels = [...shown.matchAll(/<button[^>]*>([^<]*)</g)].map((match) => match[1] ?? "");
        const offered = (question?.choices ?? []).map((choice) => words[choice.decision] ?? escapeHtml(choice.label));
        assert.ok(offered.length > 0, `${fixture.scenario}: the ${kind} question offers nothing`);
        if (kind === "remote_confirm" || kind === "mcp_private") {
          offered.push("Stop"); // the message box with its Stop is away
        }
        assert.deepEqual([...labels].sort(), [...offered].sort(), `${fixture.scenario}: the ${kind} card has other choices`);
      } else if (card.startsWith("tool:")) {
        const name = card.slice("tool:".length);
        const index = states.findIndex((state) => state.activity.some((item) => item.tool === name));
        assert.ok(index >= 0, `${fixture.scenario}: no ${name} tool line was replayed`);
        const item = states[index]?.activity.find((entry) => entry.tool === name);
        const html = renderChat(states[index] as LiveState);
        // 0.7.1 A5: a row shows the server's display target ("Listed ." for
        // the summary "list ."); a frame from an older server keeps its summary.
        assert.ok(includesText(html, item?.target ?? item?.summary ?? ""), `${fixture.scenario}: the ${name} tool line is missing`);
      } else if (card === "answer:stream") {
        const index = states.findIndex((state) => state.streamText.length > 0 && state.outcome === null);
        assert.ok(index >= 0, `${fixture.scenario}: no streaming answer state was replayed`);
        const html = renderChat(states[index] as LiveState);
        assert.ok(includesText(html, states[index]?.streamText ?? ""), `${fixture.scenario}: the streamed answer is missing`);
      } else if (card === "answer:final") {
        const final = replayFrames(frames, { now: NOW });
        const html = renderChat(final);
        assert.ok(includesText(html, final.streamText), `${fixture.scenario}: the final answer is missing`);
        assert.ok(
          final.trajectory.some((event) => event.id === "live-answer" && event.result === "final answer"),
          `${fixture.scenario}: the final answer never reached the trajectory`,
        );
      } else {
        assert.fail(`${fixture.scenario}: unknown card token ${card}`);
      }
    }
  }
});

test("the live trajectory renders during the turn and after it", () => {
  for (const fixture of loadFixtures()) {
    const frames = framesOf(fixture);
    const states = statesOf(frames);
    const liveIndex = states.findIndex((state) => state.turn !== null && state.trajectory.length > 0);
    assert.ok(liveIndex >= 0, `${fixture.scenario}: no live trajectory state was replayed`);
    let liveHtml = "";
    assert.doesNotThrow(() => {
      liveHtml = renderTrajectory(states[liveIndex] as LiveState);
    }, `${fixture.scenario}: TrajectoryView threw while live`);
    assert.ok(includesText(liveHtml, "Trajectory"), `${fixture.scenario}: the trajectory heading is missing`);
    assert.ok(includesText(liveHtml, "live"), `${fixture.scenario}: the live trajectory badge is missing`);
    const final = replayFrames(frames, { now: NOW });
    let finalHtml = "";
    assert.doesNotThrow(() => {
      finalHtml = renderTrajectory(final);
    }, `${fixture.scenario}: TrajectoryView threw on the final state`);
    assert.ok(!finalHtml.includes("tag--live"), `${fixture.scenario}: the final trajectory still shows the live badge`);
    assert.ok(finalHtml.includes("event-list"), `${fixture.scenario}: the final trajectory has no event list`);
  }
});

test("replaying a sequence twice renders the same view without duplicates", () => {
  for (const fixture of loadFixtures()) {
    const frames = framesOf(fixture);
    const once = replayFrames(frames, { now: NOW });
    const dedupe = createDeduper();
    const doubled = frames.concat(frames).filter((frame) => dedupe(frame.id));
    const twice = replayFrames(doubled, { now: NOW });
    assert.equal(renderChat(twice), renderChat(once), `${fixture.scenario}: the doubled replay rendered differently`);
    assert.equal(renderTrajectory(twice), renderTrajectory(once), `${fixture.scenario}: the doubled trajectory rendered differently`);
  }
});

// ---------------------------------------------------------------------------
// WEB-18 Q1: the recorded page API bodies rendered with the real page
// components (web/tests/fixtures/live/api/*.json). These are the same responses
// the real server sends (recorded by internal/web/e2e_web18_test.go); the page
// renderers must turn them into the documented cards without throwing.
// ---------------------------------------------------------------------------

const API_FIXTURES = join(FIXTURES, "api");

interface APIStep {
  readonly method: string;
  readonly path: string;
  readonly status: number;
  readonly body?: unknown;
}

interface APIFixture {
  readonly version: number;
  readonly scenario: string;
  readonly steps: readonly APIStep[];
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

test("the recorded command result renders through the real command card", () => {
  const fixture = apiFixture("command-history");
  const body = fixture.steps[0]?.body;
  const result = readCommandResult(body);
  assert.ok(result.items.length > 0);
  const run = { id: "recorded-income", name: "history", args: [] as string[], state: "ok" as const, result, error: null };
  let html = "";
  assert.doesNotThrow(() => {
    html = renderToString(React.createElement(CommandResultView, { run }));
  });
  assert.match(html, /command-run/);
  assert.match(html, /First stored session/);
  assert.match(html, /Second stored session/);
});

test("the recorded rename list renders the renamed session in the sidebar", () => {
  const fixture = apiFixture("session-rename");
  const body = record(fixture.steps[1]?.body);
  const projects = (body["projects"] ?? []) as ProjectGroup[];
  let html = "";
  assert.doesNotThrow(() => {
    html = renderToString(
      React.createElement(Sidebar, {
        side: "code",
        onSide: () => undefined,
        projects,
        selectedId: null,
        search: "",
        onSearch: () => undefined,
        onSelect: () => undefined,
        onNewSession: () => undefined,
        onClose: () => undefined,
        onOpenHome: () => undefined,
        onOpenUsage: () => undefined,
        onOpenSettings: () => undefined,
        page: null,
      }),
    );
  });
  assert.match(html, /Renamed title/);
  assert.equal(html.includes("Original title"), false, "the sidebar still shows the old title");
});

test("the recorded delete leaves no deleted session in the sidebar", () => {
  const fixture = apiFixture("session-delete");
  const last = fixture.steps[fixture.steps.length - 1];
  const projects = (record(last?.body)["projects"] ?? []) as ProjectGroup[];
  const html = renderToString(
    React.createElement(Sidebar, {
      side: "code",
      onSide: () => undefined,
      projects,
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
      onOpenHome: () => undefined,
      onOpenUsage: () => undefined,
      onOpenSettings: () => undefined,
      page: null,
    }),
  );
  assert.equal(html.includes("Delete this session"), false);
});

test("the recorded clear metadata builds the real clear dialog", () => {
  const fixture = apiFixture("history-clear-metadata");
  const metadata = readClearMetadata(fixture.steps[0]?.body);
  assert.ok(metadata !== null, "readClearMetadata dropped the recorded metadata");
  assert.equal(metadata?.scopes.length, 2);
  let html = "";
  assert.doesNotThrow(() => {
    html = renderToString(
      React.createElement(ClearHistoryDialog, {
        metadata,
        loading: false,
        error: null,
        scope: "project",
        typed: "clear project history",
        includeFacts: false,
        busy: false,
        onScopeChange: () => undefined,
        onTypedChange: () => undefined,
        onIncludeFactsChange: () => undefined,
        onConfirm: () => undefined,
        onCancel: () => undefined,
      }),
    );
  });
  assert.match(html, /This project/);
  assert.match(html, /clear project history/);
  assert.match(html, /Also delete remembered facts/);
});

test("the recorded capped diff renders through the real Changes view", () => {
  const fixture = apiFixture("session-changes");
  const session = fixture.steps[0]?.body as unknown as SessionDetail;
  const changes = session.file_changes ?? [];
  const capped = changes.find((change) => change.diff_truncated === true);
  assert.ok(capped !== undefined, "the fixture has no capped diff");
  let html = "";
  assert.doesNotThrow(() => {
    html = renderToString(
      React.createElement(ChangesView, { session, onRefresh: () => undefined }),
    );
  });
  assert.match(html, /file-2\.txt/);
  assert.match(html, /truncated/);
});

test("the recorded bounded message page renders without duplicates", () => {
  const fixture = apiFixture("session-paging");
  const first = record(fixture.steps[0]?.body) as unknown as SessionDetail;
  const older = record(fixture.steps[1]?.body) as unknown as SessionDetail;
  assert.ok(Array.isArray(first.messages) && first.messages.length === 2);
  assert.ok(Array.isArray(older.messages) && older.messages.length > 0);
  const firstSeqs = new Set((first.messages ?? []).map((message) => message.seq));
  for (const message of older.messages ?? []) {
    assert.equal(firstSeqs.has(message.seq), false, `message seq ${message.seq} appears on both pages`);
  }
  const html = renderToString(
    React.createElement(ChatView, chatProps(createLiveState(NOW), {
      messages: (first.messages ?? []).map((message) => ({
        seq: message.seq,
        role: message.role,
        content: message.content,
        html: message.html,
        live: false,
      })),
      session: first,
    })),
  );
  assert.match(html, /stored message 7/);
  assert.equal(html.includes("stored message 4"), false, "the first page rendered an older message");
});
