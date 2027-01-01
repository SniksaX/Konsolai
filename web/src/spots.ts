// Where the user is: the place for the Back button of the browser, and what each
// conversation looked like when the user left it.

import type { Side } from "./side.ts";

export interface OpenedFile {
  readonly path: string;
  readonly lineStart: number | null;
  readonly lineEnd: number | null;
  /** The server's id of the project that it is read from; null: that of the conversation. */
  readonly project: string | null;
}

/** What stands in the place of a conversation. */
export type SpotPage =
  | { readonly kind: "usage" }
  | { readonly kind: "project"; readonly id: number | null; readonly folder: string }
  | { readonly kind: "team"; readonly id: number }
  | { readonly kind: "new-team" };

export interface Spot {
  readonly session: string | null;
  readonly side: Side;
  readonly tab: "chat" | "trajectory" | "changes" | "work";
  readonly page: SpotPage | null;
  /** The worker whose conversation is open on Work. */
  readonly member: string | null;
  readonly file: OpenedFile | null;
}

function isRecord(value: unknown): value is Readonly<Record<string, unknown>> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const lineOf = (value: unknown): number | null => (typeof value === "number" && Number.isInteger(value) && value > 0 ? value : null);

function readFile(value: unknown): OpenedFile | null {
  return isRecord(value) && typeof value["path"] === "string" && value["path"].length > 0
    ? { path: value["path"], lineStart: lineOf(value["lineStart"]), lineEnd: lineOf(value["lineEnd"]), project: typeof value["project"] === "string" ? value["project"] : null }
    : null;
}

function readFiles(value: unknown): readonly OpenedFile[] {
  return Array.isArray(value) ? value.map(readFile).filter((file) => file !== null) : [];
}

function readPage(value: unknown): SpotPage | null {
  if (!isRecord(value)) {
    return null;
  }
  const id = typeof value["id"] === "number" ? value["id"] : null;
  switch (value["kind"]) {
    case "usage":
      return { kind: "usage" };
    case "project":
      return { kind: "project", id, folder: typeof value["folder"] === "string" ? value["folder"] : "" };
    case "team":
      return id === null ? null : { kind: "team", id };
    case "new-team":
      return { kind: "new-team" };
    default:
      return null;
  }
}

/** readSpot reads what this page put into the history of the browser; null: something else. */
export function readSpot(state: unknown): Spot | null {
  const value = isRecord(state) ? state["konsolai"] : null;
  if (!isRecord(value)) {
    return null;
  }
  const { session, side, tab } = value;
  if ((session !== null && typeof session !== "string") || (side !== "chat" && side !== "code" && side !== "team") || (tab !== "chat" && tab !== "trajectory" && tab !== "changes" && tab !== "work")) {
    return null;
  }
  return { session, side, tab, page: readPage(value["page"]), member: typeof value["member"] === "string" ? value["member"] : null, file: readFile(value["file"]) };
}

export function sameSpot(one: Spot, other: Spot): boolean {
  return JSON.stringify(one) === JSON.stringify(other);
}

/**
 * stepOf says what a new place does to the history: nothing, take the place of
 * the last one, or come after it. quiet: the page went there by itself.
 */
export function stepOf(last: Spot | null, next: Spot, quiet: boolean): "none" | "replace" | "push" {
  if (last !== null && sameSpot(last, next)) {
    return "none";
  }
  return last === null || quiet ? "replace" : "push";
}

// ---- the address of each place

const SIDES: readonly (readonly [Side, string])[] = [["chat", "chat"], ["code", "code"], ["team", "teams"]];

/**
 * addressOf is the path that the browser shows for a place. It names conversations,
 * projects and teams by their id, and never a folder, a file or a title.
 */
export function addressOf(spot: Spot): string {
  const { page } = spot;
  switch (page?.kind) {
    case "usage":
      return "/usage";
    case "project":
      return page.id === null ? "/project" : `/project/${page.id}`;
    case "team":
      return `/team/${page.id}`;
    case "new-team":
      return "/team/new";
    default:
  }
  const side = SIDES.find(([name]) => name === spot.side)?.[1] ?? "code";
  const parts = spot.session === null ? [] : [spot.session, ...(spot.tab === "chat" ? [] : [spot.tab]), ...(spot.tab === "work" && spot.member !== null ? [spot.member] : [])];
  return ["", side, ...parts.map(encodeURIComponent)].join("/");
}

/** What an address names. session undefined: none, so the page keeps the one it chose. */
export interface Address extends Pick<Spot, "tab" | "page" | "member"> {
  readonly side: Side | null;
  readonly session: string | null | undefined;
}

