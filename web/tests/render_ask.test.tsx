// Each fact that the terminal prints for a question (internal/agent
// TestReviewHasEveryFact compares that text with the facts of the server) is on
// the card in the chat or on the Changes page. No fact may get lost between them.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChangesView } from "../src/components/ChangesView";
import { QuestionCard } from "../src/components/QuestionCards";
import { readAccess, readReview } from "../src/review";
import type { Question, SessionDetail } from "../src/types";

const nothing = (): void => undefined;

/** The text of a page as a person reads it. */
function read(html: string): string {
  return html
    .replace(/<!--.*?-->/g, "")
    .replace(/<[^>]*>/g, " ")
    .replaceAll("&quot;", '"').replaceAll("&#x27;", "'").replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&amp;", "&")
    .replace(/\s+/g, " ");
}

const cardOf = (question: Question): string => read(renderToString(React.createElement(QuestionCard, { question, answering: false, onAnswer: nothing } as never)));

const SESSION = { id: "s", title: "t", messages: [{ seq: 1, role: "user", content: "a" }], turns: [{ user_seq: 1 }], file_changes: [] } as unknown as SessionDetail;
const changesOf = (question: Question): string =>
  read(renderToString(React.createElement(ChangesView, { session: SESSION, onRefresh: nothing, onAnswer: nothing, question } as never)));

const file = (path: string, more: Record<string, unknown> = {}): Record<string, unknown> => ({ path, kind: "changed", added: 21, removed: 13, ...more });

// What fullProposal in internal/agent/review_facts_test.go gives.
const REVIEW = {
  stopped: "the step limit was reached (40 steps)",
  problem: "slug.js (it changed meanwhile)",
  check: {
    command: "npm run test", folder: "web/", again: false, why: "you skipped it", result: "failed",
    text: "in the sandbox, during the work, exit 1", exit: 1, output: "one line", notes: ["It also saw files that are not kept."],
  },
  look: {
    page: "/board?day=1", found: ["The page is wider than the phone: 612 of 390.", "The console has an error: \"x is not defined\""],
    notes: ["The model got the pictures too.", "It also saw files that are not kept too."], millis: 1300,
    views: [{ name: "phone", width: 390 }, { name: "desktop", width: 1280 }],
  },
  files: [
    file("slug.js"),
    file("long.txt", { approved: true, hidden: "you approved its diff" }),
    file("latest", { kind: "link", added: 0, removed: 0, approved: true, hidden: "you approved its diff" }),
    file("old.txt", { kind: "deleted", added: 0, approved: true, hidden: "you approved its diff" }),
    file("slug.test.mjs", { test: true }),
    file("package.json", { approved: true, runs_later: true, why: "npm runs scripts from it" }),
    file(".envrc", { runs_later: true, why: "direnv runs it" }),
    file("run.sh", { kind: "new", approved: true, runs_later: true, hidden: "you approved its diff" }),
    file("build/", { kind: "new", added: 0, removed: 0, files: 77, approved: true, runs_later: true }),
  ],
  extras: [{ folder: "client/dist", files: 14, command: "npm run build", names: ["client/dist/index.html", "client/dist/a.js"] }],
  installs: [{
    command: "npm install --save-dev vitest", packages: 35, files: 601, programs: 5, replaced: 8, deleted: 3,
    folders: [{ path: "node_modules", packages: 35, files: 601, programs: 5, old: 2, replaced: 8, deleted: 3 }],
    lock: [{ path: "package-lock.json", text: "lists 62 packages, all at registry.npmjs.org, 1 with an install script", added: 44, removed: 19, approved: true }],
  }],
  parts: [
    { why: "another command wrote it", what: "2 packages, 24 files in node_modules", names: ["leftover-a", "leftover-b"] },
    { why: "a script changed it", what: "17 files", names: ["node_modules/c"] },
  ],
  locks: [{ path: "web/package-lock.json", text: "lists 12 packages, all at registry.npmjs.org", added: 52, removed: 31 }],
  stays: [{
    path: "api/node_modules", why: "9 files of packages that were there before changed",
    text: "Not copied: api/node_modules, 9 files of packages that were there before changed. A part of it would mix two installs, so the whole folder stays as it is.",
    command: "cd api && npm install",
  }],
  left_out: [{ path: "node_modules/.vite", text: "tool cache" }, { path: "node_modules/.vitest-cache", text: "tool cache" }, { path: "node_modules/.bin/x", text: "its target is not kept" }],
  links: "1 link to another package in node_modules",
  refused: [{ path: ".npmrc", text: "you did not approve it" }, { path: "sock", text: "it is a socket" }],
  refused_parts: [{ why: "you did not approve it too", what: "2 packages, 9 files in node_modules", names: ["leftpad", "rightpad"] }],
  commands: [
    { command: "npm run lint", place: "sealed", exit: 2, note: "(in web/)" },
    { command: "npm install --save-dev vitest", place: "network", exit: 0, note: "(of the changes it saw only package.json)", partly: true },
    { command: "git fetch", place: "host", exit: 0, no_exit: true, note: "(its result was not taken)", partly: true },
  ],
  size: ["8 files", "1 new folder with 77 files", "38 packages"], added: 12, removed: 7, packages: 38,
};

