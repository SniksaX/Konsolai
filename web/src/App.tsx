import * as React from "react";
import { ApiClient } from "./api";
import type { WebClient } from "./api";
import { ChatView } from "./components/ChatView";
import type { DisplayMessage, LiveActivity } from "./components/ChatView";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import type { ViewTab } from "./components/TopBar";
import { TrajectoryView } from "./components/TrajectoryView";
import { BootError, LoadingApp } from "./components/StateViews";
import { cx } from "./format";
import type {
  Bootstrap,
  Decision,
  NoticeData,
  PlanData,
  ProjectGroup,
  Question,
  SessionDetail,
  StreamFrame,
  TrajectoryResponse,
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

function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message.length > 0) {
    return error.message;
  }
  return "unexpected error";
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

  const selectedIdRef = React.useRef<string | null>(null);
  const pendingSessionRef = React.useRef<string | null>(null);
  const refreshRef = React.useRef<() => void>(() => undefined);
  selectedIdRef.current = selectedId;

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
      setBoot({ phase: "ready", bootstrap, projects: sessions.projects });
      const first = sessions.projects.flatMap((project) => project.sessions)[0];
      if (first !== undefined) {
        setSelectedId(first.id);
      } else {
        setSession(draftSession());
      }
    } catch (error) {
      if (!isCancelled()) {
        setBoot({ phase: "error", message: errorMessage(error) });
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

  // Load the selected session and its trajectory together.
  React.useEffect(() => {
    if (client === null || selectedId === null) {
      return;
    }
    let cancelled = false;
    setSessionLoading(true);
    setSessionError(null);
    resetLive();
    void Promise.all([client.session(selectedId), client.trajectory(selectedId)])
      .then(([detail, trail]) => {
        if (cancelled) {
          return;
        }
        setSession(detail);
        setTrajectory(trail);
      })
      .catch((error: unknown) => {
        if (!cancelled) {
          setSessionError(errorMessage(error));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setSessionLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [client, selectedId, resetLive]);

  const refreshAfterTurn = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    void (async (): Promise<void> => {
      try {
        const sessions = await client.sessions();
        setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects: sessions.projects } : previous));
        const target = pendingSessionRef.current ?? selectedIdRef.current;
        if (target !== null) {
          const [detail, trail] = await Promise.all([client.session(target), client.trajectory(target)]);
          setSession(detail);
          setTrajectory(trail);
        }
        pendingSessionRef.current = null;
        setOptimisticUser(null);
        setStreamText("");
      } catch (error) {
        setErrorBanner(errorMessage(error));
      }
    })();
  }, [client]);
  refreshRef.current = refreshAfterTurn;

  const applyEvent = React.useCallback((frame: StreamFrame): void => {
    switch (frame.type) {
      case "turn_started":
        setActivity([]);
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
        setQuestion(frame.data.question);
        break;
      case "question":
        setQuestion({
          question_id: frame.data.question_id,
          kind: frame.data.kind,
          title: frame.data.title,
          detail: frame.data.detail,
          choices: frame.data.choices,
        });
        break;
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
        setTurn(null);
        setBusyLabel(null);
        setQuestion(null);
        refreshRef.current();
        break;
      case "context_reset":
        setNotices((items) => [
          ...items,
          { level: "warn", text: frame.data.reason ?? "the event stream restarted; refresh to see history" },
        ]);
        break;
      case "stream_closed":
        break;
    }
  }, []);

  // One SSE subscription per selected session, or per active turn for a fresh
  // session that does not have a stored id yet.
  const eventHandlerRef = React.useRef<(frame: StreamFrame) => void>(applyEvent);
  eventHandlerRef.current = applyEvent;
  const turnId = turn?.id ?? null;
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    if (selectedId === null && (turnId === null || turnId === "pending")) {
      return;
    }
    const target = selectedId !== null ? { session: selectedId } : { turn: turnId ?? "" };
    const close = client.openEvents(target, {
      onEvent: (frame) => {
        eventHandlerRef.current(frame);
      },
      onError: (error) => {
        setNotices((items) => [...items, { level: "warn", text: error.message }]);
      },
    });
    return close;
  }, [client, selectedId, turnId]);

  const sendTurn = React.useCallback(
    (text: string, model: string): void => {
      if (client === null || session === null || turn !== null) {
        return;
      }
      resetLive();
      setOptimisticUser(text);
      setTurn({ id: "pending", sessionId: session.id });
      void client
        .createTurn({ text, model })
        .then((created) => {
          pendingSessionRef.current = created.session_id;
          setTurn({ id: created.turn_id, sessionId: created.session_id });
        })
        .catch((error: unknown) => {
          setTurn(null);
          setOptimisticUser(null);
          setErrorBanner(errorMessage(error));
        });
    },
    [client, session, turn, resetLive],
  );

  const answerQuestion = React.useCallback(
    (decision: Decision): void => {
      if (client === null || turn === null || question === null) {
        return;
      }
      setQuestion(null);
      void client.answer(turn.id, { question_id: question.question_id, decision }).catch((error: unknown) => {
        setErrorBanner(errorMessage(error));
      });
    },
    [client, turn, question],
  );

  const stopTurn = React.useCallback((): void => {
    if (client === null || turn === null) {
      return;
    }
    void client.cancelTurn(turn.id).catch((error: unknown) => {
      setErrorBanner(errorMessage(error));
    });
  }, [client, turn]);

  const selectSession = React.useCallback(
    (id: string): void => {
      setSelectedId(id);
      setSidebarOpen(false);
      setTab("chat");
    },
    [],
  );

  const newSession = React.useCallback((): void => {
    setSelectedId(null);
    setSession(draftSession());
    setTrajectory(null);
    setTab("chat");
    setSidebarOpen(false);
    resetLive();
    setTurn(null);
  }, [resetLive]);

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
        setTrajectoryError(errorMessage(error));
      })
      .finally(() => {
        setTrajectoryLoading(false);
      });
  }, [client, selectedId]);

  // Keyboard: ⌘/Ctrl+K search, ⌘/Ctrl+N new session, Esc stops a turn.
  React.useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      const command = event.metaKey || event.ctrlKey;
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
  }, [turn, sidebarOpen, stopTurn, newSession]);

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
          session={session}
          tab={tab}
          turnActive={turn !== null}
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
                notices={notices}
                turnActive={turn !== null}
                history={bootstrap.history}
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
    </div>
  );
}
