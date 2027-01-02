// The facts of the last question and of a command question: the readers, the
// words, the titles and the buttons. The words are those of internal/ui/questions.go.

import test from "node:test";
import assert from "node:assert/strict";

import {
  accessFacts,
  checkFacts,
  fileRows,
  fileWords,
  groupFiles,
  itemLines,
  packageFacts,
  packageRows,
  partLines,
  partlyFacts,
  readAccess,
  readMatters,
  readPlace,
  readReview,
  reviewFacts,
  reviewHead,
  shortTime,
  waitingText,
} from "../src/review.ts";
import type { Access, Decision, Question, Review, ReviewCheck, ReviewCommand, ReviewFile } from "../src/types.ts";

const EMPTY: Review = { added: 0, removed: 0, packages: 0 };

function file(more: Partial<ReviewFile> = {}): ReviewFile {
  return { path: "a.js", kind: "changed", added: 0, removed: 0, ...more };
}

function check(more: Partial<ReviewCheck> = {}): ReviewCheck {
  return { command: "npm test", again: true, result: "passed", text: "passed in the sandbox", exit: 0, ...more };
}

function command(more: Partial<ReviewCommand> = {}): ReviewCommand {
  return { command: "ls", place: "sealed", exit: 0, ...more };
}

function question(kind: string, more: Partial<Question> = {}, decisions: readonly Decision[] = []): Question {
  return { question_id: "q", kind, title: "", detail: "", choices: decisions.map((decision) => ({ label: decision, decision })), ...more } as Question;
}

test("readReview: every fact of the server gets through", () => {
  const full = {
    stopped: "time", same_again: true, not_whole: "nobody", problem: "disk", not_tested: "Not tested.", added: 3, removed: 1, packages: 2, links: "1 link", size: ["1 file"], conflicts: ["a.js: changed"],
    check: { command: "npm test", folder: "web/", again: false, why: "network", result: "failed", text: "FAILED", exit: 2, millis: 5, output: "no", notes: ["n"] },
    files: [{ path: "a.js", kind: "new", added: 3, removed: 1, files: 4, deleted: 5, test: true, approved: true, runs_later: true, matters: "can run code later, 808 lines", why: "w", scripts: "s", hidden: "h" }],
    extras: [{ folder: "dist", tests: true, files: 9, no_diff: 3, left: 2, network: true, ignored: true, command: "npm run build", names: ["dist/a.js"] }],
    installs: [{ command: "npm i", packages: 2, files: 3, programs: 1, replaced: 4, deleted: 5, folders: [{ path: "node_modules/", packages: 2, files: 3, programs: 1, old: 1, replaced: 4, deleted: 5 }], lock: [{ path: "lock", text: "t", added: 1, removed: 2, approved: true }] }],
    parts: [{ why: "w", what: "1 file", names: ["x"] }], locks: [{ path: "yarn.lock" }], stays: [{ path: "v", why: "w", text: "t", command: "c" }],
    left_out: [{ path: ".cache", text: "tool cache" }], refused: [{ path: ".env", text: "secret" }], refused_parts: [{ why: "w", what: "2 things" }],
    commands: [{ command: "ls", place: "network", exit: 1, note: "n", partly: true }],
  };
  assert.deepEqual(readReview(full), full);
});

test("readReview: a broken part goes away and the rest stays", () => {
  for (const bad of [null, undefined, "x", 3]) {
    assert.equal(readReview(bad), null);
  }
  assert.deepEqual(readReview({}), EMPTY);
  const read = readReview({
    added: -4, removed: "3", packages: 1.9, check: { again: true }, files: [null, { kind: "new" }, { path: "a.js", kind: "odd", added: 1 }], installs: "x", conflicts: ["", 4, "b.js"],
    commands: [{ place: "sealed" }, { command: "odd", place: "moon", exit: 0 }, { command: "lost", place: "sealed" }],
  });
  assert.deepEqual(read, {
    ...EMPTY, packages: 1,
    files: [{ path: "a.js", kind: "changed", added: 1, removed: 0 }],
    conflicts: ["b.js"],
    // An unknown place must not read like a safe one, and a missing code not like a pass.
    commands: [{ command: "odd", place: "host", exit: 0 }, { command: "lost", place: "sealed", exit: 0, no_exit: true }],
  });
  assert.equal(readReview({ check: { command: "npm test", result: "great" } })?.check?.result, "unclear");
  assert.equal(readReview({ check: { command: "npm test", result: "passed", again: "yes" } })?.check?.again, false);
});

