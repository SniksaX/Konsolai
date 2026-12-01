import * as React from "react";
import { ApiClient, ApiError } from "./api";
import type { WebClient } from "./api";
import { ChatView } from "./components/ChatView";
import type { DisplayMessage, LiveActivity } from "./components/ChatView";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import type { ViewTab } from "./components/TopBar";
import { TrajectoryView } from "./components/TrajectoryView";
import { ShortcutsOverlay } from "./components/ShortcutsOverlay";
import { BootError, LoadingApp } from "./components/StateViews";
import { decisionLabel, cx } from "./format";
import { isNoiseNotice } from "./stream";
import type {
  ApprovalPolicy,
  Bootstrap,
  Decision,
  ModelInfo,
  NoticeData,
  PlanData,
  ProjectGroup,
  Question,
  SessionDetail,
  StatusModel,
  StatusResponse,
  StreamFrame,
  TrajectoryResponse,
  TurnEndedData,
  TurnOutcome,
  TurnStats,
} from "./types";

type BootState =
  | { readonly phase: "loading" }
  | { readonly phase: "error"; readonly message: string }
  | { readonly phase: "ready"; readonly bootstrap: Bootstrap; readonly projects: readonly ProjectGroup[] };

interface TurnState {
  readonly id: string;
  readonly sessionId: string;
}

type StreamState = "connecting" | "live" | "idle" | "reconnecting" | "offline";

interface AnsweredQuestion {
  readonly question: Question;
  readonly label: string;
}

function turnEndedNotice(data: TurnEndedData): NoticeData {
  if (data.exit_code === 6) {
    return { level: "warn", text: "refused · exit 6: the action was refused and nothing was written" };
  }
  if (data.exit_code === 3 || data.exit_code === 130) {
    return { level: "warn", text: `aborted · exit ${data.exit_code}` };
  }
  if (data.exit_code !== 0) {
    return { level: "error", text: `failed · exit ${data.exit_code}` };
  }
  return { level: "muted", text: "finished · exit 0" };
}

function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message.length > 0) {
    return error.message;
  }
  return "unexpected error";
}

function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName.toLowerCase();
  return tag === "input" || tag === "textarea" || tag === "select" || target.isContentEditable;
}

function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    const where = error.method.length > 0 && error.path.length > 0 ? `${error.method} ${error.path}` : "";
    const status = error.status > 0 ? ` (${error.status})` : "";
    return where.length > 0 ? `${where}${status}: ${error.message}` : error.message;
  }
  return errorMessage(error);
}

function draftSession(): SessionDetail {
  const now = new Date().toISOString();
  return {
    id: "draft",
    title: "New session",
    status: "active",
    created_at: now,
    updated_at: now,
    messages: [],
    actions: [],
    file_changes: [],
  };
}

function upsertActivity(items: readonly LiveActivity[], next: LiveActivity): readonly LiveActivity[] {
  const index = items.findIndex((item) => item.id === next.id);
  if (index < 0) {
    return [...items, next];
  }
  return items.map((item) => (item.id === next.id ? next : item));
}

function activityFromTool(data: {
  readonly id: string;
  readonly tool: string;
  readonly summary?: string;
  readonly in_plan?: boolean;
}): LiveActivity {
  return {
    id: data.id,
    tool: data.tool,
    summary: data.summary ?? data.tool,
    status: "running",
    meta: null,
    durationNs: null,
    reason: null,
    inPlan: data.in_plan === true,
  };
}

