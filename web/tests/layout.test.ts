// WEB-24 F1/F7/F10 layout state helpers.

import test from "node:test";
import assert from "node:assert/strict";

import {
  escAction,
  isOverlayLayout,
  menuKeyAction,
  nextDetailsPanelOpen,
  SETTINGS_MENU_LABEL,
  shellClass,
  sidebarNavigatesClose,
  shouldStickToBottom,
  sidebarTogglePersists,
} from "../src/layout.ts";
import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

test("F1 one Details panel is shared by the top-bar and sidebar Running controls", () => {
  let open = false;
  open = nextDetailsPanelOpen(open, "toggle");
  assert.equal(open, true);
  assert.equal(nextDetailsPanelOpen(open, "toggle"), false);
  assert.equal(nextDetailsPanelOpen(false, "open"), true);
  assert.equal(nextDetailsPanelOpen(true, "close"), false);
  assert.equal(nextDetailsPanelOpen(true, "open"), true);
});

test("F7 the shell class reflects the one sidebar open/closed state", () => {
  assert.equal(shellClass(true), "shell shell--sidebar-open");
  assert.equal(shellClass(false), "shell shell--sidebar-collapsed");
});

test("F10 the top-bar menu is keyboard operable and labels Settings", () => {
  assert.equal(SETTINGS_MENU_LABEL, "Settings");
  assert.equal(menuKeyAction("Escape"), "close");
  assert.equal(menuKeyAction("Enter"), "toggle");
  assert.equal(menuKeyAction(" "), "toggle");
  assert.equal(menuKeyAction("Spacebar"), "toggle");
  assert.equal(menuKeyAction("ArrowDown"), "none");
});

test("Q2 no CSS opacity rule may hide the project rename form; only the pencil fades", () => {
  const stylesDir = fileURLToPath(new URL("../src/styles/", import.meta.url));
  const files = readdirSync(stylesDir).filter((name) => name.endsWith(".css"));
  let sawPencilOpacity = false;
  for (const file of files) {
    const css = readFileSync(`${stylesDir}${file}`, "utf8");
    const rulePattern = /([^{}]+)\{([^{}]*)\}/g;
    for (const match of css.matchAll(rulePattern)) {
      const selector = (match[1] ?? "").trim();
      const body = match[2] ?? "";
      if (selector.includes("project__rename-form") && /opacity\s*:\s*0\b/.test(body)) {
        assert.fail(`${file} hides .project__rename-form with opacity:0 (selector ${selector})`);
      }
      if (selector.includes("project__rename-button") && /opacity\s*:\s*0\b/.test(body)) {
        sawPencilOpacity = true;
      }
    }
  }
  assert.equal(sawPencilOpacity, true, "the rename pencil button should still fade in on hover/focus");
});

test("Q3 the shell class carries the panel-open state for the grid area contract", () => {
  assert.equal(shellClass(true, false), "shell shell--sidebar-open");
  assert.equal(shellClass(false, false), "shell shell--sidebar-collapsed");
  assert.equal(shellClass(true, true), "shell shell--sidebar-open shell--panel-open");
  assert.equal(shellClass(false, true), "shell shell--sidebar-collapsed shell--panel-open");
});

