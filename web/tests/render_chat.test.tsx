// SSR of the questions in the chat, one card per kind and state, with the facts
// of the server and with text alone, and of the end of a turn. The questions
// have the shape that internal/interaction and internal/web send.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { keepReviewDraft } from "../src/answer";
import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { QuestionCard } from "../src/components/QuestionCards";
import { buildConversation } from "../src/conversation";
import { createLiveState, readPlan, readQuestion } from "../src/live";
import type { Decision, SessionDetail } from "../src/types";

const nothing = (): void => undefined;
type Fields = Record<string, unknown>;

const SESSION = {
  id: "s1", title: "Fix the slug", cwd: "/w/shop", folder: "", status: "active", created_at: "", updated_at: "",
  messages: [{ seq: 1, role: "user", content: "fix the slug", html: null }], actions: [], file_changes: [], turns: [{ user_seq: 1 }],
};

function chat(props: Fields): string {
  const all = {
    bootstrap: {
      version: "v1", app: "test", cwd: "/w/shop", history: "saved", models: [{ name: "main", model: "m", remote: false, status: "up" }], approval: "ask",
      capabilities: { web: true, trajectory: true, commands: true, files: true },
    },
    session: SESSION, loading: false, messages: [], activity: [], plan: null, question: null, streamText: "", busyLabel: null,
    stats: null, notices: [], turnActive: true, history: "saved",
    onSend: nothing, onStop: nothing, onAnswer: nothing, onRegenerate: nothing, onOpenTrajectory: nothing,
    ...props,
  } as unknown as ChatViewProps;
  return renderToString(React.createElement(ChatView, all)).replace(/<!--.*?-->/g, "");
}

/** What a reader sees: no tags, no entities. */
function words(html: string): string {
  return html
    .replace(/<[^>]*>/g, "\n")
    .replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&amp;/g, "&");
}

function hasAll(html: string, wants: readonly string[]): void {
  const shown = words(html);
  for (const want of wants) {
    assert.ok(shown.includes(want), `missing: ${JSON.stringify(want.slice(0, 200))}\nin: ${shown.replace(/\n+/g, "\n").slice(0, 3000)}`);
  }
}

function hasNone(html: string, wants: readonly string[]): void {
  const shown = words(html);
  for (const want of wants) {
    assert.equal(shown.includes(want), false, `must not be there: ${want}`);
  }
}

/** The card of the open question. */
function cardOf(html: string): string {
  const card = /<section class="card card--question.*?<\/section>/s.exec(html)?.[0];
  assert.ok(card !== undefined, "the question has a card");
  return card;
}

interface Shown {
  readonly label: string;
  readonly main: boolean;
  readonly tag: string;
}

function buttonsOf(html: string): readonly Shown[] {
  return [...html.matchAll(/(<button[^>]*>)(.*?)<\/button>/gs)].map((match) => ({
    label: words(match[2]!).replace(/\s+/g, " ").trim(),
    main: match[1]!.includes("button--primary"),
    tag: match[1]!,
  }));
}

/** The answers of a card in their order, with a star at the main one. */
function answers(card: string): string[] {
  const row = card.slice(card.indexOf('class="question-actions"'));
  return buttonsOf(row).map((button) => `${button.label}${button.main ? "*" : ""}`);
}

const LABELS: Partial<Record<Decision, string>> = {
  approve: "Yes", reject: "No", approve_all: "Yes for all", quit: "Quit", yes: "Yes", no: "No", skip: "Skip", keep_some: "Keep some", change: "Change something", continue: "Continue", always: "Always for this host",
  option_1: "1", option_2: "2", option_3: "3", option_4: "Something else",
};

function ask(kind: string, fields: Fields, decisions: readonly Decision[]): Fields {
  return { question_id: `q-${kind}`, kind, title: "", detail: "", choices: decisions.map((decision) => ({ label: LABELS[decision], decision })), ...fields };
}

const CONFIRM: readonly Decision[] = ["approve", "reject", "approve_all", "quit"];
const NEVER_AUTO: readonly Decision[] = ["approve", "reject", "quit"];

const question = (kind: string, fields: Fields, decisions: readonly Decision[], props: Fields = {}): string => {
  // The page reads every question with this reader before it draws it.
  const read = readQuestion(ask(kind, fields, decisions));
  assert.ok(read !== null);
  return chat({ question: read, ...props });
};

const network = (access: Fields, more: Fields = {}): string =>
  cardOf(question("host_command", { title: "This command gets all network.", detail: "text", access: { command: "npm install", network: true, ...access }, ...more }, NEVER_AUTO));

const review = (facts: Fields, more: Fields = {}, decisions: readonly Decision[] = ["approve", "change", "reject"]): string =>
  cardOf(question("keep_files", { title: "Keep these changes? 1 file", detail: "text", review: { added: 0, removed: 0, packages: 0, ...facts }, ...more }, decisions));

const PASSED = { command: "npm test", again: true, result: "passed", text: "passed in the sandbox", exit: 0, millis: 700 };
const FAILED = { command: "npm test", again: true, result: "failed", text: "FAILED in the sandbox, exit 1", exit: 1, millis: 1200, output: "not ok 1 - slug\nexpected a-b" };

function diffOf(path: string, line: string): string {
  return `diff --git a/${path} b/${path}\n--- a/${path}\n+++ b/${path}\n@@ -1 +1 @@\n-old\n+${line}\n`;
}

// ---- every kind with text alone --------------------------------------------

