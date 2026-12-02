// Tests for the commands/result parsers. The wire is unknown at runtime, so
// every reader is pinned for the documented shape and for malformed input.

import test from "node:test";
import assert from "node:assert/strict";

import {
  beginCommandRun,
  commandRunLabel,
  failCommandRun,
  filterCommands,
  finishCommandRun,
  lookupCommand,
  normalizeCommandClass,
  paletteEntries,
  parseSlashInput,
  readClearSummary,
  readCommandInfo,
  readCommandList,
  progressBucket,
  readCommandResult,
  readResultItem,
  splitArguments,
} from "../src/commands.ts";

test("normalizeCommandClass maps every class spelling", () => {
  assert.equal(normalizeCommandClass("data"), "data");
  assert.equal(normalizeCommandClass("Data"), "data");
  assert.equal(normalizeCommandClass("interactive"), "interactive");
  assert.equal(normalizeCommandClass("terminal-only"), "terminal_only");
  assert.equal(normalizeCommandClass("terminal only"), "terminal_only");
  assert.equal(normalizeCommandClass("terminal_only"), "terminal_only");
  assert.equal(normalizeCommandClass("terminal"), "terminal_only");
  assert.equal(normalizeCommandClass("repl"), "terminal_only");
  assert.equal(normalizeCommandClass("something-new"), "unknown");
  assert.equal(normalizeCommandClass(42), "unknown");
});

test("readCommandInfo accepts the data-only list and the richer list", () => {
  const dataOnly = readCommandInfo({ name: "status", summary: "Show status", args_usage: " <n>", class: "data", runnable: true });
  assert.deepEqual(dataOnly, { name: "status", description: "Show status", usage: "<n>", class: "data", runnable: true });

  const terminal = readCommandInfo({ name: "theme", class: "terminal_only", description: "Pick a palette" });
  assert.equal(terminal?.runnable, false);
  assert.equal(terminal?.class, "terminal_only");

  const interactive = readCommandInfo({ name: "set", class: "interactive", runnable: false });
  assert.equal(interactive?.runnable, false);

  // A bare command object with only a name is still listed as data.
  const bare = readCommandInfo({ name: "help" });
  assert.equal(bare?.class, "data");
  assert.equal(bare?.runnable, true);

  // An unknown class is listed but not runnable.
  const unknown = readCommandInfo({ name: "future", class: "plugin" });
  assert.equal(unknown?.class, "unknown");
  assert.equal(unknown?.runnable, false);
  assert.equal(readCommandInfo({ name: "" }), null);
  assert.equal(readCommandInfo(null), null);
});

test("readCommandList accepts {commands}, a bare array, and garbage", () => {
  const wrapped = readCommandList({ commands: [{ name: "a", class: "data" }, { name: "b", class: "interactive" }] });
  assert.deepEqual(
    wrapped.map((command) => command.name),
    ["a", "b"],
  );
  const bare = readCommandList([{ name: "solo" }]);
  assert.equal(bare.length, 1);
  // Duplicate names are dropped; non-objects ignored.
  const deduped = readCommandList({ commands: [{ name: "a" }, { name: "a" }, null, "b"] });
  assert.equal(deduped.length, 1);
  assert.deepEqual(readCommandList(null), []);
  assert.deepEqual(readCommandList({ commands: "no" }), []);
});

test("filterCommands and lookupCommand work on the slash palette", () => {
  const commands = [
    { name: "status", description: "status", usage: "", class: "data" as const, runnable: true },
    { name: "show", description: "show", usage: "", class: "data" as const, runnable: true },
    { name: "stats", description: "stats", usage: "", class: "data" as const, runnable: true },
  ];
  assert.deepEqual(
    filterCommands(commands, "/sta").map((command) => command.name),
    ["status", "stats"],
  );
  assert.deepEqual(
    filterCommands(commands, "/").map((command) => command.name),
    ["status", "show", "stats"],
  );
  assert.deepEqual(filterCommands(commands, "/stat x"), []);
  assert.deepEqual(filterCommands(commands, "hello"), []);
  assert.deepEqual(filterCommands([], "/"), []);
  assert.equal(lookupCommand(commands, "/STATUS")?.name, "status");
  assert.equal(lookupCommand(commands, "nope"), null);
});

