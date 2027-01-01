// Session-detail paging (R2) for the page. The server pages messages newest
// first: messages are oldest→newest inside one page, `has_more` says an older
// page exists and `next_cursor` is the opaque token to fetch it with. These
// helpers merge an older page in front of the current one without duplicates.

import type { Message, SessionDetail } from "./types.ts";
import { readArray, readBool, readNumber, readRecord, readText, readTrimmed } from "./read.ts";

const ROLES: ReadonlySet<string> = new Set(["user", "assistant", "tool"]);

function readRole(value: unknown): Message["role"] {
  const role = readTrimmed(value);
  return (ROLES.has(role) ? role : "assistant") as Message["role"];
}

function readToolCalls(value: unknown): Message["tool_calls"] {
  return Array.isArray(value) ? (value as Message["tool_calls"]) : null;
}

function readOptionalText(value: unknown): string | null {
  return typeof value === "string" ? value : null;
}

/** readMessage normalizes one stored message; a non-object becomes null. */
export function readMessage(value: unknown): Message | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const seq = readNumber(record["seq"]);
  if (seq === null) {
    return null;
  }
  const message: Message = {
    seq: Math.trunc(seq),
    role: readRole(record["role"]),
    content: readText(record["content"]),
    html: typeof record["html"] === "string" ? (record["html"] as string) : null,
    tool_calls: readToolCalls(record["tool_calls"]),
    tool_call_id: readOptionalText(record["tool_call_id"]),
    cwd: readOptionalText(record["cwd"]),
  };
  const contentTruncated = readBool(record["content_truncated"]);
  const contentBytes = readNumber(record["content_bytes"]);
  return {
    ...message,
    ...(contentTruncated !== null ? { content_truncated: contentTruncated } : {}),
    ...(typeof record["created_at"] === "string" ? { created_at: record["created_at"] } : {}),
    ...(Array.isArray(record["attachments"]) ? { attachments: record["attachments"] as NonNullable<Message["attachments"]> } : {}),
    ...(record["picked"] !== undefined ? { picked: record["picked"] } : {}),
    ...(contentBytes !== null ? { content_bytes: Math.max(0, Math.trunc(contentBytes)) } : {}),
  };
}

/** readMessageList normalizes a page's messages (or anything else) safely. */
export function readMessageList(value: unknown): readonly Message[] {
  const record = readRecord(value);
  const source = record !== null ? record["messages"] : value;
  const messages: Message[] = [];
  for (const raw of readArray(source)) {
    const message = readMessage(raw);
    if (message !== null) {
      messages.push(message);
    }
  }
  return messages;
}

/** readNextCursor reads the opaque next-page token, or null. */
export function readNextCursor(value: unknown): string | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const cursor = readTrimmed(record["next_cursor"]);
  return cursor.length > 0 ? cursor : null;
}

/** hasOlderMessages is true only when the server says a page exists. */
export function hasOlderMessages(value: unknown): boolean {
  const record = readRecord(value);
  return record !== null && readBool(record["has_more"]) === true;
}

/**
 * mergeOlderMessages puts an older page in front of the current list. It sorts
 * by seq and drops duplicates, so re-fetching a page can never duplicate rows.
 */
export function mergeOlderMessages(
  current: readonly Message[],
  page: readonly Message[],
): readonly Message[] {
  const bySeq = new Map<number, Message>();
  for (const message of current) {
    bySeq.set(message.seq, message);
  }
  for (const message of page) {
    if (!bySeq.has(message.seq)) {
      bySeq.set(message.seq, message);
    }
  }
  return [...bySeq.values()].sort((left, right) => left.seq - right.seq);
}

/**
 * prependOlderPage returns the session detail with the older page merged in
 * and the paging metadata taken from that page (it is the oldest page so far).
 */
export function prependOlderPage(detail: SessionDetail, page: unknown): SessionDetail {
  const pageMessages = readMessageList(page);
  return {
    ...detail,
    messages: mergeOlderMessages(readMessageList(detail), pageMessages),
    has_more: hasOlderMessages(page),
    next_cursor: readNextCursor(page),
  };
}

/**
 * keepOlderPages puts a newer answer of the same session in place, with the older
 * pages that the user loaded. The server sends only the newest page.
 */
export function keepOlderPages(previous: SessionDetail | null, detail: SessionDetail): SessionDetail {
  const first = detail.messages?.[0]?.seq;
  if (previous === null || previous.id !== detail.id || first === undefined) {
    return detail;
  }
  const had = previous.messages ?? [];
  const older = had.filter((message) => message.seq < first);
  // Without a message of both pages something could be missing between them.
  if (older.length === 0 || older.length === had.length) {
    return detail;
  }
  return { ...detail, messages: [...older, ...detail.messages], has_more: hasOlderMessages(previous), next_cursor: readNextCursor(previous) };
}

/** canLoadOlder is true when the page should offer "Load older messages". */
export function canLoadOlder(detail: SessionDetail | null | undefined): boolean {
  if (detail === null || detail === undefined) {
    return false;
  }
  const record = detail as unknown as Record<string, unknown>;
  return hasOlderMessages(record) && readNextCursor(record) !== null;
}

/** messageServerTruncated is true when R2 already capped this tool message. */
export function messageServerTruncated(value: unknown): boolean {
  const record = readRecord(value);
  return record !== null && readBool(record["content_truncated"]) === true;
}

/**
 * truncateAfterLastUserPrompt removes the answer that Regenerate is about to
 * replace: everything after the last user prompt goes from the page view. The
 * old user bubble stays (R2: the regenerate turn shows no new user message).
 * The server copy is untouched until the regenerate POST succeeds.
 */
export function truncateAfterLastUserPrompt(messages: readonly Message[]): readonly Message[] {
  let lastUser = -1;
  for (let index = 0; index < messages.length; index += 1) {
    if (messages[index]?.role === "user") {
      lastUser = index;
    }
  }
  if (lastUser < 0) {
    return [...messages];
  }
  return messages.slice(0, lastUser + 1);
}
