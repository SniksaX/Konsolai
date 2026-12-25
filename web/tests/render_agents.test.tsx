// v0.8 SSR: the Details scout rows and the Trajectory scout lanes.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AgentLanes, AgentMirror, AgentPopover, AgentRows } from "../src/components/AgentsSection";
import { previewText } from "../src/markdown";
import { RightPanel } from "../src/components/RightPanel";
import { answerHtmlFromMarkdown } from "../src/components/ChatView";
import { MarkdownBlock } from "../src/components/CodeBlock";
import { agentChatRow, readAgentRuns } from "../src/agents";
import { beginTurn, reduceLive } from "../src/live";
import type { AgentLane, AgentRowView } from "../src/agents";
import type { FileChange, SessionDetail, TrajectoryEvent, TrajectoryResponse } from "../src/types";
import { SpawnEventRow, TrajectoryView } from "../src/components/TrajectoryView";
import { AgentTaskBoardRow } from "../src/components/AgentsSection";
import { agentTaskRows, readAgentTasks } from "../src/tasks";
import { TodoPanel } from "../src/components/TodoPanel";
import { todoView } from "../src/todo";
import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { TopBar } from "../src/components/TopBar";
import { selectScopeData } from "../src/scope";
import type { ScopeInputs } from "../src/scope";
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
    taskId: "", dependsOn: [],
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



// ---- WEB-33 group 3c item 5: an agent's own Changes tab ----------------------








// ---- WEB-33 group 3e: one chat page, lead or agent scope --------------------

const SCOPE_BOOTSTRAP = {
  version: "v1", app: "0.9.0", cwd: "/tmp/demo", history: "not-saved",
  models: [{ name: "main", model: "m", remote: false, status: "online" }],
  approval: "ask", capabilities: { web: true, trajectory: true, commands: true, files: true },
} as never;

function scopeChatProps(overrides: Partial<ChatViewProps> = {}): ChatViewProps {
  return {
    bootstrap: SCOPE_BOOTSTRAP,
    session: { id: "s1", title: "Fix the retry", status: "finished", created_at: new Date(T0).toISOString(), updated_at: new Date(T0).toISOString(), messages: [], actions: [], file_changes: [] } as never,
    loading: false,
    messages: [],
    activity: [],
    plan: null,
    question: null,
    streamText: "",
    busyLabel: null,
    stats: null,
    notices: [],
    turnActive: false,
    history: "not-saved",
    onSend: () => undefined,
    onStop: () => undefined,
    onAnswer: () => undefined,
    onRegenerate: () => undefined,
    onOpenTrajectory: () => undefined,
    ...overrides,
  } as ChatViewProps;
}

function scopeAgentInputs(): ScopeInputs {
  const lead = reduceLive(beginTurn("s1", T0), { type: "turn_started", data: { session: "s1" } }, { now: T0 });
  const live = reduceLive(lead, { type: "agent_started", data: { agent: "a1", name: "repo-scan", task: "scan the repo", started_at: new Date(T0).toISOString() } }, { now: T0 });
  const agents = live.agents;
  return {
    agents,
    agentLive: live.agentLive,
    live,
    session: scopeChatProps().session,
    now: T0 + 5000,
    turnActive: true,
    approvalMode: "ask",
    agentTurnId: "turn-9",
    sendLead: () => undefined,
    sendAgentMessage: () => Promise.resolve({}),
    trajectory: null,
    agentNames: { a1: "repo-scan" },
  };
}

function stripTurnSections(html: string): string {
  let out = html;
  for (;;) {
    const start = out.indexOf('<section class="turn');
    if (start < 0) {
      return out;
    }
    let depth = 0;
    const re = /<section\b|<\/section>/g;
    re.lastIndex = start;
    let match: RegExpExecArray | null = null;
    let end = out.length;
    while ((match = re.exec(out)) !== null) {
      depth += match[0].startsWith("</") ? -1 : 1;
      if (depth === 0) {
        end = match.index + match[0].length;
        break;
      }
    }
    out = out.slice(0, start) + out.slice(end);
  }
}

