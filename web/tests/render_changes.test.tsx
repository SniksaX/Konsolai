// SSR of the Changes page in each state, of the diffs, and of the undo dialog.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ApiClient, ApiError } from "../src/api";
import { keepReviewDraft } from "../src/answer";
import { ChangesView, noteDrafts } from "../src/components/ChangesView";
import type { ChangesViewProps } from "../src/components/ChangesView";
import { DiffBlock } from "../src/components/DiffBlock";
import { UndoDialog } from "../src/components/UndoDialog";
import { readReview } from "../src/review";
import type { Decision, Question, SessionDetail } from "../src/types";
import { UNDO_START, readUndoAnswer } from "../src/undo";
import type { TurnEnd } from "../src/turnEnd";
import type { UndoState } from "../src/undo";

const nothing = (): void => undefined;

function page(props: Partial<ChangesViewProps>): string {
  return renderToString(
    React.createElement(ChangesView, { session: SESSION, onRefresh: nothing, onAnswer: nothing, onSend: nothing, onUndo: nothing, ...props } as never),
  ).replace(/<!--.*?-->/g, "");
}

/** The question or the end of the turn at the bottom. */
function dock(html: string): string {
  const at = html.indexOf('<div class="chg-dock">');
  return at < 0 ? "" : html.slice(at);
}

/** The labels of the buttons at the bottom, with a star at the main one. */
function answers(html: string): string[] {
  return [...dock(html).matchAll(/<button type="(?:button|submit)" class="([^"]*)"[^>]*>([^<]*)<\/button>/g)].map((match) => `${match[2]}${match[1]!.includes("--primary") ? "*" : ""}`);
}

/** The left column: the names and what stands beside them. */
function side(html: string): string {
  return (/<aside.*?<\/aside>/s.exec(html)?.[0] ?? "").replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
}

const SESSION = {
  id: "s",
  title: "Fix the parser",
  messages: [{ seq: 1, role: "user", content: "a" }],
  turns: [{ user_seq: 1 }],
  file_changes: [],
} as unknown as SessionDetail;

const DIFF = [
  "diff --git a/parse.go b/parse.go", "--- a/parse.go", "+++ b/parse.go", "@@ -4,2 +4,2 @@", " func parse() {", "-\told()", "+\tnew()",
  "diff --git a/parse_test.go b/parse_test.go", "--- a/parse_test.go", "+++ b/parse_test.go", "@@ -0,0 +1 @@", "+package parse",
  "diff --git a/a b.txt b/a b.txt", "--- a/a b.txt", "+++ b/a b.txt", "@@ -1 +0,0 @@", "-gone", "",
].join("\n");

const REVIEW = {
  check: { command: "go test ./...", again: true, result: "passed", text: "passed in the sandbox", exit: 0, millis: 700, notes: ["It ran without network."], output: "ok parse" },
  files: [
    { path: "parse.go", kind: "changed", added: 1, removed: 1 },
    { path: "parse_test.go", kind: "new", added: 1, removed: 0, test: true },
    { path: '"a b.txt"', kind: "deleted", added: 0, removed: 1 },
    { path: "logo.png", kind: "changed", added: 0, removed: 0, hidden: "it is not text" },
  ],
  installs: [
    {
      command: "npm install left-pad", packages: 7, files: 90, programs: 2,
      folders: [{ path: "node_modules", packages: 7, files: 90, programs: 2, old: 3, replaced: 4, deleted: 5 }],
      lock: [{ path: "package-lock.json", text: "12 packages listed, 2 with an install script", added: 40, removed: 2, approved: true }],
    },
  ],
  parts: [{ why: "it is no package", what: "1 file", names: ["node_modules/.odd"] }],
  locks: [{ path: "yarn.lock", text: "another command left it" }],
  stays: [{ path: "vendor", why: "x", text: "vendor stays as it is.", command: "go mod vendor" }],
  left_out: [{ path: ".cache/a", text: "tool cache" }, { path: ".cache/b", text: "tool cache" }, { path: "node_modules/gone", text: "its target is missing" }],
  links: "2 links to other packages",
  refused: [{ path: ".env", text: "it can hold secrets" }],
  refused_parts: [{ why: "a socket", what: "1 thing" }],
  commands: [
    { command: "npm install left-pad", place: "network", exit: 0 },
    { command: "go vet ./...", place: "sealed", exit: 1, note: "after the last change" },
    { command: "make lint", place: "sealed", exit: 0, partly: true },
  ],
  size: ["4 files", "7 packages"], added: 2, removed: 2, packages: 7,
};

