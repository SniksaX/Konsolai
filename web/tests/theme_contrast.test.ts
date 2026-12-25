// WEB-27 P3(d): WCAG contrast over the REAL bootstrap palettes.
//
// web/tests/fixtures/themes.json is recorded from the live Go bootstrap (see
// internal/web/w27_theme_fixtures_test.go). This test derives every page CSS
// variable with the SAME formulas theme.ts uses, resolves the color-mix()
// expressions to sRGB, and checks the page's critical pairs for every theme in
// dark and light appearance. It also proves the committed :root default in
// app.css is exactly the derived amber palette, so the pre-bootstrap page
// cannot drift from the theme contract.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  DERIVED_THEME_VARS,
  deriveThemeVariables,
  readTheme,
  readThemes,
  resolveTheme,
  THEME_VARIABLE_CONTRACT,
} from "../src/theme.ts";
import type { ThemeInfo } from "../src/types.ts";

const here = dirname(fileURLToPath(import.meta.url));
const fixture = JSON.parse(readFileSync(join(here, "fixtures", "themes.json"), "utf8")) as {
  theme: { current: string; options: readonly string[] };
  appearance: { current: string; options: readonly string[] };
  themes: readonly unknown[];
};

const THEMES = readThemes(fixture.themes);

// ---- CSS colour parsing (the resolver mirrors CSS color-mix in srgb) ----

type RGB = readonly [number, number, number];

function parseHex(value: string): RGB | null {
  const text = value.trim();
  const match = /^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.exec(text);
  if (match === null) {
    return null;
  }
  const body = match[1] as string;
  const expand = (part: string): number => parseInt(part.length === 1 ? part + part : part, 16);
  if (body.length === 3) {
    return [expand(body[0] as string), expand(body[1] as string), expand(body[2] as string)];
  }
  return [
    expand(body.slice(0, 2)),
    expand(body.slice(2, 4)),
    expand(body.slice(4, 6)),
  ];
}

/** splitTopLevel splits a string on commas outside parentheses. */
function splitTopLevel(value: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let current = "";
  for (const ch of value) {
    if (ch === "(") {
      depth += 1;
    } else if (ch === ")") {
      depth = Math.max(0, depth - 1);
    }
    if (ch === "," && depth === 0) {
      parts.push(current.trim());
      current = "";
      continue;
    }
    current += ch;
  }
  if (current.trim().length > 0) {
    parts.push(current.trim());
  }
  return parts;
}

/** parseMixPart returns a colour and its weight (percent, default 50). */
function parseMixPart(value: string): { color: string; weight: number | null } {
  const match = /^(.+?)\s+([\d.]+)%$/.exec(value.trim());
  if (match !== null) {
    return { color: match[1] as string, weight: Number(match[2]) };
  }
  return { color: value.trim(), weight: null };
}

/** resolveColor resolves a hex or color-mix(in srgb, ...) chain to sRGB. */
function resolveColor(value: string): RGB {
  const text = value.trim();
  const hex = parseHex(text);
  if (hex !== null) {
    return hex;
  }
  if (text.startsWith("color-mix(")) {
    const inside = text.slice("color-mix(".length, -1);
    const parts = splitTopLevel(inside);
    assert.equal(parts.length, 3, `unsupported color-mix: ${value}`);
    assert.match(parts[0] as string, /^in (srgb|oklab)$/, `unsupported color-mix space: ${value}`);
    const first = parseMixPart(parts[1] as string);
    const second = parseMixPart(parts[2] as string);
    let firstWeight = first.weight;
    let secondWeight = second.weight;
    if (firstWeight === null && secondWeight === null) {
      firstWeight = 50;
      secondWeight = 50;
    } else if (firstWeight === null) {
      firstWeight = 100 - (secondWeight as number);
    } else if (secondWeight === null) {
      secondWeight = 100 - firstWeight;
    }
    assert.ok(Math.abs((firstWeight as number) + (secondWeight as number) - 100) < 0.001, `weights: ${value}`);
    assert.equal(parts[0], "in srgb", `the test only resolves in srgb: ${value}`);
    const a = resolveColor(first.color);
    const b = resolveColor(second.color);
    const p = (firstWeight as number) / 100;
    return [
      a[0] * p + b[0] * (1 - p),
      a[1] * p + b[1] * (1 - p),
      a[2] * p + b[2] * (1 - p),
    ];
  }
  assert.fail(`unsupported colour value: ${value}`);
}

