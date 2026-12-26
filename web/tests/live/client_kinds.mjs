// The answer contract for EVERY question kind: the real server emits each kind
// (through the real web interactor), the REAL built web client (web/src/api.ts)
// answers every offered choice, and the script records the labels and each
// accepted/refused result. It also checks answers that were never offered, an
// unknown decision and a wrong question id are refused with the documented 400.
//
// The client source is real: web/src/api.ts is SSR-built by Vite here; this
// script only shims window.location.origin/window.setTimeout/fetch(key) and
// the strict CSRF Origin header the page sends on non-GET requests.

import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, controlBase] = process.argv.slice(2);
if (!base || !token || !controlBase) {
  console.error("usage: client_kinds.mjs <base> <token> <control-base>");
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
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-live-kinds-"));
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

async function exchangeToken() {
  const exchange = await fetch(`${base}/api/key`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Origin: new URL(base).origin },
    body: JSON.stringify({ token }),
  });
  check(exchange.status === 200 && exchange.headers.getSetCookie().length === 0, `sign in ${exchange.status}`);
  return (await exchange.json()).key;
}

const CASES = [
  ["plan_approval", ["Yes", "No", "Yes for all", "Quit"]],
  ["confirm_action", ["Yes", "No", "Yes for all", "Quit"]],
  ["outside_plan", ["Yes", "No", "Yes for all", "Quit"]],
  ["run_confirm", ["Yes", "No", "Yes for all", "Quit"]],
  ["set_confirm", ["Yes", "No", "Yes for all", "Quit"]],
  ["index_confirm", ["Yes", "No", "Yes for all", "Quit"]],
  ["undo_confirm", ["Yes", "No", "Yes for all", "Quit"]],
  ["sensitive_write", ["Yes", "No", "Quit"]],
  ["run_written_file", ["Yes", "No", "Yes for all", "Quit"]],
  ["remote_confirm", ["Yes", "No"]],
  ["mcp_private", ["Yes", "No"]],
  ["host_command", ["Yes", "No", "Quit"]],
  ["keep_files", ["Yes", "Keep some", "No"]],
  // The keep_files question at the end of a turn that worked first.
  ["review", ["Yes", "Change something", "Continue", "No"]],
  ["check_running", ["Skip"]],
];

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

  // activeTurnList reads the documented v0.8 multi-turn list:
// GET /api/turns/active always answers 200 {"turns":[...]} (idle: []).
async function activeTurnList(client) {
  const body = await client.activeTurns();
  const turns = body !== null && typeof body === "object" && Array.isArray(body.turns) ? body.turns : [];
  return turns.filter((turn) => turn !== null && typeof turn === "object");
}