test("readAccess: every fact, and null without a command", () => {
  const full = {
    command: "npm i", folder: "web/", network: true, host: true, no_sandbox: true, install_scripts: true, why: "w", notes: ["n"],
    lent: [{ path: "a.js", kind: "changed", added: 1, removed: 0, scripts: "s" }], unseen: ["b"], downloads: ["c"],
  };
  assert.deepEqual(readAccess(full), full);
  assert.deepEqual(readAccess({ command: "ls", network: 1, host: "true", notes: null }), { command: "ls" });
  for (const bad of [null, {}, { command: "" }, { command: 3, network: true }]) {
    assert.equal(readAccess(bad), null);
  }
  assert.deepEqual(["sealed", "network", "host", "moon", 3, undefined].map(readPlace), ["sealed", "network", "host", null, null, null]);
});

test("the words of a file", () => {
  const cases: readonly (readonly [Partial<ReviewFile>, string])[] = [
    [{}, "changed"],
    [{ kind: "new", test: true }, "new, test file"],
    [{ kind: "link" }, "link"],
    [{ hidden: "it is long" }, "changed, not shown: it is long"],
    [{ hidden: "you saw it", approved: true }, "changed, you saw it"],
    [{ approved: true, why: "make runs it" }, "changed, make runs it, you approved it"],
    [{ why: "make runs it", runs_later: true }, "changed, make runs it, it needs a yes of its own"],
    [{ runs_later: true }, "changed, runs or steers something later"],
    [{ runs_later: true, matters: "can run code later, 808 lines" }, "changed"],
    [{ runs_later: true, matters: "808 lines" }, "changed, runs or steers something later"],
    [{ kind: "new", files: 9, approved: true, runs_later: true }, "new folder, not shown, you approved it"],
    [{ kind: "packages", files: 9, deleted: 2, hidden: "h" }, "packages, not shown: h, 2 deleted"],
  ];
  for (const [facts, want] of cases) {
    assert.equal(fileWords(file(facts)), want);
  }
});

test("the check: passed, failed, unclear and not run again", () => {
  assert.deepEqual(checkFacts(check({ millis: 700, notes: ["n"] })), {
    tone: "ok", name: "npm test", head: "passed", command: "", side: "", lines: [], output: "", notes: ["n"], run: "It ran again on exactly these files, 0.7 s.",
  });
  const proven = check({ text: "passed in the sandbox, 0.7 s; it failed earlier in this turn", failed_before: true });
  assert.deepEqual([checkFacts(proven).head, checkFacts(proven).side], ["passed", "failed earlier in this turn"]);
  const read = (more: object): unknown => readReview({ check: { ...proven, ...more } })?.check?.failed_before;
  assert.deepEqual([read({}), read({ failed_before: false }), read({ failed_before: "yes" }), read({ result: "failed" })], [true, undefined, undefined, undefined]);
  const failed = checkFacts(check({ result: "failed", text: "FAILED in the sandbox, exit 1", exit: 1, folder: "web/", output: "\u001b[1;31mno\u001b[0m\n<b>\n\n" }));
  assert.deepEqual([failed.tone, failed.head, failed.side, failed.output], ["bad", "in web/ failed", "exit 1", "no\n<b>"]);
  const unclear = checkFacts(check({ result: "unclear", text: "exit 0; in the sandbox, no tests ran" }));
  assert.deepEqual([unclear.tone, unclear.head], ["warn", "ran on exactly these files: exit 0"]);
  const old = checkFacts(check({ again: false, result: "failed", why: "it ran once with network", text: "ran once with network, exit 1", exit: 1, millis: 900 }));
  assert.deepEqual([old.tone, old.head, old.lines, old.side, old.run], ["bad", "was not run again: it ran once with network", ["Result: ran once with network, exit 1"], "", ""]);
  assert.equal(checkFacts(check({ again: false, why: "you skipped it" })).tone, "warn", "only a check that ran again is green");
});

