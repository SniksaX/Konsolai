// SSR of projects: the sidebar, the project page, the question, the line below an answer and the menu of a chat.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ProjectPage } from "../src/components/ProjectPage";
import { QuestionCard } from "../src/components/QuestionCards";
import { SharedLine } from "../src/components/SharedLine";
import { Sidebar } from "../src/components/Sidebar";
import { TopBar } from "../src/components/TopBar";
import { readQuestion } from "../src/live";

const nothing = (): void => undefined;
const draw = (kind: unknown, props: Record<string, unknown>): string => renderToString(React.createElement(kind as never, props as never)).replace(/<!--.*?-->/g, "");
const words = (html: string): string => html.replace(/<[^>]+>/g, "|").replace(/\|+/g, "|").replaceAll("&#x27;", "'");

const SHOP = { id: 1, name: "Shop", named: true, folder: "/work/shop", rules: "What the app is\nA shop for used books.\nEveryone sees all of it.\n\nAlways use Bun.", notes: ["What the app is\nA shop for used books.\nEveryone sees all of it.", "Always use Bun."], hosts: ["models.example"], sessions: 2, files: 2 };
const NOTES = { id: 2, name: "Notes", named: true, folder: "", rules: "", notes: [], hosts: [], sessions: 0, files: 0 };
const CODE = { id: "s1", title: "Build it", status: "finished", kind: "code", project_id: 1, updated_at: null };
const CHAT = { id: "s2", title: "Ask about it", status: "finished", kind: "chat", project_id: 1, updated_at: null };
const ALONE = { id: "s3", title: "Alone", status: "finished", kind: "chat", updated_at: null };

const sidebar = (props: Record<string, unknown> = {}): string =>
  draw(Sidebar, {
    projects: [{ id: "/work/shop", name: "shop", workspace: "/work/shop", sessions: [CODE] }, { id: "chats", name: "Chats", chats: true, sessions: [CHAT, ALONE] }],
    shared: [SHOP, NOTES], openProject: null, onOpenProject: nothing, onMoveSession: nothing, onRenameSession: nothing, onDeleteSession: nothing,
    side: "chat", onSide: nothing, selectedId: null, search: "", onSearch: nothing, onSelect: nothing, onNewSession: nothing, onClose: nothing, onOpenHome: nothing, onOpenUsage: nothing, onOpenSettings: nothing, page: null,
    ...props,
  });
const sections = (html: string): string[] => [...html.matchAll(/<section[^>]*aria-label="([^"]*)"/g)].map((match) => match[1]!);

test("sidebar: the titles are the projects, on both sides", () => {
  const chat = sidebar();
  assert.deepEqual(sections(chat), ["Notes", "Shop", "No project"]);
  assert.match(chat, /Ask about it/);
  assert.doesNotMatch(chat, /Build it/);
  const code = sidebar({ side: "code" });
  assert.deepEqual(sections(code), ["Notes", "Shop"]);
  assert.match(code, /Build it/);
  assert.match(words(chat), /\|Search\|[^N]*New project\|/);
  assert.match(chat, /aria-label="Menu of Ask about it"/);
});

test("sidebar: the open project is marked, and without a database nothing changes", () => {
  assert.match(sidebar({ page: "project", openProject: { id: 1, folder: "" } }), /class="project__open[^>]*aria-current="page"|aria-current="page"[^>]*class="project__open/);
  const old = sidebar({ shared: null });
  assert.doesNotMatch(old, /New project|No project|Menu of/);
});

const page = (props: Record<string, unknown> = {}): string =>
  draw(ProjectPage, {
    client: {}, open: { id: 1, folder: "" }, projects: [SHOP, NOTES], live: new Map(), stamp: 0, sidebarOpen: true, onOpenSidebar: nothing, onCreated: nothing, onOpenProject: nothing, onChanged: nothing,
    onDeleted: nothing, onOpenSession: nothing, onStart: nothing, onPickFolder: nothing, onMove: nothing, onClose: nothing,
    initial: { project: SHOP, files: [{ id: 1, name: "a.md", use: "whole" }, { id: 2, name: "big.txt", use: "search" }, { id: 3, name: "plan.png", use: "ask" }, { id: 4, name: "paper.pdf", use: "whole", pdf: true }], sessions: [CODE, CHAT], tokens: 2140 },
    ...props,
  });

test("project page: folder, sessions of both kinds, notes, files and the tokens", () => {
  const html = page();
  const text = words(html);
  assert.match(html, /value="Shop"/);
  assert.match(text, /\|\/work\/shop\|/);
  assert.match(text, /\|New chat\|New coding session\|/);
  assert.match(text, /\|Build it\|/);
  assert.match(text, /\|Ask about it\|/);
  assert.match(text, /\|Always use Bun\.\|/);
  assert.match(text, /\|a\.md\|read whole\|/);
  assert.match(text, /\|big\.txt\|searched\|/);
  assert.match(text, /\|plan\.png\|shown when asked\|/);
  assert.match(text, /\|paper\.pdf\|text of the PDF, read whole\|/);
  assert.match(text, /\|About 2,100 tokens go with each message\|/);
  assert.match(text, /\|Delete project\|/);
});

const SAVED = "What the app is\nA shop for used books.\nEveryone sees all of it.";
const storage = (draft: unknown, key = "konsolai.web.note.1"): unknown => ({ getItem: (asked: string) => (asked === key ? JSON.stringify(draft) : null), setItem: nothing, removeItem: nothing });

