// SSR of the agents: their step, their own chat and their Spawn rows.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AgentStep } from "../src/components/AgentsSection";
import { answerHtmlFromMarkdown } from "../src/components/ChatView";
import { MarkdownBlock } from "../src/components/CodeBlock";
import { readAgentRuns } from "../src/agents";
import { beginTurn, reduceLive } from "../src/live";
import type { SessionDetail, TrajectoryEvent } from "../src/types";
import { SpawnEventRow, TrajectoryView } from "../src/components/TrajectoryView";
import { TodoPanel } from "../src/components/TodoPanel";
import { todoView } from "../src/todo";
import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { selectScopeData } from "../src/scope";
import type { ScopeInputs } from "../src/scope";
import type { SpawnEvent } from "../src/trajectory_agents";

const T0 = Date.parse("2026-12-09T10:00:00Z");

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
  assert.match(html, /class="work"/, "the agent Work card is the lead Work card");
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
  // shell; the shell (chat column, composer, status/footer) is identical. Only
  // a message to an agent takes no pictures.
  const pictures = ["input.composer__file", "button.composer__picture"];
  const shell = (html: string): string[] => classStructure(stripTurnSections(html)).filter((entry) => entry !== "div.turn-cards" && !pictures.includes(entry));
  assert.deepEqual(shell(agent), shell(lead));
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

test("WEB-33 3f the step of an agent never shows raw markdown", () => {
  const agent = readAgentRuns([{ agent: "a1", name: "repo-scan", turn: 1, task: MARKDOWN_TASK, status: "done", summary: "", steps: [] }])[0];
  assert.ok(agent !== undefined);
  const done = renderToString(React.createElement(AgentStep, { agent, turnRunning: false }));
  const running = renderToString(React.createElement(AgentStep, { agent: { ...agent, status: "running", step: MARKDOWN_STEP }, turnRunning: true }));
  assert.match(running, /Reading src\/a\.ts/);
  for (const html of [done, running]) {
    assert.equal(hasRawMarkers(html), false, "raw markdown leaked into the step");
  }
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

// ---- the scouts of one call --------------------------------------------------

const WHY = "Auto: this project has about 380,000 tokens of code";

test("the view of a call has every sub-agent with its name, steps and report, and asks nothing", () => {
  const frames: readonly (readonly [string, Record<string, unknown>])[] = [
    ["agent_started", { agent: "a1", name: "repo-scan", call_id: "c1", task: "scan the repo", why: WHY }],
    ["agent_started", { agent: "a2", name: "deps", call_id: "c1", task: "check the packages", why: WHY }],
    ["agent_started", { agent: "a3", name: "other-call", call_id: "c2", task: "something else" }],
    ["agent_started", { agent: "a4", name: "always", call_id: "c3", task: "one more thing", why: "On" }],
    ["agent_ended", { agent: "a1", status: "done", summary: "found it" }],
    ["confirm_required", { question: { question_id: "q1", kind: "run_confirm", title: "Run it?", detail: "ls", choices: [{ label: "Yes", decision: "approve" }] } }],
  ];
  const live = frames.reduce((state, [type, data]) => reduceLive(state, { type, data }, { now: T0 }), beginTurn("s1", T0));
  assert.ok(live.question !== null);
  const inputs: ScopeInputs = { ...scopeAgentInputs(), agents: live.agents, agentLive: live.agentLive, live };
  const show = (id: string, all: boolean): { readonly html: string; readonly data: ReturnType<typeof selectScopeData> } => {
    const data = selectScopeData({ kind: "agent", id, all }, inputs);
    const html = renderToString(React.createElement(ChatView, scopeChatProps({
      turnViews: data.chat.turnViews ?? undefined, composerDisabled: data.chat.composerDisabled, live: data.chat.live,
      onOpenAgent: () => undefined, onStopAgent: () => undefined, onRenameAgent: () => undefined,
    })));
    return { html, data };
  };
  const both = show("a1", true);
  assert.equal(both.data.title, "2 sub-agents");
  assert.equal(both.data.agent?.id, "a2", "one of them still runs");
  assert.match(both.html, /aria-label="Turn 1"[\s\S]*repo-scan[\s\S]*scan the repo[\s\S]*found it[\s\S]*aria-label="Turn 2"[\s\S]*deps[\s\S]*check the packages/);
  assert.equal(both.html.split(WHY).length - 1, 1, "why they were there, once");
  assert.equal(both.html.includes("Regenerate"), false, "a report cannot be made again");
  assert.ok(show("a2", false).html.includes(WHY));
  assert.equal(show("a3", false).html.includes("Auto: "), false, "an older server says nothing");
  assert.match(show("a4", false).html, /Why sub-agents: (<!-- -->)?Offer always</, "the name of the setting, not the server's word");
  for (const label of ["Open repo-scan", "Open deps", "Stop deps", "Rename deps"]) {
    assert.ok(both.html.includes(`aria-label="${label}"`), label);
  }
  assert.doesNotMatch(both.html, /aria-label="Stop repo-scan"|other-call/);
  assert.match(both.html, /<textarea[^>]*placeholder="Open one sub-agent to write to it"[^>]*disabled=""/);
  assert.doesNotMatch(both.html, /Run it\?/, "the open question is answered in the chat of the lead");

  const single = show("a2", false);
  assert.equal(single.data.title, "deps");
  assert.equal(single.data.composer.disabled, false);
  assert.doesNotMatch(single.html, /repo-scan|aria-label="Open deps"/);
  assert.equal(show("a3", true).data.title, "other-call", "one scout alone takes messages at once");
  assert.doesNotMatch(show("a1", false).html, /Run it\?/);
});

// ---- WEB-33 group 4: the agent task board ----------------------------------

const GROUP4_BOARD = [
  { id: 1, key: "t1", turn: 1, title: "Inspect the repo", owner: "a1", effort: "max", targets: [], depends_on: [], acceptance: "", status: "done", agent_run_id: 7, tokens: 120 },
  { id: 2, key: "t2", turn: 1, title: "Fix the retry", owner: "a2", effort: "low", targets: [], depends_on: ["t1"], acceptance: "", status: "running", tokens: 30 },
  { id: 3, key: "t3", turn: 1, title: "Write docs", owner: "a1", effort: "max", targets: [], depends_on: ["t1", "t2"], acceptance: "", status: "pending", tokens: 0 },
  { id: 4, key: "t4", turn: 1, title: "Blocked docs", owner: "a2", effort: "low", targets: [], depends_on: ["t3"], acceptance: "", status: "blocked", tokens: 0 },
];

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
  assert.equal(todoView(["Write the fix"], [], false), null);
  const withTask = todoView(
    ["Write the fix"],
    [{ step: 1, status: "in_progress", agent: "a1", task: "t2" }],
    false,
  );
  assert.ok(withTask !== null);
  const html = renderToString(React.createElement(TodoPanel, { view: withTask, defaultOpen: true }));
  assert.match(html, /a1 · t2/);
  const old = todoView(["Write the fix"], [{ step: 1, status: "in_progress" }], false);
  assert.ok(old !== null);
  const oldHtml = renderToString(React.createElement(TodoPanel, { view: old, defaultOpen: true }));
  assert.doesNotMatch(oldHtml, /a1 · t2/);
});