test("the check: a command that can look like a result gets a line of its own, whole", () => {
  for (const text of ["npm test # passed", "echo 'ok'", 'echo "ok"', "x: passed", "a\nb", "y".repeat(121)]) {
    const facts = checkFacts(check({ command: text }));
    assert.deepEqual([facts.name, facts.head, facts.command], ["", "The check passed", text]);
  }
  assert.equal(checkFacts(check({ command: "y".repeat(120) })).command, "");
});

test("a look: a broken part goes away, and one that says nothing is no look", () => {
  const look = (value: unknown) => readReview({ look: value })?.look;
  assert.deepEqual(look({ page: "/a", views: [{ name: "phone", width: 390, hash: "a1", picture_width: 780, picture_height: 9 }, { width: 3 }, "x"], found: [1, "b"], millis: "x" }), {
    page: "/a", views: [{ name: "phone", width: 390, hash: "a1", picture_width: 780, picture_height: 9 }], found: ["b"],
  });
  assert.deepEqual(look({ views: [{ name: "phone", width: 390, hash: "../../x" }] }), { views: [{ name: "phone", width: 390 }] });
  assert.deepEqual([look(undefined), look("x"), look({}), look({ views: [] })], [undefined, undefined, undefined, undefined]);
});

test("a time", () => {
  assert.deepEqual([0, 700, 59_949, 59_950, 65_000, -5].map(shortTime), ["0.0 s", "0.7 s", "59.9 s", "1 min 0 s", "1 min 5 s", "0.0 s"]);
});

const LOCK = "62 packages listed, all at registry.npmjs.org, 1 with an install script";

test("packages: one row for a folder, with how many of them run code", () => {
  const install = { command: "npm i", packages: 3, files: 9, programs: 1 };
  const folder = { path: "node_modules/", packages: 35, files: 9, programs: 1 };
  const names = (review: Partial<Review>): unknown => packageRows({ ...EMPTY, ...review }).map((row) => [row.name, row.text]);
  assert.deepEqual(names({ installs: [{ ...install, folders: [folder, { ...folder, path: "web/node_modules/", packages: 1 }], lock: [{ path: "package-lock.json", text: LOCK }, { path: "web/package-lock.json", text: LOCK.replace("1 with", "3 with") }] }] }), [
    ["node_modules/", "35 packages, 1 runs code when it is installed"],
    ["web/node_modules/", "1 package, 3 run code when they are installed"],
  ]);
  // A lock file without a folder beside it, and an install that left nothing with a name.
  assert.deepEqual(names({ installs: [{ ...install, lock: [{ path: "package-lock.json", text: LOCK }] }, install] }), [
    ["package-lock.json", "lock file, 1 package runs code when it is installed"],
    ["installed", "3 packages"],
  ]);
  assert.deepEqual(names({ locks: [{ path: "yarn.lock" }], parts: [{ why: "w", what: "1 file", names: ["x"] }, { why: "v", what: "2 things" }] }), [
    ["yarn.lock", "lock file, left by a command with network"],
    ["other parts of packages", "1 file, 2 things, you approved them"],
  ]);
});

