// Tests for the R11 theme/appearance mapping (no palette table in the client).

import test from "node:test";
import assert from "node:assert/strict";

import {
  DEFAULT_THEME_NAME,
  isLightAppearance,
  readAppearance,
  readTheme,
  readThemes,
  resolveTheme,
  THEME_ROLE_VARS,
  themeListSignature,
  themeVariables,
} from "../src/theme.ts";
import type { ThemeInfo } from "../src/types.ts";

const THEMES = readThemes([
  { name: "amber", label: "Amber", colors: { background: "#0a0d12", accent: "#f5b301" }, light: { background: "#fff", accent: "#a86b00" } },
  { name: "glacier", label: "Glacier", colors: { background: "#071018", accent: "#7ce3ff" } },
]);

test("readThemes normalizes palettes, drops duplicates and malformed rows", () => {
  assert.equal(THEMES.length, 2);
  assert.equal(THEMES[0]?.name, "amber");
  assert.deepEqual(THEMES[0]?.light, { background: "#fff", accent: "#a86b00" });
  assert.equal(readTheme({ name: "" }), null);
  assert.equal(readTheme({ name: "x", colors: {} }), null);
  assert.deepEqual(readThemes(null), []);
  assert.equal(readThemes([{ name: "a", colors: { background: "#111" } }, { name: "a", colors: { background: "#222" } }]).length, 1);
});

test("readAppearance normalizes the appearance contract", () => {
  assert.deepEqual(readAppearance({ current: "light", options: ["auto", "dark", "light"] }), {
    current: "light",
    options: ["auto", "dark", "light"],
  });
  assert.equal(readAppearance(null), null);
  assert.equal(readAppearance({}), null);
});

test("resolveTheme defaults to amber then the first theme", () => {
  assert.equal(resolveTheme(THEMES, "glacier")?.name, "glacier");
  assert.equal(resolveTheme(THEMES, "nope")?.name, DEFAULT_THEME_NAME);
  assert.equal(resolveTheme([THEMES[1] as ThemeInfo], "nope")?.name, "glacier");
  assert.equal(resolveTheme([], "amber"), null);
});

test("isLightAppearance follows an explicit mode and the OS for auto", () => {
  assert.equal(isLightAppearance("light", false), true);
  assert.equal(isLightAppearance("dark", true), false);
  assert.equal(isLightAppearance("auto", true), true);
  assert.equal(isLightAppearance("auto", false), false);
  assert.equal(isLightAppearance(null, true), true);
});

test("themeVariables maps server colors to page CSS variables only", () => {
  const amber = THEMES[0] as ThemeInfo;
  const dark = themeVariables(amber, false);
  assert.equal(dark["--bg"], "#0a0d12");
  assert.equal(dark["--accent"], "#f5b301");
  assert.equal(dark["color-scheme"], "dark");
  const light = themeVariables(amber, true);
  assert.equal(light["--bg"], "#fff");
  assert.equal(light["--accent"], "#a86b00");
  assert.equal(light["color-scheme"], "light");
  // A theme without a light map falls back to the dark colors.
  assert.equal(themeVariables(THEMES[1] as ThemeInfo, true)["--bg"], "#071018");
  assert.deepEqual(themeVariables(null, false), {});
  // Only roles the page knows are exposed.
  assert.equal(Object.keys(THEME_ROLE_VARS).includes("nonsense"), false);
});

test("themeListSignature is stable", () => {
  assert.equal(themeListSignature(THEMES), "amber:Amber|glacier:Glacier");
  assert.equal(themeListSignature([]), "");
});
