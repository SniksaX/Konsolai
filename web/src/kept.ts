// What the user typed or changed and did not save yet. It stays in this browser
// until it is saved, sent or taken back. Never for a secret: no key, no password.

export type KeptStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

const KEY = "konsolai.web.kept";
/** So many things are kept; the oldest go first. */
export const MAX_KEPT = 80;

type Rows = readonly (readonly [name: string, value: unknown])[];

/** Where the browser has no storage for the page, it counts for this visit. */
const visit = new Map<string, string>();
const memory: KeptStorage = { getItem: (name) => visit.get(name) ?? null, setItem: (name, text) => void visit.set(name, text), removeItem: (name) => void visit.delete(name) };

/** browserStorage is the storage of this browser, or that of this visit. */
export function browserStorage(): KeptStorage {
  try {
    return typeof window === "undefined" ? memory : (window.localStorage ?? memory);
  } catch {
    return memory;
  }
}

function readAll(storage: KeptStorage): Rows {
  try {
    const value: unknown = JSON.parse(storage.getItem(KEY) ?? "[]");
    return Array.isArray(value) ? value.flatMap((row: unknown) => (Array.isArray(row) && typeof row[0] === "string" ? [[row[0], row[1] as unknown] as const] : [])) : [];
  } catch {
    return [];
  }
}

/** readKept is what stands under this name, or null. */
export function readKept(name: string, storage: KeptStorage = browserStorage()): unknown {
  return readAll(storage).find(([one]) => one === name)?.[1] ?? null;
}

export function readKeptText(name: string, storage: KeptStorage = browserStorage()): string {
  const value = readKept(name, storage);
  return typeof value === "string" ? value : "";
}

const listeners = new Set<() => void>();

/** keep puts a value under a name; null and "" forget it. */
export function keep(name: string, value: unknown, storage: KeptStorage = browserStorage()): void {
  const all = readAll(storage);
  const gone = value === null || value === undefined || value === "";
  if (gone && !all.some(([one]) => one === name)) {
    return;
  }
  const others = all.filter(([one]) => one !== name);
  const next = gone ? others : [...others, [name, value] as const].slice(-MAX_KEPT);
  try {
    if (next.length === 0) {
      storage.removeItem(KEY);
    } else {
      storage.setItem(KEY, JSON.stringify(next));
    }
  } catch {
    // A full or closed storage: it stays on this page.
  }
  listeners.forEach((listener) => listener());
}

/** onKept calls listener after each change, and returns the end of that. */
export function onKept(listener: () => void): () => void {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

export function keptNames(storage: KeptStorage = browserStorage()): readonly string[] {
  return readAll(storage).map(([name]) => name);
}

/**
 * maySecret says that a setting can hold a key or a password: by its name, or by an
 * address with a password or a key in it. Such a draft stays on the page and goes nowhere.
 */
export function maySecret(name: string, value: unknown): boolean {
  return /(?:api_?key|secret|password|passwd|credential|dsn|url|proxy|headers|(?:^|[._])(?:key|env|token|auth)$)/i.test(name) || /:\/\/[^/\s@]*@|[?&][^=\s]*(?:key|token|secret|pass)[^=\s]*=/i.test(JSON.stringify(value) ?? "");
}
