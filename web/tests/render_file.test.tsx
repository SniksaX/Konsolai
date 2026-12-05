// WEB-32 A3 SSR: the right-panel file view states. The panel itself fetches in
// the browser; these tests render the pure body for every payload state plus the
// live component's loading shell, so the contract (line numbers, highlighting,
// markdown rendered/raw, images, binaries, truncation, actions, CSP-safe markup)
// is pinned without a browser.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import {
  FileView,
  FileViewBody,
  formatFileSize,
  highlightLine,
} from "../src/components/FileView";
import type { FilePayload } from "../src/components/FileView";
import { RightPanel } from "../src/components/RightPanel";

const TEXT_FILE: FilePayload = {
  path: "src/main.go",
  size: 64,
  binary: false,
  truncated: false,
  language: "go",
  text: "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n",
};

function ready(file: FilePayload): React.ReactElement {
  return React.createElement(FileViewBody, { state: { status: "ready", file }, path: file.path });
}

test("A3 FileView loading shell shows the path and the actions", () => {
  const html = renderToString(
    React.createElement(FileView, {
      sessionId: "s-1",
      path: "src/main.go",
      onClose: () => {},
      onBack: () => {},
    }),
  );
  assert.match(html, /file-view/);
  assert.match(html, /src\/main\.go/);
  assert.match(html, /aria-label="Back to details"/);
  assert.match(html, /aria-label="Refresh file"/);
  assert.match(html, /aria-label="Copy path"/);
  assert.match(html, /aria-label="Close details"/);
  assert.match(html, /Loading file/);
  // The Changes action exists only when the session changed this file.
  assert.doesNotMatch(html, /aria-label="Open changes"/);
  assert.doesNotMatch(html, / style="/);
});

test("v071 the file view header names the path beside its icon; the language shows once, in the body", () => {
  const html = renderToString(
    React.createElement(FileView, {
      sessionId: "s-1",
      path: "src/main.go",
      onClose: () => {},
      onBack: () => {},
      onOpenChanges: () => {},
    }),
  );
  const header = html.slice(html.indexOf('class="file-view__header"'), html.indexOf("</header>"));
  const title = header.slice(header.indexOf('class="file-view__title"'));
  assert.match(title, /^class="file-view__title"><span class="file-view__icon"/);
  assert.match(title, /<span class="file-view__path">src\/main\.go<\/span>/);
  assert.equal(header.includes("file-view__kind"), false, "no language badge in the header");
});

test("A3 FileView shows the Changes action when the session changed the file", () => {
  const html = renderToString(
    React.createElement(FileView, {
      sessionId: "s-1",
      path: "src/main.go",
      onClose: () => {},
      onBack: () => {},
      onOpenChanges: () => {},
    }),
  );
  assert.match(html, /aria-label="Open changes"/);
  assert.match(html, /Changes/);
});

test("A3 the text body numbers every line and highlights the linked range", () => {
  const html = renderToString(
    React.createElement(FileViewBody, {
      state: { status: "ready", file: TEXT_FILE },
      path: TEXT_FILE.path,
      lineStart: 3,
      lineEnd: 3,
    }),
  );
  assert.match(html, /file-view__code/);
  // Five source lines, each with its 1-based number.
  assert.equal((html.match(/class="file-view__line\b/g) ?? []).length, 5);
  for (const number of ["1", "2", "3", "4", "5"]) {
    assert.match(html, new RegExp(`file-view__gutter[^>]*>${number}<`));
  }
  assert.match(html, /file-view__line--highlight/);
  // The Go highlighter tokenizes keywords and strings without raw HTML.
  assert.match(html, /file-view__tok--keyword[^>]*>func</);
  assert.match(html, /file-view__tok--string/);
  assert.match(html, /Go/); // language label
  assert.doesNotMatch(html, / style="/);
});

test("A3 markdown renders by default and offers the Rendered/Raw toggle", () => {
  const markdown: FilePayload = {
    path: "docs/readme.md",
    size: 22,
    binary: false,
    truncated: false,
    language: "markdown",
    text: "# Title\n\nSome **bold** text.\n",
  };
  const rendered = renderToString(ready(markdown));
  assert.match(rendered, /aria-label="Rendered"/);
  assert.match(rendered, /aria-label="Raw"/);
  assert.match(rendered, /aria-pressed="true"[^>]*>Rendered|Rendered<\/button>/);
  assert.match(rendered, /<h[1-3][^>]*>Title<\/h[1-3]>/);
  assert.match(rendered, /<strong>bold<\/strong>/);
  assert.doesNotMatch(rendered, /<pre/);
  const raw = renderToString(
    React.createElement(FileViewBody, {
      state: { status: "ready", file: markdown },
      path: markdown.path,
      markdownMode: "raw",
    }),
  );
  assert.match(raw, /file-view__line/);
  assert.match(raw, /# (?:<!-- -->)?Title/);
});

test("A3 an image payload renders an <img> with the data URI, never a script", () => {
  const png: FilePayload = {
    path: "assets/dot.png",
    size: 12,
    binary: true,
    truncated: false,
    language: "image",
    text: "data:image/png;base64,iVBORw0KGgo=",
  };
  const html = renderToString(ready(png));
  assert.match(html, /<img[^>]*class="file-view__image"/);
  assert.match(html, /src="data:image\/png;base64,iVBORw0KGgo="/);
  assert.match(html, /alt="assets\/dot\.png"/);
  assert.doesNotMatch(html, /<script/i);
  assert.doesNotMatch(html, / style="/);
});

test("A3 a binary file is a size-only note and a truncated file says so", () => {
  const binary: FilePayload = {
    path: "blob.bin",
    size: 2048,
    binary: true,
    truncated: false,
    language: "",
    text: "",
  };
  const binaryHtml = renderToString(ready(binary));
  assert.match(binaryHtml, /Binary file/);
  assert.match(binaryHtml, /2\.0 KB/);
  assert.match(binaryHtml, /file-view__binary/);
  assert.doesNotMatch(binaryHtml, /file-view__code/);

  const large: FilePayload = {
    path: "large.txt",
    size: 2 * 1024 * 1024 + 4096,
    binary: false,
    truncated: true,
    language: "text",
    text: "first bytes\n",
  };
  const largeHtml = renderToString(ready(large));
  assert.match(largeHtml, /file-view__note/);
  assert.match(largeHtml, /first 1 MB/);
  assert.match(largeHtml, /2\.0 MB/);
});

test("A3 the error and loading states answer with a retry and a message", () => {
  const failed = renderToString(
    React.createElement(FileViewBody, {
      state: { status: "error", message: "Could not read the file" },
      path: "src/main.go",
      onRetry: () => {},
    }),
  );
  assert.match(failed, /Could not read the file/);
  assert.match(failed, /Retry/);
  assert.match(failed, /role="alert"/);
  const loading = renderToString(
    React.createElement(FileViewBody, { state: { status: "loading" }, path: "src/main.go" }),
  );
  assert.match(loading, /Loading file/);
});

test("A3 formatFileSize and highlightLine stay small pure helpers", () => {
  assert.equal(formatFileSize(0), "0 B");
  assert.equal(formatFileSize(512), "512 B");
  assert.equal(formatFileSize(2048), "2.0 KB");
  assert.equal(formatFileSize(1024 * 1024), "1.0 MB");
  const spans = highlightLine("func main() {}", "go");
  assert.equal(spans.length > 0, true);
});

test("A3 RightPanel renders the file view instead of the details content", () => {
  const html = renderToString(
    React.createElement(RightPanel, {
      open: true,
      plan: null,
      live: undefined,
      views: [],
      onFocus: () => {},
      onStop: () => {},
      onClose: () => {},
      file: {
        sessionId: "s-1",
        path: "src/main.go",
        onBack: () => {},
        fetchFile: () => Promise.resolve(TEXT_FILE),
      },
    }),
  );
  assert.match(html, /right-panel/);
  assert.match(html, /right-panel--file/);
  assert.match(html, /file-view/);
  assert.match(html, /src\/main\.go/);
  assert.doesNotMatch(html, /Nothing is running/);
  // The details mode is unchanged when no file is open.
  const details = renderToString(
    React.createElement(RightPanel, {
      open: true,
      plan: null,
      live: undefined,
      views: [],
      onFocus: () => {},
      onStop: () => {},
      onClose: () => {},
    }),
  );
  assert.match(details, /Details/);
  assert.match(details, /Nothing is running/);
  const closed = renderToString(
    React.createElement(RightPanel, {
      open: false,
      plan: null,
      live: undefined,
      views: [],
      onFocus: () => {},
      onStop: () => {},
      onClose: () => {},
      file: { sessionId: "s-1", path: "src/main.go", onBack: () => {} },
    }),
  );
  assert.equal(closed, "");
});
