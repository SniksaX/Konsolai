// The key of the page: from the link, into the storage of this port, and with
// every request in a header, never in an address and never to another server.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";

import { KEY_HEADER, apiFetch, linkToken, readKey, signIn, whenSignedOut } from "../src/key.ts";

interface Sent {
  readonly path: string;
  readonly init: RequestInit;
}

/** inBrowser runs one test with a page at `hash` and a server that answers. */
async function inBrowser(hash: string, answer: (sent: Sent, count: number) => Response, run: (page: { sent: Sent[]; stored: Map<string, string>; addresses: string[] }) => Promise<void>, storage = true): Promise<void> {
  const [oldFetch, oldWindow] = [globalThis.fetch, (globalThis as { window?: unknown }).window];
  const [sent, stored, addresses]: [Sent[], Map<string, string>, string[]] = [[], new Map(), []];
  const location = { hash, pathname: "/" };
  globalThis.fetch = (async (path: string, init: RequestInit = {}) => {
    sent.push({ path, init });
    return answer({ path, init }, sent.length);
  }) as typeof fetch;
  const localStorage = {
    getItem: (name: string) => stored.get(name) ?? null,
    setItem: (name: string, value: string) => void stored.set(name, value),
    removeItem: (name: string) => void stored.delete(name),
  };
  (globalThis as { window?: unknown }).window = {
    location,
    history: {
      replaceState: (_state: unknown, _title: string, path: string) => {
        addresses.push(path);
        location.hash = "";
      },
    },
    get localStorage() {
      if (!storage) {
        throw new Error("storage is off");
      }
      return localStorage;
    },
  };
  try {
    await run({ sent, stored, addresses });
  } finally {
    globalThis.fetch = oldFetch;
    (globalThis as { window?: unknown }).window = oldWindow;
  }
}

const header = (sent: Sent | undefined): string | null => new Headers(sent?.init.headers).get(KEY_HEADER);
const ok = (): Response => Response.json({ key: "k1" });

test("a link has its token behind #", () => {
  assert.equal(linkToken("#token=ab12"), "ab12");
  for (const other of ["", "#", "#token=", "?token=ab", "#x=1&token=ab", "#token=a b"]) {
    assert.equal(linkToken(other), "");
  }
});

test("the link is swapped once, leaves the address at once, and every request has the key in a header", async () => {
  await inBrowser("#token=t0", ok, async ({ sent, stored, addresses }) => {
    assert.equal(await signIn(), true);
    assert.deepEqual(addresses, ["/"]);
    assert.equal(sent[0]?.path, "/api/key");
    assert.equal(sent[0]?.init.body, '{"token":"t0"}');
    assert.deepEqual([...stored.values()], ["k1"]);
    await apiFetch("/api/status", { headers: { Accept: "application/json" } });
    assert.equal(header(sent[1]), "k1");
    assert.equal(new Headers(sent[1]?.init.headers).get("Accept"), "application/json");
    assert.ok(sent.every(({ path, init }) => init.credentials === "omit" && !/t0|k1/.test(path)));
    // A reload has no link any more and goes on with the stored key.
    assert.equal(await signIn(), true);
    assert.equal(sent.length, 2);
  });
});

test("a used link does not throw away the key of this page", async () => {
  await inBrowser("#token=old", () => new Response("{}", { status: 401 }), async ({ stored }) => {
    stored.set("konsolai.key", "k0");
    assert.equal(await signIn(), true);
    assert.equal(readKey(), "k0");
  });
});

test("a server that was started again signs the page out and the old key goes", async () => {
  await inBrowser("", () => new Response("{}", { status: 401 }), async ({ stored, sent }) => {
    let out = 0;
    whenSignedOut(() => (out += 1));
    stored.set("konsolai.key", "k0");
    assert.equal((await apiFetch("/api/status")).status, 401);
    assert.deepEqual([out, sent.length, stored.size, readKey()], [1, 1, 0, ""]);
    whenSignedOut(() => undefined);
  });
});

test("when another tab signed in meanwhile, the request goes again with the new key", async () => {
  let page: { stored: Map<string, string> } | null = null;
  await inBrowser(
    "",
    (_sent, count) => {
      page?.stored.set("konsolai.key", "k2");
      return new Response("{}", { status: count === 1 ? 401 : 200 });
    },
    async (given) => {
      page = given;
      given.stored.set("konsolai.key", "k1");
      assert.equal((await apiFetch("/api/status")).status, 200);
      assert.deepEqual(given.sent.map(header), ["k1", "k2"]);
    },
  );
});

test("without storage the key lives in the page", async () => {
  await inBrowser("#token=t0", ok, async ({ sent }) => {
    assert.equal(await signIn(), true);
    await apiFetch("/api/status");
    assert.equal(header(sent[1]), "k1");
  }, false);
});

test("the key goes to no other server", async () => {
  await inBrowser("", ok, async ({ sent }) => {
    for (const path of ["http://x.test/", "//x.test/", "/\\x.test/", "x", ""]) {
      await assert.rejects(apiFetch(path));
    }
    assert.equal(sent.length, 0);
  });
});

test("no other file of the page sends a request or loads from the API by itself", () => {
  const root = new URL("../src/", import.meta.url);
  for (const name of readdirSync(root, { recursive: true }) as string[]) {
    if (!/\.tsx?$/.test(name) || name === "key.ts") {
      continue;
    }
    const text = readFileSync(new URL(name, root), "utf8").replace(/\/\/.*$/gm, "");
    assert.doesNotMatch(text, /(?<![\w.])fetch\(|new EventSource|XMLHttpRequest|sendBeacon|new WebSocket|document\.cookie/, name);
    assert.doesNotMatch(text, /(?:src|href)=(?:"|\{`)\/(?:api|events)/, name);
  }
});
