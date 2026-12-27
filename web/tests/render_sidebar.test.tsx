// WEB-27 P1/P6/P5: sidebar shell state, project collapse/expand and brand mark.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { SideSwitch } from "../src/components/SideSwitch";
import { Sidebar } from "../src/components/Sidebar";
import { initialSidebarOpen, shellClass } from "../src/layout";
import { readWorkspaces, workspacesToProjects } from "../src/workspace";
import { renameSessionInWorkspaces, sidebarProjectsFor } from "../src/history";
import { BrandMark } from "../src/brand";
import { BootError } from "../src/components/StateViews";
import { App } from "../src/App";
import { readFileSync } from "node:fs";
import { call, probe } from "./probe";

function sidebar(props: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(Sidebar, {
      projects: [],
      side: "code",
      onSide: () => undefined,
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
      onOpenHome: () => undefined,
      onOpenUsage: () => undefined,
      onOpenSettings: () => undefined,
      page: null,
      ...props,
    } as never),
  );
}

function shell(width: number, stored: string | null): string {
  return renderToString(
    React.createElement(
      "div",
      { className: shellClass(initialSidebarOpen(width, stored)) },
      React.createElement("nav", { className: "sidebar", "aria-label": "Sessions" }, "sessions"),
    ),
  );
}

test("P1 the shell starts open above the breakpoint", () => {
  const html = shell(1200, null);
  assert.match(html, /shell--sidebar-open/);
  assert.equal(html.includes("shell--sidebar-collapsed"), false);
  assert.match(html, /<nav class="sidebar"/);
});

test("P1 the shell starts collapsed at/below the breakpoint", () => {
  const html = shell(800, "1");
  assert.match(html, /shell--sidebar-collapsed/);
  assert.equal(html.includes("shell--sidebar-open"), false);
});

const HOME = ["", "home", "demo"].join("/");
const ALPHA = `${HOME}/alpha`;
const BETA = `${HOME}/beta`;
const SESSIONS = [{ id: "s1", title: "Fix the retry", status: "finished" as const, age_ms: 10, updated_at: null }];
const PROJECTS = [
  {
    id: ALPHA,
    name: "alpha",
    workspace: ALPHA,
    label: "Alpha shop",
    hidden: true,
    sessions: SESSIONS,
  },
  { id: BETA, name: "beta", workspace: BETA, hidden: true, sessions: [] },
];

test("P6 a stored hidden project is always listed and never filtered", () => {
  const html = sidebar({ projects: PROJECTS });
  assert.match(html, /Alpha shop/);
  assert.match(html, /beta/);
  assert.match(html, /Fix the retry/);
});

test("P6 the project chevron collapses with aria state and keeps a selected marker", () => {
  const expanded = sidebar({ projects: PROJECTS, selectedId: "s1" });
  assert.match(expanded, /aria-expanded="true"/);
  assert.match(expanded, /aria-label="Collapse project Alpha shop"/);
  assert.match(expanded, /Fix the retry/);
  const collapsed = sidebar({ projects: PROJECTS, selectedId: "s1", collapsedProjects: new Set([ALPHA]) });
  assert.match(collapsed, /aria-expanded="false"/);
  assert.match(collapsed, /aria-label="Expand project Alpha shop"/);
  assert.equal(collapsed.includes("Fix the retry"), false);
  assert.match(collapsed, /project__selected-marker/);
  assert.match(collapsed, /Contains the selected session/);
  // Collapsed without the selected session shows no marker.
  const collapsedOther = sidebar({ projects: PROJECTS, selectedId: "s2", collapsedProjects: new Set([ALPHA]) });
  assert.equal(collapsedOther.includes("project__selected-marker"), false);
});

test("the sidebar has no Collapse all or Expand all actions", () => {
  const html = sidebar({ projects: PROJECTS });
  assert.equal(html.includes("Collapse all"), false);
  assert.equal(html.includes("Expand all"), false);
});