/** luminance is the WCAG relative luminance of an sRGB colour. */
function luminance([r, g, b]: RGB): number {
  const lin = (channel: number): number => {
    const v = channel / 255;
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

function contrast(a: RGB, b: RGB): number {
  const la = luminance(a);
  const lb = luminance(b);
  const [hi, lo] = la > lb ? [la, lb] : [lb, la];
  return (hi + 0.05) / (lo + 0.05);
}

// ---- fixture contract ----

test("fixture: the real bootstrap palettes are complete and amber first", () => {
  assert.ok(THEMES.length >= 2, "the fixture needs the real palette list");
  assert.equal(THEMES[0]?.name, "amber");
  assert.equal(fixture.theme.current, "amber");
  assert.equal(fixture.appearance.current, "auto");
  assert.ok(fixture.appearance.options.includes("dark"));
  assert.ok(fixture.appearance.options.includes("light"));
  assert.deepEqual(
    fixture.theme.options,
    THEMES.map((theme) => theme.name),
    "the exported theme options and the palette list disagree",
  );
  for (const theme of THEMES) {
    assert.equal(Object.keys(theme.colors).length, 16, `${theme.name}: dark palette is incomplete`);
    assert.equal(Object.keys(theme.light ?? {}).length, 16, `${theme.name}: light palette is incomplete`);
    for (const map of [theme.colors, theme.light ?? {}]) {
      for (const [role, value] of Object.entries(map)) {
        assert.ok(parseHex(value) !== null, `${theme.name}: ${role} is not a hex colour (${value})`);
      }
    }
  }
});

// ---- committed default equals the derived amber palette ----

test("default: app.css :root is EXACTLY the derived amber palette", () => {
  const app = readFileSync(join(here, "..", "src", "styles", "app.css"), "utf8");
  const rootMatch = /(?:^|\n)\s*:root\s*\{([\s\S]*?)\n\}/.exec(app);
  assert.ok(rootMatch, "app.css has no :root block");
  const declared = new Map<string, string>();
  for (const match of (rootMatch[1] as string).matchAll(/(--[a-z0-9-]+)\s*:\s*([^;]+);/g)) {
    declared.set(match[1] as string, (match[2] as string).replace(/\s+/g, " ").trim());
  }
  const amber = resolveTheme(THEMES, "amber") as ThemeInfo;
  const derived = deriveThemeVariables(amber, false);
  for (const name of DERIVED_THEME_VARS) {
    assert.ok(declared.has(name), `app.css :root does not define ${name}`);
    const expected = (derived[name] as string).replace(/\s+/g, " ").trim();
    assert.equal(declared.get(name), expected, `app.css :root ${name} differs from the derived amber value`);
  }
  // The raw palette anchor: the committed background is the fixture's amber one.
  assert.equal(declared.get("--bg"), amber.colors["background"]);
});

test("default: every theme and appearance has its own derived set", () => {
  const amber = deriveThemeVariables(resolveTheme(THEMES, "amber") as ThemeInfo, false);
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const variables = deriveThemeVariables(theme, light);
      for (const name of THEME_VARIABLE_CONTRACT) {
        assert.ok(variables[name] !== undefined, `${theme.name} light=${light}: ${name} missing`);
      }
      assert.equal(variables["color-scheme"], light ? "light" : "dark");
      // No value may depend on an undefined var(): the style root is standalone.
      for (const [name, value] of Object.entries(variables)) {
        assert.ok(!value.includes("var("), `${theme.name} light=${light}: ${name} still references a CSS variable`);
      }
      if (theme.name !== "amber") {
        assert.notDeepEqual(variables, amber, `${theme.name} light=${light} derives the amber set`);
        assert.notEqual(variables["--bg"], amber["--bg"], `${theme.name} light=${light} kept the amber background`);
      }
    }
  }
});

// ---- WCAG contrast table ----