function classStructure(html: string): string[] {
  const out: string[] = [];
  for (const match of html.matchAll(/<([a-z][a-z0-9]*)\b([^>]*)>/g)) {
    const cls = /class="([^"]*)"/.exec(match[2] ?? "");
    if (cls !== null) {
      out.push(`${match[1]}.${(cls[1] ?? "").split(/\s+/).filter(Boolean).join(".")}`);
    }
  }
  return out;
}

test("WEB-33 3e the agent chat is the lead TurnView structure on the one page shell", () => {
  const data = selectScopeData({ kind: "agent", id: "a1" }, scopeAgentInputs());
  const html = renderToString(
    React.createElement(ChatView, scopeChatProps({
      turnViews: data.chat.turnViews ?? undefined,
      composerDisabled: data.chat.composerDisabled,
      live: data.chat.live,
    })),
  );
  assert.match(html, /<section class="turn turn--live" aria-label="Turn 1">/, "the agent Chat renders the lead turn wrapper");
  assert.match(html, /class="work /, "the agent Work card is the lead Work card");
  assert.match(html, /class="message message--user"/, "the brief is the user bubble");
  assert.doesNotMatch(html, /agent-view/, "no separate agent page remains");
  assert.doesNotMatch(html, /Back to lead/, "no agent header back control");
  assert.match(html, /class="composer"/, "the one composer renders");
});

test("WEB-33 3e lead and agent scopes render the same page shell (turns aside)", () => {
  const data = selectScopeData({ kind: "agent", id: "a1" }, scopeAgentInputs());
  const lead = renderToString(React.createElement(ChatView, scopeChatProps({
    messages: [
      { seq: 0, role: "user", content: "Go", html: null, live: false },
      { seq: 1, role: "assistant", content: "Done", html: "<p>Done</p>", live: false },
    ],
    session: {
      id: "s1", title: "Fix the retry", status: "finished",
      created_at: new Date(T0).toISOString(), updated_at: new Date(T0).toISOString(),
      messages: [
        { seq: 1, role: "user", content: "Go", html: null, tool_calls: null, tool_call_id: null, cwd: null },
        { seq: 2, role: "assistant", content: "Done", html: "<p>Done</p>", tool_calls: null, tool_call_id: null, cwd: null },
      ],
      actions: [], file_changes: [],
    } as never,
  })));
  const agent = renderToString(React.createElement(ChatView, scopeChatProps({
    turnViews: data.chat.turnViews ?? undefined,
    composerDisabled: data.chat.composerDisabled,
    live: data.chat.live,
  })));
  // A pending-card slot belongs to the lead's conversation area, not the page
  // shell; the shell (chat column, composer, status/footer) is identical.
  const shell = (html: string): string[] => classStructure(stripTurnSections(html)).filter((entry) => entry !== "div.turn-cards");
  assert.deepEqual(shell(agent), shell(lead));
  // The top bar tabs are the same three in the same order in both scopes.
  const tabBar = (viewedAgentId: string | null): string =>
    renderToString(React.createElement(TopBar, {
      bootstrap: SCOPE_BOOTSTRAP,
      session: scopeChatProps().session,
      tab: "chat",
      turnActive: false,
      viewedAgentId,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    } as never));
  assert.deepEqual(classStructure(tabBar(null)), classStructure(tabBar("a1")));
  const tabs = tabBar("a1");
  assert.ok(tabs.indexOf(">Chat<") >= 0 && tabs.indexOf(">Chat<") < tabs.indexOf(">Changes<") && tabs.indexOf(">Changes<") < tabs.indexOf(">Trajectory<"));
});

test("WEB-33 3e a stored agent scope renders a disabled composer and no agent page", () => {
  const stored = readAgentRuns([{ agent: "a1", name: "repo-scan", turn: 2, task: "scan", status: "done", summary: "found it", steps: [] }])[0];
  assert.ok(stored !== undefined);
  const data = selectScopeData({ kind: "agent", id: "a1" }, { ...scopeAgentInputs(), agents: [stored], agentLive: {} });
  const html = renderToString(React.createElement(ChatView, scopeChatProps({
    turnViews: data.chat.turnViews ?? undefined,
    composerDisabled: data.chat.composerDisabled,
  })));
  assert.equal(data.composer.disabled, true);
  assert.match(html, /<textarea[^>]*disabled=""/, "the composer is disabled, not hidden");
  assert.doesNotMatch(html, /agent-view/);
  assert.doesNotMatch(html, /Back to lead/);
});

// ---- WEB-33 group 3f: markdown never leaks into one-line agent surfaces ------

const MARKDOWN_TASK = "scan **the repo** with `rg`\n\n- one\n- two";
const MARKDOWN_STEP = "**Reading** `src/a.ts`";
const MARKDOWN_OUTCOME = "**Found** the `helper`\n\n## Notes\n\n- one";

function hasRawMarkers(html: string): boolean {
  return html.includes("**") || html.includes("##") || /`[^`]+`/.test(html);
}

test("WEB-33 3f the Details/Docs popover rows never show raw markdown", () => {
  const row: AgentRowView = {
    id: "a1", name: "repo-scan", title: MARKDOWN_TASK, status: "done", statusLabel: "done",
    elapsedMs: 2000, tokens: 150, steps: 2, canStop: false, stopping: false, canRename: false,
    effort: "max", step: MARKDOWN_STEP,
  };
  const details = renderToString(React.createElement(AgentRows, { rows: [row], onStop: () => {} }));
  const mirror = renderToString(React.createElement(AgentMirror, { rows: [row], onStop: () => {} }));
  const popover = renderToString(
    React.createElement(AgentPopover, { groups: [{ key: "stored", label: "This session", rows: [row] }], onOpen: () => {}, onClose: () => {} }),
  );
  for (const html of [details, mirror, popover]) {
    assert.doesNotMatch(html, /\*\*|##|`code`/, "raw markdown leaked into a one-line agent row");
  }
  assert.match(details, /scan the repo with rg/);
  assert.match(popover, /Reading src\/a\.ts/);
});

test("WEB-33 3f the Spawn trajectory row strips markdown from its task and outcome", () => {
  const event = (base: Partial<TrajectoryEvent> & Pick<TrajectoryEvent, "id" | "kind" | "lane" | "summary">): TrajectoryEvent => ({
    detail: null, start: new Date(T0).toISOString(), duration_ms: 100, tokens: null, result: null, ...base,
  });
  const events: readonly TrajectoryEvent[] = [event({ id: "u1", kind: "USER", lane: "input", summary: "go" })];
  const session = {
    id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [],
    agent_runs: [
      { agent: "a1", name: "repo-scan", effort: "max", call_id: "call-1", turn: 1, task: MARKDOWN_TASK, status: "done", model: "m", tokens_in: 10, tokens_out: 5, started_at: new Date(T0).toISOString(), duration_ms: 2000, summary: MARKDOWN_OUTCOME, steps: [] },
    ],
  } as unknown as SessionDetail;
  const html = renderToString(
    React.createElement(TrajectoryView, {
      trajectory: { events, total_count: events.length },
      session,
      loading: false,
      error: null,
      onRefresh: () => {},
      onBackToChat: () => {},
      agentNames: { a1: "repo-scan" },
    }),
  );
  assert.match(html, /data-spawn-agent="a1"/);
  assert.doesNotMatch(html, /\*\*|##|`helper`/, "raw markdown leaked into the Spawn row");
  assert.match(html, /Found the helper/);
  assert.match(html, /Notes/);
});

test("WEB-33 3f the agent Chat answer renders markdown and the brief is preview-clean", () => {
  const transcript = [
    { role: "user", content: MARKDOWN_TASK },
    { role: "assistant", content: "**Found** the `helper`.\n\n## The fix\n\n- one step\n- `code` step" },
  ];
  const agents = readAgentRuns([{
    agent: "a1", name: "repo-scan", effort: "max", call_id: "call-1", turn: 2, task: MARKDOWN_TASK,
    status: "done", model: "m", tokens_in: 10, tokens_out: 5,
    started_at: new Date(T0).toISOString(), duration_ms: 2000,
    summary: "**Found** the `helper`.\n\n## The fix\n\n- one step\n- `code` step",
    transcript,
  }]);
  const data = selectScopeData({ kind: "agent", id: "a1" }, {
    agents,
    agentLive: {},
    live: reduceLive(beginTurn("s1", T0), { type: "turn_started", data: { session: "s1" } }, { now: T0 }),
    session: scopeChatProps().session,
    now: T0 + 5000,
    turnActive: false,
    approvalMode: "ask",
    agentTurnId: null,
    sendLead: () => undefined,
    resumeAgentMessage: () => Promise.resolve({}),
    trajectory: null,
    agentNames: { a1: "repo-scan" },
  });
  const html = renderToString(React.createElement(ChatView, scopeChatProps({
    turnViews: data.chat.turnViews ?? undefined,
    composerDisabled: data.chat.composerDisabled,
  })));
  assert.match(html, /<strong>Found<\/strong>/);
  assert.match(html, /<code>helper<\/code>/);
  assert.match(html, /<h3>The fix<\/h3>/);
  assert.match(html, /<ul><li>one step<\/li>/);
  assert.doesNotMatch(html, /\*\*Found\*\*|## The fix/, "full answer shows no raw markers");
  assert.doesNotMatch(html, /scan \*\*the repo\*\*/, "the agent brief is preview-clean");
});

test("WEB-33 3f the lead agent line and chip labels stay markdown-free", () => {
  const stored = readAgentRuns([{ agent: "a1", name: "repo-**scan**", turn: 1, task: "t", status: "done", summary: "", steps: [] }])[0];
  assert.ok(stored !== undefined);
  const row = agentChatRow([{ ...stored, name: "repo-**scan**" }]);
  assert.ok(row !== null);
  assert.equal(row.title, "1 agent");
  for (const item of row.items) {
    assert.doesNotMatch(item.label, /\*\*|`/);
  }
  const line = renderToString(React.createElement(AgentLanes, { lanes: [] }));
  assert.equal(hasRawMarkers(line), false);
});