test("project page: a box, the saved notes below it, then the files", () => {
  const html = page();
  assert.match(words(html), /\|What every session should know\|New note\|The first line is the title\.\|What the app is\|3 lines\|Always use Bun\.\|a\.md\|/);
  assert.match(html, /placeholder="Write a fact or a rule, then press Enter"/);
  assert.match(html, /aria-label="Change What the app is"/);
  assert.match(html, /aria-label="Remove Always use Bun\."/);
  assert.doesNotMatch(words(html), /Every session knows|looks like a secret|A shop for used books/);
  const masked = words(page({ initial: { project: { ...SHOP, rules: "Password: [REDACTED:kv]", notes: ["Password: [REDACTED:kv]"] }, files: [], sessions: [], tokens: 0 } }));
  assert.equal(masked.split("A value here looks like a secret, so it was saved as [REDACTED]. Sessions do not see it.").length, 2);
});

test("project page: text that was not saved is there again, in the box and in an open note", () => {
  const typed = page({ storage: storage({ text: "Keep every text short", open: null }) });
  assert.match(words(typed), /\|Keep every text short\|Enter saves it\. Shift \+ Enter makes a new line\.\|/);
  const open = page({ storage: storage({ text: "", open: { at: 0, was: SAVED, text: "What it is" } }) });
  assert.match(words(open), /\|Change the note\|What it is\|Enter saves\. Esc leaves it as it was\.\|Always use Bun\.\|/);
  assert.doesNotMatch(open, /aria-label="Change What the app is"/);
  assert.doesNotMatch(words(page({ storage: storage({ text: "of another project", open: null }, "konsolai.web.note.2") })), /another project/);
});

test("project page: who may read the files, with a button that takes it back", () => {
  const html = page();
  assert.match(words(html), /\|Providers that may read the files\|models\.example\|Take back\|After you take it back, the next message asks again\.\|/);
  assert.match(html, /<button[^>]*aria-label="Take back that models\.example may read the files"/);
  const none = words(page({ initial: { project: { ...SHOP, hosts: [] }, files: [{ id: 1, name: "a.md", use: "whole" }], sessions: [], tokens: 0 } }));
  assert.match(none, /\|None\. Konsolai asks in the chat before the files go to one\.\|/);
  assert.doesNotMatch(none, /Take back/);
  assert.doesNotMatch(words(page({ open: { id: 2, folder: "" }, initial: { project: NOTES, files: [], sessions: [], tokens: 0 } })), /Providers/);
});

test("project page: a new project is empty and has only chats", () => {
  const text = words(page({ open: { id: null, folder: "" }, initial: undefined }));
  assert.match(text, /No folder, so it has only chats\./);
  assert.doesNotMatch(text, /New coding session|Delete project/);
});

test("the question names the host and the files, and says that the text of the project goes along", () => {
  const question = readQuestion({
    question_id: "q1", kind: "remote_confirm", title: "May models.example read the files of Shop?", detail: "d", choices: [{ decision: "yes", label: "Yes" }, { decision: "no", label: "No" }],
    shared: { project: "Shop", host: "models.example", files: ["a.md", "big.txt"] },
  });
  const text = words(draw(QuestionCard, { question, answering: false, onAnswer: nothing, onCancel: nothing }));
  assert.match(text, /May models\.example read the files of Shop\?/);
  assert.match(text, /What you wrote about the project goes along either way\./);
  assert.match(text, /\|a\.md\|big\.txt\|/);
  assert.match(text, /A yes counts for every session of this project, also for files that you add later, until you take it back on the page of the project\. A no counts for this chat only\./);
  assert.match(text, /\|Stop\|Answer without them\|Yes, let it read them\|/);
});

test("below an answer: what was read, what is gone, and an answer without the files", () => {
  const line = (more: Record<string, unknown>): string => draw(SharedLine, { shared: { project: 1, name: "Shop", gone: false, read: [], refused: "", ...more }, onOpen: nothing });
  const read = line({ read: [{ name: "a.md", gone: false }, { name: "old.md", gone: true }] });
  assert.equal(words(read), "|Read|a.md|old.md| removed|");
  assert.equal(read.split("<button").length - 1, 1); // a removed file opens nothing
  assert.equal(line({ gone: true, read: [{ name: "a.md", gone: false }] }).includes("<button"), false);
  assert.equal(words(line({ refused: "models.example" })), "|Answered without the files of Shop: models.example may not read them.|");
  const many = Array.from({ length: 9 }, (_, i) => ({ name: `${i}.md`, gone: false }));
  assert.match(words(line({ read: many })), /\|3\.md\|\+5 more\|$/);
});

test("the top of a chat names its project", () => {
  const bar = (current: unknown): string =>
    words(draw(TopBar, { session: { id: "s2", title: "Ask", status: "finished", messages: [], actions: [], file_changes: [] }, tab: "chat", onTab: nothing, sidebarOpen: true, onOpenSidebar: nothing, chat: true, project: { current, projects: [SHOP, NOTES], onPick: nothing } }));
  assert.match(bar({ id: 1, name: "Shop" }), /\|Ask\|Shop\|/);
  assert.match(bar(null), /\|Ask\|No project\|/);
});
