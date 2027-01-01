// First-run setup: every state of the screen, rendered through SetupView.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { SetupView } from "../src/components/SetupScreen";
import { INITIAL_SETUP } from "../src/setup";
import type { SetupServer, SetupState } from "../src/setup";

function server(id: string, found: boolean, models: readonly string[]): SetupServer {
  return { id, name: id.toUpperCase(), port: 1234, endpoint: `http://127.0.0.1:1234/v1`, startCommand: `start ${id}`, found, models };
}

function render(state: Partial<SetupState>): string {
  const nothing = (): void => undefined;
  return renderToString(
    <SetupView
      state={{ ...INITIAL_SETUP, ...state }}
      onLook={nothing}
      onChoose={nothing}
      onTest={nothing}
      onSave={nothing}
      onSaveManual={nothing}
      onSkip={nothing}
    />,
  ).replaceAll("<!-- -->", "");
}

/** button returns the opening tag of the button with this label. */
function button(html: string, label: string): string | null {
  const match = [...html.matchAll(/<button[^>]*>(?:(?!<\/button>).)*<\/button>/gs)].find((m) => m[0].replace(/<[^>]*>/g, "").trim() === label);
  return match === undefined ? null : (match[0].match(/^<button[^>]*>/)?.[0] ?? null);
}

function isDisabled(html: string, label: string): boolean {
  const tag = button(html, label);
  assert.ok(tag !== null, `no "${label}" button`);
  return / disabled=""/.test(tag);
}

const TWO = { phase: "done", servers: [server("ollama", true, ["qwen3:8b", "llama3"]), server("vllm", false, [])] } as const;
const CHOICE = { server: "ollama", model: "qwen3:8b" };

test("looking: a status line, Skip works, nothing to save", () => {
  const html = render({});
  assert.match(html, /role="status"[^>]*><p>Looking for model servers/);
  assert.equal(isDisabled(html, "Skip"), false);
  assert.match(button(html, "Retry") ?? "", /aria-disabled="true"/);
  assert.equal(button(html, "Test model"), null);
  assert.doesNotMatch(html, /<details/);
});

test("nothing found: start commands, Retry and the manual form are shown", () => {
  const html = render({ detection: { phase: "done", servers: [server("ollama", false, []), server("vllm", false, [])] } });
  assert.match(html, /No model server found/);
  assert.match(html, /<code>start ollama<\/code>/);
  assert.match(html, /<code>start vllm<\/code>/);
  assert.equal(isDisabled(html, "Retry"), false);
  assert.match(html, /<details[^>]* open=""/);
  assert.match(html, /asks for your permission in each chat before it sends anything/);
  assert.equal(button(html, "Test model"), null);
});

test("servers found: native radios in one group, no start commands", () => {
  const html = render({ detection: TWO });
  assert.equal((html.match(/type="radio"/g) ?? []).length, 2);
  assert.equal((html.match(/name="setup-model"/g) ?? []).length, 2);
  assert.match(html, /<legend>OLLAMA/);
  assert.doesNotMatch(html, /VLLM|start ollama/);
  assert.doesNotMatch(html, /<details[^>]* open=""/);
  assert.equal(isDisabled(html, "Test model"), true);
  assert.equal(isDisabled(html, "Save and open chat"), true);
});

test("a server without models says so and leaves the manual form open", () => {
  const html = render({ detection: { phase: "done", servers: [server("ollama", true, [])] } });
  assert.match(html, /lists no models/);
  assert.match(html, /<details[^>]* open=""/);
  assert.equal(button(html, "Test model"), null);
});

test("picked, testing, failed and passed", () => {
  const picked = render({ detection: TWO, choice: CHOICE });
  assert.equal((picked.match(/checked=""/g) ?? []).length, 1);
  assert.equal(isDisabled(picked, "Test model"), false);
  assert.equal(isDisabled(picked, "Save and open chat"), true);

  const testing = render({ detection: TWO, choice: CHOICE, test: { phase: "running" } });
  assert.match(button(testing, "Testing…") ?? "", /aria-disabled="true"/);
  assert.equal(isDisabled(testing, "Testing…"), false, "the focused button must keep the focus");
  assert.match(testing, /Waiting for the model to answer/);

  const failed = render({ detection: TWO, choice: CHOICE, test: { phase: "failed", message: "HTTP 404" } });
  assert.match(failed, /role="status"[^>]*><p>HTTP 404/);
  assert.equal(isDisabled(failed, "Save and open chat"), true);

  const passed = render({ detection: TWO, choice: CHOICE, test: { phase: "ok", latencyMs: 1234 } });
  assert.match(passed, /answered in 1\.2 s/);
  assert.equal(isDisabled(passed, "Save and open chat"), false);
});

test("saving locks the screen; a failed save and a failed detection are alerts", () => {
  const ok = { phase: "ok", latencyMs: null } as const;
  const saving = render({ detection: TWO, choice: CHOICE, test: ok, saving: true });
  assert.equal(isDisabled(saving, "Saving…"), true);
  assert.equal(isDisabled(saving, "Skip"), true);

  const refused = render({ detection: TWO, choice: CHOICE, test: ok, saveError: "a config file already exists" });
  assert.match(refused, /role="alert"[^>]*>Could not save: a config file already exists/);

  const down = render({ detection: { phase: "failed", message: "offline" } });
  assert.match(down, /role="alert"[^>]*>Could not look for model servers: offline/);
  assert.equal(isDisabled(down, "Retry"), false);
});

test("the picked model and the answer of the model are marked", () => {
  const passed = render({ detection: TWO, choice: CHOICE, test: { phase: "ok", latencyMs: 1234 } });
  assert.equal((passed.match(/setup__model--picked/g) ?? []).length, 1);
  assert.match(passed, /<p><svg class="glyph glyph--ok"[^>]*aria-hidden="true"[^>]*>.*?<\/svg>The model answered in 1\.2 s\.<\/p>/s);
  const failed = render({ detection: TWO, choice: CHOICE, test: { phase: "failed", message: "HTTP 404" } });
  assert.doesNotMatch(failed, /glyph--ok/);
});

test("one main button: Test model until the model answered, then Save and open chat", () => {
  const main = (html: string): string[] =>
    [...html.matchAll(/<button[^>]*button--primary[^>]*>(.*?)<\/button>/gs)].map((match) => (match[1] ?? "").replace(/<[^>]*>/g, "").trim());
  assert.deepEqual(main(render({ detection: TWO, choice: CHOICE })), ["Test model"]);
  assert.deepEqual(main(render({ detection: TWO, choice: CHOICE, test: { phase: "ok", latencyMs: 1 } })), ["Save and open chat"]);
  assert.deepEqual(main(render({ detection: { phase: "failed", message: "offline" } })), ["Retry"]);
});

test("the way with an API key is told, and stays closed", () => {
  const html = render({ detection: { phase: "done", servers: [server("ollama", false, [])] } });
  assert.match(html, /<details class="setup__manual"><summary>Use a provider with an API key/);
  assert.match(html, /konsolai \/set key gpt/);
});
