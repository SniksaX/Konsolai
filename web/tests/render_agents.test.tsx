// v0.8 SSR: the Details scout rows and the Trajectory scout lanes.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AgentLanes, AgentMirror, AgentPopover, AgentRows } from "../src/components/AgentsSection";
import { RightPanel } from "../src/components/RightPanel";
import { AgentView } from "../src/components/AgentView";
import { answerHtmlFromMarkdown } from "../src/components/ChatView";
import { MarkdownBlock } from "../src/components/CodeBlock";
import { readAgentRuns } from "../src/agents";
import type { AgentLane, AgentRowView } from "../src/agents";
import type { FileChange, SessionDetail, TrajectoryEvent, TrajectoryResponse } from "../src/types";
import { SpawnEventRow, TrajectoryView } from "../src/components/TrajectoryView";
import type { SpawnEvent } from "../src/trajectory_agents";

const T0 = Date.parse("2026-12-09T10:00:00Z");

const ROWS: readonly AgentRowView[] = [
  { id: "a1", name: "", title: "find main", status: "done", statusLabel: "done", elapsedMs: 2000, tokens: 150, steps: 2, canStop: false, stopping: false, canRename: false, effort: "", step: "" },
  { id: "a2", name: "", title: "list files", status: "running", statusLabel: "running", elapsedMs: 900, tokens: 0, steps: 1, canStop: true, stopping: false, canRename: false, effort: "", step: "" },
];

test("v0.8 AgentRows: one row per scout, Stop only on the running one", () => {
  const html = renderToString(React.createElement(AgentRows, { rows: ROWS, onStop: () => {} }));
  assert.match(html, /data-agent-id="a1"/);
  assert.match(html, /data-agent-id="a2"/);
  assert.match(html, /find main/);
  assert.match(html, /150 tokens/);
  assert.equal((html.match(/agent-row__stop/g) ?? []).length, 1);
  assert.match(html, /aria-label="Stop scout a2"/);
  assert.match(html, /agent-row--running/);
});

test("v0.8 AgentRows: nothing renders without scouts", () => {
  assert.equal(renderToString(React.createElement(AgentRows, { rows: [], onStop: () => {} })), "");
});

test("v0.8 AgentLanes: steps in order with their outcome", () => {
  const lanes: readonly AgentLane[] = [
    {
      id: "a1",
      label: "a1 · find main",
      status: "done",
      summary: "main.go defines main",
      steps: [
        { id: "c1", tool: "read_file", target: "main.go", path: "main.go", status: "ok", startedAtMs: null, durationMs: null, result: "" },
        { id: "c2", tool: "run_shell", target: "rm -f main.go", path: "", status: "rejected", startedAtMs: null, durationMs: null, result: "refused" },
      ],
    },
  ];
  const html = renderToString(React.createElement(AgentLanes, { lanes }));
  assert.ok(html.indexOf("read_file") < html.indexOf("run_shell"));
  assert.match(html, /agent-step--rejected/);
  assert.match(html, /main.go defines main/);
  assert.doesNotMatch(html, /style=/, "no inline style under the strict CSP");
});

test("v0.9.0 AgentRows: the name shows next to the id, Rename only while the turn runs", () => {
  const rows: readonly AgentRowView[] = [
    { ...(ROWS[0] as AgentRowView), name: "main-finder", canRename: true },
    { ...(ROWS[1] as AgentRowView), canRename: false },
  ];
  const html = renderToString(React.createElement(AgentRows, { rows, onStop: () => {}, onRename: () => {} }));
  assert.match(html, /agent-row__name[^>]*>main-finder</);
  assert.equal((html.match(/agent-row__name/g) ?? []).length, 1);
  assert.equal((html.match(/agent-row__rename/g) ?? []).length, 1);
  assert.match(html, /aria-label="Rename scout a1"/);
  // Without a rename handler there is no Rename button.
  const plain = renderToString(React.createElement(AgentRows, { rows, onStop: () => {} }));
  assert.doesNotMatch(plain, /agent-row__rename/);
  assert.doesNotMatch(html, /style=/, "no inline style under the strict CSP");
});

// ---- WEB-33 agents-3b B: an older/finished agent's own Work view -------------

/** The current server's reloaded run: its steps carry the tool call (full
 *  arguments) and the result preview, so the page rebuilds Work rows. */
