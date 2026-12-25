// 0.7.1 A13: the sidebar and the Details panel are resizable: pointer drag and
// keyboard, clamped to a min/max that keeps the conversation readable, reset by
// double-click, remembered in localStorage (a broken storage never throws).
import test from "node:test";
import assert from "node:assert/strict";

import {
  MAIN_MIN_WIDTH,
  PANEL_LIMITS,
  PANEL_WIDTHS_KEY,
  SIDE_COLUMN_MIN_WINDOW,
  clampPanelWidth,
  panelWidthForDrag,
  panelWidthForKey,
  readPanelWidths,
  writePanelWidths,
} from "../src/layout.ts";

function memoryStorage(): Pick<Storage, "getItem" | "setItem"> & { values: Map<string, string> } {
  const values = new Map<string, string>();
  return { values, getItem: (key) => values.get(key) ?? null, setItem: (key, value) => void values.set(key, value) };
}

const broken: Pick<Storage, "getItem" | "setItem"> = {
  getItem: () => {
    throw new Error("denied");
  },
  setItem: () => {
    throw new Error("denied");
  },
};

test("v071 layout: widths start at the columns of the design", () => {
  assert.deepEqual(readPanelWidths(null), { sidebar: 264, panel: 288 });
  assert.equal(PANEL_LIMITS.sidebar.initial, 264);
  assert.equal(PANEL_LIMITS.panel.initial, 288);
  // Where the side column starts open, the chat keeps its smallest width.
  assert.ok(SIDE_COLUMN_MIN_WINDOW - 264 - 288 >= MAIN_MIN_WIDTH);
});

test("v071 layout: a width is clamped to its min and max, and to the window", () => {
  assert.equal(clampPanelWidth("sidebar", 10), PANEL_LIMITS.sidebar.min);
  assert.equal(clampPanelWidth("sidebar", 9999), PANEL_LIMITS.sidebar.max);
  assert.equal(clampPanelWidth("panel", 10), PANEL_LIMITS.panel.min);
  assert.equal(clampPanelWidth("panel", 9999), PANEL_LIMITS.panel.max);
  assert.equal(clampPanelWidth("panel", Number.NaN), PANEL_LIMITS.panel.initial);
  // The conversation keeps at least 480px between the two panels.
  assert.equal(clampPanelWidth("panel", 640, { windowWidth: 1440, other: 400 }), 560);
  assert.equal(clampPanelWidth("sidebar", 300.6), 301, "whole pixels");
});

test("v071 layout: dragging grows the sidebar rightward and the panel leftward", () => {
  assert.equal(panelWidthForDrag("sidebar", 292, 292, 352), 352);
  assert.equal(panelWidthForDrag("panel", 320, 1120, 1060), 380);
  assert.equal(panelWidthForDrag("sidebar", 292, 292, 0), PANEL_LIMITS.sidebar.min);
});

test("v071 layout: arrows step, Shift steps more, Home and End jump, other keys do nothing", () => {
  assert.equal(panelWidthForKey("sidebar", 292, "ArrowRight", false), 308);
  assert.equal(panelWidthForKey("sidebar", 292, "ArrowLeft", false), 276);
  assert.equal(panelWidthForKey("sidebar", 292, "ArrowRight", true), 356);
  // The panel sits on the right: ArrowLeft widens it.
  assert.equal(panelWidthForKey("panel", 320, "ArrowLeft", false), 336);
  assert.equal(panelWidthForKey("panel", 320, "Home", false), PANEL_LIMITS.panel.min);
  assert.equal(panelWidthForKey("panel", 320, "End", false), PANEL_LIMITS.panel.max);
  assert.equal(panelWidthForKey("panel", 320, "Enter", false), null);
});

test("v071 layout: widths persist, and bad or broken storage falls back", () => {
  const storage = memoryStorage();
  writePanelWidths(storage, { sidebar: 340, panel: 400 });
  assert.deepEqual(readPanelWidths(storage), { sidebar: 340, panel: 400 });
  storage.values.set(PANEL_WIDTHS_KEY, JSON.stringify({ sidebar: 5000, panel: "wide" }));
  assert.deepEqual(readPanelWidths(storage), { sidebar: PANEL_LIMITS.sidebar.max, panel: 288 });
  storage.values.set(PANEL_WIDTHS_KEY, "{oops");
  assert.deepEqual(readPanelWidths(storage), { sidebar: 264, panel: 288 });
  assert.deepEqual(readPanelWidths(broken), { sidebar: 264, panel: 288 });
  assert.doesNotThrow(() => writePanelWidths(broken, { sidebar: 300, panel: 300 }));
});

