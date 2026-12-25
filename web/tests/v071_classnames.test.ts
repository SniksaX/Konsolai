// 0.7.1 A7/A26: every className the components use is styled. WEB-33 added the
// run summary classes in TSX only, so the summary shipped as unstyled text and
// no test noticed. This guard reads every className literal (and every literal
// handed to cx()) under web/src, adds the dynamic class families the Work card
// builds from its row data, and requires a rule for each one in the source
// stylesheets AND in the built internal/web/dist/assets/app.css the binary
// serves (a stale build fails too).

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const webRoot = join(here, "..");
const srcRoot = join(webRoot, "src");
const builtCss = join(webRoot, "..", "internal", "web", "dist", "assets", "app.css");

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      walk(path, out);
    } else if (/\.tsx?$/.test(name)) {
      out.push(path);
    }
  }
  return out;
}

function balanced(source: string, start: number, open: string, close: string): string {
  let depth = 0;
  for (let index = start; index < source.length; index += 1) {
    const ch = source[index];
    if (ch === open) {
      depth += 1;
    } else if (ch === close) {
      depth -= 1;
      if (depth === 0) {
        return source.slice(start + 1, index);
      }
    }
  }
  return "";
}

/** classLiterals returns each static class token with the file that uses it. */
function classLiterals(): Map<string, string> {
  const found = new Map<string, string>();
  for (const file of walk(srcRoot)) {
    const source = readFileSync(file, "utf8");
    const expressions: string[] = [];
    for (const match of source.matchAll(/className="([^"]*)"/g)) {
      expressions.push(JSON.stringify(match[1]));
    }
    for (const match of source.matchAll(/className=\{/g)) {
      expressions.push(balanced(source, (match.index ?? 0) + "className=".length, "{", "}"));
    }
    for (const match of source.matchAll(/\bcx\(/g)) {
      expressions.push(balanced(source, (match.index ?? 0) + 2, "(", ")"));
    }
    for (const expression of expressions) {
      for (const literal of expression.matchAll(/"([^"\\]*)"|'([^'\\]*)'|`([^`]*)`/g)) {
        const before = expression.slice(0, literal.index).trimEnd();
        const after = expression.slice((literal.index ?? 0) + literal[0].length).trimStart();
        // A compared value (decision === "reject") is not a class.
        if (/[=!]==?$/.test(before) || /^[=!]==?/.test(after)) {
          continue;
        }
        // The words of a ${...} part are code, not classes.
        const text = (literal[1] ?? literal[2] ?? literal[3] ?? "").replace(/\$\{[^}]*\}/g, "$");
        for (const token of text.split(/\s+/)) {
          if (token.length === 0 || token.includes("$") || token.includes("}") || !/^[a-z][a-z0-9_-]*$/i.test(token)) {
            continue;
          }
          if (!found.has(token)) {
            found.set(token, relative(webRoot, file));
          }
        }
      }
    }
  }
  return found;
}

// The page builds these from its data (`stage--${stage.state}` …). They are the
// states with a look of their own: a step is one quiet line, and what is wrong
// or waits colors the facts beside it, not its verb.
const DYNAMIC: readonly string[] = [
  ...["error", "timeout", "blocked", "denied", "rejected", "waiting"].map((status) => `work-row__side--${status}`),
  ...["network", "host"].map((place) => `work-row__place--${place}`),
  ...["failed", "cancelled", "warnings", "running"].map((chip) => `work-chip--${chip}`),
  "work-commands__chip--bad",
  "work__plan--rejected",
  ...["done", "now", "you", "bad", "warn", "next"].map((state) => `stage--${state}`),
  ...["bad", "warn"].map((tone) => `card--${tone}`),
  ...["ok", "bad", "warn"].map((tone) => `check--${tone}`),
  ...["bad", "warn"].map((tone) => `fact-list--${tone}`),
  ...["bad", "warn"].map((tone) => `ran__side--${tone}`),
  ...["ok", "bad", "warn", "run", "sealed"].map((name) => `glyph--${name}`),
  ...["warn", "error"].map((level) => `notice--${level}`),
  ...["done", "failed", "skipped", "not_reported"].map((status) => `todo__item--${status}`),
  ...["kept", "dropped", "undone"].map((kind) => `turn-end--${kind}`),
  ...["waiting", "running", "failed", "rest"].map((state) => `home-recent__text--${state}`),
  ...["comment", "keyword", "number", "string", "tag"].map((kind) => `file-view__tok--${kind}`),
];

