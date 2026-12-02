// WEB-24 F1/F7/F10 layout state helpers.

import test from "node:test";
import assert from "node:assert/strict";

import { menuKeyAction, nextDetailsPanelOpen, SETTINGS_MENU_LABEL, shellClass } from "../src/layout.ts";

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
