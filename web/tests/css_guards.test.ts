// WEB-27 P1/P2 structural CSS guards (no Chromium): the tree has no browser, so
// the layout and control contracts are proven by parsing web/src/styles/*.css.
//
//   - P1: a collapsed shell must never leave <main> in the zero-width sidebar
//     column; narrow-window overlay behaviour must stay.
//   - P2: every text-like input, textarea and select has ONE global readable
//     style (input variables, visible focus ring, placeholder, disabled state),
//     and .field label styling never tints the control text.
//   - Q4: the global control rules are zero-specificity (:where) so the
//     component styles (e.g. .sx-search__input) win; app.css is imported
//     before App so the component stylesheets land after it; and the built
//     internal/web/dist/assets/app.css keeps the app.css default block before
//     the component rules.
//   - Q13: the page relies on the render-blocking app.css link only — no inline
//     <style> and no inline <script> in index.html or the built index.html, so
//     the strict CSP (style-src 'self') keeps working without 'unsafe-inline'.
//   - Default: the committed pre-bootstrap default in app.css is the amber
//     palette.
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

/** expandedParts returns a selector list plus the parts of any :where(...) wrapper. */
function expandedParts(selector: string): string[] {
  const expanded: string[] = [];
  for (const part of splitSelectors(selector)) {
    expanded.push(part);
    if (!part.startsWith(":where(")) {
      continue;
    }
    let depth = 0;
    let close = -1;
    for (let i = ":where(".length - 1; i < part.length; i += 1) {
      if (part[i] === "(") {
        depth += 1;
      } else if (part[i] === ")") {
        depth -= 1;
        if (depth === 0) {
          close = i;
          break;
        }
      }
    }
    if (close < 0) {
      continue;
    }
    const suffix = part.slice(close + 1);
    for (const inner of splitSelectors(part.slice(":where(".length, close))) {
      expanded.push(`${inner}${suffix}`);
    }
  }
  return expanded;
}

function appCss(): string {
  return readFileSync(join(stylesDir, "app.css"), "utf8");
}