test("P6 the empty sidebar text distinguishes no sessions from no search match", () => {
  assert.match(sidebar(), /No sessions yet/);
  const searched = sidebar({ search: "nothing-matches" });
  assert.match(searched, /No sessions match (<!-- -->)?nothing-matches/);
  // A search over the filtered (App-level) list keeps the query in the text.
  const filtered = sidebar({ projects: [], search: "zzz" });
  assert.match(filtered, /No sessions match (<!-- -->)?zzz/);
});

test("Q15 the sidebar logo is the shared Konsolai K mark", () => {
  const html = sidebar();
  assert.match(html, /data-mark="konsolai-k"/);
  assert.match(html, /id="konsolai-k"/);
  const mark = renderToString(React.createElement(BrandMark, { title: "Konsolai", size: 22 }));
  assert.match(mark, /role="img"/);
  assert.match(mark, /aria-label="Konsolai"/);
  assert.match(mark, /data-mark="konsolai-k"/);
  const decorative = renderToString(React.createElement(BrandMark, {}));
  assert.match(decorative, /aria-hidden="true"/);
});

test("Q15 the boot and error screens carry the mark inside their own root", () => {
  // B moved the boot brand INSIDE StateViews: App no longer renders a wrapper.
  const booting = renderToString(React.createElement(App));
  assert.match(booting, /Loading Konsolai web/);
  assert.match(booting, /boot__brand/);
  assert.match(booting, /data-mark="konsolai-k"/);
  assert.equal(booting.includes("brand-screen"), false, "App must not render the old BootBrand wrapper");
  const failed = renderToString(React.createElement(BootError, { message: "offline", onRetry: () => undefined }));
  assert.match(failed, /role="alert"/);
  assert.match(failed, /boot__brand/);
  assert.match(failed, /data-mark="konsolai-k"/);
  assert.match(failed, /Konsolai web is unavailable/);
  // Q15: App must render only LoadingApp/BootError (no BootBrand wrapper/import).
  const appSource = readFileSync("src/App.tsx", "utf8");
  assert.equal(appSource.includes("BootBrand"), false, "App still imports/renders the old BootBrand wrapper");
});

test("Q1 a renamed session title appears from the workspace source", () => {
  const HOME = ["", "home", "demo"].join("/");
  const workspaceData = readWorkspaces({
    current: `${HOME}/alpha`,
    workspaces: [
      {
        path: `${HOME}/alpha`,
        name: "alpha",
        last_activity: "",
        current: true,
        sessions: [{ id: "s1", title: "Old title", status: "finished", age_ms: 1, updated_at: null }],
      },
    ],
  });
  const renamed = renameSessionInWorkspaces(workspaceData, "s1", "Renamed live");
  const projects = sidebarProjectsFor({ readyProjects: null, workspaceData: renamed, optimistic: null });
  const html = sidebar({ projects });
  assert.match(html, /Renamed live/);
  assert.equal(html.includes("Old title"), false);
});

test("Q2 the project rename form renders when opened and the new label shows after submit", () => {
  const opened = sidebar({ projects: PROJECTS, initialProjectRenamePath: ALPHA });
  assert.match(opened, /project__rename-form/);
  assert.match(opened, /aria-label="Save project name"/);
  assert.match(opened, /aria-label="Cancel project rename"/);
  assert.equal(opened.includes("project__rename-button"), false);
  // After the rename the (prefs-driven) label is what the project title shows.
  const renamed = sidebar({
    projects: [{ ...(PROJECTS[0] as Record<string, unknown>), label: "Renamed shop" }],
  });
  assert.match(renamed, /Renamed shop/);
  assert.equal(renamed.includes("Alpha shop"), false);
});