const DIFF = "diff --git a/slug.js b/slug.js\n@@ -1,2 +1,3 @@\n-old\n+new\n+more\ndiff --git a/slug.test.mjs b/slug.test.mjs\n@@ -1,2 +1,3 @@\n-old\n+new\n+more\n";

function keep(review: Record<string, unknown>): Question {
  const facts = readReview(review);
  assert.ok(facts !== null);
  return {
    question_id: "q", kind: "keep_files", title: "Keep these changes?", detail: "", diff: DIFF,
    choices: [{ label: "Yes", decision: "approve" }, { label: "Change something", decision: "change" }, { label: "Continue", decision: "continue" }, { label: "No", decision: "reject" }],
    review: facts,
  };
}

/** Words that name a state and are drawn as a color or as other words. */
const STATES = new Set(["kind", "result", "place"]);

/** Every text and every number of the facts, with the place where it stands. */
function said(value: unknown, at = "", key = ""): (readonly [string, string])[] {
  if (typeof value === "string") {
    return STATES.has(key) ? [] : [[at, value]];
  }
  if (typeof value === "number") {
    return value === 0 ? [] : [[at, String(value)]];
  }
  if (Array.isArray(value)) {
    return value.flatMap((item, index) => said(item, `${at}[${index}]`, key));
  }
  return value !== null && typeof value === "object" ? Object.entries(value).flatMap(([name, item]) => said(item, `${at}.${name}`, name)) : [];
}

const has = (page: string, text: string): boolean => (/^\d+$/.test(text) ? new RegExp(`(?<![\\w.])${text}(?![\\w.])`).test(page) : page.includes(text));

/** The facts that are nowhere. reworded has what the page says in place of a text. */
const lost = (facts: unknown, page: string, reworded: Record<string, readonly string[]> = {}): string[] =>
  said(facts).filter(([, text]) => !(reworded[text] ?? [text]).every((part) => has(page, part))).map(([at, text]) => `${at}: ${text}`);

const REWORDED = {
  "1300": ["1.3 s"],
  "lists 62 packages, all at registry.npmjs.org, 1 with an install script": ["lists 62 packages, all at registry.npmjs.org", "1 package runs code when it is installed"],
  "node_modules/.vite": ["in node_modules (.vite, .vitest-cache)"],
  "node_modules/.vitest-cache": ["in node_modules (.vite, .vitest-cache)"],
};

test("each fact of the last question is on the card or on the Changes page", () => {
  const question = keep(REVIEW);
  // The sums are not said again: the rows have the parts. A command that ran on
  // these changes and is not the check is a step of the chat.
  const { size: _size, added: _added, removed: _removed, packages: _packages, ...facts } = REVIEW;
  const commands = facts.commands.filter((command) => command.partly === true);
  assert.equal(commands.length, 2);
  assert.deepEqual(lost({ ...facts, commands }, cardOf(question) + changesOf(question), REWORDED), []);
});