/** pageCss is one other stylesheet of the page (the chat, the side column). */
function pageCss(name: string): string {
  return readFileSync(join(stylesDir, name), "utf8");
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
    // global control rule (the one that paints the input background). Its
    // selectors are zero-specificity :where(...) lists, so expand them.
    const rule = rules.find(
      (candidate) =>
        expandedParts(candidate.selector).includes(selector) &&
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
      expandedParts(candidate.selector).some((part) => part.endsWith(":focus-visible")) &&
      expandedParts(candidate.selector).some((part) => part.startsWith("input")) &&
      (candidate.declarations["outline"] ?? "").includes("var(--focus-ring)"),
  );
  assert.ok(focus, "controls have no :focus-visible ring using var(--focus-ring)");
  assert.ok(
    rules.some(
      (candidate) =>
        expandedParts(candidate.selector).some((part) => part.includes("::placeholder")) &&
        (candidate.declarations["color"] ?? "").length > 0 &&
        candidate.declarations["opacity"] === "1",
    ),
    "no visible placeholder rule",
  );
  assert.ok(
    rules.some(
      (candidate) =>
        expandedParts(candidate.selector).some((part) => part.endsWith(":disabled")) &&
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
  // The panel, a row and a card are the design's mixes of the two surfaces.
  assert.equal(root["--panel"], "color-mix(in srgb, #2B1B09 62%, #1A1005)");
  assert.equal(root["--panel-2"], "color-mix(in srgb, #2B1B09 91%, #B8966A)");
  assert.equal(root["--panel-3"], "color-mix(in srgb, #2B1B09 80%, #B8966A)");
  assert.ok((root["--accent"] ?? "").includes("#FFA033"), "the default accent is not the amber palette accent");
  for (const name of DERIVED_THEME_VARS) {
    assert.ok(root[name] !== undefined, `app.css :root does not define ${name}`);
  }
  assert.equal(root["--control-h"], "36px");
  assert.equal(root["--radius-sm"], "8px");
});

/** assertNoInlineCode enforces the strict-CSP page contract for one index.html. */
function assertNoInlineCode(html: string, label: string): void {
  assert.doesNotMatch(html, /<style[\s>]/i, `${label} has an inline <style> block (style-src 'self' forbids it)`);
  const inlineScripts = [...html.matchAll(/<script\b[^>]*>/gi)].filter((match) => !/\bsrc\s*=/.test(match[0]));
  assert.deepEqual(inlineScripts.map((match) => match[0]), [], `${label} has an inline <script>`);
}

/** assertBootMetas keeps the non-colour boot metadata that prevents a flash. */
function assertBootMetas(html: string, label: string): void {
  assert.match(html, /<meta name="color-scheme" content="dark" \/>/, `${label} has no dark color-scheme meta`);
  assert.match(html, /<meta name="theme-color"/, `${label} has no theme-color meta`);
  assert.match(html, /<meta name="viewport"/, `${label} has no viewport meta`);
}

test("Q13: web/index.html carries no inline style or script", () => {
  const html = readFileSync(join(webRoot, "index.html"), "utf8");
  assertNoInlineCode(html, "web/index.html");
  assertBootMetas(html, "web/index.html");
  // The page stylesheet is the render-blocking link Vite injects from the
  // app.css import; the source index.html only keeps the module entry script.
  assert.match(html, /<script type="module" src="\/src\/main\.tsx"><\/script>/);
});

test("Q13: the built internal/web/dist/index.html carries no inline style or script", () => {
  const distIndex = join(webRoot, "..", "internal", "web", "dist", "index.html");
  assert.ok(existsSync(distIndex), "the built internal/web/dist/index.html is missing");
  const html = readFileSync(distIndex, "utf8");
  assertNoInlineCode(html, "internal/web/dist/index.html");
  assertBootMetas(html, "internal/web/dist/index.html");
  // app.css must be a <link rel="stylesheet"> in the head (render-blocking),
  // not a script-injected style.
  assert.match(
    html,
    /<link rel="stylesheet"[^>]*href="\/assets\/app\.css"/,
    "the built index.html has no render-blocking app.css link",
  );
  assert.doesNotMatch(html, /app\.css[^<]*\.js/, "app.css is loaded as a script, not a stylesheet link");
});

/** specificity computes a selector's (ids, classes, elements) specificity. */
function specificity(selector: string): readonly [number, number, number] {
  let ids = 0;
  let classes = 0;
  let elements = 0;
  const text = selector.trim();
  let index = 0;
  const readBalanced = (openIndex: number): string => {
    let depth = 1;
    let cursor = openIndex + 1;
    while (cursor < text.length && depth > 0) {
      if (text[cursor] === "(") {
        depth += 1;
      } else if (text[cursor] === ")") {
        depth -= 1;
      }
      cursor += 1;
    }
    return text.slice(openIndex + 1, cursor - 1);
  };
  const addMax = (inner: string): void => {
    const parts = splitSelectors(inner);
    if (parts.length === 0) {
      return;
    }
    const specs = parts.map((part) => specificity(part));
    const best = specs.reduce((a, b) => (compareSpecificity(a, b) >= 0 ? a : b));
    ids += best[0];
    classes += best[1];
    elements += best[2];
  };
  while (index < text.length) {
    const ch = text[index] as string;
    if (ch === "#") {
      ids += 1;
      index += 1;
      while (index < text.length && /[-_a-zA-Z0-9]/.test(text[index] as string)) {
        index += 1;
      }
      continue;
    }
    if (ch === ".") {
      classes += 1;
      index += 1;
      while (index < text.length && /[-_a-zA-Z0-9]/.test(text[index] as string)) {
        index += 1;
      }
      continue;
    }
    if (ch === "[") {
      classes += 1;
      let depth = 1;
      index += 1;
      while (index < text.length && depth > 0) {
        if (text[index] === "[") {
          depth += 1;
        } else if (text[index] === "]") {
          depth -= 1;
        }
        index += 1;
      }
      continue;
    }
    if (ch === ":") {
      const isElement = text[index + 1] === ":";
      const start = index + (isElement ? 2 : 1);
      let cursor = start;
      while (cursor < text.length && /[-_a-zA-Z0-9]/.test(text[cursor] as string)) {
        cursor += 1;
      }
      const name = text.slice(start, cursor);
      if (text[cursor] === "(") {
        const inner = readBalanced(cursor);
        cursor += inner.length + 2;
        if (name === "where") {
          // :where() always contributes zero specificity.
        } else if (name === "not" || name === "is" || name === "has" || name === "matches") {
          addMax(inner);
        } else {
          classes += 1;
        }
      } else {
        if (isElement) {
          elements += 1;
        } else {
          classes += 1;
        }
      }
      index = cursor;
      continue;
    }
    if (/[a-zA-Z]/.test(ch)) {
      let cursor = index;
      while (cursor < text.length && /[-_a-zA-Z0-9]/.test(text[cursor] as string)) {
        cursor += 1;
      }
      const name = text.slice(index, cursor);
      if (name.length > 0 && text[cursor] !== "(") {
        elements += 1;
      }
      index = cursor;
      continue;
    }
    index += 1;
  }
  return [ids, classes, elements];
}

function compareSpecificity(
  a: readonly [number, number, number],
  b: readonly [number, number, number],
): number {
  for (let i = 0; i < 3; i += 1) {
    const left = a[i] as number;
    const right = b[i] as number;
    if (left !== right) {
      return left - right;
    }
  }
  return 0;
}

function specificityScore(selector: string): number {
  const [ids, classes, elements] = specificity(selector);
  return ids * 10000 + classes * 100 + elements;
}

/** controlSelectors returns the selector parts of the ONE global control rule. */
function globalControlRules(rules: Rule[]): Rule[] {
  return rules.filter(
    (rule) =>
      (rule.declarations["background"] ?? rule.declarations["background-color"] ?? "").includes("var(--input-bg)") ||
      rule.declarations["min-height"]?.includes("var(--control-h)") === true,
  );
}

/** matchesASearchInput reports whether a simple selector can hit input[type=search]. */
function matchesASearchInput(selector: string): boolean {
  const text = selector.trim();
  if (text.startsWith(":where(")) {
    const inner = text.slice(":where(".length, -1);
    return splitSelectors(inner).some((part) => matchesASearchInput(part));
  }
  if (findMatchingBracket(text, "]") >= 0) {
    return /^\s*input\b/.test(text) && /type\s*=\s*["']?search/.test(text) && !/::|:hover|:focus|:disabled|:not\(\[type/.test(text);
  }
  return false;
}

function findMatchingBracket(text: string, close: string): number {
  let depth = 0;
  const open = close === "]" ? "[" : "(";
  for (let i = 0; i < text.length; i += 1) {
    if (text[i] === open) {
      depth += 1;
    } else if (text[i] === close) {
      depth -= 1;
      if (depth === 0) {
        return i;
      }
    }
  }
  return -1;
}

test("Q4(a): every global control selector is wrapped in :where()", () => {
  const app = parseCss(appCss());
  const controlRules = globalControlRules(app);
  assert.ok(controlRules.length > 0, "no global control rule found in app.css");
  for (const rule of controlRules) {
    for (const part of splitSelectors(rule.selector)) {
      assert.match(part, /^:where\(/, `global control selector is not zero-specificity: ${part}`);
    }
  }
  // The focus/placeholder/disabled behaviour is preserved as zero-specificity
  // global rules too (a component can still override them deliberately).
  for (const rule of app) {
    for (const part of splitSelectors(rule.selector)) {
      if (!/^:where\(|^\s*(input|textarea|select)\b/.test(part)) {
        continue;
      }
      const mentionsControl = /(input|textarea|select)/.test(part);
      const declaresGlobalControl = Object.keys(rule.declarations).some((property) =>
        ["outline", "box-shadow", "min-height", "caret-color", "accent-color", "resize"].includes(property) ||
        (property === "color" && (rule.declarations["color"] ?? "").includes("var(--faint)")) ||
        (property === "opacity" && (rule.declarations["opacity"] ?? "") === "1"),
      );
      if (mentionsControl && declaresGlobalControl) {
        assert.match(part, /^:where\(/, `control behaviour selector is not zero-specificity: ${part}`);
      }
    }
  }
  // A bare component class must be able to win: .sx-search__input is (0,1,0).
  assert.ok(specificityScore(".sx-search__input") > 0);
});

test("Q4(a): the global control rules compute to zero specificity", () => {
  const app = parseCss(appCss());
  for (const rule of globalControlRules(app)) {
    for (const part of splitSelectors(rule.selector)) {
      assert.equal(specificityScore(part), 0, `global control selector keeps specificity: ${part}`);
    }
  }
});

test("Q4(b): main.tsx imports app.css BEFORE App", () => {
  const main = readFileSync(join(webRoot, "src", "main.tsx"), "utf8");
  const cssImport = main.indexOf('import "./styles/app.css"');
  const appImport = main.indexOf('import { App } from "./App"');
  assert.ok(cssImport >= 0, "main.tsx does not import app.css");
  assert.ok(appImport >= 0, "main.tsx does not import App");
  assert.ok(cssImport < appImport, "app.css is imported after App, so it lands LAST in the bundle and overrides the component stylesheets");
});

test("Q4(b): .sx-search__input padding-left wins the bundle cascade", () => {
  // Bundle order after the main.tsx fix: app.css (imported by main first), then
  // the component stylesheets pulled in by App's import graph.
  const order = ["app.css", "settings.css", "picker.css", "sidebar.css"];
  const rules: Array<{ order: number; specificity: number; value: string }> = [];
  for (const [index, file] of order.entries()) {
    const text = readFileSync(join(stylesDir, file), "utf8");
    for (const rule of parseCss(text)) {
      const parts = splitSelectors(rule.selector);
      let value: string | undefined;
      if (rule.declarations["padding-left"] !== undefined) {
        value = rule.declarations["padding-left"];
      } else if (rule.declarations["padding"] !== undefined) {
        const partsOfPadding = (rule.declarations["padding"] as string).trim().split(/\s+/);
        value = partsOfPadding.length >= 3 ? (partsOfPadding[3] as string) : partsOfPadding[0];
        if (partsOfPadding.length === 2) {
          value = partsOfPadding[0];
        }
        if (value === "0") {
          value = partsOfPadding[0];
        }
      }
      if (value === undefined) {
        continue;
      }
      const selector = parts.find((part) => part === ".sx-search__input" || matchesASearchInput(part));
      if (selector === undefined) {
        continue;
      }
      rules.push({ order: index, specificity: specificityScore(selector), value });
    }
  }
  let winner: { order: number; specificity: number; value: string } | null = null;
  for (const candidate of rules) {
    if (
      winner === null ||
      candidate.specificity > winner.specificity ||
      (candidate.specificity === winner.specificity && candidate.order >= winner.order)
    ) {
      winner = candidate;
    }
  }
  assert.ok(winner !== null, "no rule sets the search input padding");
  assert.equal(winner.value, "32px", `.sx-search__input padding-left lost the cascade (winner ${JSON.stringify(winner)})`);
});

test("Q4(c): the built app.css keeps the default block before the component rules", () => {
  const distCss = join(webRoot, "..", "internal", "web", "dist", "assets", "app.css");
  assert.ok(existsSync(distCss), "the built internal/web/dist/assets/app.css is missing");
  const text = readFileSync(distCss, "utf8");
  const root = text.search(/:root\s*\{/);
  assert.ok(root >= 0, "the built app.css has no :root default block");
  for (const marker of [".sx-", ".ws-pane", ".project__collapse"]) {
    const index = text.indexOf(marker);
    assert.ok(index >= 0, `the built app.css has no ${marker} rule`);
    assert.ok(
      root < index,
      `the app.css :root default comes AFTER the first ${marker} rule; the Lead must rebuild internal/web/dist after merging track B`,
    );
  }
});

/** gridTemplate extracts one grid-template-* declaration from a rule. */
function gridTemplate(rule: Rule | undefined, property: string): string {
  assert.ok(rule !== undefined, `missing rule for ${property}`);
  return (rule.declarations[property] ?? "").replace(/\s+/g, " ").trim();
}

/** findTop finds a top-level rule whose selector list contains exactly the selector. */
function findTop(rules: Rule[], selector: string): Rule | undefined {
  return rules.find((rule) => rule.media === null && splitSelectors(rule.selector).includes(selector));
}

test("Q3: the shell has two columns, and the side column stands inside main", () => {
  const top = topLevelRules(parseCss(appCss()));
  const shell = findTop(top, ".shell");
  assert.ok(shell, "app.css has no .shell rule");
  assert.equal(shell.declarations["display"], "grid");
  assert.equal(gridTemplate(shell, "grid-template-rows"), "minmax(0, 1fr)");
  // 0.7.1 A13: the columns read the resize widths, 264px/288px by default.
  assert.equal(gridTemplate(shell, "grid-template-columns"), "var(--layout-sidebar-w, 264px) minmax(0, 1fr)");
  assert.equal(gridTemplate(shell, "grid-template-areas"), '"sidebar main"');

  const collapsed = findTop(top, ".shell--sidebar-collapsed");
  assert.ok(collapsed, "app.css has no .shell--sidebar-collapsed rule");
  assert.equal(gridTemplate(collapsed, "grid-template-columns"), "minmax(0, 1fr)");
  assert.equal(gridTemplate(collapsed, "grid-template-areas"), '"main"');
  assert.equal(findTop(top, ".sidebar")?.declarations["grid-area"], "sidebar");
  assert.equal(findTop(top, ".main")?.declarations["grid-area"], "main");
  // No rule gives the shell a third column again.
  for (const rule of parseCss(appCss())) {
    if (rule.selector.includes(".shell")) {
      assert.ok(!(rule.declarations["grid-template-areas"] ?? "").includes("panel"), `${rule.selector} has a panel area`);
      assert.ok(!(rule.declarations["grid-template-columns"] ?? "").includes("--layout-panel-w"), `${rule.selector} has a panel column`);
    }
  }

  const side = topLevelRules(parseCss(pageCss("side.css")));
  const body = findTop(side, ".main__body");
  assert.ok(body, "side.css has no .main__body rule");
  assert.equal(body.declarations["display"], "grid");
  assert.equal(body.declarations["position"], "relative", "the line of the file panel starts below the header");
  assert.equal(body.declarations["min-height"], "0");
  assert.equal(gridTemplate(body, "grid-template-columns"), "minmax(0, 1fr)");
  assert.equal(gridTemplate(body, "grid-template-rows"), "minmax(0, 1fr)");
  assert.equal(gridTemplate(findTop(side, ".main__body--side"), "grid-template-columns"), "minmax(0, 1fr) var(--layout-panel-w, 288px)");
  const panel = findTop(side, ".right-panel");
  assert.ok(panel, "side.css has no .right-panel rule");
  assert.equal(panel.declarations["position"], "relative", "the side column is in the flow of main");
  assert.equal(panel.declarations["overflow-y"], "auto", "the side column scrolls on its own");
  assert.equal(panel.declarations["overflow-x"], "hidden");
  assert.equal(panel.declarations["min-width"], "0");
});

test("Q3: at the narrow breakpoint the side column stands under the page, and a file covers it", () => {
  const narrow = parseCss(pageCss("side.css")).filter((rule) => rule.media !== null && rule.media.includes("max-width: 900px"));
  const at = (selector: string): Record<string, string> => {
    const rule = narrow.find((candidate) => splitSelectors(candidate.selector).includes(selector));
    assert.ok(rule, `side.css has no narrow rule for ${selector}`);
    return rule.declarations;
  };
  const body = at(".main__body--side");
  assert.equal(body["display"], "block");
  assert.equal(body["overflow-y"], "auto", "page and column scroll as one");
  assert.equal(at(".main__body--side .main__page")["height"], "100%", "the page keeps the whole height");
  const panel = at(".right-panel");
  assert.equal(panel["overflow"], "visible", "no scroller inside the scroller");
  assert.equal(panel["position"], undefined, "the side column is no overlay");
  const file = at(".right-panel--file");
  // It stands in .main__body, so the header above it can still be used, and the
  // sidebar (30) with its backdrop (20) opens over it.
  assert.equal(file["position"], "absolute");
  assert.equal(file["z-index"], "15");
  assert.equal(file["width"], "min(420px, 100%)");
  assert.equal(file["background"], "var(--panel)", "an open file is not see-through");
  // The narrow shell itself is one column.
  const shells = parseCss(appCss()).filter(
    (rule) => rule.media !== null && rule.media.includes("max-width: 900px") && splitSelectors(rule.selector).includes(".shell"),
  );
  const areas = shells.find((rule) => rule.declarations["grid-template-areas"] !== undefined);
  assert.equal(gridTemplate(areas, "grid-template-areas"), '"main"');
  for (const rule of shells.filter((candidate) => candidate.declarations["grid-template-columns"] !== undefined)) {
    assert.equal(gridTemplate(rule, "grid-template-columns"), "minmax(0, 1fr)");
  }
});

test("Q3: every .shell child is a grid item or positioned out of the grid", () => {
  const top = topLevelRules(parseCss(appCss()));
  const rules = parseCss(appCss());
  // Direct children that are not grid areas MUST be removed from the grid.
  assert.equal(findTop(top, ".skip-link")?.declarations["position"], "absolute");
  assert.equal(findTop(top, ".resize-handle")?.declarations["position"], "absolute");
  assert.equal(findTop(top, ".shell__backdrop")?.declarations["display"], "none");
  const backdropNarrow = rules.find(
    (rule) =>
      rule.media !== null &&
      rule.media.includes("max-width: 900px") &&
      splitSelectors(rule.selector).includes(".shell--sidebar-open .shell__backdrop"),
  );
  assert.equal(backdropNarrow?.declarations["position"], "fixed");
  // The grid templates name exactly the children that are grid items, so no
  // other direct child can overflow unplaced.
  const owners = top
    .filter((rule) => rule.declarations["grid-area"] !== undefined)
    .map((rule) => `${rule.selector} ${rule.declarations["grid-area"]}`);
  assert.deepEqual(owners.sort(), [".main main", ".sidebar sidebar"]);
});

test("Q3: the z-index contract for the surfaces track B owns", () => {
  const rules = parseCss(appCss());
  const narrow = rules.filter((rule) => rule.media !== null && rule.media.includes("max-width: 900px"));
  const sidebar = narrow.find((rule) => splitSelectors(rule.selector).includes(".sidebar"));
  assert.equal(sidebar?.declarations["z-index"], "30", "the narrow sidebar overlay must be z-index 30");
  // An open file is the only part of the side column above the page (50, tested above).
  for (const [file, selector] of [
    ["app.css", ".overlay"],
    ["composer.css", ".slash-palette"],
  ] as const) {
    const rule = findTop(topLevelRules(parseCss(pageCss(file))), selector);
    assert.ok(rule, `no rule for menu/dialog surface ${selector}`);
    assert.equal(rule.declarations["z-index"], "60", `${selector} must sit above panels (z-index 60)`);
  }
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

// WEB-29 T3: the trajectory never scrolls horizontally, the event body keeps
// the token column from shrinking the summary, and the inspector tabs/padding
// fit their column. Structural proof only (no Chromium in this tree).
function selectorRules(rules: readonly Rule[], selector: string): Rule[] {
  return rules.filter((rule) => rule.selector.split(",").map((part) => part.trim()).includes(selector));
}

function mergedDeclarations(rules: readonly Rule[], selector: string): Record<string, string> {
  const merged: Record<string, string> = {};
  for (const rule of selectorRules(rules, selector)) {
    Object.assign(merged, rule.declarations);
  }
  return merged;
}

test("T3 the event row body and tokens keep the summary inside the list", () => {
  const rules = topLevelRules(parseCss(appCss()));
  const body = mergedDeclarations(rules, ".event-row__body");
  assert.match(body["flex"] ?? "", /^1\s+1\s+auto$/, ".event-row__body flex must be 1 1 auto");
  assert.equal(body["min-width"], "0", ".event-row__body needs min-width: 0");
  const list = mergedDeclarations(rules, ".event-list");
  assert.equal(list["grid-template-columns"], "minmax(0, 1fr)");
  const item = mergedDeclarations(rules, ".event-list > li");
  assert.equal(item["min-width"], "0", ".event-list > li needs min-width: 0");
  const tokens = mergedDeclarations(rules, ".event-row__tokens");
  assert.equal(tokens["flex"], "none", "tokens must not shrink/grow the body");
  assert.equal(tokens["text-align"], "right", "tokens are aligned right");
  assert.equal(tokens["white-space"], "nowrap", "tokens stay on one line");
});

test("T3 the trajectory and inspector columns never scroll horizontally", () => {
  const rules = topLevelRules(parseCss(appCss()));
  const main = mergedDeclarations(rules, ".trajectory__main");
  assert.equal(main["overflow-x"], "hidden", ".trajectory__main must hide horizontal overflow");
  const columns = mergedDeclarations(rules, ".trajectory");
  assert.equal(columns["grid-template-columns"], "minmax(0, 1fr) minmax(320px, 380px)");
  const inspector = mergedDeclarations(rules, ".inspector");
  assert.equal(inspector["overflow-x"], "hidden", ".inspector must hide horizontal overflow");
  const inspectorBody = mergedDeclarations(rules, ".inspector__body");
  assert.equal(inspectorBody["overflow-x"], "hidden", "inspector bodies wrap instead of scrolling sideways");
  // The tab row wraps or scrolls without a visible scrollbar: no tab is cut.
  const tabs = mergedDeclarations(rules, ".inspector .tabs");
  const wraps = tabs["flex-wrap"] === "wrap";
  const scrollsHidden = tabs["overflow-x"] === "auto" && tabs["scrollbar-width"] === "none";
  assert.ok(wraps || scrollsHidden, ".inspector .tabs must wrap or scroll with a hidden scrollbar");
  // Padding comes from .inspector only; the tab panel adds no side padding.
  const panel = mergedDeclarations(rules, ".inspector__panel");
  const padding = panel["padding"] ?? "";
  const parts = padding.split(/\s+/).filter(Boolean);
  const leftRightZero = parts.length >= 2 && (parts[1] === "0" || parts[1] === "0px");
  assert.ok(parts.length === 1 && (parts[0] === "0" || parts[0] === "0px") || leftRightZero || (panel["padding-left"] ?? "").startsWith("0") && (panel["padding-right"] ?? "").startsWith("0"),
    `.inspector__panel must not add horizontal padding: ${padding || "(none)"}`);
  const metaRows = mergedDeclarations(rules, ".inspector__meta--rows > div");
  assert.equal(metaRows["grid-template-columns"], "110px minmax(0, 1fr)", "inspector meta label column is 110px");
});

test("T3 the dead SVG-era timeline rules are gone", () => {
  const rules = parseCss(appCss());
  for (const rule of rules) {
    assert.ok(!/\.timeline\s+svg/.test(rule.selector), `dead SVG rule: ${rule.selector}`);
    assert.ok(!rule.selector.includes("timeline__lane-line"), `dead lane-line rule: ${rule.selector}`);
    if (rule.selector.startsWith(".timeline__bar")) {
      assert.equal(rule.declarations["fill"], undefined, `dead fill rule on ${rule.selector}`);
    }
  }
});


// WEB-29 T4: the page advertises the crisp SVG mark as its icon (no inline
// style/script, so the strict CSP keeps working).
test("T4 index.html links the shared SVG mark", () => {
  const source = readFileSync(join(webRoot, "index.html"), "utf8");
  assert.match(source, /<link rel="icon" type="image\/svg\+xml" href="\/favicon\.svg"\s*\/?>/, "index.html must advertise /favicon.svg");
});


// ---------------------------------------------------------------------------
// WEB-32b: no horizontal scroll outside tables and code; the readable-answer
// columns can always shrink (min-width: 0 / minmax(0, 1fr)).
// ---------------------------------------------------------------------------

/** The stylesheets of the chat page. */
const CHAT_PAGE = ["styles.css", "styles/app.css", "styles/chat.css", "styles/steps.css", "styles/ask.css", "styles/composer.css", "styles/side.css"];

test("WEB-32b layout: chat, work, answer and file view columns can shrink", () => {
  const rules = CHAT_PAGE.flatMap((file) => topLevelRules(parseCss(readFileSync(join(webRoot, "src", file), "utf8"))));
  for (const selector of [
    ".main",
    ".main__page",
    ".right-panel",
    ".chat-column",
    ".chat",
    ".work",
    ".work-row",
    ".answer",
    ".card",
    ".composer",
    ".file-view",
    ".file-view__scroll",
  ]) {
    assert.equal(mergedDeclarations(rules, selector)["min-width"], "0", `${selector} must allow shrinking (min-width: 0)`);
  }
  assert.equal(mergedDeclarations(rules, ".chat")["overflow-x"], "hidden", "the chat never scrolls sideways");
  // Only tables, code and output scroll horizontally.
  const scrollers = CHAT_PAGE.filter((file) => file !== "styles/app.css").flatMap((file) =>
    parseCss(readFileSync(join(webRoot, "src", file), "utf8"))
      .filter((rule) => rule.declarations["overflow-x"] === "auto" || rule.declarations["overflow"] === "auto")
      .flatMap((rule) => splitSelectors(rule.selector)),
  );
  assert.ok(scrollers.some((selector) => selector.includes("table-scroll")), "tables scroll in their own scroller");
  for (const selector of scrollers) {
    assert.match(
      selector,
      /table-scroll$|\.tool-table$|\.code-block__pre$|\bpre$|^pre\.|__code$|\.file-view__scroll$|\.check__output$|\.work-row__detail$|\.thinking__body$/,
      `unexpected horizontal scroller: ${selector}`,
    );
  }
});

test("a notice keeps its lines: the sandbox's list has one file per line", () => {
  const span = mergedDeclarations(topLevelRules(parseCss(pageCss("chat.css"))), ".notice span");
  assert.equal(span["white-space"], "pre-wrap");
  assert.equal(span["overflow-wrap"], "anywhere", "a long path does not widen the chat");
});

test("a message box: the focus ring stands around the whole box and not around its text", () => {
  for (const [file, box, field] of [["composer.css", ".composer:has(.composer__text:focus-visible)", ".composer__text:focus-visible"], ["teams.css", ".team-tell:has(input:focus-visible)", ".team-tell input:focus-visible"]] as const) {
    const rules = topLevelRules(parseCss(pageCss(file)));
    assert.equal(mergedDeclarations(rules, box)["outline"], "2px solid var(--accent)", file);
    assert.equal(mergedDeclarations(rules, field)["outline"], "none", file);
    assert.equal(mergedDeclarations(rules, field)["box-shadow"], "none", file);
  }
});