test("Q3 the shell div only has the documented direct children", () => {
  const appPath = fileURLToPath(new URL("../src/App.tsx", import.meta.url));
  const source = readFileSync(appPath, "utf8");
  const start = source.indexOf("<div className={shellClass(");
  assert.notEqual(start, -1, "the shell div with shellClass is missing");
  const end = source.indexOf("\n    </div>\n", start);
  assert.notEqual(end, -1, "could not find the shell div close");
  const region = source.slice(start, end);
  const allowedTags = new Set(["a", "Sidebar", "button", "main"]);
  const allowedConditionals = new Set([
    // 0.7.1 A13: the resize handles, positioned out of the grid.
    "sidebarOpen",
    "panelOpen",
    "settingsOpen",
    "pickerOpen",
    "regenFilesChanged",
    "deleteTarget",
    "clearOpen",
    "showShortcuts",
    // The question before "Undo all of it": a Dialog, so a fixed .overlay.
    "undoOpen",
  ]);
  const childLines = region.split("\n").filter((line) => /^      (<[A-Za-z]|\{)/.test(line));
  assert.equal(childLines.length >= 4, true, "no direct shell children found");
  for (const line of childLines) {
    const tag = /^      <([A-Za-z]+)/.exec(line);
    if (tag !== null) {
      assert.equal(allowedTags.has(tag[1] as string), true, `undeclared direct shell child <${tag[1]}>`);
      continue;
    }
    const condition = /^      \{\s*([A-Za-z]+)/.exec(line);
    assert.notEqual(condition, null, `unparsed direct shell child: ${line.trim()}`);
    assert.equal(allowedConditionals.has(condition?.[1] as string), true, `undeclared conditional shell child ${condition?.[1]}`);
  }
  // The side column stands inside main, beside the page.
  const order = ['<main className="main"', 'cx("main__body", panelOpen && "main__body--side")', '<div className="main__page">', "<RightPanel", "</main>"];
  const places = order.map((part) => region.indexOf(part));
  assert.equal(places.includes(-1), false, `missing in the shell: ${order.filter((_, index) => places[index] === -1).join(", ")}`);
  assert.deepEqual(places, [...places].sort((a, b) => a - b));
  assert.equal(region.split("<RightPanel").length, 2, "there is one side column");
});

test("Q6 navigation closes the sidebar only in overlay layout", () => {
  // select/new session/settings/focus at 1400px keep the sidebar open and write nothing.
  for (const width of [1400, 1200, 901]) {
    assert.equal(isOverlayLayout(width), false, String(width));
    assert.equal(sidebarNavigatesClose(width), false, `navigation must not close at ${width}`);
    assert.equal(sidebarTogglePersists(width), true, `explicit toggles persist at ${width}`);
  }
  // At/below the breakpoint navigation closes the overlay, and nothing is persisted.
  for (const width of [900, 800, 320]) {
    assert.equal(isOverlayLayout(width), true, String(width));
    assert.equal(sidebarNavigatesClose(width), true, `navigation should close at ${width}`);
    assert.equal(sidebarTogglePersists(width), false, `auto close must not persist at ${width}`);
  }
  assert.equal(sidebarNavigatesClose(Number.NaN), true);
});

test("Q9a Esc closes the menu, ignores modals/fields, and stops a running turn only at body/composer", () => {
  const base = {
    menuOpen: false,
    settingsOpen: false,
    pickerOpen: false,
    shortcutsOpen: false,
    dialogOpen: false,
    focusInField: false,
    focusIsComposer: false,
    turnActive: true,
  };
  assert.equal(escAction({ ...base, menuOpen: true }), "close-menu");
  assert.equal(escAction({ ...base, settingsOpen: true }), "none");
  assert.equal(escAction({ ...base, pickerOpen: true }), "none");
  assert.equal(escAction({ ...base, dialogOpen: true }), "none");
  assert.equal(escAction({ ...base, shortcutsOpen: true }), "close-shortcuts");
  assert.equal(escAction({ ...base, focusInField: true }), "none");
  assert.equal(escAction({ ...base, focusInField: true, focusIsComposer: true }), "stop-turn");
  assert.equal(escAction(base), "stop-turn");
  assert.equal(escAction({ ...base, turnActive: false }), "none");
  // The menu wins even when a modal-looking state is also set.
  assert.equal(escAction({ ...base, menuOpen: true, settingsOpen: true }), "close-menu");
  // Settings/picker/dialog win over a focused composer.
  assert.equal(escAction({ ...base, settingsOpen: true, focusInField: true, focusIsComposer: true }), "none");
});

test("Q17 shouldStickToBottom only when the view is within the threshold of the bottom", () => {
  // scrollHeight 1000, clientHeight 400 -> max scrollTop 600.
  assert.equal(shouldStickToBottom(600, 400, 1000), true);
  assert.equal(shouldStickToBottom(520, 400, 1000), true); // exactly 80 above
  assert.equal(shouldStickToBottom(519, 400, 1000), false);
  assert.equal(shouldStickToBottom(0, 400, 1000), false);
  assert.equal(shouldStickToBottom(0, 400, 300), true, "shorter content cannot scroll");
  assert.equal(shouldStickToBottom(0, 400, 400), true);
  assert.equal(shouldStickToBottom(100, 400, 1000, 20), false);
  assert.equal(shouldStickToBottom(590, 400, 1000, 20), true);
  // Defensive non-finite input never traps the page at the bottom.
  assert.equal(shouldStickToBottom(Number.NaN, 400, 1000), false);
  assert.equal(shouldStickToBottom(0, Number.NaN, 1000), false);
});

test("Q14 the App attention palette uses B's canvas colour resolver", () => {
  const source = readFileSync(fileURLToPath(new URL("../src/App.tsx", import.meta.url)), "utf8");
  assert.match(source, /canvasColorResolver\(document\)/, "App must build the resolver from the document canvas");
  assert.match(source, /resolveAttentionPalette\(\s*canvasColorResolver\(document\)\s*\)/);
  assert.match(source, /typeof document !== "undefined"/, "keep the SSR guard");
  assert.equal(source.includes("getComputedStyle"), false, "no raw getComputedStyle colour reader");
});
