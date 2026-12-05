// The page reaches the @ routes by project id. The ids come from the server:
// GET /api/workspaces rows carry one, POST /api/workspaces/open answers one.
// Real captured shapes.

import test from "node:test";
import assert from "node:assert/strict";

import { projectIdFor, readOpenedWorkspace, readWorkspaces, workspacesToProjects } from "../src/workspace.ts";
import { loadJSON } from "./v071/fixtures.ts";

function projects() {
  const response = readWorkspaces(loadJSON<unknown>("workspaces.json"));
  assert.ok(response !== null);
  return { response, projects: workspacesToProjects(response) };
}

test("project ids: each listed workspace keeps the id the server gave it", () => {
  const { response, projects: groups } = projects();
  const raw = loadJSON<{ workspaces: { name: string; id: string }[] }>("workspaces.json");
  for (const row of raw.workspaces) {
    assert.match(row.id, /^w[0-9a-f]{16}$/);
    assert.equal(response.workspaces.find((workspace) => workspace.name === row.name)?.id, row.id);
    assert.equal(groups.find((group) => group.name === row.name)?.workspaceId, row.id);
  }
});

test("project ids: a folder's id is looked up from the listed projects by its path", () => {
  const { projects: groups } = projects();
  const raw = loadJSON<{ workspaces: { path: string; id: string }[] }>("workspaces.json");
  const first = raw.workspaces[0];
  assert.ok(first !== undefined);
  assert.equal(projectIdFor(groups, first.path), first.id);
  assert.equal(projectIdFor(groups, "/work/not-listed"), null);
  assert.equal(projectIdFor(groups, ""), null);
});

test("project ids: the answer of POST /api/workspaces/open is read, anything else is null", () => {
  const opened = loadJSON<{ status: number; body: { id: string } }>("workspace-open.json");
  assert.deepEqual(readOpenedWorkspace(opened.body), { id: opened.body.id, path: "/work/projz", name: "projz" });
  const refused = loadJSON<{ climb: { body: unknown } }>("mentions.json").climb.body;
  assert.equal(readOpenedWorkspace(refused), null);
  assert.equal(readOpenedWorkspace(null), null);
  assert.equal(readOpenedWorkspace({ id: "", path: "/work/projz", name: "projz" }), null);
});
