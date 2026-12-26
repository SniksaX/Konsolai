// An element that the user picked in the running app: what the script in the app
// answers, what the server found, and how the page names it. Everything that
// comes from the app is text of a stranger.

import { reveal } from "./format.ts";
import { isRecord, readNumber, readText } from "./read.ts";

/** Picked is what the server found. It goes with a message as it is shown. */
export interface Picked {
  readonly element: string;
  /** A short name, such as Sidebar. An older pick has none. */
  readonly name?: string;
  readonly text?: string;
  readonly selector?: string;
  readonly components?: readonly string[];
  /** The file below the project; absent when the app does not say it. */
  readonly file?: string;
  readonly line?: number;
  readonly code?: string;
  /** The line is of what is around the element. */
  readonly around?: boolean;
}

export const PICK_TEXT_NEEDED = "Write what to do with the picked element before you send it.";

/** readPicked reads a pick of the server, or null. */
export function readPicked(value: unknown): Picked | null {
  if (!isRecord(value) || readText(value["element"]).length === 0) {
    return null;
  }
  const file = readText(value["file"]);
  const line = readNumber(value["line"]);
  const name = readText(value["name"]);
  const text = readText(value["text"]);
  const selector = readText(value["selector"]);
  const components = (Array.isArray(value["components"]) ? value["components"] : []).map(readText).filter((name) => name.length > 0);
  return {
    element: readText(value["element"]),
    ...(name.length > 0 ? { name } : {}),
    ...(text.length > 0 ? { text } : {}),
    ...(selector.length > 0 ? { selector } : {}),
    ...(components.length > 0 ? { components } : {}),
    ...(file.length > 0 && line !== null && line > 0
      ? { file, line, code: readText(value["code"]), ...(value["around"] === true ? { around: true } : {}) }
      : {}),
  };
}

/** What the page shows of a pick: all that goes with the message. */
export interface PickedWords {
  readonly name: string;
  /** The tag, when the name is something else. */
  readonly element: string;
  readonly text: string;
  readonly known: boolean;
  /** File and line, or that they are not known. */
  readonly place: string;
  readonly code: string;
  readonly more: string;
}

export function pickedWords(picked: Picked): PickedWords {
  const known = picked.file !== undefined && picked.line !== undefined;
  const components = picked.components ?? [];
  const tag = `<${reveal(picked.element)}>`;
  const name = reveal(picked.name ?? "");
  const named = name.length > 0 && name !== reveal(picked.element);
  return {
    name: named ? name : tag,
    element: named ? tag : "",
    text: reveal(picked.text ?? ""),
    known,
    place: known ? `${reveal(picked.file ?? "")}:${picked.line}${picked.around === true ? " (what is around it)" : ""}` : "The app does not say which file it comes from",
    code: known ? reveal(picked.code ?? "") : "",
    more: [components.length > 0 ? `in ${components.map(reveal).join(", ")}` : "", reveal(picked.selector ?? "")].filter((part) => part.length > 0).join(" · "),
  };
}

/**
 * fromProject turns the file of a sent pick, which starts at the folder of the
 * session, into one that starts at the project.
 */
export function fromProject(picked: Picked, below: string): Picked {
  if (picked.file === undefined || below.length === 0) {
    return picked;
  }
  const parts: string[] = [];
  for (const part of `${below}/${picked.file}`.split("/")) {
    if (part === "..") {
      parts.pop();
    } else if (part.length > 0 && part !== ".") {
      parts.push(part);
    }
  }
  return { ...picked, file: parts.join("/") };
}

/** frameOrigin is the address of a shown app, only at the host name of the page and never the page itself. */
export function frameOrigin(value: unknown, page: { readonly hostname: string; readonly origin: string }): string | null {
  try {
    const url = new URL(readText(isRecord(value) ? value["url"] : undefined));
    return url.protocol === "http:" && url.hostname === page.hostname && url.origin !== page.origin ? url.origin : null;
  } catch {
    return null;
  }
}

export interface Box {
  readonly left: number;
  readonly top: number;
  readonly width: number;
  readonly height: number;
}

/** What the script in the app says about a point. */
export interface Found {
  readonly box: Box | null;
  readonly tag: string;
  readonly name: string;
  /** The names of the element and of what is around it, the element first. */
  readonly names: readonly string[];
  /** The body of the request that finds the line. The server checks each part. */
  readonly clues: Readonly<Record<string, unknown>>;
}

const MOST = 2000;
const MOST_NAME = 40;
const MOST_NAMES = 6;
const short = (value: unknown): string => (typeof value === "string" ? value.slice(0, MOST) : "");
const whole = (value: unknown): number => (typeof value === "number" && Number.isInteger(value) && Math.abs(value) < 1e9 ? value : 0);

const label = (value: unknown): string => reveal(short(value).slice(0, MOST_NAME).trim());

/** readBuilt is whether the app says that it is a production build, or null without an answer. */
export function readBuilt(data: unknown): boolean | null {
  return isRecord(data) && typeof data["built"] === "boolean" ? data["built"] : null;
}

/** readDev is the command of the dev version of a shown app, or null. */
export function readDev(answer: unknown): string | null {
  const command = isRecord(answer) ? readText(answer["dev"]).trim() : "";
  return command.length > 0 ? reveal(command) : null;
}

/** readFound reads an answer of the app and keeps only what is known, and little of it. */
export function readFound(data: unknown): Found | null {
  if (!isRecord(data) || data["konsolai"] !== "element") {
    return null;
  }
  const numbers = Array.isArray(data["box"]) ? data["box"] : [];
  const [left, top, width, height] = numbers.map((n) => (typeof n === "number" && Number.isFinite(n) ? n : Number.NaN));
  const clues = (Array.isArray(data["clues"]) ? data["clues"].slice(0, 60) : []).filter(isRecord).map((clue) => ({
    url: short(clue["url"]),
    file: short(clue["file"]),
    line: whole(clue["line"]),
    column: whole(clue["column"]),
    ...(typeof clue["tag"] === "number" ? { tag: whole(clue["tag"]) } : {}),
    outer: clue["outer"] === true,
  }));
  return {
    box: [left, top, width, height].every((n) => n !== undefined && !Number.isNaN(n)) ? { left: left ?? 0, top: top ?? 0, width: width ?? 0, height: height ?? 0 } : null,
    tag: label(data["tag"]),
    name: label(data["name"]),
    names: (Array.isArray(data["names"]) ? data["names"].slice(0, MOST_NAMES) : []).map(label),
    clues: {
      tag: short(data["tag"]),
      name: short(data["name"]),
      text: short(data["text"]),
      selector: short(data["selector"]),
      components: (Array.isArray(data["components"]) ? data["components"].slice(0, 20) : []).map(short),
      clues,
    },
  };
}
