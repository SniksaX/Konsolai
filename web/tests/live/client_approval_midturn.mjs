// WEB-25 Track S: drives the REAL web/src/api.ts approval-mode surface while a
// turn is running. Turn 1 starts in ask, answers the plan with approve_all, and
// must then see no further question and finish. Turn 2 starts in ask, PATches
// the session selector to all_safe while the plan question is pending, answers
// it, and asserts the plan-external run_shell ran without a question; it then
// PATches back to ask while the code-running write question is pending and
// answers that one with reject. The stored row and the turn streams must agree
// with every switch.
import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token] = process.argv.slice(2);
if (!base || !token) {
  console.error("usage: client_approval_midturn.mjs <base> <token>");
  process.exit(2);
}

const STEP_TIMEOUT_MS = 60000;
const startedAt = Date.now();
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};
function deadline() {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error("approval mid-turn contract deadline exceeded");
  }
}

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-w25-approval-"));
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

// streamTurn opens the real turn stream, serializes the async question
// handlers (so a PATCH is sent before its answer), and resolves with the
// questions and the turn_ended status once the stream closes.
function streamTurn(client, turnID, handleQuestion) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("turn stream timed out")), STEP_TIMEOUT_MS);
    const questions = [];
    let ended = null;
    let chain = Promise.resolve();
    let finished = false;
    const finish = () => {
      if (finished) {
        return;
      }
      finished = true;
      clearTimeout(timer);
      chain.then(() => resolve({ questions, ended }), reject);
    };
    client.openEvents(
      { turn: turnID },
      {
        onEvent: (frame) => {
          deadline();
          if (frame.type === "question") {
            questions.push(frame.data);
            chain = chain.then(() => handleQuestion(frame.data));
          }
          if (frame.type === "turn_ended") {
            ended = frame.data;
          }
        },
        onIdle: finish,
        onClosed: finish,
        onError: (error) => {
          clearTimeout(timer);
          reject(error);
        },
      },
    );
  });
}

async function main() {
  const key = await exchangeToken();
  const api = await buildEntry("src/api.ts", "api");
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
  globalThis.window = { location: { origin: base }, setTimeout: (fn, ms) => setTimeout(fn, ms) };
  const client = new api.ApiClient();

  // Turn 1: the first question answered with approve_all switches the running
  // turn; no second question may arrive and the turn must finish.
  const turn1 = await client.createTurn({ text: "write the notes", intent: "build" });
  check(typeof turn1.turn_id === "string" && typeof turn1.session_id === "string", "turn1 ids");
  const before1 = await client.session(turn1.session_id);
  check(before1.approval_mode === "ask", `turn1 initial mode ${before1.approval_mode}`);
  const run1 = await streamTurn(client, turn1.turn_id, (question) => {
    check(question.kind === "plan_approval", `turn1 first question ${question.kind}`);
    mark("turn1-plan-approve-all");
    return client.answer(turn1.turn_id, { question_id: question.question_id, decision: "approve_all" });
  });
  check(run1.questions.length === 1, `turn1 asked ${run1.questions.length} questions, want only the plan`);
  mark("turn1-no-second-question");
  check(run1.ended?.status === "finished", `turn1 ended ${JSON.stringify(run1.ended)}`);
  mark("turn1-finished status=finished");
  const after1 = await client.session(turn1.session_id);
  check(after1.approval_mode === "all_safe", `turn1 after mode ${after1.approval_mode}`);
  mark(`turn1-mode ${after1.approval_mode}`);

  // Turn 2: PATCH the selector mid-turn, both ways.
  const turn2 = await client.createTurn({ text: "write the notes", intent: "build" });
  check(typeof turn2.turn_id === "string", "turn2 id");
  const before2 = await client.session(turn2.session_id);
  check(before2.approval_mode === "ask", `turn2 initial mode ${before2.approval_mode}`);
  let outsideAsked = false;
  let sensitiveSeen = false;
  const run2 = await streamTurn(client, turn2.turn_id, async (question) => {
    switch (question.kind) {
      case "plan_approval": {
        const patched = await client.patchSession(turn2.session_id, { approval_mode: "all_safe" });
        check(patched?.approval_mode === "all_safe", `turn2 patch all_safe echo ${JSON.stringify(patched)}`);
        mark("turn2-patched-all-safe");
        await client.answer(turn2.turn_id, { question_id: question.question_id, decision: "approve" });
        return;
      }
      case "sensitive_write": {
        sensitiveSeen = true;
        mark(`turn2-sensitive-question kind=${question.kind}`);
        const patched = await client.patchSession(turn2.session_id, { approval_mode: "ask" });
        check(patched?.approval_mode === "ask", `turn2 patch ask echo ${JSON.stringify(patched)}`);
        mark("turn2-patched-ask");
        await client.answer(turn2.turn_id, { question_id: question.question_id, decision: "reject" });
        return;
      }
      default:
        if (question.kind === "outside_plan" || question.kind === "confirm_action") {
          outsideAsked = true;
        }
        await client.answer(turn2.turn_id, { question_id: question.question_id, decision: "reject" });
    }
  });
  check(!outsideAsked, `turn2 asked ${run2.questions.map((q) => q.kind).join(",")} while all_safe`);
  mark("turn2-outside-shell-no-question");
  check(sensitiveSeen, "turn2 never asked the code-running write");
  check(run2.ended?.exit_code === 6, `turn2 ended ${JSON.stringify(run2.ended)}`);
  mark(`turn2-finished exit=${run2.ended?.exit_code}`);
  const after2 = await client.session(turn2.session_id);
  check(after2.approval_mode === "ask", `turn2 after mode ${after2.approval_mode}`);
  mark(`turn2-mode ${after2.approval_mode}`);
  console.log("APPROVAL-MIDTURN-OK");
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : error);
  process.exit(1);
});
