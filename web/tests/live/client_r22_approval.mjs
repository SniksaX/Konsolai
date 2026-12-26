// WEB-22 Track T: drives the REAL web/src/api.ts approval-mode surface against
// the real server: the page patches PATCH /api/sessions/{id} {approval_mode} for
// the Ask / Don't ask selector, reads the mode back from the session detail and
// the session list, and answers a plan with approve_all to prove the server
// persists all_safe for that session only. The never-auto policy check lives in
// TestR22NeverAutoQuestionsUnderAllSafe (Go); this script covers the page client.
import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, otherSessionID] = process.argv.slice(2);
if (!base || !token || !otherSessionID) {
  console.error("usage: client_r22_approval.mjs <base> <token> <other-session>");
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
    throw new Error("approval mode contract deadline exceeded");
  }
}

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-r22-approval-"));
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

// streamTurn opens the real turn stream and resolves when it closes for good.
function streamTurn(client, turnID, onQuestion) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("turn stream timed out")), STEP_TIMEOUT_MS);
    let finished = false;
    const finish = () => {
      if (finished) {
        return;
      }
      finished = true;
      clearTimeout(timer);
      resolve();
    };
    client.openEvents(
      { turn: turnID },
      {
        onEvent: (frame) => {
          deadline();
          if (frame.type === "question") {
            onQuestion(frame.data);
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

  // The Ask / Don't ask selector patches the session approval mode.
  const patched = await client.patchSession(otherSessionID, { approval_mode: "all_safe" });
  check(patched !== null && typeof patched === "object" && patched.approval_mode === "all_safe", `patch echo ${JSON.stringify(patched)}`);
  let detail = await client.session(otherSessionID);
  check(detail.approval_mode === "all_safe", `detail after patch ${detail.approval_mode}`);
  const back = await client.patchSession(otherSessionID, { approval_mode: "ask" });
  check(back !== null && typeof back === "object" && back.approval_mode === "ask", `patch back ${JSON.stringify(back)}`);
  detail = await client.session(otherSessionID);
  check(detail.approval_mode === "ask", `detail after back ${detail.approval_mode}`);
  mark(`patch all_safe=yes back=ask detail=${detail.approval_mode}`);

  // approve_all on a plan question persists all_safe server-side for that
  // session only; the other session keeps ask.
  const turn = await client.createTurn({ text: "build the docs", intent: "build" });
  check(typeof turn.turn_id === "string" && typeof turn.session_id === "string", "createTurn ids");
  let answered = false;
  await streamTurn(client, turn.turn_id, (question) => {
    if (answered || question?.kind !== "plan_approval") {
      return;
    }
    answered = true;
    void client.answer(turn.turn_id, { question_id: question.question_id, decision: "approve_all" });
  });
  check(answered, "the plan question was never asked");
  const answeredDetail = await client.session(turn.session_id);
  check(answeredDetail.approval_mode === "all_safe", `answered session mode ${answeredDetail.approval_mode}`);
  const otherDetail = await client.session(otherSessionID);
  check(otherDetail.approval_mode === "ask", `other session mode ${otherDetail.approval_mode}`);
  const list = await client.sessions();
  const rows = Array.isArray(list.projects) ? list.projects.flatMap((project) => (Array.isArray(project.sessions) ? project.sessions : [])) : [];
  const answeredRow = rows.find((row) => row.id === turn.session_id);
  check(answeredRow !== undefined && answeredRow.approval_mode === "all_safe", `session list row ${JSON.stringify(answeredRow)}`);
  mark(`approve-all session=all_safe other=ask list=${answeredRow?.approval_mode}`);
  console.log("APPROVAL-R22-OK");
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : error);
  process.exit(1);
});
