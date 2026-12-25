// SSR render tests: every view, every question kind, every frame type and a
// pile of malformed data, rendered with react-dom/server. Run through the
// Vite-built bundle (Node cannot load TSX): see tests/run-render-tests.mjs.

import test from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { AnswerFooter, answerHtmlFromMarkdown, ChatView, Composer, WorkCard } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { ChangesView } from "../src/components/ChangesView";
import { RunningIndicator, RunningList } from "../src/components/RunningIndicator";
import { RightPanel } from "../src/components/RightPanel";
import { MarkdownBlock } from "../src/components/CodeBlock";
import { CollapsibleText } from "../src/components/CollapsibleText";
import { CommandResultView, ResultItemCard } from "../src/components/CommandResultView";
import { Dialog } from "../src/components/Dialog";
import { ClearHistoryDialog, DeleteSessionDialog } from "../src/components/HistoryDialogs";
import { RegenerateDialog } from "../src/components/RegenerateDialog";
import { WorkspacePicker } from "../src/components/WorkspacePicker";
import { SettingsPage } from "../src/components/SettingsPage";
import { assertWebClientContract } from "../src/api";
import { mergeOptimisticSession } from "../src/history";
import { buildTurnSummary } from "../src/turnSummary";
import { buildConversation } from "../src/conversation";
import { displayMessagesFor } from "../src/App";
import { readThemes } from "../src/theme";
import { ErrorBoundary, ErrorCard } from "../src/components/ErrorBoundary";
import { Sidebar } from "../src/components/Sidebar";
import { TopBar } from "../src/components/TopBar";
import { agentPopoverKeyAction, nextAgentPopoverIndex } from "../src/components/AgentsSection";
import { TrajectoryView } from "../src/components/TrajectoryView";
import { ApiClient, ApiError, isApprovalWriteUnsupported, isExpiredQuestionError, isUnsupportedEndpoint } from "../src/api";
import { readCommandResult } from "../src/commands";
import { readAbout, readConfigModels, readConfigResponse, readProfiles, readSecrets } from "../src/config";
import type { CommandInfo, CommandRun, ResultItem } from "../src/commands";
import { KNOWN_FRAME_TYPES, createLiveState, planPreviewAddsDetail, reduceLive } from "../src/live";
import type {
  Bootstrap,
  ClearMetadata,
  Question,
  QuestionKind,
  SessionDetail,
  TrajectoryEvent,
} from "../src/types";
import type { RunningTurnView } from "../src/turns";

const NOW = 1_700_000_000_000;
const NOW_ISO = new Date(NOW).toISOString();

const BOOTSTRAP = {
  version: "v1",
  app: "0.7.0",
  cwd: "/tmp/demo",
  history: "not-saved",
  models: [
    { name: "main", model: "qwen3-coder-30b", remote: false, status: "online" },
    { name: "fast", model: "qwen3-4b", remote: false, status: "online" },
  ],
  approval: "ask",
  capabilities: { web: true, trajectory: true, commands: true, files: true },
} as unknown as Bootstrap;

const SESSION = {
  id: "session-1",
  title: "Fix the retry",
  status: "finished",
  created_at: NOW_ISO,
  updated_at: NOW_ISO,
  messages: [
    {
      seq: 1,
      role: "user",
      content: "Why does the retry fire twice?",
      html: null,
      tool_calls: null,
      tool_call_id: null,
      cwd: "/tmp/demo",
    },
    {
      seq: 2,
      role: "assistant",
      content: "The timer is armed before the outcome is recorded.",
      html: "<p>The timer is armed before the outcome is recorded.</p>",
      tool_calls: null,
      tool_call_id: null,
      cwd: null,
    },
    { seq: 3, role: "tool", content: "worker.go:88", html: null, tool_calls: null, tool_call_id: "c1", cwd: null },
  ],
  actions: [],
  file_changes: [],
} as unknown as SessionDetail;

const QUESTION = {
  question_id: "q1",
  kind: "plan_approval",
  title: "Apply the plan?",
  detail: "1  write internal/upload/worker.go",
  choices: [
    { label: "Approve", decision: "approve" },
    { label: "Reject", decision: "reject" },
  ],
} as unknown as Question;

function chatProps(overrides: Partial<ChatViewProps> = {}): ChatViewProps {
  return {
    bootstrap: BOOTSTRAP,
    session: SESSION,
    loading: false,
    messages: SESSION.messages.map((message, index) => ({
      seq: index,
      role: message.role,
      content: message.content,
      html: message.html,
      live: false,
    })),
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

function renderChat(overrides: Partial<ChatViewProps> = {}): string {
  return renderToString(React.createElement(ChatView, chatProps(overrides)));
}

/** answerLabels lists the texts of the answer buttons of a card, in order. */
function answerLabels(html: string): string[] {
  const row = /<div class="question-actions">([\s\S]*?)<\/div>/.exec(html)?.[1] ?? "";
  return [...row.matchAll(/<button[^>]*>([\s\S]*?)<\/button>/g)].map((match) => (match[1] ?? "").replace(/<!--.*?-->/g, ""));
}

// 0.7.1: a decided plan or an answered question belongs to the running turn;
// once the turn ends its stored Work card shows the decision, and nothing of
// it renders again below the footer. These render inside a running turn.
function renderRunningChat(overrides: Partial<ChatViewProps> = {}): string {
  return renderChat({ turnActive: true, live: createLiveState(0), ...overrides });
}

function captureConsole(run: () => void): { errors: string[]; warnings: string[] } {
  const errors: string[] = [];
  const warnings: string[] = [];
  const originalError = console.error;
  const originalWarn = console.warn;
  console.error = (message: unknown) => {
    errors.push(String(message));
  };
  console.warn = (message: unknown) => {
    warnings.push(String(message));
  };
  try {
    run();
  } finally {
    console.error = originalError;
    console.warn = originalWarn;
  }
  return { errors, warnings };
}

// ---------------------------------------------------------------------------
// ChatView
// ---------------------------------------------------------------------------

test("ChatView renders a stored session with user, assistant and tool rows", () => {
  const html = renderChat();
  assert.match(html, /Why does the retry fire twice\?/);
  assert.match(html, /The timer is armed before the outcome is recorded/);
  // 0.7.1 A4: a tool reply is never a chat bubble; its output lives in its
  // action row (see render_v071 for the real-session rows).
  assert.equal(html.includes("worker.go:88"), false);
  assert.match(html, /history not saved/);
});

test("ChatView renders malformed session, messages and props without throwing", () => {
  let html = "";
  assert.doesNotThrow(() => {
    html = renderChat({
      session: { id: 1, title: 7, messages: "no", actions: null } as never,
      messages: [null, 42, {}, { role: "wat", content: 9 }, { role: "assistant", content: "", html: 3 }] as never,
      activity: [null, {}, { id: 1, tool: 2, summary: 3, status: "bogus" }] as never,
      plan: { summary: 42, steps: "no", files: [1, "a.go"] } as never,
      question: { question_id: "", kind: 7, choices: "no" } as never,
      streamText: 42 as never,
      notices: [null, { text: 42 }, { level: "shout", text: "real" }] as never,
      stats: { steps: "many" } as never,
      outcome: { status: "wat", exitCode: "one" } as never,
    });
  });
  assert.match(html, /Confirmation required/);
  assert.match(html, /real/);
  assert.match(html, /a\.go/);
  assert.match(html, /0 steps/);
});

// 0.7.1 A4: tool calls render as one Work row each (render_v071: one row per tool call).
test("ChatView renders every question kind and every offered choice", () => {
  const kinds: readonly QuestionKind[] = [
    "plan_approval",
    "outside_plan",
    "remote_confirm",
    "mcp_private",
    "set_confirm",
    "index_confirm",
    "run_confirm",
    "undo_confirm",
    "sensitive_write",
    "run_written_file",
    "host_command",
  ];
  for (const kind of kinds) {
    const html = renderChat({
      question: { ...QUESTION, kind, title: `Question ${kind}` } as never,
    });
    assert.match(html, new RegExp(`<h2>Question ${kind}</h2>`), kind);
    assert.ok(html.includes("write internal/upload/worker.go"), `${kind}: the detail`);
    // The main yes stands last. A command that needs more access has its own words.
    assert.deepEqual(answerLabels(html), kind === "host_command" ? ["Refuse", "Allow once"] : ["Reject", "Approve"], kind);
  }
});

test("ChatView renders the yes/no remote confirmation choices", () => {
  const html = renderChat({
    question: {
      question_id: "q-remote",
      kind: "remote_confirm",
      title: "Send this turn to the remote host?",
      detail: "0.0.0.0:8080",
      choices: [
        { label: "yes", decision: "yes" },
        { label: "no", decision: "no" },
      ],
    } as never,
  });
  assert.match(html, />yes</);
  assert.match(html, />no</);
  assert.match(html, /What leaves this machine/);
});

test("ChatView renders an empty choice list and an unknown kind generically", () => {
  const emptyChoices = renderChat({
    question: { ...QUESTION, title: "Nothing offered", choices: [] } as never,
  });
  assert.match(emptyChoices, /No choices were offered by the core/);

  const unknownKind = renderChat({
    question: { ...QUESTION, kind: "some_new_kind", title: "New confirmation" } as never,
  });
  assert.match(unknownKind, /Some New Kind/);
  assert.match(unknownKind, /New confirmation/);

  const noTitle = renderChat({ question: { ...QUESTION, title: "", detail: "", choices: [] } as never });
  assert.match(noTitle, /Confirmation required/);
});

test("ChatView renders the turn_ended reason next to the exit badge", () => {
  const html = renderChat({
    outcome: { status: "failed", exitCode: 1, reason: "model endpoint answered 500" } as never,
    turnActive: false,
  });
  assert.match(html, /exit .*1/);
  assert.match(html, /model endpoint answered 500/);
});

test("ChatView shows Stop instead of Send while a turn is active", () => {
  const html = renderChat({ turnActive: true, busyLabel: "working", stopping: true });
  assert.match(html, /Stopping/);
  assert.match(html, /Working for/);
  assert.match(html, /composer__send--stop/);
  assert.equal(html.includes('aria-label="Send"'), false);
  assert.match(renderChat(), /class="composer__send" aria-label="Send"/);
});

test("ChatView renders every frame type's live view without throwing", () => {
  const samples: Record<string, unknown> = {
    turn_started: { session: "session-1", intent: "act", model: "main" },
    busy: { id: "t1", label: "working", on: true },
    text_delta: { text: "Found " },
    answer_ended: { text: "Found it.", kind: "final" },
    tool_started: { id: "c1", tool: "read_file", summary: "read_file a.go", in_plan: true },
    tool_finished: { id: "c1", ok: true, summary: "read_file a.go", duration_ns: 4_000_000 },
    tool_rejected: { id: "c2", tool: "write_file", reason: "rejected", args: "a.go" },
    plan_shown: { plan: { summary: "Fix the retry", steps: ["read"], files: ["a.go"] } },
    confirm_required: { question: QUESTION },
    diff_stat: { files: ["a.go | 2 +-"] },
    file_changed: { path: "a.go", kind: "write", additions: 1, deletions: 1 },
    stats_ready: { stats: { steps: 2, rejects: 0, outside_plan: 0, max_step_ns: 10, serving: {}, pricing: {} } },
    notice: { level: "warn", text: "a readable notice" },
    turn_ended: { status: "failed", exit_code: 1, reason: "boom" },
    question: QUESTION,
    context_reset: { reason: "stream restarted" },
    stream_closed: { reason: "turn_ended" },
  };
  for (const type of KNOWN_FRAME_TYPES) {
    let state = createLiveState(NOW);
    state = reduceLive(state, { id: "1", type: "turn_started", data: samples["turn_started"] }, { now: NOW });
    state = reduceLive(state, { id: "2", type, data: samples[type] }, { now: NOW });
    let html = "";
    assert.doesNotThrow(() => {
      html = renderChat({
        messages: [],
        session: SESSION,
        activity: state.activity,
        plan: state.plan,
        question: state.question,
        streamText: state.streamText,
        busyLabel: state.busyLabel,
        stats: state.stats,
        notices: state.notices,
        outcome: state.outcome,
        answeredQuestion: state.answered.length > 0 ? state.answered[state.answered.length - 1] : null,
        turnActive: state.turn !== null,
      });
    }, type);
    assert.ok(html.length > 0, type);
    assert.doesNotThrow(
      () =>
        renderToString(
          React.createElement(TrajectoryView, {
            trajectory: { events: state.trajectory },
            session: SESSION,
            loading: false,
            error: null,
            live: state.turn !== null,
            now: NOW,
            onRefresh: () => undefined,
            onBackToChat: () => undefined,
          }),
        ),
      `trajectory ${type}`,
    );
  }
});

// ---------------------------------------------------------------------------
// TrajectoryView
// ---------------------------------------------------------------------------

const TRAJECTORY_EVENTS: readonly TrajectoryEvent[] = [
  {
    id: "e1",
    kind: "USER",
    lane: "input",
    summary: "Fix the retry",
    detail: "Why?",
    start: NOW_ISO,
    duration_ms: 0,
    tokens: 5,
    result: null,
  },
  {
    id: "e2",
    kind: "TOOL",
    lane: "tools",
    summary: "read_file a.go",
    detail: null,
    start: NOW_ISO,
    duration_ms: 120,
    tokens: null,
    result: "ok",
  },
] as unknown as readonly TrajectoryEvent[];

function renderTrajectory(overrides: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(TrajectoryView, {
      trajectory: { events: TRAJECTORY_EVENTS },
      session: SESSION,
      loading: false,
      error: null,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
      ...overrides,
    } as never),
  );
}

test("WEB-29 T2/T1 the sequence timeline disables zoom and the total_count is shown", () => {
  const untimed = [
    { id: "u1", kind: "USER", lane: "input", summary: "hello", start: null, duration_ms: null },
    { id: "m1", kind: "ASSISTANT", lane: "model", summary: "hi", start: null, duration_ms: null },
  ] as unknown as readonly TrajectoryEvent[];
  const sequence = renderTrajectory({ trajectory: { events: untimed } });
  assert.match(sequence, /no timing recorded · ordered by sequence/);
  assert.match(sequence, /disabled=""/, "the zoom buttons must be disabled without timing");
  const counted = renderTrajectory({ trajectory: { events: TRAJECTORY_EVENTS, total_count: 60 } });
  assert.match(counted, /2(<!-- -->)? of (<!-- -->)?60(<!-- -->)? events/);
  assert.match(counted, /2 loaded/);
});

test("TrajectoryView renders stored events and the live badge", () => {
  const html = renderTrajectory();
  assert.match(html, /Trajectory/);
  assert.match(html, /read_file a\.go/);
  const liveHtml = renderTrajectory({ live: true, now: NOW });
  assert.match(liveHtml, /tag--live/);
  assert.match(liveHtml, /updating from the event stream/);
});

test("TrajectoryView renders malformed trajectories without throwing", () => {
  const cases: unknown[] = [
    null,
    {},
    { events: "no" },
    { events: [null, 42, {}, "event", { id: 7, kind: "NEW", lane: "new", summary: "odd" }] },
  ];
  for (const trail of cases) {
    const html = renderTrajectory({ trajectory: trail, session: { title: 7 }, live: true, now: NOW });
    assert.ok(html.length > 0);
  }
});

test("TrajectoryView shows a running duration for a live event", () => {
  const html = renderTrajectory({
    trajectory: {
      events: [
        {
          id: "e3",
          kind: "TOOL",
          lane: "tools",
          summary: "running tool",
          detail: null,
          start: new Date(NOW - 5000).toISOString(),
          duration_ms: null,
          tokens: null,
          result: null,
        },
      ],
    },
    live: true,
    now: NOW,
  });
  assert.match(html, /running tool/);
  assert.match(html, /5\.0 s · running/);
});

// ---------------------------------------------------------------------------
// TopBar / Sidebar (C3 and C6)
// ---------------------------------------------------------------------------

test("R7 TopBar shows one title, one status and no model/connection duplicates", () => {
  const views: readonly RunningTurnView[] = [runningView(), runningView({ turnId: "turn-2", sessionId: "session-2" })];
  const html = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      waitingForAnswer: true,
      runningViews: views,
      connection: null,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onStop: () => undefined,
      onFocusTurn: () => undefined,
      onStopTurn: () => undefined,
      onTogglePanel: () => undefined,
    }),
  );
  assert.match(html, /Fix the retry/);
  assert.match(html, /waiting for you/);
  assert.equal(html.includes("running</span>") && html.includes('data-status="running"'), false);
  // The models live only in the composer (R7): no chip/pill in the top bar.
  assert.equal(html.includes("model-chip"), false);
  assert.equal(html.includes("qwen3-coder-30b"), false);
  assert.equal(html.includes("history saved"), false);
  assert.match(html, /2(<!-- -->)?\s*running/);
  // The dropdown is collapsed in SSR; the rows are covered by the RunningList test.
  assert.match(html, /running-indicator__toggle/);
  // Idle connection state is hidden; reconnecting/offline is shown.
  assert.equal(html.includes(">live<"), false);
  const reconnecting = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      connection: "reconnecting",
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    }),
  );
  assert.match(reconnecting, /reconnecting/);
});

test("R13 RunningIndicator and RunningList show phases, live output and stops", () => {
  const views: readonly RunningTurnView[] = [
    runningView({
      phase: "streaming",
      tokens: 42,
      tools: [
        {
          id: "call-1",
          tool: "run_shell",
          summary: "go test ./...",
          elapsedMs: 1500,
          waitingForAnswer: false,
          output: "ok   pkg\t0.2s",
          truncated: false,
        },
      ],
    }),
    runningView({ turnId: "turn-2", sessionId: "session-2", waitingForAnswer: true, phase: "thinking" }),
  ];
  const indicator = renderToString(
    React.createElement(RunningIndicator, { views, open: false, onToggle: () => undefined }),
  );
  assert.match(indicator, /2(<!-- -->)?\s*running/);
  assert.match(indicator, /aria-expanded="false"/);
  assert.match(indicator, /aria-controls="details-panel"/);
  const opened = renderToString(
    React.createElement(RunningIndicator, { views, open: true, onToggle: () => undefined }),
  );
  assert.match(opened, /aria-expanded="true"/);
  // WEB-24 F1: it is a panel toggle, never a second dropdown list.
  assert.equal(indicator.includes("running-indicator__menu"), false);
  assert.equal(indicator.includes('role="menu"'), false);

  const list = renderToString(React.createElement(RunningList, { views, onFocus: () => undefined, onStop: () => undefined }));
  assert.match(list, /run_shell/);
  assert.match(list, /ok   pkg/);
  assert.match(list, /waiting for your answer/);
  assert.match(list, /aria-label="Show the running turn in shop"/);
  assert.match(list, /aria-label="Stop the turn in shop"/);
});

