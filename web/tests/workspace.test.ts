// Tests for the R5 workspace/file-browser readers and helpers.

import test from "node:test";
import assert from "node:assert/strict";

import {
  basename,
  columnsAfterSelect,
  fsWorkspaceRefusalText,
  homePath,
  pathParts,
  readFsWorkspace,
  breadcrumbFor,
  listingKeys,
  mkdirErrorText,
  readFsListing,
  readWorkspace,
  readWorkspaces,
  validateFolderName,
  workspacesToProjects,
} from "../src/workspace.ts";

test("homePath writes a path from the home folder", () => {
  assert.equal(homePath("/work/ann/shop", "/work/ann"), "~/shop");
  assert.equal(homePath("/work/ann/shop", "/work/ann/"), "~/shop");
  assert.equal(homePath("/work/ann", "/work/ann"), "~");
  assert.equal(homePath("/work/anna/shop", "/work/ann"), "/work/anna/shop", "another folder that begins the same");
  assert.equal(homePath("/srv/shop", ""), "/srv/shop");
  assert.equal(homePath("/srv/shop", "/"), "/srv/shop");
  assert.equal(homePath("", "/work/ann"), "");
});

test("pathParts keeps the last name whole", () => {
  assert.deepEqual(pathParts("~/a/b/shop"), ["~/a/b", "/shop"]);
  assert.deepEqual(pathParts("~/shop"), ["~", "/shop"]);
  assert.deepEqual(pathParts("~"), ["", "~"]);
  assert.deepEqual(pathParts("/shop"), ["", "/shop"]);
});

test("readWorkspaces normalizes the grouped workspace list", () => {
  const response = readWorkspaces({
    current: "/tmp/u/shop",
    workspaces: [
      {
        path: "/tmp/u/shop",
        name: "shop",
        last_activity: "2026-12-02T10:00:00Z",
        current: true,
        sessions: [{ id: "s1", title: "Fix the retry", status: "active", age_ms: 12, updated_at: null }],
      },
      { path: "/tmp/scratch", sessions: [] },
    ],
  });
  assert.equal(response?.current, "/tmp/u/shop");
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
    current: "/tmp/u/shop",
    workspaces: [
      { path: "/tmp/u/shop", name: "shop", current: true, sessions: [{ id: "s1", title: "One", status: "finished" }] },
    ],
  });
  const projects = workspacesToProjects(response);
  assert.equal(projects.length, 1);
  assert.equal(projects[0]?.id, "/tmp/u/shop");
  assert.equal(projects[0]?.workspace, "/tmp/u/shop");
  assert.equal(projects[0]?.sessions[0]?.title, "One");
  assert.deepEqual(workspacesToProjects(null), []);
});

test("breadcrumbFor builds Home > a > b and root paths", () => {
  assert.deepEqual(
    breadcrumbFor("/tmp/u/shop/docs", "/tmp/u"),
    [
      { label: "Home", path: "/tmp/u" },
      { label: "shop", path: "/tmp/u/shop" },
      { label: "docs", path: "/tmp/u/shop/docs" },
    ],
  );
  assert.deepEqual(breadcrumbFor("/tmp/u", "/tmp/u"), [{ label: "Home", path: "/tmp/u" }]);
  assert.deepEqual(breadcrumbFor("/tmp/x", "/tmp/u"), [
    { label: "/", path: "/" },
    { label: "tmp", path: "/tmp" },
    { label: "x", path: "/tmp/x" },
  ]);
  assert.equal(basename("/tmp/u/shop/"), "shop");
});

test("readFsListing normalizes directory entries", () => {
  const listing = readFsListing({
    path: "/tmp/u/shop",
    entries: [
      { name: "src", path: "/tmp/u/shop/src" },
      { name: "", path: "/bad" },
      null,
    ],
    truncated: true,
  });
  assert.deepEqual(listing, {
    path: "/tmp/u/shop",
    entries: [{ name: "src", path: "/tmp/u/shop/src" }],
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

test("F2/F3 the picker columns follow breadcrumb/ancestor/root navigation", () => {
  const home = ["", "home", "u"].join("/");
  const shop = `${home}/shop`;
  const docs = `${shop}/docs`;
  // A child appends;
  assert.deepEqual(columnsAfterSelect([home], shop), [home, shop]);
  assert.deepEqual(columnsAfterSelect([home, shop], docs), [home, shop, docs]);
  // Clicking an ancestor replaces the trail (does not append after the current).
  assert.deepEqual(columnsAfterSelect([home, shop, docs], home), [home]);
  assert.deepEqual(columnsAfterSelect([home, shop, docs], shop), [home, shop]);
  // Clicking "/" starts a root trail;
  assert.deepEqual(columnsAfterSelect([home, shop], "/"), ["/"]);
  assert.deepEqual(columnsAfterSelect([], "/"), ["/"]);
  // A sibling under a visible column extends that column's trail.
  assert.deepEqual(columnsAfterSelect([home, shop], `${home}/other`), [home, `${home}/other`]);
  // A completely unrelated path replaces the trail.
  assert.deepEqual(columnsAfterSelect([home, shop], "/tmp/demo"), ["/tmp/demo"]);
  // Trailing slashes are ignored.
  assert.deepEqual(columnsAfterSelect([home], `${shop}/`), [home, shop]);
});

test("F3 the workspace-open check reads the server answer and its refusal", () => {
  assert.deepEqual(readFsWorkspace({ path: "/tmp/x", allowed: true }), { path: "/tmp/x", allowed: true });
  assert.deepEqual(readFsWorkspace({ path: "/tmp/x", allowed: false }), { path: "/tmp/x", allowed: false });
  assert.equal(readFsWorkspace({ allowed: true }), null);
  assert.equal(readFsWorkspace(null), null);
  const refusal = new Error("That folder is a system location; the agent could not safely write there.");
  Object.assign(refusal, { status: 403 });
  assert.match(fsWorkspaceRefusalText(refusal), /system location/);
  assert.match(fsWorkspaceRefusalText({ status: 403, message: "path is not allowed" }), /path is not allowed/);
  assert.match(fsWorkspaceRefusalText({ status: 400, message: "" }), /cannot be opened/);
  assert.match(fsWorkspaceRefusalText(new Error("boom")), /boom/);
});

test("Q16 listingKeys stores a listing under the requested and resolved paths", () => {
  // The same folder: one key, so the two panes share the listing.
  assert.deepEqual(listingKeys("/tmp/shop", "/tmp/shop"), {
    requestedKey: "/tmp/shop",
    resolvedKey: "/tmp/shop",
  });
  // A trailing slash on the request is normalized like every picker path.
  assert.deepEqual(listingKeys("/tmp/shop/", "/tmp/shop"), {
    requestedKey: "/tmp/shop",
    resolvedKey: "/tmp/shop",
  });
  // A symlink: the server answers with the resolved target, the pane reads the
  // requested name; both keys exist so the pane finds its listing.
  assert.deepEqual(listingKeys("/tmp/link", "/tmp/real"), {
    requestedKey: "/tmp/link",
    resolvedKey: "/tmp/real",
  });
  // An empty request is the default HOME listing: the resolved key differs.
  assert.deepEqual(listingKeys("", "/tmp/demo/u"), {
    requestedKey: "/",
    resolvedKey: "/tmp/demo/u",
  });
  // A relative request is normalized to its absolute form.
  assert.deepEqual(listingKeys("tmp/shop", "/tmp/shop"), {
    requestedKey: "/tmp/shop",
    resolvedKey: "/tmp/shop",
  });
});
