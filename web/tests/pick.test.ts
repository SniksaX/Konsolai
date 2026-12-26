// The picked element: what the page takes from the app and from the server.
import test from "node:test";
import assert from "node:assert/strict";

import { frameOrigin, fromProject, pickedWords, readBuilt, readDev, readFound, readPicked } from "../src/pick.ts";

test("pick: a pick of the server is read, and half a place is none", () => {
  const full = { element: "button", text: "Save", selector: "#a > button", components: ["App", 3, ""], file: "src/App.tsx", line: 12, code: "<button>", around: true, extra: 1 };
  assert.deepEqual(readPicked(full), { element: "button", text: "Save", selector: "#a > button", components: ["App"], file: "src/App.tsx", line: 12, code: "<button>", around: true });
  assert.deepEqual(readPicked({ element: "p", file: "a.html", line: 0, code: "x" }), { element: "p" });
  for (const bad of [null, undefined, "p", [], {}, { element: 3 }]) {
    assert.equal(readPicked(bad), null);
  }
});

test("pick: the words show everything that is sent, also signs that hide", () => {
  const words = pickedWords({ element: "p", text: "a\u202eb", selector: "body > p", components: ["Card", "App"], file: "src/A.tsx", line: 3, code: "<p>", around: true });
  assert.deepEqual(words, { name: "<p>", element: "", known: true, text: "a<U+202E>b", place: "src/A.tsx:3 (what is around it)", code: "<p>", more: "in Card, App · body > p" });
  assert.equal(pickedWords({ element: "p" }).place, "The app does not say which file it comes from");
});

test("pick: the short name comes first, and the tag only beside another name", () => {
  const named = pickedWords({ element: "nav", name: "Side\u200bbar", text: "Dashboard Tasks Notes" });
  assert.deepEqual([named.name, named.element], ["Side<U+200B>bar", "<nav>"]);
  const plain = pickedWords({ element: "div", name: "div" });
  assert.deepEqual([plain.name, plain.element, plain.known], ["<div>", "", false]);
  assert.equal(readPicked({ element: "nav", name: "Sidebar" })?.name, "Sidebar");
});

test("pick: a production build and the dev version are read, and nothing else counts", () => {
  assert.deepEqual([{ built: true }, { built: false }, { built: "yes" }, {}, null].map(readBuilt), [true, false, null, null, null]);
  assert.deepEqual([{ dev: "bun run dev" }, { dev: " " }, { dev: 3 }, null].map(readDev), ["bun run dev", null, null, null]);
});

test("pick: a frame shows only an address at the host name of the page, never the page", () => {
  const page = { hostname: "127.0.0.1", origin: "http://127.0.0.1:4000" };
  assert.equal(frameOrigin({ url: "http://127.0.0.1:4001" }, page), "http://127.0.0.1:4001");
  for (const url of ["http://127.0.0.1:4000/", "http://localhost:4001", "https://127.0.0.1:4001", "javascript:alert(1)", "http://evil.test", "", 3]) {
    assert.equal(frameOrigin({ url }, page), null, String(url));
  }
  assert.equal(frameOrigin(null, page), null);
});

test("pick: only known parts of an answer of the app go on, and little of each", () => {
  const found = readFound({
    konsolai: "element", id: 1, box: [1, 2, 3, 4], tag: "p", text: "x".repeat(5000), selector: 7, components: Array(99).fill("C"),
    clues: [...Array(99).fill({ url: "http://a/b.js", line: 3, column: 1.5, how: "react", outer: "yes", evil: { a: 1 } }), "no"],
  });
  assert.ok(found !== null);
  assert.deepEqual(found.box, { left: 1, top: 2, width: 3, height: 4 });
  const many = readFound({ konsolai: "element", tag: "p", name: ` ${"n".repeat(99)}`, names: Array(99).fill("Card") });
  assert.deepEqual([many?.name.length, many?.names.length, many?.tag], [39, 6, "p"]);
  const clues = found.clues as { text: string; selector: string; components: string[]; clues: unknown[] };
  assert.equal(clues.text.length, 2000);
  assert.equal(clues.selector, "");
  assert.equal(clues.components.length, 20);
  assert.equal(clues.clues.length, 60);
  assert.deepEqual(clues.clues[0], { url: "http://a/b.js", file: "", line: 3, column: 0, outer: false });
  assert.deepEqual(readFound({ konsolai: "element", box: [1, "2", 3, 4] })?.box, null);
  for (const bad of [null, "element", { konsolai: "none" }, {}]) {
    assert.equal(readFound(bad), null);
  }
});

test("pick: the file of a sent pick is named from the project again", () => {
  assert.equal(fromProject({ element: "p", file: "src/a.ts", line: 1 }, "web").file, "web/src/a.ts");
  assert.equal(fromProject({ element: "p", file: "../lib/a.ts", line: 1 }, "web").file, "lib/a.ts");
  assert.equal(fromProject({ element: "p", file: "src/a.ts", line: 1 }, "").file, "src/a.ts");
});
