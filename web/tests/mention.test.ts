// "@" in the composer completes a file or folder of the session's workspace,
// like the terminal @ menu. The server answers (captured from a running
// `konsolai web`, relative paths only) are read as they come.

import test from "node:test";
import assert from "node:assert/strict";

import { applyMention, mentionAt, mentionFiles, mentionSegments, mentionsURL, readMentions, workspaceFileURL } from "../src/mention.ts";
import { loadJSON } from "./v071/fixtures.ts";

const captured = loadJSON<Record<string, { status: number; body: unknown }>>("mentions.json");

test("mention: the token under the cursor starts at an @ on a word boundary", () => {
  assert.deepEqual(mentionAt("@", 1), { start: 0, query: "" });
  assert.deepEqual(mentionAt("explain @src/d", 14), { start: 8, query: "src/d" });
  assert.deepEqual(mentionAt("look at (@READ", 14), { start: 9, query: "READ" });
  // The cursor in the middle of the token completes what is before it.
  assert.deepEqual(mentionAt("see @src/db.ts now", 8), { start: 4, query: "src" });
  // Not a mention: an e-mail, an escaped @, a finished token, no @ at all.
  assert.equal(mentionAt("mail me@host", 12), null);
  assert.equal(mentionAt("a \\@b", 5), null);
  assert.equal(mentionAt("see @src/db.ts now", 18), null);
  assert.equal(mentionAt("plain text", 10), null);
});

test("mention: choosing a file ends the token, choosing a folder keeps completing", () => {
  const file = applyMention("explain @src/d please", { start: 8, query: "src/d" }, { path: "src/db.ts", dir: false, sensitive: false });
  assert.deepEqual(file, { text: "explain @src/db.ts please", cursor: 19 });
  const atEnd = applyMention("explain @sr", { start: 8, query: "sr" }, { path: "src/db.ts", dir: false, sensitive: false });
  assert.deepEqual(atEnd, { text: "explain @src/db.ts ", cursor: 19 });
  const folder = applyMention("explain @s", { start: 8, query: "s" }, { path: "src/", dir: true, sensitive: false });
  assert.deepEqual(folder, { text: "explain @src/", cursor: 13 });
});

test("mention: the captured answers read as entries; a refusal reads as none", () => {
  const root = readMentions(captured["root"]?.body);
  assert.deepEqual(
    root?.entries.map((entry) => [entry.path, entry.dir]),
    [
      ["src/", true],
      ["AGENTS.md", false],
      ["package.json", false],
    ],
  );
  assert.equal(root?.capped, false);
  assert.deepEqual(readMentions(captured["src"]?.body)?.entries.map((entry) => entry.path), ["src/app.ts", "src/db.ts"]);
  assert.equal(readMentions(captured["climb"]?.body), null);
  assert.equal(readMentions(null), null);
});

test("mention: the request names the workspace and the typed prefix", () => {
  // The folder is a project id, never a path.
  assert.equal(mentionsURL("wc43091e412a365df", "src/d b"), "/api/files/mentions?project=wc43091e412a365df&q=src%2Fd+b");
});

// A picked file is clickable: in the sent message and above the composer.
// The text is the captured user message of a session that used @.
test("mention links: a sent @file splits into text and a file link", () => {
  const detail = loadJSON<{ messages: { role: string; content: string }[] }>("mention-detail.json");
  const sent = detail.messages.find((message) => message.role === "user")?.content ?? "";
  assert.equal(sent, "explain @src/db.ts please");
  assert.deepEqual(mentionSegments(sent), [{ text: "explain " }, { text: "@src/db.ts", path: "src/db.ts" }, { text: " please" }]);
  assert.deepEqual(mentionSegments("read @a.ts, then (@b/c.md)"), [
    { text: "read " },
    { text: "@a.ts", path: "a.ts" },
    { text: ", then (" },
    { text: "@b/c.md", path: "b/c.md" },
    { text: ")" },
  ]);
});

test("mention links: folders, handles, e-mails and escapes stay text", () => {
  for (const text of ["look in @src/", "ping @john", "mail me@host.com", "a \\@src/db.ts", "plain"]) {
    assert.deepEqual(mentionSegments(text), [{ text }], text);
  }
});

test("mention links: the files a draft names, each once, in order", () => {
  assert.deepEqual(mentionFiles("see @src/db.ts and @AGENTS.md, @src/ and @src/db.ts"), ["src/db.ts", "AGENTS.md"]);
  assert.deepEqual(mentionFiles("nothing here"), []);
});

test("mention links: a picked file opens through the project file route", () => {
  const captured = loadJSON<{ read: { request: string; status: number; body: { path: string } } }>("mention-file.json");
  const opened = loadJSON<{ body: { id: string } }>("workspace-open.json");
  // The request the server answered with 200 is the one the page builds.
  assert.equal(`GET ${workspaceFileURL(opened.body.id, "src/db.ts")}`, captured.read.request);
  assert.equal(captured.read.status, 200);
  assert.equal(captured.read.body.path, "src/db.ts");
  // A raw path is not a request the page makes, and the server refused it.
  const raw = loadJSON<{ rawPath: { request: string; status: number } }>("mention-file.json").rawPath;
  assert.equal(raw.status, 400);
  assert.equal(workspaceFileURL(opened.body.id, "src/db.ts").includes("workspace="), false);
});
