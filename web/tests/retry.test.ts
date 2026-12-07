import test from "node:test";
import assert from "node:assert/strict";

import { retryRoute } from "../src/retry.ts";
import type { Message } from "../src/types.ts";

function msg(seq: number, role: Message["role"], content: string, toolCalls = false): Message {
  return {
    seq,
    role,
    content,
    html: null,
    tool_calls: toolCalls ? [{ id: `c${seq}`, type: "function", function: { name: "run_shell", arguments: "{}" } }] : null,
    tool_call_id: role === "tool" ? `c${seq - 1}` : null,
    cwd: null,
  };
}

test("Retry on a failed turn whose user message is stored regenerates it", () => {
  const stored = [msg(1, "user", "map the web turn")];
  assert.equal(retryRoute(stored, "map the web turn"), "regenerate");
  const withTools = [
    msg(1, "user", "map the web turn"),
    msg(2, "assistant", "", true),
    msg(3, "tool", "error: lookup can only run read-only commands"),
  ];
  assert.equal(retryRoute(withTools, "map the web turn"), "regenerate");
});

test("Retry sends a new turn when the failed user message is not the stored tail", () => {
  assert.equal(retryRoute([], "map the web turn"), "send");
  assert.equal(retryRoute(null, "map the web turn"), "send");
  assert.equal(retryRoute([msg(1, "user", "something else")], "map the web turn"), "send");
});

test("Retry never regenerates an earlier answered message with the same text", () => {
  // The stored detail predates the failed turn: the last user row is an
  // earlier, answered copy of the same text, which regenerate would replace.
  const answered = [msg(1, "user", "map the web turn"), msg(2, "assistant", "web turns start in live.go")];
  assert.equal(retryRoute(answered, "map the web turn"), "send");
});
