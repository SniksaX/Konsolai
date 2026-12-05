// "@" in the composer: complete a file or folder of the session's workspace.
// The server lists one folder level under the typed prefix (the same listing
// as the terminal @ menu); the core attaches each @path when the turn runs.

import { isRecord, readArray, readBool, readTrimmed } from "./read.ts";

export interface MentionEntry {
  /** Path relative to the workspace; a folder ends with "/". */
  readonly path: string;
  readonly dir: boolean;
  readonly sensitive: boolean;
}

export interface MentionList {
  readonly entries: readonly MentionEntry[];
  readonly capped: boolean;
}

/** The @ token being typed: where its "@" is and what follows it. */
export interface MentionToken {
  readonly start: number;
  readonly query: string;
}

// The core's mention rules (internal/turn/attach.go): an @ starts a mention
// at the start or after one of these; whitespace and these end the token.
const BOUNDARY = /[\s([{"']/;
const TOKEN_END = /[\s,;)\]}]/;

/**
 * mentionAt returns the @ token under the cursor: from an @ on a word boundary
 * up to the cursor, with no token end in between. An escaped "\@", an @ inside
 * a word (an e-mail) or a cursor past the token is not a mention.
 */
export function mentionAt(text: string, cursor: number): MentionToken | null {
  const end = Math.max(0, Math.min(cursor, text.length));
  for (let index = end - 1; index >= 0; index -= 1) {
    const ch = text[index] ?? "";
    if (ch === "@") {
      const before = index > 0 ? (text[index - 1] ?? "") : "";
      if (index > 0 && !BOUNDARY.test(before)) {
        return null;
      }
      return { start: index, query: text.slice(index + 1, end) };
    }
    if (TOKEN_END.test(ch)) {
      return null;
    }
  }
  return null;
}

/**
 * applyMention replaces the typed token with the chosen entry. A file ends the
 * token (a space follows unless one is already there); a folder keeps the
 * cursor after its "/" so the next level completes.
 */
export function applyMention(text: string, token: MentionToken, entry: MentionEntry): { readonly text: string; readonly cursor: number } {
  const tokenEnd = token.start + 1 + token.query.length;
  let rest = text.slice(tokenEnd);
  // The cursor may sit inside a longer token: the chosen path replaces it all.
  const tail = rest.search(TOKEN_END);
  rest = tail < 0 ? "" : rest.slice(tail);
  const inserted = `@${entry.path}`;
  const head = text.slice(0, token.start) + inserted;
  if (entry.dir) {
    return { text: head + rest, cursor: head.length };
  }
  const spaced = rest.startsWith(" ") ? rest : ` ${rest}`;
  return { text: head + spaced, cursor: head.length + 1 };
}

/** readMentions reads GET /api/files/mentions; anything else is null. */
export function readMentions(value: unknown): MentionList | null {
  if (!isRecord(value) || !Array.isArray(value["entries"])) {
    return null;
  }
  const entries: MentionEntry[] = [];
  for (const raw of readArray(value["entries"])) {
    if (!isRecord(raw)) {
      continue;
    }
    const path = readTrimmed(raw["path"]);
    if (path.length === 0 || path.startsWith("/")) {
      continue;
    }
    entries.push({ path, dir: readBool(raw["dir"]) === true, sensitive: readBool(raw["sensitive"]) === true });
  }
  return { entries, capped: readBool(value["capped"]) === true };
}

/** mentionsURL is the completion request for a workspace and typed prefix. */
export function mentionsURL(workspace: string, query: string): string {
  const params = new URLSearchParams({ workspace, q: query });
  return `/api/files/mentions?${params.toString()}`;
}

/** One run of a message: plain text, or an @ mention that names a file. */
export interface MentionSegment {
  readonly text: string;
  /** Present on a file mention: the workspace-relative path to open. */
  readonly path?: string;
}

/**
 * linkablePath tells a file mention from everything else an @ can start: a
 * folder ("src/"), a handle ("@john", no "." and no "/"), an absolute path or
 * a climb, none of which the panel can open.
 */
function linkablePath(path: string): boolean {
  if (path.length === 0 || path.endsWith("/") || path.startsWith("/") || path.startsWith("~")) {
    return false;
  }
  if (!path.includes(".") && !path.includes("/")) {
    return false;
  }
  return !path.split("/").some((segment) => segment === ".." || segment === "");
}

/**
 * mentionSegments splits a message into text and file mentions, by the core's
 * rules (an @ on a word boundary, ended by whitespace or , ; ) ] }; "\@" and
 * an @ inside a word stay text), so a link names exactly what was attached.
 */
export function mentionSegments(text: string): readonly MentionSegment[] {
  const segments: MentionSegment[] = [];
  let plain = "";
  let index = 0;
  while (index < text.length) {
    const ch = text[index] ?? "";
    const before = index > 0 ? (text[index - 1] ?? "") : "";
    if (ch === "@" && (index === 0 || BOUNDARY.test(before))) {
      let end = index + 1;
      while (end < text.length && !TOKEN_END.test(text[end] ?? "")) {
        end += 1;
      }
      const path = text.slice(index + 1, end);
      if (linkablePath(path)) {
        if (plain.length > 0) {
          segments.push({ text: plain });
          plain = "";
        }
        segments.push({ text: `@${path}`, path });
        index = end;
        continue;
      }
    }
    plain += ch;
    index += 1;
  }
  if (plain.length > 0 || segments.length === 0) {
    segments.push({ text: plain });
  }
  return segments;
}

/** mentionFiles lists the files a draft names with @, each once, in order. */
export function mentionFiles(text: string): readonly string[] {
  const files: string[] = [];
  for (const segment of mentionSegments(text)) {
    if (segment.path !== undefined && !files.includes(segment.path)) {
      files.push(segment.path);
    }
  }
  return files;
}

/** workspaceFileURL reads one file of a workspace for the right panel. */
export function workspaceFileURL(workspace: string, path: string): string {
  const params = new URLSearchParams({ workspace, path });
  return `/api/files/read?${params.toString()}`;
}