// ---- WEB-33 group 4: the agent task board ----------------------------------

const GROUP4_BOARD = [
  { id: 1, key: "t1", turn: 1, title: "Inspect the repo", owner: "a1", effort: "max", targets: [], depends_on: [], acceptance: "", status: "done", agent_run_id: 7, tokens: 120 },
  { id: 2, key: "t2", turn: 1, title: "Fix the retry", owner: "a2", effort: "low", targets: [], depends_on: ["t1"], acceptance: "", status: "running", tokens: 30 },
  { id: 3, key: "t3", turn: 1, title: "Write docs", owner: "a1", effort: "max", targets: [], depends_on: ["t1", "t2"], acceptance: "", status: "pending", tokens: 0 },
  { id: 4, key: "t4", turn: 1, title: "Blocked docs", owner: "a2", effort: "low", targets: [], depends_on: ["t3"], acceptance: "", status: "blocked", tokens: 0 },
];

function group4Rows(): readonly ReturnType<typeof agentTaskRows>[number][] {
  const agents = readAgentRuns([
    { agent: "a1", name: "repo-scan", turn: 1, task: "scan", status: "done", summary: "", steps: [] },
    { agent: "a2", name: "fixer", turn: 1, task: "fix", status: "running", summary: "", steps: [] },
  ]);
  return agentTaskRows(readAgentTasks(GROUP4_BOARD), agents);
}

