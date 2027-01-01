// The page of a designer as its last look saw it: the readers of the API and where the
// elements lie in a picture. Every text here is of the page.

import { reveal } from "./format.ts";
import type { Picked } from "./pick.ts";
import { isRecord, readArray, readNumber, readStringList, readText } from "./read.ts";

export interface PageView {
  readonly name: string;
  /** How wide the screen is, in pixels of the page. */
  readonly width: number;
  /** Names the picture, "" when it is gone. */
  readonly hash: string;
  readonly across: number;
  readonly down: number;
  /** The newest look did not show this screen: the picture is of a look before it. */
  readonly old: boolean;
}

export interface MemberPage {
  /** When it was opened, or null. */
  readonly at: number | null;
  readonly path: string;
  /** Why nobody saw it, or "". */
  readonly why: string;
  readonly found: readonly string[];
  readonly notes: readonly string[];
  readonly views: readonly PageView[];
}

export function readPage(value: unknown): MemberPage | null {
  if (!isRecord(value)) {
    return null;
  }
  const at = Date.parse(readText(value["at"]));
  return {
    at: Number.isNaN(at) ? null : at,
    path: readText(value["path"]),
    why: readText(value["why"]),
    found: readStringList(value["found"]),
    notes: readStringList(value["notes"]),
    views: readArray(value["views"])
      .filter(isRecord)
      .map((view) => ({ name: readText(view["name"]), width: readNumber(view["width"]) ?? 0, hash: readText(view["hash"]), across: readNumber(view["picture_width"]) ?? 0, down: readNumber(view["picture_height"]) ?? 0, old: view["old"] === true })),
  };
}

/** viewOf is the picture of one screen, or that of another one when there is none. */
export function viewOf(page: MemberPage | null, size: string): PageView | null {
  const there = page?.views.filter((view) => view.hash.length > 0) ?? [];
  return there.find((view) => view.name === size) ?? there[0] ?? null;
}

/** screenNote says it when what is shown is not the newest look at the chosen screen, or "". */
export function screenNote(view: PageView | null, size: string, works: boolean): string {
  if (view === null) {
    return "";
  }
  const named = (name: string): string => (name === "phone" ? "a phone" : name === "desktop" ? "a desktop" : name);
  if (view.name !== size) {
    return `There is no picture on ${named(size)}${works ? " yet" : ""}. This is ${named(view.name)}.`;
  }
  return view.old ? `The last look did not show ${named(size)}. This picture is a little older.` : "";
}

/** An element in a picture, in pixels of the page. */
export interface PagePart {
  readonly element: string;
  readonly name: string;
  readonly text: string;
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export function readParts(value: unknown): readonly PagePart[] {
  return readArray(isRecord(value) ? value["parts"] : null)
    .filter(isRecord)
    .map((part) => ({
      element: readText(part["element"]),
      name: readText(part["name"]),
      text: readText(part["text"]),
      x: readNumber(part["x"]) ?? 0,
      y: readNumber(part["y"]) ?? 0,
      width: readNumber(part["width"]) ?? 0,
      height: readNumber(part["height"]) ?? 0,
    }));
}

/** tallOf is how much of the page the picture shows, in pixels of the page. */
function tallOf(view: PageView): number {
  return view.across > 0 ? (view.down * view.width) / view.across : 0;
}

/** partAt is the smallest element at a place of the picture, from 0 to 1 each way, or null. Of two with one size it is the inner one. */
export function partAt(parts: readonly PagePart[], view: PageView, across: number, down: number): PagePart | null {
  const x = across * view.width;
  const y = down * tallOf(view);
  let best: PagePart | null = null;
  for (const part of parts) {
    const inside = x >= part.x && x <= part.x + part.width && y >= part.y && y <= part.y + part.height;
    if (inside && (best === null || part.width * part.height <= best.width * best.height)) {
      best = part;
    }
  }
  return best;
}

/** placeOf is where an element lies in the picture, in percent. */
export function placeOf(part: PagePart, view: PageView): { readonly left: string; readonly top: string; readonly width: string; readonly height: string } {
  const tall = tallOf(view);
  const percent = (from: number, to: number, all: number): readonly [string, string] => {
    const start = Math.min(Math.max(from, 0), all);
    const end = Math.min(Math.max(to, start), all);
    return all > 0 ? [`${(start / all) * 100}%`, `${((end - start) / all) * 100}%`] : ["0%", "0%"];
  };
  const [left, width] = percent(part.x, part.x + part.width, view.width);
  const [top, height] = percent(part.y, part.y + part.height, tall);
  return { left, top, width, height };
}

/** pickOf is the element as it goes with a message. */
export function pickOf(part: PagePart): Picked {
  return { element: part.element, ...(part.text.length > 0 ? { text: part.text } : {}), ...(part.name.length > 0 ? { selector: `${part.element}${part.name}` } : {}) };
}

/** hasPicture says whether a picture of the page can still be shown. */
export function hasPicture(page: MemberPage | null | undefined): boolean {
  return page?.views.some((view) => view.hash.length > 0) === true;
}

/** pageSource is where the picture of a look is. */
export function pageSource(sessionId: string, view: PageView): string {
  return `/api/sessions/${encodeURIComponent(sessionId)}/team/pages/${view.hash}`;
}

/** partWords names an element for the user. */
export function partWords(part: PagePart): string {
  const text = reveal(part.text);
  return text.length > 0 ? `${text} (${reveal(part.element)})` : reveal(`${part.element}${part.name}`);
}

const ZOOMS: readonly number[] = [0.1, 0.25, 0.33, 0.5, 0.67, 0.75, 1, 1.25, 1.5, 2, 3];

/** nextZoom is the next step up or down from any zoom. */
export function nextZoom(zoom: number, by: 1 | -1): number {
  const near = 0.005;
  return (by > 0 ? ZOOMS.find((step) => step > zoom + near) : ZOOMS.filter((step) => step < zoom - near).at(-1)) ?? (by > 0 ? (ZOOMS.at(-1) ?? 1) : (ZOOMS[0] ?? 1));
}