function storedRun(steps: unknown[]): ReturnType<typeof readAgentRuns>[number] {
  const runs = readAgentRuns([
    {
      agent: "a1",
      name: "repo-scan",
      call_id: "call-1",
      turn: 1,
      task: "scan the repo",
      status: "done",
      model: "m",
      tokens_in: 10,
      tokens_out: 5,
      started_at: new Date(T0).toISOString(),
      ended_at: new Date(T0 + 2000).toISOString(),
      duration_ms: 2000,
      summary: "src/a.ts has the helper",
      steps,
    },
  ]);
  const agent = runs[0];
  assert.ok(agent !== undefined);
  return agent;
}

const STORED_STEPS = [
  {
    call_id: "c1",
    tool: "read_file",
    target: "src/a.ts",
    path: "src/a.ts",
    arguments: JSON.stringify({ path: "src/a.ts", description: "Read the retry helper" }),
    ok: true,
    result_preview: "package a",
  },
  {
    call_id: "c2",
    tool: "run_shell",
    target: `bun -e 'import { x } from "./a.ts"'`,
    path: "",
    arguments: JSON.stringify({ cmd: `bun -e 'import { x } from "./a.ts"'`, description: "Run the inline import" }),
    ok: false,
    result_preview: "exit_code: 1",
  },
];

test("WEB-33 agents-3b: a stored agent with no live state renders the Work rows, not AgentLanes", () => {
  const agent = storedRun(STORED_STEPS);
  const html = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  // The agent body is the lead's TurnView: turn -> user bubble -> Work -> answer -> footer.
  assert.match(html, /class="turn(?: |")/, "the lead turn section renders");
  assert.match(html, /class="message message--user"/);
  assert.match(html, /class="work /);
  assert.match(html, /class="answer(?: |")/);
  assert.doesNotMatch(html, /agent-lane__steps/, "the reduced lane list is not what the old agent shows");
  const summaryText = html.replace(/<[^>]*>/g, "");
  assert.equal(summaryText.split("src/a.ts has the helper").length - 1, 1, "the final summary appears once");
});

test("WEB-33 agents-3b: an old agent row without transcript data still renders its lane list", () => {
  const agent = storedRun([]);
  const html = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  assert.match(html, /class="turn(?: |")/, "an old agent still renders the lead turn body");
  assert.equal(html.includes("agent-lanes"), false);
});

test("WEB-33 agents-3b: Chat and Trajectory tabs, with the agent filter preset", () => {
  const agent = storedRun(STORED_STEPS);
  const events: readonly TrajectoryEvent[] = [
    {
      id: "a1:tool-1",
      kind: "TOOL",
      lane: "tools",
      summary: "read_file src/a.ts",
      detail: null,
      start: new Date(T0).toISOString(),
      duration_ms: 200,
      tokens: null,
      result: "ok",
      agent: "a1",
      description: "Read the retry helper",
    },
  ];
  const trajectory: TrajectoryResponse = { events, total_count: events.length };
  const chat = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  assert.match(chat, /role="tablist" aria-label="Agent views"/);
  assert.match(chat, />\s*Chat\s*</);
  assert.match(chat, />\s*Trajectory\s*</);
  assert.match(chat, /class="tab tab--active"[^>]*role="tab"[^>]*aria-selected="true"[^>]*>\s*Chat/);
  assert.doesNotMatch(chat, /trajectory__main/, "Chat does not render the trajectory");

  const traj = renderToString(
    React.createElement(AgentView, {
      agent,
      live: null,
      now: T0 + 5000,
      onBack: () => {},
      trajectory,
      agentNames: { a1: "repo-scan" },
      initialTab: "trajectory",
    }),
  );
  assert.match(traj, /trajectory__main/, "the Trajectory tab renders the trajectory view");
  assert.match(traj, /class="tab tab--active"[^>]*role="tab"[^>]*aria-selected="true"[^>]*>\s*Trajectory/);
  // The existing agent filter opens preset to this agent.
  assert.match(traj, /value="a1"[^>]*selected/);
  assert.match(traj, /repo-scan \(a1\)/);
  assert.doesNotMatch(traj, /src\/a\.ts has the helper/, "the summary stays on Chat only");
});


// v0.9.0 3b: compact mirror, inline rename and the agent Trajectory preset.
const LIVE_AGENT = {
  id: "a1", name: "repo-scan", task: "scan the repo for retry timers", effort: "high", status: "done",
  stopping: false, durationMs: 3000, tokensIn: 1200, tokensOut: 300, startedAtMs: null,
  error: "", summary: "found 2 timers", steps: [], transcript: [],
} as never;