test("W30 a failed session row shows its last reason in the tooltip", () => {
  const project = {
    id: "1",
    name: "demo",
    sessions: [
      { id: "s1", title: "Failed session", status: "failed", age_ms: 1000, updated_at: null, last_reason: "the model server is unreachable" },
    ],
  };
  const html = sidebar({ projects: [project] });
  assert.match(html, /title="failed · the model server is unreachable"/);
});

// ---------------------------------------------------------------------------
// WEB-32 B7: the failed-session tooltip keeps the PERSISTED last_reason after
// a server restart. The render shows the stored field; the row shape below is
// the one the session store hands back after a restart (not a live error).
// Root cause note: the client workspaces reader (web/src/workspace.ts
// readSessionSummary, lines 6-24) does not copy last_reason yet, so sessions
// rebuilt from GET /api/workspaces lose it before Sidebar can render it.
// ---------------------------------------------------------------------------

test("WEB-32 B7 a failed session shows its persisted last_reason tooltip after a restart", () => {
  const persistedRow = {
    id: "sess-restarted",
    title: "Nightly build",
    status: "failed",
    age_ms: 60_000,
    updated_at: "2026-12-04T08:00:00Z",
    last_reason: "the model server is unreachable",
  };
  const html = sidebar({ projects: [{ id: "/tmp/shop", name: "shop", sessions: [persistedRow] }] } as never);
  assert.match(html, /title="failed · the model server is unreachable"/);
  assert.match(html, /glyph--bad/);
});


test("WEB-32 B7 a restarted server's workspaces payload keeps the failed tooltip", () => {
  // The payload GET /api/workspaces returns after a restart: the session row
  // carries the persisted last_reason from the store.
  const persisted = readWorkspaces({
    current: "/tmp/shop",
    workspaces: [
      {
        path: "/tmp/shop",
        name: "shop",
        last_activity: "2026-12-04T08:00:00Z",
        current: true,
        sessions: [
          { id: "s1", title: "Nightly build", status: "failed", age_ms: 60000, updated_at: "2026-12-04T08:00:00Z", last_reason: "the model server is unreachable", approval_mode: "ask", cwd: "/tmp/shop" },
        ],
      },
    ],
  });
  assert.equal(persisted?.workspaces[0]?.sessions[0]?.last_reason, "the model server is unreachable");
  assert.equal(persisted?.workspaces[0]?.sessions[0]?.approval_mode, "ask");
  assert.equal(persisted?.workspaces[0]?.sessions[0]?.cwd, "/tmp/shop");
  const projects = workspacesToProjects(persisted);
  const html = sidebar({ projects } as never);
  assert.match(html, /title="failed · the model server is unreachable"/);
});

test("a session that ended is first in its project, as the server lists it, and kept looks like finished", () => {
  const html = sidebar({ projects: [{ ...SHOP, sessions: [{ ...SHOP.sessions[1], title: "Just ended", age_ms: 0 }, ...SHOP.sessions, { id: "f", title: "It broke", status: "failed", age_ms: 9, updated_at: null }] }] });
  assert.equal(html.includes("sb-now"), false);
  assert.ok(html.indexOf("Just ended") < html.indexOf("Add the tests"));
  assert.equal(count(html, "glyph--dot"), 3);
  assert.equal(/Kept|Nothing kept/.test(html), false);
  // Failed keeps its mark, and it is said to a screen reader.
  assert.match(html, /<svg class="glyph glyph--bad sb-row__mark"[^>]*aria-label="failed"/);
});

test("0.7.1 A12 a project with no session yet is listed, with its empty line", () => {
  const response = readWorkspaces({
    current: "/work/launch",
    workspaces: [{ path: "/work/launch", name: "launch", last_activity: "2026-12-05T15:29:21Z", current: true, sessions: [] }],
  });
  const html = sidebar({ projects: workspacesToProjects(response) });
  assert.match(html, /class="project"/);
  assert.match(html, />launch</);
  assert.match(html, /No sessions in this project yet/);
  assert.equal(html.includes("No sessions yet<"), false);
});