test("contrast: every real palette meets the page's WCAG thresholds", () => {
  // pair: [label, foreground variable, background variable, minimum ratio]
  const pairs: ReadonlyArray<readonly [string, string, string, number]> = [
    ["text on background", "--text", "--bg", 7],
    ["text on panel", "--text", "--panel", 7],
    ["muted on panel", "--muted", "--panel", 4.5],
    ["input text on input background", "--input-text", "--input-bg", 7],
    ["primary button text on accent", "--accent-contrast", "--accent", 4.5],
    ["link on panel", "--link", "--panel", 4.5],
    ["accent text on panel", "--accent", "--panel", 4.5],
    ["danger on panel", "--bad", "--panel", 4.5],
    ["success on panel", "--ok", "--panel", 4.5],
  ];
  const failures: string[] = [];
  const report: string[] = [];
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const appearance = light ? "light" : "dark";
      const variables = deriveThemeVariables(theme, light);
      const resolved = new Map<string, RGB>();
      for (const name of new Set(pairs.flatMap((pair) => [pair[1], pair[2]]))) {
        const value = variables[name];
        assert.ok(value !== undefined, `${theme.name} ${appearance}: ${name} is not derived`);
        resolved.set(name, resolveColor(value));
      }
      const row: string[] = [];
      for (const [label, fgName, bgName, minimum] of pairs) {
        const ratio = contrast(resolved.get(fgName) as RGB, resolved.get(bgName) as RGB);
        row.push(`${label}=${ratio.toFixed(2)}`);
        if (ratio < minimum) {
          failures.push(`${theme.name} ${appearance}: ${label} ${ratio.toFixed(2)} < ${minimum}`);
        }
      }
      report.push(`${theme.name} ${appearance}: ${row.join("  ")}`);
    }
  }
  // The measured table is useful evidence in the test output (the final report
  // repeats it); diagnostics only show on failure in some runners.
  for (const line of report) {
    process.stdout.write(`contrast ${line}\n`);
  }
  assert.deepEqual(failures, [], `contrast failures:\n${failures.join("\n")}`);
});


// ---------------------------------------------------------------------------
// The new page: its text colours on its four surfaces, in all six themes.
// ---------------------------------------------------------------------------