test("packages: the Changes page has the numbers, the command and what the lock file lists", () => {
  const install = { command: "npm i", packages: 3, files: 9, programs: 2, replaced: 1 };
  const [one] = packageFacts([{ ...install, folders: [{ path: "node_modules/", packages: 35, files: 601, programs: 5, old: 2, replaced: 1, deleted: 3 }], lock: [{ path: "package-lock.json", text: LOCK, approved: true, added: 4 }] }]);
  assert.deepEqual(one, {
    name: "node_modules/", size: "35 packages", command: "npm i",
    lines: ["35 packages with 601 files and 5 programs.", "2 packages were there before: 1 file replaced, 3 deleted."],
    runs: "1 package runs code when it is installed.",
    locks: [{ name: "package-lock.json", text: "62 packages listed, all at registry.npmjs.org, you approved it", added: 4, removed: 0 }],
  });
  assert.deepEqual(packageFacts([install]).map((item) => [item.name, item.lines, item.runs]), [["installed", ["3 packages with 9 files and 2 programs.", "1 file replaced."], ""]]);
});

test("many files: one row for each top folder, and what runs code stays alone", () => {
  const files = [
    ...Array.from({ length: 14 }, (_, index) => file({ path: `client/src/${index < 7 ? "ui/" : ""}f${index}.ts`, kind: "new", added: 58 })),
    file({ path: "server/a.js", added: 2, removed: 1 }), file({ path: "server/lib/b.js", kind: "deleted", removed: 4 }),
    file({ path: "client/vite.config.ts", kind: "new", added: 3, runs_later: true }), file({ path: "README.md", added: 1 }), file({ path: "docs/one.md" }),
  ];
  const shown = groupFiles(fileRows({ review: { ...EMPTY, files } }));
  assert.deepEqual(shown.map((row) => [row.name, row.text, row.added, row.removed]), [
    ["client/src", "14 new files", 812, 0],
    ["server", "2 files, 1 changed, 1 deleted", 2, 5],
    ["client/vite.config.ts", "new, runs or steers something later", 3, 0],
    ["README.md", "changed", 1, 0],
    ["docs/one.md", "changed", 0, 0],
  ]);
  const inside = shown.flatMap((row) => ("rows" in row ? row.rows : [row]));
  assert.deepEqual(inside.map((row) => row.name).sort(), files.map((item) => item.path).sort(), "no file gets lost");
  const twelve = fileRows({ review: { ...EMPTY, files: files.slice(0, 12) } });
  assert.equal(groupFiles(twelve).length, 12);
  // A file that waits for a yes of its own or whose diff is missing stays alone too.
  for (const more of [{ why: "make runs it" }, { matters: "808 lines" }, { hidden: "it is long" }, { files: 3 }]) {
    assert.ok(groupFiles(fileRows({ review: { ...EMPTY, files: [...files.slice(0, 13), file({ path: "client/src/x", ...more })] } })).some((row) => row.name === "client/src/x"));
  }
});

test("what matters: the reason of a file, in the order of the server", () => {
  const files = [file({ path: "Makefile", runs_later: true, matters: "can run code later" }), file({ path: "a.css", matters: "808 lines" }), file()];
  for (const from of [{ review: { ...EMPTY, files } }, { matters: files }]) {
    assert.deepEqual(fileRows(from).map((row) => [row.name, row.matters, row.text]), [["Makefile", "can run code later", "changed"], ["a.css", "808 lines", "changed"], ["a.js", "", "changed"]]);
  }
  assert.deepEqual(readMatters([{ path: "Makefile", kind: "new", added: 3, matters: "can run code later" }, { kind: "new" }, 4]), [{ path: "Makefile", kind: "new", added: 3, removed: 0, matters: "can run code later" }]);
  assert.deepEqual(readMatters("x"), []);
});

test("a diff that no fact names gets a row", () => {
  const rows = fileRows({ review: { ...EMPTY, files: [file()] }, diff: "diff --git a/a.js b/a.js\n--- a/a.js\n+++ b/a.js\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/odd b/odd\nnew file mode 100755\n--- /dev/null\n+++ b/odd\n@@ -0,0 +1 @@\n+x\n" });
  assert.deepEqual(rows.map((row) => [row.name, row.text, row.added]), [["a.js", "changed", 0], ["odd", "new", 1]]);
});