test("TopBar renders Stop whenever a turn is active, with stopping state", () => {
  const stopped = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onStop: () => undefined,
    }),
  );
  assert.match(stopped, />Stop</);
  const stopping = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      stopping: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onStop: () => undefined,
    }),
  );
  assert.match(stopping, /Stopping…/);
});

test("TopBar renders malformed bootstrap and models without throwing", () => {
  let html = "";
  assert.doesNotThrow(() => {
    html = renderToString(
      React.createElement(TopBar, {
        bootstrap: { models: "no", cwd: 7 } as never,
        models: [null, { name: 7, model: 7, status: 7 }] as never,
        session: { title: 7, status: "active" } as never,
        tab: "chat",
        turnActive: true,
        streamState: "reconnecting",
        onTab: () => undefined,
        onToggleSidebar: () => undefined,
        onNewSession: () => undefined,
        onStop: () => undefined,
      }),
    );
  });
  assert.ok(html.length > 0);
});

test("R7/R8 Sidebar marks running sessions, stops them and drops duplicate footer facts", () => {
  const project = {
    id: "p1",
    name: "shop",
    sessions: [{ id: "s1", title: "Fix the retry", status: "active", age_ms: 0, updated_at: NOW_ISO }],
  };
  const html = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [project],
      selectedId: "s1",
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
      onRenameSession: () => undefined,
      onDeleteSession: () => undefined,
      onClearHistory: () => undefined,
      runningSessions: new Set(["s1"]),
      runningViews: [runningView({ sessionId: "s1" })],
      onFocusSession: () => undefined,
      onStopTurn: () => undefined,
    } as never),
  );
  assert.match(html, /running/);
  assert.match(html, /aria-label="Stop the turn in Fix the retry"/);
  assert.match(html, /Running/);
  assert.match(html, /Clear history…/);
  // R7: no model pills, no history/version/session-count duplicates.
  assert.equal(html.includes("model-pill"), false);
  assert.equal(html.includes("history saved"), false);
  assert.equal(html.includes("history not saved"), false);
  assert.equal(html.includes("v0.7.0"), false);
  assert.equal(html.includes(" sessions</span>"), false);
});

test("R4/R13 RightPanel shows the plan progress and the Running section", () => {
  const live = {
    ...sessionLive(),
    plan: { summary: "Fix the retry", files: ["internal/upload/worker.go", "docs/guide.md"], commands: ["go build ./..."] },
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
  };
  const views = [
    runningView({
      tools: [
        {
          id: "call-1",
          tool: "run_shell",
          summary: "go test ./...",
          elapsedMs: 1200,
          waitingForAnswer: false,
          output: "ok",
          truncated: false,
        },
      ],
    }),
  ];
  const open = renderToString(
    React.createElement(RightPanel, {
      open: true,
      plan: { summary: "Fix the retry", files: ["internal/upload/worker.go", "docs/guide.md"], commands: ["go build ./..."] },
      live,
      views,
      onFocus: () => undefined,
      onStop: () => undefined,
      onClose: () => undefined,
    } as never),
  );
  assert.match(open, /Details/);
  assert.match(open, /internal\/upload\/worker\.go/);
  assert.match(open, /plan-progress__item--done/);
  assert.match(open, /plan-progress__item--current/);
  assert.match(open, /Running/);
  assert.match(open, /run_shell/);
  assert.match(open, /aria-label="Close details"/);
  const empty = renderToString(
    React.createElement(RightPanel, {
      open: true,
      plan: null,
      live: undefined,
      views: [],
      onFocus: () => undefined,
      onStop: () => undefined,
      onClose: () => undefined,
    }),
  );
  assert.match(empty, /Nothing is running/);
  assert.equal(renderToString(React.createElement(RightPanel, { open: false, plan: null, live: undefined, views: [], onFocus: () => undefined, onStop: () => undefined, onClose: () => undefined })), "");
});

// ---------------------------------------------------------------------------
// Error boundary / error card (C1)
// ---------------------------------------------------------------------------

test("ErrorCard shows the message and a Reload button", () => {
  const html = renderToString(React.createElement(ErrorCard, { message: "Cannot read properties of undefined", label: "The conversation view" }));
  assert.match(html, /The conversation view could not be shown/);
  assert.match(html, /Cannot read properties of undefined/);
  assert.match(html, /Reload/);
  assert.match(html, /role="alert"/);
});

test("ErrorCard falls back to neutral text for an empty message", () => {
  const html = renderToString(React.createElement(ErrorCard, { message: "   " }));
  assert.match(html, /an unexpected error stopped this view/);
});

test("ErrorBoundary.getDerivedStateFromError normalizes thrown values", () => {
  const fromError = ErrorBoundary.getDerivedStateFromError(new Error("boom"));
  assert.equal(fromError.error?.message, "boom");
  const fromString = ErrorBoundary.getDerivedStateFromError("plain string");
  assert.equal(fromString.error?.message, "plain string");
  const fromUnknown = ErrorBoundary.getDerivedStateFromError({ nope: true });
  assert.equal(fromUnknown.error?.message, "unexpected error");
});

test("Unknown frames are logged once and never rendered", () => {
  const logged: string[] = [];
  const state = createLiveState(NOW);
  const first = reduceLive(state, { type: "future_event", data: {} }, { now: NOW, onUnknownType: (type) => logged.push(type) });
  const second = reduceLive(first, { type: "future_event", data: {} }, { now: NOW, onUnknownType: (type) => logged.push(type) });
  assert.equal(first, state);
  assert.equal(second, state);
  assert.deepEqual(logged, ["future_event"]);
  const { errors } = captureConsole(() => {
    renderChat();
  });
  assert.deepEqual(errors, []);
});

// ---------------------------------------------------------------------------
// Event-stream reattach loop (C2): the bundled bundle can run the real
// ApiClient against a fake fetch/window, so the probe-before-reconnect rule is
// tested end to end instead of only through the pure policy.
// ---------------------------------------------------------------------------

interface FakeTimers {
  readonly timers: (() => void)[];
}

function installFakeStreamEnvironment(): { timers: FakeTimers; restore: () => void } {
  const global = globalThis as Record<string, unknown>;
  const realWindow = global["window"];
  const realFetch = globalThis.fetch;
  const timers: (() => void)[] = [];
  const fakeWindow = {
    location: { origin: "http://127.0.0.1:1" },
    setTimeout: (callback: () => void) => {
      timers.push(callback);
      return timers.length;
    },
    clearTimeout: () => undefined,
  };
  global["window"] = fakeWindow;
  // Deliver streamDelay waits immediately so the retry loop has no real sleeps.
  const flush = setInterval(() => {
    const pending = timers.splice(0, timers.length);
    for (const callback of pending) {
      callback();
    }
  }, 1);
  return {
    timers: { timers },
    restore: () => {
      clearInterval(flush);
      global["window"] = realWindow;
      globalThis.fetch = realFetch;
    },
  };
}

function waitFor(condition: () => boolean, label: string, timeoutMs = 4000): Promise<void> {
  return new Promise((resolve, reject) => {
    const started = Date.now();
    const tick = (): void => {
      if (condition()) {
        resolve();
        return;
      }
      if (Date.now() - started > timeoutMs) {
        reject(new Error(`deadline exceeded waiting for ${label}`));
        return;
      }
      setTimeout(tick, 5);
    };
    tick();
  });
}

test("ApiClient keeps reconnecting while the active probe says the turn runs", async () => {
  const environment = installFakeStreamEnvironment();
  try {
    let fetchCalls = 0;
    let probeCalls = 0;
    globalThis.fetch = (() => {
      fetchCalls += 1;
      return Promise.reject(new Error("network down"));
    }) as unknown as typeof fetch;
    const client = new ApiClient();
    let closedReason: string | null = null;
    let idleCalls = 0;
    client.openEvents(
      { turn: "turn-1" },
      {
        onEvent: () => undefined,
        onError: () => undefined,
        onReconnect: () => undefined,
        onIdle: () => {
          idleCalls += 1;
        },
        onClosed: (reason) => {
          closedReason = reason;
        },
        probeActive: async () => {
          probeCalls += 1;
          return probeCalls <= 2 ? "active" : "idle";
        },
      },
    );
    await waitFor(() => closedReason !== null, "stream close after an idle probe");
    assert.equal(closedReason, "idle");
    assert.equal(fetchCalls, 3);
    assert.equal(probeCalls, 3);
    assert.equal(idleCalls, 1);
  } finally {
    environment.restore();
  }
});

test("ApiClient stops at turn_ended without probing the active turn", async () => {
  const environment = installFakeStreamEnvironment();
  try {
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          new TextEncoder().encode(
            'id: 7\nevent: turn_ended\ndata: {"version":1,"type":"turn_ended","data":{"status":"failed","exit_code":1,"reason":"boom"}}\n\n',
          ),
        );
        controller.close();
      },
    });
    globalThis.fetch = (async () => ({ status: 200, ok: true, body })) as unknown as typeof fetch;
    const client = new ApiClient();
    const types: string[] = [];
    let closedReason: string | null = null;
    let probeCalls = 0;
    client.openEvents(
      { turn: "turn-1" },
      {
        onEvent: (frame) => {
          types.push(frame.type);
        },
        onError: () => undefined,
        onClosed: (reason) => {
          closedReason = reason;
        },
        probeActive: async () => {
          probeCalls += 1;
          return "active";
        },
      },
    );
    await waitFor(() => closedReason !== null, "terminal stream close");
    assert.equal(closedReason, "terminal");
    assert.deepEqual(types, ["turn_ended"]);
    assert.equal(probeCalls, 0);
  } finally {
    environment.restore();
  }
});

test("ApiClient reports idle on a 204 without reconnecting", async () => {
  const environment = installFakeStreamEnvironment();
  try {
    let fetchCalls = 0;
    globalThis.fetch = (async () => {
      fetchCalls += 1;
      return { status: 204, ok: true };
    }) as unknown as typeof fetch;
    const client = new ApiClient();
    let idleCalls = 0;
    client.openEvents(
      { turn: "turn-1" },
      {
        onEvent: () => undefined,
        onError: () => undefined,
        onIdle: () => {
          idleCalls += 1;
        },
        probeActive: async () => "active",
      },
    );
    await waitFor(() => idleCalls === 1, "idle callback");
    assert.equal(fetchCalls, 1);
  } finally {
    environment.restore();
  }
});

// ---------------------------------------------------------------------------
// WEB-18: markdown code blocks, command palette/results, changes, dialogs.
// ---------------------------------------------------------------------------

const COMMANDS: readonly CommandInfo[] = [
  { name: "history", description: "List recent sessions", usage: "<n>", class: "data", runnable: true },
  { name: "show", description: "Show one session", usage: " <n>", class: "data", runnable: true },
  { name: "set", description: "Change one setting", usage: "", class: "interactive", runnable: false },
  { name: "theme", description: "Pick a palette", usage: "", class: "terminal_only", runnable: false },
];

const CLEAR_METADATA: ClearMetadata = {
  scopes: [
    { scope: "project", confirm: "clear project history" },
    { scope: "all", confirm: "clear all history" },
  ],
  includeFactsDefault: false,
  factsNote: "kept unless include_facts is true",
};

function commandRun(overrides: Partial<CommandRun> = {}): CommandRun {
  return {
    id: "run-1",
    name: "history",
    args: ["5"],
    state: "ok",
    error: null,
    result: readCommandResult({
      command: "history",
      exit_code: 0,
      result: { version: 1, items: [] },
    }),
    ...overrides,
  };
}