/** Every rule of the page outside @media, app.css first. */
const PAGE_RULES = ((): readonly { readonly selectors: readonly string[]; readonly body: string }[] => {
  const src = join(here, "..", "src");
  const files = [
    join(src, "styles", "app.css"),
    join(src, "styles.css"),
    ...readdirSync(join(src, "styles")).filter((name) => name.endsWith(".css") && name !== "app.css").map((name) => join(src, "styles", name)),
  ];
  return files.flatMap((file) => {
    const css = readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, "").replace(/@media[^{]*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g, "");
    return [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((match) => ({
      selectors: (match[1] as string).split(",").map((part) => part.replace(/\s+/g, " ").trim()),
      body: match[2] as string,
    }));
  });
})();

/** ruleValue is the last value the page gives a selector, or "". */
function ruleValue(selector: string, property: "color" | "background"): string {
  let value = "";
  for (const rule of PAGE_RULES) {
    if (rule.selectors.includes(selector)) {
      value = new RegExp(`(?:^|[;\\s])${property}:\\s*([^;]+)`).exec(rule.body)?.[1]?.trim() ?? value;
    }
  }
  return value;
}

// [text variable, surface variable, minimum, the rule that sets the text, the
// rule that paints the surface under it]. --well is the same colour as --bg.
const PAGE_PAIRS: ReadonlyArray<readonly [string, string, number, string, string]> = [
  ["--text", "--bg", 7, ".sidebar", ".sidebar"],
  ["--text-soft", "--bg", 4.5, ".work-row__detail", ".work-row__detail"],
  ["--muted", "--bg", 4.5, ".sb-foot__clear", ".sidebar"],
  ["--accent", "--bg", 4.5, ".sb-row__mark--active", ".sidebar"],
  ["--ok", "--bg", 4.5, ".sb-row__text--kept", ".sidebar"],
  ["--bad", "--bg", 4.5, ".sb-action--danger:hover", ".sidebar"],
  ["--warn", "--bg", 4.5, ".sb-row__text--waiting", ".sidebar"],
  ["--text", "--panel", 7, "body", ".main"],
  ["--text-soft", "--panel", 4.5, ".stage__label", ".main"],
  ["--muted", "--panel", 4.5, ".work-row__target", ".main"],
  ["--accent", "--panel", 4.5, ".work-row__timer", ".main"],
  ["--ok", "--panel", 4.5, ".work-files__added", ".main"],
  ["--bad", "--panel", 4.5, ".work-row__side--error", ".main"],
  ["--warn", "--panel", 4.5, ".work-row__side--waiting", ".main"],
  ["--text", "--panel-2", 7, ".home-starter", ".home-starter"],
  ["--text-soft", "--panel-2", 4.5, ".notice", ".notice"],
  ["--muted", "--panel-2", 4.5, ".work-row__target", ".work-row--opens:hover"],
  ["--accent", "--panel-2", 4.5, ".badge--active", ".badge"],
  ["--ok", "--panel-2", 4.5, ".badge--ok", ".badge"],
  ["--bad", "--panel-2", 4.5, ".work-row__side--error", ".work-row--opens:hover"],
  ["--warn", "--panel-2", 4.5, ".work-row__side--waiting", ".work-row--opens:hover"],
  ["--text", "--panel-3", 7, ".tab--active", ".tab--active"],
  ["--text-soft", "--panel-3", 4.5, ".card__quiet", ".card"],
  ["--muted", "--panel-3", 4.5, ".composer__text::placeholder", ".composer"],
  ["--accent", "--panel-3", 4.5, ".glyph--run", ".card"],
  ["--ok", "--panel-3", 4.5, ".lines__added", ".card"],
  ["--bad", "--panel-3", 4.5, ".ran__side--bad", ".card"],
  ["--warn", "--panel-3", 4.5, ".ran__side--warn", ".card"],
  ["--accent-contrast", "--accent", 4.5, ".button--primary", ".button--primary"],
  ["--accent-contrast", "--accent", 4.5, ".composer__send", ".composer__send"],
];

test("contrast: the text colours of the new page on its four surfaces, six themes, dark and light", () => {
  assert.deepEqual(THEMES.map((theme) => theme.name), ["amber", "glacier", "nebula", "jade", "rose", "mono"]);
  const texts = ["--text", "--text-soft", "--muted", "--accent", "--ok", "--bad", "--warn"];
  for (const surface of ["--bg", "--panel", "--panel-2", "--panel-3"]) {
    assert.deepEqual(PAGE_PAIRS.filter((pair) => pair[1] === surface).map((pair) => pair[0]), texts, `every text colour on ${surface}`);
  }
  // The rules really use the pair, so the list cannot outlive the page.
  for (const [text, surface, , textRule, surfaceRule] of PAGE_PAIRS) {
    assert.equal(ruleValue(textRule, "color"), `var(${text})`, `${textRule} does not use ${text}`);
    const painted = ruleValue(surfaceRule, "background");
    const wanted = surface === "--bg" ? ["var(--bg)", "var(--well)"] : [`var(${surface})`];
    assert.ok(wanted.includes(painted), `${surfaceRule} is painted ${painted || "with nothing"}, not ${surface}`);
  }
  const failures: string[] = [];
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const variables = deriveThemeVariables(theme, light);
      assert.equal(variables["--well"], variables["--bg"], "--well is the colour of --bg");
      for (const [text, surface, minimum, textRule] of PAGE_PAIRS) {
        const ratio = contrast(resolveColor(variables[text] as string), resolveColor(variables[surface] as string));
        if (ratio < minimum) {
          failures.push(`${theme.name} ${light ? "light" : "dark"}: ${text} on ${surface} (${textRule}) ${ratio.toFixed(2)} < ${minimum}`);
        }
      }
    }
  }
  assert.deepEqual(failures, []);
});

// ---------------------------------------------------------------------------
// WEB-32b: the readable-answer components meet the same WCAG bar in all themes.
// ---------------------------------------------------------------------------

