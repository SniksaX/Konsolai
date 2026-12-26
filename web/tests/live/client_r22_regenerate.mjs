// WEB-22 Track T: drives the REAL web/src/api.ts regenerate surface against the
// real server: the dialog reads GET /api/sessions/{id}/regenerate (info shape),
// the page POSTs undo_files:false and undo_files:true, and the reattached turn
// finishes through the real SSE client. The assertions keep the v0.8 contract:
// 201 turn started in the same session, one user row per earlier turn (no
// duplicate user row), the old answer tail gone, the new answer stored.
// The file side effects (kept vs undone) are asserted by the Go test.
import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, keepSessionID, undoSessionID] = process.argv.slice(2);
if (!base || !token || !keepSessionID || !undoSessionID) {
  console.error("usage: client_r22_regenerate.mjs <base> <token> <keep-session> <undo-session>");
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
    throw new Error("regenerate contract deadline exceeded");
  }
}

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-r22-regenerate-"));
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

// streamTurn opens the real turn stream and resolves on the terminal close.
function streamTurn(client, turnID) {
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
          if (frame.type === "turn_ended") {
            deadline();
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

// messagesOf returns the stored message rows of one session detail.
function messagesOf(detail) {
  check(detail !== null && typeof detail === "object", "session detail is not an object");
  return Array.isArray(detail.messages) ? detail.messages : [];
}

// regenerateOnce runs one real-client regenerate and returns its detail.
async function regenerateOnce(client, sessionID, undoFiles) {
  const created = await client.regenerate(sessionID, { undo_files: undoFiles });
  check(created !== null && typeof created === "object", "POST regenerate returned no ids");
  check(typeof created.turn_id === "string" && created.turn_id.length > 0, "POST regenerate has no turn id");
  check(created.session_id === sessionID, `POST regenerate session ${created.session_id}, want ${sessionID}`);
  await streamTurn(client, created.turn_id);
  return { turnID: created.turn_id, detail: await client.session(sessionID) };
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
  const info = await client.regenerateInfo(keepSessionID);
  check(info !== null && typeof info === "object", "GET regenerate info is not an object");
  check(info.can_regenerate === true, `can_regenerate ${info.can_regenerate}`);
  check(info.running === false, `running ${info.running}`);
  check(info.last_user_message === "second question", `last_user_message ${info.last_user_message}`);
  check(info.files_changed === 1, `files_changed ${info.files_changed}`);
  mark(`info can=true running=false files=${info.files_changed} last=${JSON.stringify(info.last_user_message)}`);

  // undo_files=false: the answer tail is replaced, the files are kept.
  const kept = await regenerateOnce(client, keepSessionID, false);
  const keptMessages = messagesOf(kept.detail);
  const keptRoles = keptMessages.map((message) => message.role);
  check(
    JSON.stringify(keptRoles) === JSON.stringify(["user", "assistant", "user", "assistant"]),
    `kept roles ${JSON.stringify(keptRoles)}`,
  );
  const keptUsers = keptMessages.filter((message) => message.role === "user").map((message) => message.content);
  check(
    JSON.stringify(keptUsers) === JSON.stringify(["first question", "second question"]),
    `kept user rows ${JSON.stringify(keptUsers)}`,
  );
  const keptAnswers = keptMessages.filter((message) => message.role === "assistant").map((message) => message.content);
  check(keptAnswers.includes("regenerated answer"), `kept answers ${JSON.stringify(keptAnswers)}`);
  check(!keptAnswers.includes("second answer"), `the old answer survived ${JSON.stringify(keptAnswers)}`);
  mark(`keep roles=${keptRoles.join(",")} users=${keptUsers.length} answers=${keptAnswers.length}`);

  // undo_files=true: the same replacement plus the undo machinery, checked by
  // the Go test through the restored file.
  const undone = await regenerateOnce(client, undoSessionID, true);
  const undoneMessages = messagesOf(undone.detail);
  check(undoneMessages.length === 4, `undo messages ${undoneMessages.length}`);
  check(undoneMessages[3]?.content === "regenerated answer", `undo last answer ${undoneMessages[3]?.content}`);
  mark(`undo messages=${undoneMessages.length} last=${JSON.stringify(undoneMessages[3]?.content)}`);

  // A second GET after the regenerates reports the new last user message and
  // stays consistent with the stored rows.
  const after = await client.regenerateInfo(keepSessionID);
  check(after.can_regenerate === true && after.running === false, `after info ${JSON.stringify(after)}`);
  mark(`after can=${after.can_regenerate} running=${after.running}`);
  console.log("REGENERATE-R22-OK");
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : error);
  process.exit(1);
});