test("MarkdownBlock gives every code block a Copy button and language", () => {
  const html =
    '<p>before</p><pre><code class="language-go">func main() {}</code></pre><p>between</p><pre><code>x := 1</code></pre>';
  const rendered = renderToString(React.createElement(MarkdownBlock, { html }));
  assert.match(rendered, /Copy go code/);
  assert.match(rendered, /Copy code/);
  assert.match(rendered, /code-block__lang">go</);
  assert.match(rendered, /before/);
  assert.match(rendered, /between/);
  assert.equal(rendered.match(/code-copy/g)?.length, 2);
  // Malformed input renders nothing and never throws.
  assert.equal(renderToString(React.createElement(MarkdownBlock, { html: 42 as never })), '<div class="markdown"></div>');
});

test("ChatView renders stored answer code blocks with copy buttons", () => {
  const html = renderChat({
    session: {
      ...SESSION,
      messages: [
        { seq: 1, role: "user", content: "fix it", html: null, tool_calls: null, tool_call_id: null, cwd: null },
        { seq: 2, role: "assistant", content: "code", html: '<p>Fix:</p><pre><code class="language-go">go test ./...</code></pre>', tool_calls: null, tool_call_id: null, cwd: null },
      ],
    } as never,
  });
  assert.match(html, /Fix:/);
  assert.match(html, /Copy go code/);
});

// 0.7.1 A4: tool output is no longer a bubble; a command's output is the row detail (40 lines, then Show all).
// 0.7.1 A7: View changes sits in the run summary (render_v071: the run summary lists files and commands).
test("ChatView renders command results and the load-older control", () => {
  const result = readCommandResult({
    command: "history",
    exit_code: 0,
    result: {
      version: 1,
      items: [
        { version: 1, type: "text", data: { text: "sessions" } },
        {
          version: 1,
          type: "table",
          data: {
            columns: [{ header: "id", align: "left" }, { header: "title", align: "left" }],
            rows: [[{ text: "s1" }, { text: "Fix the retry" }]],
          },
        },
      ],
    },
  });
  const run = commandRun({ result });
  const html = renderChat({
    commandRuns: [run],
    hasOlder: true,
    onLoadOlder: () => undefined,
  });
  assert.match(html, /command-results/);
  assert.match(html, /\/history 5/);
  assert.match(html, />done</);
  assert.match(html, /sessions/);
  assert.match(html, /Fix the retry/);
  assert.match(html, /Load older messages/);

  const loadingOlder = renderChat({ hasOlder: true, loadingOlder: true, onLoadOlder: () => undefined });
  assert.match(loadingOlder, /Loading older messages…/);

  const dismissible = renderChat({ commandRuns: [run], onDismissCommandRun: () => undefined });
  assert.match(dismissible, /aria-label="Dismiss result of \/history 5"/);
});

test("Composer renders the server palette with terminal-only entries disabled", () => {
  const html = renderToString(
    React.createElement(Composer, {
      bootstrap: BOOTSTRAP,
      disabled: false,
      active: false,
      stopping: false,
      approvalMode: "ask",
      commands: COMMANDS,
      onApprovalChange: () => undefined,
      onSend: () => undefined,
      onStop: () => undefined,
      onRunCommand: () => undefined,
      onTerminalCommand: () => undefined,
      onUnknownCommand: () => undefined,
      initialText: "/",
    }),
  );
  assert.match(html, /role="listbox"/);
  assert.match(html, /\/history/);
  assert.match(html, /\/set/);
  assert.match(html, /terminal only/);
  assert.match(html, /disabled=""/);
  assert.match(html, /slash-palette__usage/);
});

test("Composer falls back to the display-only static palette without the commands API", () => {
  const html = renderToString(
    React.createElement(Composer, {
      bootstrap: BOOTSTRAP,
      disabled: false,
      active: false,
      stopping: false,
      approvalMode: "ask",
      commands: [],
      onApprovalChange: () => undefined,
      onSend: () => undefined,
      onStop: () => undefined,
      initialText: "/help",
    }),
  );
  assert.match(html, /\/help/);
  assert.equal(html.includes("terminal only"), false);
});

test("CommandResultView renders every result type as readable content", () => {
  const result = readCommandResult({
    result: {
      version: 1,
      exit_code: 1,
      items: [
        { version: 1, type: "text", data: { text: "hello text" } },
        { version: 1, type: "runs", data: { runs: [{ text: "a", style: "accent" }, { text: "b", style: "muted" }] } },
        { version: 1, type: "heading", data: { text: "A heading" } },
        {
          version: 1,
          type: "table",
          data: {
            columns: [{ header: "name", align: "right" }, { header: "count" }],
            rows: [[{ text: "a", style: "muted" }, { text: "1" }]],
          },
        },
        { version: 1, type: "key_values", data: { rows: [{ key: "version", value: "dev" }] } },
        { version: 1, type: "list", data: { items: ["one", "two"], ordered: true } },
        {
          version: 1,
          type: "diff",
          data: { files: [{ path: "a.go", diff: "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new" }] },
        },
        {
          version: 1,
          type: "status",
          data: {
            checks: [
              { level: "ok", label: "config", detail: "/tmp/config.yaml" },
              { level: "fail", label: "database", fix: "database.url" },
            ],
          },
        },
        { version: 1, type: "notice", data: { level: "warn", text: "be careful" } },
        { version: 1, type: "progress", data: { label: "indexing", current: 2, total: 5 } },
        { version: 1, type: "error", data: { text: "the error line" } },
        { version: 1, type: "future", data: { any: true } },
      ],
      side_effects: [{ kind: "cursor_color", detail: "on" }],
    },
  });
  const html = renderToString(React.createElement(CommandResultView, { run: commandRun({ result }) }));
  assert.match(html, /hello text/);
  assert.match(html, /result-run--accent/);
  assert.match(html, /A heading/);
  assert.match(html, /scope="col"/);
  assert.match(html, /result-kv/);
  assert.match(html, /result-list/);
  assert.match(html, /diff-line--add/);
  assert.match(html, /config/);
  assert.match(html, /fix: <code>database.url<\/code>/);
  assert.match(html, /be careful/);
  assert.match(html, /role="progressbar"/);
  assert.match(html, /the error line/);
  assert.match(html, /Unsupported result item/);
  assert.match(html, /future/);
  assert.match(html, /cursor_color/);
  assert.match(html, /exit .*1/);
});

test("CommandResultView handles running, failed and malformed runs", () => {
  const running = renderToString(React.createElement(CommandResultView, { run: commandRun({ result: null, state: "running" }) }));
  assert.match(running, /running…/);
  const failed = renderToString(
    React.createElement(CommandResultView, { run: commandRun({ result: null, state: "failed", error: "403: forbidden" }) }),
  );
  assert.match(failed, /403: forbidden/);
  const malformed: readonly ResultItem[] = [
    null,
    {},
    { type: "text" },
    { type: "table" },
    { type: "diff" },
    { type: "status" },
    { type: "progress" },
  ] as never;
  for (const item of malformed) {
    assert.doesNotThrow(() => {
      renderToString(React.createElement(ResultItemCard, { item }));
    });
  }
  const malformedRun = commandRun({ result: readCommandResult(null) });
  assert.doesNotThrow(() => {
    renderToString(React.createElement(CommandResultView, { run: malformedRun }));
  });
});

const CHANGED_SESSION = {
  ...SESSION,
  file_changes: [
    {
      path: "internal/upload/worker.go",
      existed: true,
      before_hash: "a",
      after_hash: "b",
      diff: "--- a/internal/upload/worker.go\n+++ b/internal/upload/worker.go\n@@ -1 +1 @@\n-old retry timer\n+new retry timer",
    },
    {
      path: "docs/guide.md",
      existed: false,
      before_hash: null,
      after_hash: "c",
      diff: "+new guide line",
      diff_truncated: true,
      diff_bytes: 90000,
    },
  ],
} as unknown as SessionDetail;

test("ChangesView renders files collapsed by default and marks caps", () => {
  const html = renderToString(
    React.createElement(ChangesView, {
      session: CHANGED_SESSION,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    }),
  );
  assert.match(html, /Changes/);
  assert.match(html, /internal\/upload\/worker\.go/);
  assert.match(html, /docs\/guide\.md/);
  assert.match(html, /aria-expanded="false"/);
  assert.match(html, /truncated/);
  assert.match(html, /\+2 −1|\+1/);
  // Collapsed: the diff body is not rendered yet.
  assert.equal(html.includes("old retry timer"), false);
});

test("ChangesView handles empty, missing and malformed sessions", () => {
  const empty = renderToString(
    React.createElement(ChangesView, { session: SESSION, onRefresh: () => undefined, onBackToChat: () => undefined }),
  );
  assert.match(empty, /No file changes recorded/);
  const none = renderToString(
    React.createElement(ChangesView, { session: null, onRefresh: () => undefined, onBackToChat: () => undefined }),
  );
  assert.match(none, /Pick a session/);
  const malformed = renderToString(
    React.createElement(ChangesView, {
      session: { title: 7, file_changes: [null, { path: "" }, { path: "x.go", diff: 42 }] } as never,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    }),
  );
  assert.match(malformed, /x\.go/);
  const errored = renderToString(
    React.createElement(ChangesView, {
      session: SESSION,
      error: "load failed",
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    }),
  );
  assert.match(errored, /load failed/);
});

test("Dialog renders accessible modal markup", () => {
  const html = renderToString(
    React.createElement(
      Dialog,
      {
        title: "Delete session",
        description: "This cannot be undone.",
        onClose: () => undefined,
        footer: React.createElement("button", { type: "button" }, "Confirm"),
      },
      React.createElement("p", null, "body"),
    ),
  );
  assert.match(html, /role="dialog"/);
  assert.match(html, /aria-modal="true"/);
  assert.match(html, /aria-labelledby="dialog-title"/);
  assert.match(html, /aria-describedby="dialog-description"/);
  assert.match(html, /id="dialog-title">Delete session/);
  assert.match(html, /This cannot be undone\./);
  assert.match(html, /aria-label="Close dialog"/);
  assert.match(html, /body/);
  assert.match(html, /Confirm/);
});

test("history dialogs render their confirmation content", () => {
  const deleteHtml = renderToString(
    React.createElement(DeleteSessionDialog, {
      sessionTitle: "Fix the retry",
      busy: false,
      onConfirm: () => undefined,
      onCancel: () => undefined,
    }),
  );
  assert.match(deleteHtml, /Delete session/);
  assert.match(deleteHtml, /Fix the retry/);
  assert.match(deleteHtml, /Remembered facts are kept/);
  assert.match(deleteHtml, />Delete session</);
  assert.match(deleteHtml, />Cancel</);

  const wrongPhrase = renderToString(
    React.createElement(ClearHistoryDialog, {
      metadata: CLEAR_METADATA,
      loading: false,
      error: null,
      scope: "all",
      typed: "clear",
      includeFacts: true,
      busy: false,
      onScopeChange: () => undefined,
      onTypedChange: () => undefined,
      onIncludeFactsChange: () => undefined,
      onConfirm: () => undefined,
      onCancel: () => undefined,
    }),
  );
  assert.match(wrongPhrase, /clear all history/);
  assert.match(wrongPhrase, /The phrase does not match yet\./);
  assert.match(wrongPhrase, /disabled=""/);
  assert.match(wrongPhrase, /checked=""/);
  assert.match(wrongPhrase, /kept unless include_facts is true/);

  const matched = renderToString(
    React.createElement(ClearHistoryDialog, {
      metadata: CLEAR_METADATA,
      loading: false,
      error: null,
      scope: "all",
      typed: "  clear all history  ",
      includeFacts: false,
      busy: false,
      onScopeChange: () => undefined,
      onTypedChange: () => undefined,
      onIncludeFactsChange: () => undefined,
      onConfirm: () => undefined,
      onCancel: () => undefined,
    }),
  );
  assert.match(matched, /The phrase matches\./);
  assert.equal(matched.includes('disabled=""'), false);

  const unavailable = renderToString(
    React.createElement(ClearHistoryDialog, {
      metadata: null,
      loading: false,
      error: "GET /api/sessions/clear (501): commands are not wired",
      scope: "project",
      typed: "",
      includeFacts: false,
      busy: false,
      onScopeChange: () => undefined,
      onTypedChange: () => undefined,
      onIncludeFactsChange: () => undefined,
      onConfirm: () => undefined,
      onCancel: () => undefined,
    }),
  );
  assert.match(unavailable, /501/);
});

test("Sidebar shows session actions, inline rename and clear history", () => {
  const props = {
    bootstrap: BOOTSTRAP,
    projects: [
      {
        id: "p1",
        name: "demo",
        sessions: [{ id: "a", title: "First", status: "finished", age_ms: 0, updated_at: null }],
      },
    ],
    selectedId: "a",
    search: "",
    onSearch: () => undefined,
    onSelect: () => undefined,
    onNewSession: () => undefined,
    onClose: () => undefined,
    onRenameSession: () => undefined,
    onDeleteSession: () => undefined,
    onClearHistory: () => undefined,
  };
  const html = renderToString(React.createElement(Sidebar, props as never));
  assert.match(html, /aria-label="Rename First"/);
  assert.match(html, /aria-label="Delete First"/);
  assert.match(html, /Clear history…/);

  const rename = renderToString(
    React.createElement(Sidebar, {
      ...props,
      renameId: "a",
      renameValue: "New name",
      onRenameValueChange: () => undefined,
      onRenameCommit: () => undefined,
      onRenameCancel: () => undefined,
    } as never),
  );
  assert.match(rename, /Rename session/);
  assert.match(rename, /value="New name"/);
  assert.match(rename, /aria-label="Save session name"/);
  assert.match(rename, /aria-label="Cancel rename"/);
});

test("TopBar renders the Changes tab and disables it when unavailable", () => {
  const enabled = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    }),
  );
  assert.match(enabled, /Changes/);
  assert.equal(enabled.includes('id="tab-changes" type="button" role="tab" class="tab" aria-selected="false" aria-controls="panel-changes" tabindex="-1" disabled=""'), false);
  const disabled = renderToString(
    React.createElement(TopBar, {
      bootstrap: { ...BOOTSTRAP, capabilities: { ...BOOTSTRAP.capabilities, files: false } } as unknown as Bootstrap,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    }),
  );
  assert.match(disabled, /id="tab-changes"/);
  assert.match(disabled, /disabled=""/);
});

test("ApiClient sends the WEB-18 requests to the documented endpoints", async () => {
  const calls: { readonly url: string; readonly method: string; readonly body: string | null }[] = [];
  const realFetch = globalThis.fetch;
  const replies: unknown[] = [{ ok: true, status: 200, json: async () => ({}) }];
  globalThis.fetch = (async (input: unknown, init?: RequestInit) => {
    calls.push({
      url: String(input),
      method: init?.method ?? "GET",
      body: init?.body === undefined || init.body === null ? null : String(init.body),
    });
    return replies[0] as Response;
  }) as unknown as typeof fetch;
  try {
    const client = new ApiClient();
    await client.commands();
    await client.runCommand({ name: "history", args: ["5"] });
    await client.session("s1", { before: "cursor-1", limit: 5 });
    await client.renameSession("s1", "New title");
    await client.deleteSession("s1");
    await client.clearHistoryMetadata();
    await client.clearSessions({ scope: "all", include_facts: true, confirm: "clear all history" });
  } finally {
    globalThis.fetch = realFetch;
  }
  assert.deepEqual(
    calls.map((call) => `${call.method} ${call.url}`),
    [
      "GET /api/commands",
      "POST /api/commands/run",
      "GET /api/sessions/s1?before=cursor-1&limit=5",
      "PATCH /api/sessions/s1",
      "DELETE /api/sessions/s1",
      "GET /api/sessions/clear",
      "POST /api/sessions/clear",
    ],
  );
  assert.deepEqual(JSON.parse(calls[1]?.body ?? "{}"), { name: "history", args: ["5"] });
  assert.deepEqual(JSON.parse(calls[3]?.body ?? "{}"), { title: "New title" });
  assert.deepEqual(JSON.parse(calls[6]?.body ?? "{}"), {
    scope: "all",
    include_facts: true,
    confirm: "clear all history",
  });
});

test("ApiClient sends the v0.8 running, regenerate, approval and fs requests", async () => {
  const calls: { readonly url: string; readonly method: string; readonly body: string | null }[] = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async (input: unknown, init?: RequestInit) => {
    calls.push({
      url: String(input),
      method: init?.method ?? "GET",
      body: init?.body === undefined || init.body === null ? null : String(init.body),
    });
    return { ok: true, status: 200, json: async () => ({}) } as Response;
  }) as unknown as typeof fetch;
  try {
    const client = new ApiClient();
    await client.activeTurns();
    await client.regenerateInfo("s1");
    await client.regenerate("s1", { undo_files: true });
    await client.patchSession("s1", { approval_mode: "all_safe" });
    await client.workspaces();
    await client.fsList({ path: "/tmp/u/shop", hidden: true });
    await client.fsMkdir({ path: "/tmp/u/shop", name: "new-folder" });
  } finally {
    globalThis.fetch = realFetch;
  }
  assert.deepEqual(
    calls.map((call) => `${call.method} ${call.url}`),
    [
      "GET /api/turns/active",
      "GET /api/sessions/s1/regenerate",
      "POST /api/sessions/s1/regenerate",
      "PATCH /api/sessions/s1",
      "GET /api/workspaces",
      "GET /api/fs/list?path=%2Ftmp%2Fu%2Fshop&hidden=1",
      "POST /api/fs/mkdir",
    ],
  );
  assert.deepEqual(JSON.parse(calls[2]?.body ?? "{}"), { undo_files: true });
  assert.deepEqual(JSON.parse(calls[3]?.body ?? "{}"), { approval_mode: "all_safe" });
  assert.deepEqual(JSON.parse(calls[6]?.body ?? "{}"), { path: "/tmp/u/shop", name: "new-folder" });
});

test("ApiClient regenerate sends the composer model when given one", async () => {
  const bodies: string[] = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async (_input: unknown, init?: RequestInit) => {
    bodies.push(init?.body === undefined || init.body === null ? "" : String(init.body));
    return { ok: true, status: 200, json: async () => ({}) } as Response;
  }) as unknown as typeof fetch;
  try {
    const client = new ApiClient();
    await client.regenerate("s1", { undo_files: false, model: "fast" });
    await client.regenerate("s1", { undo_files: false });
  } finally {
    globalThis.fetch = realFetch;
  }
  assert.deepEqual(JSON.parse(bodies[0] ?? "{}"), { undo_files: false, model: "fast" });
  assert.deepEqual(JSON.parse(bodies[1] ?? "{}"), { undo_files: false });
});

test("ApiClient surfaces the history error bodies as readable ApiError", async () => {
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async () => ({
    ok: false,
    status: 409,
    statusText: "Conflict",
    json: async () => ({ error: { code: "busy", message: "a turn is running in this session; stop it before deleting" } }),
  })) as unknown as typeof fetch;
  try {
    const client = new ApiClient();
    await assert.rejects(
      () => client.deleteSession("s1"),
      (error: unknown) => {
        assert.equal(error instanceof ApiError, true);
        assert.equal((error as ApiError).status, 409);
        assert.equal((error as ApiError).code, "busy");
        assert.match((error as Error).message, /stop it before deleting/);
        return true;
      },
    );
  } finally {
    globalThis.fetch = realFetch;
  }
});

// --- WEB-19 B3: the running turn shows live message/action counts -----------
test("ChatView shows the live message and action counts while a turn runs", () => {
  const html = renderChat({ turnActive: true, liveCounts: { messages: 3, actions: 2 } });
  assert.match(html, /3 messages · 2 actions/);
});

test("ChatView prefers the stored detail once the turn is no longer live", () => {
  const html = renderChat({ liveCounts: null });
  assert.match(html, /\d+ messages · \d+ actions|no turn yet/);
});

// --- WEB-19 B4: the plan card never renders the plan twice -------------------
test("ChatView hides the plan preview when the grid already shows everything", () => {
  const plan = {
    summary: "create the shop module",
    preview: "1. add main.go\nfiles: main.go\ncommands: go build ./...",
    steps: ["add main.go"],
    files: ["main.go"],
    commands: ["go build ./..."],
    mcp_tools: [],
    absolute_paths: [],
  };
  const question = {
    question_id: "q-plan",
    kind: "plan_approval",
    title: "plan: create the shop module",
    detail: plan.preview,
    choices: [
      { label: "Yes", decision: "approve" },
      { label: "No", decision: "reject" },
    ],
  } as unknown as Question;
  const html = renderChat({ plan, question });
  assert.match(html, /<section class="plan" aria-label="Proposed plan">/);
  assert.doesNotMatch(html, /card__detail/);
  assert.deepEqual(answerLabels(html), ["Reject", "Run plan"]);
});

test("ChatView keeps a plan preview that carries free text beyond the grid", () => {
  const plan = {
    summary: "create the shop module",
    preview: "1. add main.go",
    steps: ["add main.go"],
    files: ["main.go"],
    commands: ["go build ./..."],
    mcp_tools: [],
    absolute_paths: [],
  };
  const question = {
    question_id: "q-plan",
    kind: "plan_approval",
    title: "plan: create the shop module",
    detail: "1. add main.go\nthe test is optional",
    choices: [{ label: "Yes", decision: "approve" }],
  } as unknown as Question;
  const html = renderChat({ plan, question });
  assert.match(html, /<pre class="collapsible__body card__detail">1\. add main\.go\nthe test is optional<\/pre>/);
  assert.deepEqual(answerLabels(html), ["Run plan"]);
});

// --- WEB-19 B3: the header of the running turn shows its session title ------
test("TopBar shows the running turn's session title and running status", () => {
  const running = {
    ...SESSION,
    id: "session-running",
    title: "create a Go module named shop",
    status: "active",
  } as unknown as SessionDetail;
  const html = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: running,
      tab: "chat",
      turnActive: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onStop: () => undefined,
    }),
  );
  assert.match(html, /create a Go module named shop/);
  assert.match(html, /running/);
});

// --- WEB-20 B2/B3: internal reminders are never user messages --------------
test("ChatView renders an internal reminder as a muted note, not a user bubble", () => {
  const withNote = {
    ...SESSION,
    messages: [
      ...SESSION.messages,
      {
        seq: 99,
        role: "system",
        content: "To change files or run commands, call propose_plan; write and shell tools unlock after the user approves it.",
        html: null,
        tool_calls: null,
        tool_call_id: null,
        cwd: null,
      },
    ],
  } as unknown as SessionDetail;
  const html = renderChat({
    session: withNote,
    messages: (withNote.messages as readonly { role: string; content: string; html?: string | null }[]).map((message, index) => ({
      seq: index,
      role: message.role as never,
      content: message.content,
      html: message.html ?? null,
      live: false,
    })),
  });
  // 0.7.1: the reminder is a muted note of its turn's Work card, never a
  // bubble and never the raw instruction text.
  assert.equal((html.match(/message--user/g) ?? []).length, 1);
  assert.doesNotMatch(html, /call propose_plan; write and shell tools unlock/);
  assert.deepEqual(buildConversation({ session: withNote, turnActive: false, now: NOW })[0]?.notes, ["the agent was reminded to propose a plan"]);
  // The reminder is not counted as a message in the footer.
  assert.match(html, /3 messages/);
});

// --- WEB-20 B6: the finish reply renders as the turn summary ----------------
// 0.7.1 A4: the finish reply is the turn's Answer (F12 below), never a summary row.
test("ChatView labels a finish tool call as the summary, not a failed tool", () => {
  const messages = [
    {
      seq: 1,
      role: "assistant" as never,
      content: "",
      html: null,
      live: false,
      toolCalls: [{ id: "f1", function: { name: "finish", arguments: '{"summary":"all checks passed"}' } }],
    },
  ];
  const html = renderChat({ messages: messages as never });
  // WEB-33: the finish call is the Answer, never a ✓ summary row.
  assert.doesNotMatch(html, /tool-line__tool">summary</);
  assert.doesNotMatch(html, /tool-call-list[^]*?summary/);
  assert.doesNotMatch(html, /not executed: turn ended/);
});

// --- WEB-21: question tags, the plan shown once, singular counts, waiting ---
test("ChatView tags a per-action confirmation as Confirm action, not Plan approval", () => {
  const question = {
    question_id: "q-confirm",
    kind: "confirm_action",
    title: "write_file package.json",
    detail: "new file (208 B)",
    choices: [
      { label: "Yes", decision: "approve" },
      { label: "No", decision: "reject" },
      { label: "Yes for all", decision: "approve_all" },
      { label: "Quit", decision: "quit" },
    ],
  } as unknown as Question;
  const html = renderChat({ question });
  assert.match(html, />Confirm action</);
  assert.doesNotMatch(html, />Plan approval</);
  assert.match(html, /write_file package\.json/);
  assert.match(html, /new file \(208 B\)/);
  assert.deepEqual(answerLabels(html), ["Quit", "No", "Yes for all", "Yes"]);
});

test("ChatView shows a plan once: numbered preview covered by the grid is hidden", () => {
  const plan = {
    summary: "scaffold the app",
    preview: "1. write package.json\n2. write src/index.ts\nfiles: package.json, src/index.ts\ncommands: bun install",
    steps: ["write package.json", "write src/index.ts"],
    files: ["package.json", "src/index.ts"],
    commands: ["bun install"],
    mcp_tools: [],
    absolute_paths: [],
  };
  const question = {
    question_id: "q-plan",
    kind: "plan_approval",
    title: "plan: scaffold the app",
    detail: plan.preview,
    choices: [{ label: "Yes", decision: "approve" }],
  } as unknown as Question;
  const html = renderChat({ plan, question });
  assert.doesNotMatch(html, /card__detail/);
  assert.equal((html.match(/write package\.json/g) ?? []).length, 1);
  assert.equal((html.match(/write src\/index\.ts/g) ?? []).length, 1);
  assert.equal((html.match(/bun install/g) ?? []).length, 1);
});

test("ChatView says 1 message and 1 action in the singular", () => {
  const session = { ...SESSION, messages: [{ seq: 1, role: "user", content: "hi", html: null, tool_calls: null, tool_call_id: null, cwd: null }], actions: [{ seq: 1, tool: "write_file", kind: "mutating", decision: "auto", is_error: false, duration_ms: 1, output: "" }] } as unknown as SessionDetail;
  const html = renderChat({ session, messages: [{ seq: 1, role: "user", content: "hi", html: null, toolCalls: null, live: false }] });
  assert.match(html, /1 message · 1 action/);
  assert.doesNotMatch(html, /1 messages/);
});

test("TopBar shows waiting for you while a question is pending", () => {
  const html = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      waitingForAnswer: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onStop: () => undefined,
    }),
  );
  assert.match(html, /waiting for you/);
});