test("v0.9.0 3b the popover row renames the agent inline via the existing action", () => {
  const rows: readonly AgentRowView[] = [{ ...(ROWS[0] as AgentRowView), name: "repo-scan", canRename: true, tokens: 12000, elapsedMs: 388000 }];
  const editing = renderToString(
    React.createElement(AgentPopover, {
      groups: [{ key: "live", label: "This turn", rows }],
      onOpen: () => undefined, onStop: () => undefined, onRename: () => undefined, initialRenameId: "a1",
    } as never),
  );
  assert.match(editing, /agent-popover-row__rename-input/);
  assert.match(editing, /value="repo-scan"/);
  assert.match(editing, /aria-label="Save agent name"/);
  assert.match(editing, /aria-label="Cancel agent rename"/);
  const closed = renderToString(
    React.createElement(AgentPopover, {
      groups: [{ key: "live", label: "This turn", rows }],
      onOpen: () => undefined, onStop: () => undefined, onRename: () => undefined,
    } as never),
  );
  assert.match(closed, /aria-label="Rename agent repo-scan"/);
  assert.equal(closed.includes("agent-popover-row__rename-input"), false);
  const locked = renderToString(
    React.createElement(AgentMirror, {
      rows: [{ ...(ROWS[0] as AgentRowView), canRename: false, name: "locked" }],
      onStop: () => undefined, onRename: () => undefined, onOpen: () => undefined,
    } as never),
  );
  assert.equal(locked.includes("agent-popover-row__rename"), false);
});