function group4RunRow(): AgentRowView {
  return {
    id: "a1", name: "repo-scan", title: "scan the repo", status: "done", statusLabel: "done",
    elapsedMs: 2000, tokens: 150, steps: 1, canStop: false, stopping: false, canRename: false, effort: "max", step: "",
  };
}

test("WEB-33 4 the popover task board shows title, owner, status, dependency and tokens", () => {
  const rows = group4Rows();
  const html = renderToString(
    React.createElement(AgentPopover, {
      groups: [{ key: "stored", label: "This session", rows: [group4RunRow()] }],
      tasks: rows,
      onOpen: () => {},
      onClose: () => {},
    }),
  );
  assert.match(html, /aria-label="Task board"/);
  assert.equal((html.match(/data-task-id=/g) ?? []).length, 4, "one row per task");
  for (const status of ["done", "running", "pending", "blocked"]) {
    assert.match(html, new RegExp(`agent-task-dot--${status}`), `missing the ${status} dot`);
    assert.match(html, new RegExp(`data-task-status="${status}"`));
  }
  assert.match(html, /Inspect the repo/);
  assert.match(html, /repo-scan/, "the owner agent name");
  assert.match(html, /after t1, t2/);
  assert.match(html, /150|120/, "tokens show");
  assert.match(html, /All tasks/);
  assert.match(html, /Pending/);
  assert.match(html, /Running/);
});

