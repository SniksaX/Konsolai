// Tests for the server-markdown code-block splitter used by code copy buttons.

import test from "node:test";
import assert from "node:assert/strict";

import {
  FILE_RESOLVE_LIMIT,
  decodeEntities,
  fileResolveInputs,
  markdownLanguages,
  plainText,
  splitCodeBlocks,
  stripTags,
} from "../src/markdown.ts";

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

// ---------------------------------------------------------------------------
// WEB-32 A2: markdown hardening, table scrolling and client-side file links.
// ---------------------------------------------------------------------------

import { hardenMarkdownHtml, linkifyFileRefsInHtml } from "../src/markdown.ts";

const ROOT = "/tmp/work";

test("WEB-32 A2 hardening demotes h1/h2 to h3 and keeps h3/h4", () => {
  const html = hardenMarkdownHtml("<h1>One</h1><h2>Two</h2><h3>Three</h3><h4>Four</h4>");
  assert.match(html, /<h3>One<\/h3>/);
  assert.match(html, /<h3>Two<\/h3>/);
  assert.match(html, /<h3>Three<\/h3>/);
  assert.match(html, /<h4>Four<\/h4>/);
  assert.doesNotMatch(html, /<h1|>One<\/h1>/);
});

test("WEB-32 A2 only http(s) links are clickable and they leave the page safely", () => {
  const html = hardenMarkdownHtml(
    '<a href="https://example.com/doc">doc</a> <a href="http://example.com">http</a> <a href="mailto:a@example.com">mail</a>',
  );
  assert.match(html, /href="https:\/\/example\.com\/doc" target="_blank" rel="noopener noreferrer"/);
  assert.match(html, /href="http:\/\/example\.com" target="_blank" rel="noopener noreferrer"/);
  // Non-http schemes are shown as plain text, never navigable.
  assert.doesNotMatch(html, /href="mailto:/);
  assert.match(html, /mail/);
});

test("WEB-32 A2 javascript: and data: links become plain text", () => {
  const hostile = hardenMarkdownHtml(
    '<a href="javascript:alert(1)">click</a><a href="JaVaScRiPt:alert(2)">mixed</a><a href="data:text/html,<script>x</script>">data</a>',
  );
  assert.doesNotMatch(hostile, /javascript:/i);
  assert.doesNotMatch(hostile, /href="data:/);
  assert.match(hostile, /click/);
  assert.match(hostile, /mixed/);
  assert.match(hostile, /data/);
});

test("WEB-32 A2 raw HTML is neutralized: no scripts, frames or event handlers", () => {
  const html = hardenMarkdownHtml(
    '<script>alert(1)</script><iframe src="https://x"</iframe><object data="x"></object><p onclick="steal()">ok</p><img src="x" onerror="steal()">',
  );
  assert.doesNotMatch(html, /<script|<\/script/);
  assert.doesNotMatch(html, /<iframe|<object/);
  assert.doesNotMatch(html, /onclick=|onerror=/i);
  assert.match(html, /ok/);
});

test("WEB-32 A2 tables scroll horizontally but nothing else does", () => {
  const html = hardenMarkdownHtml("<p>before</p><table><tbody><tr><td>cell</td></tr></tbody></table><p>after</p>");
  assert.match(html, /<div class="table-scroll"[^>]*><table>/);
  assert.match(html, /<\/table><\/div>/);
  assert.equal((html.match(/table-scroll/g) ?? []).length, 1);
});

test("WEB-32 A2 inline paths become file links with line ranges", () => {
  const html = linkifyFileRefsInHtml("<p>See <code>src/x.ts:42-60</code> and <code>./src/y.ts</code>.</p>", ROOT);
  assert.match(html, /class="file-link"/);
  assert.match(html, /data-file-path="src\/x\.ts"/);
  assert.match(html, /data-line-start="42"/);
  assert.match(html, /data-line-end="60"/);
  assert.match(html, /data-file-path="src\/y\.ts"/);
  // The readable text is unchanged.
  assert.match(html, />src\/x\.ts:42-60</);
});

test("WEB-32 A2 plain paths outside code fences and markdown links are linked", () => {
  const html = linkifyFileRefsInHtml('<p>Then src/main.ts:12 and <a href="./src/other.ts">./src/other.ts</a>.</p>', ROOT);
  assert.match(html, /data-file-path="src\/main\.ts"/);
  assert.match(html, /data-line-start="12"/);
  assert.match(html, /data-file-path="src\/other\.ts"/);
  assert.match(html, />src\/main\.ts:12</);
});

test("WEB-32 A2 absolute workspace paths display relative; outside paths stay text", () => {
  const html = linkifyFileRefsInHtml(`<p>${ROOT}/src/deep.ts and /etc/passwd and /tmp/other/x.ts</p>`, ROOT);
  assert.match(html, /data-file-path="src\/deep\.ts"/);
  assert.match(html, />src\/deep\.ts</);
  assert.doesNotMatch(html, /data-file-path="\/etc\/passwd"/);
  assert.doesNotMatch(html, /data-file-path="\/tmp\/other\/x\.ts"/);
});

test("WEB-32 A2 file links never introduce a non-http anchor", () => {
  const html = linkifyFileRefsInHtml('<p><a href="javascript:alert(1)">src/x.ts</a></p>', ROOT);
  assert.doesNotMatch(html, /javascript:/i);
});

test("fileResolveInputs caps one batch at the server limit and keeps the answer refs first", () => {
  const searchOutput = Array.from({ length: 250 }, (_, index) => `internal/pkg/file${index}.go:${index + 1}: match`).join("\n");
  const messages = [
    { role: "user", content: "where is it?" },
    { role: "tool", content: searchOutput },
    { role: "assistant", content: "See internal/web/files.go:202 and README.md." },
  ];
  const inputs = fileResolveInputs(messages, "/repo");
  assert.equal(FILE_RESOLVE_LIMIT, 200);
  assert.equal(inputs.length, FILE_RESOLVE_LIMIT);
  assert.deepEqual(inputs.slice(0, 2), ["internal/web/files.go:202", "README.md"]);
  assert.equal(inputs[2], "internal/pkg/file0.go:1");
});

test("fileResolveInputs sends each reference once with its line suffix", () => {
  const messages = [
    { role: "assistant", content: "a.go:3 then a.go:3 again, a.go:4-9 and a.go" },
    { role: "tool", content: "a.go:3" },
  ];
  assert.deepEqual(fileResolveInputs(messages, ""), ["a.go:3", "a.go:4-9", "a.go"]);
});