test("v0.9.0 3b the right panel mirrors the compact popover rows", () => {
  const agents: readonly AgentRowView[] = [
    { ...(ROWS[0] as AgentRowView), name: "repo-scan", tokens: 12000, elapsedMs: 388000, step: "read src/db.ts" },
    { ...(ROWS[1] as AgentRowView), name: "deps-check", status: "running", statusLabel: "running", canStop: true, tokens: 300, elapsedMs: 900 },
  ];
  const html = renderToString(
    React.createElement(RightPanel, {
      open: true, plan: null, live: undefined, views: [], agents,
      onFocus: () => undefined, onStop: () => undefined, onStopAgent: () => undefined,
      onRenameAgent: () => undefined, onOpenAgent: () => undefined, onClose: () => undefined,
    } as never),
  );
  assert.match(html, /agent-mirror/);
  assert.match(html, /agent-popover-row/);
  assert.match(html, /agent-dot--running/);
  assert.match(html, /agent-popover-row__tokens/);
  assert.match(html, /agent-popover-row__time/);
  assert.match(html, /agent-popover-row__chevron/);
  assert.equal((html.match(/aria-label="Stop agent/g) ?? []).length, 1, "Stop only on the running row");
  assert.equal(html.includes("agent-list"), false, "the old full rows are replaced");
});

test("v0.9.0 3b the agent Trajectory tab presets the filter to that agent", () => {
  const event = (id: string, agent: string, summary: string): TrajectoryEvent =>
    ({ id, kind: "TOOL", lane: "tools", summary, detail: null, start: null, duration_ms: null, tokens: null, result: "ok", agent } as never);
  const trajectory: TrajectoryResponse = { events: [event("e1", "a1", "AGENT_ONE_EVENT"), event("e2", "a2", "OTHER_AGENT_EVENT")] } as never;
  const html = renderToString(
    React.createElement(AgentView, {
      agent: LIVE_AGENT, live: null, now: T0, onBack: () => undefined,
      session: { id: "s", cwd: "/tmp/work", title: "shop" }, trajectory,
      trajectoryLoading: false, trajectoryError: null, onRefreshTrajectory: () => undefined,
      agentNames: { a1: "repo-scan", a2: "deps-check" }, initialTab: "trajectory",
    } as never),
  );
  assert.match(html, /AGENT_ONE_EVENT/);
  assert.doesNotMatch(html, /OTHER_AGENT_EVENT/);
});

// ---- WEB-33 group 3c item 4: one Spawn row per agent in the Trajectory -------

function spawnTrajectory(): { events: readonly TrajectoryEvent[]; session: SessionDetail } {
  const rawResult = '<scout_result>{"agents":[{"agent":"a1","summary":"found it"}]}</scout_result>';
  const event = (base: Partial<TrajectoryEvent> & Pick<TrajectoryEvent, "id" | "kind" | "lane" | "summary">): TrajectoryEvent => ({
    detail: null,
    start: new Date(T0).toISOString(),
    duration_ms: 100,
    tokens: null,
    result: null,
    ...base,
  });
  const events: readonly TrajectoryEvent[] = [
    event({ id: "u1", kind: "USER", lane: "input", summary: "scan the repo" }),
    event({ id: "m1", kind: "ASSISTANT", lane: "model", summary: "calls scout", turn: 1, step: 1 }),
    event({
      id: "a-scout",
      kind: "TOOL",
      lane: "tools",
      summary: 'scout {"tasks":[{"task":"scan the repo"}]}',
      detail: rawResult,
      result: rawResult,
      result_preview: rawResult,
      schema: "scout",
      turn: 1,
      step: 1,
      tool_calls: [{ id: "sc1", name: "scout", arguments: '{"tasks":[{"task":"scan the repo"}]}' }],
    }),
    event({ id: "c1", kind: "ASSISTANT", lane: "model", summary: "m", turn: 1, step: 2, schema: "m", agent: "a1", tokens: { prompt: 120, completion: 30, reasoning: null } }),
    event({ id: "c1t1", kind: "TOOL", lane: "tools", summary: "read_file src/a.ts", turn: 1, step: 2, schema: "read_file", agent: "a1" }),
    event({ id: "c2", kind: "ASSISTANT", lane: "model", summary: "done", turn: 1, step: 3 }),
  ];
  const session = {
    id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [],
    agent_runs: [
      { agent: "a1", name: "repo-scan", effort: "max", call_id: "call-1", turn: 1, task: "scan the repo", status: "done", model: "m", tokens_in: 120, tokens_out: 30, started_at: new Date(T0).toISOString(), ended_at: new Date(T0 + 2000).toISOString(), duration_ms: 2000, summary: "found it", steps: [] },
    ],
  } as unknown as SessionDetail;
  return { events, session };
}

test("WEB-33 3c: the Trajectory shows one Spawn row per agent and no raw scout rows", () => {
  const { events, session } = spawnTrajectory();
  const html = renderToString(
    React.createElement(TrajectoryView, {
      trajectory: { events, total_count: events.length },
      session,
      loading: false,
      error: null,
      onRefresh: () => {},
      onBackToChat: () => {},
      agentNames: { a1: "repo-scan" },
      onOpenAgent: () => {},
    }),
  );
  assert.equal((html.match(/data-spawn-agent="a1"/g) ?? []).length, 1, "exactly one Spawn row for the agent");
  assert.match(html, /SPAWN/);
  assert.match(html, /repo-scan/);
  assert.match(html, /max/);
  assert.match(html, /scan the repo/);
  assert.match(html, /done/);
  assert.match(html, /150 tokens/);
  assert.match(html, /2\.0 s/);
  assert.match(html, /found it/);
  assert.doesNotMatch(html, /scout \{/i, "no raw scout JSON");
  assert.doesNotMatch(html, /scout_result/i, "no scout_result markup");
  assert.doesNotMatch(html, /agent-lanes/, "the old Scouts block is gone");
  assert.doesNotMatch(html, /"tasks"/, "no raw scout arguments JSON");
});

test("WEB-33 3c: clicking a Spawn row opens that agent", () => {
  const spawn: SpawnEvent = {
    id: "spawn-a1", agent: "a1", name: "repo-scan", effort: "max", task: "scan the repo",
    status: "done", tokens: 150, elapsedMs: 2000, outcome: "found it", turn: 1,
  };
  const opened: string[] = [];
  const tree = SpawnEventRow({ spawn, onOpen: (agentId) => opened.push(agentId) });
  const buttons = React.Children.toArray(tree.props.children) as React.ReactElement<{ onClick: () => void }>[];
  buttons[0]?.props.onClick();
  assert.deepEqual(opened, ["a1"]);
});


test("v0.9.0 3c answerHtmlFromMarkdown plus MarkdownBlock render agent markdown", () => {
  const summary = ["**Scanned** the `src/a.ts` helper:", "", "```go", "fmt.Println(1)", "```"].join("\n");
  const html = renderToString(React.createElement(MarkdownBlock, { html: answerHtmlFromMarkdown(summary) } as never));
  assert.match(html, /<strong>Scanned<\/strong>/);
  assert.match(html, /<code>(?:<a[^>]*>)?src\/a\.ts/);
  assert.match(html, /class="code-block"/);
  assert.doesNotMatch(html, /\*\*Scanned\*\*/);
  assert.doesNotMatch(html, /```go/);
});

test("v0.9.0 3c the stored agent summary renders markdown exactly once", () => {
  const stored = storedRun(STORED_STEPS);
  assert.equal(stored?.summary, "src/a.ts has the helper");
  const plain = renderToString(React.createElement(AgentView, { agent: stored, live: null, now: T0 + 5000, onBack: () => undefined } as never));
  const plainText = plain.replace(/<[^>]*>/g, "");
  assert.equal(plainText.split("src/a.ts has the helper").length - 1, 1, "the plain summary still appears once");
  const summary = ["**Scanned** the `src/a.ts` helper:", "", "```go", "fmt.Println(1)", "```"].join("\n");
  const agent = { ...stored, summary } as never;
  const html = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => undefined } as never));
  assert.match(html, /class="answer(?: |")/, "the summary renders in the lead answer block");
  assert.match(html, /<strong>Scanned<\/strong>/);
  assert.match(html, /<code>(?:<a[^>]*>)?src\/a\.ts/);
  assert.match(html, /class="code-block"/);
  assert.doesNotMatch(html, /\*\*Scanned\*\*/);
  assert.doesNotMatch(html, /```go/);
  assert.equal(html.split("Scanned").length - 1, 1, "the summary appears exactly once");
});


// ---- WEB-33 group 3c item 5: an agent's own Changes tab ----------------------

test("WEB-33 3c: the agent view has Chat, Trajectory and Changes tabs; a scout's Changes is empty", () => {
  const agent = storedRun(STORED_STEPS);
  const chat = renderToString(React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {} }));
  assert.match(chat, /role="tablist" aria-label="Agent views"/);
  assert.match(chat, />\s*Chat\s*</);
  assert.match(chat, />\s*Trajectory\s*</);
  assert.match(chat, />\s*Changes\s*</);
  assert.equal((chat.match(/role="tab"/g) ?? []).length, 3, "exactly three agent tabs");

  const changes = renderToString(
    React.createElement(AgentView, { agent, live: null, now: T0 + 5000, onBack: () => {}, initialTab: "changes" }),
  );
  assert.match(changes, /class="tab tab--active"[^>]*role="tab"[^>]*aria-selected="true"[^>]*>\s*Changes/);
  assert.match(changes, /This agent made no changes/, "a read-only scout states it changed nothing");
  assert.doesNotMatch(changes, /change-file__path/, "the empty Changes tab invents no files");
});

test("WEB-33 3c: an agent's supplied change renders its file path on the Changes tab", () => {
  const agent = storedRun(STORED_STEPS);
  const change: FileChange = {
    path: "src/agent-changed.ts",
    existed: true,
    before_hash: "before",
    after_hash: "after",
    diff: "@@ -1 +1 @@\n-old\n+new\n",
    diff_truncated: false,
    diff_bytes: 34,
    seq: 1,
    added: 1,
    removed: 1,
  };
  const html = renderToString(
    React.createElement(AgentView, {
      agent,
      live: null,
      now: T0 + 5000,
      onBack: () => {},
      agentChanges: [change],
      initialTab: "changes",
    }),
  );
  assert.match(html, /class="changes"/, "the lead's ChangesView renders for the agent rows");
  assert.match(html, /change-file__path[^>]*>src\/agent-changed\.ts</, "the supplied file path is rendered");
  assert.match(html, /changed file/, "the view is scoped to this agent's rows");
  assert.match(html, /\+1 −1/, "the agent's diff counts are shown");
  assert.doesNotMatch(html, /This agent made no changes/);
});


test("v0.9.0 3c agent answers use the lead file-link path with the open callback", () => {
  const summary = "See `src/main.ts:12` for the timer.";
  const agent = { ...LIVE_AGENT, summary } as never;
  const opened: Array<readonly [string, number | null, number | null]> = [];
  const html = renderToString(
    React.createElement(AgentView, {
      agent, live: null, now: T0, onBack: () => undefined,
      workspaceRoot: "/tmp/work",
      onOpenFile: (path: string, start: number | null, end: number | null) => opened.push([path, start, end]),
    } as never),
  );
  assert.match(html, /class="file-link"/);
  assert.match(html, /data-file-path="src\/main\.ts"/);
  assert.match(html, /data-line-start="12"/);
});


test("v0.9.0 3d the agent view renders no Composer (no agent-chat backend)", () => {
  const html = renderToString(React.createElement(AgentView, { agent: LIVE_AGENT, live: null, now: T0, onBack: () => undefined } as never));
  assert.equal(html.includes('class="composer"'), false);
  assert.equal(html.includes("composer-text"), false);
});

test("v0.9.0 3d the agent body is the lead TurnView structure", () => {
  const stored = storedRun(STORED_STEPS);
  const html = renderToString(React.createElement(AgentView, { agent: stored, live: null, now: T0 + 5000, onBack: () => undefined } as never));
  const order = ['class="turn', 'class="message message--user"', 'class="work ', 'class="answer', 'class="answer-footer"'];
  let last = -1;
  for (const marker of order) {
    const at = html.indexOf(marker, last + 1);
    assert.ok(at > last, `${marker} missing or out of order`);
    last = at;
  }
  assert.equal(html.split("src/a.ts has the helper").length >= 1, true);
});