test("build output is one line for its folder, and its files are no rows", () => {
  const extras = [{ folder: "client/dist", files: 3, command: "npm run build", names: ["client/dist/index.html", "client/dist/assets/a.js"] }, { folder: "out", files: 1, command: "", names: ["out/x"], ignored: true, no_diff: 1 }, { folder: ".next", files: 11791, no_diff: 23, left: 2, network: true, command: "npm run build", names: [] }];
  const facts = reviewFacts({ ...EMPTY, extras }, true).extras;
  assert.deepEqual(facts.map((item) => [item.number, item.name, item.text, item.paths.length, item.more]), [
    [1, "client/dist", "3 files, made by npm run build", 2, 1],
    [2, "out", "1 file, git ignores it, no diff can show it", 1, 0],
    [3, ".next", "11791 files, made by npm run build with network, no diff can show 23 of them, 2 more cannot be copied", 0, 11791],
  ]);
  const diff = "diff --git a/out/x b/out/x\nnew file mode 100644\n--- /dev/null\n+++ b/out/x\n@@ -0,0 +1 @@\n+x\n";
  assert.deepEqual(fileRows({ review: { ...EMPTY, files: [file()], extras }, diff }).map((row) => row.name), ["a.js"]);
});

test("long lists of names end with a number", () => {
  const names = Array.from({ length: 32 }, (_, index) => `n${index}`);
  assert.deepEqual(partLines([{ why: "w", what: "1 file", names: ["x"] }, { why: "w", what: "2 things" }]), ["x, 1 file (w)", "2 things (w)"]);
  assert.match(partLines([{ why: "w", what: "32 files", names }])[0] ?? "", /^32 files \(w\): n0, .*n29, and 2 more$/);
  const items = itemLines(names.map((path) => ({ path, text: "t" })));
  assert.deepEqual([items.length, items[29], items[30]], [31, "n29 (t)", "and 2 more"]);
});

test("commands: only those that ran without these changes, and only while no check passed", () => {
  const commands = [command({ command: "bad", exit: 3 }), command({ command: "part", place: "host", partly: true, note: " no\n tests " }), command({ command: "lost", place: "network", partly: true, no_exit: true })];
  assert.deepEqual(partlyFacts({ ...EMPTY, commands }), {
    list: [{ command: "part", exit: "exit 0", place: "outside the sandbox", note: "no tests" }, { command: "lost", exit: "exit ?", place: "network", note: "" }],
    more: 0,
  });
  assert.equal(partlyFacts({ ...EMPTY, commands, check: check() }), null);
  assert.notEqual(partlyFacts({ ...EMPTY, commands, check: check({ again: false }) }), null);
  assert.equal(partlyFacts({ ...EMPTY, commands: commands.slice(0, 1) }), null);
  const many = partlyFacts({ ...EMPTY, commands: Array.from({ length: 13 }, () => command({ partly: true })) });
  assert.deepEqual([many?.list.length, many?.more], [12, 1]);
});

