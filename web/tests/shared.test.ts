// Projects: the readers, the groups of the sidebar, the words and the places a session can go to.

import test from "node:test";
import assert from "node:assert/strict";

import {
  byProject, fileUseText, hearTabs, knowsText, moveChoices, newName, readOpenProject, readProjectDetail, readSharedCard, readSharedProject, readSharedProjects,
  readTurnShared, refusedText, tellTabs, tokensLine, usedText, writeOpenProject,
} from "../src/shared.ts";
import type { SharedProject } from "../src/shared.ts";
import type { ProjectGroup, SessionSummary } from "../src/types.ts";

const project = (id: number, name: string, more: Partial<SharedProject> = {}): SharedProject => ({ id, name, named: true, folder: "", rules: "", hosts: [], sessions: 0, files: 0, ...more });
const row = (id: string, more: Record<string, unknown> = {}): SessionSummary => ({ id, title: id, status: "finished", updated_at: null, ...more }) as unknown as SessionSummary;
const folder = (path: string, sessions: readonly SessionSummary[]): ProjectGroup => ({ id: path, name: path.split("/").at(-1) ?? "", workspace: path, sessions }) as unknown as ProjectGroup;
const chats = (sessions: readonly SessionSummary[]): ProjectGroup => ({ id: "chats", name: "Chats", chats: true, sessions }) as unknown as ProjectGroup;

const SHOP = project(1, "Shop", { folder: "/work/shop", files: 2, rules: "One.\n\nTwo." });
const NOTES = project(2, "Notes");
const PLAIN = project(3, "garden", { folder: "/work/garden", named: false });
const GROUPS = [folder("/work/garden", []), folder("/work/shop", [row("build it", { project_id: 1 }), row("moved", { project_id: 2 })]), chats([row("alone"), row("about the shop", { project_id: 1 })])];
const seen = (groups: ReturnType<typeof byProject>): string[] => groups.map((group) => `${group.name}: ${group.sessions.map(({ session }) => session.id).join(", ")}`);

test("the sidebar groups the sessions of one side under their projects", () => {
  const all = [SHOP, NOTES, PLAIN];
  assert.deepEqual(seen(byProject(GROUPS, all, ["chat"], false)), ["Notes: ", "Shop: about the shop", "No project: alone"]);
  assert.deepEqual(seen(byProject(GROUPS, all, ["code"], false)), ["Notes: moved", "garden: ", "Shop: build it"]);
  // A search shows both kinds, and only titles with a session.
  assert.deepEqual(seen(byProject(GROUPS, all, ["code", "chat"], true)), ["Notes: moved", "Shop: build it, about the shop", "No project: alone"]);
});

test("a deleted project leaves its sessions in the sidebar", () => {
  assert.deepEqual(seen(byProject(GROUPS, [NOTES, PLAIN], ["chat"], false)), ["Notes: ", "No project: alone, about the shop"]);
  assert.deepEqual(seen(byProject(GROUPS, [PLAIN], ["code"], false)), ["garden: ", "shop: build it, moved"]);
});

test("a chat can stand alone, a coding session goes back to its folder", () => {
  const names = (session: SessionSummary): string[] => moveChoices(session, [SHOP, NOTES]).map((choice) => `${choice.name} | ${choice.note} | ${choice.to}`);
  assert.deepEqual(names(row("c", { kind: "chat" })), ["Move to Shop | 2 files, 2 lines of text | 1", "Move to Notes | No files, no text | 2"]);
  assert.deepEqual(names(row("c", { kind: "chat", project_id: 2 })), ["Move to Shop | 2 files, 2 lines of text | 1", "Take out of Notes | It stays as a chat by itself | null"]);
  assert.deepEqual(names(row("s", { kind: "code", project_id: 1 })), ["Move to Notes | No files, no text | 2"]);
  assert.deepEqual(names(row("s", { kind: "code", project_id: 2, project_home: 1 })), ["Take out of Notes | It goes back to Shop | null"]);
});

