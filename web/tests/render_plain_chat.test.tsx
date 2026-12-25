// The page of a chat without a folder: Home, a turn at work and one that ended.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import * as React from "react";
import { renderToString } from "react-dom/server";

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

test("a chat on Home: the folder and the flow are folded away, and Send needs no folder", () => {
  const html = view({ session: DRAFT });
  assert.match(html, /placeholder="Ask anything\. No folder needed\."/);
  // They stay in the page for the motion, and nobody can see or reach them.
  assert.match(html, /class="composer__fold composer__fold--closed"/);
  assert.match(readFileSync("src/styles/composer.css", "utf8"), /\.composer__fold--closed \{[^}]*visibility: hidden;/);
  assert.doesNotMatch(html, /the app line|no sandbox|sealed copy|on your machine|role="radiogroup"/i);
  assert.match(html, /home__starters home__starters--hidden/, "the starters need a project, and only keep their place");
  const code = view({ session: DRAFT, chat: false });
  assert.match(code, /Folder: shop/);
  assert.match(code, /class="composer__fold"/);
  assert.match(code, /placeholder="Describe it, or paste a screenshot"/);
  assert.equal(code.includes(STARTERS[0]?.title ?? ""), true);
});

test("a chat that ended: 2 searches, the answer, and nothing about a folder", () => {
  const html = view();
  assert.match(html, />2 searches</);
  assert.match(html, /Skyfold\./);
  assert.match(html, /placeholder="Ask a follow-up"/);
  assert.doesNotMatch(html, FOLDER_THINGS);
  assert.doesNotMatch(html, /composer__fold/);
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