export function App(): React.ReactElement {
  const [retryKey, setRetryKey] = React.useState(0);
  const [client, setClient] = React.useState<WebClient | null>(null);
  const [boot, setBoot] = React.useState<BootState>({ phase: "loading" });
  const [search, setSearch] = React.useState("");
  const [selectedId, setSelectedId] = React.useState<string | null>(null);
  const [session, setSession] = React.useState<SessionDetail | null>(null);
  const [sessionLoading, setSessionLoading] = React.useState(false);
  const [sessionError, setSessionError] = React.useState<string | null>(null);
  const [trajectory, setTrajectory] = React.useState<TrajectoryResponse | null>(null);
  const [trajectoryLoading, setTrajectoryLoading] = React.useState(false);
  const [trajectoryError, setTrajectoryError] = React.useState<string | null>(null);
  const [tab, setTab] = React.useState<ViewTab>("chat");
  const [sidebarOpen, setSidebarOpen] = React.useState(false);
  const [turn, setTurn] = React.useState<TurnState | null>(null);
  const [activity, setActivity] = React.useState<readonly LiveActivity[]>([]);
  const [plan, setPlan] = React.useState<PlanData | null>(null);
  const [question, setQuestion] = React.useState<Question | null>(null);
  const [streamText, setStreamText] = React.useState("");
  const [busyLabel, setBusyLabel] = React.useState<string | null>(null);
  const [stats, setStats] = React.useState<TurnStats | null>(null);
  const [notices, setNotices] = React.useState<readonly NoticeData[]>([]);
  const [optimisticUser, setOptimisticUser] = React.useState<string | null>(null);
  const [errorBanner, setErrorBanner] = React.useState<string | null>(null);
  const [answering, setAnswering] = React.useState(false);
  const [stopping, setStopping] = React.useState(false);
  const [outcome, setOutcome] = React.useState<TurnOutcome | null>(null);
  const [streamState, setStreamState] = React.useState<StreamState>("connecting");
  const [statusModels, setStatusModels] = React.useState<readonly StatusModel[] | null>(null);
  const [statusFailed, setStatusFailed] = React.useState(false);
  const [approvalMode, setApprovalMode] = React.useState<ApprovalPolicy>("ask");
  const [answeredQuestion, setAnsweredQuestion] = React.useState<AnsweredQuestion | null>(null);
  const [showShortcuts, setShowShortcuts] = React.useState(false);

  const selectedIdRef = React.useRef<string | null>(null);
  const pendingSessionRef = React.useRef<string | null>(null);
  const streamCursorRef = React.useRef("");
  const answeredRef = React.useRef<Set<string>>(new Set());
  const refreshRef = React.useRef<() => void>(() => undefined);
  const refreshSessionsRef = React.useRef<() => void>(() => undefined);
  const turnRef = React.useRef<TurnState | null>(null);
  const terminalSeenRef = React.useRef(false);
  const skipSessionLoadRef = React.useRef<string | null>(null);
  selectedIdRef.current = selectedId;
  turnRef.current = turn;

  const resetLive = React.useCallback((): void => {
    setActivity([]);
    setPlan(null);
    setQuestion(null);
    setStreamText("");
    setBusyLabel(null);
    setStats(null);
    setNotices([]);
    setOptimisticUser(null);
    setErrorBanner(null);
    setAnswering(false);
    setStopping(false);
    setOutcome(null);
    setAnsweredQuestion(null);
  }, []);

  // Bootstrap: the production client is ApiClient; the dev-only mock module is
  // behind import.meta.env.DEV and is not part of the production bundle.
  const loadBoot = React.useCallback(async (isCancelled: () => boolean): Promise<void> => {
    try {
      const nextClient: WebClient = import.meta.env.DEV
        ? await import("./mock").then((module) => module.createMockClient())
        : new ApiClient();
      const [bootstrap, sessions] = await Promise.all([nextClient.bootstrap(), nextClient.sessions()]);
      if (isCancelled()) {
        return;
      }
      setClient(nextClient);
      setApprovalMode(bootstrap.approval);
      setBoot({ phase: "ready", bootstrap, projects: sessions.projects });
      const first = sessions.projects.flatMap((project) => project.sessions)[0];
      if (first !== undefined) {
        setSelectedId(first.id);
      } else {
        setSession(draftSession());
      }
    } catch (error) {
      if (!isCancelled()) {
        setBoot({ phase: "error", message: describeError(error) });
      }
    }
  }, []);

  React.useEffect(() => {
    let cancelled = false;
    setBoot({ phase: "loading" });
    void loadBoot(() => cancelled);
    return () => {
      cancelled = true;
    };
  }, [loadBoot, retryKey]);

  // GET /api/status is polled while the page is visible (30 s) and on return
  // to the tab. A missing or failing endpoint marks the bootstrap "checking"
  // models unknown instead of leaving them checking forever, and keeps polling
  // so a later adapter is picked up.
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    let cancelled = false;
    let timer: number | undefined;
    const poll = async (): Promise<void> => {
      if (document.visibilityState !== "visible") {
        return;
      }
      const status = client.status;
      if (status === undefined) {
        if (!cancelled) {
          setStatusFailed(true);
        }
        return;
      }
      try {
        const response: StatusResponse = await status.call(client);
        if (!cancelled) {
          setStatusModels(response.models);
          setStatusFailed(false);
        }
      } catch {
        // Optional endpoint: show unknown instead of a permanent "checking".
        if (!cancelled) {
          setStatusFailed(true);
        }
      }
    };
    void poll();
    const onVisibility = (): void => {
      if (document.visibilityState === "visible") {
        void poll();
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    timer = window.setInterval(() => {
      if (document.visibilityState === "visible") {
        void poll();
      }
    }, 30000);
    return () => {
      cancelled = true;
      if (timer !== undefined) {
        window.clearInterval(timer);
      }
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [client, retryKey]);

  // Load the selected session first, then its trajectory. The trajectory
  // endpoint is optional while the server finishes the live adapter: a 404 or
  // 501 falls back to the committed sample instead of failing the session.
  React.useEffect(() => {
    if (client === null || selectedId === null) {
      return;
    }
    if (skipSessionLoadRef.current === selectedId) {
      // refreshAfterTurn already put this session on screen; keeping the live
      // notices and the outcome avoids wiping them mid-refresh.
      skipSessionLoadRef.current = null;
      return;
    }
    let cancelled = false;
    setSessionLoading(true);
    setSessionError(null);
    setTrajectory(null);
    setTrajectoryError(null);
    setOutcome(null);
    setAnswering(false);
    setStopping(false);
    answeredRef.current = new Set();
    streamCursorRef.current = "";
    resetLive();
    void (async (): Promise<void> => {
      try {
        const detail = await client.session(selectedId);
        if (cancelled) {
          return;
        }
        setSession(detail);
        setSessionLoading(false);
      } catch (error) {
        if (!cancelled) {
          setSessionError(describeError(error));
          setSessionLoading(false);
        }
        return;
      }
      try {
        const trail = await client.trajectory(selectedId);
        if (cancelled) {
          return;
        }
        setTrajectory(trail);
      } catch (error) {
        if (cancelled) {
          return;
        }
        if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
          // The adapter is allowed to be absent: an empty trajectory, not a
          // sample and not a spurious error banner.
          setTrajectory({ events: [] });
        } else {
          setTrajectoryError(describeError(error));
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [client, selectedId, resetLive]);

  // The sidebar list is refreshed on its own (e.g. at turn_started) so the new
  // session appears while the live turn keeps the selected session untouched.
  const refreshSessions = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    void client
      .sessions()
      .then((sessions) => {
        setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects: sessions.projects } : previous));
      })
      .catch(() => undefined);
  }, [client]);
  refreshSessionsRef.current = refreshSessions;

  // After a turn: reload the list and the turn's session (the one named by
  // turn_started or the POST answer, else the selected one). With no known id
  // the conversation on screen is left alone: never fall back to the first
  // session, which would jump to an old finished conversation.
  const refreshAfterTurn = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    void (async (): Promise<void> => {
      try {
        const sessions = await client.sessions();
        setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects: sessions.projects } : previous));
        const pending = pendingSessionRef.current;
        const known = selectedIdRef.current;
        const target = pending !== null && pending.length > 0 ? pending : known;
        if (target === null || target.length === 0) {
          setBusyLabel(null);
          setAnswering(false);
          setStopping(false);
          return;
        }
        const detail = await client.session(target);
        setSession(detail);
        setSessionError(null);
        setSessionLoading(false);
        // Clear the optimistic bubble and the streamed text only now that the
        // stored session is on screen, so no duplicate answer flashes.
        setOptimisticUser(null);
        setStreamText("");
        setBusyLabel(null);
        setAnswering(false);
        setStopping(false);
        if (known !== target) {
          // Select the turn's session without re-running the load effect: the
          // live notices and the outcome must stay on screen.
          skipSessionLoadRef.current = target;
          setSelectedId(target);
        }
        try {
          const trail = await client.trajectory(target);
          setTrajectory(trail);
          setTrajectoryError(null);
        } catch (error) {
          if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
            setTrajectory({ events: [] });
            setTrajectoryError(null);
          } else {
            setTrajectoryError(describeError(error));
          }
        }
      } catch (error) {
        setErrorBanner(describeError(error));
        setStopping(false);
      }
    })();
  }, [client]);
  refreshRef.current = refreshAfterTurn;

  const applyEvent = React.useCallback((frame: StreamFrame): void => {
    switch (frame.type) {
      case "turn_started":
        if (frame.data.session !== undefined && frame.data.session.length > 0) {
          pendingSessionRef.current = frame.data.session;
        }
        refreshSessionsRef.current();
        setActivity([]);
        setOutcome(null);
        setStreamState("live");
        setAnswering(false);
        setStopping(false);
        break;
      case "busy":
        setBusyLabel(frame.data.on ? frame.data.label ?? "working" : null);
        break;
      case "tool_started":
        setActivity((items) => upsertActivity(items, activityFromTool(frame.data)));
        break;
      case "tool_finished":
        setActivity((items) =>
          upsertActivity(items, {
            id: frame.data.id,
            tool: items.find((item) => item.id === frame.data.id)?.tool ?? "tool",
            summary: frame.data.summary ?? "tool",
            status: frame.data.ok ? "ok" : "error",
            meta: frame.data.meta ?? null,
            durationNs: frame.data.duration_ns,
            reason: null,
            inPlan: false,
          }),
        );
        break;
      case "tool_rejected":
        setActivity((items) =>
          upsertActivity(items, {
            id: frame.data.id,
            tool: frame.data.tool,
            summary: frame.data.args ?? frame.data.tool,
            status: "rejected",
            meta: null,
            durationNs: null,
            reason: frame.data.reason,
            inPlan: false,
          }),
        );
        break;
      case "plan_shown":
        setPlan(frame.data.plan);
        break;
      case "confirm_required":
        if (!answeredRef.current.has(frame.data.question.question_id)) {
          setQuestion(frame.data.question);
        }
        break;
      case "question": {
        if (answeredRef.current.has(frame.data.question_id)) {
          break;
        }
        setQuestion({
          question_id: frame.data.question_id,
          kind: frame.data.kind,
          title: frame.data.title,
          detail: frame.data.detail,
          choices: frame.data.choices,
        });
        break;
      }
      case "text_delta":
        setStreamText((text) => text + frame.data.text);
        break;
      case "answer_ended":
        if (frame.data.text.length > 0) {
          setStreamText(frame.data.text);
        }
        break;
      case "diff_stat":
        setActivity((items) => [
          ...items,
          {
            id: `diff_${items.length}`,
            tool: "diff",
            summary: `${frame.data.files.length} changed file${frame.data.files.length === 1 ? "" : "s"}`,
            status: "ok",
            meta: null,
            durationNs: null,
            reason: null,
            inPlan: false,
          },
        ]);
        break;
      case "file_changed":
        setActivity((items) => [
          ...items,
          {
            id: `file_${items.length}`,
            tool: "file",
            summary: `${frame.data.path} (${frame.data.kind ?? "changed"})`,
            status: "ok",
            meta: `+${frame.data.additions ?? 0} −${frame.data.deletions ?? 0}`,
            durationNs: null,
            reason: null,
            inPlan: false,
          },
        ]);
        break;
      case "stats_ready":
        setStats(frame.data.stats);
        break;
      case "notice":
        setNotices((items) => [...items, frame.data]);
        break;
      case "turn_ended":
        terminalSeenRef.current = true;
        setOutcome({ status: frame.data.status, exitCode: frame.data.exit_code });
        setTurn(null);
        setBusyLabel(null);
        setQuestion(null);
        setAnswering(false);
        setStopping(false);
        setNotices((items) => [...items, turnEndedNotice(frame.data)]);
        refreshRef.current();
        break;
      case "context_reset":
        setNotices((items) => [
          ...items,
          { level: "warn", text: frame.data.reason ?? "the event stream restarted; resynchronising the session" },
        ]);
        refreshRef.current();
        break;
      case "stream_closed":
        terminalSeenRef.current = true;
        break;
    }
  }, []);

  // Only the active turn has a stream. A finished session has no live stream,
  // so a finished turn is never replayed into the page in a reconnect loop.
  // ApiClient drops duplicate ids, stops for good on a terminal frame and
  // reconnects with Last-Event-ID only while the policy allows.
  const eventHandlerRef = React.useRef<(frame: StreamFrame) => void>(applyEvent);
  eventHandlerRef.current = applyEvent;
  const onStreamOpen = React.useCallback((): void => {
    setStreamState("live");
  }, []);
  const onStreamIdle = React.useCallback((): void => {
    setStreamState("idle");
  }, []);
  const onStreamReconnect = React.useCallback((): void => {
    setStreamState("reconnecting");
  }, []);
  const onTurnStreamError = React.useCallback((error: Error): void => {
    setStreamState(error instanceof ApiError && (error.status === 401 || error.status === 403) ? "offline" : "reconnecting");
    setErrorBanner(describeError(error));
  }, []);
  const onTurnStreamClosed = React.useCallback((): void => {
    setStreamState("idle");
    if (terminalSeenRef.current) {
      // turn_ended already settled the turn and refreshed the session.
      return;
    }
    if (turnRef.current === null) {
      return;
    }
    // The stream closed while the turn still looked active: settle it so the
    // UI cannot stay "running", then reload the stored session.
    setTurn(null);
    setBusyLabel(null);
    setQuestion(null);
    setStopping(false);
    setAnswering(false);
    refreshRef.current();
  }, []);
  const handleStreamFrame = React.useCallback((frame: StreamFrame): void => {
    if (frame.id !== null) {
      streamCursorRef.current = frame.id;
    }
    eventHandlerRef.current(frame);
  }, []);
  const turnId = turn?.id ?? null;
  const turnStream = turnId !== null && turnId !== "pending" ? turnId : null;
  React.useEffect(() => {
    if (client === null || turnStream === null) {
      return;
    }
    const cursor = streamCursorRef.current;
    terminalSeenRef.current = false;
    setStreamState("connecting");
    const close = client.openEvents(
      { turn: turnStream, ...(cursor.length > 0 ? { lastEventId: cursor } : {}) },
      {
        onEvent: handleStreamFrame,
        onOpen: onStreamOpen,
        onIdle: onStreamIdle,
        onReconnect: onStreamReconnect,
        onClosed: onTurnStreamClosed,
        onError: onTurnStreamError,
      },
    );
    return close;
  }, [client, turnStream, handleStreamFrame, onStreamOpen, onStreamIdle, onStreamReconnect, onTurnStreamClosed, onTurnStreamError]);

  const sendTurn = React.useCallback(
    (text: string, model: string): void => {
      if (client === null || session === null || turn !== null) {
        return;
      }
      resetLive();
      setOptimisticUser(text);
      setOutcome(null);
      streamCursorRef.current = "";
      terminalSeenRef.current = false;
      pendingSessionRef.current = null;
      const continueSession = selectedIdRef.current;
      setTurn({ id: "pending", sessionId: continueSession ?? "" });
      void client
        .createTurn({
          text,
          model,
          approval: approvalMode,
          ...(continueSession !== null ? { session_id: continueSession } : {}),
        })
        .then((created) => {
          // The POST may answer with an empty id (the core creates it inside
          // the turn): never lose a pending id already learned from the stream.
          if (created.session_id.length > 0) {
            pendingSessionRef.current = created.session_id;
          }
          setTurn({ id: created.turn_id, sessionId: created.session_id.length > 0 ? created.session_id : continueSession ?? "" });
        })
        .catch((error: unknown) => {
          setTurn(null);
          setOptimisticUser(null);
          if (error instanceof ApiError && error.code === "busy") {
            setErrorBanner("POST /api/turns (409): one turn is already running in this process. Wait for it to finish or stop it, then try again.");
            return;
          }
          setErrorBanner(describeError(error));
        });
    },
    [client, session, turn, resetLive, approvalMode],
  );

  const answerQuestion = React.useCallback(
    (decision: Decision): void => {
      if (client === null || turn === null || question === null || answering) {
        return;
      }
      if (turn.id === "pending") {
        setErrorBanner("The turn is still starting; answer the question again in a moment.");
        return;
      }
      const target = question;
      const choiceIndex = target.choices.findIndex((choice) => choice.decision === decision);
      const label = choiceIndex >= 0 ? target.choices[choiceIndex]?.label ?? decisionLabel(decision) : decisionLabel(decision);
      answeredRef.current.add(target.question_id);
      setAnswering(true);
      void client
        .answer(turn.id, {
          question_id: target.question_id,
          decision,
          ...(choiceIndex >= 0 ? { choice: choiceIndex } : {}),
        })
        .then(() => {
          setAnswering(false);
          setQuestion(null);
          setAnsweredQuestion({ question: target, label });
        })
        .catch((error: unknown) => {
          answeredRef.current.delete(target.question_id);
          setAnswering(false);
          if (error instanceof ApiError && (error.code === "not_found" || error.status === 404)) {
            setQuestion(null);
            setErrorBanner("That question already expired; the turn may already be running.");
            return;
          }
          setErrorBanner(describeError(error));
        });
    },
    [client, turn, question, answering],
  );

  const stopTurn = React.useCallback((): void => {
    if (client === null || turn === null || stopping) {
      return;
    }
    if (turn.id === "pending") {
      setErrorBanner("The turn is still starting; press Stop again in a moment.");
      return;
    }
    setStopping(true);
    setBusyLabel("stopping");
    void client
      .cancelTurn(turn.id)
      .catch((error: unknown) => {
        setStopping(false);
        if (error instanceof ApiError && (error.code === "not_found" || error.status === 404)) {
          setTurn(null);
          setBusyLabel(null);
          setErrorBanner("The turn already finished before the cancel reached the server.");
          return;
        }
        setErrorBanner(describeError(error));
      });
  }, [client, turn, stopping]);

  const selectSession = React.useCallback(
    (id: string): void => {
      if (turn !== null) {
        return;
      }
      setSelectedId(id);
      setSidebarOpen(false);
      setTab("chat");
      setOutcome(null);
      setStreamState("connecting");
      setAnsweredQuestion(null);
    },
    [turn],
  );

  const newSession = React.useCallback((): void => {
    if (turn !== null) {
      return;
    }
    setSelectedId(null);
    setSession(draftSession());
    setTrajectory(null);
    setTrajectoryError(null);
    setAnsweredQuestion(null);
    setTab("chat");
    setSidebarOpen(false);
    setOutcome(null);
    setStreamState("connecting");
    streamCursorRef.current = "";
    setAnsweredQuestion(null);
    setTurn(null);
    resetLive();
  }, [resetLive, turn]);

  const refreshTrajectory = React.useCallback((): void => {
    if (client === null || selectedId === null) {
      return;
    }
    setTrajectoryLoading(true);
    setTrajectoryError(null);
    void client
      .trajectory(selectedId)
      .then((trail) => {
        setTrajectory(trail);
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
          setTrajectory({ events: [] });
        } else {
          setTrajectoryError(describeError(error));
        }
      })
      .finally(() => {
        setTrajectoryLoading(false);
      });
  }, [client, selectedId]);

  // Opening the trajectory tab loads it when the selection pass could not.
  React.useEffect(() => {
    if (tab !== "trajectory" || client === null || selectedId === null || trajectory !== null || trajectoryLoading) {
      return;
    }
    refreshTrajectory();
  }, [tab, client, selectedId, trajectory, trajectoryLoading, refreshTrajectory]);

  // Keyboard: ⌘/Ctrl+K search, ⌘/Ctrl+N new session, ? shortcuts,
  // Esc closes the overlay/sidebar or stops a turn.
  React.useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      const command = event.metaKey || event.ctrlKey;
      if (event.key === "Escape" && showShortcuts) {
        event.preventDefault();
        setShowShortcuts(false);
        return;
      }
      if (event.key === "?" && !isTypingTarget(event.target) && !command) {
        event.preventDefault();
        setShowShortcuts(true);
        return;
      }
      if (command && event.key.toLowerCase() === "k") {
        event.preventDefault();
        document.getElementById("session-search")?.focus();
        return;
      }
      if (command && event.key.toLowerCase() === "n") {
        event.preventDefault();
        newSession();
        return;
      }
      if (event.key === "Escape") {
        if (turn !== null) {
          stopTurn();
        } else if (sidebarOpen) {
          setSidebarOpen(false);
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [turn, sidebarOpen, stopTurn, newSession, showShortcuts]);

  if (boot.phase === "loading") {
    return <LoadingApp />;
  }
  if (boot.phase === "error") {
    return (
      <BootError
        message={boot.message}
        onRetry={() => {
          setRetryKey((key) => key + 1);
        }}
      />
    );
  }

  const bootstrap = boot.bootstrap;
  // Without a working /api/status, a bootstrap model still "checking" is shown
  // as unknown (muted) instead of checking forever.
  const displayModels: readonly ModelInfo[] =
    statusFailed
      ? bootstrap.models.map((model) => (model.status === "checking" ? { ...model, status: "unknown" } : model))
      : statusModels !== null
        ? statusModels.map(({ name, model, remote, status }) => ({ name, model, remote, status }))
        : bootstrap.models;
  const visibleNotices = notices.filter((notice) => !isNoiseNotice(notice.text));
  const normalizedSearch = search.trim().toLowerCase();
  const visibleProjects = boot.projects
    .map((project) => ({
      ...project,
      sessions: project.sessions.filter((item) => normalizedSearch.length === 0 || item.title.toLowerCase().includes(normalizedSearch)),
    }))
    .filter((project) => project.sessions.length > 0 || normalizedSearch.length === 0);

  const displayMessages: readonly DisplayMessage[] = [
    ...(session?.messages ?? []).map((message) => ({
      seq: message.seq,
      role: message.role,
      content: message.content,
      html: message.html,
      live: false,
    })),
    ...(optimisticUser !== null
      ? [{ seq: Number.MAX_SAFE_INTEGER, role: "user" as const, content: optimisticUser, html: null, live: true }]
      : []),
  ];

  const regenerate = (): void => {
    const lastUser = [...(session?.messages ?? [])].reverse().find((message) => message.role === "user");
    if (lastUser !== undefined) {
      sendTurn(lastUser.content, bootstrap.models[0]?.name ?? "main");
    }
  };

  return (
    <div className={cx("shell", sidebarOpen && "shell--sidebar-open")}>
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      <Sidebar
        bootstrap={bootstrap}
        models={displayModels}
        projects={visibleProjects}
        selectedId={selectedId}
        search={search}
        onSearch={setSearch}
        onSelect={selectSession}
        onNewSession={newSession}
        onClose={() => {
          setSidebarOpen(false);
        }}
      />
      <button
        type="button"
        className="shell__backdrop"
        aria-label="Close sessions"
        onClick={() => {
          setSidebarOpen(false);
        }}
      />
      <main className="main" id="main">
        <TopBar
          bootstrap={bootstrap}
          models={displayModels}
          session={session}
          tab={tab}
          turnActive={turn !== null}
          streamState={turn === null ? "idle" : streamState}
          onTab={setTab}
          onToggleSidebar={() => {
            setSidebarOpen((open) => !open);
          }}
          onNewSession={newSession}
        />
        {errorBanner !== null ? (
          <div className="banner banner--error" role="alert">
            <span>{errorBanner}</span>
            <button
              type="button"
              className="button button--ghost button--small"
              onClick={() => {
                setErrorBanner(null);
              }}
            >
              Dismiss
            </button>
          </div>
        ) : null}
        <div className="main__body">
          {tab === "chat" ? (
            sessionError !== null ? (
              <div className="error-state" role="alert">
                <h2>Could not load the session</h2>
                <p>{sessionError}</p>
                <button type="button" className="button button--primary" onClick={() => {
                  setRetryKey((key) => key + 1);
                }}>
                  Retry
                </button>
              </div>
            ) : (
              <ChatView
                bootstrap={bootstrap}
                session={session}
                loading={sessionLoading}
                messages={displayMessages}
                activity={activity}
                plan={plan}
                question={question}
                streamText={streamText}
                busyLabel={busyLabel}
                stats={stats}
                notices={visibleNotices}
                turnActive={turn !== null}
                history={bootstrap.history}
                answering={answering}
                stopping={stopping}
                outcome={outcome}
                answeredQuestion={answeredQuestion}
                approvalMode={approvalMode}
                onApprovalChange={setApprovalMode}
                onSend={(text, model) => {
                  sendTurn(text, model);
                }}
                onStop={stopTurn}
                onAnswer={answerQuestion}
                onRegenerate={regenerate}
                onOpenTrajectory={() => {
                  setTab("trajectory");
                }}
              />
            )
          ) : (
            <TrajectoryView
              trajectory={trajectory}
              session={session}
              loading={trajectoryLoading}
              error={trajectoryError}
              onRefresh={refreshTrajectory}
              onBackToChat={() => {
                setTab("chat");
              }}
            />
          )}
        </div>
      </main>
      {showShortcuts ? (
        <ShortcutsOverlay
          onClose={() => {
            setShowShortcuts(false);
          }}
        />
      ) : null}
    </div>
  );
}
