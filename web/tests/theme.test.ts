// Tests for the R11 theme/appearance mapping (no palette table in the client).
// WEB-27: themeVariables derives the full CSS variable contract from the
// exported page roles; these tests pin the derivation surface, and the real
// bootstrap palettes are covered by theme_contrast.test.ts and the SSR
// render_theme.test.tsx entry.

import test from "node:test";
import assert from "node:assert/strict";

import {
  DEFAULT_THEME_NAME,
  DERIVED_THEME_VARS,
  PALETTE_ROLE_VARS,
  THEME_VARIABLE_CONTRACT,
  deriveThemeVariables,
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

// A complete page palette like the server exports (all keys, dark + light).
const AMBER: ThemeInfo = {
  name: "amber",
  label: "Amber",
  colors: {
    background: "#1A1005",
    panel: "#2B1B09",
    border: "#523310",
    foreground: "#FFFAF0",
    muted: "#B8966A",
    subtle: "#5C4A33",
    accent: "#FFA033",
    accent_dim: "#D98A35",
    heading: "#FFE0A3",
    meta: "#EBC27E",
    banner_top: "#FFE29A",
    banner_bottom: "#FF8A1F",
    success: "#7BD88F",
    warning: "#FFD166",
    danger: "#FF6B6B",
    link: "#6CB6FF",
  },
  light: {
    background: "#F9F3ED",
    panel: "#F4E9DE",
    border: "#E6CCB3",
    foreground: "#180D00",
    muted: "#7A6148",
    subtle: "#CDB89A",
    accent: "#AA5400",
    accent_dim: "#9A5A14",
    heading: "#6E3A00",
    meta: "#7E531C",
    banner_top: "#C46A00",
    banner_bottom: "#8A3B00",
    success: "#1E7B34",
    warning: "#9A6700",
    danger: "#C62828",
    link: "#0B63CE",
  },
};

const GLACIER: ThemeInfo = {
  name: "glacier",
  label: "Glacier",
  colors: {
    background: "#081418",
    panel: "#0D2229",
    border: "#18404D",
    foreground: "#F8FEFF",
    muted: "#86A9B8",
    subtle: "#34505C",
    accent: "#4CC9F0",
    accent_dim: "#3FA3CC",
    heading: "#D6F6FF",
    meta: "#9ADCF0",
    banner_top: "#E0FBFF",
    banner_bottom: "#3D8BFF",
    success: "#7BD88F",
    warning: "#FFD166",
    danger: "#FF6B6B",
    link: "#6CB6FF",
  },
  light: {
    background: "#EEF6F9",
    panel: "#DFEDF4",
    border: "#B6D7E5",
    foreground: "#020E14",
    muted: "#55707D",
    subtle: "#A9C2CD",
    accent: "#0B78A8",
    accent_dim: "#1B6A8F",
    heading: "#0B3F5C",
    meta: "#245E78",
    banner_top: "#0A86B0",
    banner_bottom: "#1B4FC4",
    success: "#1E7B34",
    warning: "#9A6700",
    danger: "#C62828",
    link: "#0B63CE",
  },
};

// Shares no colour with amber. The real palettes have the same success,
// warning, danger and link, so they cannot show a variable that stays amber.
const OTHER: ThemeInfo = {
  name: "other",
  label: "Other",
  colors: { ...GLACIER.colors, success: "#66E0B0", warning: "#F5E07A", danger: "#FF9A9A", link: "#A5C8FF" },
};

const THEMES = [AMBER, GLACIER];

test("readThemes normalizes palettes, drops duplicates and malformed rows", () => {
  const themes = readThemes([
    { name: "amber", label: "Amber", colors: AMBER.colors, light: AMBER.light },
    { name: "glacier", label: "Glacier", colors: GLACIER.colors },
  ]);
  assert.equal(themes.length, 2);
  assert.equal(themes[0]?.name, "amber");
  assert.deepEqual(themes[0]?.light, AMBER.light);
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

test("the contract and the derived set are consistent", () => {
  assert.equal(new Set(THEME_VARIABLE_CONTRACT).size, THEME_VARIABLE_CONTRACT.length, "contract has duplicates");
  assert.equal(new Set(DERIVED_THEME_VARS).size, DERIVED_THEME_VARS.length, "derived set has duplicates");
  for (const name of THEME_VARIABLE_CONTRACT) {
    assert.ok(DERIVED_THEME_VARS.includes(name), `contract variable ${name} is not derived`);
  }
  // Every exported palette role is mapped to an internal role variable.
  assert.equal(Object.keys(PALETTE_ROLE_VARS).length, 16, "the palette role mapping is incomplete");
  for (const [role, cssVar] of Object.entries(PALETTE_ROLE_VARS)) {
    assert.match(role, /^[a-z_]+$/, `bad palette role ${role}`);
    assert.match(cssVar, /^--role-[a-z-]+$/, `bad role variable ${cssVar}`);
  }
  // The historical role map still names direct contract variables (compat).
  assert.equal(THEME_ROLE_VARS["background"], "--bg");
});

test("deriveThemeVariables maps EVERY derived variable for every palette", () => {
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const variables = deriveThemeVariables(theme, light);
      for (const name of DERIVED_THEME_VARS) {
        assert.ok(variables[name] !== undefined, `${theme.name} light=${light}: ${name} is not derived`);
      }
      assert.equal(variables["color-scheme"], light ? "light" : "dark");
      const source = (light ? theme.light : theme.colors) as Readonly<Record<string, string>>;
      // The page is the darker exported surface, the panel stands out from it.
      const [page, base, tone] = light
        ? [source["panel"], source["background"], source["accent"]]
        : [source["background"], source["panel"], source["muted"]];
      const [row, card] = light ? [93, 86] : [91, 80];
      assert.equal(variables["--bg"], page);
      assert.equal(variables["--panel"], `color-mix(in srgb, ${base} 62%, ${page})`);
      assert.equal(variables["--panel-2"], `color-mix(in srgb, ${base} ${row}%, ${tone})`);
      assert.equal(variables["--panel-3"], `color-mix(in srgb, ${base} ${card}%, ${tone})`);
      assert.equal(variables["--border-soft"], `color-mix(in srgb, ${source["foreground"]} 9%, transparent)`);
      assert.equal(variables["--text-soft"], `color-mix(in srgb, ${source["foreground"]} 82%, ${page})`);
      assert.equal(variables["--text"], source["foreground"]);
      assert.equal(variables["--control-h"], "36px");
      assert.equal(variables["--radius-sm"], "8px");
      assert.ok((variables["--mono"] ?? "").includes("monospace"));
    }
  }
});

test("a theme applies its OWN palette (nothing stays amber)", () => {
  const amber = deriveThemeVariables(AMBER, false);
  const glacier = deriveThemeVariables(GLACIER, false);
  // The direct surfaces are the palette values.
  assert.equal(amber["--bg"], "#1A1005");
  assert.equal(glacier["--bg"], "#081418");
  assert.ok((amber["--accent"] ?? "").includes("#FFA033"));
  assert.ok((glacier["--accent"] ?? "").includes("#4CC9F0"));
  // Every derived colour differs between two different palettes.
  const colourVars = DERIVED_THEME_VARS.filter(
    (name) => name.startsWith("--") && name !== "--control-h" && name !== "--radius" && name !== "--radius-sm" && name !== "--mono" && name !== "--sans",
  );
  const other = deriveThemeVariables(OTHER, false);
  const same = colourVars.filter((name) => amber[name] === other[name]);
  assert.deepEqual(same, [], "derived variables still equal amber under another palette");
});

test("light appearance uses the palette's light map and a light color-scheme", () => {
  const light = deriveThemeVariables(AMBER, true);
  // The darker light surface is behind the page, the lighter one is the panel.
  assert.equal(light["--bg"], "#F4E9DE");
  assert.equal(light["--panel"], "color-mix(in srgb, #F9F3ED 62%, #F4E9DE)");
  assert.equal(light["--text"], "#180D00");
  assert.equal(light["color-scheme"], "light");
});

test("a palette with no light map falls back to its dark colours (old adapters)", () => {
  const noLight = deriveThemeVariables({ name: "legacy", label: "Legacy", colors: AMBER.colors }, true);
  assert.equal(noLight["--bg"], "#1A1005");
  assert.equal(noLight["color-scheme"], "light");
});

test("missing palette roles fall back without inventing amber", () => {
  const sparse = deriveThemeVariables({ name: "sparse", label: "Sparse", colors: { background: "#123456", accent: "#abcdef" } }, false);
  assert.equal(sparse["--bg"], "#123456");
  // The fallback chain reaches the palette's own accent, never a baked-in colour.
  assert.ok((sparse["--accent"] ?? "").includes("#abcdef"));
  assert.ok(!Object.values(sparse).some((value) => value.includes("1A1005")), "a sparse palette invented an amber colour");
  assert.deepEqual(deriveThemeVariables(null, false), {});
});

test("themeVariables is the App-facing alias of the derivation", () => {
  assert.deepEqual(themeVariables(AMBER, false), deriveThemeVariables(AMBER, false));
  assert.deepEqual(themeVariables(null, true), {});
});

test("themeListSignature is stable", () => {
  assert.equal(themeListSignature(THEMES), "amber:Amber|glacier:Glacier");
  assert.equal(themeListSignature([]), "");
});
