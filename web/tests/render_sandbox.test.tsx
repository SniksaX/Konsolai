// SSR of the page's sandbox parts: both questions, the badge, the folder rows.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { ChangesView } from "../src/components/ChangesView";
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

/** answers lists the answer buttons of the open question, in order. */
function answers(html: string): string[] {
  const row = /<div class="question-actions">([\s\S]*?)<\/div>/.exec(html)?.[1] ?? "";
  return [...row.matchAll(/<button[^>]*>([^<]*)<\/button>/g)].map((match) => match[1] ?? "");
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
  assert.deepEqual(answers(html), ["Stop the turn", "Refuse", "Allow once"]);
});

test("the command question shows the diffs of the files that the command gets", () => {
  const diff = "diff --git a/package.json b/package.json\n--- a/package.json\n+++ b/package.json\n@@ -1 +1 @@\n-{}\n+{\"scripts\":{\"postinstall\":\"<b>x</b>\"}}\ndiff --git a/lock b/lock\nnew file mode 100644\n--- /dev/null\n+++ b/lock\n@@ -0,0 +1 @@\n+one\n";
  const question = {
    question_id: "q", kind: "host_command", title: "This command gets all network.", diff,
    detail: "Gets these files as they wait in the sandbox:\n  changed  package.json  +1 -1\nCan run with network:\n  package.json: npm runs it\nCommand:\n  | npm install",
    choices: [{ label: "Yes", decision: "approve" }, { label: "No", decision: "reject" }, { label: "Quit", decision: "quit" }],
  };
  const html = chat({ approvalMode: "all_safe", question });
  for (const want of [
    /<ul class="facts" aria-label="Files it gets">/,
    /<details class="fact__file" open=""><summary class="fact__row"><span class="fact__name"><code>package\.json<\/code>/,
    /<details class="fact__file" open=""><summary class="fact__row"><span class="fact__name"><code>lock<\/code>/,
    /diff-line--add/,
    /&lt;b&gt;x/,
    /Can run with network/,
    /package\.json: npm runs it/,
    /<pre class="card__command">npm install<\/pre>/,
  ]) {
    assert.match(html, want);
  }
  assert.deepEqual(answers(html), ["Stop the turn", "Refuse", "Allow once"]);
  assert.equal(html.includes("<b>x</b>"), false);
  assert.equal(chat({ question: { ...question, diff: undefined } }).includes("fact__file"), false);
});

test("the command is never folded away with the lists of the files", () => {
  const files = Array.from({ length: 25 }, (_, i) => `src/f${i}.ts`);
  const lists = ["Gets these files as they wait in the sandbox:", ...files.map((f) => `  new      ${f}  +1 -0`), "Can run with network:", ...files.map((f) => `  ${f}: it is code`)];
  const ask = (detail: string, diff?: string): string =>
    chat({ question: { question_id: "q", kind: "host_command", title: "This command gets all network.", detail, diff, choices: [{ label: "Yes", decision: "approve" }] } });
  const marked = [...lists, "Command:", "  | npm install &&", "  |   curl example.test/last"].join("\n");
  const html = ask(marked, "diff --git a/src/f0.ts b/src/f0.ts\nnew empty file\n");
  assert.match(html, /<pre class="card__command">npm install &amp;&amp;\n  curl example\.test\/last<\/pre>/);
  assert.match(html, /src\/f24\.ts: it is code/, "the lists do not fold either");
  // Without a diff nothing proves that the lists are not part of a command.
  assert.match(ask(marked), /src\/f24\.ts: it is code/);
  const long = ask(["Can run with network:", "  a: it is code", "Command:", ...Array.from({ length: 60 }, (_, i) => `  | echo line-${i}`)].join("\n"));
  // The card scrolls, so also a long command is whole.
  assert.ok(long.includes(`<pre class="card__command">${Array.from({ length: 60 }, (_, i) => `echo line-${i}`).join("\n")}</pre>`));
  const plain = ask("echo one\nCommand:\necho two");
  assert.match(plain, /echo one\nCommand:\necho two/);
  assert.equal(plain.includes("card__command"), false);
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
  assert.match(html, />All of these</);
  assert.match(html, />None of these</);
  assert.match(html, /file-0\.js/);
  assert.equal(html.includes("file-39.js"), false, "a long list starts collapsed");
  assert.match(html, /Show more/);
});

