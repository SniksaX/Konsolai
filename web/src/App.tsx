import * as React from "react";
import { ApiClient, ApiError } from "./api";
import type { StreamCloseReason, WebClient } from "./api";
import { ChatView } from "./components/ChatView";
import type { DisplayMessage } from "./components/ChatView";
import { ChangesView } from "./components/ChangesView";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { ClearHistoryDialog, DeleteSessionDialog } from "./components/HistoryDialogs";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import type { ViewTab } from "./components/TopBar";
import { TrajectoryView } from "./components/TrajectoryView";
import { ShortcutsOverlay } from "./components/ShortcutsOverlay";
import { BootError, LoadingApp } from "./components/StateViews";
import {
  beginCommandRun,
  failCommandRun,
  finishCommandRun,
  readCommandList,
  readCommandResult,
} from "./commands";
import type { CommandRun } from "./commands";
import {
  clearSummaryText,
  findSession,
  firstSessionId,
  readClearCounts,
  readClearMetadata,
  removeSessionFromProjects,
  readRenamedTitle,
  renameSessionInProjects,
  sessionIdAfterDelete,
  sessionTitleOf,
  validateTitle,
} from "./history";
import { canLoadOlder, prependOlderPage } from "./session";
import { decisionLabel, cx } from "./format";
import { isNoiseNotice } from "./stream";
import {
  attachActiveTurn,
  beginTurn,
  clearActiveTurn,
  clearQuestion,
  createLiveState,
  markTurnId,
  healPendingQuestion,
  liveTurnCounts,
  readActiveTurn,
  toolNameByCallID,
  recordAnswer,
  reduceLive,
  setOptimisticUser,
  setReconnecting,
  setStopping,
  shouldRestartStream,
  tickLive,
  visibleTrajectory,
} from "./live";
import type { LiveState, LiveTurn } from "./live";
import type {
  ActiveTurn,
  ApprovalPolicy,
  Bootstrap,
  ClearMetadata,
  ClearScope,
  CommandInfo,
  Decision,
  ModelInfo,
  ProjectGroup,
  SessionDetail,
  SessionSummary,
  StatusModel,
  StatusResponse,
  StreamFrame,
  TrajectoryResponse,
} from "./types";

type BootState =
  | { readonly phase: "loading" }
  | { readonly phase: "error"; readonly message: string }
  | { readonly phase: "ready"; readonly bootstrap: Bootstrap; readonly projects: readonly ProjectGroup[] };

type StreamState = "connecting" | "live" | "idle" | "reconnecting" | "offline";

interface BannerAction {
  readonly label: string;
  readonly onClick: () => void;
}

