// WEB-21: drives the REAL web/src/api.ts and the REAL reducer through the
// answer/next-question race. The server holds the answer POST's 204 until this
// script releases it, after the next question frame arrived. A page that clears
// "the current question" on answer success erases the newer one; the fixed
// reducer keeps it.
import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, controlBase] = process.argv.slice(2);
if (!base || !token || !controlBase) {
  console.error("usage: client_race.mjs <base> <token> <control-base>");
  process.exit(2);
}
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  if (!condition) throw new Error(message);
};
const STEP_TIMEOUT_MS = 30000;

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-race-"));
  try {
    await build({
      configFile: false,
      logLevel: "silent",
      root: process.cwd(),
      build: {
        ssr: entry,
        outDir: out,
        emptyOutDir: true,
        minify: false,
        target: "node22",
        rollupOptions: { output: { entryFileNames: `${name}.mjs` } },
      },
    });
    return await import(pathToFileURL(path.join(out, `${name}.mjs`)).href);
  } finally {
    await rm(out, { recursive: true, force: true });
  }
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

async function main() {
  const key = await exchangeToken();
  const api = await buildEntry("src/api.ts", "api");
  const live = await buildEntry("src/live.ts", "live");
  const pageOrigin = new URL(base).origin;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (input, init = {}) => {
    const url = typeof input === "string" ? new URL(input, base).toString() : input;
    const method = (init.method ?? "GET").toUpperCase();
    const headers = new Headers(init.headers ?? {});
    headers.set("X-Konsolai-Key", key);
    if (method !== "GET" && method !== "HEAD") headers.set("Origin", pageOrigin);
    return realFetch(url, { ...init, headers });
  };
  globalThis.window = { location: { origin: base }, setTimeout: (fn, ms) => setTimeout(fn, ms) };
  const client = new api.ApiClient();
  const turn = await client.createTurn({ text: "write package.json" });
  let state = live.markTurnId(live.beginTurn("", Date.now()), turn.turn_id, turn.session_id);
  let answeredFirst = false;
  let answerPromise = null;
  let firstQuestion = null;
  let secondQuestion = null;
  // Resolve once the second question frame arrived with the answer still
  // pending; the turn cannot end before the second answer is sent.
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("race stream timed out")), STEP_TIMEOUT_MS);
    let close = () => {};
    let settled = false;
    const settle = (error) => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(timer);
      close();
      if (error) reject(error);
      else resolve();
    };
    close = client.openEvents({ turn: turn.turn_id }, {
      onEvent: (frame) => {
        state = live.reduceLive(state, frame, { now: Date.now() });
        if (frame.type === "question" && state.question !== null) {
          if (firstQuestion === null) {
            firstQuestion = state.question;
            answeredFirst = true;
            answerPromise = client.answer(turn.turn_id, {
              question_id: firstQuestion.question_id,
              decision: "approve",
            });
            mark("answered-first");
            return;
          }
          if (secondQuestion === null) {
            secondQuestion = state.question;
            mark(`second-question-frame kind=${secondQuestion.kind}`);
            void fetch(`${controlBase}/release`, { method: "POST" }).then((response) => {
              mark(`release-sent status=${response.status}`);
            }, (error) => {
              mark(`release-failed ${String(error)}`);
            });
            settle(null);
          }
        }
        if (frame.type === "turn_ended") settle(new Error("the turn ended before the second question"));
      },
      onError: (error) => settle(error instanceof Error ? error : new Error(String(error))),
      onClosed: () => settle(null),
    });
  });
  check(answeredFirst && answerPromise !== null, "the first question was never answered");
  await answerPromise;
  mark("first-answer-resolved");
  // This is the page's answer-success handler: it must clear only what it answered.
  state = live.recordAnswer(state, firstQuestion, "Yes", Date.now());
  check(
    state.question !== null && state.question.question_id === secondQuestion.question_id,
    "the answer-success handler erased the newer pending question",
  );
  mark("newer-question-survived id=true");
  await client.answer(turn.turn_id, { question_id: secondQuestion.question_id, decision: "approve" });
  mark("answered-second");
  // Drain until the turn ends (the second answer unblocks the core).
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("end stream timed out")), STEP_TIMEOUT_MS);
    let close = () => {};
    const settle = (error) => {
      clearTimeout(timer);
      close();
      if (error) reject(error);
      else resolve();
    };
    close = client.openEvents({ turn: turn.turn_id }, {
      onEvent: (frame) => {
        if (frame.type === "turn_ended") settle(null);
      },
      onError: (error) => settle(error instanceof Error ? error : new Error(String(error))),
      onClosed: () => settle(null),
      onIdle: () => settle(null),
    });
  });
  mark("turn-finished");
  console.log("LIVE-RACE-OK");
}

try {
  await main();
} catch (error) {
  console.error(error);
  process.exit(1);
}
