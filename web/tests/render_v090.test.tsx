// v0.9.0: the effort preset in the composer and the status line.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { StatusBar } from "../src/components/StatusBar";
import { statusView } from "../src/status";

const NOW = Date.parse("2026-12-09T12:00:00Z");
const NOW_ISO = new Date(NOW).toISOString();

function props(extra: Record<string, unknown>): ChatViewProps {
  return {
    bootstrap: { version: "v1", app: "0.9.0", cwd: "/work/app", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "online" }], approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true } },
    session: { id: "s1", title: "t", status: "done", messages: [], turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 1000, prompt_tokens: 10, completion_tokens: 5, model_calls: 1, model: "m", actions: 0, files_changed: 0 }] },
    loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null, stats: null, notices: [],
    turnActive: false, history: "saved", now: NOW,
    onSend: () => undefined, onStop: () => undefined, onAnswer: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
    ...extra,
  } as unknown as ChatViewProps;
}

test("v0.9.0 the composer has an Effort select next to Approval and the status line shows the effort", () => {
  const html = renderToString(React.createElement(ChatView, props({ effort: "max", onEffortChange: () => undefined })));
  const approval = html.indexOf("<span>Approval</span>");
  const effort = html.indexOf("<span>Effort</span>");
  assert.ok(approval > 0 && effort > approval, "Effort follows Approval");
  assert.match(html, /<option value="low">Low<\/option><option value="medium">Medium<\/option><option value="max"[^>]*>Max<\/option>/);
  assert.match(html, /status-bar__effort[^>]*>effort <!-- -->max</);
  assert.doesNotMatch(html, / style="/);
});

test("v0.9.0 without an effort handler the composer and status line are as before", () => {
  const html = renderToString(React.createElement(ChatView, props({})));
  assert.doesNotMatch(html, /<span>Effort<\/span>/);
  assert.doesNotMatch(html, /status-bar__effort/);
  const bar = renderToString(React.createElement(StatusBar, { view: statusView([{ turn: 1, model_calls: 1, prompt_tokens: 10, completion_tokens: 2 } as never], null, false) }));
  assert.doesNotMatch(bar, /effort/);
});
