// 0.7.1 A5/A8/A15/A16/A22: the live reducer over REAL frames captured from the
// running server (tests/fixtures/v071).
import test from "node:test";
import assert from "node:assert/strict";

import { replayFrames } from "../src/live.ts";
import { frames } from "./v071/fixtures.ts";

const NOW = Date.parse("2026-12-05T14:57:30Z");

test("v071 live: one activity per tool call, with the server target and path", () => {
  const state = replayFrames(frames("build-frames.json"), { now: NOW });
  const ids = state.activity.map((item) => item.id);
  assert.deepEqual(ids, ["call_1", "call_2", "call_3", "call_4", "call_5", "call_6", "call_7", "call_8"]);
  assert.equal(state.activity.some((item) => item.tool === "file" || item.tool === "diff"), false, "file_changed must not add a row");
  const write = state.activity.find((item) => item.id === "call_3");
  assert.equal(write?.target, "src/db.ts");
  assert.equal(write?.path, "src/db.ts");
  const list = state.activity.find((item) => item.id === "call_1");
  assert.equal(list?.target, ".");
  assert.equal(list?.path ?? "", "");
});

test("v071 live: shell outcomes carry exit codes, blocked and timeout", () => {
  const state = replayFrames(frames("build-frames.json"), { now: NOW });
  const by = (id: string) => state.activity.find((item) => item.id === id);
  assert.equal(by("call_5")?.status, "ok");
  assert.equal(by("call_5")?.exitCode, 0);
  assert.equal(by("call_6")?.status, "error");
  assert.equal(by("call_6")?.exitCode, 2);
  assert.equal(by("call_7")?.status, "blocked");
  assert.equal(by("call_7")?.target, "sudo ls");
  assert.match(by("call_7")?.reason ?? "", /denied by rule privilege/);
  assert.equal(by("call_8")?.status, "timeout");
});

test("v071 live: a plan-gate refusal is waiting, not an error", () => {
  const state = replayFrames(frames("eager-frames.json"), { now: NOW });
  const refused = state.activity.find((item) => item.id === "call_1");
  assert.equal(refused?.status, "waiting");
  assert.equal(refused?.target, "notes.md");
});

test("v071 live: the action counter counts each call once", () => {
  const state = replayFrames(frames("build-frames.json"), { now: NOW });
  assert.equal(state.liveActions, 8);
});

test("v071 live: the turn clock starts at the server start time", () => {
  // Replayed after the fact (a reattach), the start is the server's, not the
  // moment the frames reached the page.
  const state = replayFrames(frames("build-frames.json").slice(0, 3), { now: NOW });
  assert.equal(state.turnStartedAt, Date.parse("2026-12-05T14:57:06Z"));
  const tool = replayFrames(frames("build-frames.json").slice(0, 14), { now: NOW }).activity.find((item) => item.id === "call_1");
  assert.equal(tool?.startedAtMs, Date.parse("2026-12-05T14:57:06.650605388Z"));
});

test("v071 live: the footer model is the model that served the calls", () => {
  const state = replayFrames(frames("build-frames.json"), { now: NOW });
  assert.equal(state.servedModel, "fake-model");
});

test("v071 live: text streamed before a tool call is narration before that row, not the answer", () => {
  // Real frames: the answer turn's streamed text, then a real tool_started.
  const answer = frames("answer-frames.json");
  const build = frames("build-frames.json") as readonly { readonly type?: string; readonly data?: { readonly tool?: string } }[];
  const deltas = answer.filter((frame) => (frame as { type?: string }).type === "text_delta");
  const listDir = build.find((frame) => frame.type === "tool_started" && frame.data?.tool === "list_dir");
  assert.ok(deltas.length > 0 && listDir !== undefined);
  const state = replayFrames([answer[0], ...deltas, listDir], { now: NOW });
  assert.equal(state.streamText, "");
  assert.equal(state.narration.length, 1);
  assert.equal(state.narration[0]?.beforeRow, 0);
  assert.match(state.narration[0]?.text ?? "", /scripted answer/);
});
