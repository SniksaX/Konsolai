// A new session works in a folder the user chose: an existing project or a
// folder picked in the browser. Never the folder `konsolai web` happened to be
// started from by default. Real /api/workspaces shape (captured, sanitized).

import test from "node:test";
import assert from "node:assert/strict";

import { mergeOpenedFolders, newSessionWorkspace, projectChoices, readWorkspaces, workspacesToProjects } from "../src/workspace.ts";
import { loadJSON } from "./v071/fixtures.ts";

function projects(opened: readonly string[] = []) {
  const response = readWorkspaces(loadJSON<unknown>("workspaces.json"));
  assert.ok(response !== null);
  return workspacesToProjects(mergeOpenedFolders(response, opened, null));
}

test("new session: every project with a folder is a choice, the most recent first", () => {
  const choices = projectChoices(projects());
  assert.deepEqual(
    choices.map((choice) => [choice.name, choice.path, choice.sessions]),
    [
      ["projy", "/work/projy", 1],
      ["launch", "/work/launch", 0],
    ],
  );
  assert.equal(choices[0]?.lastAgeMs, 1879177);
  assert.equal(choices[1]?.lastAgeMs, null);
});

test("new session: an opened folder with no session yet is a choice too, listed once", () => {
  const choices = projectChoices(projects(["/work/projz", "/work/projy"]));
  assert.deepEqual(
    choices.map((choice) => choice.path),
    ["/work/projy", "/work/launch", "/work/projz"],
  );
});

test("new session: a group without an absolute folder is not a choice", () => {
  const choices = projectChoices([
    { id: "other", name: "Other", sessions: [] },
    { id: "rel", name: "rel", sessions: [], workspace: "work/rel" },
    { id: "/work/a", name: "a", label: "Alpha", sessions: [], workspace: "/work/a" },
  ]);
  assert.deepEqual(choices.map((choice) => [choice.name, choice.path]), [["Alpha", "/work/a"]]);
});

test("new session: the turn goes to the chosen folder, and nowhere without a choice", () => {
  // A brand-new session: only the folder the user chose.
  assert.equal(newSessionWorkspace(null, "/work/projz", undefined), "/work/projz");
  assert.equal(newSessionWorkspace(null, null, undefined), null);
  assert.equal(newSessionWorkspace(null, "  ", undefined), null);
  // A stored session keeps its own folder.
  assert.equal(newSessionWorkspace("s-1", null, "/work/projy"), "/work/projy");
  assert.equal(newSessionWorkspace("s-1", "/work/projz", "/work/projy"), "/work/projy");
});
