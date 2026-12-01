// SSR render tests: every view, every question kind, every frame type and a
// pile of malformed data, rendered with react-dom/server. Run through the
// Vite-built bundle (Node cannot load TSX): see tests/run-render-tests.mjs.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { ChatView } from "../src/components/ChatView";
import type { ChatViewProps } from "../src/components/ChatView";
import { ErrorBoundary, ErrorCard } from "../src/components/ErrorBoundary";
import { Sidebar } from "../src/components/Sidebar";
import { TopBar } from "../src/components/TopBar";
import { TrajectoryView } from "../src/components/TrajectoryView";
import { ApiClient } from "../src/api";
import { KNOWN_FRAME_TYPES, createLiveState, reduceLive } from "../src/live";
import type { Bootstrap, Question, QuestionKind, SessionDetail, TrajectoryEvent } from "../src/types";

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
  assert.match(html, /worker\.go:88/);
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
  assert.match(html, /many steps/);
});

test("ChatView renders a tool-call-only assistant message as compact tool lines", () => {
  const html = renderChat({
    messages: [
      {
        seq: 1,
        role: "assistant",
        content: "",
        html: null,
        toolCalls: [
          { id: "c1", type: "function", function: { name: "read_file", arguments: '{"path":".git/worker.go"}' } },
        ],
        live: false,
      },
    ] as never,
  });
  assert.match(html, /tool-call-list/);
  assert.match(html, /read_file/);
  assert.match(html, /\.git\/worker\.go/);
  assert.equal(html.includes("(empty message)"), false);
});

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
  ];
  for (const kind of kinds) {
    const html = renderChat({
      question: { ...QUESTION, kind, title: `Question ${kind}` } as never,
    });
    assert.match(html, new RegExp(`Question ${kind}`), kind);
    assert.match(html, /Approve/, kind);
    assert.match(html, /Reject/, kind);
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
  assert.match(html, /exit 1/);
  assert.match(html, /model endpoint answered 500/);
});

test("ChatView shows Stop instead of Send while a turn is active", () => {
  const html = renderChat({ turnActive: true, busyLabel: "working", stopping: true });
  assert.match(html, /Stopping/);
  assert.match(html, /working/);
  assert.equal(html.includes(">Send<"), false);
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

test("TopBar shows the model name when the model id is empty, never ONLINE ONLINE", () => {
  const bootstrapWithEmptyId = {
    ...BOOTSTRAP,
    models: [
      { name: "main", model: "", remote: false, status: "online" },
      { name: "ONLINE", model: "", remote: false, status: "online" },
    ],
  } as unknown as Bootstrap;
  const html = renderToString(
    React.createElement(TopBar, {
      bootstrap: bootstrapWithEmptyId,
      session: SESSION,
      tab: "chat",
      turnActive: false,
      onTab: () => undefined,
      onToggleSidebar: () => undefined,
      onNewSession: () => undefined,
    }),
  );
  assert.match(html, /model-chip__name">main</);
  assert.match(html, /model-chip__name">ONLINE</);
  // The role chip is omitted when it would repeat the label, so a bare
  // "ONLINE ONLINE" pair is impossible.
  assert.equal(html.includes('<span class="model-chip__name">ONLINE</span><span class="model-chip__role">ONLINE</span>'), false);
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

test("Sidebar pluralizes the session count and falls back to the model name", () => {
  const one = renderToString(
    React.createElement(Sidebar, {
      bootstrap: { ...BOOTSTRAP, models: [{ name: "main", model: "", remote: false, status: "online" }] } as unknown as Bootstrap,
      projects: [{ id: "p", name: "demo", sessions: [{ id: "s", title: "Only", status: "finished", age_ms: 0, updated_at: NOW_ISO }] }],
      selectedId: "s",
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
    }),
  );
  assert.match(one, /1 session/);
  assert.match(one, /model-pill/);
  assert.match(one, />main</);
  assert.equal(one.includes(">ONLINE<"), false);

  const none = renderToString(
    React.createElement(Sidebar, {
      bootstrap: BOOTSTRAP,
      projects: [],
      selectedId: null,
      search: "",
      onSearch: () => undefined,
      onSelect: () => undefined,
      onNewSession: () => undefined,
      onClose: () => undefined,
    }),
  );
  assert.match(none, /0 sessions/);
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
