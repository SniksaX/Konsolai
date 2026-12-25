// WEB-27 P3(d) SSR theme tests: a themed style root from the REAL bootstrap
// palettes must carry every contract variable, switch color-scheme for light
// appearance, differ from amber for every other palette, and never reference an
// undefined variable. Run through the Vite-built bundle (see
// tests/run-render-tests.mjs).

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import {
  DERIVED_THEME_VARS,
  THEME_VARIABLE_CONTRACT,
  deriveThemeVariables,
  readThemes,
  resolveTheme,
} from "../src/theme";
import type { ThemeInfo } from "../src/types";
import fixture from "./fixtures/themes.json";

type StyleWithVariables = React.CSSProperties & Record<`--${string}`, string | number>;

const THEMES = readThemes(fixture.themes);

/** themedRoot renders a div carrying the derived variables, like App.tsx does. */
function themedRoot(theme: ThemeInfo, light: boolean): string {
  const variables = deriveThemeVariables(theme, light);
  return renderToString(
    React.createElement(
      "div",
      { "data-testid": "themed-root", style: variables as StyleWithVariables },
      React.createElement("span", null, "themed"),
    ),
  );
}

/** styleVars extracts the inline custom properties React rendered. */
function styleVars(html: string): Map<string, string> {
  const match = /style="([^"]*)"/.exec(html);
  assert.ok(match, "the root has no inline style");
  const vars = new Map<string, string>();
  for (const part of (match[1] as string).split(";")) {
    const index = part.indexOf(":");
    if (index < 0) {
      continue;
    }
    const name = part.slice(0, index).trim();
    vars.set(name, part.slice(index + 1).trim());
  }
  return vars;
}

test("SSR: a themed root carries EVERY contract variable", () => {
  const amber = resolveTheme(THEMES, "amber") as ThemeInfo;
  const html = themedRoot(amber, false);
  const vars = styleVars(html);
  for (const name of THEME_VARIABLE_CONTRACT) {
    assert.ok(vars.has(name), `the themed root is missing ${name}`);
  }
  for (const name of DERIVED_THEME_VARS) {
    assert.ok(vars.has(name), `the themed root is missing derived ${name}`);
  }
  assert.equal(vars.get("--bg"), "#1A1005");
  assert.equal(vars.get("color-scheme"), "dark");
});

test("SSR: every palette and appearance derives a complete standalone set", () => {
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const variables = deriveThemeVariables(theme, light);
      for (const name of DERIVED_THEME_VARS) {
        const value = variables[name];
        assert.ok(value !== undefined && value.length > 0, `${theme.name} light=${light}: ${name} missing`);
        assert.ok(!value.includes("var("), `${theme.name} light=${light}: ${name} references an undefined variable`);
      }
      assert.equal(variables["color-scheme"], light ? "light" : "dark");
    }
  }
});

test("SSR: light appearance sets color-scheme: light", () => {
  const amber = resolveTheme(THEMES, "amber") as ThemeInfo;
  const light = styleVars(themedRoot(amber, true));
  const dark = styleVars(themedRoot(amber, false));
  assert.equal(light.get("color-scheme"), "light");
  assert.equal(dark.get("color-scheme"), "dark");
  assert.notEqual(light.get("--bg"), dark.get("--bg"), "light and dark use the same background");
  // The page is the darker of the two light surfaces, the panel leans to the lighter one.
  assert.equal(light.get("--bg"), amber.light?.["panel"]);
  assert.equal(light.get("--panel"), `color-mix(in srgb, ${amber.light?.["background"]} 62%, ${amber.light?.["panel"]})`);
});

test("SSR: every theme differs from amber (nothing stays amber)", () => {
  const amber = resolveTheme(THEMES, "amber") as ThemeInfo;
  const amberVars = deriveThemeVariables(amber, false);
  for (const theme of THEMES) {
    if (theme.name === "amber") {
      continue;
    }
    const variables = deriveThemeVariables(theme, false);
    assert.notDeepEqual(variables, amberVars, `${theme.name} derives the amber variables`);
    // The background and the accent are both the palette's own colours.
    assert.equal(variables["--bg"], theme.colors["background"], `${theme.name} kept the amber background`);
    for (const name of ["--accent", "--panel", "--text"]) {
      assert.notEqual(variables[name], amberVars[name], `${theme.name} kept amber's ${name}`);
    }
  }
});

test("SSR: a themed root for every palette renders without undefined vars", () => {
  for (const theme of THEMES) {
    const vars = styleVars(themedRoot(theme, false));
    for (const name of THEME_VARIABLE_CONTRACT) {
      const value = vars.get(name) ?? "";
      assert.ok(value.length > 0, `${theme.name}: rendered ${name} is empty`);
      assert.ok(!value.includes("undefined"), `${theme.name}: rendered ${name} contains undefined`);
    }
  }
});

test("SSR: a field label and its control keep their separate colours", () => {
  const html = renderToString(
    React.createElement(
      "label",
      { className: "field" },
      "Model",
      React.createElement("input", { type: "text", defaultValue: "main" }),
      React.createElement("select", { defaultValue: "ask" }, React.createElement("option", { value: "ask" }, "ask")),
    ),
  );
  assert.match(html, /class="field"/);
  assert.match(html, /<input[^>]*type="text"/);
  assert.match(html, /<select/);
  // The control text is never tinted by the label: the label only carries the
  // field class, the colour contract lives in app.css (guarded by
  // css_guards.test.ts).
  assert.match(html, /<label class="field">Model/);
});
