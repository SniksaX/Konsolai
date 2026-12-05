// WEB-27 P3(d) theme guards over the committed stylesheets:
//
//   - RAW COLOUR GUARD: no #hex / rgb() / rgba() / hsl() / hsla() literal may
//     appear outside app.css's single :root default block. Every track's
//     styles/*.css is scanned, so a stylesheet that lands later is covered
//     automatically.
//   - UNDEFINED VARIABLE GUARD: every var(--x) in every styles/*.css must be a
//     variable theme.ts derives (DERIVED_THEME_VARS), and app.css's :root must
//     define all of them.
//
// The default values in :root are cross-checked against theme.ts for the amber
// palette by theme_contrast.test.ts (which also owns the WCAG contrast table).

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { DERIVED_THEME_VARS, THEME_VARIABLE_CONTRACT } from "../src/theme.ts";

const here = dirname(fileURLToPath(import.meta.url));
const stylesDir = join(here, "..", "src", "styles");

const RAW_COLOUR = /#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/g;

/** stylesFiles returns every stylesheet the page can load. */
function stylesFiles(): Array<{ name: string; text: string }> {
  return readdirSync(stylesDir)
    .filter((file) => file.endsWith(".css"))
    .sort()
    .map((name) => ({ name, text: readFileSync(join(stylesDir, name), "utf8") }));
}

function stripComments(text: string): string {
  return text.replace(/\/\*[\s\S]*?\*\//g, "");
}

/** rootBlocks returns [start,end) ranges of every top-level :root rule. */
function rootBlocks(text: string): Array<[number, number]> {
  const ranges: Array<[number, number]> = [];
  const rootRegex = /(?:^|\n)\s*:root\s*\{/g;
  let match: RegExpExecArray | null;
  while ((match = rootRegex.exec(text)) !== null) {
    const open = text.indexOf("{", match.index);
    let depth = 1;
    let index = open + 1;
    while (index < text.length && depth > 0) {
      const ch = text[index];
      if (ch === "{") {
        depth += 1;
      } else if (ch === "}") {
        depth -= 1;
      }
      index += 1;
    }
    ranges.push([open, index]);
  }
  return ranges;
}

/** rawColourHits lists raw colour literals outside the allowed ranges. */
function rawColourHits(text: string, allowed: ReadonlyArray<[number, number]>): string[] {
  const chars = [...text];
  for (const [start, end] of allowed) {
    for (let i = start; i < end && i < chars.length; i += 1) {
      if (chars[i] !== "\n") {
        chars[i] = " ";
      }
    }
  }
  const masked = chars.join("");
  const hits: string[] = [];
  masked.split("\n").forEach((lineText, index) => {
    for (const match of lineText.matchAll(RAW_COLOUR)) {
      hits.push(`${index + 1}: ${lineText.trim().slice(0, 80)} (${match[0]})`);
    }
  });
  return hits;
}

// ---- raw colour guard ----

test("raw colours: styles/*.css contains no raw colour outside app.css :root", () => {
  const files = stylesFiles();
  assert.ok(files.some((file) => file.name === "app.css"), "app.css is missing");
  for (const file of files) {
    const text = stripComments(file.text);
    const blocks = rootBlocks(text);
    if (file.name !== "app.css") {
      assert.equal(blocks.length, 0, `${file.name} declares its own :root; the default palette belongs to app.css only`);
      const hits = rawColourHits(text, []);
      assert.deepEqual(hits, [], `${file.name} contains raw colour literals; use var(--...) from the theme contract instead`);
      continue;
    }
    assert.equal(blocks.length, 1, "app.css must have exactly ONE :root default block");
    const hits = rawColourHits(text, blocks);
    assert.deepEqual(hits, [], "app.css has raw colour literals outside its :root default block");
  }
});

test("raw colours: the root default block only carries palette defaults", () => {
  const app = stripComments(stylesFiles().find((file) => file.name === "app.css")?.text ?? "");
  const blocks = rootBlocks(app);
  assert.equal(blocks.length, 1);
  const [start, end] = blocks[0] as [number, number];
  const block = app.slice(start, end);
  const values = [...block.matchAll(RAW_COLOUR)];
  assert.ok(values.length > 0, "the :root default block has no amber palette colours");
  // The block holds the baseline token values: it must not paint rules, only
  // declare custom properties.
  for (const line of block.split("\n")) {
    const trimmed = line.trim();
    if (trimmed.length === 0 || trimmed === "{" || trimmed === "}") {
      continue;
    }
    assert.match(
      trimmed,
      /^(--[a-z0-9-]+:|color-scheme:)/,
      `:root contains a non-variable declaration: ${trimmed}`,
    );
  }
});

// ---- undefined variable guard ----

// PAGE_LOCAL_VARS are set in the page itself, not derived from the theme: the
// Appearance swatches write their palette preview through inline CSS custom
// properties from the server's bootstrap.themes, and the 0.7.1 resize handles
// write the panel widths (--layout-*); CSP allows CSSOM assignment.
function isPageLocalVariable(name: string): boolean {
  return name.startsWith("--sx-swatch-") || name.startsWith("--layout-");
}

test("variables: every var(--x) in every stylesheet is derived by theme.ts", () => {
  const derived = new Set(DERIVED_THEME_VARS);
  const used = new Map<string, string[]>();
  for (const file of stylesFiles()) {
    const text = stripComments(file.text);
    for (const match of text.matchAll(/var\(\s*(--[a-z0-9-]+)/g)) {
      const name = match[1] as string;
      const list = used.get(name) ?? [];
      list.push(file.name);
      used.set(name, list);
    }
  }
  assert.ok(used.size > 0, "no variables were found in styles/*.css");
  const missing = [...used.keys()].filter((name) => !derived.has(name) && !isPageLocalVariable(name));
  assert.deepEqual(missing, [], `stylesheets use variables theme.ts does not derive: ${missing.join(", ")}`);
  // The guards rely on this: every stylesheet variable is part of the contract
  // surface the SSR tests render.
  for (const name of used.keys()) {
    assert.ok(
      DERIVED_THEME_VARS.includes(name) || isPageLocalVariable(name),
      `${name} is not exported by theme.ts`,
    );
  }
});

test("variables: the contract is complete and app.css :root defines every variable", () => {
  const app = stripComments(stylesFiles().find((file) => file.name === "app.css")?.text ?? "");
  const blocks = rootBlocks(app);
  const rootText = app.slice((blocks[0] as [number, number])[0], (blocks[0] as [number, number])[1]);
  const defined = new Set([...rootText.matchAll(/(--[a-z0-9-]+)\s*:/g)].map((match) => match[1] as string));
  for (const name of DERIVED_THEME_VARS) {
    assert.ok(defined.has(name), `app.css :root does not define ${name}`);
  }
  for (const name of THEME_VARIABLE_CONTRACT) {
    assert.ok(DERIVED_THEME_VARS.includes(name), `${name} is in the contract but not in the derived set`);
  }
  // The default block must not leak a variable nobody derives.
  for (const name of defined) {
    assert.ok(DERIVED_THEME_VARS.includes(name), `app.css :root defines ${name}, which theme.ts does not derive`);
  }
});