// The rows of real projects come
// from the captured GET /api/workspaces answer.
function capturedProjects(): ReturnType<typeof workspacesToProjects> {
  const raw = JSON.parse(readFileSync("tests/fixtures/v071/workspaces.json", "utf8")) as unknown;
  return workspacesToProjects(readWorkspaces(raw));
}

test("sidebar: the logo and the name are one link to Home, with the toggle beside it", () => {
  const html = sidebar();
  const head = html.slice(html.indexOf('<div class="sb-brand">'), html.indexOf('<div class="sb-menu">'));
  assert.equal(count(head, "<a "), 1);
  const link = head.slice(head.indexOf("<a "), head.indexOf("</a>"));
  assert.match(link, /href="\/"/);
  assert.match(link, /aria-label="Konsolai, go to Home"/);
  assert.match(link, /data-mark="konsolai-k"/);
  assert.match(link, />Konsolai</);
  assert.match(head, /aria-label="Close the sidebar"/);
  // The logo has no state of its own.
  assert.equal(html.includes("data-attention"), false);
});

test("sidebar: New session and Search come first, and Search opens the field", () => {
  const closed = sidebar({ projects: capturedProjects() });
  const order = [">New session<", ">Search<", 'aria-label="Projects and sessions"'].map((part) => closed.indexOf(part));
  assert.ok(order.every((at, index) => at > (order[index - 1] ?? 0)), `order: ${order.join(", ")}`);
  assert.match(closed, />(Ctrl |\u2318)N</);
  assert.match(closed, />(Ctrl |\u2318)K</);
  assert.match(closed, /aria-label="Search sessions" aria-expanded="false"/);
  assert.equal(closed.includes("Open folder"), false, "the folder is chosen in the message box");
  assert.equal(closed.includes('id="session-search"'), false);
  assert.match(sidebar({ projects: capturedProjects(), searchOpen: true }), /id="session-search"/);
  // A query keeps the field open even when the toggle state is closed.
  assert.match(sidebar({ projects: capturedProjects(), search: "bulk", searchOpen: false }), /id="session-search"/);
});

test("sidebar: one entry is the current one, a page or a session", () => {
  const current = (page: string | null): readonly string[] =>
    [...sidebar({ projects: [SHOP], selectedId: "b", page }).matchAll(/aria-current="page"[^>]*>.*?<\/button>/g)].map((match) => match[0].replace(/^[^>]*>/, "").replace(/<[^>]+>/g, "|").replace(/\|+/g, "|"));
  assert.deepEqual(current(null), ["|Explain the retry|"]);
  assert.match(current("home").join(), /^\|New session\|[^,]*$/);
  assert.deepEqual(current("usage"), ["|Consumption|"]);
  assert.deepEqual(current("settings"), ["|Settings|"]);
});

test("sidebar: projects are folder rows, and a session is its title", () => {
  const html = sidebar({ projects: capturedProjects(), selectedId: "75568a96-9a88-4e87-8b81-a1787ec6e286" });
  assert.match(html, /class="project__name">projy</);
  assert.match(html, /project__icon--open/);
  assert.match(html, /title="finished · 31m ago"/);
  assert.equal(html.includes(">31m<"), false, "the age is only under the pointer");
  // A finished row has the quiet mark; only rows that need attention stand out.
  assert.match(html, /glyph--dot/);
  assert.equal(/glyph--(bad|warn|run|ok)/.test(html), false);
  const collapsed = sidebar({ projects: capturedProjects(), collapsedProjects: new Set(["/work/projy"]) });
  assert.equal(collapsed.includes("bulk: scaffold the routes"), false);
  assert.match(collapsed, /aria-label="Expand project projy"/);
});

// ---- "Now" ------------------------------------------------------------------

