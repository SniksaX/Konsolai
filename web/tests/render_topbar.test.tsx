// The header of a session: its title, its folder and branch, and the tabs.
// Everything else has its place in the sidebar or in the message box.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { MenuButton } from "../src/components/Menu";
import { TopBar } from "../src/components/TopBar";
import { OTHER_FOLDER } from "../src/composer";
import { call, elementsOf } from "./probe";

const SESSION = { id: "s1", title: "Add vitest and fix slug.js", status: "active", messages: [], actions: [], file_changes: [] };

function topBar(props: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(TopBar, {
      session: SESSION,
      folder: "slug-demo",
      folderPath: "/work/slug-demo",
      branch: "main",
      tab: "chat",
      onTab: () => undefined,
      changeCount: 0,
      sidebarOpen: true,
      onOpenSidebar: () => undefined,
      connection: null,
      ...props,
    } as never),
  );
}

/** The words of the header, in order. */
function words(html: string): string {
  return html.replace(/<!-- -->/g, "").replace(/<[^>]+>/g, "|").replace(/\|+/g, "|");
}

test("header: the title, the folder with its branch, and three tabs", () => {
  const html = topBar();
  assert.equal(words(html), "|Add vitest and fix slug.js|slug-demo / main|Chat|Changes|Trajectory|");
  assert.match(html, /<h1><span class="title-text">Add vitest and fix slug\.js<\/span><\/h1>/);
  assert.match(html, /class="topbar__folder" title="\/work\/slug-demo"/);
  assert.match(html, /id="tab-chat"[^>]*aria-selected="true"/);
  // Nothing but the tabs can be pressed.
  assert.equal(html.split("<button").length - 1, 3);
});

test("header: a running or waiting session looks the same", () => {
  assert.equal(topBar({ session: { ...SESSION, status: "finished" } }), topBar());
  assert.equal(/running|waiting|Stop|Settings|New session/.test(topBar()), false);
});

test("header: the branch, no git, and not known", () => {
  assert.match(topBar({ branch: "feat/x" }), />slug-demo \/ feat\/x</);
  assert.match(topBar({ branch: null }), />slug-demo \/ no git</);
  assert.match(topBar({ branch: undefined }), />slug-demo</);
  assert.equal(topBar({ folder: "", branch: "main" }).includes("topbar__folder"), false);
});

test("header: the number of changed files stands on its tab, only above 0", () => {
  assert.match(topBar({ changeCount: 3 }), /<span>Changes<\/span><span class="tab__count">3<\/span>/);
  assert.equal(topBar({ changeCount: 0 }).includes("tab__count"), false);
});

test("header: the button for the sidebar is there only while it is closed", () => {
  assert.equal(topBar().includes("the sidebar"), false);
  assert.match(topBar({ sidebarOpen: false }), /<button[^>]*aria-label="Open the sidebar"/);
});

test("header: the connection is shown only when there is trouble", () => {
  assert.equal(topBar().includes("badge"), false);
  assert.match(topBar({ connection: "reconnecting" }), /class="badge badge--warn"[^>]*>reconnecting</);
  assert.match(topBar({ connection: "offline" }), /class="badge badge--failed"[^>]*>offline</);
});

test("header: the view of an agent has its name and a way back", () => {
  const html = topBar({ agentName: "repo-scan", onBackToLead: () => undefined });
  assert.equal(words(html), "|Back to chat|repo-scan|slug-demo / main|Chat|Changes|Trajectory|");
  assert.equal(topBar({ agentName: null, onBackToLead: () => undefined }).includes("Back to chat"), false);
});

test("header: Home has no title and no tabs, only the way to a closed sidebar", () => {
  const draft = { ...SESSION, id: "draft", title: "New session" };
  for (const session of [null, draft]) {
    assert.equal(topBar({ session, folder: "" }), "");
    const closed = topBar({ session, folder: "", sidebarOpen: false });
    assert.match(closed, /aria-label="Open the sidebar"/);
    assert.equal(/<h1|role="tab"/.test(closed), false);
    // The first message is the title until the server has the session.
    assert.match(topBar({ session, titleOverride: "Fix the retry first" }), /<h1><span class="title-text">Fix the retry first</);
  }
});

test("header: a title that is no text", () => {
  assert.match(topBar({ session: { title: 7, status: "active" } }), /Untitled session/);
});

test("header: the title is cut after a word again when its room or its font changes", () => {
  const source = readFileSync("src/components/TitleText.tsx", "utf8");
  // The page draws with another font until its own has arrived. Cut with that
  // one only, the title can end in the middle of a word.
  assert.match(source, /document\.fonts\.addEventListener\("loadingdone", cut\)/);
  assert.match(source, /document\.fonts\.removeEventListener\("loadingdone", cut\)/);
  assert.match(source, /observer\.observe\(around\)/);
});

test("header: a chat has no folder and no Changes, but Open in a folder", () => {
  const picked: string[] = [];
  const openIn = { recent: [{ name: "shop", path: "/work/shop" }], disabled: false, onPick: (path: string) => picked.push(path), onBrowse: () => picked.push("browse") };
  const chat = { chat: true, folder: "", branch: undefined, openIn };
  assert.equal(words(topBar(chat)), "|Add vitest and fix slug.js|Chat|Trajectory|Open in a folder|");
  const menu = elementsOf(TopBar({ session: SESSION, tab: "chat", onTab: () => undefined, sidebarOpen: true, onOpenSidebar: () => undefined, ...chat } as never)).find((element) => element.type === MenuButton);
  assert.deepEqual((menu?.props["choices"] as { value: string }[]).map((choice) => choice.value), ["/work/shop", OTHER_FOLDER]);
  call(menu, "onPick", "/work/shop");
  call(menu, "onPick", OTHER_FOLDER);
  assert.deepEqual(picked, ["/work/shop", "browse"]);
  assert.match(topBar({ ...chat, openIn: { ...openIn, disabled: true } }), /<button[^>]*disabled=""[^>]*>(?:(?!<\/button>).)*Open in a folder/);
  assert.equal(topBar().includes("Open in a folder"), false);
});
