// WEB-24 Track T: drives the REAL web/src/api.ts and the REAL web/src/turnSummary.ts
// through a completed build turn against the real server, to cover the F12 page
// contract end to end:
//   - the plan question is answered through the real client,
//   - the SSE stream is read through the real client (page path),
//   - the stored session the page reloads carries the finish summary exactly once
//     in full markdown and never the synthetic "not executed: turn ended" row,
//   - the real turn-summary card builder turns the real session payload
//     (file changes, actions, trajectory events, live stats) into the card the
//     page renders.
// The Go test (TestR24F12RealClient) asserts the MARK lines and the exit code.
//
// This script only shims window.location.origin/window.setTimeout/fetch with the
// cookie jar and the loopback Origin the strict CSRF rule requires; the client
// itself is the committed source, SSR-built by Vite here.

import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, mode = "memory"] = process.argv.slice(2);
if (!base || !token) {
  console.error("usage: client_finish.mjs <base> <token> [memory|full]");
  process.exit(2);
}
// The in-memory session backend does not store action rows, so the command part
// of the Turn summary card is only asserted over the Postgres backend ("full").
const requireCommands = mode === "full";

const STEP_TIMEOUT_MS = 90000;
const startedAt = Date.now();
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};
function deadline(label) {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error(`deadline exceeded waiting for ${label}`);
  }
}

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-f12-"));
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

const pageOrigin = new URL(base).origin;
const realFetch = globalThis.fetch.bind(globalThis);
let cookie = "";
const cookieFetch = (input, init = {}) => {
  const url = new URL(String(input), pageOrigin).toString();
  const headers = new Headers(init.headers);
  if (cookie.length > 0) {
    headers.set("Cookie", cookie);
  }
  const method = (init.method ?? "GET").toUpperCase();
  if (method !== "GET" && method !== "HEAD") {
    headers.set("Origin", pageOrigin);
  }
  return realFetch(url, { ...init, headers, redirect: "manual" });
};

async function exchangeToken() {
  const exchange = await realFetch(`${base}/?token=${token}`, { redirect: "manual" });
  const cookies = exchange.headers.getSetCookie();
  check(exchange.status === 302 && cookies.length === 1, `token exchange ${exchange.status}`);
  cookie = cookies[0].split(";")[0];
}

const SUMMARY = "# Done\n\nAll **good**: `go test ./...` passes.\n\n- one\n- two\n";
const PLAN = {
  summary: "build the shop",
  steps: ["write main.go"],
  files: ["main.go"],
  commands: ["echo hello"],
};

async function main() {
  await exchangeToken();
  globalThis.window = { location: { origin: pageOrigin }, setTimeout, clearTimeout };
  globalThis.fetch = cookieFetch;

  const api = await buildEntry("src/api.ts", "api");
  const summaryModule = await buildEntry("src/turnSummary.ts", "turnSummary");
  const client = new api.ApiClient();

  const created = await client.createTurn({ text: "build the shop" });
  check(created.turn_id.length > 0 && created.session_id.length > 0, "turn not created");
  mark(`turn-created ${created.turn_id}`);

  let stats = null;
  let answered = false;
  let closed = false;
  const frameTypes = [];
  await new Promise((resolve, reject) => {
    client.openEvents(
      { turn: created.turn_id },
      {
        onEvent: (frame) => {
          frameTypes.push(frame.type);
          if (frame.type === "stats_ready") {
            stats = frame.data.stats ?? null;
          }
          // Only the canonical question frame is answerable; confirm_required is
          // the legacy display event with Go-shaped fields (no question_id).
          const question = frame.type === "question" ? frame.data : null;
          if (question !== null && !answered) {
            answered = true;
            check(question.kind === "plan_approval", `unexpected question kind ${question.kind}`);
            const decision = (question.choices ?? []).find((choice) => choice.decision === "approve_all");
            check(decision !== undefined, "the plan offers no approve_all choice");
            void client
              .answer(created.turn_id, { question_id: question.question_id, decision: "approve_all" })
              .then(() => mark("plan-answered"))
              .catch(reject);
          }
          if (frame.type === "stream_closed") {
            closed = true;
            resolve();
          }
        },
        onError: (error) => {
          reject(error);
        },
        onClosed: () => {
          if (!closed) {
            closed = true;
            resolve();
          }
        },
      },
    );
  });
  check(closed, "the turn stream never closed");
  check(answered, `the plan question was never answered (frames ${frameTypes.join(",")})`);
  check(frameTypes.includes("turn_started"), "the stream has no turn_started frame");
  check(frameTypes.includes("answer_ended"), "the stream has no answer_ended frame");
  mark(`stream-closed frames=${frameTypes.length}`);

  const detail = await client.session(created.session_id);
  const messages = detail.messages ?? [];
  check(messages.length > 0, "the completed session stored no messages");
  const synthetic = messages.filter((message) => (message.content ?? "").includes("not executed: turn ended"));
  check(synthetic.length === 0, "the session still stores the synthetic finish reply");
  const assistantSummaries = messages.filter(
    (message) => message.role === "assistant" && (message.content ?? "").trim() === SUMMARY.trim(),
  );
  check(assistantSummaries.length === 1, `the finish summary is in ${assistantSummaries.length} assistant rows, want 1`);
  const finishReplies = messages.filter((message) => message.role === "tool" && message.tool_call_id === "finish-1");
  check(finishReplies.length === 1, "the stored history has no finish tool reply");
  check((finishReplies[0].content ?? "").trim() === SUMMARY.trim(), "the finish reply is not the real summary");
  const last = messages[messages.length - 1];
  check(last.role === "assistant" && (last.content ?? "").trim() === SUMMARY.trim(), "the finish summary is not the final message");
  const html = assistantSummaries[0].html ?? "";
  check(html.includes("<strong>good</strong>") || html.includes("<li>one</li>"), "the finish summary has no rendered markdown");
  check((detail.file_changes ?? []).some((change) => change.path === "main.go"), "the session has no main.go file change");
  mark("session-finish-summary-ok");

  const trajectory = await client.trajectory(created.session_id);
  check((trajectory.events ?? []).length > 0, "the trajectory is empty");
  const card = summaryModule.buildTurnSummary({
    fileChanges: detail.file_changes ?? [],
    actions: detail.actions ?? [],
    events: trajectory.events ?? [],
    stats: stats,
  });
  check(card.hasData === true, "the real turn-summary card has no data");
  check(card.files.some((file) => file.path === "main.go" && file.isNew === true), `card files ${JSON.stringify(card.files)}`);
  if (requireCommands) {
    check(card.commands.length >= 1, `the real turn-summary card has no command row (actions ${JSON.stringify((detail.actions ?? []).map((action) => action.tool))})`);
  }
  mark(`turn-summary-card files=${card.files.length} commands=${card.commands.length} tokens=${card.totalTokens}`);
  mark("F12-CLIENT-OK");
}

main().catch((error) => {
  console.error(`F12-CLIENT-FAILED ${error && error.stack ? error.stack : error}`);
  process.exit(1);
});