const SHOP = {
  id: "/work/shop",
  name: "shop",
  workspace: "/work/shop",
  sessions: [
    { id: "a", title: "Add the tests", status: "active", age_ms: 0, updated_at: null },
    { id: "b", title: "Explain the retry", status: "finished", age_ms: 3_600_000, updated_at: null },
  ],
};

function turn(sessionId: string, more: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    turnId: `turn-${sessionId}`,
    sessionId,
    workspace: "/work/shop",
    model: "main",
    phase: "thinking",
    tokens: null,
    elapsedMs: 0,
    waitingForAnswer: false,
    pendingQuestion: null,
    stopping: false,
    tools: [],
    ...more,
  };
}

function asks(kind: string, more: Record<string, unknown> = {}): Record<string, unknown> {
  return turn("a", { waitingForAnswer: true, pendingQuestion: { question_id: "q", kind, title: "", detail: "", choices: [], ...more } });
}

/** The part of the page between two headings: "Now", or everything after it. */
function parts(html: string): { readonly now: string; readonly rest: string } {
  const start = html.indexOf('<section class="sb-now"');
  if (start < 0) {
    return { now: "", rest: html };
  }
  const end = html.indexOf("</section>", start);
  return { now: html.slice(start, end), rest: html.slice(end) };
}

const count = (html: string, text: string): number => html.split(text).length - 1;

test("now: every question says in the warn color what it waits for", () => {
  const cases: readonly (readonly [Record<string, unknown>, string])[] = [
    [asks("keep_files"), "Waits for your yes"],
    [asks("host_command", { access: { command: "npm i", network: true } }), "Asks for the network"],
    [asks("plan_approval"), "Asks about the plan"],
    [turn("a", { waitingForAnswer: true }), "Waits for your answer"],
  ];
  for (const [view, text] of cases) {
    const { now, rest } = parts(sidebar({ projects: [SHOP], runningViews: [view] }));
    assert.ok(now.includes(`<span class="sb-row__text sb-row__text--waiting">${text}</span>`), `${text}: ${now}`);
    assert.match(now, /glyph--warn/);
    assert.equal(now.includes("glyph--run"), false);
    assert.equal(rest.includes("Add the tests"), false, "the session is not listed a second time");
    assert.match(rest, /Explain the retry/);
  }
});

test("now: a running turn says Working, without its tool, phase or project", () => {
  const { now } = parts(sidebar({ projects: [SHOP], runningViews: [turn("a", { tools: [{ id: "c", tool: "run_command", summary: "run: make lint", output: "" }] })] }));
  assert.match(now, /<span class="sb-row__text">Working<\/span>/);
  assert.match(now, /glyph--run/);
  assert.equal(/make lint|run_command|Thinking/i.test(now), false);
  // The project is only under the pointer.
  assert.match(now, /title="shop"/);
  assert.equal(now.includes(">shop<"), false);
});

test("now: a turn that stops says so and cannot be stopped again", () => {
  const { now } = parts(sidebar({ projects: [SHOP], runningViews: [turn("a", { stopping: true })], onStopTurn: () => undefined }));
  assert.match(now, />Stopping</);
  assert.match(now, /aria-label="Stop the turn in Add the tests"[^>]*disabled=""/);
});

test("now: no heading when nothing waits and nothing runs", () => {
  assert.equal(sidebar({ projects: [SHOP] }).includes("sb-now"), false);
});

test("now: waiting stands before running, under a heading without a button", () => {
  const { now } = parts(sidebar({ projects: [SHOP], runningViews: [turn("b"), asks("plan_approval")] }));
  assert.ok(now.indexOf("Add the tests") < now.indexOf("Explain the retry"));
  assert.match(now, /<h2 class="sb-now__title">Now<\/h2><ul/);
});

