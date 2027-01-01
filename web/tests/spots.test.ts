import test from "node:test";
import assert from "node:assert/strict";

import { MAX_LOOKS, addressOf, keepLook, placeAt, readAddress, readLook, readSpot, sameSpot, stepOf } from "../src/spots.ts";
import type { Spot } from "../src/spots.ts";

const memory = (): { getItem: (name: string) => string | null; setItem: (name: string, text: string) => void; removeItem: (name: string) => void } => {
  const stored = new Map<string, string>();
  return { getItem: (name) => stored.get(name) ?? null, setItem: (name, text) => void stored.set(name, text), removeItem: (name) => void stored.delete(name) };
};
const HOME: Spot = { session: null, side: "code", tab: "chat", page: null, member: null, file: null };
const FILE = { path: "src/a.ts", lineStart: 3, lineEnd: null, project: null };

test("a place goes through the history of the browser and back", () => {
  for (const spot of [
    HOME,
    { ...HOME, session: "s1", tab: "work", side: "team", member: "ada", file: FILE },
    { ...HOME, page: { kind: "project", id: 4, folder: "/w" } },
    { ...HOME, page: { kind: "team", id: 2 } },
    { ...HOME, page: { kind: "usage" } },
  ] as readonly Spot[]) {
    const back = readSpot(JSON.parse(JSON.stringify({ konsolai: spot })));
    assert.ok(back !== null && sameSpot(back, spot));
  }
  for (const other of [null, "x", {}, { konsolai: 1 }, { konsolai: { ...HOME, tab: "else" } }, { konsolai: { ...HOME, side: 3 } }, { konsolai: { ...HOME, session: 3 } }]) {
    assert.equal(readSpot(other), null);
  }
});

test("only a move of the user is a step for Back", () => {
  const there = { ...HOME, session: "s1" };
  assert.deepEqual([stepOf(null, HOME, false), stepOf(HOME, HOME, false), stepOf(HOME, there, false), stepOf(HOME, there, true)], ["replace", "none", "push", "replace"]);
});

test("a conversation keeps its open file and where the user was reading", () => {
  const storage = memory();
  keepLook(storage, "s1", { file: FILE });
  keepLook(storage, "s1", { reading: { seq: 7, into: 120 } });
  assert.deepEqual(readLook(storage, "s1"), { file: FILE, reading: { seq: 7, into: 120 }, opened: [], tabs: [], hidden: false });
  keepLook(storage, "s1", { file: null });
  assert.deepEqual(readLook(storage, "s1"), { file: null, reading: { seq: 7, into: 120 }, opened: [], tabs: [], hidden: false });
  for (let n = 0; n <= MAX_LOOKS; n += 1) {
    keepLook(storage, `t${n}`, { reading: { seq: 1, into: n } });
  }
  assert.deepEqual([readLook(storage, "s1").reading, readLook(storage, "t0").reading, readLook(storage, "t1").reading], [null, null, { seq: 1, into: 1 }]);
  storage.setItem("konsolai.web.looks", '[["a",{"file":{"path":3},"reading":{"seq":"x"}}],4]');
  assert.deepEqual(readLook(storage, "a"), { file: null, reading: null, opened: [], tabs: [], hidden: false });
});

test("each place has its own address, and the address leads back to it", () => {
  const places: readonly (readonly [Partial<Spot>, string])[] = [
    [{}, "/code"],
    [{ side: "team" }, "/teams"],
    [{ session: "s1" }, "/code/s1"],
    [{ session: "s1", side: "chat", tab: "trajectory" }, "/chat/s1/trajectory"],
    [{ session: "s1", side: "team", tab: "work", member: "ada b/c" }, "/teams/s1/work/ada%20b%2Fc"],
    [{ session: "s1", page: { kind: "usage" } }, "/usage"],
    [{ page: { kind: "project", id: 4, folder: "" } }, "/project/4"],
    [{ page: { kind: "team", id: 2 } }, "/team/2"],
    [{ page: { kind: "new-team" } }, "/team/new"],
  ];
  for (const [change, address] of places) {
    const spot: Spot = { ...HOME, ...change };
    assert.equal(addressOf(spot), address);
    assert.deepEqual(placeAt(address, { ...spot, tab: "chat", page: null, member: null }), spot);
  }
});

test("an address holds no folder and no file, and a strange one is none", () => {
  assert.equal(addressOf({ ...HOME, session: "s1", file: FILE }), "/code/s1");
  assert.equal(addressOf({ ...HOME, page: { kind: "project", id: null, folder: "/home/me/secret" } }), "/project");
  for (const strange of ["/", "/else", "/code/s1/else", "/code/s1/changes/ada", "/team/x", "/project/0", "/usage/1", "/code/%zz"]) {
    assert.equal(readAddress(strange), null);
  }
  // The conversation of the address is not the open one.
  assert.equal(placeAt("/code/s1/changes", { ...HOME, session: "s2" }), null);
});