test("paletteEntries lists server commands and disables non-data classes", () => {
  const commands = [
    { name: "history", description: "Recent sessions", usage: "<n>", class: "data" as const, runnable: true },
    { name: "set", description: "Change a setting", usage: "", class: "interactive" as const, runnable: false },
    { name: "theme", description: "Pick a palette", usage: "", class: "terminal_only" as const, runnable: false },
  ];
  const all = paletteEntries(commands, "/", false);
  assert.deepEqual(
    all.map((entry) => [entry.name, entry.terminalOnly]),
    [
      ["/history", false],
      ["/set", true],
      ["/theme", true],
    ],
  );
  assert.equal(all[0]?.usage, "<n>");
  assert.equal(paletteEntries(commands, "/hi", false).length, 1);
  assert.deepEqual(paletteEntries(commands, "/hi", true), []);
  // No commands API: the static list stays display-only.
  const fallback = paletteEntries([], "/help", false);
  assert.equal(fallback.length, 1);
  assert.equal(fallback[0]?.command, null);
  assert.equal(fallback[0]?.terminalOnly, false);
});

test("parseSlashInput and splitArguments keep quoted arguments", () => {
  assert.deepEqual(parseSlashInput("/status"), { name: "status", args: [] });
  assert.deepEqual(parseSlashInput("  /show  2  "), { name: "show", args: ["2"] });
  assert.deepEqual(parseSlashInput('/run "go test ./..." --short'), { name: "run", args: ["go test ./...", "--short"] });
  assert.deepEqual(parseSlashInput("/run a\\ b"), { name: "run", args: ["a b"] });
  assert.deepEqual(parseSlashInput("/run 'single quoted'"), { name: "run", args: ["single quoted"] });
  assert.equal(parseSlashInput("hello"), null);
  assert.equal(parseSlashInput("/"), null);
  assert.equal(parseSlashInput("   "), null);
  assert.deepEqual(splitArguments(""), []);
  assert.deepEqual(splitArguments("a  b\tc"), ["a", "b", "c"]);
});

test("commandRunLabel renders one readable invocation", () => {
  assert.equal(commandRunLabel("status", []), "/status");
  assert.equal(commandRunLabel("/show", ["2"]), "/show 2");
  assert.equal(commandRunLabel("run", ["go test ./..."]), '/run "go test ./..."');
  assert.equal(commandRunLabel("", []), "/command");
});

const ENVELOPE = (type: string, data: unknown) => ({ version: 1, type, data });

test("readResultItem renders every internal/result type", () => {
  assert.deepEqual(readResultItem(ENVELOPE("text", { text: "hello", markdown: true })), {
    type: "text",
    text: "hello",
    markdown: true,
  });
  assert.deepEqual(readResultItem(ENVELOPE("runs", { runs: [{ text: "a", style: "accent" }, { text: "b" }, { text: "" }] })), {
    type: "runs",
    runs: [
      { text: "a", style: "accent" },
      { text: "b", style: "" },
    ],
  });
  assert.deepEqual(readResultItem(ENVELOPE("heading", { text: "Title" })), { type: "heading", text: "Title" });
  assert.deepEqual(
    readResultItem(
      ENVELOPE("table", {
        columns: [{ header: "name", align: "left" }, { header: "n", align: "right", style: "accent" }],
        rows: [[{ text: "a", style: "muted" }, { text: "1" }]],
        no_pad: true,
      }),
    ),
    {
      type: "table",
      columns: [
        { header: "name", align: "left", style: "" },
        { header: "n", align: "right", style: "accent" },
      ],
      rows: [[{ text: "a", style: "muted" }, { text: "1", style: "" }]],
      noPad: true,
    },
  );
  assert.deepEqual(
    readResultItem(ENVELOPE("key_values", { rows: [{ key: "version", value: "dev", style: "muted" }] })),
    { type: "key_values", rows: [{ key: "version", value: "dev", style: "muted" }] },
  );
  assert.deepEqual(readResultItem(ENVELOPE("list", { items: ["one", "two"], ordered: true })), {
    type: "list",
    items: ["one", "two"],
    ordered: true,
  });
  assert.deepEqual(readResultItem(ENVELOPE("diff", { files: [{ path: "a.go", diff: "+x\n-y" }] })), {
    type: "diff",
    files: [{ path: "a.go", diff: "+x\n-y" }],
  });
  assert.deepEqual(
    readResultItem(
      ENVELOPE("status", {
        checks: [{ level: "ok", label: "config", detail: "/tmp/c.yaml" }, { level: "fail", label: "db", fix: "database.url" }],
      }),
    ),
    {
      type: "status",
      checks: [
        { level: "ok", label: "config", detail: "/tmp/c.yaml", fix: "" },
        { level: "fail", label: "db", detail: "", fix: "database.url" },
      ],
    },
  );
  assert.deepEqual(readResultItem(ENVELOPE("notice", { level: "warn", text: "careful" })), {
    type: "notice",
    level: "warn",
    text: "careful",
  });
  assert.deepEqual(readResultItem(ENVELOPE("progress", { label: "indexing", current: 2, total: 5 })), {
    type: "progress",
    label: "indexing",
    current: 2,
    total: 5,
  });
  assert.deepEqual(readResultItem(ENVELOPE("error", { text: "boom" })), { type: "error", text: "boom" });
});

