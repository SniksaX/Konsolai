// The page of a chat without a folder: Home, a turn at work and one that ended.
import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ApiClient } from "../src/api";
import { ChatView } from "../src/components/ChatView";
import { beginTurn, reduceLive } from "../src/live";
import { STARTERS } from "../src/home";

const T0 = Date.parse("2026-12-08T12:00:00Z");
const nothing = (): void => undefined;

const MODELS = [{ name: "main", model: "qwen-test", remote: false, status: "online" }];

const search = (seq: number, query: string): Record<string, unknown> => ({
  seq, tool: "web_search", target: query, display: query, kind: "web", decision: "auto", is_error: false, duration_ms: 700, output: "",
});

const ENDED = {
  id: "c1", kind: "chat", title: "Names for a calendar app", cwd: "", status: "finished", created_at: "", updated_at: "",
  messages: [
    { seq: 1, role: "user", content: "Give me names", html: null, tool_calls: null, tool_call_id: null, cwd: null },
    { seq: 9, role: "assistant", content: "Skyfold.", html: "<p>Skyfold.</p>", tool_calls: null, tool_call_id: null, cwd: null },
  ],
  actions: [search(3, "calendar app names"), search(4, "skyfold calendar")],
  file_changes: [],
  turns: [{ user_seq: 1, duration_ms: 3000, prompt_tokens: 100, completion_tokens: 20 }],
};

const DRAFT = { ...ENDED, id: "draft", title: "", messages: [], actions: [], turns: [] };

function view(more: Record<string, unknown> = {}): string {
  return renderToString(React.createElement(ChatView, {
    bootstrap: { version: "v1", app: "test", cwd: "/w/shop", history: "saved", approval: "ask", models: MODELS, capabilities: { web: true, trajectory: true, commands: true, files: true } },
    models: MODELS, session: ENDED, loading: false, activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [], turnActive: false,
    history: "saved", sandbox: "no sandbox", approvalMode: "ask", effort: "medium", flow: "try_first", now: T0 + 3000, chat: true,
    folder: { current: { name: "shop", path: "/w/shop" }, recent: [], onPick: nothing, onBrowse: nothing }, starters: true,
    appBar: React.createElement("p", null, "the app line"),
    onSend: nothing, onStop: nothing, onAnswer: nothing, onRegenerate: nothing, onEffortChange: nothing, onApprovalChange: nothing, onFlowChange: nothing,
    ...more,
  } as never)).replaceAll("<!-- -->", "");
}

const FOLDER_THINGS = /the app line|no sandbox|sealed copy|Try first|Folder: |on your machine/i;

test("a chat on Home: the switch and a box that needs no folder", () => {
  const html = view({ session: DRAFT, onKind: nothing });
  assert.match(html, /aria-pressed="true"[^>]*>Chat</);
  assert.match(html, /placeholder="Ask anything\. No folder needed\."/);
  assert.doesNotMatch(html, FOLDER_THINGS);
  assert.equal(html.includes(STARTERS[0]?.title ?? ""), false, "the starters need a project");
  const code = view({ session: DRAFT, onKind: nothing, chat: false });
  assert.match(code, /Folder: shop/);
  assert.equal(code.includes(STARTERS[0]?.title ?? ""), true);
});

test("a chat that ended: 2 searches, the answer, and nothing about a folder", () => {
  const html = view();
  assert.match(html, />2 searches</);
  assert.match(html, /Skyfold\./);
  assert.match(html, /placeholder="Ask a follow-up"/);
  assert.doesNotMatch(html, FOLDER_THINGS);
  assert.doesNotMatch(html, /Kind of session/);
});

test("a chat at work says just Working", () => {
  const frames: readonly (readonly [string, Record<string, unknown>])[] = [
    ["turn_started", { session: "c1", intent: "ask", model: "m", started_at: new Date(T0).toISOString() }],
    ["tool_started", { id: "s1", tool: "web_search", target: "calendar app names" }],
  ];
  const live = frames.reduce((state, [type, data], index) => reduceLive(state, { id: String(index + 1), type, data } as never, { now: T0 + 3000 }), { ...beginTurn("c1", T0), optimisticUser: "Give me names" });
  const html = view({ session: { ...ENDED, status: "active", messages: [], actions: [], turns: [] }, live, activity: live.activity, turnActive: true });
  assert.match(html, />Working</);
  assert.match(html, /calendar app names/);
  assert.doesNotMatch(html, FOLDER_THINGS);
});

test("Open in a folder sends the folder of the chat, and a chat turn its kind", async () => {
  const realFetch = globalThis.fetch;
  const sent: unknown[] = [];
  globalThis.fetch = (async (url: string, init: RequestInit) => {
    sent.push([init.method, String(url), JSON.parse(String(init.body))]);
    return { ok: true, status: 200, statusText: "OK", json: async () => ({ id: "c1", turn_id: "t1", session_id: "c1" }) };
  }) as unknown as typeof fetch;
  try {
    const client = new ApiClient();
    await client.openInFolder("c 1", "/work/shop");
    await client.createTurn({ message: "Hi", kind: "chat" } as never);
  } finally {
    globalThis.fetch = realFetch;
  }
  assert.deepEqual(sent, [
    ["POST", "/api/sessions/c%201/open-folder", { workspace: "/work/shop" }],
    ["POST", "/api/turns", { message: "Hi", kind: "chat" }],
  ]);
});