test("now: a project whose sessions all stand above has no empty heading", () => {
  const one = { ...SHOP, sessions: [SHOP.sessions[0]] };
  const html = sidebar({ projects: [one], runningViews: [turn("a")] });
  assert.equal(html.includes("project__name"), false);
  assert.equal(html.includes("No sessions in this project yet"), false);
  assert.equal(html.includes("No sessions yet"), false);
  // With another project inside it, it stays above that one.
  const nested = { ...SHOP, id: "/work/site", name: "site", workspace: "/work/site", depth: 1, sessions: [SHOP.sessions[1]] };
  assert.match(sidebar({ projects: [one, nested], runningViews: [turn("a")] }), /project__name">shop<.*project__name">site</);
});

test("now: a row keeps Stop, Rename, Delete, the rename form and the selection", () => {
  // The open session has its Stop in the message box.
  const actions = { onStopTurn: () => undefined, onRenameSession: () => undefined, onDeleteSession: () => undefined };
  const { now, rest } = parts(sidebar({ projects: [SHOP], runningViews: [turn("a")], selectedId: "a", ...actions }));
  for (const label of ["Rename Add the tests", "Delete Add the tests"]) {
    assert.equal(count(now, `aria-label="${label}"`), 1);
  }
  assert.equal(now.includes("Stop the turn"), false);
  assert.equal(count(parts(sidebar({ projects: [SHOP], runningViews: [turn("a")], selectedId: "b", ...actions })).now, 'aria-label="Stop the turn in Add the tests"'), 1);
  assert.match(now, /aria-current="page"/);
  assert.equal(rest.includes('aria-current="page"'), false);
  assert.equal(rest.includes("Stop the turn"), false);
  const renaming = sidebar({ projects: [SHOP], runningViews: [turn("a")], renameId: "a", renameValue: "Better", ...actions });
  assert.equal(count(renaming, 'aria-label="Save session name"'), 1);
  assert.match(parts(renaming).now, /value="Better"/);
});

test("now: a session that the list does not have can be opened and stopped, not renamed", () => {
  const html = sidebar({ projects: [], runningViews: [turn("x")], onStopTurn: () => undefined, onRenameSession: () => undefined, onDeleteSession: () => undefined });
  assert.match(html, /aria-label="Stop the turn in Session in shop"/);
  assert.equal(html.includes('aria-label="Rename'), false);
  assert.equal(html.includes('aria-label="Delete'), false);
  assert.equal(html.includes("No sessions yet"), false);
});

test("now: a collapsed project hides its other sessions, not what runs", () => {
  const html = sidebar({ projects: [SHOP], runningViews: [turn("a")], collapsedProjects: new Set(["/work/shop"]) });
  assert.match(parts(html).now, /Add the tests/);
  assert.equal(html.includes("Explain the retry"), false);
});

test("a long title takes two lines, and the header one", () => {
  const title = "A very long session title ".repeat(6).trim();
  const html = sidebar({ projects: [{ ...SHOP, sessions: [{ ...SHOP.sessions[0], title }] }] });
  assert.ok(html.includes(`<span class="title-text">${title}</span>`), "whole before it is measured");
  const clamp = (file: string, selector: string): string => new RegExp(`\\n${selector} \\{([^}]*)\\}`).exec(readFileSync(file, "utf8"))?.[1] ?? "";
  const row = clamp("src/styles/sidebar.css", "\\.sb-row__title \\.title-text");
  assert.match(row, /-webkit-line-clamp: 2;/);
  assert.match(row, /overflow-wrap: anywhere;/);
  assert.equal(/word-break|nowrap/.test(row), false);
  assert.match(clamp("src/styles/app.css", "\\.topbar__heading \\.title-text"), /-webkit-line-clamp: 1;/);
});

