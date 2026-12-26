// Drives the REAL built web client (web/src/api.ts) through the WEB-18 page
// flows the stream does not cover: session rename/delete, the page command API,
// bounded session paging and the history clear dialogs. The Go test starts the
// real server with a scripted provider and asserts on the MARK lines + exit code.
//
// The client source is real: web/src/api.ts is SSR-built by Vite here; this
// script only shims window.location.origin/window.setTimeout/fetch with the
// key and the loopback Origin the strict CSRF rule requires on every
// state-changing request.

import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token] = process.argv.slice(2);
if (!base || !token) {
  console.error("usage: client_actions.mjs <base> <token>");
  process.exit(2);
}

const STEP_TIMEOUT_MS = 20000;
const startedAt = Date.now();
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};
function deadline() {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error(`live actions deadline exceeded after ${STEP_TIMEOUT_MS} ms`);
  }
}

async function loadClient() {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-live-actions-"));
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
  const { ApiClient, ApiError } = await loadClient();
  const origin = new URL(base).origin;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (input, init = {}) => {
    const url = typeof input === "string" ? new URL(input, base).toString() : input;
    const method = (init.method ?? "GET").toUpperCase();
    const headers = new Headers(init.headers ?? {});
    headers.set("X-Konsolai-Key", key);
    if (method !== "GET" && method !== "HEAD") {
      headers.set("Origin", origin);
    }
    return realFetch(url, { ...init, headers });
  };
  globalThis.window = { location: { origin }, setTimeout: (fn, ms) => setTimeout(fn, ms) };

  const tab = new ApiClient();

  // waitTurn creates one turn and follows it to a terminal frame.
  const waitTurn = (request) =>
    new Promise((resolve, reject) => {
      const frames = [];
      let created = null;
      let close = () => {};
      let settled = false;
      const settle = (error) => {
        if (settled) {
          return;
        }
        settled = true;
        clearTimeout(timer);
        close();
        if (error) {
          reject(error);
        } else {
          resolve({ created, frames });
        }
      };
      const timer = setTimeout(() => settle(new Error("turn stream timed out")), STEP_TIMEOUT_MS);
      void tab.createTurn(request).then((turn) => {
        created = turn;
        close = tab.openEvents(
          { turn: turn.turn_id },
          {
            onEvent: (frame) => {
              frames.push(frame);
              if (frame.type === "turn_ended") {
                settle(null);
              }
            },
            onError: (error) => settle(error instanceof Error ? error : new Error(String(error))),
            onClosed: () => settle(null),
          },
        );
      }).catch((error) => settle(error));
      deadline();
    });

  // Two turns in one session, so the session has four stored messages to page.
  const first = await waitTurn({ text: "first stored turn", intent: "answer" });
  check(first.created !== null, "the first turn returned no ids");
  const sessionID = first.created.session_id;
  const second = await waitTurn({ text: "second stored turn", intent: "answer", session_id: sessionID });
  check(second.created.session_id === sessionID, "the second turn opened a new session");
  // A third turn in its own session gives us a session to delete.
  const other = await waitTurn({ text: "session to delete", intent: "answer" });
  const deletedID = other.created.session_id;
  deadline();
  mark(`turn-sessions same=true other=${deletedID !== sessionID}`);

  // --- bounded paging -------------------------------------------------------
  const page1 = await tab.session(sessionID, { limit: 2 });
  check(Array.isArray(page1.messages) && page1.messages.length === 2, `page1 has ${page1.messages?.length} messages`);
  check(page1.has_more === true, "page1 does not report has_more");
  check(typeof page1.next_cursor === "string" && page1.next_cursor.length > 0, "page1 has no next_cursor");
  const page2 = await tab.session(sessionID, { limit: 2, before: page1.next_cursor });
  check(Array.isArray(page2.messages) && page2.messages.length > 0, "page2 is empty");
  const page1Seqs = page1.messages.map((message) => message.seq);
  const page2Seqs = page2.messages.map((message) => message.seq);
  check(page2Seqs.every((seq) => page1Seqs.every((older) => seq !== older)), "pages overlap");
  check(Math.min(...page2Seqs) < Math.min(...page1Seqs), "page2 is not older than page1");
  mark(`paging page1=${page1.messages.length} more=${page1.has_more} page2=${page2.messages.length}`);
  for (const query of [{ limit: 0 }, { limit: -1 }, { limit: 1.5 }, { before: "not-a-cursor" }, { before: "%%%" }]) {
    let code = "";
    try {
      await tab.session(sessionID, query);
    } catch (error) {
      code = error instanceof ApiError ? error.code : "not-api-error";
    }
    check(code === "bad_request", `invalid paging query ${JSON.stringify(query)} -> ${code}`);
  }
  mark("paging-invalid code=bad_request");

  // --- commands -------------------------------------------------------------
  const listing = await tab.commands();
  const commands = Array.isArray(listing.commands) ? listing.commands : [];
  const dataCommands = commands.filter((command) => command.class === "data");
  const runnable = commands.filter((command) => command.runnable === true);
  check(dataCommands.length === 20, `${dataCommands.length} data commands`);
  check(runnable.length === 20 && runnable.every((command) => command.class === "data"), "runnable commands include a non-data class");
  const historyRun = await tab.runCommand({ name: "history" });
  check(historyRun.exit_code === 0 && Array.isArray(historyRun.result?.items), "the history command returned no result");
  mark(`commands data=${dataCommands.length} runnable=${runnable.length} history-exit=${historyRun.exit_code}`);
  let refused = "";
  try {
    await tab.runCommand({ name: "set" });
  } catch (error) {
    refused = error instanceof ApiError ? error.code : "not-api-error";
  }
  check(refused === "forbidden", `interactive command -> ${refused}`);
  let unknown = "";
  try {
    await tab.runCommand({ name: "not-a-command" });
  } catch (error) {
    unknown = error instanceof ApiError ? error.code : "not-api-error";
  }
  check(unknown === "bad_request", `unknown command -> ${unknown}`);
  mark("commands-refused interactive=forbidden unknown=bad_request");

  // --- rename / delete ------------------------------------------------------
  const renamed = await tab.renameSession(sessionID, "Renamed via client");
  check(renamed.title === "Renamed via client", `rename returned ${renamed.title}`);
  await tab.deleteSession(deletedID);
  let gone = "";
  try {
    await tab.session(deletedID);
  } catch (error) {
    gone = error instanceof ApiError ? error.code : "not-api-error";
  }
  check(gone === "not_found", `deleted session detail -> ${gone}`);
  mark("rename-delete renamed=true deleted-404=not_found");

  // --- clear dialogs --------------------------------------------------------
  const metadata = await tab.clearHistoryMetadata();
  check(Array.isArray(metadata.scopes) && metadata.scopes.length === 2, "clear metadata has no scopes");
  const cleared = await tab.clearSessions({ scope: "project", confirm: "clear project history", include_facts: false });
  check(cleared.deleted.sessions > 0, "clear project deleted no session");
  let clearedGone = "";
  try {
    await tab.session(sessionID);
  } catch (error) {
    clearedGone = error instanceof ApiError ? error.code : "not-api-error";
  }
  check(clearedGone === "not_found", `cleared session detail -> ${clearedGone}`);
  mark(`clear scopes=${metadata.scopes.length} deleted=${cleared.deleted.sessions} gone=${clearedGone}`);
  console.log("LIVE-ACTIONS-OK");
}

try {
  await main();
} catch (error) {
  console.error(`LIVE-ACTIONS-FAILED: ${error instanceof Error ? error.stack ?? error.message : String(error)}`);
  process.exit(1);
}
