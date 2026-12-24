// SSR of the page's sandbox parts: both questions, the badge, the folder rows.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { ChangesView } from "../src/components/ChangesView";
import { buildConversation } from "../src/conversation";
import type { SessionDetail } from "../src/types";
import { loadJSON } from "./v071/fixtures";

const nothing = (): void => undefined;

function chat(overrides: Record<string, unknown>): string {
  const props = {
    bootstrap: {
      version: "v1", app: "test", cwd: "/w", history: "saved", models: [], approval: "ask",
      capabilities: { web: true, trajectory: true, commands: true, files: true },
    },
    session: loadJSON<SessionDetail>("build-detail.json"), loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null,
    stats: null, notices: [], turnActive: true, history: "saved",
    onSend: nothing, onStop: nothing, onAnswer: nothing, onRegenerate: nothing, onOpenTrajectory: nothing,
    ...overrides,
  } as unknown as ChatViewProps;
  return renderToString(React.createElement(ChatView, props)).replace(/<!--.*?-->/g, "");
}

test("the command question shows its warning and never offers approve-all", () => {
  const title = "This command gets all network, also localhost. The project's files can be sent out.";
  const html = chat({
    approvalMode: "all_safe",
    question: {
      question_id: "q", kind: "host_command", title, detail: "curl example.test",
      choices: [{ label: "Yes", decision: "approve" }, { label: "No", decision: "reject" }, { label: "Quit", decision: "quit" }],
    },
  });
  assert.match(html, /Needs more access/);
  assert.ok(html.includes(title.replace("'", "&#x27;")), "the whole warning");
  assert.match(html, /curl example\.test/);
  assert.match(html, /never answered automatically/);
  assert.equal(html.includes("Yes for all"), false);
});

test("the keep question has a checkbox per group and nothing chosen", () => {
  const files = Array.from({ length: 40 }, (_, i) => `dist/file-${i}.js`).join("\n");
  const html = chat({
    approvalMode: "all_safe",
    question: {
      question_id: "q", kind: "keep_files", title: "Keep 2 groups?", detail: files, options: ["dist (40 files)", "node_modules (new folder, 4312 files)"],
      choices: [{ label: "Yes", decision: "approve" }, { label: "Keep some", decision: "keep_some" }, { label: "No", decision: "reject" }],
    },
  });
  assert.equal((html.match(/type="checkbox"/g) ?? []).length, 2);
  assert.equal(html.includes('checked=""'), false);
  assert.match(html, /<button[^>]*disabled=""[^>]*>Keep selected</);
  assert.match(html, />Keep all</);
  assert.match(html, />Keep nothing</);
  assert.match(html, /file-0\.js/);
  assert.equal(html.includes("file-39.js"), false, "a long list starts collapsed");
  assert.match(html, /Show more/);
});

test("the question of a turn that worked first shows the check, every diff and its answers", () => {
  const question = {
    question_id: "q", kind: "keep_files", title: "Stopped: the time limit was reached. Keep the changes so far?",
    detail: "Check, run again on exactly these files:\n  go test ./...\n  exit 1: FAILED in the sandbox",
    diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+<b>new</b>\ndiff --git a/b.go b/b.go\nnew file mode 100755\n",
    choices: [{ label: "Yes", decision: "approve" }, { label: "Change something", decision: "change" }, { label: "Continue", decision: "continue" }, { label: "No", decision: "reject" }],
  };
  const html = chat({ approvalMode: "all_safe", question });
  for (const want of [/Stopped: the time limit/, /FAILED in the sandbox/, /<summary>a\.go</, /<summary>b\.go</, /diff-line--add/, /&lt;b&gt;new/, />Keep all</, />Change something</, />Continue</, />Keep nothing</, /Nothing is in your project yet/]) {
    assert.match(html, want);
  }
  assert.equal(html.includes('type="checkbox"'), false);
  const conflict = chat({ question: { ...question, choices: question.choices.filter((choice) => choice.decision !== "approve" && choice.decision !== "continue") } });
  assert.equal(conflict.includes(">Keep all<") || conflict.includes(">Continue<"), false);
});