test("words of the project page", () => {
  assert.equal(knowsText(SHOP), "2 files, 2 lines of text");
  assert.equal(knowsText(project(4, "One", { files: 1, rules: "One.\n" })), "1 file, 1 line of text");
  assert.deepEqual((["whole", "search", "ask", "none"] as const).map((use) => fileUseText(use)), ["read whole", "searched", "shown when asked", "the model sees no pictures"]);
  assert.equal(fileUseText("search", true), "text of the PDF, searched");
  assert.equal(tokensLine(0), "Text, code, pictures and PDF");
  assert.equal(tokensLine(3), "About 10 tokens go with each message");
  assert.equal(tokensLine(2140), "About 2,100 tokens go with each message");
  assert.equal(refusedText("plan.pdf", "This PDF has no text."), "plan.pdf: This PDF has no text.");
  assert.equal(refusedText("letter.docx", "x"), "letter.docx cannot be read yet. Save it as PDF first.");
  assert.equal(refusedText("big.txt", "It is too large."), "big.txt: It is too large.");
  assert.equal(newName("", ["new project", "New project 2"]), "New project 3");
  assert.equal(newName("/work/shop", []), "shop");
  const now = new Date(2026, 5, 10, 12).getTime();
  const at = (...day: [number, number, number, number]): string => usedText(row("s", { updated_at: new Date(...day).toISOString() }), now);
  assert.deepEqual([at(2026, 5, 10, 0), at(2026, 5, 9, 23), at(2026, 4, 2, 9), at(2025, 11, 23, 9), usedText(row("s"), now)], ["Today", "Yesterday", "May 2", "Dec 23, 2025", ""]);
});

test("the readers drop what they do not know", () => {
  assert.equal(readSharedProject({ id: 0, name: "x" }), null);
  assert.equal(readSharedProjects({}), null);
  assert.deepEqual(readSharedProjects({ projects: [{ id: 1, name: " Shop ", named: true }, 7, { id: 2 }] }), [project(1, "Shop")]);
  const detail = readProjectDetail({ project: { id: 1, name: "Shop", named: true }, files: [{ id: 4, name: "a.md", use: "whole" }, { id: 5, name: "b.md", use: "other" }, { id: 6, name: "c.pdf", use: "whole", pdf: true }], sessions: [], message_tokens: 120 }, () => []);
  assert.deepEqual(detail, { project: project(1, "Shop"), files: [{ id: 4, name: "a.md", use: "whole", pdf: false }, { id: 6, name: "c.pdf", use: "whole", pdf: true }], sessions: [], tokens: 120 });
  assert.equal(readProjectDetail({}, () => []), null);
  assert.equal(readSharedCard({ project: "Shop", host: "", files: ["a.md"] }), null);
  assert.equal(readSharedCard({ project: "Shop", host: "models.example", files: [] }), null);
  assert.deepEqual(readSharedCard({ project: "Shop", host: "models.example", files: ["a.md", 3] }), { project: "Shop", host: "models.example", files: ["a.md"] });
});

test("what a turn read: the found files first, and nothing when it read none", () => {
  const read = [{ name: "rules.md", how: "whole" }, { name: "big.txt", how: "search", gone: true }];
  assert.deepEqual(readTurnShared({ project: 1, name: "Shop", read }), { project: 1, name: "Shop", gone: false, read: [{ name: "big.txt", gone: true }, { name: "rules.md", gone: false }], refused: "" });
  assert.equal(readTurnShared({ project: 1, name: "Shop", read: [] }), null);
  assert.equal(readTurnShared(undefined), null);
  assert.equal(readTurnShared({ project: 1, name: "Shop", refused: "models.example" })?.refused, "models.example");
});

test("a reload opens the same project page", () => {
  const kept = new Map<string, string>();
  const storage = { getItem: (key: string) => kept.get(key) ?? null, setItem: (key: string, value: string) => void kept.set(key, value), removeItem: (key: string) => void kept.delete(key) };
  writeOpenProject(storage, { id: 7, folder: "" });
  assert.deepEqual(readOpenProject(storage), { id: 7, folder: "" });
  writeOpenProject(storage, null);
  assert.equal(readOpenProject(storage), null);
  assert.equal(readOpenProject({ getItem: () => "{" }), null);
  assert.equal(readOpenProject(null), null);
});

test("another tab hears of a change", async () => {
  let deaf = (): void => undefined;
  const heard = new Promise<string>((resolve) => {
    deaf = hearTabs(() => resolve("heard"));
  });
  tellTabs();
  assert.equal(await heard, "heard");
  deaf();
});
