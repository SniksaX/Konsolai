// WEB-28 Q15 SSR: the boot/loading and boot/error screens own the brand mark.
// The mark must be rendered INSIDE the boot layout (top of .boot__sidebar for
// loading, top of .boot__panel for error) instead of a sibling wrapper above
// the 100dvh grid (which pushed the grid down and made the page scroll).
// Track A removes the App-level BootBrand wrapper after this merge.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { BootError, LoadingApp, SignedOut } from "../src/components/StateViews";

const MARK = 'data-mark="konsolai-k"';

/** countOccurrences counts non-overlapping occurrences of a literal. */
function countOccurrences(text: string, needle: string): number {
  let count = 0;
  let index = text.indexOf(needle);
  while (index >= 0) {
    count += 1;
    index = text.indexOf(needle, index + needle.length);
  }
  return count;
}

function assertSingleRoot(html: string, label: string): void {
  const trimmed = html.trim();
  assert.ok(trimmed.startsWith("<div"), `${label}: the boot screen is not a single root element: ${trimmed.slice(0, 80)}`);
  assert.ok(trimmed.endsWith("</div>"), `${label}: the boot screen root is not closed: ${trimmed.slice(-80)}`);
  // No sibling wrapper above the grid (the old .brand-screen did this).
  assert.equal(countOccurrences(trimmed, "brand-screen"), 0, `${label}: the old brand-screen wrapper is still rendered`);
}

test("Q15: LoadingApp renders the K mark inside its own root", () => {
  const html = renderToString(React.createElement(LoadingApp));
  assertSingleRoot(html, "LoadingApp");
  assert.equal(countOccurrences(html, MARK), 1, "LoadingApp does not carry exactly one K mark");
  assert.equal(countOccurrences(html, 'id="konsolai-k"'), 1, "LoadingApp mark is missing its id");
  assert.equal(countOccurrences(html, 'data-mark="konsolai-k"'), 1, "LoadingApp mark is missing its data-mark");
  // The mark is inside the boot layout, at the top of the sidebar column.
  const sidebarStart = html.indexOf('class="boot__sidebar"');
  const mainStart = html.indexOf('class="boot__main"');
  const markStart = html.indexOf(MARK);
  assert.ok(sidebarStart >= 0, "LoadingApp has no .boot__sidebar");
  assert.ok(mainStart > sidebarStart, "LoadingApp has no .boot__main after the sidebar");
  assert.ok(markStart > sidebarStart, "LoadingApp renders the mark outside the sidebar column");
  assert.ok(markStart < mainStart, "LoadingApp renders the mark after the sidebar column");
  // The skeletons are still there (the mark did not replace the loading UI).
  assert.match(html, /skeleton--title/);
});

test("Q15: BootError renders the K mark inside its own root", () => {
  const html = renderToString(
    React.createElement(BootError, { message: "connection refused", onRetry: () => {} }),
  );
  assertSingleRoot(html, "BootError");
  assert.equal(countOccurrences(html, MARK), 1, "BootError does not carry exactly one K mark");
  assert.equal(countOccurrences(html, 'id="konsolai-k"'), 1, "BootError mark is missing its id");
  assert.equal(countOccurrences(html, 'data-mark="konsolai-k"'), 1, "BootError mark is missing its data-mark");
  // The mark is inside the boot layout, at the top of the error panel.
  const panelStart = html.indexOf('class="boot__panel"');
  const markStart = html.indexOf(MARK);
  assert.ok(panelStart >= 0, "BootError has no .boot__panel");
  assert.ok(markStart > panelStart, "BootError renders the mark outside the error panel");
  // The error content and retry action survive.
  assert.match(html, /Konsolai web is unavailable/);
  assert.match(html, /Retry/);
  assert.match(html, /connection refused/);
});

test("Q15: both boot screens carry the same K mark identifier", () => {
  const loading = renderToString(React.createElement(LoadingApp));
  const failed = renderToString(
    React.createElement(BootError, { message: "boom", onRetry: () => {} }),
  );
  assert.match(loading, /data-mark="konsolai-k"/);
  assert.match(failed, /data-mark="konsolai-k"/);
  assert.match(loading, /id="konsolai-k"/);
  assert.match(failed, /id="konsolai-k"/);
});

test("a page without a key says where the way in is, and offers nothing that cannot work", () => {
  const html = renderToString(React.createElement(SignedOut));
  assertSingleRoot(html, "SignedOut");
  assert.match(html, /role="alert"/);
  assert.match(html, /<h1>Open the link from your terminal<\/h1>/);
  assert.match(html, /Konsolai was started again/);
  assert.doesNotMatch(html, /<button|<a /);
});