test("readResultItem accepts inline items, rejects malformed ones and keeps unknown types", () => {
  assert.deepEqual(readResultItem({ type: "text", text: "inline" }), { type: "text", text: "inline", markdown: false });
  assert.deepEqual(readResultItem({ type: "novel", data: { any: 1 } }), { type: "unknown", name: "novel" });
  const malformed: unknown[] = [
    null,
    undefined,
    42,
    "text",
    {},
    { type: "" },
    { version: 2, type: "text", data: { text: "x" } },
    { type: "text", data: { text: 42 } },
    { type: "heading", data: { text: "" } },
    { type: "list", data: { items: "no" } },
    { type: "diff", data: { files: [{ diff: "x" }] } },
    { type: "status", data: { checks: [{ detail: "x" }] } },
    { type: "notice", data: { text: "" } },
    { type: "error", data: null },
  ];
  for (const value of malformed) {
    assert.equal(readResultItem(value), null, JSON.stringify(value));
  }
});

test("readCommandResult accepts the wrapper, a bare result and a bare item array", () => {
  const result = {
    version: 1,
    items: [ENVELOPE("text", { text: "hello" }), ENVELOPE("notice", { text: "hi" })],
    exit_code: 2,
  };
  const wrapped = readCommandResult({ command: "history", result });
  assert.equal(wrapped.items.length, 2);
  assert.equal(wrapped.exitCode, 2);

  // H's run response puts exit_code at the top level; it wins over result's.
  const runResponse = readCommandResult({
    command: "history",
    exit_code: 7,
    result: { version: 1, items: [] },
  });
  assert.equal(runResponse.exitCode, 7);

  const bare = readCommandResult(result);
  assert.equal(bare.items.length, 2);

  const array = readCommandResult([ENVELOPE("error", { text: "boom" })]);
  assert.equal(array.items.length, 1);

  assert.deepEqual(readCommandResult(null), { items: [], exitCode: null, sideEffects: [] });
  assert.deepEqual(readCommandResult({ result: "no" }), { items: [], exitCode: null, sideEffects: [] });
});

test("readCommandResult keeps side effects readable", () => {
  const result = readCommandResult({
    result: { version: 1, items: [], side_effects: [{ kind: "cursor_color", detail: "on" }] },
  });
  assert.deepEqual(result.sideEffects, [{ kind: "cursor_color", path: "", detail: "on" }]);
});

test("the command-run state helpers are pure", () => {
  const run = beginCommandRun("r1", "status", []);
  assert.equal(run.state, "running");
  assert.equal(run.result, null);
  const ok = finishCommandRun(run, { items: [], exitCode: 0, sideEffects: [] });
  assert.equal(ok.state, "ok");
  const failed = failCommandRun(run, "boom");
  assert.equal(failed.state, "failed");
  assert.equal(failed.error, "boom");
});

test("readClearSummary reads documented and aliased count fields", () => {
  assert.deepEqual(readClearSummary({ counts: { sessions: 3, facts: 4 } }), { sessions: 3, facts: 4 });
  assert.deepEqual(readClearSummary({ deleted_sessions: 2, deleted_facts: 1 }), { sessions: 2, facts: 1 });
  assert.deepEqual(readClearSummary({ deleted: { sessions: 5 } }), { sessions: 5, facts: null });
  assert.deepEqual(readClearSummary({ deleted: { sessions: 5, user_facts: 2, project_facts: 3 } }), {
    sessions: 5,
    facts: 5,
  });
  assert.deepEqual(readClearSummary(null), { sessions: null, facts: null });
  assert.deepEqual(readClearSummary("no"), { sessions: null, facts: null });
});

test("F12 progressBucket picks a fixed width bucket without inline styles", () => {
  assert.equal(progressBucket(null, 0), "0");
  assert.equal(progressBucket(null, 1), "100");
  assert.equal(progressBucket(undefined as never, 0), "0");
  assert.equal(progressBucket(0, 0), "0");
  assert.equal(progressBucket(1, 1), "0");
  assert.equal(progressBucket(24, 1), "0");
  assert.equal(progressBucket(25, 1), "25");
  assert.equal(progressBucket(49, 1), "25");
  assert.equal(progressBucket(50, 1), "50");
  assert.equal(progressBucket(74, 1), "50");
  assert.equal(progressBucket(75, 1), "75");
  assert.equal(progressBucket(99, 1), "75");
  assert.equal(progressBucket(100, 1), "100");
  assert.equal(progressBucket(250, 1), "100");
});
