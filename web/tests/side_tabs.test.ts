import assert from "node:assert/strict";
import test from "node:test";

import { APP_TAB, MOST_TABS, fileTab, tabAfter, tabsOf, withTab, withoutTab } from "../src/sideTabs.ts";
import { NO_LOOK, keepLook, readLook } from "../src/spots.ts";
import type { OpenedFile } from "../src/spots.ts";
import { readTable, tableMark } from "../src/table.ts";

const file = (path: string, lineStart: number | null = null): OpenedFile => ({ path, lineStart, lineEnd: null, project: null });

test("a file has one tab, and another line of it stays in that tab", () => {
  const files = withTab(withTab(withTab([], file("a.ts")), file("b.ts")), file("a.ts", 7));
  assert.deepEqual(files.map((one) => [one.path, one.lineStart]), [["a.ts", 7], ["b.ts", null]]);
  let many: readonly OpenedFile[] = [];
  for (let index = 0; index <= MOST_TABS; index += 1) {
    many = withTab(many, file(`${index}.ts`));
  }
  assert.deepEqual([many.length, many[0]?.path], [MOST_TABS, "1.ts"]);
});

test("two files with one name say their folder", () => {
  assert.deepEqual(tabsOf("npm run dev", "Page of Ada", [file("site/index.html"), file("docs/index.html"), file("src/main.go")]).map((tab) => tab.name), ["App", "Page of Ada", "site/index.html", "docs/index.html", "main.go"]);
});

test("the next tab comes forward when one closes, and the one before at the end", () => {
  const files = [file("a.ts"), file("b.ts")];
  const tabs = tabsOf("run", null, files);
  assert.equal(tabAfter(tabs, APP_TAB)?.name, "a.ts");
  assert.equal(tabAfter(tabs, fileTab(file("b.ts")))?.name, "a.ts");
  assert.equal(tabAfter(tabsOf(null, null, [file("a.ts")]), fileTab(file("a.ts"))), null);
  assert.deepEqual(withoutTab(files, fileTab(file("a.ts"))).map((one) => one.path), ["b.ts"]);
});

test("the tabs of a conversation and a side that is put away come back", () => {
  const kept = new Map<string, string>();
  const storage = { getItem: (key: string) => kept.get(key) ?? null, setItem: (key: string, value: string) => void kept.set(key, value), removeItem: (key: string) => void kept.delete(key) };
  keepLook(storage, "s1", { tabs: [file("a.ts")], hidden: true });
  assert.deepEqual(readLook(storage, "s1"), { ...NO_LOOK, tabs: [file("a.ts")], hidden: true });
  keepLook(storage, "s1", { tabs: [], hidden: false });
  assert.deepEqual(readLook(storage, "s1"), NO_LOOK);
});

test("a table reads quotes, commas and lines in cells, and the mark ;", () => {
  assert.deepEqual(readTable('name,price\r\n"Bread, dark","2 ""big"""\n"a\nb",3\n', ","), [["name", "price"], ["Bread, dark", '2 "big"'], ["a\nb", "3"]]);
  assert.deepEqual(readTable("a;b\n1;2", ","), [["a", "b"], ["1", "2"]]);
  assert.deepEqual([tableMark("x/prices.CSV"), tableMark("a.tsv"), tableMark("a.md")], [",", "\t", null]);
});
