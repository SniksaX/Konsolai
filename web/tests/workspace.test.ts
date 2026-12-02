// Tests for the R5 workspace/file-browser readers and helpers.

import test from "node:test";
import assert from "node:assert/strict";

import {
  basename,
  breadcrumbFor,
  mkdirErrorText,
  readFsListing,
  readWorkspace,
  readWorkspaces,
  validateFolderName,
  workspacesToProjects,
} from "../src/workspace.ts";

test("readWorkspaces normalizes the grouped workspace list", () => {
  const response = readWorkspaces({
    current: "/home/u/shop",
    workspaces: [
      {
        path: "/home/u/shop",
        name: "shop",
        last_activity: "2026-12-02T10:00:00Z",
        current: true,
        sessions: [{ id: "s1", title: "Fix the retry", status: "active", age_ms: 12, updated_at: null }],
      },
      { path: "/tmp/scratch", sessions: [] },
    ],
  });
  assert.equal(response?.current, "/home/u/shop");
  assert.equal(response?.workspaces.length, 2);
  assert.equal(response?.workspaces[0]?.name, "shop");
  assert.equal(response?.workspaces[0]?.sessions[0]?.status, "active");
  assert.equal(response?.workspaces[1]?.name, "scratch");
  assert.equal(readWorkspaces(null), null);
  assert.equal(readWorkspaces({ workspaces: "no" }), null);
  assert.deepEqual(readWorkspaces({ current: "/x", workspaces: [] }), { current: "/x", workspaces: [] });
  assert.equal(readWorkspace({ path: "" }), null);
});

test("workspacesToProjects feeds the sidebar grouping", () => {
  const response = readWorkspaces({
    current: "/home/u/shop",
    workspaces: [
      { path: "/home/u/shop", name: "shop", current: true, sessions: [{ id: "s1", title: "One", status: "finished" }] },
    ],
  });
  const projects = workspacesToProjects(response);
  assert.equal(projects.length, 1);
  assert.equal(projects[0]?.id, "/home/u/shop");
  assert.equal(projects[0]?.workspace, "/home/u/shop");
  assert.equal(projects[0]?.sessions[0]?.title, "One");
  assert.deepEqual(workspacesToProjects(null), []);
});

test("breadcrumbFor builds Home > a > b and root paths", () => {
  assert.deepEqual(
    breadcrumbFor("/home/u/shop/docs", "/home/u"),
    [
      { label: "Home", path: "/home/u" },
      { label: "shop", path: "/home/u/shop" },
      { label: "docs", path: "/home/u/shop/docs" },
    ],
  );
  assert.deepEqual(breadcrumbFor("/home/u", "/home/u"), [{ label: "Home", path: "/home/u" }]);
  assert.deepEqual(breadcrumbFor("/tmp/x", "/home/u"), [
    { label: "/", path: "/" },
    { label: "tmp", path: "/tmp" },
    { label: "x", path: "/tmp/x" },
  ]);
  assert.equal(basename("/home/u/shop/"), "shop");
});

test("readFsListing normalizes directory entries", () => {
  const listing = readFsListing({
    path: "/home/u/shop",
    entries: [
      { name: "src", path: "/home/u/shop/src" },
      { name: "", path: "/bad" },
      null,
    ],
    truncated: true,
  });
  assert.deepEqual(listing, {
    path: "/home/u/shop",
    entries: [{ name: "src", path: "/home/u/shop/src" }],
    truncated: true,
  });
  assert.equal(readFsListing(null), null);
});

test("validateFolderName follows the documented mkdir rules", () => {
  assert.equal(validateFolderName("new-folder"), null);
  assert.equal(validateFolderName("a".repeat(64)), null);
  assert.match(validateFolderName("") ?? "", /required/);
  assert.match(validateFolderName("a".repeat(65)) ?? "", /too long/);
  assert.match(validateFolderName("a/b") ?? "", /plain segment/);
  assert.match(validateFolderName("..") ?? "", /plain segment/);
  assert.match(validateFolderName("a\u0000b") ?? "", /control/);
  assert.match(validateFolderName(null) ?? "", /required/);
});

test("mkdirErrorText maps 403/409/400 to readable text", () => {
  assert.match(mkdirErrorText(403, "sensitive"), /denylist/);
  assert.match(mkdirErrorText(409, "exists"), /already exists/);
  assert.match(mkdirErrorText(400, "invalid name"), /invalid name/);
  assert.equal(mkdirErrorText(500, ""), "The folder could not be created.");
});
