// B1: drives the REAL built web client (web/src/api.ts) against the production
// server for a real build turn (real agent loop + Postgres) and answers the plan
// question exactly the way the page's composer does. It prints the exact
// question frame and answer request body so the contract is captured, then
// drops the stream of a second turn, reattaches from GET /api/turns/active,
// receives the replayed question once and answers it.
//
// The client source is real: web/src/api.ts is SSR-built by Vite here and this
// script only shims window.location.origin/window.setTimeout/fetch(key) and
// the strict CSRF Origin header the page sends on non-GET requests.

import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token] = process.argv.slice(2);
if (!base || !token) {
  console.error("usage: client_answer.mjs <base> <token>");
  process.exit(2);
}

const STEP_TIMEOUT_MS = 30000;
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};
const startedAt = Date.now();
function deadline() {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error(`live client deadline exceeded after ${STEP_TIMEOUT_MS} ms`);
  }
}

async function loadClient() {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-live-answer-"));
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

// openStream collects frames until `stopWhen` matches or the stream ends.
function openStream(client, target, onEvent, stopWhen) {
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
        if (onEvent !== undefined) {
          try {
            onEvent(frame);
          } catch (error) {
            settle(error instanceof Error ? error : new Error(String(error)));
            return;
          }
        }
        if (stopWhen !== undefined && stopWhen(frame)) {
          settle(null);
        }
      },
      onError: (error) => settle(error instanceof Error ? error : new Error(String(error))),
      onClosed: () => settle(null),
      onIdle: () => settle(null),
    });
  });
}

function endFrame(frames) {
  for (let index = frames.length - 1; index >= 0; index--) {
    if (frames[index].type === "turn_ended") {
      return frames[index];
    }
  }
  return null;
}

// activeTurnList reads the documented v0.8 multi-turn list:
// GET /api/turns/active always answers 200 {"turns":[...]} (idle: []).
async function activeTurnList(client) {
  const body = await client.activeTurns();
  const turns = body !== null && typeof body === "object" && Array.isArray(body.turns) ? body.turns : [];
  return turns.filter((turn) => turn !== null && typeof turn === "object");
}

async function exchangeToken() {
  const exchange = await fetch(`${base}/api/key`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Origin: new URL(base).origin },
    body: JSON.stringify({ token }),
  });
  check(exchange.status === 200 && exchange.headers.getSetCookie().length === 0, `sign in ${exchange.status}`);
  return (await exchange.json()).key;
}

// answerBody is exactly what the page's answer handler sends for one choice:
// the pending question id and the stable decision id. Labels are presentation
// only and the client never sends an index or a label.
function answerBody(question, decision) {
  check(
    question.choices.some((choice) => choice.decision === decision),
    `decision ${decision} is not an offered choice`,
  );
  return { question_id: question.question_id, decision };
}

async function main() {
  const key = await exchangeToken();
  const { ApiClient } = await loadClient();
  const pageOrigin = new URL(base).origin;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (input, init = {}) => {
    const url = typeof input === "string" ? new URL(input, base).toString() : input;
    const method = (init.method ?? "GET").toUpperCase();
    const headers = new Headers(init.headers ?? {});
    headers.set("X-Konsolai-Key", key);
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

  // --- turn 1: the real build turn, answered with the page's body shape -----
  const turn1 = await tab.createTurn({
    text: "create a Go module named shop with a main.go that serves GET /health returning ok, and a test for it",
  });
  let question1 = null;
  let answerBody1 = null;
  const frames1 = await openStream(tab, { turn: turn1.turn_id }, (frame) => {
    if (frame.type !== "question" || question1 !== null) {
      return;
    }
    question1 = frame.data;
    mark(`question-frame ${JSON.stringify(frame)}`);
    answerBody1 = answerBody(question1, "approve");
    mark(`answer-body ${JSON.stringify(answerBody1)}`);
    void tab.answer(turn1.turn_id, answerBody1).then(
      () => mark("turn1-approved"),
      (error) => {
        mark(`turn1-answer-error status=${error?.status} message=${error?.message}`);
        throw error;
      },
    );
  });
  const end1 = endFrame(frames1);
  check(question1 !== null, "turn 1 never asked the plan question");
  check(answerBody1 !== null, "turn 1 never sent an answer");
  check(end1 !== null && end1.data?.status === "finished" && end1.data?.exit_code === 0, "turn 1 did not finish");
  mark(`turn1-finished status=${end1.data.status} exit=${end1.data.exit_code}`);

  // --- turn 2: drop the stream with the question pending, reattach ----------
  const turn2 = await tab.createTurn({ text: "create the module again and add the test" });
  const dropped = await openStream(
    tab,
    { turn: turn2.turn_id },
    (frame) => {
      if (frame.type === "question") {
        mark(`reattach-question-first kind=${frame.data.kind} id=${typeof frame.data.question_id}`);
      }
    },
    (frame) => frame.type === "question",
  );
  check(
    dropped.some((frame) => frame.type === "question"),
    "turn 2 never asked the plan question before the drop",
  );
  mark("turn2-stream-dropped");
  let active = null;
  for (let attempt = 0; attempt < 1000 && active === null; attempt++) {
    deadline();
    const turns = await activeTurnList(observer);
    active = turns.find((turn) => turn.turn_id === turn2.turn_id) ?? null;
    if (active === null) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
  }
  check(active !== null, "turn 2 was not discoverable after the drop");
  check(active.pending_question !== null, "the active-turn snapshot carried no pending question");
  mark(`reattach-pending kind=${active.pending_question.kind}`);
  let questions = 0;
  let answered2 = false;
  const frames2 = await openStream(observer, { turn: active.turn_id }, (frame) => {
    if (frame.type !== "question") {
      return;
    }
    questions += 1;
    if (answered2) {
      return;
    }
    answered2 = true;
    const body = answerBody(active.pending_question, "approve");
    void observer.answer(active.turn_id, body).then(
      () => mark("turn2-approved"),
      (error) => {
        mark(`turn2-answer-error status=${error?.status} message=${error?.message}`);
        throw error;
      },
    );
  }, (frame) => frame.type === "turn_ended");
  check(questions === 1, `the reattached stream replayed ${questions} questions, want exactly 1`);
  mark(`reattach-question-count=${questions}`);
  const end2 = endFrame(frames2);
  check(end2 !== null && end2.data?.status === "finished" && end2.data?.exit_code === 0, "turn 2 did not finish");
  mark(`turn2-finished status=${end2.data.status} exit=${end2.data.exit_code}`);
  check((await activeTurnList(observer)).length === 0, "an active turn is still reported after the turn finished");
  console.log("LIVE-B1-OK");
}

try {
  await main();
} catch (error) {
  console.error(error);
  process.exit(1);
}
