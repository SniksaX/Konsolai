// Tests for the R4 plan progress derivation.

import test from "node:test";
import assert from "node:assert/strict";

import { createLiveState } from "../src/live.ts";
import type { LiveState } from "../src/live.ts";
import { planProgress } from "../src/plan.ts";
import type { PlanData } from "../src/types.ts";

const PLAN: PlanData = {
  summary: "Fix the retry",
  files: ["internal/upload/worker.go", "docs/guide.md"],
  commands: ["go build ./...", "go test ./..."],
};

function stateWith(overrides: Partial<LiveState> = {}): LiveState {
  return { ...createLiveState(1), ...overrides };
}

test("planProgress is empty without a plan", () => {
  assert.deepEqual(planProgress(null, undefined), { files: [], commands: [], current: null, total: 0, done: 0 });
  assert.deepEqual(planProgress({} as PlanData, undefined), { files: [], commands: [], current: null, total: 0, done: 0 });
});

test("planProgress ticks files from live file changes and commands from tool frames", () => {
  const live = stateWith({
    liveFileChanges: [
      {
        path: "internal/upload/worker.go",
        isNew: false,
        isDeleted: false,
        linesAdded: 3,
        linesRemoved: 1,
        diff: "+x",
        truncated: false,
        originalBytes: 10,
      },
    ],
    activity: [
      {
        id: "call-1",
        tool: "run_shell",
        summary: "go build ./...",
        status: "ok",
        meta: null,
        durationNs: 1,
        reason: null,
        inPlan: true,
        startedAtMs: 1,
      },
    ],
  });
  const progress = planProgress(PLAN, live);
  assert.deepEqual(
    progress.files.map((item) => [item.label, item.done]),
    [
      ["internal/upload/worker.go", true],
      ["docs/guide.md", false],
    ],
  );
  assert.deepEqual(
    progress.commands.map((item) => [item.label, item.done]),
    [
      ["go build ./...", true],
      ["go test ./...", false],
    ],
  );
  assert.equal(progress.done, 2);
  assert.equal(progress.total, 4);
  assert.equal(progress.current?.label, "docs/guide.md");
});

test("planProgress matches a command in the activity meta and tolerates missing lists", () => {
  const live = stateWith({
    activity: [
      {
        id: "call-2",
        tool: "run_shell",
        summary: "shell",
        status: "ok",
        meta: "go test ./...",
        durationNs: 2,
        reason: null,
        inPlan: true,
        startedAtMs: 1,
      },
    ],
  });
  const progress = planProgress({ summary: "s", commands: ["go test ./..."] }, live);
  assert.equal(progress.commands[0]?.done, true);
  assert.equal(progress.current, null);
  // A plan with no files/commands still works.
  assert.deepEqual(planProgress({ summary: "only summary" }, live).total, 0);
});
