// 0.7.1 A7: the run summary facts (files table with folder grouping, commands
// with duration and exit), over REAL session details.
import test from "node:test";
import assert from "node:assert/strict";

import { buildConversation } from "../src/conversation.ts";
import { groupSummaryFiles } from "../src/workSummary.ts";
import type { SessionDetail } from "../src/types.ts";
import { loadJSON } from "./v071/fixtures.ts";

const NOW = Date.parse("2026-12-05T14:59:00Z");

test("v071 summary: up to 8 files stay one flat list", () => {
  const [turn] = buildConversation({ session: loadJSON<SessionDetail>("build-detail.json"), turnActive: false, now: NOW });
  assert.deepEqual(
    turn?.files.map((file) => `${file.path} +${file.added} -${file.removed}${file.isNew ? " new" : ""}`),
    ["src/db.ts +5 -0 new", "src/app.ts +3 -0 new"],
  );
  const grouped = groupSummaryFiles(turn?.files ?? []);
  assert.equal(grouped.grouped, false);
  assert.equal(grouped.groups.length, 1);
});

test("v071 summary: more than 8 files group by folder", () => {
  const [turn] = buildConversation({ session: loadJSON<SessionDetail>("bulk-detail.json"), turnActive: false, now: NOW });
  assert.equal(turn?.files.length, 10);
  const grouped = groupSummaryFiles(turn?.files ?? []);
  assert.equal(grouped.grouped, true);
  assert.deepEqual(
    grouped.groups.map((group) => `${group.folder}:${group.files.length}`),
    ["src/routes:6", "src/lib:4"],
  );
  assert.deepEqual(grouped.groups[0]?.files.map((file) => file.name).slice(0, 2), ["r1.ts", "r2.ts"]);
  assert.equal(grouped.total, 10);
});

test("v071 summary: commands carry duration and an exit, blocked or timeout chip", () => {
  const [turn] = buildConversation({ session: loadJSON<SessionDetail>("build-detail.json"), turnActive: false, now: NOW });
  assert.deepEqual(
    turn?.commands.map((command) => `${command.command}|${command.chip}|${command.tone}|${command.duration}`),
    ["echo ok|exit 0|ok|4ms", "ls missing-dir|exit 2|bad|3ms", "sudo ls|blocked|bad|", "sleep 5|timeout|bad|1.0s"],
  );
});
