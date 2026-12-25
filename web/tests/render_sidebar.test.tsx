// WEB-27 P1/P6/P5: sidebar shell state, project collapse/expand and brand mark.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { Sidebar } from "../src/components/Sidebar";
import { initialSidebarOpen, shellClass } from "../src/layout";
import { readWorkspaces, workspacesToProjects } from "../src/workspace";
import { renameSessionInWorkspaces, sidebarProjectsFor } from "../src/history";
import { BrandMark } from "../src/brand";
import { BootError } from "../src/components/StateViews";
import { App } from "../src/App";
import { readFileSync } from "node:fs";

const BOOTSTRAP = { version: "test", capabilities: { trajectory: true, files: true } } as never;

function sidebar(props: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [],
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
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

test("sidebar: New session, Search and Open folder come first, and Search opens the field", () => {
  const closed = sidebar({ projects: capturedProjects(), onOpenFolder: () => undefined });
  const order = [">New session<", ">Search<", ">Open folder<", 'aria-label="Projects and sessions"'].map((part) => closed.indexOf(part));
  assert.ok(order.every((at, index) => at > (order[index - 1] ?? 0)), `order: ${order.join(", ")}`);
  assert.match(closed, />(Ctrl |\u2318)N</);
  assert.match(closed, />(Ctrl |\u2318)K</);
  assert.match(closed, /aria-label="Search sessions" aria-expanded="false"/);
  assert.match(closed, /aria-label="Open folder"/);
  assert.equal(closed.includes('id="session-search"'), false);
  assert.match(sidebar({ projects: capturedProjects(), searchOpen: true }), /id="session-search"/);
  // A query keeps the field open even when the toggle state is closed.
  assert.match(sidebar({ projects: capturedProjects(), search: "bulk", searchOpen: false }), /id="session-search"/);
});

test("sidebar: projects are folder rows and sessions show a compact age", () => {
  const html = sidebar({ projects: capturedProjects(), selectedId: "75568a96-9a88-4e87-8b81-a1787ec6e286" });
  assert.match(html, /class="project__name">projy</);
  assert.match(html, /project__icon--open/);
  assert.match(html, /class="session-item__age">31m</);
  assert.match(html, /title="finished · 31m ago"/);
  // A finished row has the quiet mark; only rows that need attention stand out.
  assert.match(html, /glyph--dot/);
  assert.equal(/glyph--(bad|warn|run|ok)/.test(html), false);
  assert.equal(html.includes("status-dot"), false);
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
  const files = ["a.js", "b.js", "c.js"].map((path) => ({ path, kind: "new", added: 1, removed: 0 }));
  const cases: readonly (readonly [Record<string, unknown>, string])[] = [
    [asks("keep_files", { review: { added: 3, removed: 0, packages: 0, files } }), "3 files wait for your yes"],
    [asks("keep_files"), "Changes wait for your yes"],
    [asks("host_command", { access: { command: "npm i", network: true } }), "Asks for the network"],
    [asks("host_command", { access: { command: "make", host: true } }), "Asks to run a command outside the sandbox"],
    [asks("host_command"), "Asks about a command"],
    [asks("plan_approval"), "Plan ready for you"],
    [asks("clarify"), "Asks what you mean"],
    [asks("remote_host", { title: "Use this host?" }), "Use this host?"],
    [turn("a", { waitingForAnswer: true }), "Waits for your answer"],
  ];
  for (const [view, text] of cases) {
    const { now, rest } = parts(sidebar({ projects: [SHOP], runningViews: [view] }));
    assert.ok(now.includes(`<span class="sb-row__text sb-row__text--waiting">${text}</span>`), `${text}: ${now}`);
    assert.match(now, /glyph--warn/);
    assert.equal(now.includes("glyph--run"), false);
    assert.match(now, /<span class="sr-only">waiting for you<\/span>/);
    assert.equal(rest.includes("Add the tests"), false, "the session is not listed a second time");
    assert.match(rest, /Explain the retry/);
  }
});

test("now: a running turn names its tool or its phase, and its project", () => {
  const withTool = parts(sidebar({ projects: [SHOP], runningViews: [turn("a", { tools: [{ id: "c", tool: "run_command", summary: "run: make lint", output: "" }] })] })).now;
  assert.match(withTool, /<span class="sb-row__text">Running make lint<\/span>/);
  assert.match(withTool, /glyph--run/);
  assert.match(withTool, /<span class="sr-only">running<\/span>/);
  assert.match(withTool, /<span class="sb-row__folder">shop<\/span>/);
  assert.match(withTool, /title="Running make lint · shop · now"/);
  assert.match(parts(sidebar({ projects: [SHOP], runningViews: [turn("a")] })).now, />Thinking</);
});

test("now: a turn that ended in this page keeps its row with the result", () => {
  const { now, rest } = parts(sidebar({ projects: [SHOP], keptSessions: { b: "Kept, 3 files" } }));
  assert.match(now, /Explain the retry/);
  assert.match(now, /glyph--ok/);
  assert.match(now, />Kept, 3 files</);
  assert.equal(now.includes("Details"), false, "nothing runs, so there is nothing to open");
  assert.equal(rest.includes("Explain the retry"), false);
  assert.match(parts(sidebar({ projects: [SHOP], keptSessions: { b: "Nothing kept" } })).now, />Nothing kept</);
});

test("now: no heading when nothing runs and nothing ended", () => {
  assert.equal(sidebar({ projects: [SHOP] }).includes("sb-now"), false);
});

test("now: waiting stands before running, and the heading opens the details", () => {
  const views = [turn("b"), asks("plan_approval")];
  const html = sidebar({ projects: [SHOP], runningViews: views, onToggleRunningPanel: () => undefined });
  const { now } = parts(html);
  assert.ok(now.indexOf("Add the tests") < now.indexOf("Explain the retry"));
  assert.match(now, /aria-expanded="false" aria-controls="details-panel"/);
  assert.match(now, />Running (<!-- -->)?2</);
  assert.match(now, /Details<\/button>/);
  assert.match(sidebar({ projects: [SHOP], runningViews: views, runningPanelOpen: true }), /aria-expanded="true" aria-controls="details-panel"/);
});

test("now: a project whose sessions all stand above says so and stays", () => {
  const one = { ...SHOP, sessions: [SHOP.sessions[0]] };
  const html = parts(sidebar({ projects: [one], runningViews: [turn("a")] })).rest;
  assert.match(html, /class="project__name">shop</);
  assert.match(html, /Its session is under Now\./);
  assert.equal(html.includes("No sessions in this project yet"), false);
  assert.match(sidebar({ projects: [SHOP], runningViews: [turn("a"), turn("b")] }), /Its sessions are under Now\./);
});

test("now: a row keeps Stop, Rename, Delete, the rename form and the selection", () => {
  const actions = { onStopTurn: () => undefined, onRenameSession: () => undefined, onDeleteSession: () => undefined };
  const { now, rest } = parts(sidebar({ projects: [SHOP], runningViews: [turn("a")], selectedId: "a", ...actions }));
  for (const label of ["Stop the turn in Add the tests", "Rename Add the tests", "Delete Add the tests"]) {
    assert.equal(count(now, `aria-label="${label}"`), 1);
  }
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

test("a long title and a long text stay whole in the page; only the style cuts them", () => {
  const title = "A very long session title ".repeat(6).trim();
  const command = "go test ./internal/some/long/path ".repeat(6).trim();
  const project = { ...SHOP, sessions: [{ ...SHOP.sessions[0], title }, { ...SHOP.sessions[1], title: `${title} two` }] };
  const html = sidebar({ projects: [project], runningViews: [turn("a", { tools: [{ id: "c", tool: "run_command", summary: `run: ${command}`, output: "" }] })] });
  assert.ok(html.includes(`<span class="sb-row__title">${title}</span>`));
  assert.ok(html.includes(`<span class="sb-row__title">${title} two</span>`));
  assert.ok(html.includes(`>Running ${command}</span>`));
  const css = readFileSync("src/styles/sidebar.css", "utf8");
  for (const name of ["sb-row__title", "sb-row__text", "sb-row__folder", "project__name", "sb-foot__name--model"]) {
    assert.match(css, new RegExp(`\\n\\.${name} \\{[^}]*text-overflow: ellipsis;`), name);
  }
});

test("the row actions stay in the Tab order and show on touch screens", () => {
  const css = readFileSync("src/styles/sidebar.css", "utf8");
  const hidden = /\n\.sb-row__actions \{([^}]*)\}/.exec(css)?.[1] ?? "";
  assert.match(hidden, /opacity: 0;/);
  assert.equal(/display: none|visibility: hidden/.test(hidden), false);
  assert.match(css, /\.sb-row:focus-within \.sb-row__actions/);
  const touch = css.slice(css.indexOf("@media (hover: none)"));
  assert.match(touch, /\.sb-row__actions[^{]*\{[^}]*opacity: 1;/);
  assert.match(touch, /\.project__rename-button \{[^}]*opacity: 1;/);
});

// ---- the bottom -------------------------------------------------------------

/** The bottom of the sidebar as text. */
function bottom(props: Record<string, unknown>): { readonly html: string; readonly text: string } {
  const page = sidebar(props);
  const html = page.slice(page.indexOf("<footer"));
  return { html, text: html.replace(/<[^>]+>/g, "|").replace(/\|+/g, "|") };
}

test("bottom: the sandbox says on only when the server says so", () => {
  const on = bottom({ sandboxOn: true });
  assert.match(on.html, /glyph--sealed/);
  assert.match(on.text, /\|Sandbox on\|Commands run in a sealed copy\|/);
  const off = bottom({ sandboxText: "no sandbox" });
  assert.match(off.html, /glyph--warn/);
  assert.match(off.text, /\|No sandbox\|Commands run on your machine\|/);
  const container = bottom({ sandboxText: "container, no inner sandbox" });
  assert.match(container.html, /glyph--warn/);
  assert.match(container.text, /\|Container, no inner sandbox\|The container is the only wall\|/);
  const unknown = bottom({});
  assert.match(unknown.html, /glyph--dot/);
  assert.match(unknown.text, /\|Checking the sandbox\|/);
  assert.equal(/sealed copy|your machine/.test(unknown.text), false, "no promise before the server answers");
  // A warning wins, whatever else the server says.
  assert.match(bottom({ sandboxText: "no sandbox", sandboxOn: true }).text, /\|No sandbox\|/);
});

test("bottom: the first configured model with its place and state", () => {
  const model = (status: string, remote: boolean) => ({ name: "main", model: "qwen-coder", remote, status });
  const cases: readonly (readonly [string, boolean, string, string])[] = [
    ["online", true, "remote, online", "online"],
    ["up", false, "local, online", "online"],
    ["checking", false, "local, checking", "checking"],
    ["degraded", true, "remote, degraded", "degraded"],
    ["offline", false, "local, offline", "offline"],
  ];
  for (const [status, remote, text, dot] of cases) {
    const { html, text: words } = bottom({ models: [model(status, remote), { name: "fast", model: "other", remote, status: "online" }] });
    assert.ok(words.includes(`|qwen-coder|${text}|`), words);
    assert.ok(html.includes(`sb-foot__dot--${dot}"`), html);
    assert.equal(words.includes("other"), false);
  }
  const unknown = bottom({ models: [model("unknown", false)] });
  assert.match(unknown.text, /\|local, unknown\|/);
  assert.match(unknown.html, /class="sb-foot__dot"/);
});

test("bottom: no model", () => {
  assert.match(bottom({ models: [] }).text, /\|No model configured\|/);
  // Without a list nothing is claimed.
  const none = bottom({ onOpenSettings: () => undefined });
  assert.equal(/No model|online|offline/.test(none.text), false);
  assert.match(none.html, /aria-label="Settings"/);
});

test("bottom: Clear history, the sandbox, the model and Settings, below the list", () => {
  const html = sidebar({
    projects: capturedProjects(),
    models: [{ name: "main", model: "qwen-coder", remote: false, status: "online" }],
    sandboxOn: true,
    onOpenSettings: () => undefined,
    onClearHistory: () => undefined,
  });
  const order = ["bulk: scaffold the routes", "Clear history…", "Sandbox on", "qwen-coder", 'aria-label="Settings" title="Settings"'].map((part) => html.indexOf(part));
  assert.ok(order.every((at, index) => at > (order[index - 1] ?? 0)), `order: ${order.join(", ")}`);
});