test("a look: the pictures on the card and on the Changes page, also when nothing was found", () => {
  const view = (name: string, width: number, hash: string): Record<string, unknown> => ({ name, width, hash, picture_width: width, picture_height: 900 });
  const question = keep({ ...REVIEW, look: { page: "/", notes: ["Nothing wrong was found."], millis: 1300, views: [view("phone", 390, "ab12"), view("desktop", 1280, "cd34"), view("other", 1, "../x")] } });
  const card = renderToString(React.createElement(QuestionCard, { question, answering: false, onAnswer: nothing } as never));
  const changes = renderToString(React.createElement(ChangesView, { session: SESSION, onRefresh: nothing, onAnswer: nothing, question } as never));
  for (const html of [card, changes]) {
    assert.deepEqual([...html.matchAll(/<img[^>]*alt="([^"]*)"[^>]*>/g)].map((found) => found[1]), ["The page on phone", "The page on desktop"]);
    assert.match(read(html), /Looked at the page \/ in a browser, on phone \(390 wide\) and desktop \(1280 wide\)/);
    assert.match(read(html), /Nothing wrong was found\./);
    assert.doesNotMatch(html, /check--ok[^>]*>[^>]*>[^>]*>[^>]*>Looked/);
  }
});

test("nobody looked: the reason and what the app printed", () => {
  const look = { why: "the app did not start", output: "Error: no port" };
  const question = keep({ ...REVIEW, look });
  assert.deepEqual(lost({ look }, cardOf(question)), []);
  assert.deepEqual(lost({ look }, changesOf(question)), []);
  assert.match(cardOf(question), /Nobody looked at the page: the app did not start/);
});

test("what decides is on the card alone", () => {
  const card = cardOf(keep(REVIEW));
  const { stopped, problem, check, look, files, stays, refused, refused_parts } = REVIEW;
  assert.deepEqual(lost({ stopped, problem, check, look, files, stays, refused, refused_parts }, card, REWORDED), []);
  for (const want of ["node_modules 35 packages, 1 runs code when it is installed", "web/package-lock.json lock file, left by a command with network"]) {
    assert.ok(card.includes(want), want);
  }
});

test("build output is one line on the card, with one box that is not checked", () => {
  const card = cardOf(keep(REVIEW));
  assert.ok(card.includes("Build output, not kept because a build makes it again."), card);
  assert.equal(card.includes("Left by test commands"), false);
  assert.ok(card.includes("client/dist 14 files, made by npm run build"), card);
  assert.equal(card.includes("index.html"), false);
});

test("the question before a web search says that only its words leave this machine", () => {
  const card = cardOf({
    question_id: "q", kind: "remote_confirm", title: "Search the web with Exa?", detail: "The words of each search go to exa.ai. Your files do not.",
    choices: [{ label: "yes", decision: "yes" }, { label: "no", decision: "no" }], default: "no",
  } as unknown as Question);
  assert.match(card, /Web search Search the web with Exa\?/);
  assert.equal(card.split("The words of each search go to exa.ai. Your files do not.").length, 2);
  assert.match(card, /What leaves this machine/);
  assert.doesNotMatch(card, /prompts|pictures|Remote model/);
});

test("a check that passed, no check and a conflict lose nothing", () => {
  const { stopped: _stopped, problem: _problem, ...rest } = REVIEW;
  const both = (review: Record<string, unknown>): string => {
    const question = keep(review);
    return cardOf(question) + changesOf(question);
  };
  const passed = both({ ...rest, check: { command: "npm run test", again: true, result: "passed", text: "passed in the sandbox, 0.7 s; it failed earlier in this turn", exit: 0, failed_before: true, millis: 700, output: "12 tests", notes: ["It ran without network."] } });
  for (const want of ["npm run test", "passed", "0.7 s", "on exactly these files", "failed earlier in this turn", "12 tests", "It ran without network."]) {
    assert.ok(passed.includes(want), `${want} in ${passed}`);
  }
  const { check: _check, ...open } = rest;
  const untested = cardOf(keep({ ...open, not_tested: "Not tested since the last edit: no test ran in this turn." }));
  assert.ok(untested.includes("Not tested since the last edit: no test ran in this turn."));
  const conflicts = ["slug.js", "a b.txt"];
  assert.deepEqual(lost({ conflicts }, cardOf(keep({ ...open, conflicts }))), []);
});

test("each fact of a command question is on its card", () => {
  const ACCESS = {
    command: "npm install x", folder: "web/", network: true, install_scripts: true, notes: ["It cannot read .env."],
    lent: [file("package.json", { scripts: "postinstall: x" }), file("lock", { hidden: "it is too long" }), file("node_modules", { kind: "packages", added: 0, removed: 0, files: 312, deleted: 2 })],
    unseen: ["b.txt", "c d"], downloads: ["web/node_modules/b"],
  };
  const access = readAccess(ACCESS);
  assert.ok(access !== null);
  const question = { question_id: "q", kind: "host_command", title: "This command gets all network.", detail: "", choices: [{ label: "Yes", decision: "approve" }, { label: "No", decision: "reject" }] } as Question;
  assert.deepEqual(lost(ACCESS, cardOf({ ...question, access })), []);
  const host = readAccess({ command: "git push", host: true, no_sandbox: true, why: "it needs your keys" });
  assert.ok(host !== null);
  assert.deepEqual(lost({ command: "git push", why: "it needs your keys" }, cardOf({ ...question, access: host })), []);
});
