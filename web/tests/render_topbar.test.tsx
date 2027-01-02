// The header of a session: its title, its folder and branch, and the tabs.
// Everything else has its place in the sidebar or in the message box.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { PathEntry } from "../src/components/FolderMenu";
import { TopBar } from "../src/components/TopBar";

const SESSION = { id: "s1", title: "Add vitest and fix slug.js", status: "active", messages: [], actions: [], file_changes: [] };

function topBar(props: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(TopBar, {
      session: SESSION,
      folderPath: "/work/slug-demo",
      home: "/work",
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
  assert.equal(words(html), "|Add vitest and fix slug.js|~|/slug-demo|/ main|Chat|Changes|Trajectory|");
  assert.match(html, /<h1><span class="title-text">Add vitest and fix slug\.js<\/span><\/h1>/);
  assert.match(html, /<span class="topbar__folder">.*aria-label="Folder: \/work\/slug-demo, \/ main" title="\/work\/slug-demo"/);
  assert.match(html, /id="tab-chat"[^>]*aria-selected="true"/);
  // Nothing but the folder and the tabs can be pressed.
  assert.equal(html.split("<button").length - 1, 4);
});

test("header: a running or waiting session looks the same", () => {
  assert.equal(topBar({ session: { ...SESSION, status: "finished" } }), topBar());
  assert.equal(/running|waiting|Stop|Settings|New session/.test(topBar()), false);
});

test("header: the branch, no git, and not known", () => {
  assert.match(words(topBar({ branch: "feat/x" })), /\|~\|\/slug-demo\|\/ feat\/x\|Chat/);
  assert.match(words(topBar({ branch: null })), /\|~\|\/slug-demo\|\/ no git\|Chat/);
  assert.match(words(topBar({ branch: undefined })), /\|~\|\/slug-demo\|Chat/);
  assert.equal(topBar({ folderPath: "", branch: "main" }).includes("topbar__folder"), false);
});

test("header: a long path keeps its last name apart, so only what is before it is cut", () => {
  const html = topBar({ folderPath: "/work/a/very/long/way/to/the/shop" });
  assert.match(html, /class="menu-button__lead">~\/a\/very\/long\/way\/to\/the<\/span><span class="menu-button__text">\/shop</);
  assert.match(words(topBar({ folderPath: "/srv/shop" })), /\|\/srv\|\/shop\|/, "outside the home folder it is whole");
});

test("header: a team shows the folder in the same way", () => {
  const html = topBar({ team: { name: "Shop team", general: false, noFolder: false, onOpen: () => undefined } });
  assert.match(html, /aria-label="Folder: \/work\/slug-demo, \/ main"/);
});

test("header: the way back to the general lead is there, also before the first message", () => {
  const lead = { name: "The boss", onOpen: () => undefined };
  assert.match(topBar({ lead }), /title="Back to the conversation with The boss"[\s\S]*General lead/);
  assert.match(topBar({ lead, session: null, sidebarOpen: true }), /General lead/);
  assert.doesNotMatch(topBar({}), /General lead/);
});

test("header: the menu of the folder has the whole path and copies it", () => {
  const html = renderToString(React.createElement(PathEntry, { path: "/work/slug-demo" }));
  assert.match(html, /<p class="menu__path">\/work\/slug-demo<\/p>/);
  assert.match(html, /role="menuitem".*Copy path/);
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
  assert.match(topBar({ connection: "reconnecting" }), /class="badge badge--warn"[^>]*>Connecting again</);
  assert.match(topBar({ connection: "offline" }), /class="badge badge--failed"[^>]*>No connection, the work goes on</);
});

test("header: the view of an agent has its name and a way back", () => {
  const html = topBar({ agentName: "repo-scan", onBackToLead: () => undefined });
  assert.equal(words(html), "|Back to chat|repo-scan|~|/slug-demo|/ main|Chat|Changes|Trajectory|");
  assert.equal(topBar({ agentName: null, onBackToLead: () => undefined }).includes("Back to chat"), false);
});

test("header: Home has no title and no tabs, only the way to a closed sidebar", () => {
  const draft = { ...SESSION, id: "draft", title: "New session" };
  for (const session of [null, draft]) {
    assert.equal(topBar({ session, folderPath: "" }), "");
    const closed = topBar({ session, folderPath: "", sidebarOpen: false });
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

test("header: a chat has no folder and no Changes, and no way into a folder", () => {
  assert.equal(words(topBar({ chat: true, folderPath: "", branch: undefined })), "|Add vitest and fix slug.js|Chat|Trajectory|");
});

test("header: with the sidebar closed, its button says what waits on the hidden side", () => {
  const html = topBar({ sidebarOpen: false, waiting: "Code: 1 session waits for you" });
  assert.match(html, /aria-label="Open the sidebar\. Code: 1 session waits for you"/);
  assert.match(html, /topbar__wait/);
  assert.equal(topBar({ sidebarOpen: false }).includes("topbar__wait"), false);
});
