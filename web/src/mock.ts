// Development-only mock transport. It serves the fixtures in ./fixtures and
// replays a scripted turn, so the whole UI is usable without the Go server.
// App.tsx imports this module only under import.meta.env.DEV, so it is not in
// the production bundle.

import { ApiError } from "./api";
import type { StreamHandlers, StreamTarget, WebClient } from "./api";
import type {
  ActiveTurn,
  AnswerRequest,
  Bootstrap,
  Message,
  ProjectGroup,
  Question,
  SessionDetail,
  SessionSummary,
  SessionsQuery,
  SessionsResponse,
  StatusResponse,
  StreamEventMap,
  StreamEventType,
  StreamFrame,
  TrajectoryEvent,
  TrajectoryResponse,
  TurnCreated,
  TurnRequest,
} from "./types";
import bootstrapFixture from "./fixtures/bootstrap.json";
import sessionsFixture from "./fixtures/sessions.json";
import sessionFixture from "./fixtures/session.json";
import trajectoryFixture from "./fixtures/trajectory.json";
import errorFixture from "./fixtures/error.json";
import eventsFixture from "./fixtures/events.json";

const bootstrap = bootstrapFixture as unknown as Bootstrap;
const seedSessions = sessionsFixture as unknown as SessionsResponse;
const seedSession = sessionFixture as unknown as SessionDetail;
const seedTrajectory = trajectoryFixture as unknown as TrajectoryResponse;
const busyError = errorFixture as unknown as { error: { code: "busy"; message: string } };

interface WireEvent {
  readonly version: number;
  readonly type: StreamEventType;
  readonly data: unknown;
}

const wireEvents = eventsFixture as unknown as readonly WireEvent[];

function sample<T extends StreamEventType>(type: T): StreamEventMap[T] {
  const found = wireEvents.find((event) => event.type === type);
  if (found === undefined) {
    throw new Error(`web mock: no fixture for event ${type}`);
  }
  return found.data as StreamEventMap[T];
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => {
    window.setTimeout(resolve, ms);
  });
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as unknown as T;
}

function wireQuestion(): Question {
  return sample("confirm_required").question;
}

/** The chats of the dev page. A real server lists them in GET /api/workspaces too. */
const seedChats: ProjectGroup = {
  id: "other",
  name: "Other",
  sessions: [
    { id: "chat_names", kind: "chat", title: "Names for a calendar app", status: "finished", age_ms: 60_000, updated_at: "2026-11-30T19:10:00Z" },
    { id: "chat_loop", kind: "chat", title: "What is an event loop?", status: "finished", age_ms: 7_200_000, updated_at: "2026-11-30T17:10:00Z" },
  ],
};

function emptyDetail(summary: SessionSummary): SessionDetail {
  return {
    id: summary.id,
    ...(summary.kind !== undefined ? { kind: summary.kind } : {}),
    title: summary.title,
    status: summary.status,
    created_at: summary.updated_at ?? new Date().toISOString(),
    updated_at: summary.updated_at ?? new Date().toISOString(),
    messages: [],
    actions: [],
    file_changes: [],
  };
}

