// Tests for R2 session paging: merge older pages without duplicates.

import test from "node:test";
import assert from "node:assert/strict";

import type { Message, SessionDetail } from "../src/types.ts";
import {
  canLoadOlder,
  hasOlderMessages,
  mergeOlderMessages,
  messageServerTruncated,
  keepOlderPages,
  prependOlderPage,
  readMessage,
  truncateAfterLastUserPrompt,
  readMessageList,
  readNextCursor,
} from "../src/session.ts";

function message(seq: number, content = `m${seq}`): Message {
  return {
    seq,
    role: "assistant",
    content,
    html: null,
    tool_calls: null,
    tool_call_id: null,
    cwd: null,
  };
}

const DETAIL = {
  id: "s1",
  title: "Session",
  status: "finished",
  created_at: "",
  updated_at: "",
  messages: [message(5), message(6)],
  actions: [],
  file_changes: [],
  has_more: true,
  next_cursor: "cursor-1",
} as unknown as SessionDetail;

test("mergeOlderMessages sorts by seq and drops duplicates", () => {
  const merged = mergeOlderMessages([message(5), message(6)], [message(3), message(5), message(4)]);
  assert.deepEqual(
    merged.map((row) => row.seq),
    [3, 4, 5, 6],
  );
  // Current rows win over a duplicated page row.
  const current = [message(5, "current")];
  const page = [message(5, "page")];
  assert.equal(mergeOlderMessages(current, page)[0]?.content, "current");
});

test("prependOlderPage merges the page in front and updates the cursor", () => {
  const next = prependOlderPage(DETAIL, {
    messages: [message(3), message(4)],
    has_more: false,
    next_cursor: null,
  });
  assert.deepEqual(
    next.messages.map((row) => row.seq),
    [3, 4, 5, 6],
  );
  assert.equal(next.has_more, false);
  assert.equal(next.next_cursor, null);
});

test("readMessage normalizes stored rows and keeps the R2 cap flags", () => {
  const row = readMessage({
    seq: 7,
    role: "tool",
    content: "output\n\n[content truncated: showing the first 8192 of 20000 bytes]",
    html: null,
    tool_calls: [],
    content_truncated: true,
    content_bytes: 20000,
  });
  assert.equal(row?.seq, 7);
  assert.equal(row?.role, "tool");
  assert.equal(row?.content_truncated, true);
  assert.equal(row?.content_bytes, 20000);
  assert.equal(messageServerTruncated(row), true);
  assert.equal(messageServerTruncated({ content_truncated: false }), false);
  assert.equal(readMessage(null), null);
  assert.equal(readMessage({ role: "user" }), null);
  // An unknown role becomes assistant instead of leaking into the renderer.
  assert.equal(readMessage({ seq: 1, role: "system" })?.role, "assistant");
});

test("readMessageList and readNextCursor tolerate malformed pages", () => {
  assert.equal(readMessageList({ messages: [message(1), null, { seq: "x" }] }).length, 1);
  assert.deepEqual(readMessageList(null), []);
  assert.equal(readNextCursor({ next_cursor: " c " }), "c");
  assert.equal(readNextCursor({ next_cursor: "" }), null);
  assert.equal(readNextCursor(null), null);
});

test("canLoadOlder needs has_more and a cursor", () => {
  assert.equal(hasOlderMessages(DETAIL), true);
  assert.equal(canLoadOlder(DETAIL), true);
  assert.equal(canLoadOlder({ ...DETAIL, next_cursor: null } as unknown as SessionDetail), false);
  assert.equal(canLoadOlder({ ...DETAIL, has_more: false } as unknown as SessionDetail), false);
  assert.equal(canLoadOlder(null), false);
});

test("truncateAfterLastUserPrompt keeps the last user prompt and drops the answer", () => {
  const messages = [
    { ...message(1), role: "user" as const, content: "first" },
    { ...message(2), content: "first answer" },
    { ...message(3), role: "user" as const, content: "second" },
    { ...message(4), content: "second answer" },
    { ...message(5), role: "tool" as const, content: "tool row" },
    { ...message(6), content: "tail" },
  ];
  const kept = truncateAfterLastUserPrompt(messages);
  assert.deepEqual(
    kept.map((row) => row.seq),
    [1, 2, 3],
  );
  assert.equal(kept[kept.length - 1]?.role, "user");
  // No user prompt at all: nothing is removed.
  assert.equal(truncateAfterLastUserPrompt([message(1)]).length, 1);
  assert.deepEqual(truncateAfterLastUserPrompt([]), []);
});

test("keepOlderPages keeps the pages that the user loaded when the newest one comes again", () => {
  const row = (seq: number): Message => ({ ...message(seq), created_at: "2026-12-01T10:00:00Z" });
  const loaded = { ...DETAIL, messages: [row(1), row(2), row(3)], has_more: false, next_cursor: null };
  const newest = { ...DETAIL, messages: [row(3), row(4)], has_more: true, next_cursor: "c3" };
  const next = keepOlderPages(loaded, newest);
  assert.deepEqual(next.messages.map((one) => one.seq), [1, 2, 3, 4]);
  assert.equal(next.has_more, false);
  assert.equal(keepOlderPages({ ...loaded, id: "another" }, newest), newest);
  assert.equal(keepOlderPages({ ...loaded, messages: [row(1)] }, newest), newest, "something is missing between them");
  const merged = prependOlderPage({ ...DETAIL, messages: [row(3)] }, { messages: [row(1)], has_more: false });
  assert.equal(merged.messages[0]?.created_at, "2026-12-01T10:00:00Z");
});
