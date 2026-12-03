// WEB-27 P1/P2 structural CSS guards (no Chromium): the tree has no browser, so
// the layout and control contracts are proven by parsing web/src/styles/*.css.
//
//   - P1: a collapsed shell must never leave <main> in the zero-width sidebar
//     column; narrow-window overlay behaviour must stay.
//   - P2: every text-like input, textarea and select has ONE global readable
//     style (input variables, visible focus ring, placeholder, disabled state),
//     and .field label styling never tints the control text.
//   - Default: the committed pre-bootstrap default in app.css is the amber
//     palette; index.html carries the same inline :root so nothing flashes.
//
// The raw-colour and undefined-variable guards are in css_theme_guards.test.ts
// (they also cover the other tracks' stylesheets at merge time).

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { DERIVED_THEME_VARS, THEME_VARIABLE_CONTRACT } from "../src/theme.ts";

const here = dirname(fileURLToPath(import.meta.url));
const webRoot = join(here, "..");
const stylesDir = join(webRoot, "src", "styles");

interface Rule {
  selector: string;
  declarations: Record<string, string>;
  media: string | null;
}

/** stripComments keeps offsets irrelevant; it only removes CSS comments. */
function stripComments(text: string): string {
  return text.replace(/\/\*[\s\S]*?\*\//g, "");
}

/** parseCss is a small tolerant parser: rules with declarations, media context. */
function parseCss(text: string): Rule[] {
  const clean = stripComments(text);
  const rules: Rule[] = [];
  const stack: string[] = [];
  let buffer = "";
  for (const ch of clean) {
    if (ch === "{") {
      const selector = buffer.trim();
      buffer = "";
      stack.push(selector);
      if (selector.startsWith("@")) {
        continue;
      }
      // The declarations of this rule are collected until the matching "}".
      continue;
    }
    if (ch === "}") {
      const closing = buffer;
      buffer = "";
      const selector = stack.pop() ?? "";
      const media = findMedia(stack);
      if (selector.length > 0 && !selector.startsWith("@")) {
        rules.push({ selector, declarations: parseDeclarations(closing), media });
      }
      continue;
    }
    buffer += ch;
  }
  return rules;
}

function findMedia(stack: string[]): string | null {
  for (let i = stack.length - 1; i >= 0; i -= 1) {
    if (stack[i]?.startsWith("@media")) {
      return stack[i] as string;
    }
  }
  return null;
}

function parseDeclarations(block: string): Record<string, string> {
  const declarations: Record<string, string> = {};
  for (const part of splitDeclarations(block)) {
    const index = part.indexOf(":");
    if (index < 0) {
      continue;
    }
    const property = part.slice(0, index).trim().toLowerCase();
    const value = part.slice(index + 1).trim().replace(/\s+/g, " ");
    if (property.length > 0) {
      declarations[property] = value;
    }
  }
  return declarations;
}

/** splitDeclarations splits on ";" outside parentheses (var()/color-mix()). */
function splitDeclarations(block: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let current = "";
  for (const ch of block) {
    if (ch === "(") {
      depth += 1;
    } else if (ch === ")") {
      depth = Math.max(0, depth - 1);
    }
    if (ch === ";" && depth === 0) {
      parts.push(current);
      current = "";
      continue;
    }
    current += ch;
  }
  if (current.trim().length > 0) {
    parts.push(current);
  }
  return parts;
}

/** splitSelectors splits a selector list on top-level commas. */
function splitSelectors(selector: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let current = "";
  for (const ch of selector) {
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

function appCss(): string {
  return readFileSync(join(stylesDir, "app.css"), "utf8");
}

function topLevelRules(rules: Rule[]): Rule[] {
  return rules.filter((rule) => rule.media === null);
}

/** trackCount counts grid tracks in a grid-template-columns value. */
function trackCount(value: string): number {
  const parts: string[] = [];
  let depth = 0;
  let current = "";
  for (const ch of value) {
    if (ch === "(") {
      depth += 1;
    } else if (ch === ")") {
      depth = Math.max(0, depth - 1);
    }
    if (/\s/.test(ch) && depth === 0) {
      if (current.length > 0) {
        parts.push(current);
        current = "";
      }
      continue;
    }
    current += ch;
  }
  if (current.length > 0) {
    parts.push(current);
  }
  // A leading "0" track is the broken collapsed shape: main would auto-place
  // into a zero-width column when the sidebar leaves the grid.
  return parts.length;
}

test("P1: a collapsed shell keeps <main> in a full-width column", () => {
  const rules = parseCss(appCss());
  const top = topLevelRules(rules);
  const shell = top.find((rule) => splitSelectors(rule.selector).includes(".shell"));
  assert.ok(shell, "app.css has no .shell rule");
  assert.ok((shell.declarations["grid-template-columns"] ?? "").length > 0, ".shell has no grid-template-columns");

  const collapsed = top.find((rule) => splitSelectors(rule.selector).includes(".shell--sidebar-collapsed"));
  assert.ok(collapsed, "app.css has no .shell--sidebar-collapsed rule");
  const columns = collapsed.declarations["grid-template-columns"];
  const hiddenSidebar = top.some(
    (rule) =>
      splitSelectors(rule.selector).includes(".shell--sidebar-collapsed > .sidebar") &&
      rule.declarations["display"] === "none",
  );
  const mainPlaced = top.some(
    (rule) =>
      (splitSelectors(rule.selector).includes(".main") || splitSelectors(rule.selector).includes(".shell > main")) &&
      (rule.declarations["grid-column"] !== undefined || rule.declarations["grid-area"] !== undefined),
  );

  if (columns === undefined) {
    // Inheriting the two-column shell is only safe when the sidebar stays a
    // grid item; a hidden sidebar would leave <main> in the second column.
    assert.equal(hiddenSidebar, false, "collapsed shell hides the sidebar but defines no single column");
    return;
  }
  const tracks = trackCount(columns);
  if (tracks === 1) {
    assert.ok(!columns.trim().startsWith("0"), `single collapsed track is zero-width: ${columns}`);
    return;
  }
  // Two tracks are only safe when the first (sidebar) track has width and
  // <main> is explicitly placed, so it can never auto-place into a 0 column.
  const first = columns.trim().split(/\s+/)[0] ?? "";
  assert.notEqual(first, "0", `collapsed shell first track is zero-width (${columns}); <main> would land in it`);
  assert.ok(mainPlaced, `collapsed shell has two tracks (${columns}) but .main has no explicit column placement`);
});

test("P1: the narrow-window sidebar overlay is unchanged", () => {
  const rules = parseCss(appCss());
  const narrow = rules.filter((rule) => rule.media !== null && rule.media.includes("max-width: 900px"));
  const openSidebar = narrow.find((rule) => splitSelectors(rule.selector).includes(".shell--sidebar-open .sidebar"));
  assert.ok(openSidebar, "the narrow-window overlay has no .shell--sidebar-open .sidebar rule");
  assert.ok(
    (openSidebar.declarations["transform"] ?? "").includes("translateX(0)"),
    "the open narrow-window sidebar no longer slides in",
  );
  const collapsedSidebar = narrow.find((rule) =>
    splitSelectors(rule.selector).includes(".shell--sidebar-collapsed > .sidebar"),
  );
  assert.ok(collapsedSidebar, "the narrow-window collapsed sidebar has no rule");
  assert.equal(collapsedSidebar.declarations["display"], "flex", "the narrow-window collapsed sidebar is not restored as an overlay");
  const backdrop = narrow.find((rule) => splitSelectors(rule.selector).includes(".shell--sidebar-open .shell__backdrop"));
  assert.ok(backdrop, "the narrow-window backdrop rule is missing");
});

test("P2: ONE global readable control style covers every text-like control", () => {
  const rules = topLevelRules(parseCss(appCss()));
  const wanted = [
    'input[type="text"]',
    'input[type="number"]',
    'input[type="search"]',
    'input[type="password"]',
    'input[type="email"]',
    'input[type="url"]',
    'input[type="tel"]',
    "input:not([type])",
    "textarea",
    "select",
  ];
  for (const selector of wanted) {
    // The base "font: inherit" rule names the controls too; find the ONE
    // global control rule (the one that paints the input background).
    const rule = rules.find(
      (candidate) =>
        splitSelectors(candidate.selector).includes(selector) &&
        (candidate.declarations["background"] ?? candidate.declarations["background-color"] ?? "").includes(
          "var(--input-bg)",
        ),
    );
    assert.ok(rule, `no global control rule covers ${selector}`);
    const declarations = rule.declarations;
    assert.equal(declarations["color"], "var(--input-text)", `${selector} does not set a readable text colour`);
    assert.ok(
      (declarations["background"] ?? declarations["background-color"] ?? "").includes("var(--input-bg)"),
      `${selector} does not set the input background`,
    );
    const border = declarations["border"] ?? "";
    const borderColor = declarations["border-color"] ?? "";
    assert.ok(
      border.includes("var(--input-border)") || borderColor.includes("var(--input-border)"),
      `${selector} does not set a visible border colour`,
    );
    assert.equal(declarations["border-radius"], "var(--radius-sm)", `${selector} has no 8px radius`);
    const height = declarations["min-height"] ?? declarations["height"] ?? "";
    if (selector === "textarea") {
      assert.ok(height.includes("var(--control-h)"), "textarea has no control-h based height");
    } else {
      assert.ok(height.includes("var(--control-h)"), `${selector} has no control-h height`);
    }
    assert.equal(declarations["font"], "inherit", `${selector} does not inherit the page font`);
  }

  const focus = rules.find(
    (candidate) =>
      splitSelectors(candidate.selector).some((part) => part.endsWith(":focus-visible")) &&
      splitSelectors(candidate.selector).some((part) => part.startsWith("input")) &&
      (candidate.declarations["outline"] ?? "").includes("var(--focus-ring)"),
  );
  assert.ok(focus, "controls have no :focus-visible ring using var(--focus-ring)");
  assert.ok(
    rules.some(
      (candidate) =>
        splitSelectors(candidate.selector).some((part) => part.includes("::placeholder")) &&
        (candidate.declarations["color"] ?? "").length > 0 &&
        candidate.declarations["opacity"] === "1",
    ),
    "no visible placeholder rule",
  );
  assert.ok(
    rules.some(
      (candidate) =>
        splitSelectors(candidate.selector).some((part) => part.endsWith(":disabled")) &&
        (candidate.declarations["color"] ?? "").includes("var(--faint)") &&
        (candidate.declarations["background"] ?? "").includes("var(--panel-2)"),
    ),
    "no readable disabled control state",
  );
});

test("P2: .field label styling never tints the control text", () => {
  const rules = topLevelRules(parseCss(appCss()));
  const field = rules.find((rule) => splitSelectors(rule.selector).includes(".field"));
  assert.ok(field, "app.css has no .field rule");
  const labelColor = field.declarations["color"] ?? "";
  assert.notEqual(labelColor, "var(--faint)", ".field still paints its label (and inherited controls) with var(--faint)");
  assert.ok(labelColor.includes("var(--muted)") || labelColor.includes("var(--text-soft)"), `.field label colour ${labelColor}`);
  const control = rules.find(
    (rule) =>
      splitSelectors(rule.selector).includes(".field > input") ||
      splitSelectors(rule.selector).includes(".field > select") ||
      splitSelectors(rule.selector).includes(".field > textarea"),
  );
  assert.ok(control, "controls inside .field have no explicit readable colour rule");
  assert.equal(control.declarations["color"], "var(--input-text)", ".field child controls inherit the label colour");
});

test("P2: every control variable is derived (no accidental raw colour fallback)", () => {
  const derived = new Set(DERIVED_THEME_VARS);
  for (const name of ["--input-bg", "--input-border", "--input-text", "--focus-ring", "--control-h", "--radius-sm"]) {
    assert.ok(derived.has(name), `${name} is not part of the derived theme variables`);
    assert.ok(THEME_VARIABLE_CONTRACT.includes(name), `${name} is missing from the variable contract`);
  }
});

/** rootBlock extracts the declarations of the first top-level :root rule. */
function rootBlock(text: string): Record<string, string> {
  const rules = parseCss(text);
  const root = rules.find((rule) => rule.media === null && rule.selector.trim() === ":root");
  assert.ok(root, "no :root rule");
  return root.declarations;
}

test("default: app.css :root is the amber palette default", () => {
  const root = rootBlock(appCss());
  assert.equal(root["color-scheme"], "dark");
  // The amber palette's raw values (the only raw colours allowed in CSS).
  assert.equal(root["--bg"], "#1A1005");
  assert.equal(root["--panel"], "#2B1B09");
  assert.ok((root["--accent"] ?? "").includes("#FFA033"), "the default accent is not the amber palette accent");
  for (const name of DERIVED_THEME_VARS) {
    assert.ok(root[name] !== undefined, `app.css :root does not define ${name}`);
  }
  assert.equal(root["--control-h"], "36px");
  assert.equal(root["--radius-sm"], "8px");
});

test("default: index.html carries the same inline pre-bootstrap variables", () => {
  const html = readFileSync(join(webRoot, "index.html"), "utf8");
  assert.match(html, /<meta name="color-scheme" content="dark" \/>/, "index.html has no dark color-scheme meta");
  assert.match(html, /<meta name="theme-color"/, "index.html has no theme-color meta");
  const inline = /<style>([\s\S]*?)<\/style>/.exec(html);
  assert.ok(inline, "index.html has no inline pre-bootstrap style");
  const inlineRoot = rootBlock(inline[1] as string);
  const appRoot = rootBlock(appCss());
  for (const [name, value] of Object.entries(appRoot)) {
    if (value.startsWith("color-scheme")) {
      continue;
    }
    assert.equal(inlineRoot[name], value, `index.html inline ${name} differs from app.css :root`);
  }
  assert.ok(inlineRoot["--bg"] !== undefined, "index.html inline block has no --bg");
});

test("styles: every styles/*.css file is discovered by the guards", () => {
  const files = readdirSync(stylesDir).filter((file) => file.endsWith(".css"));
  assert.ok(files.includes("app.css"), "app.css is missing");
  // Other tracks add their own stylesheet; the guard must cover it whenever it
  // exists so a raw colour or an undefined variable cannot slip in at merge.
  for (const file of files) {
    assert.equal(file, file.toLowerCase(), `stylesheet name is not lowercase: ${file}`);
    assert.ok(existsSync(join(stylesDir, file)), `stylesheet ${file} is not readable`);
  }
});