test("each group of the keep question stands there once, with its diff or its files below it", () => {
  const diff = "diff --git a/lefthook.yml b/lefthook.yml\n--- a/lefthook.yml\n+++ b/lefthook.yml\n@@ -0,0 +1 @@\n+run: later\n";
  const html = chat({
    approvalMode: "all_safe",
    question: {
      question_id: "q", kind: "keep_files", title: "Which of these 2 do you want to keep? Your other changes come in the next question.", diff,
      options: ["lefthook.yml · this file runs code later", "scratch/ · 2 new databases, 3 files: data that a program wrote, not code; no diff can show it"],
      matters: [{ path: "lefthook.yml", kind: "new", added: 1, removed: 0, matters: "this file runs code later" }],
      detail: "2. scratch/\n   scratch/a/app.db  (4096 bytes)\n   scratch/a/app.db-wal  (64 bytes)\n   scratch/b/app.db  (4096 bytes)",
      choices: [{ label: "Yes", decision: "approve" }, { label: "Keep some", decision: "keep_some" }, { label: "No", decision: "reject" }],
    },
  });
  assert.equal((html.match(/type="checkbox"/g) ?? []).length, 2);
  assert.equal(html.includes('checked=""'), false);
  assert.equal(html.includes("Look at these first"), false);
  assert.equal((html.match(/this file runs code later/g) ?? []).length, 1);
  for (const text of ["run: later", "scratch/a/app.db  (4096 bytes)", "scratch/a/app.db-wal  (64 bytes)", "scratch/b/app.db  (4096 bytes)"]) {
    assert.equal(html.split(text).length, 2, text);
  }
  assert.ok(html.indexOf("run: later") < html.indexOf("scratch/ · 2 new databases"));
});

test("files that matter come first in the question, with the reason in words and in the warn color", () => {
  const diff = "diff --git a/Makefile b/Makefile\n--- a/Makefile\n+++ b/Makefile\n@@ -1 +1 @@\n-old\n+all: later\n";
  const makefile = { path: "Makefile", kind: "changed", added: 1, removed: 1, runs_later: true, matters: "can run code later" } as const;
  const row = /<code>Makefile<\/code><span class="fact__matters">can run code later<\/span>/;
  const one = chat({
    approvalMode: "all_safe",
    question: {
      question_id: "q", kind: "keep_files", title: "Keep these changes?", detail: "", diff, choices: [{ label: "Yes", decision: "approve" }, { label: "No", decision: "reject" }],
      review: { added: 1, removed: 1, packages: 0, files: [makefile, { path: "a.go", kind: "changed", added: 0, removed: 0 }] },
    },
  });
  assert.match(one, row);
  // Its diff is on the Changes page, as for each file of this question.
  assert.equal((one.match(/fact__matters/g) ?? []).length, 1);
  assert.ok(one.indexOf("Makefile") < one.indexOf("a.go"));
  const groups = chat({
    approvalMode: "all_safe",
    question: {
      question_id: "q", kind: "keep_files", title: "Keep 1 group?", detail: "Makefile", diff, options: ["the project folder (1 file, 1 can run code later)"], matters: [makefile],
      choices: [{ label: "Yes", decision: "approve" }, { label: "Keep some", decision: "keep_some" }, { label: "No", decision: "reject" }],
    },
  });
  assert.match(groups, /Look at these first/);
  assert.match(groups, row);
  assert.match(groups, /all: later/);
  assert.equal((groups.match(/type="checkbox"/g) ?? []).length, 1);
});

