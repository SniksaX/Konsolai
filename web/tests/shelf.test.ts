import test from "node:test";
import assert from "node:assert/strict";

import { nextZoom } from "../src/memberPage.ts";
import { MOST_OPENED, shelfOf, withOpened } from "../src/shelf.ts";

const change = (path: string, more: Record<string, unknown> = {}): any => ({ path, existed: false, deleted: false, fileCount: 0, diff: "", truncated: false, bytes: null, seq: 1, parsed: {}, ...more });
const file = (path: string): any => ({ path, lineStart: null, lineEnd: null, project: null });
const names = (things: readonly { readonly name: string }[]): readonly string[] => things.map((thing) => thing.name);

test("the list has the pages, then the newest documents, and what the user opened", () => {
  const page = { at: 1, path: "/index.html", why: "", found: [], notes: [], views: [{ name: "desktop", width: 1280, hash: "h", across: 1, down: 1 }] };
  const members = [{ name: "lead", title: "Lead" }, { name: "ada", title: "Designer", page }] as any;
  const shelf = shelfOf([change("docs/plan.md"), change("src/app.ts"), change("old.pdf"), change("old.pdf", { deleted: true }), change("report.pdf"), change("docs/plan.md", { existed: true }), change("out", { fileCount: 3 })], members, [file("src/app.ts"), file("report.pdf")]);
  assert.deepEqual([names(shelf.made), names(shelf.opened)], [["The page of Designer", "plan.md", "report.pdf"], ["app.ts"]]);
  assert.deepEqual(shelf.made.map((thing) => thing.note), ["/index.html", "docs", ""]);
});

test("a file that is opened again comes first and stands there once", () => {
  let opened = withOpened(withOpened(withOpened([], file("a")), file("b")), file("a"));
  assert.deepEqual(opened.map((one) => one.path), ["a", "b"]);
  for (let n = 0; n < 20; n += 1) {
    opened = withOpened(opened, file(`f${n}`));
  }
  assert.deepEqual([opened.length, opened[0]?.path], [MOST_OPENED, "f19"]);
});

test("the zoom goes to the next step from any size", () => {
  assert.deepEqual([nextZoom(0.43, 1), nextZoom(0.43, -1), nextZoom(1, 1), nextZoom(1, -1), nextZoom(3, 1), nextZoom(0.1, -1)], [0.5, 0.33, 1.25, 0.75, 3, 0.1]);
});