test("the facts of the last question", () => {
  const facts = reviewFacts({ ...EMPTY, not_tested: " Not tested. ", left_out: [{ path: "a/.x/", text: "tool cache" }, { path: "a/.y", text: "tool cache" }, { path: ".z", text: "tool cache" }, { path: "l", text: "gone" }] }, true);
  assert.equal(facts.notTested, "Not tested.");
  assert.equal(facts.caches, "2 tool caches in a (.x, .y), 1 tool cache (.z)");
  assert.equal(facts.leftOut, "Left out: 3 tool caches and 1 link");
  assert.deepEqual(facts.more, [{ title: "Links to other packages in node_modules that are left out:", tone: null, lines: ["l (gone)"] }]);
  assert.equal(reviewFacts({ ...EMPTY, left_out: [{ path: "node_modules/.vite", text: "tool cache" }, { path: "node_modules/.vitest-cache", text: "tool cache" }] }, true).leftOut, "Left out: .vite and .vitest-cache");
  assert.equal(reviewFacts(EMPTY, true).notTested, "Not tested.", "a missing check stays said");
  assert.equal(reviewFacts(EMPTY, false).notTested, "");
  assert.equal(reviewFacts({ ...EMPTY, check: check(), not_tested: "Not tested." }, true).notTested, "", "a check was run");
  // The title already says why it stopped, unless nothing can be kept.
  const stopped = { ...EMPTY, stopped: "time is up" };
  assert.deepEqual(reviewFacts(stopped, true).alerts, []);
  assert.deepEqual(reviewFacts(stopped, false).alerts, ["Stopped: time is up."]);
  assert.deepEqual(reviewFacts({ ...stopped, conflicts: ["a.js"], problem: "a.js changed" }, true).alerts, ["Nothing was copied: a.js changed", "Stopped: time is up."]);
  assert.equal(reviewFacts(stopped, true).notWhole, "");
  assert.equal(reviewFacts({ ...stopped, not_whole: "nobody checked the whole" }, true).notWhole, "nobody checked the whole");
  const stay = { path: "v", why: "w", command: "npm ci" };
  assert.deepEqual(reviewFacts({ ...EMPTY, stays: [{ ...stay, text: "one" }, { ...stay, text: "two" }, { ...stay, text: "three", command: "go mod vendor" }] }, true).stays, {
    texts: ["one", "two", "three"], command: "npm ci && go mod vendor",
  });
});

test("the title and the buttons: keeping is the main answer only when nothing speaks against it", () => {
  const ALL: readonly Decision[] = ["approve", "change", "continue", "reject"];
  const NO_GO: readonly Decision[] = ["approve", "change", "reject"];
  const NO_KEEP: readonly Decision[] = ["change", "reject"];
  const failed = check({ result: "failed" });
  const cases: readonly (readonly [Partial<Review> | null, readonly Decision[], string, string, string])[] = [
    [{ check: check() }, NO_GO, "ask", "Keep these changes?", "Keep nothing, Change something, Keep all*"],
    [{ check: check({ result: "unclear" }) }, NO_GO, "warn", "Keep these changes?", "Keep nothing, Change something, Keep all*"],
    [{}, NO_GO, "warn", "Keep these changes?", "Keep nothing, Change something, Keep all*"],
    [{ check: failed }, NO_GO, "bad", "The check failed. Keep the changes so far?", "Keep nothing, Keep anyway, Change something*"],
    [{ check: failed }, ALL, "bad", "The check failed. Keep the changes so far?", "Keep nothing, Change something, Keep anyway, Go on*"],
    [{ check: check(), stopped: "time is up" }, ALL, "bad", "Stopped: time is up. Keep the changes so far?", "Keep nothing, Change something, Keep anyway, Go on*"],
    [{ check: failed, stopped: "time is up" }, NO_GO, "bad", "Stopped: time is up. Keep the changes so far?", "Keep nothing, Keep anyway, Change something*"],
    [{ check: check(), stopped: "a circle", same_again: true }, ALL, "bad", "Stopped: a circle. Keep the changes so far?", "Keep nothing, Keep anyway, Go on, Change something*"],
    [{ conflicts: ["a.js"] }, NO_KEEP, "bad", "Your project changed too, so nothing is copied yet. Put both together?", "Keep nothing, Change something, Put both together*"],
    [{}, NO_KEEP, "warn", "No file is left to keep. Change something, or drop the changes?", "Keep nothing, Change something*"],
    [null, NO_GO, "ask", "The title of the server", "Keep nothing, Change something, Keep all*"],
    // An older server that offers no no: dropping always works.
    [null, ["approve"], "ask", "The title of the server", "Keep nothing, Keep all*"],
  ];
  for (const [facts, decisions, tone, title, buttons] of cases) {
    const head = reviewHead(question("keep_files", { title: "The title of the server", ...(facts !== null ? { review: { ...EMPTY, ...facts } } : {}) }, decisions));
    assert.deepEqual([head.tone, head.title, head.buttons.map((button) => `${button.label}${button.main ? "*" : ""}`).join(", ")], [tone, title, buttons]);
  }
  assert.equal(reviewHead(question("keep_files")).title, "Keep these changes?");
});