const TEXT_ONLY: readonly { readonly kind: string; readonly fields: Fields; readonly decisions: readonly Decision[]; readonly want: readonly string[] }[] = [
  { kind: "plan_approval", fields: { title: "plan: write the guide", detail: "1. step one\nfiles: docs/guide.md\ncommands: go build ./..." }, decisions: CONFIRM, want: ["Quit", "No", "Run it and ask less", "Yes*"] },
  { kind: "confirm_action", fields: { title: "write a.go", detail: "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-one\n+two" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "outside_plan", fields: { title: "run: make lint", detail: "make lint\n\nwarning: outside plan" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "run_confirm", fields: { title: "Run this block?", detail: "ls -la\ncat <a & b>" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "set_confirm", fields: { title: "Turn the history off?" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "index_confirm", fields: { title: "Index 4312 files?" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "undo_confirm", fields: { title: "Undo the changes of 2 files?" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "remote_confirm", fields: { title: "this sends your prompts and file contents to api.example.test", detail: "api.example.test" }, decisions: ["yes", "no"], want: ["Stop", "No", "Yes*"] },
  { kind: "remote_confirm", fields: { title: "Allow remote model host api.example.test?", detail: "The request leaves this machine for this host." }, decisions: ["yes", "no", "always"], want: ["Stop", "No", "Always for this host", "Yes*"] },
  { kind: "mcp_private", fields: { title: "this sends MCP results from notes to the remote model", detail: "notes" }, decisions: ["yes", "no"], want: ["Stop", "No", "Yes*"] },
  { kind: "sensitive_write", fields: { title: "runs code later: write Makefile (12 B, new)\nthis file runs code later: makefile\n", detail: "all:\n\t@true <x>\n" }, decisions: NEVER_AUTO, want: ["Quit", "No", "Yes*"] },
  { kind: "run_written_file", fields: { title: "this runs a file written earlier in this turn: tool.sh", detail: "sh tool.sh run" }, decisions: CONFIRM, want: ["Quit", "No", "Yes for all", "Yes*"] },
  { kind: "host_command", fields: { title: "This command gets all network, also localhost.", detail: "curl example.test" }, decisions: NEVER_AUTO, want: ["Stop the turn", "Refuse", "Allow once*"] },
  { kind: "keep_files", fields: { title: "Keep these changes? 1 file", detail: "Check, run again on exactly these files:\n  npm test: passed\nChanged:\n  slug.js  +1 -1" }, decisions: ["approve", "change", "continue", "reject"], want: ["Keep nothing", "Change something", "Go on", "Keep all*"] },
  { kind: "keep_files", fields: { title: "Commands changed these files. Keep them?", detail: "1. dist/\n   added    dist/a.js", options: ["dist/ (1 file)", "out/ (new folder, 9 files)"] }, decisions: ["approve", "keep_some", "reject"], want: ["None of these", "All of these", "Keep selected*"] },
  { kind: "check_running", fields: { title: "Checking the result again", detail: "npm test\n  in web/" }, decisions: ["skip"], want: ["Skip the check"] },
  { kind: "clarify", fields: { title: "Which rename do you mean?", options: ["the file", "the function", "both"] }, decisions: ["option_1", "option_2", "option_3", "option_4", "skip"], want: ["c Cancel", "s Skip"] },
  { kind: "a_new_kind", fields: { title: "Something new?", detail: "with a text" }, decisions: ["approve", "reject"], want: ["No", "Yes*"] },
];

for (const { kind, fields, decisions, want } of TEXT_ONLY) {
  test(`text alone, ${kind}${fields["options"] !== undefined ? " with options" : ""}: all its text and all its answers are there`, () => {
    const card = cardOf(question(kind, fields, decisions));
    const lines = [fields["title"], fields["detail"], ...((fields["options"] as string[] | undefined) ?? [])].flatMap((part) => (typeof part === "string" ? part.split("\n") : []));
    // The sign of a changed line has a column of its own, and the group itself says the name after its number.
    hasAll(card, lines.map((line) => line.trim().replace(/^\d+\. /, "")).filter((line) => line.length > 0 && !/^(?:---|\+\+\+|@@)/.test(line)));
    assert.deepEqual(answers(card), want);
    if (kind === "clarify") {
      assert.deepEqual(buttonsOf(card).map((button) => button.label), ["1 the file", "2 the function", "3 both", "4 Something else", "c Cancel", "s Skip"]);
    }
    hasNone(card, ["never answered automatically", "Nothing is in your project yet"]);
  });

  test(`every answer of ${kind}${fields["options"] !== undefined ? " with options" : ""} is a real button, and the card does not take the focus`, () => {
    const html = question(kind, fields, decisions);
    const card = cardOf(html);
    const buttons = buttonsOf(card);
    assert.ok(buttons.length > 0);
    for (const button of buttons) {
      assert.match(button.tag, /type="(?:button|submit)"/, button.label);
      assert.equal(/tabindex="-1"/i.test(button.tag), false, `${button.label} is reached with Tab`);
    }
    assert.equal(/role="button"|<a[\s>]/.test(card), false);
    assert.equal(/autofocus/i.test(html), false);
    // While an answer is on its way nothing can be pressed twice.
    const busy = cardOf(question(kind, fields, decisions, { answering: true }));
    for (const button of buttonsOf(busy)) {
      assert.match(button.tag, /disabled=""/, button.label);
    }
  });
}

test("a question is announced, and the box stands back until it is answered", () => {
  const waits = question("host_command", { title: "t", detail: "ls", access: { command: "ls", network: true } }, NEVER_AUTO);
  assert.match(waits, /<p class="sr-only" role="status">Asks for the network<\/p>/);
  assert.match(waits, /class="composer-dock" hidden=""/);
  assert.equal(chat({}).includes('hidden=""'), false);
  const check = question("check_running", { title: "Checking the result again", detail: "npm test" }, ["skip"]);
  assert.equal(check.includes('hidden=""'), false, "a check waits for nobody");
});

// ---- a command that needs more access --------------------------------------

test("network: the command, the files it gets, what can run, and what it cannot see", () => {
  const card = network(
    {
      folder: "web/", install_scripts: true,
      notes: ["It cannot read .env and .env.local.", "The last question of this turn covers what it installs, in one line.", "This command is outside the plan."],
      lent: [
        { path: "package.json", kind: "changed", added: 1, removed: 1, scripts: "npm runs postinstall" },
        { path: "big.js", kind: "new", added: 900, removed: 0, hidden: "it is long" },
        { path: "node_modules/", kind: "packages", added: 0, removed: 0, files: 12, deleted: 2, hidden: "commands with network left them like this" },
      ],
      unseen: ["src/slug.js"], downloads: ["node_modules/a/index.js"],
    },
    { diff: diffOf("package.json", '{"postinstall":"<b>x</b>"}') },
  );
  hasAll(card, [
    "Allow the network for one command?", "npm install", "It runs in web/.",
    "It gets these files as they wait in the sealed copy:", "package.json", "big.js", "new, not shown: it is long", "+900", "12 files", "2 deleted",
    '{"postinstall":"<b>x</b>"}',
    "It can reach the whole network and this machine, and it can send project files out. The packages may run code while they install.",
    "This can run with network:", "package.json: npm runs postinstall",
    "It does not see these waiting changes, and cannot overwrite them:", "src/slug.js",
    "It does not see these files of earlier downloads, and can replace them:", "node_modules/a/index.js",
    "It cannot read .env and .env.local.",
    "This command is outside the plan.",
  ]);
  assert.match(card, /card--warn/);
  assert.match(card, /<details[^>]* open=""/, "a diff that decides is open");
  assert.equal(card.includes("<b>x</b>"), false);
  // Only the note that warns has the mark.
  assert.match(card, /class="card__note">.*?This command is outside the plan\./s);
  assert.match(card, /class="card__quiet">It cannot read \.env/);
  assert.deepEqual(answers(card), ["Stop the turn", "Refuse", "Allow once*"]);
  hasNone(card, ["It has your full access", "Yes for all", "question at the end"]);
});

test("network alone says nothing about files", () => {
  const card = network({ command: "curl example.test" });
  hasAll(card, ["curl example.test", "It can reach the whole network"]);
  hasNone(card, ["It gets these files", "It runs in", "This can run with network", "while they install", "It does not see"]);
});

test("outside the sandbox: red, with the reason and what it can do", () => {
  const card = network({ command: "docker ps", network: false, host: true, why: "it talks to docker" });
  hasAll(card, ["Run this command outside the sandbox?", "docker ps", "It talks to docker.", "It has your full access to files and network."]);
  assert.match(card, /card--bad/);
  hasNone(card, ["Allow the network for one command?"]);
  const both = network({ host: true, why: "it needs both" });
  hasAll(both, ["Run this command outside the sandbox?", "It needs both.", "It has your full access"]);
  const none = network({ network: false, no_sandbox: true, host: true, why: "bwrap is missing" });
  hasAll(none, ["Run this command without a sandbox?", "No sandbox on this machine: bwrap is missing.", "It has your full access"]);
  assert.match(none, /card--bad/);
});

// ---- the last question -----------------------------------------------------

test("keep: a passed check, a plain row for every file, and Keep all as the main answer", () => {
  const card = review(
    {
      check: PASSED, added: 3, removed: 2,
      files: [
        { path: "slug.js", kind: "changed", added: 1, removed: 1 },
        { path: "slug.test.js", kind: "new", added: 2, removed: 0, test: true },
        { path: "Makefile", kind: "changed", added: 0, removed: 1, why: "make runs it", approved: true, runs_later: true },
        { path: "logo.png", kind: "deleted", added: 0, removed: 0, hidden: "it is not text" },
        { path: "vendor/", kind: "new", added: 0, removed: 0, files: 40 },
      ],
    },
    { diff: diffOf("slug.js", "<b>new</b>") + diffOf("unlisted.js", "only in the diff") },
  );
  hasAll(card, [
    "Keep these changes?", "+1", "−1", "npm test", "passed",
    "slug.js", "slug.test.js", "new, test file", "changed, make runs it, you approved it", "deleted, not shown: it is not text", "new folder, not shown", "40 files", "unlisted.js",
  ]);
  assert.match(card, /check check--ok/);
  assert.match(card, /card--ask/);
  assert.deepEqual(answers(card), ["Keep nothing", "Change something", "Keep all*"]);
  // The diffs, the time and the number of files are on the Changes page and its tab.
  hasNone(card, ["exit 0", "5 files", "0.7 s", "only in the diff", "new</b>"]);
  assert.equal(/<details|diff-line/.test(card), false);
});

test("keep: with a way to the Changes page each file is a button", () => {
  const read = readQuestion(ask("keep_files", { review: { files: [{ path: "slug.js", kind: "changed", added: 1, removed: 1 }], added: 1, removed: 1, packages: 0 } }, ["approve", "reject"]));
  assert.ok(read !== null);
  const html = renderToString(React.createElement(QuestionCard, { question: read, plan: null, answering: false, onAnswer: nothing, onCancel: nothing, onOpenFile: nothing }));
  assert.match(html, /<button type="button" class="fact__row fact__row--opens"><span class="fact__name"><code>slug\.js<\/code>/);
});

test("keep: many files are one row for each top folder, and what runs code stays in view", () => {
  const files = [
    ...Array.from({ length: 14 }, (_, index) => ({ path: `client/src/f${index}.ts`, kind: "new", added: 58, removed: 0 })),
    { path: "client/vite.config.ts", kind: "new", added: 3, removed: 0, runs_later: true },
  ];
  const card = review({ check: PASSED, files });
  assert.match(card, /<details class="fact__group"><summary class="fact__row"><span class="fact__name"><code>client\/src<\/code><span class="fact__text">14 new files<\/span><\/span><span class="lines"><span class="lines__added">\+812</);
  assert.match(card, /<\/details><\/li><li><div class="fact__row"><span class="fact__name"><code>client\/vite\.config\.ts<\/code><span class="fact__text">new, runs or steers something later/);
  hasAll(card, ["client/src/f13.ts"]);
  assert.equal(review({ check: PASSED, files: files.slice(3) }).includes("fact__group"), false, "twelve files are twelve rows");
});

test("keep: a check that passed says at its right side that it failed earlier in this turn, else nothing", () => {
  const card = review({ check: { ...PASSED, failed_before: true } });
  assert.match(card, /<span class="check__text"><code>npm test<\/code> passed<\/span><span class="check__side">failed earlier in this turn<\/span>/);
  hasNone(review({ check: PASSED }), ["failed earlier"]);
  hasNone(review({ check: { ...FAILED, failed_before: true } }), ["failed earlier"]);
});

test("keep: a failed check is red, shows its last lines without color codes, and keeping is never the main answer", () => {
  const output = "\u001b[31mnot ok 1\u001b[0m - slug\n\u001b[1;32mexpected\u001b[39m <a-b>\n";
  const card = review({ check: { ...FAILED, output } }, {}, ["approve", "change", "continue", "reject"]);
  hasAll(card, ["The check failed. Keep the changes so far?", "npm test", " failed", "exit 1", "not ok 1 - slug\nexpected <a-b>"]);
  assert.equal(card.includes("\u001b"), false);
  assert.equal(/\[\d+(?:;\d+)*m/.test(card), false);
  assert.match(card, /card--bad/);
  assert.match(card, /check check--bad/);
  assert.deepEqual(answers(card), ["Keep nothing", "Change something", "Keep anyway", "Go on*"]);
  assert.deepEqual(answers(review({ check: FAILED })), ["Keep nothing", "Keep anyway", "Change something*"]);
});

test("keep: without a check, and with one that was not run again, the card is yellow and says why", () => {
  const untested = "Not tested since the last edit: no test, build or script ran in this turn.";
  const card = review({ not_tested: untested });
  hasAll(card, [untested]);
  assert.match(card, /check check--warn/);
  assert.match(card, /card--warn/);
  assert.deepEqual(answers(card), ["Keep nothing", "Change something", "Keep all*"]);
  hasAll(review({}), ["Not tested."]);
  const again = review({ check: { command: "npm test", again: false, why: "it ran once with network", result: "unclear", text: "ran once with network, on these changes", exit: 0, notes: ["It also saw files that are not kept."] } });
  hasAll(again, ["npm test", "was not run again: it ran once with network", "Result: ran once with network, on these changes", "It also saw files that are not kept."]);
  hasNone(again, ["on exactly these files", "passed"]);
  assert.match(again, /check check--warn/);
  // The exit code of a run that is not this one is no result of these files.
  const old = review({ check: { command: "npm test", again: false, why: "it ran once outside the sandbox", result: "failed", text: "ran once outside the sandbox, exit 2", exit: 2 } });
  hasAll(old, ["The check failed. Keep the changes so far?", "Result: ran once outside the sandbox, exit 2"]);
  assert.match(old, /check check--bad/);
});

test("keep: a check that can look like a result stands on a line of its own", () => {
  const card = review({ check: { ...PASSED, command: "npm test # passed on exactly these files: ok", folder: "web/" } });
  assert.match(card, /<pre class="check__command">npm test # passed on exactly these files: ok<\/pre>/);
  hasAll(card, ["The check in web/ passed"]);
});

test("keep: a folder of packages is one row, with those that run code, and one that is not copied says the command", () => {
  const install = {
    command: "npm install left-pad", packages: 35, files: 900, programs: 2,
    folders: [{ path: "node_modules/", packages: 35, files: 900, programs: 2, old: 3, replaced: 4, deleted: 5 }],
    lock: [{ path: "package-lock.json", text: "62 packages listed, all at registry.npmjs.org, 1 with an install script", added: 40, removed: 2, approved: true }],
  };
  const card = review({ check: PASSED, packages: 35, installs: [install], links: "2 links to other packages", stays: [{ path: "vendor/", why: "x", text: "vendor/ stays as it is.", command: "go mod vendor" }] });
  assert.match(card, /<code>node_modules\/<\/code><span class="fact__text">35 packages, 1 runs code when it is installed<\/span>/);
  hasAll(card, ["vendor/ stays as it is.", "To get the new packages, run this in the project after you keep the changes:", "go mod vendor"]);
  hasNone(card, ["2 programs", "900 files", "there before", "npm install", "package-lock.json", "62 packages", "2 links"]);
  const noFolder = review({ check: PASSED, packages: 35, installs: [{ ...install, folders: [] }] });
  hasAll(noFolder, ["package-lock.json", "lock file, 1 package runs code when it is installed", "+40", "−2"]);
});

test("keep: what is never kept stays on the card with the reason, and what is only left out does not", () => {
  const card = review({
    check: PASSED,
    parts: [{ why: "it is no package", what: "1 file", names: ["node_modules/.odd"] }, { why: "a new folder", what: "2 things", names: ["a", "b"] }],
    locks: [{ path: "yarn.lock", text: "another command left it", added: 7, removed: 0 }],
    left_out: [{ path: ".cache/a/", text: "tool cache" }, { path: "node_modules/gone", text: "its target is missing" }],
    refused: [{ path: ".git/config", text: "a git setting" }],
    refused_parts: [{ why: "a socket", what: "1 thing" }],
    commands: [{ command: "npm run lint", place: "sealed", exit: 2 }, { command: "npm run early", place: "network", exit: 0, partly: true }],
  });
  hasAll(card, [
    "other parts of packages", "1 file, 2 things, you approved them", "yarn.lock", "lock file, left by a command with network", "+7",
    "Not kept in any case:", ".git/config (a git setting)", "1 thing (a socket)",
  ]);
  hasNone(card, ["tool cache", "node_modules/gone", "npm run"]);
});

test("keep: a conflict, a stop and nothing left change the title and the answers", () => {
  const conflict = review({ conflicts: ["slug.js: it changed"], problem: "slug.js changed", stopped: "the time limit was reached" }, {}, ["change", "reject"]);
  hasAll(conflict, ["Your project changed too, so nothing is copied yet.", "These also changed in your project:", "slug.js: it changed", "Nothing was copied: slug.js changed", "Stopped: the time limit was reached."]);
  assert.match(conflict, /card--bad/);
  assert.deepEqual(answers(conflict), ["Keep nothing", "Change something", "Put both together*"]);
  const stopped = review({ check: PASSED, stopped: "the time limit was reached" }, {}, ["approve", "change", "continue", "reject"]);
  hasAll(stopped, ["Stopped: the time limit was reached. Keep the changes so far?"]);
  assert.match(stopped, /card--bad/);
  assert.deepEqual(answers(stopped), ["Keep nothing", "Change something", "Keep anyway", "Go on*"]);
  const none = review({ refused: [{ path: ".git/config", text: "a git setting" }] }, {}, ["change", "reject"]);
  hasAll(none, ["No file is left to keep. Change something, or drop the changes?", ".git/config (a git setting)"]);
  assert.deepEqual(answers(none), ["Keep nothing", "Change something*"]);
});

test("change something: a field with a name and the limit of the server, and no Send without words", () => {
  const draw = (text: string): string => {
    keepReviewDraft("q-keep_files", { typing: true, text });
    try {
      return review({ check: PASSED });
    } finally {
      keepReviewDraft("q-keep_files", { typing: false, text: "" });
    }
  };
  const card = draw("  ");
  assert.match(card, /<textarea[^>]*aria-label="What should change"/);
  assert.match(card, /<textarea[^>]*maxlength="4000"/i);
  assert.equal(/autofocus/i.test(card), false);
  assert.deepEqual(answers(card), ["Back", "Send*"]);
  assert.match(card, /<button type="submit"[^>]*disabled=""[^>]*>Send/);
  const typed = draw("use a <dash>");
  hasAll(typed, ["use a <dash>"]);
  assert.equal(/<button type="submit"[^>]*disabled/.test(typed), false);
});

test("keep some: a box per group, nothing chosen, and Keep selected waits for a choice", () => {
  const card = cardOf(question("keep_files", { title: "Keep them?", detail: "1. dist/", options: ["dist/ (1 file)", "out/ (9 files)"] }, ["approve", "keep_some", "reject"]));
  assert.equal((card.match(/<label class="clarify-option"><input type="checkbox"/g) ?? []).length, 2);
  assert.equal(card.includes("checked"), false);
  assert.match(card, /<button[^>]*disabled=""[^>]*>Keep selected</);
});

test("the last check: its command, and Skip is the only answer", () => {
  const html = question("check_running", { title: "Checking the result again", detail: "npm test\n  in web/" }, ["skip"]);
  const card = cardOf(html);
  assert.match(card, /<pre class="card__command">npm test\n {2}in web\/<\/pre>/);
  assert.match(card, /aria-busy="true"/);
  assert.equal(card.includes("card--pending"), false);
  assert.deepEqual(answers(card), ["Skip the check"]);
  assert.equal(/<button[^>]*disabled/.test(card), false, "Skip works while the check runs");
});

// ---- the plan --------------------------------------------------------------

const PLAN = {
  summary: "plan: use a dash in `slug`",
  steps: ["Change the regex", "Add a test"],
  files: ["slug.js", "Makefile"], later: ["Makefile"],
  commands: ["npm test"], mcp_tools: ["notes: search"],
};

function planned(plan: Fields, fields: Fields = {}, decisions = CONFIRM): string {
  const read = readPlan(plan);
  assert.ok(read !== null);
  return question("plan_approval", { title: plan["summary"], detail: "1. Change the regex\n2. Add a test\nfiles: slug.js, Makefile\ncommands: npm test\nmcp tools: notes: search", ...fields }, decisions, { plan: read });
}

test("the plan: numbered steps, then files, commands and MCP tools, in the card of the question", () => {
  const html = planned(PLAN);
  const card = cardOf(html);
  const plan = card.slice(0, card.indexOf('class="question-actions"'));
  hasAll(plan, ["use a dash in", "Change the regex", "Add a test", "slug.js", "Makefile", "runs code later, so it asks again", "npm test", "notes: search"]);
  hasNone(plan, ["plan: use"]);
  assert.match(plan, /<ol class="plan-steps"/);
  assert.equal((/<ol class="plan-steps".*?<\/ol>/s.exec(plan)?.[0].match(/<li>/g) ?? []).length, 2);
  const at = ['class="plan-steps"', "<h3>Files</h3>", "<h3>Commands</h3>", "<h3>MCP tools</h3>"].map((mark) => plan.indexOf(mark));
  assert.ok(at.every((place) => place >= 0), String(at));
  assert.deepEqual([...at].sort((a, b) => a - b), at);
  hasAll(card, ["Run this plan?", "2 files, 1 command, 1 MCP tool", "Run it and ask less: Konsolai still asks about the network, commands outside the sandbox"]);
  assert.deepEqual(answers(card), ["Stop", "Reject", "Run it and ask less", "Run plan*"]);
  assert.equal((html.match(/class="plan-steps"/g) ?? []).length, 1, "the plan stands in the card and nowhere else");
  assert.equal(/autofocus/i.test(html), false);
});

test("the plan: only a sealed one promises that Linux holds the commands", () => {
  const promise = "Linux keeps every command inside this plan. Any other file it changes stays out of your project until you say yes at the end.";
  hasAll(cardOf(planned({ ...PLAN, sealed: true })), [promise]);
  hasNone(cardOf(planned(PLAN)), ["Linux keeps"]);
  const less = cardOf(planned({ ...PLAN, sealed: true }, {}, ["approve", "reject"]));
  hasNone(less, ["ask less"]);
  assert.deepEqual(answers(less), ["Reject", "Run plan*"]);
});

test("the plan: a warning that only the text of the question has stays on the page", () => {
  const warning = "write roots named by the request: /srv/data";
  hasAll(planned(PLAN, { detail: `1. Change the regex\n${warning}` }), [warning]);
  const other = planned(PLAN, { title: "write b.go", detail: "the second question" });
  hasAll(cardOf(other), ["write b.go", "the second question"]);
});

// ---- the other kinds -------------------------------------------------------

test("a sensitive write with a diff shows the diff, and one with a content shows its line numbers", () => {
  const diff = "--- a/Makefile\n+++ b/Makefile\n@@ -1 +1 @@\n-all:\n+all: <evil>\n";
  const card = cardOf(question("sensitive_write", { title: "runs code later: Makefile", detail: diff, plain: true }, NEVER_AUTO));
  assert.match(card, /diff-line--del/);
  assert.match(card, /diff-line--add/);
  hasAll(card, ["Code-running write", "runs code later: Makefile", "all: <evil>"]);
  const content = cardOf(question("sensitive_write", { title: "t", detail: "all:\n\techo" }, NEVER_AUTO));
  hasAll(content, ["1  all:\n2  \techo"]);
  const plain = cardOf(question("sensitive_write", { title: "t", detail: "node_modules/a  1 file", plain: true }, NEVER_AUTO));
  hasNone(plain, ["1  node_modules"]);
});

test("a remote model and private MCP results: the card says what leaves", () => {
  const asked = cardOf(question("remote_confirm", { title: "Allow remote model host api.example.test?", detail: "The request leaves this machine for this host." }, ["yes", "no"]));
  hasAll(asked, ["pictures go to api.example.test."]);
  assert.doesNotMatch(asked, /Always/);
  const always = cardOf(question("remote_confirm", { title: "Allow remote model host api.example.test?", detail: "The request leaves this machine for this host." }, ["yes", "no", "always"]));
  hasAll(always, ["A yes counts for this chat only.", "counts for every chat of this page, also new ones, until you take it back in Settings, Models and keys."]);
  const session = cardOf(question("remote_confirm", { title: "Send this session to big-one at api.example.test?", detail: "Until now it ran on this machine. The whole conversation goes there." }, ["yes", "no"]));
  assert.match(session, /<li>Until now it ran on this machine\. The whole conversation goes there\.<\/li>/);
  assert.equal(session.split("Until now it ran").length, 2, "once");
  const remote = cardOf(question("remote_confirm", { title: "this sends your prompts and file contents to api.example.test", detail: "api.example.test" }, ["yes", "no"]));
  hasAll(remote, ["Remote model", "What leaves this machine", "Your prompts, project context, file contents and pictures go to api.example.test.", "A yes counts for this chat only.", "Nothing is sent until you approve this question."]);
  const mcp = cardOf(question("mcp_private", { title: "this sends MCP results from notes to the remote model", detail: "notes" }, ["yes", "no"]));
  hasAll(mcp, ["Private MCP server", "What leaves this machine", "Tool results from the private MCP server notes go to the remote model."]);
});

test("a remote host whose name only starts like a local one is no local service", () => {
  const host = "localhost.example.test";
  const card = cardOf(question("remote_confirm", { title: `this sends your prompts and file contents to ${host}`, detail: host }, ["yes", "no"]));
  hasAll(card, ["Remote model", "What leaves this machine"]);
  hasNone(card, ["no project data leaves it"]);
});

// internal/app/servicehint.go: the decision of these three is their label.
const SERVICE = {
  question_id: "q-service", kind: "remote_confirm",
  title: "npm test needs a service on 127.0.0.1:5432 that isn't reachable.",
  detail: "Start it and retry / Continue without this check / Stop",
  choices: ["Start it and retry", "Continue without this check", "Stop"].map((label) => ({ label, decision: label })),
  default: "Continue without this check",
};

test("a local service: nothing leaves, and the card names the command and the address", () => {
  const card = cardOf(chat({ question: readQuestion(SERVICE) }));
  hasAll(card, ["Local service", "no project data leaves it", "npm test", "127.0.0.1:5432"]);
  hasNone(card, ["What leaves this machine", "Remote model"]);
});

test("a local service: the three answers of the server are buttons", () => {
  const card = cardOf(chat({ question: readQuestion(SERVICE) }));
  assert.deepEqual(buttonsOf(card).map((button) => button.label).sort(), ["Continue without this check", "Start it and retry", "Stop"]);
});

// ---- nothing is cut, nothing is hidden -------------------------------------

const LINES = Array.from({ length: 90 }, (_, index) => `echo line-${index} && \\`).join("\n") + "\nrm -rf last";
const WIDE = `echo ${"x".repeat(20_000)} ; rm -rf last`;

for (const [name, command] of [["many lines", LINES], ["one very long line", WIDE]] as const) {
  const marked = `This command:\nCommand:\n${command.split("\n").map((line) => `  | ${line}`).join("\n")}`;
  const cases: Readonly<Record<string, () => string>> = {
    "a command with network": () => network({ command }),
    "a command with network, as text": () => cardOf(question("host_command", { title: "t", detail: command }, NEVER_AUTO)),
    "a command with network, marked in the text": () => cardOf(question("host_command", { title: "t", detail: marked }, NEVER_AUTO)),
    "the check that runs": () => cardOf(question("check_running", { title: "t", detail: command }, ["skip"])),
    "the check of the last question": () => review({ check: { ...PASSED, command } }),
    "a command of the plan": () => planned({ ...PLAN, commands: [command] }),
    "a written file that runs": () => cardOf(question("run_written_file", { title: "this runs a file written earlier in this turn: a.sh", detail: command }, CONFIRM)),
    "a command outside the plan": () => cardOf(question("outside_plan", { title: "run: echo", detail: command }, CONFIRM)),
  };
  for (const [where, draw] of Object.entries(cases)) {
    test(`a command is there to its end, ${name}: ${where}`, () => {
      const shown = words(draw());
      // Only the place is said when it fails: the text is long.
      assert.ok(shown.includes(command), `cut: ${where}`);
    });
  }
}

test("a long text that starts folded says so with a button", () => {
  const detail = Array.from({ length: 90 }, (_, index) => `  file-${index}.js`).join("\n");
  const card = cardOf(question("keep_files", { title: "Keep?", detail }, ["approve", "reject"]));
  assert.ok(buttonsOf(card).some((button) => button.label.startsWith("Show more")));
  assert.equal(words(card).includes("file-89.js"), false);
});

test("the marks of the server for hidden characters are shown as text", () => {
  const card = network({ command: "echo <U+001B>[2K good <U+202E> evil", unseen: ['"no<U+202E>te.txt"'] });
  hasAll(card, ["echo <U+001B>[2K good <U+202E> evil", '"no<U+202E>te.txt"']);
  hasAll(review({ check: PASSED, files: [{ path: '"a<U+202E>sj.exe"', kind: "new", added: 1, removed: 0 }] }), ['"a<U+202E>sj.exe"']);
});

// The server marks hidden characters in facts, not in these texts of the model.
const HIDDEN = "a\u202egnp.sh\u001b[2K\u200b\u2066";
const RAW: Readonly<Record<string, () => string>> = {
  "a file of the plan": () => planned({ ...PLAN, files: [HIDDEN] }),
  "a command of the plan": () => planned({ ...PLAN, commands: [HIDDEN] }),
  "a step of the plan": () => planned({ ...PLAN, steps: [HIDDEN] }),
  "a tool of the plan": () => planned({ ...PLAN, mcp_tools: [HIDDEN] }),
  "a title": () => cardOf(question("run_written_file", { title: `this runs a file: ${HIDDEN}`, detail: "sh a.sh" }, CONFIRM)),
  "a written file that runs": () => cardOf(question("run_written_file", { title: "t", detail: `sh ${HIDDEN}` }, CONFIRM)),
  "a command outside the plan": () => cardOf(question("outside_plan", { title: "run", detail: HIDDEN }, CONFIRM)),
  "an option of a clarifying question": () => cardOf(question("clarify", { title: "Which?", options: [HIDDEN, "b", "c"] }, ["option_1", "option_2", "option_3", "option_4", "skip"])),
};

for (const [where, draw] of Object.entries(RAW)) {
  test(`hidden characters are written out: ${where}`, () => {
    const html = draw();
    assert.equal(/[\u202a-\u202e\u2066-\u2069\u200b\u001b]/.test(html), false, "a raw character reaches the page");
    hasAll(html, ["<U+202E>"]);
  });
}

// ---- the steps -------------------------------------------------------------

test("the output of a failed step has no color codes", () => {
  const actions = [{ seq: 2, tool: "run_shell", kind: "read_only", decision: "auto", is_error: true, duration_ms: 5, exit_code: 1, command: "npm test", output: "\u001b[31mnot ok\u001b[0m 1\nexit_code: 1" }];
  const [turn] = buildConversation({ session: { ...SESSION, status: "finished", actions } as unknown as SessionDetail, turnActive: false, now: 0 });
  assert.equal(turn?.work.rows[0]?.detail, "not ok 1");
});

// ---- the end of a turn -----------------------------------------------------

const CHANGES = [
  { seq: 3, path: "slug.js", existed: true, diff: "@@ -1 +1 @@\n-a\n+b" },
  { seq: 4, path: "slug.test.js", existed: false, diff: "@@ -0,0 +1 @@\n+b" },
];

function ended(flow: Fields | null, props: Fields = {}, changes: readonly unknown[] = CHANGES): { readonly text: string; readonly buttons: string[]; readonly html: string } {
  const html = chat({
    turnActive: false, onUndo: nothing, onOpenChanges: nothing,
    session: {
      ...SESSION, status: "finished", messages: [...SESSION.messages, { seq: 9, role: "assistant", content: "Done.", html: null }],
      file_changes: changes, turns: [{ user_seq: 1, ...(flow !== null ? { flow } : {}) }],
    },
    ...props,
  });
  const from = html.indexOf('<div class="turn-end ');
  const end = from < 0 ? "" : html.slice(from, html.indexOf("</section>", from));
  return { text: words(/<p class="turn-end__text".*?<\/p>/s.exec(end)?.[0] ?? "").trim(), buttons: buttonsOf(end).map((button) => button.label), html: end };
}

const live = (fields: Fields): Fields => ({ live: { ...createLiveState(0), tryFirst: true, ...fields } });
const KEPT = { flow: "try_first", outcome: "kept", kept: 2, check: "exit 0", steps: 3 };

test("the end: kept, with Commit only in a git repository", () => {
  const kept = { size: ["2 files", "35 packages"], commit: true, undo: true };
  const now = ended(null, live({ kept }));
  assert.equal(now.text, "Kept in your project");
  assert.deepEqual(now.buttons, ["Undo", "Commit"]);
  assert.match(now.html, /turn-end--kept/);
  assert.match(now.html, /glyph--ok/);
  for (const tag of buttonsOf(now.html)) {
    assert.match(tag.tag, /type="button"/);
  }
  assert.deepEqual(ended(null, live({ kept: { ...kept, commit: false } })).buttons, ["Undo"]);
  const reloaded = ended(KEPT);
  assert.equal(reloaded.text, "Kept in your project");
  assert.deepEqual(reloaded.buttons, ["Undo"]);
});

test("the end: dropped and stopped say that nothing was kept and offer nothing to undo", () => {
  const dropped = ended({ flow: "try_first", outcome: "dropped" }, {}, []);
  assert.equal(dropped.text, "Nothing was kept. The project is unchanged.");
  assert.deepEqual(dropped.buttons, []);
  assert.match(dropped.html, /turn-end--dropped/);
  const answer = { question: ask("keep_files", {}, []), decision: "reject" };
  assert.equal(ended(null, live({ review: answer }), []).text, "Nothing was kept. The project is unchanged.");
  const stopped = ended({ flow: "try_first", outcome: "stopped" }, {}, []);
  assert.equal(stopped.text, "The turn stopped. Nothing was kept. The project is unchanged.");
  assert.deepEqual(stopped.buttons, []);
});

test("the end: undone says as it was only when nothing was left alone", () => {
  const all = ended(KEPT, { pageUndo: { skipped: 0 } });
  assert.equal(all.text, "Undone. The project is as it was before.");
  assert.deepEqual(all.buttons, []);
  const note = "slug.js changed since and was left alone.";
  const part = ended(KEPT, { pageUndo: { skipped: 1 }, undoNote: note });
  assert.equal(part.text, "Undone, but 1 path was left as it is.");
  assert.deepEqual(part.buttons, ["Undo"]);
  hasAll(part.html, [note]);
  const more = ended(KEPT, { pageUndo: { skipped: 2 } });
  assert.equal(more.text, "Undone, but 2 paths were left as they are.");
  // After a reload nobody knows what was left alone.
  const reloaded = ended({ ...KEPT, undone: true });
  assert.equal(reloaded.text, "Undone.");
  assert.deepEqual(reloaded.buttons, []);
  for (const html of [part.html, more.html, reloaded.html]) {
    hasNone(html, ["as they were", "as it was"]);
  }
});

test("the end: a turn that wrote at once, one that changed nothing, and one that runs", () => {
  const changed = ended({ flow: "plan_first", outcome: "finished" });
  assert.equal(changed.text, "Changed in your project");
  assert.deepEqual(changed.buttons, ["Undo"]);
  assert.equal(ended(null, {}, []).html, "");
  assert.equal(ended(KEPT, { turnActive: true, ...live({ turn: { id: "t", sessionId: "s1", pending: false } }) }).buttons.includes("Undo"), false);
  assert.deepEqual(ended(KEPT, { onUndo: undefined }).buttons, [], "no undo without a server that can");
});

// ---- a stop by the user, and Bring it back ----------------------------------

const STOPPED: Fields = {
  by_user: true, added: 19, removed: 2, packages: 35,
  check: { command: "npm run test", again: false, why: "you stopped it", result: "unclear", text: "", exit: 0 },
  files: [
    { path: "slug.js", kind: "changed", added: 1, removed: 1 }, { path: "slug.test.mjs", kind: "new", added: 14, removed: 0 },
    { path: "package.json", kind: "changed", added: 4, removed: 1, runs_later: true },
  ],
  installs: [{ command: "npm install", packages: 35, files: 600, programs: 2, folders: [{ path: "node_modules", packages: 35, files: 600, programs: 2 }], lock: [{ path: "package-lock.json", text: "lists 35 packages, 1 with an install script" }] }],
};

test("stopped: the question about the work so far, as in the picture", () => {
  const read = readQuestion(ask("keep_files", { title: "You stopped it. What about the work so far?", review: STOPPED }, ["continue", "approve", "change", "reject"]));
  assert.ok(read !== null);
  const html = chat({ question: read, ...live({ turn: { id: "t", sessionId: "s1", pending: false }, question: read, review: { question: read, decision: null } }) });
  const card = cardOf(html);
  assert.match(card, /<h2>You stopped it\. What about the work so far\?<\/h2>/);
  assert.match(card, /card--warn/);
  assert.match(card, /<div class="check check--warn">.*?<code>npm run test<\/code> did not run on this work yet<\/span><\/div><\/div>/s, "the check is one line");
  hasAll(card, ["slug.js", "slug.test.mjs", "package.json", "node_modules", "35 packages, 1 runs code when it is installed"]);
  assert.deepEqual(answers(card), ["Keep nothing", "Change something", "Keep anyway", "Go on*"]);
  // The question has the place of the box, and the turn has no end yet.
  assert.match(html, /<div class="composer-dock" hidden="">/);
  assert.equal(html.includes("turn-end"), false);
});

test("after Go on the box is back with a Stop that works, and it says while it stops", () => {
  const turn = live({ turn: { id: "t", sessionId: "s1", pending: false } });
  assert.match(chat(turn), /<button[^>]*aria-label="Stop"(?![^>]*disabled)[^>]*>/);
  assert.match(chat({ ...turn, stopping: true }), /<button[^>]*aria-label="Stopping…"[^>]*disabled=""/);
});

const DROPPED = { flow: "try_first", outcome: "dropped" };

test("nothing kept: one line with Bring it back, as in the picture", () => {
  const session = { ...SESSION, status: "finished", bring_back: true, messages: [...SESSION.messages, { seq: 9, role: "assistant", content: "Done.", html: null }], turns: [{ user_seq: 1, flow: DROPPED }] };
  const now = ended(null, { session, onBringBack: nothing });
  assert.equal(now.text, "Nothing was kept. The project is unchanged.");
  assert.deepEqual(now.buttons, ["Bring it back"]);
  assert.ok(now.html.indexOf("The project is unchanged.") < now.html.indexOf("Bring it back"));
  assert.deepEqual(ended(null, { session: { ...session, bring_back: false }, onBringBack: nothing }).buttons, []);
  assert.deepEqual(ended(null, { session }).buttons, [], "no button without a server that can");
  // It could not come back: the reason of the server, and no button.
  const failed = ended(null, { session: { ...session, bring_back: false }, onBringBack: nothing, bringError: "The work is gone." });
  assert.deepEqual(failed.buttons, []);
  assert.match(failed.html, /role="alert">The work is gone\.</);
  // After a new message the old line has no button.
  const sent = chat({ session, onBringBack: nothing, ...live({ turn: { id: "t", sessionId: "s1", pending: true }, optimisticUser: "continue" }) });
  hasAll(sent, ["Nothing was kept. The project is unchanged.", "continue"]);
  hasNone(sent, ["Bring it back"]);
});

test("brought back: the question is open again under the answer, without a line about the end", () => {
  const read = readQuestion(ask("keep_files", { review: { ...STOPPED, by_user: false } }, ["approve", "change", "reject"]));
  assert.ok(read !== null);
  const html = chat({
    session: { ...SESSION, messages: [...SESSION.messages, { seq: 9, role: "assistant", content: "The slug is fixed.", html: null }], turns: [{ user_seq: 1, flow: DROPPED }] },
    question: read, onBringBack: nothing,
    ...live({ turn: { id: "t", sessionId: "s1", pending: false }, broughtBack: true, question: read, review: { question: read, decision: null } }),
  });
  hasAll(html, ["fix the slug", "The slug is fixed.", "Keep these changes?"]);
  hasNone(html, ["Nothing was kept", "Bring it back", "(empty message)"]);
  assert.ok(html.indexOf("The slug is fixed.") < html.indexOf("Keep these changes?"));
});

test("a message with a quote shows the quote as a block and the question below it", () => {
  const user = (content: string): string => chat({ session: { ...SESSION, messages: [{ seq: 1, role: "user", content, html: null }] }, turnActive: false });
  const html = user("> return n + 1\n> }\n\nWhy + 1?");
  assert.match(html, /<blockquote class="message__quote">return n \+ 1\n\}<\/blockquote>/);
  hasAll(html, ["Why + 1?"]);
  hasNone(html, ["> return"]);
  assert.doesNotMatch(user("Is a > b here?"), /blockquote/);
});
