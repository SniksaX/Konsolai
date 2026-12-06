// Drives the REAL built web client (web/src/api.ts) against the production web
// server. The Go test starts the server with a scripted provider and a small
// control seam for the silent model call, then runs this file and asserts on the
// MARK lines and the exit code.
//
// Flow: (1) POST a build turn, stream it and answer the plan question;
// (2) have a second client discover the running turn through GET
// /api/turns/active and cancel it via POST /api/turns/active/cancel;
// (3) drop the stream of a third turn, reattach from the active-turn snapshot
// and receive the pending plan question exactly once before finishing.
//
// The client source is real: web/src/api.ts is SSR-built by Vite here and this
// script only shims window.location.origin/window.setTimeout/fetch(cookie).

import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, controlBase] = process.argv.slice(2);
if (!base || !token || !controlBase) {
  console.error("usage: client.mjs <base> <token> <control-base>");
  process.exit(2);
}

// KONSOLAI_TEST_TIMEOUT_SCALE multiplies the waits, like the Go tests'
// scaledTestTimeout (a positive integer; anything else means 1).
const TIMEOUT_SCALE = (() => {
  const value = process.env.KONSOLAI_TEST_TIMEOUT_SCALE ?? "";
  const n = /^[0-9]+$/.test(value) ? Number.parseInt(value, 10) : 0;
  return n >= 1 ? n : 1;
})();
const STEP_TIMEOUT_MS = 20000 * TIMEOUT_SCALE;
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};

function deadline() {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error(`live client deadline exceeded after ${STEP_TIMEOUT_MS} ms`);
  }
}
const startedAt = Date.now();

async function loadClient() {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-live-client-"));
  try {
    await build({
      configFile: false,
      logLevel: "silent",
      root: process.cwd(),
      build: {
        ssr: "src/api.ts",
        outDir: out,
        emptyOutDir: true,
        minify: false,
        target: "node22",
        rollupOptions: { output: { entryFileNames: "api.mjs" } },
      },
    });
    return await import(pathToFileURL(path.join(out, "api.mjs")).href);
  } finally {
    await rm(out, { recursive: true, force: true });
  }
}

// exchangeToken performs the real first GET the page does: the token sets the
// HttpOnly cookie every API/SSE request then carries.
async function exchangeToken() {
  const exchange = await fetch(`${base}/?token=${token}`, { redirect: "manual" });
  const cookies = exchange.headers.getSetCookie();
  check(exchange.status === 302, `token exchange status ${exchange.status}`);
  check(cookies.length === 1, `token exchange returned ${cookies.length} cookies`);
  return cookies[0].split(";")[0];
}

// activeTurnList reads the documented v0.8 multi-turn list:
// GET /api/turns/active always answers 200 {"turns":[...]} (idle: []).
async function activeTurnList(client) {
  const body = await client.activeTurns();
  const turns = body !== null && typeof body === "object" && Array.isArray(body.turns) ? body.turns : [];
  return turns.filter((turn) => turn !== null && typeof turn === "object");
}

async function pollForActive(client, turnID) {
  for (let attempt = 0; attempt < 1000; attempt++) {
    deadline();
    const turns = await activeTurnList(client);
    const active = turnID === undefined ? turns[0] : turns.find((turn) => turn.turn_id === turnID);
    if (active !== undefined) {
      return active;
    }
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  throw new Error("no active turn was discovered within the deadline");
}

/**
 * openStream collects frames until `until` matches, the stream closes, or the
 * step deadline passes. It resolves to the frames it saw.
 */
function openStream(client, target, hooks = {}) {
  return new Promise((resolve, reject) => {
    const frames = [];
    let settled = false;
    let close = () => {};
    const settle = (error) => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(timer);
      close();
      if (error !== null) {
        reject(error);
      } else {
        resolve(frames);
      }
    };
    const timer = setTimeout(() => settle(new Error("event stream timed out")), STEP_TIMEOUT_MS);
    close = client.openEvents(target, {
      onEvent: (frame) => {
        frames.push(frame);
        if (hooks.until !== undefined && hooks.until(frame)) {
          settle(null);
          return;
        }
        if (hooks.onEvent !== undefined) {
          try {
            hooks.onEvent(frame);
          } catch (error) {
            settle(error instanceof Error ? error : new Error(String(error)));
          }
        }
      },
      onError: (error) => settle(error instanceof Error ? error : new Error(String(error))),
      onClosed: () => settle(null),
      onIdle: () => settle(null),
    });
  });
}

/** endFrame returns the turn_ended frame of one collected stream. */
function endFrame(frames) {
  for (let index = frames.length - 1; index >= 0; index--) {
    if (frames[index].type === "turn_ended") {
      return frames[index];
    }
  }
  return null;
}

function answerText(frames) {
  return frames
    .filter((frame) => frame.type === "answer_ended")
    .map((frame) => (typeof frame.data?.text === "string" ? frame.data.text : ""))
    .join("");
}

