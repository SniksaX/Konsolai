// WEB-24 F8: approval-mode client policy (never-auto kinds and plan hiding).

import test from "node:test";
import assert from "node:assert/strict";

import {
  APPROVAL_TOOLTIP,
  approvalTooltipFor,
  isNeverAutoQuestion,
  shouldRenderAnsweredQuestion,
  shouldRenderPlanCard,
  shouldRenderQuestion,
} from "../src/approval.ts";

test("F8 the never-auto kinds are the only ones under all_safe", () => {
  for (const kind of ["sensitive_write", "run_written_file", "remote_confirm", "mcp_private", "host_command", "keep_files", "check_running"]) {
    assert.equal(isNeverAutoQuestion(kind), true, kind);
    assert.equal(shouldRenderQuestion(kind, "all_safe"), true, kind);
  }
  for (const kind of [
    "plan_approval",
    "outside_plan",
    "confirm_action",
    "set_confirm",
    "index_confirm",
    "run_confirm",
    "undo_confirm",
    "unknown_kind",
  ]) {
    assert.equal(isNeverAutoQuestion(kind), false, kind);
    assert.equal(shouldRenderQuestion(kind, "all_safe"), false, kind);
  }
  // Ask always renders every card.
  assert.equal(shouldRenderQuestion("outside_plan", "ask"), true);
  assert.equal(shouldRenderQuestion("plan_approval", undefined), true);
});

test("F8 an all_safe session never paints the plan card", () => {
  assert.equal(shouldRenderPlanCard("all_safe"), false);
  assert.equal(shouldRenderPlanCard("ask"), true);
  assert.equal(shouldRenderPlanCard(undefined), true);
});

test("F8 the selector tooltip states the never-auto rule exactly", () => {
  assert.equal(
    APPROVAL_TOOLTIP,
    "Don't ask never covers code-running writes, written-file runs, commands that leave the sandbox, keeping files outside the plan, remote confirmations or private MCP server consents.",
  );
  assert.equal(approvalTooltipFor("all_safe"), APPROVAL_TOOLTIP);
  assert.match(approvalTooltipFor("ask"), /Ask keeps every confirmation/);
  assert.match(approvalTooltipFor("ask"), /code-running writes, written-file runs, .*, remote confirmations or private MCP server consents/);
});

test("F8 answered cards follow the same all_safe suppression", () => {
  assert.equal(shouldRenderAnsweredQuestion("outside_plan", "all_safe"), false);
  assert.equal(shouldRenderAnsweredQuestion("plan_approval", "all_safe"), false);
  assert.equal(shouldRenderAnsweredQuestion("sensitive_write", "all_safe"), true);
  assert.equal(shouldRenderAnsweredQuestion("outside_plan", "ask"), true);
});
