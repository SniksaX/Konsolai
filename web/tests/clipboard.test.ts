// Tests for the clipboard helper: modern API, legacy fallback, failures.

import test from "node:test";
import assert from "node:assert/strict";

import { copyText } from "../src/clipboard.ts";
import type { CopyDocument, CopyEnvironment, CopyTextArea } from "../src/clipboard.ts";

interface FakeDocument {
  readonly document: CopyDocument;
  readonly state: { selected: string[]; removed: number };
}

function fakeDocument(execResult: boolean): FakeDocument {
  const state: { selected: string[]; removed: number } = { selected: [], removed: 0 };
  const textarea: CopyTextArea = {
    value: "",
    style: {},
    setAttribute: () => undefined,
    select() {
      state.selected.push(textarea.value);
    },
    remove() {
      state.removed += 1;
    },
  };
  const document: CopyDocument = {
    createElement: () => textarea,
    body: { appendChild: () => undefined },
    execCommand: () => execResult,
  };
  return { document, state };
}

test("copyText prefers navigator.clipboard", async () => {
  const calls: string[] = [];
  const environment: CopyEnvironment = {
    clipboard: {
      writeText: async (text: string) => {
        calls.push(text);
      },
    },
    document: null,
  };
  assert.equal(await copyText("hello", environment), true);
  assert.deepEqual(calls, ["hello"]);
});

test("copyText falls back to execCommand when clipboard rejects", async () => {
  const fake = fakeDocument(true);
  const environment: CopyEnvironment = {
    clipboard: {
      writeText: async () => {
        throw new Error("denied");
      },
    },
    document: fake.document,
  };
  assert.equal(await copyText("fallback", environment), true);
  assert.deepEqual(fake.state.selected, ["fallback"]);
  assert.equal(fake.state.removed, 1);
});

test("copyText reports failure instead of throwing", async () => {
  const fake = fakeDocument(false);
  assert.equal(await copyText("text", { clipboard: null, document: fake.document }), false);
  assert.equal(await copyText("text", { clipboard: null, document: null }), false);
  assert.equal(await copyText("", { clipboard: null, document: null }), false);
  assert.equal(await copyText(null, { clipboard: null, document: null }), false);
});

test("copyText survives a broken document", async () => {
  const environment: CopyEnvironment = {
    clipboard: null,
    document: {
      createElement: () => {
        throw new Error("no document");
      },
      body: null,
    },
  };
  assert.equal(await copyText("text", environment), false);
});