test("the row actions stay in the Tab order and show on touch screens", () => {
  const css = readFileSync("src/styles/sidebar.css", "utf8");
  const hidden = /\n\.sb-row__actions \{([^}]*)\}/.exec(css)?.[1] ?? "";
  assert.match(hidden, /opacity: 0;/);
  assert.equal(/display: none|visibility: hidden/.test(hidden), false);
  assert.match(css, /\.sb-row:focus-within \.sb-row__actions/);
  const touch = css.slice(css.indexOf("@media (hover: none)"));
  assert.match(touch, /\.sb-row__actions[^{]*\{[^}]*opacity: 1;/);
  assert.match(touch, /\.project__rename-button[^{]*\{[^}]*opacity: 1;/);
});

// ---- the bottom -------------------------------------------------------------

test("bottom: Consumption and Settings, and nothing else", () => {
  const html = sidebar({ projects: capturedProjects() });
  const foot = html.slice(html.indexOf("<footer"));
  assert.ok(html.indexOf("<footer") > html.indexOf("bulk: scaffold the routes"));
  assert.equal(foot.replace(/<[^>]+>/g, "|").replace(/\|+/g, "|"), "|Consumption|Settings|");
  assert.equal(count(foot, "<button"), 2);
});

// ---- the two sides ----------------------------------------------------------

const DAY = 86_400_000;
const NOON = new Date(2026, 11, 9, 12, 0, 0).getTime();

function chatRow(id: string, title: string, ago: number) {
  return { id, title, status: "finished", age_ms: ago, updated_at: new Date(NOON - ago).toISOString(), kind: "chat" };
}

const CHATS = {
  id: "chats", name: "Chats", chats: true,
  sessions: [chatRow("c1", "Names for a calendar app", 1000), chatRow("c2", "Compare Bun and Node", DAY), chatRow("c3", "Explain RAG", 5 * DAY)],
};

const text = (html: string): string => html.replaceAll("<!-- -->", "").replace(/<[^>]+>/g, "|").replace(/\|+/g, "|");

test("sides: Chat has the chats by day and New chat, and no folder", () => {
  const html = sidebar({ projects: [CHATS, SHOP], side: "chat", today: NOON, onRenameSession: () => undefined, onDeleteSession: () => undefined });
  assert.match(text(html), /\|New chat\|/);
  assert.match(text(html), /\|Today\|Names for a calendar app\|Yesterday\|Compare Bun and Node\|Earlier\|Explain RAG\|/);
  assert.equal(html.includes(">shop<"), false);
  assert.match(html, /aria-label="Rename[^"]*Explain RAG/);
  assert.match(html, /aria-label="Delete[^"]*Explain RAG/);
});

test("sides: Code has Now and the folders and New session, and no chat", () => {
  const html = sidebar({ projects: [CHATS, SHOP], runningViews: [turn("a"), turn("c1")], today: NOON });
  assert.match(text(html), /\|New session\|/);
  assert.match(html, />shop</);
  assert.equal(/Names for a calendar app|Compare Bun|Today/.test(html), false);
});

test("sides: a chat that runs or waits says so in its day", () => {
  const html = sidebar({ projects: [CHATS, SHOP], side: "chat", runningViews: [turn("c1"), turn("a")], today: NOON });
  assert.match(text(html), /\|Today\|Names for a calendar app\|Working\|Yesterday\|/);
  assert.equal(html.includes('aria-label="Now"'), false);
});

test("sides: an empty side says so", () => {
  assert.match(sidebar({ projects: [SHOP], side: "chat" }), /No chats yet/);
  assert.match(sidebar({ projects: [CHATS] }), /No sessions yet/);
});

test("sides: a search shows both kinds, each with the icon of its side", () => {
  for (const side of ["chat", "code"]) {
    const html = sidebar({ projects: [CHATS, SHOP], side, search: "a", today: NOON });
    assert.equal(count(html, 'role="img" aria-label="Chat"'), CHATS.sessions.length, side);
    assert.equal(count(html, 'role="img" aria-label="Code"'), SHOP.sessions.length, side);
    const chatFirst = html.indexOf("Names for a calendar app") < html.indexOf(">shop<");
    assert.equal(chatFirst, side === "chat", "the shown side comes first");
  }
  assert.equal(count(sidebar({ projects: [CHATS, SHOP], today: NOON }), 'role="img" aria-label="Code"'), 0);
});