async function styles(name: string): Promise<string> {
  const { readFileSync } = await import("node:fs");
  return readFileSync(new URL(`../src/styles/${name}`, import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
}

test("v071 layout: the grids read the widths, and nothing resizes on a narrow window", async () => {
  const app = await styles("app.css");
  const side = await styles("side.css");
  const { sidebar, panel } = { sidebar: `${PANEL_LIMITS.sidebar.initial}px`, panel: `${PANEL_LIMITS.panel.initial}px` };
  // The fallback of each column is the default width of layout.ts.
  assert.ok(app.includes(`grid-template-columns: var(--layout-sidebar-w, ${sidebar}) minmax(0, 1fr);`), "the sidebar column of the shell");
  // The side column stands inside the panel, beside the page.
  assert.ok(side.includes(`.main__body--side {\n  grid-template-columns: minmax(0, 1fr) var(--layout-panel-w, ${panel});`), "the side column");
  assert.equal(app.includes("grid-template-columns: var(--layout-panel-w"), false);
  assert.doesNotMatch(app, /\.shell[^{]*\{[^}]*--layout-panel-w/, "the shell has no third column");
  // Each handle sits on the edge of its column (the panel ends 8px before the window).
  assert.ok(app.includes(`left: calc(var(--layout-sidebar-w, ${sidebar}) - 4px);`), "the sidebar handle");
  assert.ok(app.includes(`right: calc(var(--layout-panel-w, ${panel}) + 4px);`), "the side column handle");
  assert.match(app, /\.main \{[^}]*margin: 8px 8px 8px 0;/);
  // At 900px and below no handle shows; the column stands under the page, and
  // only an open file covers it.
  assert.match(app, /@media \(max-width: 900px\) \{[^@]*\.resize-handle \{\s*display: none;/);
  assert.match(side, /@media \(max-width: 900px\) \{\s*\.main__body--side \{\s*display: block;\s*overflow-y: auto;/);
  assert.match(side, /\.right-panel--file \{\s*position: fixed;\s*inset: 0 0 0 auto;\s*z-index: 50;\s*width: min\(420px, 100vw\);/);
});

test("v071 layout: the chat column shrinks with the main column when the panels widen", async () => {
  // E2E at 1440px with the sidebar at 440 and the panel at 380: main was 620px
  // but the chat column kept the 823px min-content width of the nowrap summary
  // rows, and the composer slid under the panel. Every box on the way down to
  // the chat must be able to get narrower than its content.
  const side = await styles("side.css");
  const chat = await styles("chat.css");
  assert.match(side, /\.main__body \{[^}]*grid-template-columns: minmax\(0, 1fr\);/);
  assert.match(side, /\.main__page \{[^}]*min-width: 0;/);
  const column = /(?:^|\n)\.chat-column \{([^}]*)\}/.exec(chat)?.[1] ?? "";
  for (const line of ["display: flex;", "flex-direction: column;", "min-width: 0;", "overflow: hidden;"]) {
    assert.ok(column.includes(line), `.chat-column has no ${line}`);
  }
  assert.match(chat, /(?:^|\n)\.chat \{[^}]*min-width: 0;[^}]*overflow-x: hidden;/);
  assert.match(chat, /(?:^|\n)\.composer-dock \{[^}]*box-sizing: border-box;\s*width: 100%;/);
});

test("v071 layout: the file view path keeps its own row in a narrow panel", async () => {
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(new URL("../src/styles.css", import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  // E2E at a 320px panel: back, icon, language badge and four actions left the
  // path 0px wide and the badge overlapped the Changes button.
  assert.match(css, /\.file-view__header \{[^}]*flex-wrap: wrap;/);
  assert.match(css, /\.file-view__title \{[^}]*order: 2;[^}]*flex-basis: 100%;/);
  assert.match(css, /\.file-view__actions \{[^}]*margin-left: auto;/);
});

test("v071 layout: the composer tools wrap by the chat column's width, not the window's", async () => {
  // E2E at 1440px with both panels widened: the 620px main column overlapped
  // the tools, because only viewport media queries wrapped them. The rules
  // here stand outside every media query.
  const chat = await styles("chat.css");
  const wide = chat.slice(0, chat.indexOf("@media"));
  assert.ok(wide.length > 0);
  assert.match(wide, /(?:^|\n)\.composer \{[^}]*min-width: 0;/);
  assert.match(wide, /(?:^|\n)\.composer__tools \{[^}]*flex-wrap: wrap;/);
  assert.match(wide, /(?:^|\n)\.composer \.composer__pick select \{[^}]*min-width: 0;\s*max-width: 220px;/);
  assert.match(wide, /(?:^|\n)\.chat-foot \{[^}]*flex-wrap: wrap;/);
});
