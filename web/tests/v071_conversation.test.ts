// 0.7.1 A2-A8/A15/A16/A20-A22: the per-turn conversation model, over REAL
// session details and frames captured from the running server.
import test from "node:test";
import assert from "node:assert/strict";

import { buildConversation } from "../src/conversation.ts";
import type { TurnView } from "../src/conversation.ts";
import { beginTurn, replayFrames, setOptimisticUser } from "../src/live.ts";
import type { SessionDetail } from "../src/types.ts";
import { frames, loadJSON } from "./v071/fixtures.ts";

const NOW = Date.parse("2026-12-05T14:57:30Z");

function rowFacts(turn: TurnView): string[] {
  return turn.work.rows
    .filter((row) => row.narration !== true)
    .map((row) => [row.verb, row.target, row.filePath ?? "", row.status, row.chip ?? "", row.added ?? "", row.removed ?? ""].join("|"));
}

test("v071 conversation: one turn per user message, in order", () => {
  const session = loadJSON<SessionDetail>("two-turn-detail.json");
  const turns = buildConversation({ session, turnActive: false, now: NOW });
  assert.equal(turns.length, 2);
  assert.equal(turns[0]?.userText, "create a small db module");
  assert.equal(turns[1]?.userText, "what does it do?");
  assert.match(turns[0]?.answerText ?? "", /Added a db module/);
  assert.match(turns[1]?.answerText ?? "", /scripted answer/);
  // The second turn did no work: it has no rows of the first turn.
  assert.equal(turns[1]?.work.rows.filter((row) => row.narration !== true).length, 0);
});

test("v071 conversation: stored rows name their target, link real paths and carry outcomes", () => {
  const session = loadJSON<SessionDetail>("two-turn-detail.json");
  const [first] = buildConversation({ session, turnActive: false, now: NOW });
  assert.deepEqual(rowFacts(first!), [
    "Listed|.||ok|||",
    "Created|src/db.ts|src/db.ts|ok||5|",
    "Created|src/app.ts|src/app.ts|ok||3|",
    "Ran|echo ok||ok|exit 0||",
    "Ran|ls missing-dir||error|exit 2||",
    "Ran|sudo ls||blocked|blocked||",
    "Ran|sleep 5||timeout|timeout||",
  ]);
  const blocked = first!.work.rows.find((row) => row.target === "sudo ls");
  assert.match(blocked?.reason ?? "", /denied by rule privilege/);
});

test("v071 conversation: live rows are identical to the stored rows of the same turn", () => {
  const stored = buildConversation({ session: loadJSON<SessionDetail>("build-detail.json"), turnActive: false, now: NOW });
  let live = setOptimisticUser(beginTurn("s", NOW - 30_000), "create a small db module");
  live = replayFrames(frames("build-frames.json"), { now: NOW, initial: live });
  const empty: SessionDetail = { ...loadJSON<SessionDetail>("build-detail.json"), messages: [], actions: [], file_changes: [], turns: [] };
  const liveTurns = buildConversation({ session: empty, live, turnActive: false, now: NOW });
  assert.equal(liveTurns.length, 1);
  assert.equal(liveTurns[0]?.live, true);
  assert.deepEqual(rowFacts(liveTurns[0]!), rowFacts(stored[0]!));
});

test("v071 conversation: a plan-gate refusal is a muted waiting row, live and stored", () => {
  const stored = buildConversation({ session: loadJSON<SessionDetail>("eager-detail.json"), turnActive: false, now: NOW });
  const waitingStored = stored[0]?.work.rows.find((row) => row.status === "waiting");
  assert.equal(waitingStored?.chip, "waiting for plan approval");
  assert.equal(waitingStored?.target, "notes.md");
  const live = replayFrames(frames("eager-frames.json"), { now: NOW, initial: setOptimisticUser(beginTurn("s", NOW), "eager: add the notes") });
  const empty: SessionDetail = { ...loadJSON<SessionDetail>("eager-detail.json"), messages: [], actions: [], file_changes: [], turns: [] };
  const waitingLive = buildConversation({ session: empty, live, turnActive: false, now: NOW })[0]?.work.rows.find((row) => row.status === "waiting");
  assert.equal(waitingLive?.chip, "waiting for plan approval");
});

