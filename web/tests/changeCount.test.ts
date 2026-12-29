import assert from "node:assert/strict";
import { test } from "node:test";
import { changedFileCount } from "../src/changeCount.ts";
import type { Review, SessionDetail } from "../src/types.ts";

function session(changes: readonly object[], users: readonly number[]): SessionDetail {
  return {
    id: "s", title: "t", status: "finished", created_at: "", updated_at: "", actions: [],
    messages: users.map((seq) => ({ seq, role: "user", content: "x" })),
    file_changes: changes,
  } as unknown as SessionDetail;
}
const change = (path: string, seq?: number, more: object = {}): object => ({ path, existed: true, diff: "", ...(seq !== undefined ? { seq } : {}), ...more });

test("the tab counts the files of the last turn that changed any", () => {
  const rows = [change("a.js", 3), change("b.js", 4), change("slug.js", 13), change("slug.js", 14), change("slug.test.mjs", 15)];
  assert.equal(changedFileCount(session(rows, [1, 10]), undefined), 2);
  // A later turn that only answered a question changes nothing about it.
  assert.equal(changedFileCount(session(rows, [1, 10, 20]), undefined), 2);
});

test("package folders, their files and lock files do not count", () => {
  const rows = [change("node_modules", 5, { file_count: 412 }), change("web/node_modules/x/a.js", 6), change("package.json", 7), change("package-lock.json", 8)];
  assert.equal(changedFileCount(session(rows, [1])), 1);
});

test("build output does not count, and a file that the agent wrote does", () => {
  const made = { existed: false };
  const rows = [change("a.js", 5), change("client/dist/index.html", 6, made), change(".next/x.js", 7, made), change("build/hand.js", 8, made), change("dist/old.js", 9), change("dist", 10, made)];
  const own = { ...session(rows, [1]), actions: [{ tool: "write_file", path: "build/hand.js" }, { tool: "read_file", path: ".next/x.js" }] } as unknown as SessionDetail;
  assert.equal(changedFileCount(own), 4);
  assert.equal(changedFileCount(null, undefined, [{ path: "dist/a.js", isNew: true }, { path: "b.js", isNew: true }] as never), 1);
  const review = { added: 0, removed: 0, packages: 0, files: [{ path: "slug.js", kind: "changed", added: 1, removed: 0 }], extras: [{ folder: "dist", files: 1, command: "make", names: ["dist/a.js"] }] } as Review;
  assert.equal(changedFileCount(null, review), 1);
});

test("while the question waits its files count", () => {
  const review = { added: 1, removed: 0, packages: 35, files: [{ path: "slug.js", kind: "changed", added: 1, removed: 0 }, { path: "node_modules", kind: "packages", added: 0, removed: 0 }] } as Review;
  assert.equal(changedFileCount(session([change("a.js", 3), change("b.js", 4)], [1]), review), 1);
});

test("no session, no changes, or an old server without a seq", () => {
  assert.equal(changedFileCount(null), 0);
  assert.equal(changedFileCount(session([], [1])), 0);
  assert.equal(changedFileCount(session([change("a.js"), change("a.js"), change("b.js")], [1])), 2);
});

test("a running turn counts what it has changed so far", () => {
  const live = [{ path: "x.js" }, { path: "x.js" }, { path: "node_modules", fileCount: 9 }] as never;
  assert.equal(changedFileCount(session([change("a.js", 3), change("b.js", 4)], [1]), undefined, live), 1);
  assert.equal(changedFileCount(session([change("a.js", 3), change("b.js", 4)], [1]), undefined, []), 2);
});