async function arm(kind) {
    const response = await fetch(`${controlBase}?kind=${encodeURIComponent(kind)}`, { method: "POST" });
    check(response.status === 204, `arming ${kind} returned ${response.status}`);
  }

  // ask starts one turn and resolves the first question frame.
  async function ask(kind) {
    await arm(kind);
    for (let attempt = 0; attempt < 100; attempt++) {
      deadline();
      const turn = await tab.createTurn({ text: `kind ${kind}` });
      const frames = await openStream(tab, { turn: turn.turn_id }, undefined, (frame) => frame.type === "question");
      const question = frames.find((frame) => frame.type === "question");
      if (question !== undefined) {
        return { turn, question: question.data };
      }
      check((await activeTurnList(tab)).length === 0, "a turn stayed active without a question");
    }
    throw new Error(`no question for ${kind}`);
  }

  // settle answers the pending question of an already-open stream and waits for
  // the turn to end; answerFn may throw an expected ApiError.
  async function settle(kind, question, answerFn) {
    await arm(kind);
    const turn = await tab.createTurn({ text: `kind ${kind}` });
    let answered = false;
    const frames = await openStream(
      tab,
      { turn: turn.turn_id },
      (frame) => {
        if (frame.type !== "question" || answered) {
          return;
        }
        answered = true;
        void answerFn(turn.turn_id, frame.data);
      },
      (frame) => frame.type === "turn_ended",
    );
    const end = endFrame(frames);
    const activeTurns = await activeTurnList(tab);
    check(activeTurns.length === 0, `${kind}: the turn is still active after settle`);
    return { end, answered };
  }

  // 1. Every kind: capture the offered labels once, then answer every offered
  // choice through the real client and require the core to finish the turn.
  for (const [kind, labels] of CASES) {
    const first = await ask(kind);
    const offered = first.question.choices.map((choice) => choice.label);
    mark(`labels ${kind} ${JSON.stringify(first.question.choices)}`);
    check(
      JSON.stringify(offered) === JSON.stringify(labels),
      `${kind}: labels ${JSON.stringify(offered)} != ${JSON.stringify(labels)}`,
    );
    check(first.question.question_id.length > 0, `${kind}: question_id is empty`);
    await tab.answer(first.turn.turn_id, { question_id: first.question.question_id, decision: first.question.choices[0].decision });
    const decisions = first.question.choices.map((choice) => choice.decision);
    for (const decision of decisions) {
      const result = await settle(kind, null, async (turnId, question) => {
        const text = decision === "keep_some" ? { text: "3,1" } : decision === "change" ? { text: " use two " } : {};
        await tab.answer(turnId, { question_id: question.question_id, decision, ...text });
      });
      check(result.answered, `${kind}: the question was never answered`);
      check(result.end !== null && result.end.data?.status === "finished", `${kind}/${decision}: turn did not finish`);
      mark(`accepted ${kind} decision=${decision} status=finished`);
    }
  }

  // 2. Answers never offered, an unknown decision and a wrong question id are
  // refused with 400 and do not unblock the turn; a valid answer then finishes.
  const refusals = [
    ["plan_approval", async (turnId, question) => {
      const response = await fetch(`${base}/api/turns/${turnId}/answer`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ question_id: question.question_id, decision: "approve", choice: 0 }),
      });
      if (response.status !== 400) {
        throw new Error(`legacy choice answer status ${response.status}, want 400`);
      }
      const refusal = new Error("legacy choice answer was refused");
      refusal.status = 400;
      throw refusal;
    }, "legacy"],
    ["sensitive_write", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "yes" });
    }, "yes"],
    ["plan_approval", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "bogus" });
    }, "bogus"],
    ["plan_approval", async (turnId, question) => {
      await tab.answer(turnId, { question_id: "wrong-question-id", decision: "approve" });
    }, "wrong"],
    ["host_command", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "approve_all" });
    }, "approve_all"],
    ...["", "0", "4", "dist", "1;2"].map((text) => ["keep_files", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "keep_some", text });
    }, `keep_some:${text}`]),
    ["keep_files", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "approve", text: "1" });
    }, "approve:1"],
    ...["", "  "].map((text) => ["review", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "change", text });
    }, `change:${text}`]),
    ["review", async (turnId, question) => {
      await tab.answer(turnId, { question_id: question.question_id, decision: "keep_some", text: "1" });
    }, "keep_some"],
  ];
  for (const [kind, refuse, label] of refusals) {
    await arm(kind);
    const turn = await tab.createTurn({ text: `kind ${kind}` });
    let refused = null;
    let answered = false;
    const frames = await openStream(
      tab,
      { turn: turn.turn_id },
      (frame) => {
        if (frame.type !== "question" || answered) {
          return;
        }
        answered = true;
        void refuse(turn.turn_id, frame.data).catch(async (error) => {
          refused = error;
          await tab.answer(turn.turn_id, { question_id: frame.data.question_id, decision: frame.data.choices[0].decision });
        });
      },
      (frame) => frame.type === "turn_ended",
    );
    check(refused !== null, `${kind}: the refused answer (${label}) was accepted`);
    check(refused.status === 400, `${kind}: refusal status ${refused.status}, want 400`);
    if (label === "wrong") {
      mark(`refused ${kind} question=wrong status=400`);
    } else if (label === "legacy") {
      mark(`refused ${kind} legacy-choice status=400`);
    } else {
      mark(`refused ${kind} decision=${label} status=400`);
    }
    const end = endFrame(frames);
    check(end !== null && end.data?.status === "finished", `${kind}: the retried valid answer did not finish`);
  }

  console.log("LIVE-KINDS-OK");
}

try {
  await main();
} catch (error) {
  console.error(error);
  process.exit(1);
}
