// A stored session's folder comes from the GET /api/workspaces list: the
// session detail (GET /api/sessions/{id}) carries no cwd, so the composer's
// "@" menu had no folder to list for any session opened from the sidebar.
// Real captured shapes.

import test from "node:test";
import assert from "node:assert/strict";

import { readWorkspaces, sessionWorkspace, workspacesToProjects } from "../src/workspace.ts";
import { loadJSON } from "./v071/fixtures.ts";

function projects() {
  const response = readWorkspaces(loadJSON<unknown>("workspaces.json"));
  assert.ok(response !== null);
  return workspacesToProjects(response);
}

test("stored session: the captured detail has no cwd, so the folder must come from the list", () => {
  const detail = loadJSON<Record<string, unknown>>("two-turn-detail.json");
  assert.equal("cwd" in detail, false);
});

test("stored session: its folder is the workspace that lists it", () => {
  assert.equal(sessionWorkspace(projects(), "75568a96-9a88-4e87-8b81-a1787ec6e286"), "/work/projy");
});

test("stored session: a session row's own absolute cwd wins over the group path", () => {
  const response = readWorkspaces({
    current: "/work/launch",
    workspaces: [
      {
        path: "/work/projy",
        name: "projy",
        last_activity: "2026-12-05T14:58:02Z",
        current: false,
        sessions: [{ id: "s-1", title: "t", status: "finished", age_ms: 5, updated_at: "2026-12-05T14:58:02Z", approval_mode: "ask", cwd: "/work/projy/api" }],
      },
    ],
  });
  assert.equal(sessionWorkspace(workspacesToProjects(response), "s-1"), "/work/projy/api");
});

test("stored session: unknown or missing ids have no folder", () => {
  assert.equal(sessionWorkspace(projects(), "not-listed"), null);
  assert.equal(sessionWorkspace(projects(), null), null);
});