// Modifiers and hooks older than 0.7.1 that sit on an element whose base class
// is styled (an icon-button, a project row, a settings view) and need no rule
// of their own. The list is closed: a new class must be styled.
const UNSTYLED_HOOKS: ReadonlySet<string> = new Set([
  "stats-footer__reason",
  "chat-column--home",
  "card--question",
  "card--pending",
  "status-bar__context",
  "todo__done",
  "todo__item",
  "work-row__added",
  "work-row__meta",
  "work-row__chip",
  "work-group__label",
  "work-group__names",
  "thinking__label",
  "work-files__badge",
  "answer-footer__model",
  "answer--streaming",
  "fact",
  "message",
  "brand-mark__prompt",
  "changes--loading",
  "changes--error",
  "code-wrap",
  "code-block__pre--wrap",
  "result-diffs",
  "result-progress__label",
  "result-error",
  "result-unknown",
  "result-run",
  "command-run__dismiss",
  "error-boundary__component",
  "sx-probe",
  "sx-view--models",
  "sx-view--secrets",
  "sx-view--profiles",
  "sx-view--notifications",
  "sx-view--search",
  "sx-key-row--saved",
  "project__action",
  "session-row__stop",
  "sidebar__settings",
  "project--nested",
  "project--hidden",
  "topbar__more-button",
  "topbar__new",
  "topbar__panel-toggle",
  "ws-pane--left",
  "ws-pane--right",
  "ws-pane__path",
  "file-view__tok",
  "regenerate-icon",
]);

function hasRule(css: string, name: string): boolean {
  const escaped = name.replace(/[-_]/g, (ch) => `\\${ch}`);
  return new RegExp(`\\.${escaped}(?![a-zA-Z0-9_-])`).test(css);
}

function sourceCss(): string {
  const files = [join(srcRoot, "styles.css"), ...readdirSync(join(srcRoot, "styles")).filter((name) => name.endsWith(".css")).map((name) => join(srcRoot, "styles", name))];
  return files.map((file) => readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, "")).join("\n");
}

test("v071 classnames: the extractor finds the run summary classes", () => {
  const found = classLiterals();
  for (const name of ["work-files__row", "work-commands__chip", "answered-line", "card--pending", "file-view__title"]) {
    assert.ok(found.has(name), `${name} is used by a component`);
  }
  // Compared strings are not classes.
  assert.equal(found.has("reject"), false);
});

test("v071 classnames: every className has a rule in the source stylesheets", () => {
  const css = sourceCss();
  const missing = [...classLiterals().entries(), ...DYNAMIC.map((name) => [name, "dynamic"] as const)]
    .filter(([name]) => !UNSTYLED_HOOKS.has(name) && !hasRule(css, name))
    .map(([name, file]) => `${name} (${file})`);
  assert.deepEqual(missing, []);
});

test("v071 classnames: every className has a rule in the built app.css", () => {
  const css = readFileSync(builtCss, "utf8");
  const missing = [...classLiterals().keys(), ...DYNAMIC].filter((name) => !UNSTYLED_HOOKS.has(name) && !hasRule(css, name));
  assert.deepEqual(missing, []);
});

test("v071 classnames: the hook list only names classes that are still used and unstyled", () => {
  const used = classLiterals();
  const css = sourceCss();
  const stale = [...UNSTYLED_HOOKS].filter((name) => (!used.has(name) && !DYNAMIC.includes(name)) || hasRule(css, name));
  assert.deepEqual(stale, []);
});

// 0.7.1 rule: no "—" in any user-facing text. Every string literal under
// web/src is scanned (comments are not); the markdown entity table that
// decodes "&mdash;" in model text is the one allowed use.
test("v071 text: no em dash in a user-facing string literal", () => {
  const offenders: string[] = [];
  for (const file of walk(srcRoot)) {
    const name = relative(webRoot, file);
    const source = readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "").replace(/\s\/\/\s.*$/gm, "");
    for (const literal of source.matchAll(/"([^"\\\n]*)"|'([^'\\\n]*)'|`([^`]*)`/g)) {
      const text = literal[1] ?? literal[2] ?? literal[3] ?? "";
      if (text.includes("—") && !(name.endsWith("markdown.ts") && literal.index !== undefined && /mdash:\s*$/.test(source.slice(0, literal.index)))) {
        offenders.push(`${name}: ${text.slice(0, 60)}`);
      }
    }
  }
  assert.deepEqual(offenders, []);
});