test("an activity item waiting for an answer reads waiting for your answer", () => {
  const html = renderChat({
    turnActive: true,
    activity: [
      { id: "w1", tool: "write_file", summary: "write package.json", status: "waiting", meta: null, durationNs: null, reason: null, inPlan: true },
    ],
  });
  assert.match(html, /work-row__chip--waiting">waiting for your answer</);
  assert.doesNotMatch(html, /waiting for plan approval/);
  assert.doesNotMatch(html, /write package\.json …/);
});

test("R1 the regenerate controls use the rotate icon, not a check mark", () => {
  const html = renderChat();
  const regenerateButtons = html.split("<button").filter((part) => part.includes("Regenerate"));
  assert.ok(regenerateButtons.length >= 1, "no regenerate button rendered");
  for (const button of regenerateButtons) {
    assert.match(button.slice(0, 400), /regenerate-icon/, "regenerate button has no rotate icon");
  }
  assert.equal(html.includes("regenerate-icon"), true);
});

test("R13 a running tool line in the chat opens the running details", () => {
  const html = renderChat({
    activity: [
      { id: "call-1", tool: "read_file", summary: "read internal/upload/worker.go", status: "running", meta: null, durationNs: null, reason: null, inPlan: true, startedAtMs: NOW },
    ],
    onFocusRunning: () => undefined,
    turnActive: true,
  });
  assert.match(html, /aria-label="Show the running action"/);
  const without = renderChat({
    turnActive: true,
    activity: [
      { id: "call-1", tool: "read_file", summary: "read internal/upload/worker.go", status: "running", meta: null, durationNs: null, reason: null, inPlan: true, startedAtMs: NOW },
    ],
  });
  assert.equal(without.includes('aria-label="Show the running action"'), false);
});

test("R7 the composer model selector carries the status and remote marker", () => {
  const html = renderChat({
    models: [
      { name: "main", model: "qwen3-coder-30b", remote: false, status: "online" },
      { name: "cloud", model: "remote-model", remote: true, status: "degraded" },
    ] as never,
  });
  assert.match(html, /composer__model-status/);
});

function runningView(overrides: Partial<RunningTurnView> = {}): RunningTurnView {
  return {
    turnId: "turn-1",
    sessionId: "session-1",
    workspace: "/tmp/u/shop",
    model: "main",
    phase: "thinking",
    tokens: 0,
    elapsedMs: 2500,
    waitingForAnswer: false,
    pendingQuestion: null,
    stopping: false,
    tools: [],
    ...overrides,
  };
}

function sessionLive(): ReturnType<typeof createLiveState> {
  return createLiveState(NOW);
}

// ---------------------------------------------------------------------------
// WEB-22 R2 / R3 / R4 / R6.
// ---------------------------------------------------------------------------

const PLAN_DATA = {
  summary: "Fix the retry",
  steps: ["read", "write"],
  files: ["internal/upload/worker.go", "docs/guide.md"],
  commands: ["go build ./..."],
} as const;

test("R2 RegenerateDialog offers undo, keep and cancel with the file count", () => {
  const html = renderToString(
    React.createElement(RegenerateDialog, {
      filesChanged: 2,
      busy: false,
      onUndoAndRegenerate: () => undefined,
      onKeepFilesAndRegenerate: () => undefined,
      onCancel: () => undefined,
    }),
  );
  assert.match(html, /Regenerate the last answer/);
  assert.match(html, /changed 2 files/);
  assert.match(html, /Undo them and regenerate/);
  assert.match(html, /Regenerate and keep the files/);
  assert.match(html, />Cancel</);
  assert.equal(html.includes("Regenerating…"), false);
  const busy = renderToString(
    React.createElement(RegenerateDialog, {
      filesChanged: 1,
      busy: true,
      onUndoAndRegenerate: () => undefined,
      onKeepFilesAndRegenerate: () => undefined,
      onCancel: () => undefined,
    }),
  );
  assert.match(busy, /changed 1 file/);
  assert.match(busy, /Regenerating…/);
  assert.match(busy, /disabled=""/);
});

test("R2 regenerate is disabled while running or regenerating", () => {
  // While the session streams there is no answer footer; the composer shows
  // Stop and no Regenerate action is offered anywhere.
  const streaming = renderChat({ turnActive: true, streamText: "The old answer." });
  assert.match(streaming, /answer--streaming/);
  assert.equal(streaming.includes("Regenerate"), false);
  // A regenerate request in flight disables the footer control and says so.
  const regenerating = renderChat({ regenerating: true });
  const buttons = regenerating.split("<button").filter((part) => part.includes("Regenerating…"));
  assert.ok(buttons.length >= 1, "no regenerating button rendered");
  for (const button of buttons) {
    assert.match(button.slice(0, 900), /disabled=""/);
  }
});

test("R3 the composer approval selector is per session and explains never-auto", () => {
  const ask = renderChat({ approvalMode: "ask" });
  assert.match(ask, /<option value="ask" selected="">Ask<\/option>/);
  assert.match(ask, /<option value="all_safe">Don&#x27;t ask<\/option>/);
  assert.match(ask, /never covers code-running writes, written-file runs, .*, remote confirmations or private MCP server consents\./);
  const allSafe = renderChat({ approvalMode: "all_safe" });
  assert.match(allSafe, /<option value="all_safe" selected="">Don&#x27;t ask<\/option>/);
  // The never-auto question kinds still render their cards (no auto answer).
  for (const kind of ["sensitive_write", "run_written_file", "remote_confirm"]) {
    const card = renderChat({ question: { ...QUESTION, kind, choices: [{ label: "Approve", decision: "approve" }, { label: "Reject", decision: "reject" }] } as never });
    assert.match(card, /card--question/, kind);
  }
});

test("R4 an approved plan collapses in place and expands on Show", () => {
  const collapsed = renderRunningChat({ plan: PLAN_DATA as never, planApproved: true, question: null });
  assert.match(collapsed, /Plan approved/);
  assert.match(collapsed, /2 files/);
  assert.match(collapsed, /1 command/);
  assert.match(collapsed, /2 steps/);
  assert.match(collapsed, /aria-expanded="false"/);
  assert.equal(collapsed.includes('class="plan"'), false, "the full plan is collapsed away");
  assert.equal(collapsed.includes(">Show<"), true);
  const unapproved = renderChat({ plan: PLAN_DATA as never, planApproved: false, question: null });
  assert.match(unapproved, /<section class="plan" aria-label="Proposed plan">/);
  for (const heading of ["Files", "Commands"]) {
    assert.ok(unapproved.includes(`<h3>${heading}</h3>`), heading);
  }
  assert.equal((unapproved.match(/<ol class="plan-steps"[\s\S]*?<\/ol>/)?.[0].match(/<li>/g) ?? []).length, 2, "two numbered steps");
  assert.equal(unapproved.includes("Plan approved"), false);
});

test("R6 ChangesView shows live file changes immediately with the live marker", () => {
  const liveChange = {
    path: "internal/upload/worker.go",
    isNew: false,
    isDeleted: false,
    linesAdded: 4,
    linesRemoved: 2,
    diff: "--- a\n+++ b\n+live",
    truncated: false,
    originalBytes: 20,
  };
  const streaming = renderToString(
    React.createElement(ChangesView, {
      session: SESSION,
      liveChanges: [liveChange],
      streaming: true,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    } as never),
  );
  assert.match(streaming, /internal\/upload\/worker\.go/);
  assert.match(streaming, /tag--live/);
  assert.match(streaming, /\+4 −2/);
  const settled = renderToString(
    React.createElement(ChangesView, {
      session: SESSION,
      liveChanges: [liveChange],
      streaming: false,
      onRefresh: () => undefined,
      onBackToChat: () => undefined,
    } as never),
  );
  assert.equal(settled.includes("/upload/worker.go"), false, "live-only rows disappear once the turn settles");
});

test("S4 frames model_status, tool_output and enriched file_changed reach the reducer", async () => {
  const environment = installFakeStreamEnvironment();
  try {
    const encoder = new TextEncoder();
    const frames = [
      'id: 1\nevent: model_status\ndata: {"version":1,"type":"model_status","data":{"phase":"thinking","tokens":0,"elapsed_ms":15}}\n\n',
      'id: 2\nevent: tool_output\ndata: {"version":1,"type":"tool_output","data":{"id":"call-1","delta":"live out","truncated":false}}\n\n',
      'id: 3\nevent: file_changed\ndata: {"version":1,"type":"file_changed","data":{"path":"a.go","is_new":false,"is_deleted":false,"lines_added":3,"lines_removed":1,"diff":"+a","truncated":false,"original_bytes":9}}\n\n',
      'id: 4\nevent: turn_ended\ndata: {"version":1,"type":"turn_ended","data":{"status":"finished","exit_code":0}}\n\n',
    ].join("");
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode(frames));
        controller.close();
      },
    });
    globalThis.fetch = (async () => ({ status: 200, ok: true, body })) as unknown as typeof fetch;
    const client = new ApiClient();
    const received: { type: string; data: unknown }[] = [];
    let closed = false;
    client.openEvents(
      { turn: "turn-1" },
      {
        onEvent: (frame) => {
          received.push({ type: frame.type, data: frame.data });
        },
        onError: () => undefined,
        onClosed: () => {
          closed = true;
        },
      },
    );
    await waitFor(() => closed, "terminal frame close");
    assert.deepEqual(
      received.map((frame) => frame.type),
      ["model_status", "tool_output", "file_changed", "turn_ended"],
    );
    assert.deepEqual((received[0]?.data as Record<string, unknown>)["phase"], "thinking");
    assert.equal((received[1]?.data as Record<string, unknown>)["delta"], "live out");
    assert.equal((received[2]?.data as Record<string, unknown>)["lines_added"], 3);
  } finally {
    environment.restore();
  }
});

// ---------------------------------------------------------------------------
// WEB-22 R4 / R5 / R9 / R11.
// ---------------------------------------------------------------------------

test("R5 WorkspacePicker renders breadcrumb, Miller columns, hidden toggle and new folder", () => {
  const html = renderToString(
    React.createElement(WorkspacePicker, {
      initialHome: "/tmp/u",
      initialColumns: ["/tmp/u/shop"],
      initialEntries: [
        { name: "src", path: "/tmp/u/shop/src" },
        { name: "docs", path: "/tmp/u/shop/docs" },
      ],
      initialPath: "/tmp/u/shop",
      fsList: async () => ({ path: "/tmp/u/shop", entries: [] }),
      fsMkdir: async () => ({ path: "/tmp/u/shop/new" }),
      onCancel: () => undefined,
      onOpen: () => undefined,
    } as never),
  );
  assert.match(html, /Select workspace directory/);
  assert.match(html, /ws-breadcrumb/);
  assert.match(html, />Home</);
  assert.match(html, />shop</);
  assert.match(html, /Show hidden files/);
  assert.match(html, /ws-miller/);
  assert.match(html, />src</);
  assert.match(html, />docs</);
  assert.match(html, /New folder/);
  assert.match(html, /Create folder/);
  assert.match(html, />Cancel</);
  assert.match(html, />Open</);
});

test("R11 the picker page has no client palette table: settings theme options come from bootstrap", () => {
  const themes = readThemes([
    { name: "amber", label: "Amber", colors: { background: "#0a0d12", accent: "#f5b301" } },
    { name: "jade", label: "Jade", colors: { background: "#06110b", accent: "#43e08a" } },
  ]);
  assert.equal(themes.length, 2);
  assert.deepEqual(
    themes.map((theme) => theme.label),
    ["Amber", "Jade"],
  );
});

test("R4 the live chat renders activity, plan and answer in chronological order", () => {
  let state = createLiveState(NOW);
  const frames = [
    { type: "turn_started", data: { session: "s1" } },
    { type: "tool_started", data: { id: "call-1", tool: "read_file", summary: "READ_FIRST" } },
    { type: "tool_finished", data: { id: "call-1", ok: true, duration_ns: 1 } },
    { type: "plan_shown", data: { plan: { summary: "PLAN_MARKER", steps: [], files: [], commands: [] } } },
    { type: "tool_started", data: { id: "call-2", tool: "run_shell", summary: "TOOL_SECOND" } },
    { type: "tool_finished", data: { id: "call-2", ok: true, duration_ns: 1 } },
    { type: "text_delta", data: { text: "ANSWER_MARKER" } },
  ];
  frames.forEach((frame, index) => {
    state = reduceLive(state, { ...frame, id: String(index) }, { now: NOW + index * 1000 });
  });
  const html = renderChat({
    turnActive: true,
    live: state,
    activity: [
      { id: "call-1", tool: "read_file", summary: "READ_FIRST", status: "ok", meta: null, durationNs: 1, reason: null, inPlan: false },
      { id: "call-2", tool: "run_shell", summary: "TOOL_SECOND", status: "ok", meta: null, durationNs: 1, reason: null, inPlan: false },
    ],
  } as never);
  const work = html.indexOf('class="work');
  const toolFirst = html.indexOf("READ_FIRST");
  const plan = html.indexOf("PLAN_MARKER");
  const toolSecond = html.indexOf("TOOL_SECOND");
  const answer = html.indexOf("ANSWER_MARKER");
  assert.equal(work >= 0, true, "one work card owns the rows and cards");
  assert.equal(toolFirst > work, true);
  assert.equal(plan > work, true, "the plan card stays inside the work card");
  assert.equal(toolSecond > work, true);
  assert.equal(answer > work, true, "the answer comes after the work card");
});

// ---------------------------------------------------------------------------
// Independent-review fixes F2/F3/F5/F6/F7/F9/F12.
// ---------------------------------------------------------------------------

