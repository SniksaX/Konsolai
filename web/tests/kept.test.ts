import test from "node:test";
import assert from "node:assert/strict";

import { MAX_KEPT, keep, maySecret, readKept, readKeptText } from "../src/kept.ts";
import { keepReviewDraft, reviewDraft } from "../src/answer.ts";
import { configDraftsToKeep, unsavedSections } from "../src/settingsDrafts.ts";
import { keepTyped, typedTo } from "../src/teamMember.ts";
import type { ConfigResponse } from "../src/types.ts";

const memory = (): { getItem: (name: string) => string | null; setItem: (name: string, text: string) => void; removeItem: (name: string) => void; size: () => number } => {
  const stored = new Map<string, string>();
  return { getItem: (name) => stored.get(name) ?? null, setItem: (name, text) => void stored.set(name, text), removeItem: (name) => void stored.delete(name), size: () => stored.size };
};

test("what was typed is kept until it is sent, and only so many", () => {
  const storage = memory();
  keep("a", "words", storage);
  keep("b", { on: false }, storage);
  assert.deepEqual([readKeptText("a", storage), readKept("b", storage), readKeptText("b", storage)], ["words", { on: false }, ""]);
  keep("a", "", storage);
  keep("b", null, storage);
  assert.equal(storage.size(), 0);
  for (let n = 0; n <= MAX_KEPT; n += 1) {
    keep(`n${n}`, "x", storage);
  }
  assert.deepEqual([readKept("n0", storage), readKept("n1", storage)], [null, "x"]);
  storage.setItem("konsolai.web.kept", "{broken");
  assert.equal(readKept("n1", storage), null);
});

test("an answer and a message to a member come back", () => {
  keepReviewDraft("q1", { typing: true, text: "smaller" });
  keepTyped("s1 ada", "wait");
  assert.deepEqual([reviewDraft("q1"), reviewDraft("q2"), typedTo("s1 ada")], [{ typing: true, text: "smaller" }, { typing: false, text: "" }, "wait"]);
  keepReviewDraft("q1", { typing: false, text: "" });
  assert.deepEqual(reviewDraft("q1"), { typing: false, text: "" });
});

test("a setting that can hold a key or a password never goes into the browser", () => {
  const key = (name: string): unknown => ({ key: name, type: "text", value: "old", source: "file", description: "" });
  const config = { sections: [{ name: "x", keys: ["ui.name", "database.url", "models.api_key", "web.proxy", "ui.place", "ui.same"].map(key) }] } as unknown as ConfigResponse;
  const drafts = { "ui.name": "new", "database.url": "x", "models.api_key": "x", "web.proxy": "x", "ui.place": "http://me:word@host", "ui.same": "old" };
  assert.deepEqual(configDraftsToKeep(config, drafts), { "ui.name": "new" });
  assert.equal(configDraftsToKeep(config, { "ui.same": "old" }), null);
  assert.deepEqual([maySecret("agent.turn_tokens", 3), maySecret("llm.token", "x"), maySecret("", { endpoint: "https://a@b" }), maySecret("", "https://b/v1?api_key=1")], [false, true, true, true]);
});

test("the parts of the settings with a change are known by name", () => {
  const storage = memory();
  keep("settings config", { a: 1 }, storage);
  keep('settings models "near one"', { role: "main" }, storage);
  keep("tell s1", "x", storage);
  assert.deepEqual([...unsavedSections(storage)], ["config", "models"]);
});
