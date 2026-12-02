// Tests for the R11 theme/appearance mapping (no palette table in the client).

import test from "node:test";
import assert from "node:assert/strict";

import {
  DEFAULT_THEME_NAME,
  isLightAppearance,
  readAppearance,
  effectiveThemeName,
  readTheme,
  readThemePreference,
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

test("F13 bootstrap.theme is consumed with amber as the hard default", () => {
  assert.deepEqual(readThemePreference({ current: "jade", options: ["amber", "jade"] }), {
    current: "jade",
    options: ["amber", "jade"],
  });
  assert.deepEqual(readThemePreference({ options: ["amber"] }), { current: "amber", options: ["amber"] });
  assert.equal(readThemePreference(null), null);
  assert.equal(readThemePreference({}), null);

  // configured ui.theme wins, then bootstrap.theme.current, then amber.
  assert.equal(effectiveThemeName("jade", "glacier"), "jade");
  assert.equal(effectiveThemeName("", "glacier"), "glacier");
  assert.equal(effectiveThemeName(undefined, undefined), "amber");
  assert.equal(effectiveThemeName("", ""), "amber");

  const themes = readThemes([
    { name: "amber", label: "Amber", colors: { background: "#0b0a07", accent: "#f2b544" } },
    { name: "jade", label: "Jade", colors: { background: "#06110b", accent: "#43e08a" } },
  ]);
  // A configured/effective jade applies jade's variables.
  const jade = resolveTheme(themes, effectiveThemeName("jade", undefined));
  assert.equal(jade?.name, "jade");
  assert.equal(themeVariables(jade, false)["--accent"], "#43e08a");
  // Unset resolves to amber (server exports amber first; DEFAULT_THEME_NAME).
  const amber = resolveTheme(themes, effectiveThemeName(undefined, undefined));
  assert.equal(amber?.name, "amber");
  assert.equal(themeVariables(amber, false)["--accent"], "#f2b544");
  // Missing palettes: dark default stylesheet remains amber-oriented, and the
  // resolver never picks a non-amber first theme silently.
  const onlyJade = readThemes([{ name: "jade", label: "Jade", colors: { background: "#06110b" } }]);
  assert.equal(resolveTheme(onlyJade, "amber")?.name, "jade");
});
