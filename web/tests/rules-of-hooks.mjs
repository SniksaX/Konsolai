// WEB-23: a static rules-of-hooks check built on the TypeScript compiler API
// (typescript is already a dev dependency; no eslint). It fails when a hook
// call in a function component or custom hook is unreachable/conditional in a
// way React forbids: after a return at the component's top level, inside an
// if/loop/logical/ternary, or inside a nested function.
import { createRequire } from "node:module";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const ts = require("typescript");

const ROOT = fileURLToPath(new URL("..", import.meta.url));
const SRC = join(ROOT, "src");

export function isComponentName(name) {
  return typeof name === "string" && (/^use[A-Z0-9]/.test(name) || /^[A-Z]/.test(name));
}

export function isHookName(name) {
  return typeof name === "string" && /^use[A-Z0-9]/.test(name);
}

function calleeName(node) {
  if (node === undefined) return null;
  if (ts.isIdentifier(node)) return node.text;
  if (ts.isPropertyAccessExpression(node)) return node.name.text;
  return null;
}

function isLogical(node) {
  return (
    ts.isBinaryExpression(node) &&
    (node.operatorToken.kind === ts.SyntaxKind.AmpersandAmpersandToken ||
      node.operatorToken.kind === ts.SyntaxKind.BarBarToken ||
      node.operatorToken.kind === ts.SyntaxKind.QuestionQuestionToken)
  );
}

function isFunctionLike(node) {
  return ts.isFunctionDeclaration(node) || ts.isFunctionExpression(node) || ts.isArrowFunction(node);
}

function functionName(node, parents) {
  if (ts.isFunctionDeclaration(node) || ts.isFunctionExpression(node)) {
    if (node.name !== undefined) return node.name.text;
  }
  const parent = parents.get(node);
  if (parent !== undefined && ts.isVariableDeclaration(parent) && ts.isIdentifier(parent.name)) {
    return parent.name.text;
  }
  return null;
}

function walk(node, visit) {
  visit(node);
  node.forEachChild((child) => walk(child, visit));
}

/**
 * collectViolations parses one source text and returns hook violations for
 * every top-level/nested function whose name marks it as a component or hook.
 * It is exported so the test can also assert it catches synthetic cases.
 */
export function collectViolations(text, fileName = "component.tsx") {
  const kind = fileName.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, kind);
  const parents = new Map();
  const allFunctions = [];
  const visit = (node) => {
    node.forEachChild((child) => {
      parents.set(child, node);
      visit(child);
    });
    if (isFunctionLike(node)) allFunctions.push(node);
  };
  visit(source);
  const violations = [];
  const covered = new Set();
  const add = (node, message) => {
    const pos = source.getLineAndCharacterOfPosition(node.getStart(source));
    const key = `${node.getStart(source)}:${message}`;
    if (covered.has(key)) return;
    covered.add(key);
    violations.push({ file: fileName, line: pos.line + 1, column: pos.character + 1, message });
  };

  for (const fn of allFunctions) {
    const name = functionName(fn, parents);
    if (!isComponentName(name)) continue;
    const body = fn.body;
    if (body === undefined) continue;
    let earliestReturnEnd = Number.POSITIVE_INFINITY;
    const componentName = name;
    const scan = (node, ancestors, nestedDepth) => {
      const nested = nestedDepth + (isFunctionLike(node) ? 1 : 0);
      if (nested === 0 && ts.isReturnStatement(node)) {
        earliestReturnEnd = Math.min(earliestReturnEnd, node.getEnd());
      }
      if (ts.isCallExpression(node) && isHookName(calleeName(node.expression))) {
        if (nested > 0) {
          add(node, `${componentName}: hook ${calleeName(node.expression)}() is inside a nested function`);
        } else {
          const bad = ancestors.find((a) => {
            if (ts.isIfStatement(a) || ts.isForStatement(a) || ts.isForInStatement(a) || ts.isForOfStatement(a) || ts.isWhileStatement(a) || ts.isDoStatement(a) || ts.isConditionalExpression(a)) return true;
            return isLogical(a);
          });
          if (bad !== undefined) {
            add(
              node,
              `${componentName}: hook ${calleeName(node.expression)}() ` +
                (isLogical(bad) ? "is inside a logical &&/||/?? expression" : "is inside a condition, loop or ternary"),
            );
          }
        }
      }
      node.forEachChild((child) => scan(child, nested > 0 ? ancestors : [...ancestors, node], nested));
    };
    scan(body, [], 0);
    walk(body, (node) => {
      if (!ts.isCallExpression(node) || !isHookName(calleeName(node.expression))) return;
      if (node.getStart(source) > earliestReturnEnd) {
        add(node, `${componentName}: hook ${calleeName(node.expression)}() is after an early return`);
      }
    });
  }
  return violations.sort((a, b) => a.file.localeCompare(b.file) || a.line - b.line);
}

function sourceFiles(dir) {
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) out.push(...sourceFiles(full));
    else if (/\.(ts|tsx)$/.test(entry)) out.push(full);
  }
  return out;
}

function selfTest() {
  const cases = [
    ["after early return", `function A(p: any) { if (p.x) { return null; } const [v] = React.useState(1); return v; }`, 1],
    ["conditional", `function A(p: any) { if (p.x) { const [v] = React.useState(1); } return null; }`, 1],
    ["loop", `function A(p: any) { for (const x of p.xs) { React.useEffect(() => {}); } return null; }`, 1],
    ["ternary", `function A(p: any) { return p.x ? React.useMemo(() => 1, []) : null; }`, 1],
    ["logical", `function A(p: any) { return p.x && React.useCallback(() => {}, []); }`, 1],
    ["nested function", `function A() { const f = () => React.useState(1); return null; }`, 1],
    ["clean", `function A() { const [v, s] = React.useState(0); React.useEffect(() => { s(v + 1); }, [v]); if (v > 2) { return null; } return v; }`, 0],
  ];
  for (const [name, text, want] of cases) {
    const got = collectViolations(text).length;
    if (got !== want) throw new Error(`self-test case ${name}: got ${got} violations, want ${want}`);
  }
}

function main() {
  selfTest();
  const violations = [];
  for (const file of sourceFiles(SRC)) {
    const text = readFileSync(file, "utf8");
    violations.push(...collectViolations(text, relative(ROOT, file)));
  }
  if (violations.length > 0) {
    console.error("rules-of-hooks: found " + violations.length + " violation(s):");
    for (const v of violations) console.error(`  ${v.file}:${v.line}:${v.column} ${v.message}`);
    process.exit(1);
  }
  console.log("rules-of-hooks: no violations");
}

if (process.argv[1] !== undefined && fileURLToPath(import.meta.url) === process.argv[1]) {
  main();
}
