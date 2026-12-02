import assert from "node:assert/strict";
import test from "node:test";
import { crashLocationLabel, firstComponentName } from "../src/crash.ts";

test("firstComponentName picks the crashing view without paths or framework frames", () => {
  const stack = [
    "",
    "    at ChatView (http://127.0.0.1/assets/app.js:25:104343)",
    "    at ErrorBoundary",
    "    at App",
  ].join("\n");
  assert.equal(firstComponentName(stack), "ChatView");
});

test("firstComponentName skips the boundary and the app shell", () => {
  assert.equal(firstComponentName("\n    at ErrorBoundary\n    at App"), null);
});

test("firstComponentName handles an empty or malformed stack", () => {
  assert.equal(firstComponentName(""), null);
  assert.equal(firstComponentName(null), null);
  assert.equal(firstComponentName("no frames here"), null);
});

test("crashLocationLabel names the view without a path", () => {
  assert.equal(crashLocationLabel("ChatView"), "Crashed in ChatView");
  assert.equal(crashLocationLabel(""), "");
  assert.equal(crashLocationLabel(null), "");
});