test("a part that is ready is asked about early, and no answer throws work away", () => {
  const head = reviewHead(question("keep_files", { review: { ...EMPTY, check: check(), part: "The page is ready, the others go on." } }, ["approve", "change", "continue"]));
  assert.equal(head.title, "The page is ready, the others go on. Keep it now?");
  assert.deepEqual(head.buttons.map((button) => `${button.label}${button.main ? "*" : ""}`), ["Change something", "Decide later", "Keep all*"]);
});

test("after a stop by the user: the title asks about the work, and the check did not run on it", () => {
  const ALL: readonly Decision[] = ["approve", "change", "continue", "reject"];
  const head = (facts: Partial<Review>, decisions = ALL) => {
    const { title, tone, buttons } = reviewHead(question("keep_files", { review: { ...EMPTY, by_user: true, ...facts } }, decisions));
    return [tone, title, buttons.map((button) => `${button.label}${button.main ? "*" : ""}`).join(", ")];
  };
  const STOPPED = ["warn", "You stopped it. What about the work so far?", "Keep nothing, Change something, Keep anyway, Go on*"];
  assert.deepEqual(head({ check: check({ again: false }) }), STOPPED);
  assert.deepEqual(head({ check: check() }), STOPPED, "also when the check had passed");
  assert.deepEqual(head({ check: check({ again: false, result: "failed" }), stopped: "you stopped it" }), STOPPED);
  // What stops a yes counts more than the stop, which then stands on the card.
  const conflict = { conflicts: ["a.js"] };
  assert.deepEqual(head(conflict, ["change", "continue", "reject"]).slice(0, 2), ["bad", "Your project changed too, so nothing is copied yet. Go on?"]);
  const said = { ...EMPTY, problem: "a.js (it changed in the project meanwhile)" };
  assert.deepEqual(reviewFacts({ ...said, ...conflict }, false).lists, [], "the same file is named once");
  assert.equal(reviewFacts({ ...said, conflicts: ["a.js", "b.js"] }, false).lists.length, 1);
  assert.deepEqual(reviewFacts({ ...EMPTY, ...conflict, by_user: true }, false).alerts, ["You stopped it."]);
  assert.deepEqual(reviewFacts({ ...EMPTY, by_user: true }, true).alerts, []);

  const facts = (more: Partial<ReviewCheck>) => reviewFacts({ ...EMPTY, by_user: true, check: check(more) }, true).check;
  const waits = facts({ again: false, why: "you stopped it", result: "failed", text: "", folder: "web/" });
  assert.deepEqual([waits?.tone, waits?.name, waits?.head, waits?.lines], ["warn", "npm test", "in web/ did not run on this work yet", []]);
  assert.deepEqual(facts({ again: false, text: "in the sandbox, exit 1" })?.lines, ["Its last result, on earlier work: in the sandbox, exit 1"]);
  assert.deepEqual([facts({})?.tone, facts({})?.head], ["ok", "passed"], "one that ran on exactly these files keeps its result");

  assert.equal(readReview({ by_user: true })?.by_user, true);
  assert.equal(readReview({ by_user: "yes" })?.by_user, undefined);
});