async function main() {
  const cookie = await exchangeToken();
  const { ApiClient } = await loadClient();

  // The page origin the browser would send on state-changing requests: the
  // server requires a loopback Origin on every non-GET/HEAD request (CSRF), so
  // the shim sends exactly what the real page sends. GETs stay Origin-less.
  const pageOrigin = new URL(base).origin;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (input, init = {}) => {
    const url = typeof input === "string" ? new URL(input, base).toString() : input;
    const method = (init.method ?? "GET").toUpperCase();
    const headers = new Headers(init.headers ?? {});
    headers.set("Cookie", cookie);
    if (method !== "GET" && method !== "HEAD") {
      headers.set("Origin", pageOrigin);
    }
    return realFetch(url, { ...init, headers });
  };
  globalThis.window = {
    location: { origin: base },
    setTimeout: (fn, ms) => setTimeout(fn, ms),
  };

  const tab = new ApiClient();
  const observer = new ApiClient();

  // --- 1. POST a build turn, stream it, answer the plan question -------------
  const turn1 = await tab.createTurn({ text: "build the guide", intent: "build" });
  let answered1 = false;
  const frames1 = await openStream(tab, { turn: turn1.turn_id }, {
    onEvent: (frame) => {
      if (frame.type !== "question" || frame.data?.kind !== "plan_approval") {
        return;
      }
      check(!answered1, "the plan question was asked twice");
      answered1 = true;
      mark(`turn1-plan-question id=${typeof frame.data.question_id === "string"}`);
      void tab.answer(turn1.turn_id, { question_id: frame.data.question_id, decision: "approve" });
    },
    until: (frame) => frame.type === "turn_ended",
  });
  const end1 = endFrame(frames1);
  check(answered1, "turn 1 never asked the plan question");
  check(end1 !== null && end1.data?.status === "finished" && end1.data?.exit_code === 0, "turn 1 did not finish");
  mark(`turn1-finished status=${end1.data.status} exit=${end1.data.exit_code} text=${answerText(frames1)}`);

  // --- 2. a second client discovers the running turn and cancels it ---------
  const arm = await fetch(`${controlBase}/arm-hold`, { method: "POST" });
  check(arm.status === 204, `arming the silent reply returned ${arm.status}`);
  const turn2 = await tab.createTurn({ text: "hold the model", intent: "build" });
  const pending2 = openStream(tab, { turn: turn2.turn_id });
  const active2 = await pollForActive(observer, turn2.turn_id);
  check(active2.turn_id === turn2.turn_id, "the second client discovered a different turn");
  mark(`turn2-active-discovered turn=${active2.turn_id === turn2.turn_id}`);
  // Cancel only once the held model call is in flight: an earlier cancel would
  // leave the scripted hold armed, and turn 3's first model call would take it.
  const held = await fetch(`${controlBase}/wait-held`, {
    method: "POST",
    signal: AbortSignal.timeout(STEP_TIMEOUT_MS),
  });
  check(held.status === 204, `waiting for the held model call returned ${held.status}`);
  await observer.cancelActiveTurn();
  mark("turn2-cancel-requested");
  const frames2 = await pending2;
  const end2 = endFrame(frames2);
  check(end2 !== null && end2.data?.status === "aborted" && end2.data?.exit_code === 130, "turn 2 was not aborted");
  mark(`turn2-cancelled status=${end2.data.status} exit=${end2.data.exit_code}`);

  // --- 3. drop the stream, reattach from the active-turn snapshot -----------
  const turn3 = await tab.createTurn({ text: "build the docs", intent: "build" });
  const dropped = await openStream(tab, { turn: turn3.turn_id }, {
    until: (frame) => frame.type === "question" && frame.data?.kind === "plan_approval",
  });
  check(
    dropped.some((frame) => frame.type === "question"),
    "turn 3 never asked the plan question before the drop",
  );
  mark("turn3-stream-dropped");
  const active3 = await pollForActive(observer, turn3.turn_id);
  check(active3.pending_question !== null, "the active-turn snapshot carried no pending question");
  check(
    active3.pending_question.kind === "plan_approval",
    `the active-turn snapshot question kind is ${active3.pending_question.kind}`,
  );
  mark(`turn3-pending-question kind=${active3.pending_question.kind} last_event_id=${active3.last_event_id}`);
  let questions = 0;
  let answered3 = false;
  const frames3 = await openStream(observer, { turn: active3.turn_id }, {
    onEvent: (frame) => {
      if (frame.type !== "question") {
        return;
      }
      questions += 1;
      if (answered3) {
        return;
      }
      answered3 = true;
      void observer.answer(active3.turn_id, {
        question_id: active3.pending_question.question_id,
        decision: "approve",
      });
    },
    until: (frame) => frame.type === "turn_ended",
  });
  check(questions === 1, `the reattached stream replayed ${questions} questions, want exactly 1`);
  mark(`turn3-question-once count=${questions}`);
  const end3 = endFrame(frames3);
  check(end3 !== null && end3.data?.status === "finished" && end3.data?.exit_code === 0, "turn 3 did not finish");
  check(answerText(frames3).length > 0, "turn 3 delivered no final answer");
  mark(`turn3-finished status=${end3.data.status} exit=${end3.data.exit_code} text=${answerText(frames3)}`);

  const idleTurns = await activeTurnList(observer);
  check(idleTurns.length === 0, "an active turn is still reported after the turn finished");
  mark("idle-after-finish");
  console.log("LIVE-CLIENT-OK");
}

try {
  await main();
} catch (error) {
  console.error(`LIVE-CLIENT-FAILED: ${error instanceof Error ? error.stack ?? error.message : String(error)}`);
  process.exit(1);
}
