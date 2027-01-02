// What is written and not sent. Each conversation keeps its own words and
// pictures in this browser, until they are sent or taken away.

import { OPTIMISTIC_SESSION_ID } from "./history.ts";
import type { Picture } from "./pictures.ts";

export type UnsentStorage = Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;

const KEY = "konsolai.web.unsent";
/** The conversation that has no message yet. */
export const NEW_OWNER = "draft";

/** isNewOwner is true until the server has given the conversation its id. */
export function isNewOwner(owner: string): boolean {
  return owner === "" || owner === NEW_OWNER || owner === OPTIMISTIC_SESSION_ID;
}

/** So many conversations keep their words; the oldest go first. */
export const MAX_UNSENT = 50;

type Texts = readonly (readonly [owner: string, text: string])[];

function readAll(storage: UnsentStorage): Texts {
  try {
    const value: unknown = JSON.parse(storage?.getItem(KEY) ?? "[]");
    return Array.isArray(value)
      ? value.flatMap((row: unknown) => (Array.isArray(row) && typeof row[0] === "string" && typeof row[1] === "string" ? [[row[0], row[1]] as const] : []))
      : [];
  } catch {
    return [];
  }
}

export function readUnsent(storage: UnsentStorage, owner: string): string {
  return readAll(storage).find(([name]) => name === owner)?.[1] ?? "";
}

/** keepUnsent puts the words of one conversation last; empty ones are forgotten. */
export function keepUnsent(storage: UnsentStorage, owner: string, text: string): void {
  const all = readAll(storage);
  if ((all.find(([name]) => name === owner)?.[1] ?? "") === text) {
    return;
  }
  const others = all.filter(([name]) => name !== owner);
  const next = text.length === 0 ? others : [...others, [owner, text] as const].slice(-MAX_UNSENT);
  try {
    if (next.length === 0) {
      storage?.removeItem(KEY);
    } else {
      storage?.setItem(KEY, JSON.stringify(next));
    }
  } catch {
    // A full or closed storage: the words stay in the box of this page.
  }
}

// ---- pictures: too big for the storage above, so they have a small database

const STORE = "pictures";

function open(): Promise<IDBDatabase | null> {
  return new Promise((resolve) => {
    try {
      const request = indexedDB.open("konsolai-unsent", 1);
      request.onupgradeneeded = () => request.result.createObjectStore(STORE);
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => resolve(null);
      request.onblocked = () => resolve(null);
    } catch {
      resolve(null); // no such database here, or a private window
    }
  });
}

async function inStore<T>(mode: IDBTransactionMode, ask: (store: IDBObjectStore) => IDBRequest<T>): Promise<T | null> {
  const base = await open();
  if (base === null) {
    return null;
  }
  return new Promise((resolve) => {
    const done = (value: T | null): void => {
      base.close();
      resolve(value);
    };
    try {
      const request = ask(base.transaction(STORE, mode).objectStore(STORE));
      request.onsuccess = () => done(request.result);
      request.onerror = () => done(null);
    } catch {
      done(null);
    }
  });
}

function isPicture(value: unknown): value is Picture {
  const one = value as Partial<Picture> | null;
  return typeof one === "object" && one !== null && typeof one.src === "string" && one.src.startsWith("data:image/") && typeof one.name === "string" && typeof one.width === "number" && typeof one.height === "number" && one.blob instanceof Blob;
}

export async function readUnsentPictures(owner: string): Promise<readonly Picture[]> {
  const found = await inStore<unknown>("readonly", (store) => store.get(owner) as IDBRequest<unknown>);
  return Array.isArray(found) ? found.filter(isPicture) : [];
}

export async function keepUnsentPictures(owner: string, pictures: readonly Picture[]): Promise<void> {
  await inStore<unknown>("readwrite", (store) => (pictures.length === 0 ? (store.delete(owner) as IDBRequest<unknown>) : (store.put(pictures, owner) as IDBRequest<unknown>)));
}

/** dropUnsent forgets all of the conversations that are deleted. */
export async function dropUnsent(storage: UnsentStorage, gone: (owner: string) => boolean): Promise<void> {
  for (const [owner] of readAll(storage)) {
    if (!isNewOwner(owner) && gone(owner)) {
      keepUnsent(storage, owner, "");
    }
  }
  const owners = (await inStore<IDBValidKey[]>("readonly", (store) => store.getAllKeys())) ?? [];
  for (const owner of owners) {
    if (typeof owner === "string" && !isNewOwner(owner) && gone(owner)) {
      await keepUnsentPictures(owner, []);
    }
  }
}
