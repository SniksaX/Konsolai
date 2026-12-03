// WEB-27 P1/P6/P5: sidebar shell state, project collapse/expand and brand mark.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { Sidebar } from "../src/components/Sidebar";
import { initialSidebarOpen, shellClass } from "../src/layout";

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
