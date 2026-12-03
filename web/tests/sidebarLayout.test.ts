// WEB-27 P1: the sidebar's responsive initial state and page-local storage.

import test from "node:test";
import assert from "node:assert/strict";

import {
  initialSidebarOpen,
  readSidebarPreference,
  sidebarOpenForResize,
  SIDEBAR_BREAKPOINT,
  SIDEBAR_STORAGE_KEY,
  writeSidebarPreference,
} from "../src/layout.ts";

test("P1 wide windows start open unless the page stored an explicit close", () => {
  assert.equal(initialSidebarOpen(1200, null), true);
  assert.equal(initialSidebarOpen(1200, "1"), true);
  assert.equal(initialSidebarOpen(1200, "0"), false);
  assert.equal(initialSidebarOpen(SIDEBAR_BREAKPOINT + 1, "0"), false);
});

test("P1 at/below the breakpoint the sidebar starts closed even if stored open", () => {
  assert.equal(initialSidebarOpen(800, "1"), false);
  assert.equal(initialSidebarOpen(800, null), false);
  assert.equal(initialSidebarOpen(SIDEBAR_BREAKPOINT, "1"), false);
  assert.equal(initialSidebarOpen(0, "1"), false);
  assert.equal(initialSidebarOpen(Number.NaN, "1"), false);
});

test("P1 storage helpers are safe when the storage is missing, broken or partial", () => {
  const values = new Map<string, string>();
  const storage = {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
  };
  assert.equal(readSidebarPreference(storage), null);
  writeSidebarPreference(storage, false);
  assert.equal(values.get(SIDEBAR_STORAGE_KEY), "0");
  assert.equal(readSidebarPreference(storage), "0");
  writeSidebarPreference(storage, true);
  assert.equal(readSidebarPreference(storage), "1");
  values.set(SIDEBAR_STORAGE_KEY, "nonsense");
  assert.equal(readSidebarPreference(storage), null);

  assert.equal(readSidebarPreference(null), null);
  assert.equal(readSidebarPreference(undefined), null);
  const throwing = {
    getItem: () => {
      throw new Error("blocked");
    },
    setItem: () => {
      throw new Error("blocked");
    },
  };
  assert.equal(readSidebarPreference(throwing), null);
  writeSidebarPreference(throwing, true); // must not throw
});

test("P1 a resize only changes the state when it crosses the breakpoint", () => {
  assert.equal(sidebarOpenForResize(1200, 1200, null), null);
  assert.equal(sidebarOpenForResize(800, 800, null), null);
  // Narrow → wide: open unless stored closed.
  assert.equal(sidebarOpenForResize(1200, 900, null), true);
  assert.equal(sidebarOpenForResize(1200, 900, "0"), false);
  // Wide → narrow: closed overlay.
  assert.equal(sidebarOpenForResize(900, 1200, "1"), false);
  assert.equal(sidebarOpenForResize(800, 1200, null), false);
  // Exactly the breakpoint counts as narrow.
  assert.equal(sidebarOpenForResize(SIDEBAR_BREAKPOINT, 1200, null), false);
  assert.equal(sidebarOpenForResize(1200, SIDEBAR_BREAKPOINT, null), true);
  assert.equal(sidebarOpenForResize(Number.NaN, 1200, null), false);
});