test("F5 ApiClient.activeTurns treats 204 and empty bodies as the idle list", async () => {
  const originalFetch = globalThis.fetch;
  try {
    let call = 0;
    const responses = [
      new Response(null, { status: 204 }),
      new Response("", { status: 200 }),
      new Response("not json", { status: 200 }),
      new Response(JSON.stringify({ turns: [{ turn_id: "turn-1" }] }), { status: 200 }),
    ];
    globalThis.fetch = (async () => {
      const response = responses[call];
      call += 1;
      return response;
    }) as unknown as typeof fetch;
    const client = new ApiClient();
    assert.deepEqual(await client.activeTurns(), { turns: [] });
    assert.deepEqual(await client.activeTurns(), { turns: [] });
    assert.deepEqual(await client.activeTurns(), { turns: [] });
    assert.deepEqual(await client.activeTurns(), { turns: [{ turn_id: "turn-1" }] });
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("F2/F3/F9 status helpers classify unsupported endpoints and expired questions", () => {
  const unsupported = new ApiError("bad_request", "Not Found", 404);
  assert.equal(isUnsupportedEndpoint(unsupported), true);
  assert.equal(isUnsupportedEndpoint(new ApiError("bad_request", "method", 405)), true);
  assert.equal(isUnsupportedEndpoint(new ApiError("internal", "boom", 501)), true);
  assert.equal(isUnsupportedEndpoint(new ApiError("internal", "boom", 500)), false);
  assert.equal(isUnsupportedEndpoint(new Error("nope")), false);
  assert.equal(isUnsupportedEndpoint(null), false);

  assert.equal(isApprovalWriteUnsupported(new ApiError("bad_request", "invalid body", 400)), true);
  assert.equal(isApprovalWriteUnsupported(new ApiError("not_found", "not found", 404)), true);
  assert.equal(isApprovalWriteUnsupported(new ApiError("conflict", "busy", 409)), true);
  assert.equal(isApprovalWriteUnsupported(new ApiError("internal", "boom", 500)), false);
  assert.equal(isApprovalWriteUnsupported(new Error("nope")), false);

  assert.equal(isExpiredQuestionError(new ApiError("not_found", "gone", 404)), true);
  assert.equal(isExpiredQuestionError(new ApiError("bad_request", "question is not pending", 400)), true);
  assert.equal(isExpiredQuestionError(new ApiError("conflict", "turn is not active", 409)), true);
  assert.equal(isExpiredQuestionError(new ApiError("bad_request", "invalid decision", 400)), false);
  assert.equal(isExpiredQuestionError(new Error("nope")), false);
});

test("F6a the chat footer only warns when history is not saved", () => {
  const saved = renderChat({ history: "saved" });
  assert.equal(saved.includes("history saved"), false);
  const notSaved = renderChat({ history: "not-saved" });
  assert.match(notSaved, /history not saved, lost on restart/);
  assert.match(notSaved, /lost when Konsolai restarts/);
  assert.equal(saved.includes("lost on restart"), false);
});

test("F7 the composer Stop shows the stopping state", () => {
  const html = renderChat({ turnActive: true, stopping: true });
  assert.match(html, /<button[^>]*aria-label="Stopping…"[^>]*disabled=""[^>]*aria-busy="true"/);
  const idle = renderChat({ turnActive: true, stopping: false });
  assert.equal(idle.includes("Stopping…"), false);
  assert.match(idle, /<button[^>]*composer__send--stop" aria-label="Stop"[^>]*aria-busy="false"/);
});

test("F3 regenerate is disabled and explained when the server has no such routes", () => {
  const html = renderChat({ regenerateUnavailable: true });
  const buttons = html.split("<button").filter((part) => part.includes("Regenerate"));
  assert.ok(buttons.length >= 1);
  for (const button of buttons) {
    const head = button.slice(0, 900);
    assert.match(head, /disabled=""/);
    assert.match(head, /Regenerate is not available on this server/);
  }
});

test("F12 the command progress bar uses CSS classes, never an inline style", () => {
  const result = readCommandResult({
    command: "history",
    exit_code: 0,
    result: { version: 1, items: [{ version: 1, type: "progress", data: { label: "indexing", current: 2, total: 5 } }] },
  });
  const html = renderToString(React.createElement(CommandResultView, { run: commandRun({ result }) }));
  assert.equal(html.includes("style="), false, "CSP blocks the style attribute");
  assert.match(html, /result-progress__bar--25/);
  assert.match(html, /indexing/);
});

test("F6b the running rows do not repeat the model name (R7)", () => {
  const views = [runningView({ model: "qwen3-coder-30b" })];
  const html = renderToString(
    React.createElement(RunningIndicator, { views, onFocus: () => undefined, onStop: () => undefined }),
  );
  const list = renderToString(React.createElement(RunningList, { views, onFocus: () => undefined, onStop: () => undefined }));
  assert.equal(list.includes("qwen3-coder-30b"), false);
  assert.equal(html.includes("qwen3-coder-30b"), false);
  assert.match(list, /shop/);
});

// ---------------------------------------------------------------------------
// REOPEN F13: the REAL ApiClient must implement the WebClient settings names.
// ---------------------------------------------------------------------------

interface CapturedRequest {
  readonly method: string;
  readonly path: string;
  readonly body: unknown;
}

function installSettingsFetch(json: Readonly<Record<string, unknown>>): { readonly requests: CapturedRequest[]; readonly restore: () => void } {
  const originalFetch = globalThis.fetch;
  const requests: CapturedRequest[] = [];
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = typeof input === "string" ? input : String(input);
    const method = (init?.method ?? "GET").toUpperCase();
    let body: unknown = null;
    if (typeof init?.body === "string" && init.body.length > 0) {
      try {
        body = JSON.parse(init.body);
      } catch {
        body = init.body;
      }
    }
    requests.push({ method, path, body });
    if (method === "POST" && path === "/api/config/secrets") {
      return new Response(null, { status: 204 });
    }
    if (method === "DELETE") {
      return new Response(null, { status: 204 });
    }
    const payload = json[`${method} ${path}`] ?? json[path];
    if (payload === undefined) {
      return new Response(JSON.stringify({ error: { code: "not_found", message: "no fixture" } }), { status: 404 });
    }
    return new Response(JSON.stringify(payload), { status: 200, headers: { "Content-Type": "application/json" } });
  }) as unknown as typeof fetch;
  return {
    requests,
    restore: () => {
      globalThis.fetch = originalFetch;
    },
  };
}

test("F13 the real ApiClient implements every settings WebClient name and route", async () => {
  const json = {
    "GET /api/config": { sections: [{ name: "ui", keys: [{ key: "ui.theme", value: "amber", type: "select" }] }] },
    "POST /api/config": { key: "ui.theme", value: "jade", source: "file", restart_needed: false },
    "GET /api/config/secrets": { secrets: [{ name: "default", set: true }] },
    "GET /api/config/profiles": { current: "default", profiles: ["default"] },
    "POST /api/config/profiles": { current: "beta", restart_needed: true },
    "GET /api/config/models": {
      models: [{ name: "default", model: "qwen", endpoint: "https://api", remote: false, key_set: true, roles: ["main"] }],
      roles: { main: "default", fast: null },
    },
    "POST /api/config/models": { models: [] },
    "PATCH /api/config/models/default": { models: [] },
    "POST /api/config/models/default/probe": { status: "online", latency_ms: 7 },
    "GET /api/about": { version: "0.8.0", config_path: "/c", state_path: "/s", secrets_path: "/k", database_url_set: false },
  } as const;
  const capture = installSettingsFetch(json);
  try {
    const client = new ApiClient();
    // The compile-time guard turns any further interface/implementation drift
    // into a tsc error; here we also pin the runtime names the page calls.
    assert.equal(assertWebClientContract(client), client);
    for (const name of [
      "getConfig",
      "setConfig",
      "getSecrets",
      "setSecret",
      "getProfiles",
      "setProfile",
      "getModels",
      "addModel",
      "updateModel",
      "deleteModel",
      "probeModel",
      "getAbout",
    ] as const) {
      assert.equal(typeof (client as unknown as Record<string, unknown>)[name], "function", name);
    }

    await client.getConfig();
    await client.setConfig({ key: "ui.theme", value: "jade" });
    await client.getSecrets();
    await client.setSecret({ name: "default", value: "sk-secret-value" });
    await client.getProfiles();
    await client.setProfile({ name: "beta" });
    await client.getModels();
    await client.addModel({ name: "fast", model: "mini", endpoint: "" });
    await client.updateModel("default", { roles: ["main", "fast"] });
    await client.deleteModel("default");
    await client.probeModel("default");
    await client.getAbout();

    assert.deepEqual(capture.requests, [
      { method: "GET", path: "/api/config", body: null },
      { method: "POST", path: "/api/config", body: { key: "ui.theme", value: "jade" } },
      { method: "GET", path: "/api/config/secrets", body: null },
      { method: "POST", path: "/api/config/secrets", body: { name: "default", value: "sk-secret-value" } },
      { method: "GET", path: "/api/config/profiles", body: null },
      { method: "POST", path: "/api/config/profiles", body: { name: "beta" } },
      { method: "GET", path: "/api/config/models", body: null },
      { method: "POST", path: "/api/config/models", body: { name: "fast", model: "mini", endpoint: "" } },
      { method: "PATCH", path: "/api/config/models/default", body: { roles: ["main", "fast"] } },
      { method: "DELETE", path: "/api/config/models/default", body: null },
      { method: "POST", path: "/api/config/models/default/probe", body: null },
      { method: "GET", path: "/api/about", body: null },
    ]);
  } finally {
    capture.restore();
  }
});

test("F13 the settings page loads and writes through the real ApiClient", async () => {
  const capture = installSettingsFetch({
    "GET /api/config": {
      sections: [
        {
          name: "ui",
          keys: [
            { key: "ui.appearance", value: "auto", default: "auto", type: "select", description: "Appearance", source: "file", editable: true, restart_needed: false, options: ["auto", "dark", "light"] },
          ],
        },
      ],
    },
    "POST /api/config": { key: "ui.appearance", value: "dark", source: "file", restart_needed: false },
    "GET /api/config/models": {
      models: [{ name: "default", model: "qwen", endpoint: "", remote: false, key_set: true, roles: ["main"] }],
      roles: { main: "default", fast: null },
    },
    "GET /api/config/secrets": { secrets: [{ name: "default", set: true }] },
    "GET /api/config/profiles": { current: "default", profiles: ["default"] },
    "GET /api/about": { version: "0.8.0", config_path: "/c", state_path: "/s", secrets_path: "/k", database_url_set: false },
  } as never);
  try {
    const client = new ApiClient();
    const [config, models, secrets, profiles, about] = await Promise.all([
      client.getConfig(),
      client.getModels(),
      client.getSecrets(),
      client.getProfiles(),
      client.getAbout(),
    ]);
    const html = renderToString(
      React.createElement(SettingsPage, {
        bootstrap: BOOTSTRAP,
        themes: [],
        appearanceOptions: ["auto", "dark", "light"],
        themeName: "amber",
        appearance: "auto",
        config: readConfigResponse(config),
        configLoading: false,
        configError: null,
        savingKey: null,
        models: readConfigModels(models),
        modelBusy: null,
        modelProbe: {},
        secrets: readSecrets(secrets),
        profiles: readProfiles(profiles),
        about: readAbout(about),
        section: "config",
        onSection: () => undefined,
        onClose: () => undefined,
        onSaveConfig: () => undefined,
        onApplyTheme: () => undefined,
        onApplyAppearance: () => undefined,
        onSaveSecret: () => undefined,
        onSwitchProfile: () => undefined,
        onProbeModel: () => undefined,
        onDeleteModel: () => undefined,
        onSaveModel: () => undefined,
        onAddModel: () => undefined,
      } as never),
    );
    assert.match(html, /ui\.appearance/);
    assert.match(html, /appearance/);
    // A settings write through the real client hits the documented route/body.
    await client.setConfig({ key: "ui.appearance", value: "dark" });
    const write = capture.requests.find((request) => request.method === "POST" && request.path === "/api/config");
    assert.deepEqual(write?.body, { key: "ui.appearance", value: "dark" });
    // Secret values are only ever sent, never present in the read contracts.
    assert.equal(String(secrets).includes("sk-"), false);
  } finally {
    capture.restore();
  }
});

// --- WEB-23: the error card names the view that crashed ---------------------
test("ErrorCard keeps the message and names the crashed view", () => {
  const html = renderToString(
    React.createElement(ErrorCard, {
      message: "Minified React error #310",
      label: "The conversation view",
      component: "ChatView",
    }),
  );
  assert.match(html, /The conversation view could not be shown/);
  assert.match(html, /Minified React error #310/);
  assert.match(html, /Crashed in(?: <!-- -->| )?ChatView/);
});

test("ErrorCard omits the crashed-view line when the component is unknown", () => {
  const html = renderToString(React.createElement(ErrorCard, { message: "boom" }));
  assert.doesNotMatch(html, /Crashed in/);
});

// ---------------------------------------------------------------------------
// WEB-24 F1/F6/F7/F8/F10 shell tests.
// ---------------------------------------------------------------------------

test("WEB-24 F8 Don't ask hides auto-answered cards and the plan, never-auto kinds stay", () => {
  const outside = { ...QUESTION, kind: "outside_plan" as never, choices: [{ label: "Approve", decision: "approve" }, { label: "Reject", decision: "reject" }] } as never;
  const ask = renderChat({ approvalMode: "ask", question: outside });
  assert.match(ask, /card--question/);
  const allSafe = renderChat({ approvalMode: "all_safe", question: outside });
  assert.equal(allSafe.includes("card--question"), false);
  for (const kind of ["sensitive_write", "run_written_file", "remote_confirm", "mcp_private", "host_command", "keep_files"]) {
    const card = renderChat({ approvalMode: "all_safe", question: { ...outside, kind } as never });
    assert.match(card, /card--question/, kind);
  }
  // The plan card/approved line is not painted under all_safe (core auto-answers).
  const plan = { summary: "Plan marker", steps: [], files: [], commands: [] } as never;
  const askPlan = renderChat({ approvalMode: "ask", plan });
  assert.match(askPlan, /<section class="plan"[\s\S]*Plan marker/);
  const safePlan = renderChat({ approvalMode: "all_safe", plan });
  assert.equal(safePlan.includes('class="plan"') || safePlan.includes("Plan marker"), false);
  assert.match(renderRunningChat({ approvalMode: "ask", plan, planApproved: true }), /card--plan-approved/);
  assert.equal(renderRunningChat({ approvalMode: "all_safe", plan, planApproved: true }).includes("card--plan-approved"), false);
  // And the answered card for an auto-answered kind is suppressed too.
  const answeredOutside = { question: outside, label: "Approve" } as never;
  const safeAnswered = renderRunningChat({ approvalMode: "all_safe", answeredQuestion: answeredOutside });
  assert.equal(safeAnswered.includes("answered-line"), false);
  assert.match(renderRunningChat({ approvalMode: "ask", answeredQuestion: answeredOutside }), /class="answered-line"/);
});

test("WEB-24 F1 both running controls drive one Details panel", () => {
  const views = [runningView()];
  const topped = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      runningViews: views,
      panelOpen: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onTogglePanel: () => undefined,
    }),
  );
  assert.match(topped, /running-indicator__toggle/);
  assert.match(topped, /aria-expanded="false"/);
  assert.match(topped, /aria-controls="details-panel"/);
  const toppedOpen = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      runningViews: views,
      panelOpen: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onTogglePanel: () => undefined,
    }),
  );
  assert.match(toppedOpen, /aria-expanded="true"/);
  const sidebarHtml = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [],
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
      runningViews: views,
      runningPanelOpen: false,
      onToggleRunningPanel: () => undefined,
    } as never),
  );
  assert.match(sidebarHtml, /class="sb-now__details"/);
  assert.match(sidebarHtml, /aria-expanded="false"/);
  assert.match(sidebarHtml, /aria-controls="details-panel"/);
  assert.equal(sidebarHtml.includes("running-list"), false, "no second bottom-left running panel");
  const panel = renderToString(
    React.createElement(RightPanel, {
      open: true,
      plan: null,
      live: createLiveState(NOW),
      views,
      onFocus: () => undefined,
      onStop: () => undefined,
      onClose: () => undefined,
    }),
  );
  assert.equal((panel.match(/id="details-panel"/g) ?? []).length, 1);
  assert.equal(
    renderToString(React.createElement(RightPanel, { open: false, plan: null, live: createLiveState(NOW), views, onFocus: () => undefined, onStop: () => undefined, onClose: () => undefined })),
    "",
  );
});

test("WEB-24 F6 a new session row and title appear immediately", () => {
  const demoWorkspace = ["", "home", "u", "shop"].join("/");
  const optimistic = { id: "optimistic:new-session", title: "Fix the retry first", workspace: demoWorkspace };
  const projects = mergeOptimisticSession([], optimistic);
  const sidebarHtml = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects,
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
    } as never),
  );
  assert.match(sidebarHtml, /Fix the retry first/);
  const top = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: null,
      titleOverride: "Fix the retry first",
      tab: "chat",
      turnActive: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    }),
  );
  assert.match(top, /<h1>Fix the retry first<\/h1>/);
});

test("WEB-24 F7 the sidebar close and the menu button are always rendered", () => {
  const sidebarHtml = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [],
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
    } as never),
  );
  assert.match(sidebarHtml, /aria-label="Close sessions"/);
  const top = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    }),
  );
  assert.match(top, /aria-label="Open sessions"/);
});

test("WEB-24 F10 Settings is discoverable in the sidebar and the top-bar menu", () => {
  const sidebarHtml = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [],
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
      onOpenSettings: () => undefined,
    } as never),
  );
  assert.match(sidebarHtml, /<button type="button"[^>]*aria-label="Settings" title="Settings"/);
  const closed = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      menuOpen: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onToggleMenu: () => undefined,
      onCloseMenu: () => undefined,
      onOpenSettings: () => undefined,
    }),
  );
  assert.match(closed, /aria-haspopup="menu"/);
  assert.match(closed, /aria-expanded="false"/);
  assert.equal(closed.includes('role="menu"'), false);
  const open = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      menuOpen: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      onToggleMenu: () => undefined,
      onCloseMenu: () => undefined,
      onOpenSettings: () => undefined,
    }),
  );
  assert.match(open, /role="menu"/);
  assert.match(open, /role="menuitem"/);
  assert.match(open, /(<!-- -->)?Settings<\/button>/);
  assert.match(open, /aria-expanded="true"/);
  assert.match(open, /aria-haspopup="menu"/);
});

// ---------------------------------------------------------------------------
// WEB-24 F12: finish summary and the stored Turn summary card.
// ---------------------------------------------------------------------------

const FINISH_CALL = {
  id: "call-finish",
  type: "function" as const,
  function: { name: "finish", arguments: "{}" },
};

/** The Track F shape: user … assistant(tool_calls finish) → finish tool reply → final assistant answer. */
function completedTurnSession(summaryText: string, html: string | null = null): SessionDetail {
  return {
    ...SESSION,
    messages: [
      ...SESSION.messages,
      {
        seq: 90,
        role: "assistant",
        content: "",
        html: null,
        tool_calls: [FINISH_CALL],
        tool_call_id: null,
        cwd: null,
      },
      { seq: 91, role: "tool", content: summaryText, html: null, tool_calls: null, tool_call_id: "call-finish", cwd: null },
      {
        seq: 92,
        role: "assistant",
        content: summaryText,
        html: html ?? `<p>${summaryText}</p>`,
        tool_calls: null,
        tool_call_id: null,
        cwd: null,
      },
    ],
  } as SessionDetail;
}

function interruptedTurnSession(): SessionDetail {
  return {
    ...SESSION,
    status: "failed" as never,
    messages: [
      ...SESSION.messages,
      {
        seq: 90,
        role: "assistant",
        content: "",
        html: null,
        tool_calls: [FINISH_CALL],
        tool_call_id: null,
        cwd: null,
      },
      {
        seq: 91,
        role: "tool",
        content: "turn ended before the finish call was executed",
        html: null,
        tool_calls: null,
        tool_call_id: "call-finish",
        cwd: null,
      },
    ],
  } as SessionDetail;
}

