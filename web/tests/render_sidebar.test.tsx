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
  assert.match(html, /status-dot--failed/);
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

// The sidebar after the reference layout: New session, the app entries, then
// a Workspaces list of folder rows with each session's compact age. Rows come
// from the captured GET /api/workspaces answer.
function capturedProjects(): ReturnType<typeof workspacesToProjects> {
  const raw = JSON.parse(readFileSync("tests/fixtures/v071/workspaces.json", "utf8")) as unknown;
  return workspacesToProjects(readWorkspaces(raw));
}

test("sidebar: a Workspaces header whose search button opens the search field", () => {
  const closed = sidebar({ projects: capturedProjects(), onOpenFolder: () => undefined });
  assert.match(closed, /class="sidebar__section-title">Workspaces</);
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
  // A finished row carries no status dot; only rows that need attention do.
  assert.equal(html.includes("status-dot"), false);
  const collapsed = sidebar({ projects: capturedProjects(), collapsedProjects: new Set(["/work/projy"]) });
  assert.equal(collapsed.includes("bulk: scaffold the routes"), false);
  assert.match(collapsed, /aria-label="Expand project projy"/);
});

test("sidebar: Settings sits under New session and Clear history at the bottom", () => {
  const html = sidebar({ projects: capturedProjects(), onOpenSettings: () => undefined, onClearHistory: () => undefined });
  const settings = html.indexOf("sidebar__settings");
  const workspaces = html.indexOf("Workspaces");
  const clear = html.indexOf("Clear history…");
  assert.ok(settings > html.indexOf("sidebar__new") && settings < workspaces, "Settings is between New session and Workspaces");
  assert.ok(clear > html.indexOf("bulk: scaffold the routes"), "Clear history is after the session list");
});