test("the question of a turn that worked first shows the check, every diff and its answers", () => {
  const question = {
    question_id: "q", kind: "keep_files", title: "Stopped: the time limit was reached. Keep the changes so far?",
    detail: "Check, run again on exactly these files:\n  go test ./...\n  exit 1: FAILED in the sandbox",
    diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+<b>new</b>\ndiff --git a/b.go b/b.go\nnew file mode 100755\n",
    choices: [{ label: "Yes", decision: "approve" }, { label: "Change something", decision: "change" }, { label: "Continue", decision: "continue" }, { label: "No", decision: "reject" }],
  };
  const html = chat({ approvalMode: "all_safe", question });
  for (const want of [/Stopped: the time limit/, /FAILED in the sandbox/, /<h2>Stopped/, /go test \.\/\.\.\./, /<summary class="fact__row"><span class="fact__name"><code>a\.go</, /<summary class="fact__row"><span class="fact__name"><code>b\.go</, /new file mode 100755/, /diff-line--add/, /&lt;b&gt;new/]) {
    assert.match(html, want);
  }
  assert.deepEqual(answers(html), ["Keep nothing", "Change something", "Go on", "Keep all"]);
  assert.equal(html.includes('type="checkbox"'), false);
  const conflict = chat({ question: { ...question, choices: question.choices.filter((choice) => choice.decision !== "approve" && choice.decision !== "continue") } });
  assert.deepEqual(answers(conflict), ["Keep nothing", "Change something"]);
});

test("the last check shows its command and can be skipped", () => {
  const html = chat({
    approvalMode: "all_safe",
    question: { question_id: "q", kind: "check_running", title: "Checking the result again", detail: "go test ./...", choices: [{ label: "Skip", decision: "skip" }] },
  });
  assert.match(html, /go test/);
  assert.match(html, />Skip the check</);
  assert.deepEqual(answers(html), ["Skip the check"]);
  // Nothing waits for the user here: the card is not marked and the box stays.
  assert.equal(html.includes("card--pending"), false);
  assert.match(html, /<div class="composer-dock">/);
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

test("the line over the message box shows only while there is no sandbox", () => {
  const html = chat({ sandbox: "container, no inner sandbox" });
  const line = "No sandbox inside this container. Commands reach everything in it. Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look may run without asking.";
  assert.equal(html.split(line).length, 2);
  assert.ok(html.indexOf(line) < html.indexOf("composer-text"));
  assert.equal(html.includes("container, no inner sandbox"), false, "no badge");
  assert.equal(chat({}).includes("No sandbox"), false);
});

const CHANGES = [
  { seq: 3, path: "node_modules", existed: false, before_hash: "", after_hash: "folder:v1:4312:ab", diff: "new folder: 4312 files, contents not stored\n", added: 0, removed: 0, is_new: true, is_deleted: false, file_count: 4312 },
  { seq: 4, path: "old.go", existed: true, before_hash: "h", after_hash: "", diff: "--- a/old.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", added: 0, removed: 1, is_new: false, is_deleted: true },
];

test("a kept folder and a deleted file say so in the changes", () => {
  const session = { ...loadJSON<SessionDetail>("build-detail.json"), file_changes: CHANGES } as SessionDetail;
  const changes = renderToString(React.createElement(ChangesView, { session, onRefresh: nothing }));
  assert.match(changes, /change-file__summary">new folder, 4312 files</);
  assert.match(changes, /change-file__summary">deleted</);
});

test("the Changes view says when older changes are missing", () => {
  const session = { ...loadJSON<SessionDetail>("build-detail.json"), file_changes: CHANGES } as SessionDetail;
  const text = (more: boolean): string =>
    renderToString(React.createElement(ChangesView, { session: { ...session, file_changes_more: more }, onRefresh: nothing })).replaceAll("<!-- -->", "");
  assert.match(text(true), /Older changes are not listed\./);
  assert.equal(text(false).includes("Older changes"), false);
});

test("a question of the sandbox has no line numbers, and a file has", () => {
  const question = {
    question_id: "q", kind: "sensitive_write", title: "keep this part of the installed packages?",
    detail: "node_modules/a  1 file\nnode_modules/b  2 files", choices: [{ label: "Yes", decision: "approve" }, { label: "No", decision: "reject" }],
  };
  const plain = chat({ question: { ...question, plain: true } });
  assert.match(plain, /node_modules\/a {2}1 file/);
  assert.equal(plain.includes("1  node_modules/a"), false);
  assert.match(chat({ question }), /1 {2}node_modules\/a {2}1 file\n2 {2}node_modules\/b {2}2 files/);
});
