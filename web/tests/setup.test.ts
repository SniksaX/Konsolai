// First-run setup: the pure state, the wire readers and the Skip flag.
import test from "node:test";
import assert from "node:assert/strict";

import {
  INITIAL_SETUP,
  canSaveChoice,
  foundServers,
  readSetupServers,
  readSetupSkipped,
  readSetupTest,
  setupReducer,
  writeSetupSkipped,
} from "../src/setup.ts";
import type { SetupAction, SetupState } from "../src/setup.ts";

const A = { server: "ollama", model: "a" };
const B = { server: "ollama", model: "b" };

function run(...actions: readonly SetupAction[]): SetupState {
  return actions.reduce(setupReducer, INITIAL_SETUP);
}

test("a model can be saved only after it answered", () => {
  assert.equal(canSaveChoice(run()), false);
  assert.equal(canSaveChoice(run({ type: "choose", choice: A })), false);
  assert.equal(canSaveChoice(run({ type: "choose", choice: A }, { type: "test" })), false);
  const failed = run({ type: "choose", choice: A }, { type: "test" }, { type: "tested", choice: A, result: { phase: "failed", message: "no" } });
  assert.equal(canSaveChoice(failed), false);
  const passed = run({ type: "choose", choice: A }, { type: "test" }, { type: "tested", choice: A, result: { phase: "ok", latencyMs: 5 } });
  assert.equal(canSaveChoice(passed), true);
  assert.equal(canSaveChoice(setupReducer(passed, { type: "save" })), false, "no second save while one runs");
  const retry = setupReducer(setupReducer(passed, { type: "save" }), { type: "saveFailed", message: "disk full" });
  assert.equal(retry.saveError, "disk full");
  assert.equal(canSaveChoice(retry), true);
});

test("choosing another model forgets the test, also one still on its way", () => {
  const moved = run({ type: "choose", choice: A }, { type: "test" }, { type: "choose", choice: B });
  assert.equal(moved.test.phase, "idle");
  const late = setupReducer(moved, { type: "tested", choice: A, result: { phase: "ok", latencyMs: 5 } });
  assert.equal(canSaveChoice(late), false);
});

test("Retry starts over", () => {
  assert.deepEqual(run({ type: "choose", choice: A }, { type: "lookFailed", message: "x" }, { type: "look" }), INITIAL_SETUP);
});

test("readSetupServers keeps well-formed rows only", () => {
  const servers = readSetupServers({
    servers: [
      { id: "ollama", name: "Ollama", port: 11434, endpoint: "http://127.0.0.1:11434/v1", start_command: "ollama serve", found: true, models: ["a", 3, ""] },
      { id: "vllm", endpoint: "http://127.0.0.1:8000/v1", found: "yes", models: null },
      { name: "no id" },
      null,
    ],
  });
  assert.equal(servers.length, 2);
  assert.deepEqual(servers[0]?.models, ["a"]);
  assert.equal(servers[1]?.name, "vllm");
  assert.deepEqual(foundServers({ phase: "done", servers }).map((server) => server.id), ["ollama"]);
  for (const bad of [null, undefined, "x", [], {}, { servers: "x" }]) {
    assert.deepEqual(readSetupServers(bad), []);
  }
});

test("readSetupTest treats anything unclear as a failure", () => {
  assert.deepEqual(readSetupTest({ ok: true, latency_ms: 12 }), { phase: "ok", latencyMs: 12 });
  assert.deepEqual(readSetupTest({ ok: false, message: "HTTP 404" }), { phase: "failed", message: "HTTP 404" });
  for (const bad of [null, undefined, {}, { ok: "true" }]) {
    assert.equal(readSetupTest(bad).phase, "failed");
  }
});

test("Skip is remembered in the tab and storage failures are harmless", () => {
  const data = new Map<string, string>();
  const storage = {
    getItem: (key: string): string | null => data.get(key) ?? null,
    setItem: (key: string, value: string): void => void data.set(key, value),
  };
  assert.equal(readSetupSkipped(storage), false);
  writeSetupSkipped(storage);
  assert.equal(readSetupSkipped(storage), true);
  const broken = {
    getItem: (): string | null => {
      throw new Error("denied");
    },
    setItem: (): void => {
      throw new Error("denied");
    },
  };
  writeSetupSkipped(broken);
  assert.equal(readSetupSkipped(broken), false);
  assert.equal(readSetupSkipped(null), false);
});