test("F12 the completed turn shows the finish summary exactly once and never the synthetic marker", () => {
  const summary = "# Done\n\nAll **good**: `go test ./...` passes.";
  const messages = displayMessagesFor(completedTurnSession(summary), null);
  // The finish tool reply is the pairing copy: it is not a visible row.
  assert.equal(messages.some((message) => message.role === "summary"), false);
  assert.equal(messages.some((message) => message.content === summary && message.role === "tool"), false);
  // The final stored assistant message carries the summary.
  const final = messages.find((message) => message.content === summary);
  assert.equal(final?.role, "assistant");
  const html = renderChat({ session: completedTurnSession(summary), messages });
  assert.equal(html.split(summary).length - 1, 1, "the answer appears exactly once");
  assert.equal(html.includes("not executed: turn ended"), false);
  // WEB-33: there is no ✓ summary row anymore.
  assert.doesNotMatch(html, /tool-line__tool">summary</);
  // No Show-more collapse is appended for the final assistant answer.
  assert.equal(html.includes("Show more"), false);
});

test("F12 the interrupted turn suppresses the interrupted reply row but keeps the reason", () => {
  const session = interruptedTurnSession();
  const messages = displayMessagesFor(session, null);
  assert.equal(messages.some((message) => message.content.includes("turn ended before the finish call was executed")), false);
  const html = renderChat({
    messages,
    outcome: { status: "failed", exitCode: 1, reason: "the provider stopped" },
  });
  assert.equal(html.includes("turn ended before the finish call was executed"), false);
  assert.match(html, /failed/);
  assert.match(html, /the provider stopped/);
});

test("WEB-31 the specific exit-5 reason is the chat and footer reason", () => {
  const reason = "checks failed: go test ./... (exit 1)";
  const html = renderChat({
    messages: displayMessagesFor(completedTurnSession("done"), null),
    outcome: { status: "failed", exitCode: 5, reason },
  });
  // The same turn_ended reason drives the chat notice/footer badge text.
  assert.ok(html.includes(reason), "the specific reason is not rendered");
  assert.match(html, /checks failed: go test \.\/\.\.\. \(exit 1\)/);
});

test("F12 an 8 KiB+ finish summary is rendered in full, never truncated", () => {
  const body = Array.from({ length: 400 }, (_, index) => `- item ${index} with **bold** and \`code\``).join("\n");
  const summary = `# Turn summary\n\n${body}`;
  assert.ok(summary.length > 8192, `summary is ${summary.length} bytes`);
  const messages = displayMessagesFor(completedTurnSession(summary, `<div class="markdown"><p>${summary.slice(0, 50)}…</p></div>`), null);
  // The store has the whole content even if the fake html is a preview.
  const final = messages.filter((message) => message.role === "assistant").pop();
  assert.equal(final?.content, summary);
  assert.ok(final !== undefined && final.content.length > 8192);
  const html = renderChat({ messages });
  assert.equal(html.includes("Show more"), false);
});

// 0.7.1 A7: the run summary is covered on a real session by render_v071 (files table and commands).
test("WEB-24 F11 the ding switch is in Settings and the logo reflects attention", () => {
  const settingsProps = {
    bootstrap: BOOTSTRAP,
    themes: [],
    appearanceOptions: ["auto"],
    themeName: "amber",
    appearance: "auto",
    config: null,
    configLoading: false,
    configError: null,
    savingKey: null,
    models: null,
    modelBusy: null,
    modelProbe: {},
    secrets: null,
    profiles: null,
    about: null,
    section: "notifications",
    onSection: () => undefined,
    onClose: () => undefined,
    onSaveConfig: () => undefined,
    onApplyTheme: () => undefined,
    onApplyAppearance: () => undefined,
    onSaveSecret: () => undefined,
    onSwitchProfile: () => undefined,
    onProbeModel: () => undefined,
    onDeleteModel: () => undefined,
    onSaveModel: () => undefined,
    onAddModel: () => undefined,
    dingEnabled: true,
    onToggleDing: () => undefined,
  };
  const settingsHtml = renderToString(React.createElement(SettingsPage, settingsProps as never));
  assert.match(settingsHtml, /Notifications/);
  assert.match(settingsHtml, /Play a short sound when a question needs you/);
  assert.match(settingsHtml, /stored in this browser only/);
  assert.equal((settingsHtml.match(/type="checkbox"/g) ?? []).length >= 1, true);
  const forcedOff = renderToString(
    React.createElement(SettingsPage, { ...settingsProps, dingEnabled: false } as never),
  );
  assert.match(forcedOff, /type="checkbox"(?! checked)/);
  for (const tone of ["question", "error", "working"] as const) {
    const sidebarHtml = renderToString(
      React.createElement(Sidebar, {
        bootstrap: BOOTSTRAP,
        projects: [],
        selectedId: null,
        search: "",
        onSearch: () => undefined,
        onSelect: () => undefined,
        onNewSession: () => undefined,
        onClose: () => undefined,
        attentionTone: tone,
      } as never),
    );
    assert.match(sidebarHtml, new RegExp(`brand-mark--${tone}`));
    assert.match(sidebarHtml, new RegExp(`data-attention="${tone}"`));
  }
});

test("WEB-24 F2/F3 the picker breadcrumb matches the columns and fits the dialog", () => {
  const demoHome = ["", "home", "demo"].join("/");
  const demoShop = `${demoHome}/shop`;
  const html = renderToString(
    React.createElement(WorkspacePicker, {
      initialHome: demoHome,
      initialPath: demoShop,
      initialColumns: [demoHome, demoShop],
      initialEntries: [{ name: "docs", path: `${demoShop}/docs` }],
      fsList: async () => ({ path: demoShop, entries: [] }),
      fsMkdir: async () => ({ path: `${demoShop}/new` }),
      fsWorkspace: async () => ({ path: demoShop, allowed: true }),
      onCancel: () => undefined,
      onOpen: () => undefined,
    } as never),
  );
  // Breadcrumb is Home > shop (built from the absolute path, not a stale label)
  // and its last crumb is the current column.
  assert.match(html, />Home</);
  assert.match(html, />shop</);
  assert.match(html, /ws-breadcrumb__crumb--current[^>]*>shop</);
  assert.match(html, /ws-miller/);
  assert.match(html, /ws-column/);
  assert.match(html, />Open</);
  assert.match(html, />Cancel</);
  // Root browsing is reachable through the breadcrumb button and rows keep
  // the documented actions.
  assert.match(html, /ws-breadcrumb__crumb/);
});

test("WEB-27 P6 the sidebar renders project labels, nesting, collapse and drag handles", () => {
  const home = ["", "home", "demo"].join("/");
  const alpha = `${home}/alpha`;
  const beta = `${home}/beta`;
  const html = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [
        {
          id: alpha,
          name: "alpha",
          workspace: alpha,
          label: "Alpha shop",
          sessions: [{ id: "s1", title: "Fix", status: "finished", age_ms: 10, updated_at: null }],
        },
        {
          id: beta,
          name: "beta",
          workspace: beta,
          depth: 1,
          hidden: true,
          sessions: [{ id: "s2", title: "Nested", status: "finished", age_ms: 10, updated_at: null }],
        },
      ],
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
      onRenameProject: () => undefined,
      onMoveProject: () => undefined,
      collapsedProjects: new Set<string>(),
      onToggleProject: () => undefined,
    } as never),
  );
  assert.match(html, /Alpha shop/);
  assert.match(html, /project--nested/);
  assert.match(html, /aria-level="2"/);
  assert.match(html, /draggable="true"/);
  assert.match(html, /aria-expanded="true"/);
  assert.match(html, /aria-label="Collapse project Alpha shop"/);
  assert.equal(html.includes("Collapse all"), false);
  assert.equal(html.includes("Expand all"), false);
  assert.match(html, /Nested/);
  assert.equal(html.includes("Show hidden projects"), false);
  assert.equal(html.includes("Hide project"), false);
  assert.match(html, /aria-label="Rename project Alpha shop"/);
  assert.match(html, /title="Drag to reorder; Alt\+drop to nest one level"/);
});

// ---------------------------------------------------------------------------
// WEB-25 G3: Trajectory page (lanes, filters, rows, detail tabs).
// ---------------------------------------------------------------------------

const G3_TIMING = {
  started_at: NOW_ISO,
  duration_ms: 2000,
  first_token_ms: 400,
  generation_ms: 1600,
  throughput_tps: 25,
};

const G3_EVENTS: readonly TrajectoryEvent[] = [
  {
    id: "u1",
    kind: "USER",
    lane: "input",
    summary: "Fix the retry",
    detail: "why it fails",
    start: NOW_ISO,
    duration_ms: 0,
    tokens: 5,
    result: null,
    turn: 1,
    step: 0,
  },
  {
    id: "m1",
    kind: "ASSISTANT",
    lane: "model",
    summary: "model call",
    detail: null,
    start: NOW_ISO,
    duration_ms: 2000,
    tokens: { prompt: 100, completion: 40, reasoning: 10 },
    result: null,
    turn: 1,
    step: 1,
    timing: G3_TIMING,
    reasoning: "thinking hard",
    tool_calls: [{ id: "call-1", name: "read_file", arguments: '{"path":"a.go"}' }],
    result_preview: "read a.go",
  },
  {
    id: "t1",
    kind: "TOOL",
    lane: "tools",
    summary: "read_file a.go",
    detail: "payload arguments here",
    start: NOW_ISO,
    duration_ms: 50,
    tokens: 3,
    result: "file content",
    result_preview: "preview file",
    schema: "read_file",
    turn: 1,
    step: 2,
  },
  {
    id: "t2",
    kind: "TOOL",
    lane: "tools",
    summary: "missing data",
    detail: null,
    start: null,
    duration_ms: null,
    tokens: null,
    result: null,
    turn: null,
    step: null,
  },
];

test("G3 the trajectory page renders lanes, zoom, rows, Turn · Step and previews", () => {
  const html = renderTrajectory({ trajectory: { events: G3_EVENTS } } as never);
  assert.match(html, />Input</);
  assert.match(html, />Model</);
  assert.match(html, />Tools</);
  assert.match(html, /1(<!-- -->)?×/);
  assert.match(html, /2(<!-- -->)?×/);
  assert.match(html, /4(<!-- -->)?×/);
  assert.match(html, /Trajectory filters/);
  assert.match(html, /Turn 1 · Step 1/);
  assert.match(html, /read a\.go/);
  assert.match(html, /preview file/);
  assert.match(html, /MODEL/);
  assert.match(html, /event-row--selected/);
});

test("G3 filters compose, search matches payloads and the empty state appears", () => {
  const search = renderTrajectory({
    trajectory: { events: G3_EVENTS },
    initialFilters: { ...{} as never, minDurationMs: 0, turn: null, calls: "all", subcallsOnly: false, search: "read_file" },
  } as never);
  assert.match(search, /read_file a\.go/);
  assert.equal(search.includes('event-row__summary">Fix the retry</'), false);
  const none = renderTrajectory({
    trajectory: { events: G3_EVENTS },
    initialFilters: { minDurationMs: 0, turn: null, calls: "all", subcallsOnly: false, search: "nothing-matches" },
  } as never);
  assert.match(none, /No events match these filters/);
  const slow = renderTrajectory({
    trajectory: { events: G3_EVENTS },
    initialFilters: { minDurationMs: 1000, turn: null, calls: "model", subcallsOnly: false, search: "" },
  } as never);
  assert.match(slow, /model call/);
  assert.equal(slow.includes('event-row__summary">Fix the retry</'), false);
  const turn2 = renderTrajectory({
    trajectory: { events: G3_EVENTS },
    initialFilters: { minDurationMs: 0, turn: 2, calls: "all", subcallsOnly: false, search: "" },
  } as never);
  assert.match(turn2, /No events match these filters/);
  const subcalls = renderTrajectory({
    trajectory: { events: G3_EVENTS },
    initialFilters: { minDurationMs: 0, turn: null, calls: "all", subcallsOnly: true, search: "" },
  } as never);
  assert.match(subcalls, /read_file a\.go/);
  assert.equal(subcalls.includes('event-row__summary">Fix the retry</'), false);
});

test("v0.8.1 a model step with two 429 waits shows them collapsed; a normal step shows none", () => {
  const limited: TrajectoryEvent = {
    ...G3_EVENTS[1]!,
    id: "m429",
    timing: { ...G3_TIMING, rate_limit_wait_ms: 5003 },
    rate_limits: [
      { attempt: 1, retry_after_s: 2, waited_ms: 2001 },
      { attempt: 2, retry_after_s: 3, waited_ms: 3002 },
    ],
  };
  const events = [...G3_EVENTS, limited];
  for (const tab of ["summary", "timing", "raw"]) {
    const html = renderTrajectory({ trajectory: { events }, initialSelectedId: "m429", initialTab: tab } as never);
    assert.match(html, /<details class="inspector__section inspector__rate-limits"/);
    assert.equal(html.includes("<details open"), false, "the spans start collapsed");
    assert.match(html, /Rate limited: <!-- -->2<!-- --> <!-- -->waits/);
    assert.equal((html.match(/class="inspector__rate-limit"/g) ?? []).length, 2);
    assert.match(html, /429 · attempt 2 · Retry-After 3 s/);
  }
  const timing = renderTrajectory({ trajectory: { events }, initialSelectedId: "m429", initialTab: "timing" } as never);
  assert.match(timing, /Rate limit wait/);
  for (const tab of ["summary", "timing", "raw"]) {
    const normal = renderTrajectory({ trajectory: { events }, initialSelectedId: "m1", initialTab: tab } as never);
    assert.equal(normal.includes("inspector__rate-limits"), false);
    assert.equal(normal.includes("Rate limit wait"), false);
  }
});

test("G3 tool detail tabs show Payload, Result, Schema, Timing and not-recorded values", () => {
  const base = { trajectory: { events: G3_EVENTS }, initialSelectedId: "t1" } as never;
  const payload = renderTrajectory({ ...base, initialTab: "payload" } as never);
  assert.match(payload, /Payload/);
  assert.match(payload, /payload arguments here/);
  const result = renderTrajectory({ ...base, initialTab: "result" } as never);
  assert.match(result, /preview file/);
  assert.match(result, /file content/);
  const schema = renderTrajectory({ ...base, initialTab: "schema" } as never);
  assert.match(schema, /read_file/);
  const timing = renderTrajectory({ ...base, initialTab: "timing" } as never);
  assert.match(timing, /Request timing/);
  assert.match(timing, /Started/);
  assert.match(timing, /Total duration/);
  assert.match(timing, /not recorded/);
});

test("G3 model detail tabs show Preview, Raw thinking, tool calls, timing and tokens", () => {
  const base = { trajectory: { events: G3_EVENTS }, initialSelectedId: "m1" } as never;
  const preview = renderTrajectory({ ...base, initialTab: "preview" } as never);
  assert.match(preview, /model call/);
  assert.match(preview, /read_file/);
  assert.match(preview, /a\.go/);
  const raw = renderTrajectory({ ...base, initialTab: "raw" } as never);
  assert.match(raw, /Reasoning \/ thinking/);
  assert.match(raw, /thinking hard/);
  assert.match(raw, /Tool-call blocks/);
  assert.match(raw, /Request timing/);
  assert.match(raw, /Time to first token/);
  assert.match(raw, /25 tok\/s/);
  assert.match(raw, /Prompt tokens/);
  assert.match(raw, /100/);
  assert.match(raw, /Tokens/);
  const summary = renderTrajectory({ ...base, initialTab: "summary" } as never);
  assert.match(summary, /model call/);
});

test("G3 partial/null data renders not recorded and live model_call rows appear", () => {
  const missing = renderTrajectory({
    trajectory: { events: G3_EVENTS },
    initialSelectedId: "t2",
    initialTab: "summary",
  } as never);
  assert.match(missing, /not recorded/);
  assert.match(missing, /Turn not recorded · Step not recorded/);
  let state = createLiveState(NOW);
  state = reduceLive(state, { id: "1", type: "turn_started", data: { session: "s1" } }, { now: NOW });
  state = reduceLive(
    state,
    {
      id: "2",
      type: "model_call",
      data: {
        model: "main",
        started_at: NOW_ISO,
        duration_ms: 1200,
        first_token_ms: 300,
        generation_ms: 900,
        prompt_tokens: 10,
        completion_tokens: 20,
        reasoning_tokens: 5,
        reasoning: "live-thinking",
        tool_calls: [{ id: "c1", name: "read_file", arguments: "{}" }],
      },
    },
    { now: NOW + 1200 },
  );
  const live = renderTrajectory({ trajectory: { events: state.trajectory }, live: true, now: NOW + 2000, initialSelectedId: "live-model-call-1", initialTab: "raw" } as never);
  assert.match(live, /main call/);
  assert.match(live, /live-thinking/);
  assert.match(live, /MODEL/);
  assert.match(live, /tag--live/);
});

// ---------------------------------------------------------------------------
// WEB-32 A2/A1: readable answer blocks, markdown safety and file links.
// ---------------------------------------------------------------------------

test("WEB-32 A2 markdown blocks label the language and offer wrap + copy", () => {
  const html = MarkdownBlock({
    html: '<p>See <code>src/x.ts:42</code>.</p><pre><code class="language-go">package main</code></pre>',
    workspaceRoot: "/tmp/work",
    onOpenFile: () => undefined,
  } as never);
  const rendered = renderToString(html as never);
  assert.match(rendered, /code-block__lang/);
  assert.match(rendered, />go</);
  assert.match(rendered, /aria-label="Toggle code wrapping"|>Wrap</);
  assert.match(rendered, /Copy/);
  assert.match(rendered, /class="file-link"/);
  assert.match(rendered, /data-file-path="src\/x\.ts"/);
  assert.match(rendered, /data-line-start="42"/);
});

test("WEB-32 A2 hostile answer markup renders safely", () => {
  const rendered = renderToString(
    MarkdownBlock({
      html:
        '<script>alert(1)</script><h1>Hot</h1><a href="javascript:alert(2)">bad</a>' +
        '<a href="https://example.com/x">ext</a><table><tr><td>cell</td></tr></table>',
      workspaceRoot: "/tmp/work",
    } as never),
  );
  assert.doesNotMatch(rendered, /<script/);
  assert.doesNotMatch(rendered, /javascript:/i);
  assert.doesNotMatch(rendered, /<h1/);
  assert.match(rendered, /<h3>Hot<\/h3>/);
  assert.match(rendered, /target="_blank"/);
  assert.match(rendered, /rel="noopener noreferrer"/);
  assert.match(rendered, /table-scroll/);
});

// ---------------------------------------------------------------------------
// WEB-32 A1: the readable work card, answer block and footer.
// ---------------------------------------------------------------------------

// 0.7.1: the server shape: one seq for messages, actions and file changes,
// actions carry their target and call id, the turn has its own stats.
const WORK_USER = { seq: 1, role: "user", content: "Why does the retry fire twice?", html: null, tool_calls: null, tool_call_id: null, cwd: null };
const WORK_ANSWER = {
  seq: 9,
  role: "assistant",
  content: "The timer is armed before the outcome is recorded.",
  html: "<p>The timer is armed before the outcome is recorded.</p>",
  tool_calls: null,
  tool_call_id: null,
  cwd: null,
};
const WORK_SESSION = {
  ...SESSION,
  messages: [WORK_USER, WORK_ANSWER],
  actions: [
    { seq: 3, call_id: "call_1", tool: "read_file", kind: "readonly", decision: "auto", is_error: false, duration_ms: 20, output: "package x", command: "src/main.ts", target: "src/main.ts", path: "src/main.ts", started_at: NOW_ISO },
    { seq: 5, call_id: "call_2", tool: "run_shell", kind: "readonly", decision: "auto", is_error: false, duration_ms: 120, output: "exit_code: 0\nok\n", command: "go test ./...", target: "go test ./...", path: "", exit_code: 0, started_at: NOW_ISO },
    { seq: 7, call_id: "call_3", tool: "write_file", kind: "mutating", decision: "auto", is_error: false, duration_ms: 30, output: "wrote src/new.ts", command: "src/new.ts", target: "src/new.ts", path: "src/new.ts", started_at: NOW_ISO },
  ],
  file_changes: [{ seq: 8, path: "src/new.ts", existed: false, added: 2, removed: 0, is_new: true, is_deleted: false, diff: "+a\n+b\n" }],
  turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 2000, prompt_tokens: 1200, completion_tokens: 300, model_calls: 3, model: "qwen3-coder-30b", actions: 3, files_changed: 1 }],
} as unknown as SessionDetail;

function workRows(session: SessionDetail): string {
  const [turn] = buildConversation({ session, turnActive: false, now: NOW });
  if (turn === undefined) {
    return "";
  }
  return renderToString(
    React.createElement(WorkCard, { view: turn.work, files: turn.files, commands: turn.commands, notes: [], defaultOpen: true }),
  );
}