const CHOICES: Record<string, Decision> = { Yes: "approve", "Change something": "change", No: "reject" };

function ask(review: Record<string, unknown> | null = REVIEW, more: Partial<Question> = {}, without: readonly Decision[] = []): Question {
  const facts = readReview(review);
  return {
    question_id: "q1",
    kind: "keep_files",
    title: "Keep these changes?",
    detail: "",
    diff: DIFF,
    choices: Object.entries(CHOICES).filter(([, decision]) => !without.includes(decision)).map(([label, decision]) => ({ label, decision })),
    ...(facts !== null ? { review: facts } : {}),
    ...more,
  };
}

const STORED = [
  { seq: 2, path: "earlier.go", existed: true, diff: "@@ -1 +1 @@\n-a\n+b" },
  { seq: 12, path: "last.go", existed: true, diff: "@@ -1 +1 @@\n-secret of the diff\n+d" },
];

function stored(flow: Record<string, unknown> | null, changes: readonly unknown[] = STORED): SessionDetail {
  return {
    ...SESSION,
    messages: [{ seq: 1, role: "user", content: "a" }, { seq: 10, role: "user", content: "b" }],
    turns: [{ user_seq: 1 }, { user_seq: 10, ...(flow !== null ? { flow } : {}) }],
    file_changes: changes,
  } as unknown as SessionDetail;
}

test("a waiting question stands at the bottom, and the page above it has every other fact", () => {
  const html = page({ question: ask(), turnActive: true });
  assert.match(dock(html), /<h2>Keep these changes\?<\/h2>.*glyph--ok.*<code>go test \.\/\.\.\.<\/code> passed/s);
  assert.deepEqual(answers(html), ["Keep nothing", "Change something", "Keep all*"]);
  assert.equal(/parse\.go|left-pad/.test(dock(html)), false, "the page is the list");
  assert.equal(side(html), "parse.go +1 −1 parse_test.go +1 &quot;a b.txt&quot; −1 logo.png node_modules 7 packages Left out: a, b and 1 link");
  for (const want of [
    "new, test file", "&quot;a b.txt&quot;", "logo.png", "not shown: it is not text", "The question has no diff of this path.",
    "npm install left-pad", "which you approved", "7 packages with 90 files and 2 programs.", "3 packages were there before: 4 files replaced, 5 deleted.",
    "2 packages run code when they are installed.", "package-lock.json", "12 packages listed, you approved it", "+40",
    "Among them: 2 links to other packages.", "node_modules/.odd, 1 file (it is no package)", "Left by another command with network, without the diff:", "yarn.lock", "another command left it",
    "It ran again on exactly these files, 0.7 s.", "It ran without network.", "ok parse",
    "Left out: 2 tool caches in .cache (a, b).", "node_modules/gone (its target is missing)", ".env (it can hold secrets)", "1 thing (a socket)", "vendor stays as it is.", "go mod vendor", "Copy the command to get the new packages",
  ]) {
    assert.ok(html.includes(want), want);
  }
  for (const gone of ["go vet", "make lint", "Refresh", "Open chat", "Fix the parser", "Undo"]) {
    assert.equal(html.includes(gone), false, gone);
  }
  // The quoted name of the facts and the plain name of the diff are one file; the last one is the folder of packages.
  assert.equal((html.match(/data-file=/g) ?? []).length, 5);
  assert.match(html, />gone<\/span>/);
});