test("WEB-32b readability: work rows, chips, answer, code header, file view and reason card contrast", () => {
  // [label, foreground variable, background variable, minimum ratio]
  const pairs: ReadonlyArray<readonly [string, string, string, number]> = [
    // A verb has the text colour whatever the action is; a done chip is muted.
    ["work verb", "--text", "--panel", 7],
    ["work verb under the pointer", "--text", "--panel-2", 7],
    ["work done chip", "--muted", "--panel", 4.5],
    ["work running chip", "--accent", "--panel", 4.5],
    ["work failed chip", "--bad", "--panel", 4.5],
    ["work cancelled chip", "--warn", "--panel", 4.5],
    ["work narration", "--text", "--panel", 7],
    ["answer text", "--text", "--panel", 7],
    ["answer footer meta", "--muted", "--panel", 4.5],
    ["code block header", "--muted", "--well", 4.5],
    ["code block text", "--text", "--well", 7],
    ["file view path", "--text", "--panel", 7],
    ["file view line numbers", "--faint", "--panel", 4.5],
    ["reason card text", "--bad", "--panel", 4.5],
  ];
  assert.ok(THEMES.length === 6, `expected 6 themes, got ${THEMES.length}`);
  const failures: string[] = [];
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const appearance = light ? "light" : "dark";
      const variables = deriveThemeVariables(theme, light);
      const resolved = new Map<string, RGB>();
      for (const name of new Set(pairs.flatMap((pair) => [pair[1], pair[2]]))) {
        const value = variables[name];
        assert.ok(value !== undefined, `${theme.name} ${appearance}: ${name} is not derived`);
        resolved.set(name, resolveColor(value));
      }
      for (const [label, fgName, bgName, minimum] of pairs) {
        const ratio = contrast(resolved.get(fgName) as RGB, resolved.get(bgName) as RGB);
        if (ratio < minimum) {
          failures.push(`${theme.name} ${appearance}: ${label} ${ratio.toFixed(2)} < ${minimum}`);
        }
      }
    }
  }
  assert.deepEqual(failures, []);
  // The page's stylesheets actually style these surfaces.
  for (const [selector, color] of [
    [".work-row__verb", ""],
    [".work-row--narration", ""],
    [".work-chip", "var(--muted)"],
    [".work-chip--running", "var(--accent)"],
    [".work-chip--failed", "var(--bad)"],
    [".work-chip--cancelled", "var(--warn)"],
    [".answer-footer", "var(--muted)"],
    [".answer__failure strong", "color-mix(in srgb, var(--bad) 86%, var(--text))"],
    [".code-block__bar", "var(--muted)"],
    [".file-view__path", "var(--text)"],
    [".file-view__gutter", "var(--faint)"],
  ] as const) {
    assert.ok(PAGE_RULES.some((rule) => rule.selectors.includes(selector)), `${selector} has no rule`);
    assert.equal(ruleValue(selector, "color"), color, `the text colour of ${selector}`);
  }
  assert.equal(ruleValue(".code-block", "background"), "var(--well)");
  assert.equal(ruleValue(".main", "background"), "var(--panel)");
});

test("state text on its own tint reaches 4.5:1 in every theme", () => {
  // [the rule that sets the text, the tint under it]
  const tinted = [
    [".banner--error", "--bad-soft"],
    [".answer__failure strong", "--bad-soft"],
    [".answer__failure--warning strong", "--warn-soft"],
    [".boot__mark", "--warn-soft"],
    [".tag--ok", "--ok-soft"],
  ] as const;
  const failures: string[] = [];
  for (const theme of THEMES) {
    for (const light of [false, true]) {
      const variables = deriveThemeVariables(theme, light);
      const resolve = (value: string): RGB => resolveColor(value.replace(/var\((--[\w-]+)\)/g, (_, name: string) => variables[name] ?? "").replaceAll("transparent", variables["--panel"] ?? "")); // on the panel
      for (const [selector, tint] of tinted) {
        const color = ruleValue(selector, "color");
        assert.notEqual(color, "", `${selector} sets no text color`);
        const ratio = contrast(resolve(color), resolve(`var(${tint})`));
        if (ratio < 4.5) {
          failures.push(`${theme.name} ${light ? "light" : "dark"}: ${selector} ${ratio.toFixed(2)}`);
        }
      }
    }
  }
  assert.deepEqual(failures, []);
});