test("WEB-33 4 the task board filters and opens the owner agent", () => {
  const rows = group4Rows();
  const running = renderToString(
    React.createElement(AgentPopover, {
      groups: [{ key: "stored", label: "This session", rows: [group4RunRow()] }],
      tasks: rows,
      initialTaskFilter: "running",
      onOpen: () => {},
      onClose: () => {},
    }),
  );
  assert.equal((running.match(/data-task-id=/g) ?? []).length, 1);
  assert.match(running, /data-task-id="t2"/);
  assert.doesNotMatch(running, /data-task-id="t1"/);
  const opened: string[] = [];
  const tree = AgentTaskBoardRow({ row: rows[0] as never, onOpen: (id) => opened.push(id) });
  const element = tree as unknown as { props: { onClick: () => void } };
  element.props.onClick();
  assert.deepEqual(opened, ["a1"]);
  // An old session without tasks keeps the agents-only popover unchanged.
  const old = renderToString(
    React.createElement(AgentPopover, {
      groups: [{ key: "stored", label: "This session", rows: [group4RunRow()] }],
      onOpen: () => {},
      onClose: () => {},
    }),
  );
  assert.doesNotMatch(old, /agent-task-board/);
  assert.match(old, /repo-scan/);
});

test("WEB-33 4 the Spawn row shows its task id and dependencies", () => {
  const event = (base: Partial<TrajectoryEvent> & Pick<TrajectoryEvent, "id" | "kind" | "lane" | "summary">): TrajectoryEvent => ({
    detail: null, start: new Date(T0).toISOString(), duration_ms: 100, tokens: null, result: null, ...base,
  });
  const events: readonly TrajectoryEvent[] = [event({ id: "u1", kind: "USER", lane: "input", summary: "go" })];
  const session = {
    id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [],
    agent_runs: [{ agent: "a1", name: "repo-scan", effort: "max", call_id: "c1", turn: 1, task: "scan", status: "done", model: "m", tokens_in: 120, tokens_out: 30, started_at: new Date(T0).toISOString(), duration_ms: 2000, summary: "found it", steps: [] }],
    agent_tasks: GROUP4_BOARD,
  } as unknown as SessionDetail;
  const html = renderToString(
    React.createElement(TrajectoryView, {
      trajectory: { events, total_count: events.length },
      session,
      loading: false,
      error: null,
      onRefresh: () => {},
      onBackToChat: () => {},
      agentNames: { a1: "repo-scan" },
    }),
  );
  assert.match(html, /data-spawn-agent="a1"/);
  assert.match(html, /task t1/);
  assert.match(html, /repo-scan/);
});

test("WEB-33 4 a plan step names the agent and task id that worked it", () => {
  const view = todoView([{ ...({} as never) } as never] as never, [], false, T0);
  assert.equal(view, null);
  const session = { id: "s1", title: "t", status: "done", messages: [], actions: [], file_changes: [] } as unknown as SessionDetail;
  const withTask = todoView(
    ["Write the fix"],
    [{ step: 1, status: "in_progress", agent: "a1", task: "t2" }],
    false,
    T0,
  );
  assert.ok(withTask !== null);
  const html = renderToString(React.createElement(TodoPanel, { view: withTask, now: T0 }));
  assert.match(html, /a1 · t2/);
  const old = todoView(["Write the fix"], [{ step: 1, status: "in_progress" }], false, T0);
  assert.ok(old !== null);
  const oldHtml = renderToString(React.createElement(TodoPanel, { view: old, now: T0 }));
  assert.doesNotMatch(oldHtml, /a1 · t2/);
  void session;
});