/** readAddress reads a path that addressOf wrote; null: the start of the page, or something else. */
export function readAddress(path: string): Address | null {
  let parts: readonly string[];
  try {
    parts = path.split("/").slice(1).map(decodeURIComponent);
  } catch {
    return null;
  }
  const [first = "", second = "", third = "", fourth = ""] = parts;
  const over = (page: SpotPage): Address => ({ side: null, session: undefined, tab: "chat", page, member: null });
  const id = /^[1-9]\d{0,14}$/.test(second) ? Number(second) : null;
  if (first === "usage" && parts.length === 1) {
    return over({ kind: "usage" });
  }
  if ((first === "project" || first === "team") && parts.length === 2 && id !== null) {
    return over(first === "team" ? { kind: "team", id } : { kind: "project", id, folder: "" });
  }
  if (first === "team" && second === "new" && parts.length === 2) {
    return over({ kind: "new-team" });
  }
  const side = SIDES.find(([, name]) => name === first)?.[0];
  const tab = third === "" ? "chat" : (["trajectory", "changes", "work"] as const).find((name) => name === third);
  if (side === undefined || tab === undefined || parts.length > (tab === "work" ? 4 : 3)) {
    return null;
  }
  return { side, session: second === "" ? null : second, tab, page: null, member: fourth === "" ? null : fourth };
}

/** placeAt is the place that an address names, when the page has its conversation open; else null. */
export function placeAt(path: string, spot: Spot): Spot | null {
  const there = readAddress(path);
  return there === null || (there.session !== undefined && there.session !== spot.session) ? null : { ...spot, tab: there.tab, page: there.page, member: there.member };
}

// ---- what a conversation looked like

/** The message at the upper edge, and how far the view is below its beginning. */
export interface ReadingPlace {
  readonly seq: number;
  readonly into: number;
}

export interface Look {
  readonly file: OpenedFile | null;
  /** null: at the end, where new text comes. */
  readonly reading: ReadingPlace | null;
  /** The files that the user opened, the last one first. */
  readonly opened: readonly OpenedFile[];
  /** The files that have a tab at the right. */
  readonly tabs: readonly OpenedFile[];
  /** The right side is put away. Its tabs stay. */
  readonly hidden: boolean;
}

export type SpotStorage = Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;

const KEY = "konsolai.web.looks";
/** So many conversations are remembered; the oldest go first. */
export const MAX_LOOKS = 100;
export const NO_LOOK: Look = { file: null, reading: null, opened: [], tabs: [], hidden: false };

function readLooks(storage: SpotStorage): readonly (readonly [string, Look])[] {
  try {
    const value: unknown = JSON.parse(storage?.getItem(KEY) ?? "[]");
    return (Array.isArray(value) ? value : []).flatMap((row: unknown) => {
      if (!Array.isArray(row) || typeof row[0] !== "string" || !isRecord(row[1])) {
        return [];
      }
      const place = row[1]["reading"];
      const reading = isRecord(place) && typeof place["seq"] === "number" && typeof place["into"] === "number" ? { seq: place["seq"], into: place["into"] } : null;
      return [[row[0], { file: readFile(row[1]["file"]), reading, opened: readFiles(row[1]["opened"]), tabs: readFiles(row[1]["tabs"]), hidden: row[1]["hidden"] === true }] as const];
    });
  } catch {
    return [];
  }
}

export function readLook(storage: SpotStorage, session: string): Look {
  return readLooks(storage).find(([id]) => id === session)?.[1] ?? NO_LOOK;
}

export function keepLook(storage: SpotStorage, session: string, change: Partial<Look>): void {
  const all = readLooks(storage);
  const before = all.find(([id]) => id === session)?.[1] ?? NO_LOOK;
  const look = { ...before, ...change };
  if (JSON.stringify(look) === JSON.stringify(before)) {
    return;
  }
  const others = all.filter(([id]) => id !== session);
  const next = look.file === null && look.reading === null && look.opened.length === 0 && look.tabs.length === 0 && !look.hidden ? others : [...others, [session, look] as const].slice(-MAX_LOOKS);
  try {
    storage?.setItem(KEY, JSON.stringify(next));
  } catch {
    // The place counts for this visit only.
  }
}

/** What stands beside the chat and is no file: kept as it is, for the next visit. */
export function readBeside<T>(storage: SpotStorage, name: "app" | "design", read: (value: Readonly<Record<string, unknown>>) => T | null): T | null {
  try {
    const value: unknown = JSON.parse(storage?.getItem(`konsolai.web.beside.${name}`) ?? "null");
    return isRecord(value) ? read(value) : null;
  } catch {
    return null;
  }
}

export function keepBeside(storage: SpotStorage, name: "app" | "design", value: unknown): void {
  try {
    if (value === null) {
      storage?.removeItem(`konsolai.web.beside.${name}`);
    } else {
      storage?.setItem(`konsolai.web.beside.${name}`, JSON.stringify(value));
    }
  } catch {
    // It counts for this visit only.
  }
}