test("the last check shows its command and can be skipped", () => {
  const html = chat({
    approvalMode: "all_safe",
    question: { question_id: "q", kind: "check_running", title: "Checking the result again", detail: "go test ./...", choices: [{ label: "Skip", decision: "skip" }] },
  });
  assert.match(html, /go test/);
  assert.match(html, />Skip the check</);
  assert.equal(html.includes("Waiting for your answer"), false);
});

test("a held file shows its diff", () => {
  const html = chat({
    question: {
      question_id: "q", kind: "sensitive_write", title: "runs code later: package.json",
      detail: "--- a/package.json\n+++ b/package.json\n@@ -1 +1 @@\n-old\n+new\n",
      choices: [{ label: "Yes", decision: "approve" }],
    },
  });
  assert.match(html, /diff__path">package\.json</);
  assert.match(html, /diff-line--add/);
});

test("the badge shows only while there is no sandbox", () => {
  assert.match(chat({ sandbox: "container, no inner sandbox" }), /badge--warn"[^>]*>container, no inner sandbox</);
  assert.equal(chat({}).includes("without the sandbox"), false);
});

const CHANGES = [
  { seq: 3, path: "node_modules", existed: false, before_hash: "", after_hash: "folder:v1:4312:ab", diff: "new folder: 4312 files, contents not stored\n", added: 0, removed: 0, is_new: true, is_deleted: false, file_count: 4312 },
  { seq: 4, path: "old.go", existed: true, before_hash: "h", after_hash: "", diff: "--- a/old.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", added: 0, removed: 1, is_new: false, is_deleted: true },
];

test("a kept folder is no link and a deleted file says so", () => {
  const session = { ...loadJSON<SessionDetail>("build-detail.json"), file_changes: CHANGES } as SessionDetail;
  const [turn] = buildConversation({ session, turnActive: false, now: 0 });
  const work = renderToString(
    React.createElement(WorkCard, { view: turn!.work, files: turn!.files, commands: turn!.commands, notes: [], onOpenFile: nothing, defaultOpen: true }),
  );
  assert.match(work, /<span>node_modules<\/span>/);
  assert.match(work, />new folder, 4312 files</);
  assert.equal(work.includes('title="Open node_modules"'), false);
  assert.match(work, /work-badge--deleted">deleted</);
  const changes = renderToString(React.createElement(ChangesView, { session, onRefresh: nothing, onBackToChat: nothing }));
  assert.match(changes, /change-file__summary">new folder, 4312 files</);
  assert.match(changes, /change-file__summary">deleted</);
});

test("a file link starts at the session's folder", () => {
  const paths = ["sub/a.go", "b.go", "/etc/notes"];
  const file_changes = paths.map((path, index) => ({ ...CHANGES[1], seq: 3 + index, path, after_hash: "h", is_deleted: false }));
  const session = { ...loadJSON<SessionDetail>("build-detail.json"), file_changes, folder: "sub" } as SessionDetail;
  const [turn] = buildConversation({ session, turnActive: false, now: 0 });
  const links = (folder: string): string[] => {
    const html = renderToString(
      React.createElement(WorkCard, { view: turn!.work, files: turn!.files, commands: turn!.commands, notes: [], folder, onOpenFile: nothing, defaultOpen: true }),
    );
    return [...html.matchAll(/work-files__link" title="Open ([^"]+)"/g)].map((match) => match[1]!).sort();
  };
  assert.deepEqual(links("sub"), ["sub/a.go"]);
  assert.deepEqual(links(""), ["b.go", "sub/a.go"]);
  assert.match(chat({ session, turnActive: false, onOpenFile: nothing }), /title="Open sub\/a\.go"/);
  assert.equal(chat({ session, turnActive: false, onOpenFile: nothing }).includes('title="Open b.go"'), false);
});

test("the Changes view says when older changes are missing", () => {
  const session = { ...loadJSON<SessionDetail>("build-detail.json"), file_changes: CHANGES } as SessionDetail;
  const text = (more: boolean): string =>
    renderToString(React.createElement(ChangesView, { session: { ...session, file_changes_more: more }, onRefresh: nothing, onBackToChat: nothing })).replaceAll("<!-- -->", "");
  assert.match(text(true), /· the newest 2 changed files/);
  assert.match(text(false), /· 2 changed files/);
});