function workProps(overrides: Partial<ChatViewProps> = {}): ChatViewProps {
  return chatProps({
    session: WORK_SESSION,
    outcome: { status: "finished", exitCode: 0 },
    turnSummary: {
      files: [{ path: "src/new.ts", added: 2, removed: 0, isNew: true, isDeleted: false }],
      commands: [],
      tests: [],
      durationMs: 2000,
      promptTokens: 1200,
      completionTokens: 300,
      totalTokens: 1500,
      hasData: true,
    },
    stats: { steps: 3, rejects: 0, outside_plan: 0, max_step_ns: 0, prompt_tokens: 1200, completion_tokens: 300 },
    ...overrides,
  } as never);
}

test("WEB-32 A1 the stored turn renders one work card with verbs and no raw JSON", () => {
  const html = renderToString(React.createElement(ChatView, workProps()));
  assert.equal((html.match(/class="work work--/g) ?? []).length, 1);
  assert.match(html, /Worked for 2\.0s · 3 actions · 1 file · 1 command/);
  assert.match(html, /work-chip--ok/);
  const rows = workRows(WORK_SESSION);
  assert.match(rows, /work-row--read/);
  assert.match(rows, /work-row--run/);
  assert.match(rows, />Read</);
  assert.match(rows, />Ran</);
  assert.match(rows, />Created</);
  assert.match(rows, /go test \.\/\.\.\./);
  // B5: raw tool arguments never reach the page.
  assert.doesNotMatch(html + rows, /\{"cmd"/);
});

test("WEB-32 B5 a raw JSON command on an action is shown as its display command", () => {
  // A legacy row: no target, the command column holds the raw call.
  const session = {
    ...WORK_SESSION,
    actions: [
      { seq: 3, tool: "run_shell", kind: "run", decision: "allow", is_error: false, duration_ms: 5, output: "", command: 'run_shell {"cmd":"ls -la","timeout_ms":30000}' },
    ],
  } as unknown as SessionDetail;
  const html = renderToString(React.createElement(ChatView, workProps({ session } as never))) + workRows(session);
  assert.match(html, /ls -la/);
  assert.doesNotMatch(html, /\{"cmd"/);
  assert.doesNotMatch(html, /timeout_ms/);
});

test("WEB-32 A1 the running work card is expanded with one line per action", () => {
  const activity = Array.from({ length: 6 }, (_, index) => ({
    id: `a${index}`,
    tool: index % 2 === 0 ? "run_shell" : "read_file",
    summary: index === 5 ? "go build ./..." : `cmd ${index}`,
    status: "ok",
    meta: null,
    durationNs: 1_000_000,
    reason: null,
    inPlan: false,
  }));
  const html = renderToString(
    React.createElement(
      ChatView,
      chatProps({ activity, turnActive: true, busyLabel: "go build ./...", outcome: null, liveCounts: { messages: 2, actions: 6 } } as never),
    ),
  );
  assert.match(html, /Working for/);
  assert.match(html, /go build \.\/\.\.\./);
  assert.match(html, /<section class="work work--running"/);
  assert.match(html, /work-chip work-chip--running">running</);
  assert.match(html, /6 actions/);
  // Every action keeps its line while the turn runs, in the order of the calls.
  const start = html.indexOf("work__row-list");
  const end = html.indexOf("</ul>", start);
  const rowsHtml = html.slice(start, end < 0 ? html.length : end);
  assert.deepEqual([...rowsHtml.matchAll(/work-row__target">([^<]*)</g)].map((match) => match[1]), ["cmd 0", "cmd 1", "cmd 2", "cmd 3", "cmd 4", "go build ./..."]);
  assert.equal((rowsHtml.match(/<li>/g) ?? []).length, 6);
});

test("WEB-32 A1 a failed turn shows the reason first in the answer and the failed chip", () => {
  const html = renderToString(
    React.createElement(
      ChatView,
      chatProps({
        session: WORK_SESSION,
        outcome: { status: "failed", exitCode: 2, reason: "the build failed on main.go" },
        turnSummary: null,
      } as never),
    ),
  );
  assert.match(html, /work-chip--failed/);
  assert.match(html, /exit 2/);
  assert.match(html, /answer__failure/);
  const failure = html.indexOf("answer__failure");
  const answerBody = html.indexOf("markdown");
  assert.ok(failure >= 0 && (answerBody < 0 || failure < answerBody), "the failure card comes before the answer body");
  assert.match(html, /the build failed on main\.go/);
});

test("WEB-32 A1 the answer footer carries copy, model, tokens, duration and time, with no thumbs", () => {
  const html = renderToString(React.createElement(ChatView, workProps()));
  assert.match(html, /class="[^"]*answer-footer/);
  assert.match(html, /Copy answer/);
  assert.match(html, /answer-footer__model">qwen3-coder-30b</);
  assert.match(html, /1\.2k(<!-- -->)? prompt/);
  assert.match(html, /300(<!-- -->)? completion/);
  assert.match(html, />2\.0s</);
  assert.doesNotMatch(html, /thumb|thumbs|share/i);
});

test("WEB-32 A1 file links in the answer expose the workspace root and click callback", () => {
  const html = renderToString(
    React.createElement(
      ChatView,
      workProps({
        workspaceRoot: "/work/projy",
        onOpenFile: () => undefined,
        session: {
          ...WORK_SESSION,
          messages: [WORK_USER, { ...WORK_ANSWER, content: "see src/main.ts:12", html: "<p>see <code>src/main.ts:12</code></p>" }],
        },
      } as never),
    ),
  );
  assert.match(html, /class="file-link"/);
  assert.match(html, /data-file-path="src\/main\.ts"/);
  assert.match(html, /data-line-start="12"/);
});

// 0.7.1 A3: live and stored rows are compared on a real captured turn in render_v071.

test("WEB-32 A1 an action appears once, not once per legacy list", () => {
  const html = renderToString(
    React.createElement(
      ChatView,
      chatProps({
        turnActive: true,
        busyLabel: "go build ./...",
        activity: [
          { id: "a1", tool: "run_shell", summary: "go build ./...", status: "ok", meta: null, durationNs: 1_000_000, reason: null, inPlan: false },
          { id: "a2", tool: "read_file", summary: "src/once.ts", status: "ok", meta: null, durationNs: 1_000_000, reason: null, inPlan: false },
        ],
      } as never),
    ),
  );
  assert.equal((html.match(/go build \.\/\.\.\./g) ?? []).length, 1, "the running action text appears once");
  assert.equal((html.match(/>src\/once\.ts</g) ?? []).length, 1, "the read target appears once");
  assert.equal(html.includes('class="activity__list'), false, "the legacy activity list is gone");
});


test("WEB-32b a generated fallback renders as the Answer with its muted note", () => {
  const stored = renderChat({
    messages: [{ seq: 1, role: "user", content: "do it", html: null, live: false }],
    session: {
      ...SESSION,
      messages: [{ seq: 1, role: "user", content: "do it", html: null, tool_calls: null, tool_call_id: null, cwd: null }],
      answer_fallback: { text: "FALLBACK_ANSWER", generated: true },
    },
  } as never);
  assert.match(stored, /Summary generated from the recorded actions/);
  assert.match(stored, /FALLBACK_ANSWER/);
  const live = renderChat({
    turnActive: false,
    session: { ...SESSION, messages: [], answer_fallback: null },
    messages: [],
    live: { ...createLiveState(NOW), fallbackSummary: "LIVE_FALLBACK_ANSWER", optimisticUser: "do it", outcome: { status: "finished", exitCode: 0 } },
  } as never);
  assert.match(live, /LIVE_FALLBACK_ANSWER/);
  assert.match(live, /Summary generated from the recorded actions/);
  // A real final answer always wins over the fallback.
  const final = renderChat({
    session: {
      ...SESSION,
      messages: [{ seq: 1, role: "assistant", content: "REAL_ANSWER", html: "<p>REAL_ANSWER</p>", tool_calls: null, tool_call_id: null, cwd: null }],
      answer_fallback: { text: "FALLBACK_ANSWER", generated: true },
    },
    messages: [{ seq: 1, role: "assistant", content: "REAL_ANSWER", html: "<p>REAL_ANSWER</p>", live: false }],
  } as never);
  assert.match(final, /REAL_ANSWER/);
  assert.doesNotMatch(final, /Summary generated from the recorded actions/);
});


// ---------------------------------------------------------------------------
// WEB-32b: narration order live vs stored, and the local-service question card.
// ---------------------------------------------------------------------------

// 0.7.1 A3: narration and rows, live against stored, are compared on a real captured turn in render_v071.
test("WEB-32b the local-service question card offers exactly three choices and collapses when answered", () => {
  const question = {
    question_id: "q-local",
    kind: "local_service",
    title: "Start the local service?",
    detail: "the model endpoint is not running",
    choices: [
      { label: "Start it and retry", decision: "approve" },
      { label: "Continue without this check", decision: "approve" },
      { label: "Stop", decision: "reject" },
    ],
  };
  const html = renderChat({ question } as never);
  for (const label of ["Start it and retry", "Continue without this check", "Stop"]) {
    assert.equal((html.match(new RegExp(label.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "g")) ?? []).length, 1, label);
  }
  const answered = renderRunningChat({ question: null, answeredQuestion: { question, label: "Continue without this check" } } as never);
  assert.match(answered, /class="answered-line"/);
  assert.match(answered, /Continue without this check/);
  assert.equal(answered.includes("Start it and retry"), false, "the choices are gone once answered");
});

// ---------------------------------------------------------------------------
// WEB-32c item 3: the local-service hint reuses the remote_confirm backend
// kind. It must not wear the remote-model/host-upload wording; a real remote
// model confirmation keeps that warning.
// ---------------------------------------------------------------------------

function questionCard(html: string): string {
  const start = html.indexOf('class="card card--question');
  if (start < 0) {
    return "";
  }
  const end = html.indexOf("</section>", start);
  return html.slice(start, end < 0 ? html.length : end);
}

const LOCAL_SERVICE_QUESTION = {
  question_id: "q-local-service",
  kind: "remote_confirm",
  title: "bun test needs a service on 127.0.0.1:5432 that isn't reachable.",
  detail: "Start the local service or continue without this check.",
  choices: [
    { label: "Start it and retry", decision: "approve" },
    { label: "Continue without this check", decision: "approve" },
    { label: "Stop", decision: "reject" },
  ],
} as const;

const REMOTE_MODEL_QUESTION = {
  question_id: "q-remote",
  kind: "remote_confirm",
  title: "Send this prompt to the remote model?",
  detail: "api.example.com",
  choices: [
    { label: "Send anyway", decision: "approve" },
    { label: "Cancel", decision: "reject" },
  ],
} as const;

test("WEB-32c the local-service card says Local service unreachable without remote wording", () => {
  const html = renderChat({ question: LOCAL_SERVICE_QUESTION } as never);
  const card = questionCard(html);
  assert.notEqual(card, "", "the local-service question card is rendered");
  assert.match(card, /Local service unreachable/);
  assert.match(card, /Start it and retry/);
  assert.match(card, /Continue without this check/);
  assert.match(card, />Stop</);
  // No remote-model/host-upload framing on this card.
  assert.doesNotMatch(card, /Remote model/);
  assert.doesNotMatch(card, /What leaves this machine/);
  assert.doesNotMatch(card, /go to .*host|answer comes back from that host|remote model/i);
  // The question id answer path is unchanged: the decisions the core expects.
  assert.equal((card.match(/<button/g) ?? []).length, 3);
});

test("WEB-32c a real remote-model confirmation keeps its remote wording", () => {
  const html = renderChat({ question: REMOTE_MODEL_QUESTION } as never);
  const card = questionCard(html);
  assert.match(card, /Remote model/);
  assert.match(card, /What leaves this machine/);
  assert.match(card, /go to api\.example\.com/);
  assert.doesNotMatch(card, /Local service unreachable/);
});


test("WEB-33 a finished turn ends with the one footer after the Answer, with Work facts inside", () => {
  const bun = 'bun -e \'import { x } from "./a.ts"\'';
  const html = renderToString(
    React.createElement(
      ChatView,
      workProps({
        session: {
          ...WORK_SESSION,
          actions: [
            { seq: 3, call_id: "call_1", tool: "read_file", kind: "readonly", decision: "auto", is_error: false, duration_ms: 20, output: "", command: "src/main.ts", target: "src/main.ts", path: "src/main.ts", started_at: NOW_ISO },
            { seq: 5, call_id: "call_2", tool: "run_shell", kind: "readonly", decision: "auto", is_error: false, duration_ms: 120, output: "exit_code: 0\nok\n", command: bun, target: bun, path: "", exit_code: 0, started_at: NOW_ISO },
          ],
          file_changes: [{ seq: 6, path: "src/routes.ts", existed: true, added: 3, removed: 1, is_new: false, is_deleted: false, diff: "" }],
          turns: [{ turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 4200, prompt_tokens: 1200, completion_tokens: 300, model_calls: 2, model: "qwen3-coder-30b", actions: 2, files_changed: 1 }],
        } as never,
      } as never),
    ),
  );
  // One footer only, after the Answer; nothing follows it.
  assert.equal((html.match(/class="answer-footer"/g) ?? []).length, 1);
  const footer = html.indexOf('class="answer-footer"');
  const answer = html.indexOf('class="answer"');
  const work = html.indexOf('class="work ');
  assert.ok(work >= 0 && answer > work && footer > answer, "order: Work, then Answer, then footer");
  const chat = html.slice(html.indexOf('class="chat-column"'), html.indexOf('<div class="composer'));
  const afterFooter = chat.slice(chat.indexOf('class="answer-footer"'));
  const afterFooterClose = afterFooter.slice(afterFooter.indexOf("</footer>") + "</footer>".length);
  assert.equal(/class="(?:card|answer|work|action-row)/.test(afterFooterClose), false, "nothing after the footer");
  assert.equal(chat.includes("Turn summary"), false, "no Turn summary block outside Work");
  assert.equal(chat.includes("message--summary"), false, "no top summary row");
  // Files and Commands live inside Work and keep the exact command.
  const inWork = chat.slice(chat.indexOf('class="work '), chat.indexOf('class="answer"'));
  assert.match(inWork, /work-summary__title">Files</);
  assert.match(inWork, /work-summary__title">Commands</);
  assert.match(inWork, /src\/routes\.ts/);
  assert.match(inWork, /\+<!-- -->3/);
  assert.match(inWork, /−<!-- -->1/);
  assert.match(inWork, /bun -e/);
  assert.match(inWork, /a\.ts/);
  // The footer carries the one action row and the facts.
  for (const text of ["Copy answer", "Regenerate", "View trajectory", "qwen3-coder-30b", "1.2k", "300", "4.2s"]) {
    assert.ok(chat.slice(footer - html.indexOf('class="chat-column"')).includes(text), `footer is missing ${text}`);
  }
});


// 0.7.1 A3: the live and stored paths of one finished turn are compared on real captured data in render_v071.

test("WEB-33 C the footer uses the stored stats of its own turn", () => {
  // An older server sends one turn_stats without user_seq: it is the last turn's.
  const stored = renderChat({
    session: {
      ...SESSION,
      turn_stats: { turn: "turn-1", duration_ms: 4200, prompt_tokens: 1200, completion_tokens: 300, model_calls: 2, actions: 4, files_changed: 1 },
    },
    stats: null,
    turnSummary: null,
    outcome: { status: "finished", exitCode: 0 },
  } as never);
  assert.match(stored, /4\.2s/);
  assert.match(stored, /1\.2k(<!-- -->)? prompt/);
  assert.match(stored, /300(<!-- -->)? completion/);
  assert.doesNotMatch(stored, />0ms</);
  // 0.7.1 A24: with per-turn stats each footer shows its own turn's numbers.
  const second = { seq: 10, role: "user", content: "and now?", html: null, tool_calls: null, tool_call_id: null, cwd: null };
  const secondAnswer = { ...WORK_ANSWER, seq: 11, content: "Second answer.", html: "<p>Second answer.</p>" };
  const two = renderChat({
    session: {
      ...WORK_SESSION,
      messages: [WORK_USER, WORK_ANSWER, second, secondAnswer],
      turns: [
        { turn: 1, user_seq: 1, started_at: NOW_ISO, duration_ms: 4200, prompt_tokens: 1200, completion_tokens: 300, model: "qwen3-coder-30b" },
        { turn: 2, user_seq: 10, started_at: NOW_ISO, duration_ms: 900, prompt_tokens: 50, completion_tokens: 7, model: "qwen3-coder-30b" },
      ],
    },
  } as never);
  const footers = [...two.matchAll(/<span class="answer-footer__facts">([\s\S]*?)<\/footer>/g)].map((match) => match[1]!.replace(/<!--.*?-->/g, "").replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim());
  assert.equal(footers.length, 2);
  assert.match(footers[0]!, /1\.2k prompt 300 completion 4\.2s/);
  assert.match(footers[1]!, /50 prompt 7 completion 900ms/);
});


// ---------------------------------------------------------------------------
// WEB-33b item 1: the exact command must survive to the REAL rendered text of
// both the Work row and the Commands row. The assertions decode the SSR HTML
// text nodes (including &#x27; / &#39; / &quot;) and compare the full string.
// ---------------------------------------------------------------------------

function renderedText(html: string): string {
  return html
    .replace(/&#x([0-9a-fA-F]+);/g, (_match, hex: string) => String.fromCodePoint(Number.parseInt(hex, 16)))
    .replace(/&#([0-9]+);/g, (_match, dec: string) => String.fromCodePoint(Number.parseInt(dec, 10)))
    .replace(/&quot;/g, '"')
    .replace(/&apos;/g, "'")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&");
}

function textsAfter(html: string, marker: string, close: string): readonly string[] {
  const values: string[] = [];
  let index = html.indexOf(marker);
  while (index >= 0) {
    const start = index + marker.length;
    const end = html.indexOf(close, start);
    if (end < 0) {
      break;
    }
    values.push(renderedText(html.slice(start, end)));
    index = html.indexOf(marker, end);
  }
  return values;
}

test("WEB-33b both exact commands survive into the real Work and Commands text", () => {
  const bun = `bun -e 'import { x } from "./a.ts"'`;
  const tmp = `TMPROOT="$tmp" bun x`;
  const actions = [
    { seq: 2, call_id: "call_1", tool: "run_shell", kind: "readonly", decision: "auto", is_error: false, duration_ms: 5, output: "", command: bun, target: bun, path: "", exit_code: 0, started_at: NOW_ISO },
    { seq: 3, call_id: "call_2", tool: "run_shell", kind: "readonly", decision: "auto", is_error: false, duration_ms: 6, output: "", command: tmp, target: tmp, path: "", exit_code: 0, started_at: NOW_ISO },
  ];
  const session = { ...WORK_SESSION, actions, file_changes: [] } as unknown as SessionDetail;
  const html = renderChat({ session } as never);
  const rows = workRows(session);
  // Real rendered DOM text of the Work rows (entity-decoded, not a stripped
  // tag extractor that would lose quotes): both commands exactly.
  const targets = textsAfter(rows, 'class="work-row__target">', "</span>");
  assert.deepEqual(targets, [bun, tmp]);
  // The Commands rows in Work carry the identical verbatim display command.
  const commandLines = textsAfter(html, 'class="work-commands__line">', "</code>");
  assert.deepEqual(commandLines, [bun, tmp]);
  // The expected texts kept the outer single quotes and the $var exactly.
  assert.equal(bun, `bun -e 'import { x } from "./a.ts"'`);
  assert.equal(tmp, `TMPROOT="$tmp" bun x`);
});


// ---------------------------------------------------------------------------
// v0.9.0 3b part A: top-bar agents chip and popover.
// ---------------------------------------------------------------------------

const AGENT_RUNNING = {
  id: "a-running", name: "repo-scan", title: "scan the repo for retry timers", effort: "high",
  step: "reading internal/upload/worker.go", status: "running", statusLabel: "running",
  elapsedMs: 388_000, tokens: 12_000, steps: 4, canStop: true, stopping: false, canRename: true,
} as const;
const AGENT_DONE = {
  id: "a-done", name: "deps-check", title: "check dependency versions", effort: "",
  step: "done: no changes", status: "done", statusLabel: "done",
  elapsedMs: 61_000, tokens: 3_400, steps: 2, canStop: false, stopping: false, canRename: false,
} as const;
const AGENT_OLD = {
  id: "a-old", name: "old-scout", title: "older audit", effort: "",
  step: "recorded earlier", status: "failed", statusLabel: "failed",
  elapsedMs: 5_000, tokens: 100, steps: 1, canStop: false, stopping: false, canRename: false,
} as const;

function renderTopBar(overrides: Record<string, unknown> = {}): string {
  return renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: true,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
      agentGroups: [
        { key: "live", label: "This turn", rows: [AGENT_RUNNING, AGENT_DONE] },
        { key: "earlier", label: "Earlier", rows: [AGENT_OLD] },
      ],
      onOpenAgent: () => undefined,
      onStopAgent: () => undefined,
      ...overrides,
    } as never),
  );
}

function findWebRoot(): string {
  // The SSR bundle lives in a temp dir, so walk up from the runner's cwd (web)
  // until the stylesheet entry is found.
  let dir = process.cwd();
  for (let depth = 0; depth < 4; depth += 1) {
    if (existsSync(join(dir, "src", "styles.css"))) {
      return dir;
    }
    dir = dirname(dir);
  }
  return process.cwd();
}

const WEB_ROOT = findWebRoot();

/** cssRule returns the concatenated declaration body of a top-level rule (or a
 * rule nested in a media query) from web/src/styles.css. */
function cssRule(css: string, selector: string): string {
  const bodies: string[] = [];
  let index = 0;
  while (index < css.length) {
    const at = css.indexOf(selector, index);
    if (at < 0) {
      break;
    }
    const before = css[at - 1] ?? "";
    const after = css[at + selector.length] ?? "";
    if (!/[\s,{}>+~]/.test(before) || !/[\s,{>+~]/.test(after)) {
      index = at + selector.length;
      continue;
    }
    const open = css.indexOf("{", at + selector.length);
    const close = open < 0 ? -1 : css.indexOf("}", open);
    if (open < 0 || close < 0) {
      break;
    }
    const head = css.slice(css.lastIndexOf("}", at) + 1, open);
    if (head.includes(selector)) {
      bodies.push(css.slice(open + 1, close));
    }
    index = close + 1;
  }
  return bodies.join("\n");
}

test("v0.9.0 3c the switcher moves left of the tabs with the lead entry first", () => {
  const html = renderTopBar();
  // The whole agents block is left of the view tabs.
  assert.ok(html.indexOf("topbar__agents") < html.indexOf('class="tabs"'), "agents block is not left of the tabs");
  // [Lead] stays as-is, followed by ONE compact agents button (not chips).
  const leadAt = html.indexOf("topbar-lead-chip");
  assert.ok(leadAt >= 0, "no lead entry");
  assert.ok(html.indexOf("topbar__agents-chip") > leadAt, "the agents button is not right of the lead entry");
  assert.equal((html.match(/data-agent-id="a-/g) ?? []).length, 0, "the top bar must not list per-agent chips");
  assert.equal(html.includes("old-scout"), false);
  assert.match(html, /2(<!-- -->)? agents/);
  // The lead chat is the active view by default.
  assert.match(html, /id="topbar-lead-chip"[^>]*class="[^"]*topbar__agent-switch--active[^"]*"[^>]*aria-pressed="true"|class="[^"]*topbar__agent-switch--active[^"]*"[^>]*aria-pressed="true"/);
  assert.equal((html.match(/topbar__agent-switch--active/g) ?? []).length, 1);
});

test("v0.9.0 3c the chip count and the lead row share one current-turn source", () => {
  const html = renderTopBar();
  // 2 current-turn rows; the Earlier row (a-old) is counted separately.
  assert.match(html, /2(<!-- -->)? agents/);
  assert.equal(/3(<!-- -->)? agents/.test(html), false);
  assert.match(html, /title="Lead · 2 agents"/);
  const open = renderTopBar({ initialAgentsOpen: true });
  assert.match(open, /Earlier \(1\)/);
  assert.equal(open.includes("old-scout"), false);
  // A stored session without a live turn uses its own rows as the one source.
  const stored = renderTopBar({
    agentGroups: [{ key: "stored", label: "This session", rows: [AGENT_DONE] }],
  });
  assert.match(stored, /1(<!-- -->)? agent/);
  assert.match(stored, /title="Lead · 1 agent"/);
  // Spinner only while a current-turn agent runs.
  assert.match(html, /topbar__agents-spinner/);
  assert.equal(stored.includes("topbar__agents-spinner"), false);
  // No agents, no switcher.
  const without = renderToString(
    React.createElement(TopBar, {
      bootstrap: BOOTSTRAP,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    } as never),
  );
  assert.equal(without.includes("topbar__agent-switcher"), false);
  assert.equal(without.includes("topbar__agents-chip"), false);
});

test("v0.9.0 3c the active switcher entry follows the open agent view", () => {
  const viewed = renderTopBar({ viewedAgentId: "a-running" });
  // The top bar has no per-agent chips: the Lead entry is not active while an
  // agent view is open; the compact agents button opens the rows/work instead.
  assert.equal((viewed.match(/topbar__agent-switch--active/g) ?? []).length, 0);
  assert.match(viewed, /id="topbar-lead-chip"[^>]*aria-pressed="false"/);
  assert.match(viewed, /topbar__agents-chip/);
  const lead = renderTopBar();
  assert.match(lead, /id="topbar-lead-chip"[^>]*aria-pressed="true"/);
});

test("v0.9.0 3c the popover is anchored under its chip, stacked and scrolls inside", () => {
  // DOM: the open listbox lives inside the anchored agents block, after the chip.
  const html = renderTopBar({ initialAgentsOpen: true });
  assert.match(html, /class="topbar topbar--agents-open"|class="topbar--agents-open"/);
  const anchorAt = html.indexOf("topbar__agents-anchor");
  const chipAt = html.indexOf('id="topbar-agents-chip"');
  const popoverAt = html.indexOf('id="topbar-agents-popover"');
  assert.ok(anchorAt >= 0, "no popover anchor");
  assert.ok(chipAt > anchorAt, "the chip is not inside the anchor");
  assert.ok(popoverAt > chipAt, "the popover does not render under its chip");
  // CSS: absolute under the chip with a bounded, internally scrolling surface.
  const css = readFileSync(join(WEB_ROOT, "src", "styles.css"), "utf8");
  const popover = cssRule(css, ".agents-popover");
  assert.match(popover, /position:\s*absolute/);
  assert.match(popover, /top:\s*calc\(100% \+ 6px\)/);
  assert.match(popover, /max-height:\s*min\(60vh, 420px\)/);
  assert.match(popover, /overflow-y:\s*auto/);
  assert.match(popover, /z-index:\s*60/);
  const openTopbar = cssRule(css, ".topbar--agents-open");
  assert.match(openTopbar, /position:\s*relative/);
  // Above the narrow right panel (50) and below settings (55)/menus (60).
  assert.match(openTopbar, /z-index:\s*54/);
  const switcher = cssRule(css, ".topbar__agent-switcher");
  // The chip strip wraps in place (no horizontal page scroller), so a long
  // agent list can never widen the top bar; the popover itself scrolls.
  assert.match(switcher, /flex-wrap:\s*wrap/);
  assert.match(switcher, /max-width:\s*min\(42vw, 460px\)/);
  assert.match(switcher, /max-height:\s*calc\(var\(--control-h\) \* 2 \+ 8px\)/);
  assert.doesNotMatch(switcher, /overflow-x:\s*auto/);
});

test("v0.9.0 3c App wires the lead chip back to the lead chat", () => {
  const app = readFileSync(join(WEB_ROOT, "src", "App.tsx"), "utf8");
  const topbar = readFileSync(join(WEB_ROOT, "src", "components", "TopBar.tsx"), "utf8");
  assert.match(topbar, /readonly onOpenLead\?: \(\) => void/);
  assert.match(topbar, /readonly viewedAgentId\?: string \| null/);
  assert.match(app, /viewedAgentId=\{viewedAgentId\}/);
  assert.match(app, /onOpenLead=\{\(\) => \{\s*setScope\(\{ kind: "lead" \}\);\s*setTab\("chat"\);\s*\}\}/);
  assert.doesNotMatch(app, /AgentView/);
});

test("v0.9.0 the agents popover lists newest-first rows with dots, tokens, time and Stop", () => {
  const html = renderTopBar({ initialAgentsOpen: true });
  assert.match(html, /role="listbox"[^>]*aria-label="Agents"/);
  assert.match(html, /role="option"/);
  assert.ok(html.indexOf("a-running") < html.indexOf("a-done"), "newest row first");
  for (const dot of ["agent-dot--running", "agent-dot--done"]) {
    assert.ok(html.includes(dot), dot);
  }
  assert.match(html, /12k/);
  assert.match(html, /6m 28s/);
  assert.equal((html.match(/aria-label="Stop agent/g) ?? []).length, 1, "Stop only on the running row");
  // Older turns stay under the collapsed Earlier group.
  assert.match(html, /Earlier \(1\)/);
  assert.equal(html.includes("old-scout"), false);
  // The chip is the popover's focus return target.
  assert.match(html, /aria-controls="topbar-agents-popover"/);
});

test("v0.9.0 the agents popover keyboard helpers wrap and open", () => {
  assert.equal(agentPopoverKeyAction("ArrowDown"), "next");
  assert.equal(agentPopoverKeyAction("ArrowUp"), "previous");
  assert.equal(agentPopoverKeyAction("Enter"), "open");
  assert.equal(agentPopoverKeyAction("Escape"), "none");
  assert.equal(nextAgentPopoverIndex(-1, 3, "next"), 0);
  assert.equal(nextAgentPopoverIndex(2, 3, "next"), 0);
  assert.equal(nextAgentPopoverIndex(0, 3, "previous"), 2);
  assert.equal(nextAgentPopoverIndex(-1, 0, "next"), -1);
  assert.equal(nextAgentPopoverIndex(1, 3, "open"), 1);
});


// v0.9.0 3c: agent text renders through the lead answer markdown shape and a
// generated summary never shows a fake zero provider-stats line.
test("v0.9.0 3c answerHtmlFromMarkdown renders bold, inline code and fenced code", () => {
  const summary = ["**Scanned** the `src/a.ts` helper:", "", "```go", "fmt.Println(1)", "```"].join("\n");
  const html = answerHtmlFromMarkdown(summary);
  assert.match(html, /<strong>Scanned<\/strong>/);
  assert.match(html, /<code>src\/a\.ts<\/code>/);
  assert.match(html, /<pre><code class="language-go">fmt\.Println\(1\)<\/code><\/pre>/);
});

test("v0.9.0 3c the generated footer hides zero provider stats and shows real ones", () => {
  const zero = { model: "m", promptTokens: 0, completionTokens: 0, durationLabel: "0ms", time: "", markdownSource: "" } as never;
  const generated = renderToString(
    React.createElement(AnswerFooter, { facts: zero, generated: true, onCopy: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined } as never),
  );
  assert.doesNotMatch(generated, /0 prompt/);
  assert.doesNotMatch(generated, /0 completion/);
  assert.doesNotMatch(generated, /0ms/);
  const real = renderToString(
    React.createElement(AnswerFooter, {
      facts: { ...zero, promptTokens: 1200, completionTokens: 300, durationLabel: "4.2s" },
      generated: true, onCopy: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined,
    } as never),
  );
  assert.match(real, /1\.2k(<!-- -->)? prompt/);
  assert.match(real, /4\.2s/);
  const normal = renderToString(
    React.createElement(AnswerFooter, { facts: zero, onCopy: () => undefined, onRegenerate: () => undefined, onOpenTrajectory: () => undefined } as never),
  );
  assert.match(normal, /0ms/, "normal turns keep the old footer behaviour");
});

// WEB-33 group 3d step 1: pin the lead turn DOM structure. The turn renderer
// moved to TurnView.tsx; this fails on any accidental markup or class change
// (a normalized tag.class list and the ordered visible text are compared).
function turnSection(html: string): string {
  const start = html.indexOf('<section class="turn');
  if (start < 0) {
    throw new Error("no lead turn section in the rendered chat");
  }
  let depth = 0;
  const re = /<section\b|<\/section>/g;
  re.lastIndex = start;
  let match: RegExpExecArray | null = null;
  while ((match = re.exec(html)) !== null) {
    depth += match[0].startsWith("</") ? -1 : 1;
    if (depth === 0) {
      return html.slice(start, match.index + match[0].length);
    }
  }
  return html.slice(start);
}

function turnStructure(html: string): string[] {
  const out: string[] = [];
  for (const match of html.matchAll(/<([a-z][a-z0-9]*)\b([^>]*)>/g)) {
    const tag = match[1] ?? "";
    const attrs = match[2] ?? "";
    const cls = /class="([^"]*)"/.exec(attrs);
    if (cls === null) {
      continue;
    }
    out.push(`${tag}.${(cls[1] ?? "").split(/\s+/).filter(Boolean).join(".")}`);
  }
  return out;
}

function turnTexts(html: string): string[] {
  return (html.match(/>[^<>]{3,}</g) ?? [])
    .map((text) => text.slice(1, -1).trim())
    .filter((text) => text.length > 0);
}

test("WEB-33 3d: the lead turn DOM structure is pinned across the TurnView extraction", () => {
  const workSession = {
    ...SESSION,
    actions: [
      { seq: 2, tool: "run_shell", kind: "mutating", decision: "auto", is_error: false, duration_ms: 120, output: "ok", command: "go test ./...", exit_code: 0 },
    ],
    file_changes: [{ seq: 3, path: "src/a.ts", existed: true, diff: "+added", before_hash: null, after_hash: "h", diff_truncated: false }],
  } as unknown as SessionDetail;
  const storedTurn = turnSection(renderChat());
  // A stored turn: user bubble then the Answer and its footer.
  assert.deepEqual(turnStructure(storedTurn), [
    "section.turn",
    "article.message.message--user",
    "div.message__body",
    "section.answer",
    "div.answer__body",
    "div.markdown",
    "div.markdown__segment",
    "footer.answer-footer",
    "button.button.button--ghost.button--small",
    "button.button.button--ghost.button--small",
    "svg.regenerate-icon",
    "button.button.button--ghost.button--small",
    "span.answer-footer__facts",
  ]);
  // The same turn with recorded work adds the one Work card, before the Answer.
  const workTurn = turnSection(renderChat({ session: workSession }));
  assert.deepEqual(turnStructure(workTurn), [
    "section.turn",
    "article.message.message--user",
    "div.message__body",
    "section.work.work--ok",
    "div.work__head",
    "button.work__header",
    "svg.chevron.chevron--open",
    "span.work__title",
    "span.work-chip.work-chip--ok",
    "div.work__body",
    // The last turn keeps its steps open: one line per action.
    "ul.work__row-list",
    "div.work-row.work-row--run.work-row--ok.work-row--opens",
    "button.work-row__toggle",
    "svg.glyph.glyph--ok",
    "span.work-row__verb",
    "code.work-row__command",
    "span.work-row__target",
    "span.work-row__space",
    "button.button.button--ghost.button--small.code-copy",
    "span.work-row__side.work-row__side--ok",
    "span.work-row__chip.work-row__chip--ok",
    "span.work-row__meta",
    "details.work-summary",
    "div.work-summary__section",
    "h3.work-summary__title",
    "table.work-files",
    "tr.work-files__row",
    "td.work-files__path",
    "td.work-files__added",
    "td.work-files__removed",
    "td.work-files__badge",
    "div.work-summary__section",
    "h3.work-summary__title",
    "ul.work-commands",
    "li.work-commands__row",
    "code.work-commands__line",
    "span.work-commands__duration",
    "span.work-commands__chip.work-commands__chip--ok",
    "section.answer",
    "div.answer__body",
    "div.markdown",
    "div.markdown__segment",
    "div.turn-end.turn-end--changed",
    "p.turn-end__text",
    "svg.glyph.glyph--dot",
    "footer.answer-footer",
    "button.button.button--ghost.button--small",
    "button.button.button--ghost.button--small",
    "svg.regenerate-icon",
    "button.button.button--ghost.button--small",
    "span.answer-footer__facts",
  ]);
  assert.deepEqual(turnTexts(workTurn), [
    "Why does the retry fire twice?",
    "1 action · 1 file · 1 command",
    "done",
    "Ran",
    "go test ./...",
    "Copy",
    "exit 0",
    "120ms",
    "1 file and 1 command",
    "Files",
    "src/a.ts",
    "Commands",
    "go test ./...",
    "120ms",
    "exit 0",
    "The timer is armed before the outcome is recorded.",
    "Changed 1 file in the project",
    "Copy answer",
    "Regenerate",
    "View trajectory",
    "0ms",
    "2023-11-14 22:13",
  ]);
  // The section wrapper and the landmark labels stay identical.
  assert.match(workTurn, /^<section class="turn" aria-label="Turn 1">/);
  assert.match(workTurn, /<article class="message message--user">/);
  assert.match(workTurn, /<section class="work work--ok" aria-label="Work">/);
  assert.match(workTurn, /<section class="answer" aria-label="Answer">/);
  assert.match(workTurn, /<footer class="answer-footer" aria-label="Answer details">/);
});
