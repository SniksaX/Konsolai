// Tests for the server-markdown code-block splitter used by code copy buttons.

import test from "node:test";
import assert from "node:assert/strict";

import { decodeEntities, markdownLanguages, plainText, splitCodeBlocks, stripTags } from "../src/markdown.ts";

const ANSWER_HTML =
  '<p>Found it.</p><pre><code class="language-go">if err != nil {\n\treturn err\n}</code></pre>' +
  '<p>Done.</p><pre><code>plain code</code></pre>';

test("splitCodeBlocks splits html around every fenced code block", () => {
  const parts = splitCodeBlocks(ANSWER_HTML);
  assert.deepEqual(
    parts.map((part) => part.kind),
    ["html", "code", "html", "code"],
  );
  const first = parts[1];
  assert.equal(first?.kind === "code" ? first.language : "", "go");
  assert.match(first?.kind === "code" ? first.html : "", /if err != nil/);
  assert.equal(first?.kind === "code" ? first.text : "", "if err != nil {\n\treturn err\n}");
  const second = parts[3];
  assert.equal(second?.kind === "code" ? second.language : "x", "");
  assert.equal(second?.kind === "code" ? second.text : "", "plain code");
});

test("splitCodeBlocks handles no code, empty and malformed html", () => {
  assert.deepEqual(splitCodeBlocks("<p>only text</p>"), [{ kind: "html", html: "<p>only text</p>" }]);
  for (const value of [null, undefined, "", 42, {}, []]) {
    assert.deepEqual(splitCodeBlocks(value), []);
  }
  // An unclosed block stays one html segment instead of losing content.
  const malformed = "<p>before</p><pre><code>unclosed";
  assert.deepEqual(splitCodeBlocks(malformed), [{ kind: "html", html: malformed }]);
});

test("code text decodes entities and strips tags for the clipboard", () => {
  const parts = splitCodeBlocks('<pre><code class="language-html"><span class="k">&lt;div&gt;</span> &amp; more</code></pre>');
  const code = parts.find((part) => part.kind === "code");
  assert.equal(code?.kind === "code" ? code.text : "", "<div> & more");
  // The inner html stays server-sanitized markup so chroma spans keep working.
  assert.match(code?.kind === "code" ? code.html : "", /<span class="k">/);
});

test("plainText is the readable copy of answer html", () => {
  assert.equal(plainText("<p>a &amp; b</p>\n<p>c</p>"), "a & b\nc");
  assert.equal(plainText("<pre><code>&lt;x&gt;</code></pre>"), "<x>");
  for (const value of [null, undefined, 42, {}]) {
    assert.equal(plainText(value), "");
  }
  assert.equal(stripTags("<b>bold</b> text"), "bold text");
  assert.equal(stripTags("<!-- comment -->x"), "x");
});

test("decodeEntities decodes each entity exactly once", () => {
  assert.equal(decodeEntities("&amp;lt;"), "&lt;");
  assert.equal(decodeEntities("&#65;&#x42;&nbsp;"), "AB\u00a0");
  assert.equal(decodeEntities("&unknown;"), "&unknown;");
  assert.equal(decodeEntities("plain"), "plain");
});

test("markdownLanguages lists the fenced languages", () => {
  assert.deepEqual(markdownLanguages(ANSWER_HTML), ["go"]);
  assert.deepEqual(markdownLanguages("<p>none</p>"), []);
});