test("v071 conversation: exit not recorded only on a legacy row", () => {
  const session = loadJSON<SessionDetail>("build-detail.json");
  const legacy: SessionDetail = {
    ...session,
    actions: [{ seq: 3, tool: "run_shell", kind: "readonly", decision: "auto", is_error: false, duration_ms: 4, output: "ok", command: "make" }],
    file_changes: [],
  };
  const rows = buildConversation({ session: legacy, turnActive: false, now: NOW })[0]?.work.rows ?? [];
  assert.equal(rows.find((row) => row.target === "make")?.chip, "exit not recorded");
  const current = buildConversation({ session, turnActive: false, now: NOW })[0]?.work.rows ?? [];
  assert.equal(current.some((row) => row.chip === "exit not recorded"), false);
});

test("v071 conversation: the header states wall time, actions, files and commands", () => {
  const [first] = buildConversation({ session: loadJSON<SessionDetail>("two-turn-detail.json"), turnActive: false, now: NOW });
  assert.equal(first?.work.header.title, "Worked for 2.6s · 7 actions · 2 files · 4 commands");
  assert.equal(first?.footer?.model, "fake-model");
  assert.equal(first?.footer?.durationLabel, "2.6s");
});

test("v071 conversation: the running turn ticks from its server start and lands last", () => {
  const session = loadJSON<SessionDetail>("build-detail.json");
  let live = setOptimisticUser(beginTurn(session.id, NOW), "what does it do?");
  const answer = frames("answer-frames.json");
  live = replayFrames(answer.slice(0, 1), { now: Date.parse("2026-12-05T14:57:09.100Z"), initial: live });
  const started = live.turnStartedAt ?? 0;
  const turns = buildConversation({ session, live, turnActive: true, now: started + 12_400 });
  assert.equal(turns.length, 2);
  assert.equal(turns[1]?.live, true);
  assert.equal(turns[1]?.userText, "what does it do?");
  assert.equal(turns[1]?.work.header.running, true);
  assert.match(turns[1]?.work.header.title ?? "", /^Working for 12\.4s/);
  // The running turn has no footer yet.
  assert.equal(turns[1]?.footer, null);
});

test("v071 conversation: a reattached turn reuses the stored user message", () => {
  const session = loadJSON<SessionDetail>("build-detail.json");
  const partial: SessionDetail = { ...session, messages: session.messages.slice(0, 1), actions: [], file_changes: [], turns: [] };
  const live = replayFrames(frames("build-frames.json").slice(0, 60), { now: NOW });
  const turns = buildConversation({ session: partial, live, turnActive: true, now: NOW });
  assert.equal(turns.length, 1);
  assert.equal(turns[0]?.live, true);
  assert.equal(turns[0]?.userText, "create a small db module");
  assert.ok((turns[0]?.work.rows.length ?? 0) >= 3);
});

test("v071 conversation: a failed turn shows its reason and no answer footer", () => {
  const session = loadJSON<SessionDetail>("build-detail.json");
  const failed: SessionDetail = {
    ...session,
    status: "failed",
    last_reason: "the model server returned an error",
    messages: session.messages.slice(0, 1),
    actions: [],
    file_changes: [],
    turns: [],
  };
  const [turn] = buildConversation({ session: failed, turnActive: false, now: NOW });
  assert.equal(turn?.failureReason, "the model server returned an error");
  assert.equal(turn?.footer, null);
});

test("a stored turn that did not finish shows its reason although it has an answer", () => {
  const reason = "The plan was approved, but nothing was changed";
  const session = loadJSON<SessionDetail>("build-detail.json");
  const view = (outcome: string, status = "failed") => {
    const turns = session.turns?.map((turn) => ({ ...turn, flow: { flow: "plan_first", outcome } }));
    return buildConversation({ session: { ...session, status, last_reason: reason, turns } as SessionDetail, turnActive: false, now: NOW })[0];
  };
  const turn = view("not finished");
  assert.ok((turn?.answerText.length ?? 0) > 0);
  assert.equal(turn?.failureReason, reason);
  assert.equal(turn?.work.header.chip, "failed");
  // The session failed, but not in this turn.
  assert.equal(view("finished")?.failureReason, null);
  assert.equal(view("not finished", "aborted")?.failureReason, null);
});

test("v071 conversation: an empty session has no turn and no footer", () => {
  const session = loadJSON<SessionDetail>("build-detail.json");
  assert.deepEqual(buildConversation({ session: { ...session, messages: [], actions: [], file_changes: [], turns: [] }, turnActive: false, now: NOW }), []);
});