test("a command question: what it gets, and which notes warn", () => {
  const of = (access: Partial<Access>) => accessFacts({ command: "x", ...access });
  const network = of({ network: true, install_scripts: true, notes: ["It cannot read .env.", "The last question of this turn covers what it installs, in one line.", "It runs a.sh, which was changed in this turn."] });
  assert.deepEqual([network.title, network.tone], ["Allow the network for one command?", "warn"]);
  assert.deepEqual(network.facts, ["It can reach the whole network and this machine, and it can send project files out.", "The packages may run code while they install."]);
  assert.deepEqual(network.warnings, ["It runs a.sh, which was changed in this turn."]);
  assert.deepEqual(network.notes, ["It cannot read .env."]);
  const host = of({ host: true, network: true, why: "it needs docker" });
  assert.deepEqual([host.title, host.tone, host.facts], ["Run this command outside the sandbox?", "bad", ["It needs docker.", "It has your full access to files and network."]]);
  const none = of({ no_sandbox: true, network: true, host: true, why: "bwrap is missing" });
  assert.deepEqual([none.title, none.tone, none.facts], ["Run this command without a sandbox?", "bad", ["No sandbox on this machine: bwrap is missing.", "It has your full access to files and network."]]);
  const files = of({ network: true, lent: [file({ scripts: "npm runs it" }), file({ path: "b.js" })], unseen: ["c.js"], downloads: ["d.js"] });
  assert.deepEqual(files.lists.map((list) => list.lines), [["a.js: npm runs it"], ["c.js"], ["d.js"]]);
  assert.equal(of({ network: true, folder: "web/" }).facts[0], "It runs in web/.");
});

test("what a session waits for, in a few words", () => {
  const cases: readonly (readonly [string, Partial<Question>, string])[] = [
    ["keep_files", { review: { ...EMPTY, files: [file()] } }, "Waits for your yes"],
    ["host_command", { access: { command: "x", network: true } }, "Asks for the network"],
    ["host_command", { access: { command: "x", network: true, no_sandbox: true } }, "Asks for your machine"],
    ["host_command", {}, "Waits for your yes"],
    ["plan_approval", {}, "Asks about the plan"],
    ["clarify", {}, "Asks what you mean"],
    ["run_confirm", { title: "Run it?" }, "Asks to run a command"],
    ["remote_confirm", {}, "Asks about a remote model"],
    ["remote_confirm", { choices: [{ label: "Start it and retry", decision: "yes" }] }, "Asks about a service"],
    ["remote_confirm", { title: "Search the web with Exa?" }, "Asks to search the web"],
    ["remote_confirm", { title: "Market researcher asks: Search the web with Exa?" }, "Asks to search the web"],
    ["a_new_kind", { title: "Something?" }, "Waits for your answer"],
  ];
  for (const [kind, more, want] of cases) {
    assert.equal(waitingText(question(kind, more)), want);
  }
});

test("a selected extra changes what the main button keeps, and it never counts by itself", () => {
  const extras = [{ folder: ".next", files: 2, command: "npm run build", names: [] }];
  const ask = (decisions: readonly Decision[], facts: object = {}, selected = ""): readonly unknown[] =>
    reviewHead(question("keep_files", { review: { ...EMPTY, extras, ...facts } }, decisions), selected).buttons.map((button) => [button.label, button.decision, button.text ?? "", button.main]);
  const all: readonly Decision[] = ["approve", "change", "keep_some", "reject"];
  assert.deepEqual(ask(all), [["Keep nothing", "reject", "", false], ["Change something", "change", "", false], ["Keep all", "approve", "", true]]);
  assert.deepEqual(ask(all, {}, "1").at(-1), ["Keep all, also what is selected", "keep_some", "1", true]);
  assert.deepEqual(ask([...all, "continue"], { stopped: "time" }, "1").at(-1), ["Go on", "continue", "", true]);
  // Only build output is there.
  const only: readonly Decision[] = ["change", "keep_some", "reject"];
  assert.deepEqual(ask(only).map((button) => (button as unknown[])[1]), ["reject", "change"]);
  assert.deepEqual(ask(only, {}, "1").at(-1), ["Keep what is selected", "keep_some", "1", true]);
  assert.match(reviewHead(question("keep_files", { review: { ...EMPTY, extras } }, only)).title, /^Only build output/);
});