interface Banner {
  readonly message: string;
  readonly actions: readonly BannerAction[];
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

function displayMessagesFor(session: SessionDetail | null, optimisticUser: string | null): readonly DisplayMessage[] {
  const messages: DisplayMessage[] = [];
  const stored = session !== null && Array.isArray(session.messages) ? session.messages : [];
  const toolNames = toolNameByCallID(stored);
  for (const message of stored) {
    if (message.role === "tool" && message.tool_call_id !== null && toolNames.get(message.tool_call_id) === "finish") {
      // A finish call's reply is the turn's summary line, never a failed or
      // synthetic "not executed" tool row.
      messages.push({
        seq: typeof message.seq === "number" ? message.seq : messages.length + 1,
        role: "summary",
        content: typeof message.content === "string" && message.content.trim().length > 0 ? message.content : "turn ended",
        html: null,
        toolCalls: null,
        live: false,
      });
      continue;
    }
    messages.push({
      seq: typeof message.seq === "number" ? message.seq : messages.length + 1,
      role: message.role,
      content: typeof message.content === "string" ? message.content : "",
      html: typeof message.html === "string" && message.html.length > 0 ? message.html : null,
      toolCalls: Array.isArray(message.tool_calls) ? message.tool_calls : null,
      serverTruncated: message.content_truncated === true,
      live: false,
    });
  }
  if (optimisticUser !== null) {
    messages.push({
      seq: Number.MAX_SAFE_INTEGER,
      role: "user",
      content: optimisticUser,
      html: null,
      toolCalls: null,
      live: true,
    });
  }
  return messages;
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
  const [live, setLive] = React.useState<LiveState>(() => createLiveState());
  const [serverTurn, setServerTurn] = React.useState<ActiveTurn | null>(null);
  const [streamState, setStreamState] = React.useState<StreamState>("idle");
  const [streamEpoch, setStreamEpoch] = React.useState(0);
  const [statusModels, setStatusModels] = React.useState<readonly StatusModel[] | null>(null);
  const [statusFailed, setStatusFailed] = React.useState(false);
  const [approvalMode, setApprovalMode] = React.useState<ApprovalPolicy>("ask");
  const [answering, setAnswering] = React.useState(false);
  const [banner, setBanner] = React.useState<Banner | null>(null);
  const [showShortcuts, setShowShortcuts] = React.useState(false);
  const [clock, setClock] = React.useState(() => Date.now());
  // WEB-18 P1: slash commands and their rendered result cards.
  const [commands, setCommands] = React.useState<readonly CommandInfo[]>([]);
  const [commandRuns, setCommandRuns] = React.useState<readonly CommandRun[]>([]);
  // WEB-18 P4: history management state.
  const [renameId, setRenameId] = React.useState<string | null>(null);
  const [renameValue, setRenameValue] = React.useState("");
  const [renameBusy, setRenameBusy] = React.useState(false);
  const [deleteTarget, setDeleteTarget] = React.useState<SessionSummary | null>(null);
  const [deleteBusy, setDeleteBusy] = React.useState(false);
  const [clearOpen, setClearOpen] = React.useState(false);
  const [clearMetadata, setClearMetadata] = React.useState<ClearMetadata | null>(null);
  const [clearLoading, setClearLoading] = React.useState(false);
  const [clearError, setClearError] = React.useState<string | null>(null);
  const [clearScope, setClearScope] = React.useState<ClearScope>("project");
  const [clearTyped, setClearTyped] = React.useState("");
  const [clearIncludeFacts, setClearIncludeFacts] = React.useState(false);
  const [clearBusy, setClearBusy] = React.useState(false);
  // R2 paging: an older message page is loading or was requested.
  const [olderLoading, setOlderLoading] = React.useState(false);

  const selectedIdRef = React.useRef<string | null>(null);
  const pendingSessionRef = React.useRef<string | null>(null);
  const streamCursorRef = React.useRef("");
  const terminalSeenRef = React.useRef(false);
  const skipSessionLoadRef = React.useRef<string | null>(null);
  const refreshRef = React.useRef<() => void>(() => undefined);
  const refreshSessionsRef = React.useRef<() => void>(() => undefined);
  const reattachRef = React.useRef<(nextClient: WebClient, active: unknown) => void>(() => undefined);
  const liveRef = React.useRef<LiveState>(live);
  const serverTurnRef = React.useRef<ActiveTurn | null>(serverTurn);
  const activeApiMissingRef = React.useRef(false);
  const streamStateRef = React.useRef<StreamState>(streamState);
  const projectsRef = React.useRef<readonly ProjectGroup[]>([]);
  const dialogOpenRef = React.useRef(false);
  const commandIdRef = React.useRef(0);
  const lastFrameAtRef = React.useRef(Date.now());
  const healBusyRef = React.useRef(false);
  selectedIdRef.current = selectedId;
  liveRef.current = live;
  serverTurnRef.current = serverTurn;
  streamStateRef.current = streamState;
  projectsRef.current = boot.phase === "ready" ? boot.projects : projectsRef.current;
  dialogOpenRef.current = deleteTarget !== null || clearOpen;

  const resetLive = React.useCallback((): void => {
    setLive(createLiveState());
    setAnswering(false);
  }, []);

  // False while a turn is being followed; the composer, session switching and
  // the top bar all read this single truth instead of a local "busy" flag.
  const turnActive = live.turn !== null || serverTurn !== null;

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
      const projectGroups: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
      setClient(nextClient);
      setApprovalMode(bootstrap.approval);
      setBoot({ phase: "ready", bootstrap, projects: projectGroups });
      // P1: the commands registry is optional; a 501/404 keeps the static
      // display-only palette instead of blocking the page.
      if (nextClient.commands !== undefined) {
        void nextClient
          .commands()
          .then((raw) => {
            if (!isCancelled()) {
              setCommands(readCommandList(raw));
            }
          })
          .catch(() => {
            if (!isCancelled()) {
              setCommands([]);
            }
          });
      }
      // C2: a reload or a new tab must reattach to a turn that is still
      // running, from bootstrap if the server embedded it, else from
      // GET /api/turns/active.
      let activeSnapshot = readActiveTurn(bootstrap.active_turn);
      const probe = nextClient.activeTurn;
      if (activeSnapshot === null && probe !== undefined) {
        try {
          activeSnapshot = await probe.call(nextClient);
        } catch {
          activeSnapshot = null;
        }
      }
      if (isCancelled()) {
        return;
      }
      if (activeSnapshot !== null && activeSnapshot.session_id.length > 0) {
        reattachRef.current(nextClient, activeSnapshot);
        return;
      }
      // The poll effect may have reattached while the probe above was in
      // flight; never overwrite a session that is already being followed.
      if (selectedIdRef.current !== null || liveRef.current.turn !== null) {
        return;
      }
      const first = projectGroups
        .flatMap((project) => (Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : []))
        .find((item: SessionSummary | null | undefined) => item !== null && item !== undefined && typeof item === "object");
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

  // C2/C3: ask GET /api/turns/active on load, on focus, on return to the tab
  // and while idle, so an external tab's turn is visible here (Stop + reattach)
  // and a missed turn_ended does not leave this tab blind.
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    const probe = client.activeTurn;
    if (probe === undefined) {
      activeApiMissingRef.current = true;
      return;
    }
    activeApiMissingRef.current = false;
    let cancelled = false;
    let inFlight = false;
    let timer: number | undefined;
    const poll = async (): Promise<void> => {
      if (cancelled || inFlight || document.visibilityState !== "visible") {
        return;
      }
      inFlight = true;
      let next: ActiveTurn | null = null;
      try {
        next = await probe.call(client);
      } catch (error) {
        if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
          activeApiMissingRef.current = true;
        }
        inFlight = false;
        return;
      }
      inFlight = false;
      if (cancelled) {
        return;
      }
      if (next === null) {
        if (serverTurnRef.current !== null) {
          serverTurnRef.current = null;
          setServerTurn(null);
        }
        if (liveRef.current.stopping) {
          setLive((previous) => setStopping(previous, false));
        }
        return;
      }
      const followed = liveRef.current.turn;
      if (followed !== null && followed.id === next.turn_id) {
        if (serverTurnRef.current?.turn_id !== next.turn_id) {
          serverTurnRef.current = next;
          setServerTurn(next);
        }
        return;
      }
      if (serverTurnRef.current?.turn_id === next.turn_id) {
        return;
      }
      serverTurnRef.current = next;
      setServerTurn(next);
      reattachRef.current(client, next);
    };
    const onVisibility = (): void => {
      if (document.visibilityState === "visible") {
        void poll();
      }
    };
    void poll();
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("focus", onVisibility);
    timer = window.setInterval(() => {
      void poll();
    }, 4000);
    return () => {
      cancelled = true;
      if (timer !== undefined) {
        window.clearInterval(timer);
      }
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("focus", onVisibility);
    };
  }, [client, retryKey]);

  // Load the selected session first, then its trajectory. The trajectory
  // endpoint is optional while the server finishes the live adapter: a 404 or
  // 501 falls back to an empty trajectory instead of failing the session.
  React.useEffect(() => {
    if (client === null || selectedId === null) {
      return;
    }
    if (skipSessionLoadRef.current === selectedId) {
      // reattachTurn already put this session and the live turn on screen;
      // keeping them avoids wiping the notices, the question and the outcome.
      skipSessionLoadRef.current = null;
      return;
    }
    let cancelled = false;
    setSessionLoading(true);
    setSessionError(null);
    setTrajectory(null);
    setTrajectoryError(null);
    setAnswering(false);
    setStreamState("idle");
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
        const activeSnapshot = readActiveTurn(detail.active_turn);
        if (activeSnapshot !== null && liveRef.current.turn === null) {
          reattachRef.current(client, activeSnapshot);
          return;
        }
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
        const projects: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
        setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects } : previous));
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
        const projects: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
        setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects } : previous));
        const pending = pendingSessionRef.current;
        const known = selectedIdRef.current;
        const target = pending !== null && pending.length > 0 ? pending : known;
        if (target === null || target.length === 0) {
          setLive((previous) => ({ ...previous, optimisticUser: null, busyLabel: null, stopping: false }));
          setAnswering(false);
          return;
        }
        const detail = await client.session(target);
        setSession(detail);
        setSessionError(null);
        setSessionLoading(false);
        // Clear the optimistic bubble and the streamed text only now that the
        // stored session is on screen, so no duplicate answer flashes.
        setLive((previous) => ({ ...previous, optimisticUser: null, streamText: "", busyLabel: null, stopping: false }));
        setAnswering(false);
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
        setBanner({ message: describeError(error), actions: [] });
        setLive((previous) => setStopping(previous, false));
      }
    })();
  }, [client]);
  refreshRef.current = refreshAfterTurn;

  // The server says the turn is over (204 or a probe answer). Settle the local
  // view and reload the stored session; never invent an outcome.
  const handleServerIdle = React.useCallback((): void => {
    setStreamState("idle");
    if (terminalSeenRef.current) {
      return;
    }
    if (liveRef.current.turn === null && liveRef.current.stopping === false) {
      refreshRef.current();
      return;
    }
    setLive((previous) => clearActiveTurn(previous, "the server reported no active turn; reloaded the stored session"));
    serverTurnRef.current = null;
    setServerTurn(null);
    setAnswering(false);
    refreshRef.current();
  }, []);

  const reattachTurn = React.useCallback((nextClient: WebClient, incoming: unknown): void => {
    const active = readActiveTurn(incoming);
    if (active === null) {
      return;
    }
    const followed = liveRef.current.turn;
    if (followed !== null && followed.id === active.turn_id) {
      // Already following this turn: do not rebuild the live view, but reopen
      // the stream if a previous connection stopped for good.
      serverTurnRef.current = active;
      setServerTurn(active);
      if (followed.pending) {
        setLive((previous) => markTurnId(previous, active.turn_id, active.session_id));
      }
      if (shouldRestartStream(streamStateRef.current)) {
        setStreamEpoch((epoch) => epoch + 1);
      }
      return;
    }
    serverTurnRef.current = active;
    setServerTurn(active);
    setBanner(null);
    setAnswering(false);
    setStreamState("connecting");
    terminalSeenRef.current = false;
    streamCursorRef.current = "";
    pendingSessionRef.current = active.session_id.length > 0 ? active.session_id : null;
    setLive(attachActiveTurn(active));
    if (active.session_id.length > 0) {
      if (selectedIdRef.current !== active.session_id) {
        skipSessionLoadRef.current = active.session_id;
        setSelectedId(active.session_id);
      }
      void (async (): Promise<void> => {
        try {
          const detail = await nextClient.session(active.session_id);
          setSession(detail);
          setSessionLoading(false);
          setSessionError(null);
        } catch (error) {
          setSessionError(describeError(error));
          setSessionLoading(false);
        }
        try {
          const trail = await nextClient.trajectory(active.session_id);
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
      })();
    } else {
      setSession(draftSession());
    }
  }, []);
  reattachRef.current = reattachTurn;

  const applyFrame = React.useCallback((frame: StreamFrame): void => {
    lastFrameAtRef.current = Date.now();
    if (frame.id !== null) {
      streamCursorRef.current = frame.id;
    }
    setLive((previous) => reduceLive(previous, frame));
    switch (frame.type) {
      case "turn_started":
        refreshSessionsRef.current();
        break;
      case "turn_ended":
        terminalSeenRef.current = true;
        serverTurnRef.current = null;
        setServerTurn(null);
        setAnswering(false);
        refreshRef.current();
        break;
      case "stream_closed":
        terminalSeenRef.current = true;
        break;
      case "context_reset":
        refreshRef.current();
        break;
      default:
        break;
    }
  }, []);
  const eventHandlerRef = React.useRef<(frame: StreamFrame) => void>(applyFrame);
  eventHandlerRef.current = applyFrame;
  const handleStreamFrame = React.useCallback((frame: StreamFrame): void => {
    eventHandlerRef.current(frame);
  }, []);

  const onStreamOpen = React.useCallback((): void => {
    setStreamState("live");
  }, []);
  const onStreamReconnect = React.useCallback((): void => {
    setStreamState("reconnecting");
    setLive((previous) => setReconnecting(previous, true));
  }, []);
  const onStreamError = React.useCallback((error: Error): void => {
    if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
      setStreamState("offline");
      setBanner({ message: "The page lost its session token; reload to reconnect.", actions: [] });
      return;
    }
    setStreamState("reconnecting");
  }, []);
  const onTurnStreamClosed = React.useCallback(
    (reason: StreamCloseReason): void => {
      setStreamState(reason === "gave-up" ? "offline" : "idle");
      if (reason === "terminal") {
        if (terminalSeenRef.current) {
          // turn_ended already settled the turn and refreshed the session.
          return;
        }
        // A stream can close with only stream_closed: ask the server, and
        // settle only when it reports no active turn.
        void (async (): Promise<void> => {
          if (client === null) {
            return;
          }
          const probe = client.activeTurn;
          if (probe === undefined) {
            // Older server without the active-turn API: no way to ask, so fall
            // back to the old settle-and-refresh behaviour.
            handleServerIdle();
            return;
          }
          let active: ActiveTurn | null = null;
          try {
            active = await probe.call(client);
          } catch {
            active = null;
          }
          if (active !== null) {
            reattachRef.current(client, active);
          } else {
            handleServerIdle();
          }
        })();
        return;
      }
      if (reason === "idle") {
        handleServerIdle();
        return;
      }
      setBanner({
        message: "Lost contact with the server; the running turn was not marked finished. Reload to reconnect.",
        actions: [],
      });
    },
    [client, handleServerIdle],
  );
  const probeActive = React.useCallback(async (): Promise<"active" | "idle" | "unknown"> => {
    if (client === null || client.activeTurn === undefined) {
      return "unknown";
    }
    try {
      const active = await client.activeTurn();
      return active !== null ? "active" : "idle";
    } catch {
      return "unknown";
    }
  }, [client]);

  const turnStream = live.turn !== null && !live.turn.pending ? live.turn.id : null;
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
        onIdle: handleServerIdle,
        onReconnect: onStreamReconnect,
        onClosed: onTurnStreamClosed,
        onError: onStreamError,
        probeActive,
      },
    );
    return close;
  }, [
    client,
    turnStream,
    handleStreamFrame,
    onStreamOpen,
    handleServerIdle,
    onStreamReconnect,
    onTurnStreamClosed,
    onStreamError,
    probeActive,
    streamEpoch,
  ]);

  // C4: running durations tick once per second while a turn is followed; no
  // extra network calls, the event stream remains the only source.
  const followedTurnId = live.turn?.id ?? null;
  React.useEffect(() => {
    if (followedTurnId === null) {
      return;
    }
    const timer = window.setInterval(() => {
      setClock(Date.now());
      setLive((previous) => tickLive(previous, Date.now()));
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [followedTurnId]);

  const sendTurn = React.useCallback(
    (text: string, model: string): void => {
      if (client === null || session === null) {
        return;
      }
      if (liveRef.current.turn !== null || serverTurnRef.current !== null) {
        setBanner({
          message: "A turn is already running; stop it before starting another one.",
          actions: [],
        });
        return;
      }
      const continueSession = selectedIdRef.current;
      pendingSessionRef.current = null;
      streamCursorRef.current = "";
      terminalSeenRef.current = false;
      setBanner(null);
      setLive(() => setOptimisticUser(beginTurn(continueSession ?? "", Date.now()), text));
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
            // The row exists from the POST already: select the running turn's
            // session and show its title/status while the turn runs, instead of
            // leaving the previous session (or a draft) on screen.
            const known = selectedIdRef.current;
            if (known !== created.session_id) {
              skipSessionLoadRef.current = created.session_id;
              setSelectedId(created.session_id);
              setSession({
                ...draftSession(),
                id: created.session_id,
                title: Array.from(text).slice(0, 80).join(""),
                status: "active",
              });
            } else {
              setSession((previous) => (previous !== null ? { ...previous, status: "active" } : previous));
            }
            refreshSessionsRef.current();
          }
          setLive((previous) =>
            markTurnId(previous, created.turn_id, created.session_id.length > 0 ? created.session_id : continueSession ?? ""),
          );
        })
        .catch((error: unknown) => {
          setLive((previous) => clearActiveTurn(previous));
          if (error instanceof ApiError && error.code === "busy") {
            void handleBusyRef.current();
            return;
          }
          setBanner({ message: describeError(error), actions: [] });
        });
    },
    [client, session, approvalMode],
  );

  const stopTarget = React.useCallback(
    (followed: LiveTurn | null, active: ActiveTurn | null): void => {
      if (client === null) {
        return;
      }
      if (liveRef.current.stopping) {
        return;
      }
      setLive((previous) => setStopping(previous, true));
      const fail = (error: unknown): void => {
        if (error instanceof ApiError && (error.status === 404 || error.code === "not_found")) {
          setLive((previous) => clearActiveTurn(previous));
          serverTurnRef.current = null;
          setServerTurn(null);
          refreshRef.current();
          return;
        }
        setLive((previous) => setStopping(previous, false));
        setBanner({ message: `Could not stop the turn: ${describeError(error)}`, actions: [] });
      };
      const knownId = followed !== null && followed.id !== "pending" ? followed.id : active !== null ? active.turn_id : null;
      if (knownId !== null) {
        void client.cancelTurn(knownId).catch(fail);
        return;
      }
      if (client.cancelActiveTurn !== undefined) {
        // Idempotent on the shipped server: it answers 204 even when the turn
        // was not registered yet. If the POST wins that race the turn appears
        // after this resolves, so clear "stopping" and let the follow path
        // (markTurnId/poll) show it with an enabled Stop again.
        void client
          .cancelActiveTurn()
          .then(() => {
            if (liveRef.current.turn?.id === "pending") {
              setLive((previous) => setStopping(previous, false));
            }
          })
          .catch(fail);
        return;
      }
      setLive((previous) => setStopping(previous, false));
      setBanner({ message: "This tab knows no turn id to cancel; reload to reconnect and press Stop again.", actions: [] });
    },
    [client],
  );

  const stopTurn = React.useCallback((): void => {
    stopTarget(liveRef.current.turn, serverTurnRef.current);
  }, [stopTarget]);

  const inspectActiveTurn = React.useCallback(async (): Promise<void> => {
    if (client === null) {
      return;
    }
    let active: ActiveTurn | null = null;
    if (client.activeTurn !== undefined) {
      try {
        active = await client.activeTurn();
      } catch {
        active = null;
      }
    }
    if (active === null) {
      setBanner({
        message: "POST /api/turns (409): one turn is already running in this process, but it could not be inspected. Reload the page to see it.",
        actions: [],
      });
      return;
    }
    serverTurnRef.current = active;
    setServerTurn(active);
    setBanner({
      message: "POST /api/turns (409): one turn is already running in this process.",
      actions: [
        {
          label: "Stop the running turn",
          onClick: () => {
            stopTarget(null, active);
          },
        },
        {
          label: "Show it",
          onClick: () => {
            if (client !== null) {
              reattachRef.current(client, active);
            }
          },
        },
      ],
    });
  }, [client, stopTarget]);
  const handleBusyRef = React.useRef<() => Promise<void>>(inspectActiveTurn);
  handleBusyRef.current = inspectActiveTurn;

  // Self-healing: while a turn is active with no question card and no frame has
  // arrived for 5 s, ask the active-turn API and render its pending question.
  React.useEffect(() => {
    if (client === null || live.turn === null || live.question !== null) {
      return;
    }
    const id = window.setInterval(() => {
      if (healBusyRef.current || Date.now() - lastFrameAtRef.current < 5000) {
        return;
      }
      healBusyRef.current = true;
      void (async (): Promise<void> => {
        try {
          if (client.activeTurn === undefined) {
            return;
          }
          const active = await client.activeTurn();
          if (active === null) {
            return;
          }
          lastFrameAtRef.current = Date.now();
          setLive((previous) => healPendingQuestion(previous, active));
        } catch {
          lastFrameAtRef.current = Date.now();
        } finally {
          healBusyRef.current = false;
        }
      })();
    }, 1000);
    return () => {
      window.clearInterval(id);
    };
  }, [client, live.turn, live.question]);

  const answerQuestion = React.useCallback(
    (decision: Decision): void => {
      const current = liveRef.current;
      if (client === null || current.turn === null || current.question === null || answering) {
        return;
      }
      if (current.turn.id === "pending") {
        setBanner({ message: "The turn is still starting; answer the question again in a moment.", actions: [] });
        return;
      }
      const target = current.question;
      const choiceIndex = target.choices.findIndex((choice) => choice.decision === decision);
      const label =
        choiceIndex >= 0 ? target.choices[choiceIndex]?.label ?? decisionLabel(decision) : decisionLabel(decision);
      setAnswering(true);
      void client
        .answer(current.turn.id, {
          question_id: target.question_id,
          decision,
        })
        .then(() => {
          setAnswering(false);
          setLive((previous) => recordAnswer(previous, target, label));
        })
        .catch((error: unknown) => {
          setAnswering(false);
          if (error instanceof ApiError && (error.code === "not_found" || error.status === 404)) {
            setLive((previous) => clearQuestion(previous, target.question_id));
            setBanner({ message: "That question already expired; the turn may already be running.", actions: [] });
            return;
          }
          setBanner({ message: describeError(error), actions: [] });
        });
    },
    [client, answering],
  );

  const selectSession = React.useCallback((id: string): void => {
    if (liveRef.current.turn !== null || serverTurnRef.current !== null) {
      return;
    }
    setSelectedId(id);
    setSidebarOpen(false);
    setTab("chat");
    setStreamState("idle");
  }, []);

  const newSession = React.useCallback((): void => {
    if (liveRef.current.turn !== null || serverTurnRef.current !== null) {
      return;
    }
    setSelectedId(null);
    setSession(draftSession());
    setTrajectory(null);
    setTrajectoryError(null);
    setTab("chat");
    setSidebarOpen(false);
    streamCursorRef.current = "";
    setLive(createLiveState());
    setServerTurn(null);
    setStreamState("idle");
  }, []);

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

  // The Changes view refreshes the selected session detail (file changes and,
  // with R2, the newest message page).
  const refreshSession = React.useCallback((): void => {
    if (client === null || selectedIdRef.current === null) {
      return;
    }
    const id = selectedIdRef.current;
    void client
      .session(id)
      .then((detail) => {
        if (selectedIdRef.current === id) {
          setSession(detail);
          setSessionError(null);
        }
      })
      .catch((error: unknown) => {
        setBanner({ message: describeError(error), actions: [] });
      });
  }, [client]);

  // R2: fetch one older message page and prepend it without duplicates; the
  // button disappears when the server reports the oldest page.
  const loadOlderMessages = React.useCallback((): void => {
    if (client === null || session === null || selectedIdRef.current === null || olderLoading) {
      return;
    }
    const cursor = session.next_cursor ?? null;
    if (!canLoadOlder(session) || cursor === null || cursor.length === 0) {
      return;
    }
    setOlderLoading(true);
    void client
      .session(selectedIdRef.current, { before: cursor })
      .then((page) => {
        setSession((previous) => (previous === null ? previous : prependOlderPage(previous, page)));
      })
      .catch((error: unknown) => {
        setBanner({ message: `Could not load older messages: ${describeError(error)}`, actions: [] });
      })
      .finally(() => {
        setOlderLoading(false);
      });
  }, [client, session, olderLoading]);

  // P1: run one Data-class command through POST /api/commands/run and render
  // the internal/result items as cards in the conversation column.
  const runCommand = React.useCallback(
    (name: string, args: readonly string[]): void => {
      if (client === null) {
        return;
      }
      if (liveRef.current.turn !== null || serverTurnRef.current !== null) {
        setBanner({ message: "A turn is already running; stop it before running a command.", actions: [] });
        return;
      }
      const runner = client.runCommand;
      if (runner === undefined) {
        setBanner({ message: "This server does not expose the commands API.", actions: [] });
        return;
      }
      commandIdRef.current += 1;
      const run = beginCommandRun(`cmd-${commandIdRef.current}`, name, args);
      setCommandRuns((previous) => [run, ...previous].slice(0, 12));
      void runner
        .call(client, { name, args })
        .then((raw) => {
          const result = readCommandResult(raw);
          setCommandRuns((previous) =>
            previous.map((item) => (item.id === run.id ? finishCommandRun(item, result) : item)),
          );
        })
        .catch((error: unknown) => {
          setCommandRuns((previous) =>
            previous.map((item) => (item.id === run.id ? failCommandRun(item, describeError(error)) : item)),
          );
        });
    },
    [client],
  );

  const dismissCommandRun = React.useCallback((id: string): void => {
    setCommandRuns((previous) => previous.filter((run) => run.id !== id));
  }, []);

  const handleTerminalCommand = React.useCallback((command: CommandInfo): void => {
    setBanner({
      message: `/${command.name} is a terminal-only command; run it in the konsolai terminal.`,
      actions: [],
    });
  }, []);

  const handleUnknownCommand = React.useCallback((name: string): void => {
    setBanner({ message: `Unknown command /${name}.`, actions: [] });
  }, []);

  const beginRename = React.useCallback((target: SessionSummary): void => {
    setRenameId(target.id);
    setRenameValue(sessionTitleOf(target));
    setBanner(null);
  }, []);

  const cancelRename = React.useCallback((): void => {
    setRenameId(null);
    setRenameValue("");
  }, []);

  const commitRename = React.useCallback(
    (sessionId: string): void => {
      if (client === null) {
        return;
      }
      const checked = validateTitle(renameValue);
      if (!checked.ok) {
        setBanner({ message: checked.error ?? "Enter a title.", actions: [] });
        return;
      }
      const renamer = client.renameSession;
      if (renamer === undefined) {
        setBanner({ message: "This server does not expose session rename.", actions: [] });
        return;
      }
      setRenameBusy(true);
      void renamer
        .call(client, sessionId, checked.value)
        .then((raw) => {
          const stored = readRenamedTitle(raw, checked.value);
          setBoot((previous) =>
            previous.phase === "ready"
              ? { phase: "ready", bootstrap: previous.bootstrap, projects: renameSessionInProjects(previous.projects, sessionId, stored) }
              : previous,
          );
          setSession((previous) => (previous !== null && previous.id === sessionId ? { ...previous, title: stored } : previous));
          setRenameId(null);
          setRenameValue("");
          setRenameBusy(false);
        })
        .catch((error: unknown) => {
          setRenameBusy(false);
          setBanner({ message: `Could not rename the session: ${describeError(error)}`, actions: [] });
        });
    },
    [client, renameValue],
  );

  const requestDeleteSession = React.useCallback((target: SessionSummary): void => {
    const followed = liveRef.current.turn;
    const discovered = serverTurnRef.current;
    if ((followed !== null && followed.sessionId === target.id) || (discovered !== null && discovered.session_id === target.id)) {
      setBanner({ message: "This session owns the running turn; stop it before deleting the session.", actions: [] });
      return;
    }
    setDeleteTarget(target);
    setDeleteBusy(false);
  }, []);

  const cancelDeleteSession = React.useCallback((): void => {
    if (!deleteBusy) {
      setDeleteTarget(null);
    }
  }, [deleteBusy]);

  const confirmDeleteSession = React.useCallback((): void => {
    if (client === null || deleteTarget === null) {
      return;
    }
    const remover = client.deleteSession;
    if (remover === undefined) {
      setDeleteTarget(null);
      setBanner({ message: "This server does not expose session delete.", actions: [] });
      return;
    }
    const deletedId = deleteTarget.id;
    const deletedTitle = sessionTitleOf(deleteTarget);
    setDeleteBusy(true);
    void remover
      .call(client, deletedId)
      .then(() => {
        setDeleteTarget(null);
        setDeleteBusy(false);
        const known = projectsRef.current;
        setBoot((previous) =>
          previous.phase === "ready"
            ? { phase: "ready", bootstrap: previous.bootstrap, projects: removeSessionFromProjects(previous.projects, deletedId) }
            : previous,
        );
        if (selectedIdRef.current === deletedId) {
          const next = sessionIdAfterDelete(known, deletedId, selectedIdRef.current);
          if (next !== null) {
            setSelectedId(next);
          } else {
            setSelectedId(null);
            setSession(draftSession());
            setTrajectory(null);
            setTrajectoryError(null);
            setTab("chat");
          }
        }
        setBanner({ message: `Deleted “${deletedTitle}”. Remembered facts were kept.`, actions: [] });
        refreshSessionsRef.current();
      })
      .catch((error: unknown) => {
        setDeleteTarget(null);
        setDeleteBusy(false);
        setBanner({ message: `Could not delete the session: ${describeError(error)}`, actions: [] });
      });
  }, [client, deleteTarget]);

  // P4: the clear dialog asks GET /api/sessions/clear for the exact scopes and
  // confirmation phrases, then POSTs the phrase the user typed.
  const openClearDialog = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    setClearOpen(true);
    setClearMetadata(null);
    setClearError(null);
    setClearTyped("");
    setClearIncludeFacts(false);
    setClearScope("project");
    const fetchMeta = client.clearHistoryMetadata;
    if (fetchMeta === undefined) {
      setClearLoading(false);
      setClearError("This server does not expose the clear-history API.");
      return;
    }
    setClearLoading(true);
    void fetchMeta
      .call(client)
      .then((raw) => {
        const metadata = readClearMetadata(raw);
        if (metadata === null) {
          setClearError("The clear-history metadata could not be read.");
          return;
        }
        setClearMetadata(metadata);
        setClearIncludeFacts(metadata.includeFactsDefault);
        if (metadata.scopes.length > 0) {
          const first = metadata.scopes[0];
          if (first !== undefined) {
            setClearScope(first.scope);
          }
        }
      })
      .catch((error: unknown) => {
        setClearError(describeError(error));
      })
      .finally(() => {
        setClearLoading(false);
      });
  }, [client]);

  const cancelClearDialog = React.useCallback((): void => {
    if (!clearBusy) {
      setClearOpen(false);
    }
  }, [clearBusy]);

  const confirmClear = React.useCallback((): void => {
    if (client === null || clearMetadata === null) {
      return;
    }
    const scopeInfo = clearMetadata.scopes.find((info) => info.scope === clearScope);
    if (scopeInfo === undefined) {
      setClearError("Choose a scope to clear.");
      return;
    }
    const typed = clearTyped.trim();
    if (typed !== scopeInfo.confirm) {
      setClearError(`Type “${scopeInfo.confirm}” exactly to confirm.`);
      return;
    }
    const clearer = client.clearSessions;
    if (clearer === undefined) {
      setClearError("This server does not expose the clear-history API.");
      return;
    }
    setClearError(null);
    setClearBusy(true);
    void clearer
      .call(client, { scope: clearScope, include_facts: clearIncludeFacts, confirm: typed })
      .then((raw) => {
        const counts = readClearCounts(raw);
        setClearBusy(false);
        setClearOpen(false);
        setBanner({ message: clearSummaryText(clearScope, counts), actions: [] });
        // The cleared rows may include the selection: refresh and fall back to
        // the first remaining session only when the selected one is gone.
        void client
          .sessions()
          .then((sessions) => {
            const projects: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
            setBoot((previous) =>
              previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects } : previous,
            );
            const known = selectedIdRef.current;
            if (known !== null && findSession(projects, known) === null) {
              const next = firstSessionId(projects);
              if (next !== null) {
                setSelectedId(next);
              } else {
                setSelectedId(null);
                setSession(draftSession());
                setTrajectory(null);
                setTrajectoryError(null);
                setTab("chat");
              }
            }
          })
          .catch(() => undefined);
      })
      .catch((error: unknown) => {
        setClearBusy(false);
        setClearError(describeError(error));
      });
  }, [client, clearMetadata, clearScope, clearTyped, clearIncludeFacts]);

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
      if (dialogOpenRef.current) {
        // Dialogs own their key handling (Esc closes, Tab is trapped).
        return;
      }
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
        if (liveRef.current.turn !== null || serverTurnRef.current !== null) {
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
  }, [sidebarOpen, stopTurn, newSession, showShortcuts]);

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
  const configuredModels: readonly ModelInfo[] = Array.isArray(bootstrap.models)
    ? bootstrap.models.filter((model): model is ModelInfo => model !== null && typeof model === "object")
    : [];
  const displayModels: readonly ModelInfo[] = statusFailed
    ? configuredModels.map((model) => (model.status === "checking" ? { ...model, status: "unknown" } : model))
    : statusModels !== null
      ? statusModels
          .filter(
            (model): model is StatusModel =>
              model !== null && typeof model === "object" && typeof model.name === "string" && typeof model.model === "string",
          )
          .map(({ name, model, remote, status }) => ({ name, model, remote, status }))
      : configuredModels;
  const visibleNotices = live.notices.filter((notice) => !isNoiseNotice(notice.text));
  const normalizedSearch = search.trim().toLowerCase();
  const safeProjects = Array.isArray(boot.projects)
    ? boot.projects.filter((project) => project !== null && typeof project === "object")
    : [];
  const visibleProjects = safeProjects
    .map((project) => ({
      ...project,
      sessions: (Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : []).filter(
        (item) =>
          item !== null &&
          typeof item === "object" &&
          (normalizedSearch.length === 0 || (typeof item.title === "string" && item.title.toLowerCase().includes(normalizedSearch))),
      ),
    }))
    .filter((project) => project.sessions.length > 0 || normalizedSearch.length === 0);

  const displayMessages = displayMessagesFor(session, live.optimisticUser);
  const answeredQuestion = live.answered.length > 0 ? live.answered[live.answered.length - 1] ?? null : null;
  const storedEvents = trajectory !== null && Array.isArray(trajectory.events) ? trajectory.events : [];
  const trajectoryForView: TrajectoryResponse = {
    events: visibleTrajectory(storedEvents, live.trajectory, live.turn !== null),
  };
  const shownStreamState: StreamState = turnActive ? streamState : "idle";

  const regenerate = (): void => {
    const messages = session !== null && Array.isArray(session.messages) ? session.messages : [];
    const lastUser = [...messages].reverse().find((message) => message.role === "user");
    if (lastUser !== undefined) {
      sendTurn(lastUser.content, configuredModels[0]?.name ?? "");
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
        onRenameSession={beginRename}
        onDeleteSession={requestDeleteSession}
        onClearHistory={openClearDialog}
        renameId={renameId}
        renameValue={renameValue}
        onRenameValueChange={setRenameValue}
        onRenameCommit={commitRename}
        onRenameCancel={cancelRename}
        actionsBusy={renameBusy || deleteBusy || clearBusy}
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
          turnActive={turnActive}
          waitingForAnswer={live.question !== null}
          stopping={live.stopping}
          streamState={shownStreamState}
          onTab={setTab}
          onToggleSidebar={() => {
            setSidebarOpen((open) => !open);
          }}
          onNewSession={newSession}
          onStop={stopTurn}
        />
        {banner !== null ? (
          <div className="banner banner--error" role="alert">
            <span className="banner__text">{banner.message}</span>
            <span className="banner__actions">
              {banner.actions.map((action) => (
                <button
                  key={action.label}
                  type="button"
                  className="button button--ghost button--small"
                  onClick={() => {
                    action.onClick();
                  }}
                >
                  {action.label}
                </button>
              ))}
              <button
                type="button"
                className="button button--ghost button--small"
                onClick={() => {
                  setBanner(null);
                }}
              >
                Dismiss
              </button>
            </span>
          </div>
        ) : null}
        <div className="main__body">
          <ErrorBoundary
            key={tab}
            label={tab === "chat" ? "The conversation view" : tab === "trajectory" ? "The trajectory view" : "The changes view"}
          >
            {tab === "chat" ? (
              sessionError !== null ? (
                <div className="error-state" role="alert">
                  <h2>Could not load the session</h2>
                  <p>{sessionError}</p>
                  <button
                    type="button"
                    className="button button--primary"
                    onClick={() => {
                      setRetryKey((key) => key + 1);
                    }}
                  >
                    Retry
                  </button>
                </div>
              ) : (
                <ChatView
                  bootstrap={bootstrap}
                  session={session}
                  loading={sessionLoading}
                  messages={displayMessages}
                  activity={live.activity}
                  plan={live.plan}
                  question={live.question}
                  streamText={live.streamText}
                  busyLabel={live.busyLabel}
                  stats={live.stats}
                  liveCounts={liveTurnCounts(live)}
                  notices={visibleNotices}
                  turnActive={turnActive}
                  history={bootstrap.history}
                  answering={answering}
                  stopping={live.stopping}
                  outcome={live.outcome}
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
                  commands={commands}
                  commandRuns={commandRuns}
                  onRunCommand={runCommand}
                  onDismissCommandRun={dismissCommandRun}
                  onTerminalCommand={handleTerminalCommand}
                  onUnknownCommand={handleUnknownCommand}
                  onOpenChanges={() => {
                    setTab("changes");
                  }}
                  hasOlder={canLoadOlder(session)}
                  loadingOlder={olderLoading}
                  onLoadOlder={loadOlderMessages}
                />
              )
            ) : tab === "trajectory" ? (
              <TrajectoryView
                trajectory={trajectoryForView}
                session={session}
                loading={trajectoryLoading}
                error={trajectoryError}
                live={live.turn !== null}
                now={live.turn !== null ? clock : null}
                onRefresh={refreshTrajectory}
                onBackToChat={() => {
                  setTab("chat");
                }}
              />
            ) : (
              <ChangesView
                session={session}
                loading={sessionLoading}
                error={sessionError}
                onRefresh={refreshSession}
                onBackToChat={() => {
                  setTab("chat");
                }}
              />
            )}
          </ErrorBoundary>
        </div>
      </main>
      {deleteTarget !== null ? (
        <DeleteSessionDialog
          sessionTitle={sessionTitleOf(deleteTarget)}
          busy={deleteBusy}
          onConfirm={confirmDeleteSession}
          onCancel={cancelDeleteSession}
        />
      ) : null}
      {clearOpen ? (
        <ClearHistoryDialog
          metadata={clearMetadata}
          loading={clearLoading}
          error={clearError}
          scope={clearScope}
          typed={clearTyped}
          includeFacts={clearIncludeFacts}
          busy={clearBusy}
          onScopeChange={setClearScope}
          onTypedChange={setClearTyped}
          onIncludeFactsChange={setClearIncludeFacts}
          onConfirm={confirmClear}
          onCancel={cancelClearDialog}
        />
      ) : null}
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