test("files are open until many lines are drawn, and the rest is closed", () => {
  const rows = Array.from({ length: 390 }, (_, index) => `+row ${index}`).join("\n");
  const diff = Array.from({ length: 7 }, (_, index) => `diff --git a/f${index}.go b/f${index}.go\n--- a/f${index}.go\n+++ b/f${index}.go\n@@ -0,0 +1,391 @@\n${rows}\n+last of ${index}\n`).join("");
  const html = page({ question: ask(null, { diff }) });
  assert.equal((html.match(/chg-file__toggle" aria-expanded="true"/g) ?? []).length, 6);
  assert.equal((html.match(/chg-file__toggle" aria-expanded="false"/g) ?? []).length, 1);
  assert.match(html, /last of 5/);
  assert.equal(html.includes("last of 6"), false);
});

test("packages alone are a list too", () => {
  const html = page({ question: ask({ ...REVIEW, files: [] }, { diff: undefined }) });
  assert.match(side(html), /^node_modules 7 packages/);
  assert.match(html, /7 packages with 90 files/);
});

test("a failed check is red, shows its last lines and never makes keeping the main answer", () => {
  const review = { ...REVIEW, check: { ...REVIEW.check, result: "failed", text: "FAILED in the sandbox", exit: 1, output: "--- FAIL: TestParse\nexit status 1" } };
  const html = page({ question: ask(review, { choices: [...ask().choices, { label: "Continue", decision: "continue" }] }) });
  assert.match(html, /The check failed\. Keep the changes so far\?/);
  assert.match(html, /keep-bar--bad/);
  assert.deepEqual(answers(html), ["Keep nothing", "Change something", "Keep anyway", "Go on*"]);
  assert.match(html, /<pre[^>]*aria-label="The last lines it printed">--- FAIL: TestParse\nexit status 1<\/pre>/);
  assert.match(html, /on exactly these files, 0\.7 s\. It ended with exit 1\./);
});

test("a check that did not run says so", () => {
  const { check: _check, ...review } = REVIEW;
  const html = page({ question: ask({ ...review, not_tested: "Nothing was tested: there is no test." }) });
  assert.match(dock(html), /glyph--warn.*Nothing was tested: there is no test\./s);
  assert.match(dock(page({ question: ask(review) })), /glyph--warn.*Not tested\./s, "also when the server says nothing");
  // What can look like a check and is none.
  assert.match(html, /none of them is a check:.*make lint.*exit 0/s);
});

test("what weakens the check stands beside it, also when the command needs a line of its own", () => {
  const check = { ...REVIEW.check, again: false, why: "you skipped it", result: "unclear", text: "in the sandbox, during the work, exit 0", command: "npm test # passed: ok" };
  const html = page({ question: ask({ ...REVIEW, check }) });
  assert.match(dock(html), /The check was not run again: you skipped it.*Result: in the sandbox, during the work, exit 0.*It ran without network\./s);
  assert.equal(dock(html).includes("passed: ok"), false);
  assert.match(html, /<pre class="chg-output">npm test # passed: ok<\/pre>/);
});

test("a conflict names the files and offers no keep", () => {
  const html = page({ question: ask({ ...REVIEW, conflicts: ["parse.go: it changed"], problem: "the disk is full" }, {}, ["approve"]) });
  assert.match(html, /Your project changed too, so nothing is copied yet/);
  assert.match(html, /These also changed in your project:/);
  assert.match(html, /parse\.go: it changed/);
  assert.match(dock(html), /Nothing was copied: the disk is full/);
  assert.deepEqual(answers(html), ["Keep nothing", "Change something", "Put both together*"]);
});

test("a question with only text shows all of it and can be answered", () => {
  const html = page({ question: ask(null, { title: "Stopped: time is up. Keep it?", detail: "Changed:\n  parse.go <b>", diff: undefined }) });
  assert.match(html, /Stopped: time is up\. Keep it\?/);
  assert.match(html, /Changed:\n {2}parse\.go &lt;b&gt;/);
  assert.deepEqual(answers(html), ["Keep nothing", "Change something", "Keep all*"]);
  const without = page({ question: ask(null) });
  assert.match(without, />parse\.go</, "the diffs show without facts");
  assert.match(without, />new</);
  assert.match(without, />deleted</);
});

test("a question about groups names them and points to the chat for a part of them", () => {
  const html = page({ question: ask(null, { title: "Keep 2 groups?", options: ["dist (4 files)", "lib (new folder)"], diff: undefined }, ["change"]) });
  assert.match(html, /Keep 2 groups\?/);
  assert.match(html, /dist \(4 files\)/);
  assert.match(html, /To keep only some of them, answer in the chat\./);
  assert.deepEqual(answers(html), ["Keep nothing", "Keep all*"]);
});

test("nothing can be pressed twice while an answer is on its way", () => {
  const html = page({ question: ask(), answering: true });
  const bar = dock(html);
  assert.match(bar, /aria-busy="true"/);
  assert.equal((bar.match(/<button/g) ?? []).length, 3);
  assert.equal((bar.match(/disabled=""/g) ?? []).length, 3);
});

test("the text for Change something is the draft of the card in the chat", () => {
  keepReviewDraft("q-draft", { typing: true, text: "use a map" });
  const html = page({ question: ask(REVIEW, { question_id: "q-draft" }) });
  assert.match(html, /<textarea[^>]*maxLength="4000"[^>]*>use a map<\/textarea>/);
  assert.match(html, /placeholder="What should change\? It goes on in the same sealed copy\."/);
  assert.deepEqual(answers(html), ["Back", "Send*"]);
  keepReviewDraft("q-draft", { typing: false, text: "" });
});

test("a question of another kind, or no way to answer, does not pretend", () => {
  assert.equal(page({ question: ask(REVIEW, { kind: "host_command" }) }).includes("chg-dock"), false);
  const html = page({ question: ask(), onAnswer: undefined });
  assert.match(html, /Answer this question in the chat\./);
  assert.deepEqual(answers(html), []);
});

test("earlier changes stay reachable while a question waits, also when they cannot be loaded", () => {
  const html = page({ question: ask(), session: stored(null) });
  assert.match(html, /recorded in this session/);
  assert.match(html, /earlier\.go/);
  assert.match(page({ question: ask(), loading: true }), /Loading changes.*Keep these changes\?/s);
  const failed = page({ question: ask(), error: "load failed" });
  assert.match(failed, /load failed.*Retry.*Keep these changes\?/s);
});

const KEPT: TurnEnd = { kind: "kept", text: "Kept in your project", commit: true, undo: true };

test("after the answer the same place has one line, and older changes stand apart", () => {
  const flow = { flow: "try_first", outcome: "kept", kept: 1 };
  const html = page({ session: stored(flow), end: KEPT, onCommit: nothing });
  assert.match(dock(html), /Kept in your project/);
  assert.deepEqual(answers(html), ["Undo", "Commit"]);
  assert.match(html, /Files, last turn.*last\.go.*Files, earlier turns.*earlier\.go/s);
  assert.match(html, /secret of the diff/, "the changes of the last turn start open");
  assert.match(html, /aria-expanded="false"[^>]*>(?:(?!aria-expanded).)*earlier\.go/s, "older changes start closed");
  assert.deepEqual(answers(page({ session: stored(flow), end: KEPT, onUndo: undefined })), []);
  assert.deepEqual(answers(page({ session: stored(flow), end: KEPT, onCommit: nothing, turnActive: true })), [], "nothing is undone while a turn runs");
  assert.match(dock(page({ session: stored(flow), end: { ...KEPT, kind: "undone", text: "Undone.", undo: false, commit: false }, undoNote: "b.go stays" })), /Undone\..*b\.go stays/s);
  assert.equal(dock(page({ question: ask(), end: KEPT })).includes("Kept in your project"), false, "a question comes first");
});

test("the last turn that changed files comes first, also when a later one changed none", () => {
  const html = page({ session: stored(null, STORED.slice(0, 1)) });
  assert.match(html, /aria-expanded="true"[^>]*>(?:(?!aria-expanded).)*earlier\.go/s);
  assert.equal(html.includes("last turn"), false);
  assert.equal(html.includes("chg-dock"), false);
});

test("a yes in this page shows what was kept, with the facts about the packages", () => {
  const reviewed = { question: ask(), decision: "approve" as const };
  const html = page({ reviewed, end: KEPT, kept: { size: ["4 files", "7 packages"], commit: true, undo: true } });
  for (const want of ["parse.go", "7 packages with 90 files", "go mod vendor", ".env (it can hold secrets)"]) {
    assert.ok(html.includes(want), want);
  }
  assert.equal(html.includes("The check"), false, "the check was about the yes");
});

test("packages come after the files, and a folder that the facts describe is one row", () => {
  const change = (seq: number, path: string, more: object = {}): object => ({ seq, path, existed: false, before_hash: "", after_hash: "a", diff: "@@ -0,0 +1 @@\n+x\n", added: 1, removed: 0, is_new: true, is_deleted: false, ...more });
  const session = { ...SESSION, file_changes: [change(2, "package-lock.json"), change(3, "node_modules", { diff: "", file_count: 246 }), change(4, "slug.js")] } as unknown as SessionDetail;
  const names = (html: string): string[] => ["slug.js", "package-lock.json", "node_modules"].filter((name) => html.includes(name)).sort((a, b) => html.indexOf(a) - html.indexOf(b));
  assert.deepEqual(names(side(page({ session }))), ["slug.js", "package-lock.json", "node_modules"]);
  const review = readReview({ ...REVIEW, installs: [{ command: "npm install", packages: 35, files: 246, programs: 0, folders: [{ path: "node_modules", packages: 35, files: 246, programs: 0 }], lock: [] }] });
  const question = { question_id: "q", kind: "keep_files", title: "Keep?", detail: "", choices: [{ label: "Yes", decision: "approve" }], review } as unknown as Question;
  const kept = side(page({ session, reviewed: { question, decision: "approve" }, kept: { files: ["slug.js"] } } as never));
  assert.equal(kept.split("node_modules").length - 1, 1, kept);
  assert.match(kept, /35 packages/);
});

test("build output has one name at the side, a box, and a closed row with the diff of each file", () => {
  const made = { folder: "dist", files: 3, command: "npm run build", names: ["dist/index.html", "dist/a.js"] };
  const page_ = "diff --git a/dist/index.html b/dist/index.html\nnew file mode 100644\n--- /dev/null\n+++ b/dist/index.html\n@@ -0,0 +1 @@\n+<p>made</p>\n";
  const question = ask({ files: REVIEW.files, extras: [made] }, { diff: DIFF + page_ });
  const html = page({ question });
  assert.match(side(html), /logo\.png dist 3 files/);
  assert.equal(side(html).includes("index.html"), false);
  assert.match(html, /<code>dist<\/code><span>3 files, made by npm run build<\/span>/);
  assert.match(html, /aria-expanded="false"[^>]*><span class="chg-file__path">dist\/index\.html/);
  assert.match(html, /and 1 more/);
  assert.equal(html.includes("made&lt;"), false, "it opens on a click");
  assert.match(html, /type="checkbox"[^>]*\/?><span>Not kept, unless you select it here/);
  // After the answer the files of the session say what was kept.
  const change = (seq: number, path: string): object => ({ seq, path, existed: false, diff: "@@ -0,0 +1 @@\n+x\n" });
  const kept = page({ session: { ...SESSION, file_changes: [change(2, "parse.go"), change(3, "dist/index.html"), change(4, "dist/a.js")] } as unknown as SessionDetail, reviewed: { question, decision: "approve" }, end: KEPT });
  assert.equal(kept.split('class="chg-file" data-file="3-dist/index.html"').length, 2, "one row, as for every file");
  assert.equal(/checkbox|dist 3 files/.test(kept), false, kept);
});

test("after a no the diffs stay under their heading, and nothing claims to be installed", () => {
  const html = page({ reviewed: { question: ask(), decision: "reject" }, end: { kind: "dropped", text: "Nothing was kept. The project is unchanged.", commit: false, undo: false } });
  assert.match(dock(html), /Nothing was kept\. The project is unchanged\./);
  assert.match(html, /last turn, not in your project/);
  assert.match(html, /parse_test\.go/);
  assert.equal(/Undo|node_modules|Left out/.test(html), false);
});

test("live changes show at once, without a word about an earlier turn", () => {
  const live = [{ path: "now.go", isNew: true, isDeleted: false, linesAdded: 3, linesRemoved: 0, diff: "+x", truncated: false, originalBytes: null }];
  const html = page({ session: stored({ flow: "try_first", outcome: "kept", kept: 1 }), liveChanges: live, streaming: true, turnActive: true });
  assert.match(html, /now\.go/);
  assert.match(html, /Files, this turn.*now\.go.*Files, earlier turns.*last\.go/s);
  assert.equal((html.match(/tag--live/g) ?? []).length, 1);
  assert.equal(html.includes("chg-dock"), false);
});

test("an empty session says so", () => {
  const html = page({});
  assert.match(html, /No file changes recorded for this session/);
  assert.equal(html.includes("chg-dock") || html.includes("<button"), false);
  // Not while the changes are made: they wait in the sealed copy.
  const working = page({ streaming: true, turnActive: true });
  assert.match(working, /Konsolai is still working/);
  assert.doesNotMatch(working, /No file changes recorded/);
});

test("a diff has two columns of numbers and the sign once", () => {
  const html = renderToString(React.createElement(DiffBlock, { diff: "--- a/x.go\n+++ b/x.go\n@@ -8,2 +9,2 @@\n same\n-old\n+new\n", path: "x.go" })).replace(/<!--.*?-->/g, "");
  assert.match(html, /<span>8<\/span><span>9<\/span><\/span><span class="df-sign"> <\/span><span class="df-text">same</);
  assert.match(html, /<span>9<\/span><span><\/span><\/span><span class="df-sign">−<\/span><span class="df-text">old</);
  assert.match(html, /<span><\/span><span>10<\/span><\/span><span class="df-sign">\+<\/span><span class="df-text">new</);
  assert.equal(html.includes("--- a/x.go"), false, "the name stands above");
  assert.match(html, /Copy diff for x\.go/);
  assert.equal(html.includes("Note on"), false);
});

test("a long diff shows 400 lines and says how many there are", () => {
  const diff = `@@ -0,0 +1,450 @@\n${Array.from({ length: 450 }, (_, index) => `+row ${index + 1};`).join("\n")}\n`;
  const html = renderToString(React.createElement(DiffBlock, { diff, path: "x.go", truncated: true, bytes: 90000 })).replace(/<!--.*?-->/g, "");
  assert.match(html, /row 400;/);
  assert.equal(html.includes("row 401;"), false);
  assert.match(html, />Show all 450 lines</);
  assert.match(html, /truncated by server/);
  assert.match(html, /90000 bytes total/);
});

test("each line is a button for a note, and only one of a file is a tab stop", () => {
  const html = page({ question: ask() });
  assert.match(html, /aria-label="Note on line 4"/);
  assert.match(html, /aria-label="Note on removed line 5"/);
  // Three files have a diff.
  assert.equal((html.match(/tabindex="0" aria-label="Note on/gi) ?? []).length, 3);
  assert.equal((html.match(/tabindex="-1" aria-label="Note on/gi) ?? []).length, 2);
  assert.equal(page({ question: ask(), onAnswer: undefined }).includes("Note on"), false);
});

test("a note stands under its line, with the name of the line and what sends it", () => {
  const draft = { file: "q1-0-parse.go", index: 3, name: "parse.go, line 4", text: "why <this>?" };
  try {
    noteDrafts.set("s", draft);
    const html = page({ question: ask() });
    const under = /<div class="df__under">(.*?)<\/form><\/div>/s.exec(html)?.[1] ?? "";
    assert.match(under, /<textarea[^>]*aria-label="Note on parse\.go, line 4"[^>]*>why &lt;this&gt;\?<\/textarea>/);
    assert.match(under, /<span class="chg-note__name">parse\.go, line 4<\/span>/);
    assert.match(under, /<button type="button"[^>]*>Discard<\/button><button type="submit"[^>]*>Ask in chat<\/button>/);
    // The server cuts a text at 4000, and the name of the line is a part of it.
    assert.match(under, new RegExp(`maxLength="${4000 - "parse.go, line 4: ".length}"`));
    assert.equal(under.includes("disabled"), false);
    assert.match(page({ question: ask(), answering: true }), /<button type="submit"[^>]*disabled=""[^>]*>Sending…<\/button>/);

    // The question went away or came back under a new name: the text is kept, at the top.
    const moved = page({ question: ask(REVIEW, { question_id: "q2" }) });
    assert.equal(moved.includes("df__under"), false);
    assert.ok(moved.indexOf("why &lt;this&gt;?") > 0 && moved.indexOf("why &lt;this&gt;?") < moved.indexOf('class="chg-cols"'));

    // A question without a text, and a turn that runs: it says why, and nothing can be sent.
    assert.match(page({ question: ask(REVIEW, {}, ["change"]) }), /This question takes no text\. Answer it first\..*<button type="submit"[^>]*disabled=""/s);
    assert.match(page({ session: stored(null), turnActive: true }), /A turn is running\. You can ask when it has ended\..*<button type="submit"[^>]*disabled=""/s);
  } finally {
    noteDrafts.delete("s");
  }
});

test("a note on a stored change can be sent as a message", () => {
  try {
    noteDrafts.set("s", { file: "12-last.go", index: 1, name: "last.go, removed line 1", text: "keep it" });
    const html = page({ session: stored({ flow: "try_first", outcome: "kept", kept: 1 }), end: KEPT });
    assert.match(html, /<div class="df__under"><form class="chg-note">.*?keep it<\/textarea>/s);
    assert.equal(/maxLength/.test(html), false);
    assert.equal(/<button type="submit"[^>]*disabled/.test(html), false);
  } finally {
    noteDrafts.delete("s");
  }
});

test("after a no the line has Bring it back while the server holds the work", () => {
  const line: TurnEnd = { kind: "dropped", text: "Nothing was kept. The project is unchanged.", commit: false, undo: false, bring: true };
  const held = page({ end: line, onBringBack: nothing });
  assert.match(dock(held), /Nothing was kept\. The project is unchanged\./);
  assert.deepEqual(answers(held), ["Bring it back"]);
  assert.deepEqual(answers(page({ end: line, onBringBack: nothing, turnActive: true })), []);
  const { bring: _gone, ...over } = line;
  const failed = page({ end: over, onBringBack: nothing, bringError: "The work is gone." });
  assert.deepEqual(answers(failed), []);
  assert.match(dock(failed), /role="alert">The work is gone\.</);
});

test("the question after a stop has the same words and answers as in the chat", () => {
  const check = { ...REVIEW.check, again: false, why: "you stopped it", result: "unclear", text: "", output: "", notes: [] };
  const question = ask({ ...REVIEW, by_user: true, check });
  const html = page({ question: { ...question, choices: [...question.choices, { label: "Go on", decision: "continue" }] } });
  assert.match(dock(html), /keep-bar--warn.*<h2>You stopped it\. What about the work so far\?<\/h2>.*<code>go test \.\/\.\.\.<\/code> did not run on this work yet/s);
  assert.deepEqual(answers(html), ["Keep nothing", "Change something", "Keep anyway", "Go on*"]);
});

// ---- undo ------------------------------------------------------------------

const COVERS = "undo covers files; not .git, commits or commands run outside the sandbox";

function dialog(state: Partial<UndoState>, answer?: Record<string, unknown>): string {
  const read = answer === undefined ? null : readUndoAnswer({ undone: true, changed: [], restored: [], removed: [], already: [], skipped: [], not_covered: COVERS, ...answer });
  return renderToString(
    React.createElement(UndoDialog, { projectName: "demo", onUndo: () => new Promise(() => undefined), onClose: nothing, onDone: nothing, initial: { ...UNDO_START, ...state, answer: read } } as never),
  ).replace(/<!--.*?-->/g, "");
}

test("the undo dialog asks before anything happens", () => {
  const html = dialog({});
  assert.match(html, /Undo all of it\?/);
  assert.match(html, /what the last turn changed in demo/);
  assert.match(html, />Cancel</);
  assert.match(html, /<button[^>]*button--primary[^>]*>Undo all of it</);
  assert.match(dialog({ busy: true }), /<button[^>]*disabled=""[^>]*>Undoing…</);
  assert.match(dialog({ error: "Nothing was undone: x." }), /role="alert"[^>]*>Nothing was undone: x\.</);
});

test("the undo dialog names what changed since, with nothing checked", () => {
  const changed = { undone: false, changed: [{ path: "a.go", folder: false }, { path: "lib", folder: true }] };
  const html = dialog({ step: "changed" }, changed);
  assert.match(html, /Nothing is undone yet/);
  assert.equal((html.match(/type="checkbox"/g) ?? []).length, 2);
  assert.equal(html.includes('checked=""'), false);
  assert.match(html, /The folder and everything in it is deleted/);
  assert.match(html, />Undo the rest</);
  const picked = dialog({ step: "changed", picked: ["lib"] }, changed);
  assert.equal((picked.match(/checked=""/g) ?? []).length, 1);
  assert.match(picked, />Undo these too</);
});

test("the result lists every path, and says as it was only when nothing was left alone", () => {
  const all = dialog({ step: "done" }, { restored: ["a.go"], removed: [{ path: "node_modules", files: 90 }, { path: "b.go" }], already: ["c.go"] });
  for (const want of ["a.go", "node_modules", "folder with 90 files", "b.go", "c.go", "as it was before", "not .git, commits or commands run outside the sandbox."]) {
    assert.ok(all.includes(want), want);
  }
  const part = dialog({ step: "done" }, { restored: ["a.go"], skipped: [{ path: "big.bin", reason: "too large" }] });
  assert.match(part, /Partly undone/);
  assert.match(part, /big\.bin.*too large/s);
  assert.doesNotMatch(part, /as (it|they) (was|were)/);
  const none = dialog({ step: "done" }, { undone: false, skipped: [{ path: "big.bin", reason: "too large" }] });
  assert.match(none, /Nothing was undone/);
  assert.doesNotMatch(none, /taken back|as it was/);
  assert.match(dialog({ step: "done" }, { undone: false, nothing: true }), /Nothing to undo/);
  assert.match(all, /not \.git/);
  assert.match(part, /not \.git/);
});

test("undoTurn sends only what was given and refuses an unknown answer", async () => {
  const realFetch = globalThis.fetch;
  const calls: { url: string; body: unknown }[] = [];
  let reply: unknown = { undone: false, changed: [{ path: "a.go", folder: false }], restored: [], removed: [], already: [], skipped: [], not_covered: COVERS };
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), body: JSON.parse(String(init?.body)) });
    return new Response(JSON.stringify(reply), { status: 200, headers: { "content-type": "application/json" } });
  }) as typeof fetch;
  try {
    const client = new ApiClient();
    assert.deepEqual((await client.undoTurn("a/b")).changed, [{ path: "a.go", folder: false }]);
    await client.undoTurn("s", { seq: 4, restore_changed: [] });
    assert.deepEqual(calls.map((call) => call.body), [{}, { seq: 4, restore_changed: [] }]);
    assert.match(calls[0]!.url, /\/api\/sessions\/a%2Fb\/undo$/);
    reply = { undone: true };
    await assert.rejects(client.undoTurn("s"), ApiError);
  } finally {
    globalThis.fetch = realFetch;
  }
});

test("bringBack asks for the turn without a body", async () => {
  const realFetch = globalThis.fetch;
  const calls: string[] = [];
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    calls.push(`${init?.method} ${url} ${String(init?.body)}`);
    return new Response(JSON.stringify({ turn_id: "t2", session_id: "a/b" }), { status: 202, headers: { "content-type": "application/json" } });
  }) as typeof fetch;
  try {
    assert.equal((await new ApiClient().bringBack("a/b")).turn_id, "t2");
    assert.deepEqual(calls, ["POST /api/sessions/a%2Fb/bring-back undefined"]);
  } finally {
    globalThis.fetch = realFetch;
  }
});
