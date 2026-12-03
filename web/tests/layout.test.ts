// WEB-24 F1/F7/F10 layout state helpers.

import test from "node:test";
import assert from "node:assert/strict";

import { menuKeyAction, nextDetailsPanelOpen, SETTINGS_MENU_LABEL, shellClass } from "../src/layout.ts";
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
