// WEB-22 Track T: drives the REAL web/src/api.ts and the REAL reducer
// (web/src/live.ts) through the v0.8 live-visibility frames of a real
// write+printing-shell turn against the real server:
//   - model_status frames reach the reducer (state.modelState),
//   - tool_output frames from the real run_shell stdout reach the reducer
//     (state.toolOutputs of the tool-call id),
//   - the enriched file_changed frame (path, diff, line counts) reaches the
//     reducer's live Changes view (state.liveFileChanges).
// The plan question is answered through the real client too. The Go test
// (TestLiveClientR22LiveFrames) asserts the MARK lines and exit code.
//
// The client source is real: web/src/api.ts and web/src/live.ts are SSR-built
// by Vite here; this script only shims window.location.origin/
// window.setTimeout/fetch with the key and the loopback Origin the
// strict CSRF rule requires on non-GET requests.

import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token] = process.argv.slice(2);
if (!base || !token) {
  console.error("usage: client_r22_live.mjs <base> <token>");
  process.exit(2);
}

const STEP_TIMEOUT_MS = 60000;
const startedAt = Date.now();
const mark = (line) => console.log(`MARK ${line}`);
const check = (condition, message) => {
  throwIf(!condition, message);
};
function throwIf(condition, message) {
  if (condition) {
    throw new Error(message);
  }
}
function deadline() {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error("live frames deadline exceeded");
  }
}

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-r22-"));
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
    if (method !== "GET" && method !== "HEAD") {
      headers.set("Origin", pageOrigin);
    }
    return realFetch(url, { ...init, headers });
  };
  globalThis.window = {
    location: { origin: base },
    setTimeout: (fn, ms) => setTimeout(fn, ms),
  };

  const client = new api.ApiClient();
  const created = await client.createTurn({ text: "write and run the live file" });
  check(created && created.turn_id, "turn was not created");
  let state = live.markTurnId(live.createLiveState(Date.now()), created.turn_id, created.session_id);
  const counts = { model_status: 0, tool_output: 0, file_changed: 0 };
  // turn_ended clears the live fields by design, so the assertions read the
  // snapshot the reducer had while each frame arrived.
  let seenModel = null;
  let seenOutput = null;
  let seenChange = null;
  let answered = false;

  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("live frames stream timed out")), STEP_TIMEOUT_MS);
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
      { turn: created.turn_id },
      {
        onEvent: (frame) => {
          deadline();
          if (Object.prototype.hasOwnProperty.call(counts, frame.type)) {
            counts[frame.type] += 1;
          }
          state = live.reduceLive(state, frame);
          if (frame.type === "model_status") {
            seenModel = state.modelState;
          }
          if (frame.type === "tool_output") {
            seenOutput = state.toolOutputs["shell-live"] ?? null;
          }
          if (frame.type === "file_changed") {
            const changes = Array.isArray(state.liveFileChanges) ? state.liveFileChanges : [];
            seenChange = changes.find((item) => item.path === "live.txt") ?? null;
          }
          if (frame.type === "question" && !answered) {
            answered = true;
            const question = frame.data ?? {};
            check(typeof question.question_id === "string", "question frame has no id");
            client
              .answer(created.turn_id, { question_id: question.question_id, decision: "approve" })
              .catch((error) => {
                clearTimeout(timer);
                reject(error);
              });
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

  check(answered, "the plan question was never answered");
  check(counts.model_status > 0, `no model_status frame reached the client: ${JSON.stringify(counts)}`);
  check(counts.tool_output > 0, `no tool_output frame reached the client: ${JSON.stringify(counts)}`);
  check(counts.file_changed > 0, `no enriched file_changed frame reached the client: ${JSON.stringify(counts)}`);

  const modelState = seenModel;
  check(modelState !== null && typeof modelState === "object", "the reducer never had a model state");
  const phase = String(modelState.phase ?? "");
  check(["waiting_first_token", "thinking", "streaming"].includes(phase), `unexpected model phase ${phase}`);
  check(Number.isFinite(modelState.tokens) && modelState.tokens >= 0, `model tokens ${modelState.tokens}`);

  const output = seenOutput;
  check(output !== null && typeof output === "object", "the reducer never had live output for shell-live");
  check(typeof output.text === "string" && output.text.includes("hello-live"), `live stdout ${JSON.stringify(output.text)}`);
  check(output.truncated === false, "live stdout is flagged truncated");

  const change = seenChange;
  check(change !== null && typeof change === "object", "the reducer never had the live live.txt change");
  check(typeof change.diff === "string" && change.diff.includes("hello-live"), "the live file change has no diff");
  check(change.linesAdded >= 1 && change.linesRemoved === 0, `live line counts +${change.linesAdded} -${change.linesRemoved}`);

  mark(`model-status phase=${phase} tokens=${modelState.tokens}`);
  mark(`tool-output id=shell-live stdout=hello-live truncated=false`);
  mark(`file-change path=live.txt lines-added=${change.linesAdded} diff=true`);
  mark(`live-frames ok model_status=yes tool_output=yes file_changed=yes`);
  console.log("LIVE-R22-OK");
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : error);
  process.exit(1);
});