export function createMockClient(): WebClient {
  let projects: ProjectGroup[] = [seedChats, ...clone(seedSessions.projects).map((project) => ({ ...project, workspace: `/work/${project.id}` }))];
  const details = new Map<string, SessionDetail>();
  const liveTrajectory = new Map<string, TrajectoryEvent[]>();
  details.set(seedSession.id, clone(seedSession));

  function summaryFor(id: string): SessionSummary | undefined {
    for (const project of projects) {
      const found = project.sessions.find((session) => session.id === id);
      if (found !== undefined) {
        return found;
      }
    }
    return undefined;
  }

  function detailFor(id: string): SessionDetail {
    const existing = details.get(id);
    if (existing !== undefined) {
      return existing;
    }
    const summary = summaryFor(id);
    if (summary === undefined) {
      throw new ApiError("not_found", `session ${id} not found`, 404);
    }
    const detail = emptyDetail(summary);
    details.set(id, detail);
    return detail;
  }

  let activeSessionId = seedSession.id;
  let openHandlers: StreamHandlers[] = [];
  let sequence = 0;
  let activeTurn: { id: string; sessionId: string; cancelled: boolean } | null = null;
  const cancelledTurns = new Set<string>();
  let pendingQuestion: { turnId: string; resolve: (decision: StreamEventMap["question"]["choices"][number]["decision"]) => void } | null =
    null;

  function emit<T extends StreamEventType>(type: T, data: StreamEventMap[T]): void {
    sequence += 1;
    const event = { id: `mock_${sequence}`, type, data } as unknown as StreamFrame;
    for (const handlers of openHandlers) {
      handlers.onEvent(event);
    }
  }

  function patchSummary(sessionId: string, patch: Partial<Pick<SessionSummary, "updated_at" | "age_ms" | "status">>): void {
    projects = projects.map((project) => ({
      ...project,
      sessions: project.sessions.map((session) => (session.id === sessionId ? { ...session, ...patch } : session)),
    }));
  }

  function appendMessage(sessionId: string, message: Omit<Message, "seq">): void {
    const detail = detailFor(sessionId);
    const next: Message = { ...message, seq: detail.messages.length + 1 };
    const now = new Date().toISOString();
    patchSummary(sessionId, { updated_at: now, age_ms: 0 });
    details.set(sessionId, { ...detail, updated_at: now, messages: [...detail.messages, next] });
  }

  function appendTrajectory(sessionId: string, event: Omit<TrajectoryEvent, "id">): void {
    const current = liveTrajectory.get(sessionId) ?? [];
    liveTrajectory.set(sessionId, [...current, { ...event, id: `live_${current.length + 1}` }]);
  }

  function waitForQuestion(turnId: string): Promise<StreamEventMap["question"]["choices"][number]["decision"]> {
    return new Promise((resolve) => {
      pendingQuestion = { turnId, resolve };
    });
  }

  async function runTurn(turnId: string, sessionId: string, text: string, model: string): Promise<void> {
    try {
      activeSessionId = sessionId;
    appendMessage(sessionId, {
      role: "user",
      content: text,
      html: null,
      tool_calls: null,
      tool_call_id: null,
      cwd: bootstrap.cwd,
    });
    const started = new Date().toISOString();
    appendTrajectory(sessionId, {
      kind: "USER",
      lane: "input",
      summary: text.length > 64 ? `${text.slice(0, 61)}…` : text,
      detail: text,
      start: started,
      duration_ms: 0,
      tokens: Math.max(4, Math.round(text.length / 4)),
      result: null,
    });

    emit("turn_started", {
      session: sessionId,
      intent: "act",
      model,
      role: "main",
      remote: false,
    });
    emit("busy", { id: turnId, label: "working", on: true });
    await delay(260);
    if (cancelledTurns.has(turnId)) {
      return;
    }

    emit("tool_started", { ...sample("tool_started"), id: "mock_read_1" });
    await delay(220);
    if (cancelledTurns.has(turnId)) {
      return;
    }
    emit("tool_finished", { ...sample("tool_finished"), id: "mock_read_1" });
    appendTrajectory(sessionId, {
      kind: "TOOL",
      lane: "tools",
      summary: "read_file worker.go",
      detail: "internal/upload/worker.go",
      start: new Date().toISOString(),
      duration_ms: 4,
      tokens: 0,
      result: "approved",
    });
    emit("plan_shown", sample("plan_shown"));
    const question = wireQuestion();
    emit("confirm_required", { question });
    emit("question", {
      question_id: question.question_id,
      kind: question.kind,
      title: question.title,
      detail: question.detail,
      choices: question.choices,
    });
    appendTrajectory(sessionId, {
      kind: "ASSISTANT",
      lane: "model",
      summary: "Plan the retry fix",
      detail: question.detail,
      start: new Date().toISOString(),
      duration_ms: 1_840,
      tokens: 212,
      result: "waiting for approval",
    });

    const decision = await waitForQuestion(turnId);
    pendingQuestion = null;
    if (cancelledTurns.has(turnId)) {
      return;
    }
    emit("busy", { id: turnId, label: "working", on: false });
    if (decision === "reject" || decision === "quit") {
      const detail = detailFor(sessionId);
      appendMessage(sessionId, {
        role: "assistant",
        content: "Plan rejected. Nothing was written; the worker is unchanged.",
        html: "<p>Plan rejected. Nothing was written; the worker is unchanged.</p>",
        tool_calls: null,
        tool_call_id: null,
        cwd: null,
      });
      details.set(sessionId, { ...detail, status: "finished" });
      emit("notice", { level: "warn", text: "turn aborted: the plan was rejected" });
      emit("turn_ended", { status: "aborted", exit_code: 3 });
      emit("stream_closed", { reason: "turn_ended" });
      return;
    }

    emit("busy", { id: turnId, label: "writing", on: true });
    await delay(280);
    if (cancelledTurns.has(turnId)) {
      return;
    }
    emit("tool_started", {
      id: "mock_write_1",
      tool: "write_file",
      summary: "write_file internal/upload/worker.go",
      in_plan: true,
    });
    await delay(240);
    if (cancelledTurns.has(turnId)) {
      return;
    }
    emit("tool_finished", {
      id: "mock_write_1",
      ok: true,
      summary: "write_file internal/upload/worker.go",
      meta: "+3 −1",
      duration_ns: 9_000_000,
    });
    const answer = [
      "Found it: the retry timer can start before the first send is recorded, so a fast failure schedules two timers.",
      "The fix arms the retry only after the outcome is stored, which keeps one timer per attempt.",
    ];
    let streamed = "";
    for (const part of answer) {
      streamed += `${streamed.length > 0 ? "\n\n" : ""}${part}`;
      emit("text_delta", { text: part });
      await delay(180);
      if (cancelledTurns.has(turnId)) {
        return;
      }
    }
    const html = answer.map((part) => `<p>${part}</p>`).join("\n");
    appendMessage(sessionId, {
      role: "assistant",
      content: streamed,
      html,
      tool_calls: null,
      tool_call_id: null,
      cwd: null,
    });
    const detail = detailFor(sessionId);
    details.set(sessionId, {
      ...detail,
      status: "finished",
      file_changes: [
        ...detail.file_changes,
        {
          path: "internal/upload/worker.go",
          existed: true,
          before_hash: "4f1c9a0d",
          after_hash: "8b62e77f",
          diff: "--- a/internal/upload/worker.go\n+++ b/internal/upload/worker.go\n@@ -88,7 +88,8 @@\n-\tw.armRetry()\n \tw.record(outcome)\n+\tif outcome.retryable {\n+\t\tw.armRetry()\n+\t}\n",
        },
      ],
    });
    appendTrajectory(sessionId, {
      kind: "ASSISTANT",
      lane: "model",
      summary: "Arm the retry after recording",
      detail: streamed,
      start: new Date().toISOString(),
      duration_ms: 2_320,
      tokens: 188,
      result: "final answer",
    });
    emit("answer_ended", { text: streamed, kind: "final" });
    emit("diff_stat", { files: [" internal/upload/worker.go | 4 ++--"] });
    emit("file_changed", { path: "internal/upload/worker.go", kind: "write", additions: 3, deletions: 1 });
    emit("stats_ready", {
      stats: {
        steps: 4,
        rejects: 1,
        outside_plan: 0,
        mcp_calls: 0,
        reasoning_tokens: 0,
        max_step_ns: 2_320_000_000,
        prompt_tokens: 1_640,
        completion_tokens: 400,
        model_time_ns: 4_160_000_000,
        tool_time_ns: 16_000_000,
        intent: "act",
        serving: { name: "main", id: model, role: "main", remote: false },
        pricing: { remote: false },
      },
    });
    emit("notice", { level: "info", text: "history is not saved: this session lives in memory only" });
    emit("busy", { id: turnId, label: "writing", on: false });
    emit("turn_ended", { status: "finished", exit_code: 0 });
    emit("stream_closed", { reason: "turn_ended" });
    } finally {
      cancelledTurns.delete(turnId);
      if (activeTurn !== null && activeTurn.id === turnId) {
        activeTurn = null;
      }
    }
  }

  /** A turn of a chat: two searches and an answer. */
  async function runChat(turnId: string, sessionId: string, text: string, model: string): Promise<void> {
    const started = Date.now();
    activeSessionId = sessionId;
    appendMessage(sessionId, { role: "user", content: text, html: null, tool_calls: null, tool_call_id: null, cwd: null });
    emit("turn_started", { session: sessionId, intent: "act", model, role: "main", remote: false });
    const searches = ["calendar app names", "calendar app aurora look"];
    for (const [index, query] of searches.entries()) {
      emit("tool_started", { id: `mock_search_${index}`, tool: "web_search", summary: query, target: query } as StreamEventMap["tool_started"]);
      await delay(700);
      if (cancelledTurns.has(turnId)) {
        return;
      }
      emit("tool_finished", { id: `mock_search_${index}`, ok: true, summary: query, meta: "5 results", duration_ns: 700_000_000 });
    }
    const answer = "Five short names that fit the look: Skyfold, Dayglow Grid, Northweek, Halo Month and Polar Plan.";
    emit("text_delta", { text: answer });
    appendMessage(sessionId, { role: "assistant", content: answer, html: `<p>${answer}</p>`, tool_calls: null, tool_call_id: null, cwd: null });
    const detail = detailFor(sessionId);
    const seq = detail.messages.length;
    patchSummary(sessionId, { status: "finished" });
    details.set(sessionId, {
      ...detail,
      status: "finished",
      actions: [
        ...detail.actions,
        ...searches.map((query, index) => ({
          seq: seq - 1 + (index + 1) / 10, tool: "web_search", target: query, command: query, decision: "auto", is_error: false, duration_ms: 700, output: "",
        } as unknown as SessionDetail["actions"][number])),
      ],
      turns: [...(detail.turns ?? []), { user_seq: seq - 1, duration_ms: Date.now() - started } as unknown as NonNullable<SessionDetail["turns"]>[number]],
    });
    emit("answer_ended", { text: answer, kind: "final" });
    emit("turn_ended", { status: "finished", exit_code: 0 });
    emit("stream_closed", { reason: "turn_ended" });
    activeTurn = null;
  }

  function cancelTurnInternal(turnId: string): void {
    if (activeTurn === null) {
      return;
    }
    activeTurn.cancelled = true;
    cancelledTurns.add(turnId);
    emit("busy", { id: turnId, label: "working", on: false });
    emit("notice", { level: "warn", text: "turn cancelled" });
    emit("turn_ended", { status: "aborted", exit_code: 130, reason: "cancelled from the page" });
    emit("stream_closed", { reason: "cancelled" });
    activeTurn = null;
  }

  let app: Record<string, unknown> | null = {
    id: "app_mock",
    session_id: seedSession.id,
    project: "/work/atlas",
    command: "npm run dev",
    url: "http://localhost:3000",
    state: "running",
    exit_code: null,
  };

  return {
    bootstrap: async (): Promise<Bootstrap> => bootstrap,
    apps: async (): Promise<unknown> => ({ apps: app === null ? [] : [app] }),
    stopApp: async (): Promise<void> => {
      app = null;
    },
    appOutput: async (): Promise<unknown> => ({ output: "ready in 300 ms\nlistening on http://localhost:3000\n", truncated: false }),
    status: async (): Promise<StatusResponse> => ({
      models: bootstrap.models.map((model) => ({
        name: model.name,
        model: model.model,
        remote: model.remote,
        status: model.status === "up" ? "online" : model.status,
        checked_at: new Date().toISOString(),
      })),
    }),
    sessions: async (query?: SessionsQuery): Promise<SessionsResponse> => {
      const q = (query?.q ?? "").trim().toLowerCase();
      const projectFilter = query?.project ?? "all";
      const filtered = projects
        .filter((project) => projectFilter === "all" || project.id === projectFilter)
        .map((project) => ({
          ...project,
          sessions: project.sessions.filter((session) => q.length === 0 || session.title.toLowerCase().includes(q)),
        }))
        .filter((project) => project.sessions.length > 0 || q.length === 0);
      return { projects: filtered };
    },
    session: async (id: string): Promise<SessionDetail> => {
      activeSessionId = id;
      return clone(detailFor(id));
    },
    trajectory: async (id: string): Promise<TrajectoryResponse> => {
      const base = id === seedSession.id ? seedTrajectory.events : [];
      return { events: [...base, ...(liveTrajectory.get(id) ?? [])] };
    },
    createTurn: async (request: TurnRequest): Promise<TurnCreated> => {
      if (activeTurn !== null) {
        throw new ApiError(busyError.error.code, busyError.error.message, 409);
      }
      sequence += 1;
      if (request.session_id !== undefined) {
        activeSessionId = request.session_id;
      } else if (request.kind === "chat") {
        activeSessionId = `chat_mock_${sequence}`;
        const row: SessionSummary = { id: activeSessionId, kind: "chat", title: request.text, status: "active", age_ms: 0, updated_at: new Date().toISOString() };
        projects = projects.map((project) => (project.id === seedChats.id ? { ...project, sessions: [row, ...project.sessions] } : project));
      }
      const turn: TurnCreated = { turn_id: `turn_mock_${sequence}`, session_id: activeSessionId };
      activeTurn = { id: turn.turn_id, sessionId: turn.session_id, cancelled: false };
      const model = request.model !== undefined && request.model.length > 0 ? request.model : bootstrap.models[0]?.model ?? "qwen3-coder-30b";
      void (detailFor(turn.session_id).kind === "chat" ? runChat : runTurn)(turn.turn_id, turn.session_id, request.text, model);
      return turn;
    },
    openInFolder: async (id: string, workspace: string): Promise<unknown> => {
      const summary = summaryFor(id);
      if (summary?.kind !== "chat" || activeTurn?.sessionId === id) {
        throw new ApiError("conflict", "a turn is running in this session", 409);
      }
      const row: SessionSummary = { ...summary, kind: "code", cwd: workspace };
      projects = projects.map((project) => ({
        ...project,
        sessions: [...(project.workspace === workspace ? [row] : []), ...project.sessions.filter((session) => session.id !== id)],
      }));
      details.set(id, { ...detailFor(id), kind: "code" });
      return row;
    },
    activeTurn: async (): Promise<ActiveTurn | null> => {
      if (activeTurn === null) {
        return null;
      }
      const pending =
        pendingQuestion !== null && pendingQuestion.turnId === activeTurn.id ? wireQuestion() : null;
      return {
        turn_id: activeTurn.id,
        session_id: activeTurn.sessionId,
        status: "active",
        started_at: new Date().toISOString(),
        intent: "act",
        model: bootstrap.models[0]?.name ?? "main",
        pending_question: pending,
        last_event_id: `mock_${sequence}`,
      };
    },
    cancelActiveTurn: async (): Promise<void> => {
      if (activeTurn === null) {
        throw new ApiError("not_found", "there is no active turn", 404);
      }
      cancelTurnInternal(activeTurn.id);
    },
    cancelTurn: async (turnId: string): Promise<void> => {
      if (activeTurn === null || activeTurn.id !== turnId) {
        throw new ApiError("not_found", "no active turn with that id", 404);
      }
      cancelTurnInternal(turnId);
    },
    answer: async (turnId: string, request: AnswerRequest): Promise<void> => {
      if (pendingQuestion === null || pendingQuestion.turnId !== turnId) {
        throw new ApiError("not_found", "the question expired", 404);
      }
      const chosen = request.decision ?? "reject";
      pendingQuestion.resolve(chosen);
    },
    openEvents: (target: StreamTarget, handlers: StreamHandlers): (() => void) => {
      // The contract answers 204 for a session with no active turn; the dev
      // mock mirrors that as an idle callback with no registration.
      if (target.session !== undefined && activeTurn === null) {
        handlers.onIdle?.();
        return () => undefined;
      }
      openHandlers = [...openHandlers, handlers];
      handlers.onOpen?.();
      return () => {
        openHandlers = openHandlers.filter((item) => item !== handlers);
      };
    },
  };
}