// ---- the switch -------------------------------------------------------------

function sideSwitch(more: Record<string, unknown> = {}): string {
  return renderToString(React.createElement(SideSwitch, { side: "code", waiting: { chat: 0, code: 0 }, onSide: () => undefined, ...more } as never)).replaceAll("<!-- -->", "");
}

test("switch: it stands between the logo and New session", () => {
  const html = sidebar();
  assert.ok(html.indexOf("sb-brand__close") < html.indexOf('role="radiogroup"'));
  assert.ok(html.indexOf('role="radiogroup"') < html.indexOf("New session"));
});

test("switch: a radio group; one side is chosen, and only that one is in the Tab order", () => {
  const html = sideSwitch();
  assert.match(html, /role="radio"[^>]*aria-checked="false"[^>]*aria-label="Chat"[^>]*title="Chat"[^>]*tabindex="-1"/i);
  assert.match(html, /role="radio"[^>]*aria-checked="true"[^>]*aria-label="Code"[^>]*tabindex="0"/i);
  assert.equal(count(html, "title="), 1, "only the side without a visible name has a tooltip");
  const css = readFileSync("src/styles/sidebar.css", "utf8");
  assert.match(/\n\.side-switch__side \{([^}]*)\}/.exec(css)?.[1] ?? "", /height: 36px;/);
});

test("switch: a session that waits on the hidden side has a mark and is in the name", () => {
  assert.match(sideSwitch({ side: "chat", waiting: { chat: 0, code: 1 } }), /aria-label="Code, 1 session waits for you"/);
  assert.match(sideSwitch({ side: "chat", waiting: { chat: 3, code: 2 } }), /aria-label="Code, 2 sessions wait for you"/);
  assert.match(sideSwitch({ waiting: { chat: 1, code: 0 } }), /aria-label="Chat, 1 chat waits for you"/);
  assert.equal(count(sideSwitch({ side: "chat", waiting: { chat: 3, code: 2 } }), "side-switch__wait"), 1, "the shown side has its own rows for that");
  assert.equal(sideSwitch({ waiting: { chat: 0, code: 2 } }).includes("side-switch__wait"), false);
});

test("switch: a click and every arrow go to the other side; the chosen one does nothing", () => {
  const picked: string[] = [];
  probe(SideSwitch, { side: "code", waiting: { chat: 0, code: 0 }, onSide: (side: string) => picked.push(side) } as never, (elements) => {
    const radios = elements.filter((element) => element.props["role"] === "radio");
    call(radios[0], "onClick");
    call(radios[1], "onClick");
    const group = elements.find((element) => element.props["role"] === "radiogroup");
    for (const key of ["ArrowLeft", "ArrowRight", "Tab"]) {
      call(group, "onKeyDown", { key, preventDefault: () => undefined });
    }
  });
  assert.deepEqual(picked, ["chat", "chat", "chat"]);
});

test("switch: every motion needs a change of the side, and none runs with less motion", () => {
  const css = readFileSync("src/styles/sidebar.css", "utf8");
  const start = css.indexOf("@media (prefers-reduced-motion: no-preference) {");
  const moving = css.slice(start, css.indexOf("\n}\n", start));
  const rest = css.slice(0, start) + css.slice(start + moving.length).replace(/@keyframes[\s\S]*?\n\}\n/g, "");
  assert.equal(/animation:|transition:/.test(rest), false);
  for (const rule of moving.matchAll(/\n  ([^{}@]+)\{[^}]*(?:animation|transition)/g)) {
    assert.ok((rule[1] ?? "").trim().replace(/\/\*[\s\S]*?\*\//g, "").trim().startsWith(".shell--moves "), rule[1]);
  }
});
