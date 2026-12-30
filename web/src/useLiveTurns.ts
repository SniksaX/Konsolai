import * as React from "react";
import { ApiError } from "./api";
import type { StreamCloseReason, WebClient } from "./api";
import {
  attachActiveTurn,
  clearActiveTurn,
  createLiveState,
  healPendingQuestion,
  readActiveTurn,
  readActiveTurns,
  reduceLive,
  setReconnecting,
  tickLive,
} from "./live";
import type { LiveState } from "./live";
import { afterPress } from "./pointerHold";
import {
  DRAFT_SESSION_KEY,
  isTerminalTurn,
  rememberTerminalTurn,
  removeActiveTurn,
  runningCount,
  sameTurnIds,
  sessionKey,
  stopIsOver,
  streamTargetsOf,
  turnById,
  upsertActiveTurn,
  withState,
} from "./turns";
import type { SessionLiveMap } from "./turns";
import type { ActiveTurn, StreamFrame } from "./types";

export type StreamState = "connecting" | "live" | "idle" | "reconnecting" | "offline";

/** What the page does when a live turn changes something outside its own state. */
export interface LiveTurnHandlers {
  /** A turn ended: the stored session of this key is the truth again. */
  readonly onTurnSettled: (key: string) => void;
  readonly onSessionsChanged: () => void;
  /** The list of running turns leaves this session out, so only its stream says that its turn is over. */
  readonly unlisted?: (sessionId: string) => boolean;
  readonly onTurnAttached: (client: WebClient, turn: ActiveTurn, select: boolean) => void;
  readonly onTokenLost: () => void;
  readonly onStopFailed: (error: unknown) => void;
}

/**
 * useLiveTurns owns the running turns of every session: discovery by polling,
 * the event stream of the shown one, the live state it reduces into, the
 * lost-question self-heal and stopping a turn.
 */
export function useLiveTurns(client: WebClient | null, selectedId: string | null, handlers: LiveTurnHandlers) {
  // R8: one live state per session; a stream only ever reduces into its own
  // session's state.
  const [liveBySession, setLiveBySession] = React.useState<SessionLiveMap>({});
  const [activeTurns, setActiveTurns] = React.useState<readonly ActiveTurn[]>([]);
  const [stoppingIds, setStoppingIds] = React.useState<ReadonlySet<string>>(() => new Set());
  const [streamStates, setStreamStates] = React.useState<Readonly<Record<string, StreamState>>>({});
  const [streamEpoch, setStreamEpoch] = React.useState(0);
  const [clock, setClock] = React.useState(() => Date.now());
  const handlersRef = React.useRef(handlers);
  const liveBySessionRef = React.useRef<SessionLiveMap>(liveBySession);
  const activeTurnsRef = React.useRef<readonly ActiveTurn[]>(activeTurns);
  const streamsRef = React.useRef<
    Map<string, { readonly close: () => void; cursor: string; terminalSeen: boolean; sessionKey: string }>
  >(new Map());
  const shown = sessionKey(selectedId);
  const shownRef = React.useRef(shown);
  shownRef.current = shown;
  const activeApiMissingRef = React.useRef(false);
  const lastFrameAtRef = React.useRef(Date.now());
  const healBusyRef = React.useRef(false);
  const stoppingRef = React.useRef<ReadonlySet<string>>(stoppingIds);
  // Turn id to the question that was open when Stop was pressed, or "".
  const askedAtStopRef = React.useRef<Map<string, string>>(new Map());
  // F11: locally terminal turn ids survive a poll snapshot captured before the
  // terminal frame, so a finished turn is never re-attached.
  const terminalTurnIdsRef = React.useRef<Set<string>>(new Set());
  handlersRef.current = handlers;
  liveBySessionRef.current = liveBySession;
  activeTurnsRef.current = activeTurns;
  stoppingRef.current = stoppingIds;
  const totalRunning = runningCount(activeTurns, liveBySession);

  const setLiveFor = React.useCallback((key: string, update: (previous: LiveState) => LiveState): void => {
    setLiveBySession((previous) => withState(previous, key, update, () => createLiveState()));
  }, []);
  /** sessionKeyForTurn maps a stream turn id back to the session that owns it. */
  const sessionKeyForTurn = React.useCallback((turnId: string): string => {
    for (const [key, state] of Object.entries(liveBySessionRef.current)) {
      if (state.turn !== null && state.turn.id === turnId) {
        return key;
      }
    }
    return turnById(activeTurnsRef.current, turnId)?.session_id ?? DRAFT_SESSION_KEY;
  }, []);

  // ---- R8: running turns, reattach and per-turn streams -------------------
  const probeTurns = React.useCallback(async (nextClient: WebClient): Promise<readonly ActiveTurn[]> => {
    const listApi = nextClient.activeTurns;
    if (listApi !== undefined) {
      try {
        return readActiveTurns(await listApi.call(nextClient));
      } catch {
        return [];
      }
    }
    const singleApi = nextClient.activeTurn;
    if (singleApi !== undefined) {
      try {
        return readActiveTurns(await singleApi.call(nextClient));
      } catch {
        return [];
      }
    }
    return [];
  }, []);

  /** attachTurn puts one discovered running turn into its own session state. */
  const attachTurn = React.useCallback(
    (nextClient: WebClient, incoming: unknown, select: boolean): void => {
      const active = readActiveTurn(incoming);
      if (active === null || isTerminalTurn(terminalTurnIdsRef.current, active.turn_id)) {
        return;
      }
      setActiveTurns((previous) => upsertActiveTurn(previous, active));
      const key = sessionKey(active.session_id);
      setLiveBySession((previous) => {
        const existing = previous[key]?.turn;
        if (existing !== null && existing !== undefined && existing.id === active.turn_id && !existing.pending) {
          return previous;
        }
        return withState(
          previous,
          key,
          () => attachActiveTurn(active),
          () => createLiveState(),
        );
      });
      if (key !== shownRef.current) {
        handlersRef.current.onSessionsChanged(); // no stream tells the sidebar about it
      }
      handlersRef.current.onTurnAttached(nextClient, active, select);
    },
    [],
  );

  // GET /api/turns/active is polled while the page is visible: it discovers
  // every running turn (any session), feeds the sidebar/top-bar markers, and
  // keeps the running details fresh. Removed turns are settled per session.
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    let cancelled = false;
    let inFlight = false;
    let timer: number | undefined;
    const poll = async (): Promise<void> => {
      if (cancelled || inFlight || document.visibilityState !== "visible") {
        return;
      }
      inFlight = true;
      const before = activeTurnsRef.current;
      let next: readonly ActiveTurn[] = [];
      try {
        next = await probeTurns(client);
        const listed = new Set(next.map((turn) => turn.turn_id));
        // Its question is in its live state; the one of the first snapshot can be answered already.
        const own = activeTurnsRef.current
          .filter((turn) => !listed.has(turn.turn_id) && !isTerminalTurn(terminalTurnIdsRef.current, turn.turn_id) && handlersRef.current.unlisted?.(turn.session_id) === true)
          .map((turn) => ({ ...turn, pending_question: null }));
        next = own.length > 0 ? [...next, ...own] : next;
        activeApiMissingRef.current = next.length === 0 && before.length === 0 && client.activeTurns === undefined;
      } catch {
        inFlight = false;
        return;
      }
      inFlight = false;
      if (cancelled) {
        return;
      }
      const nextIds = new Set(next.map((turn) => turn.turn_id));
      for (const turn of next) {
        if (isTerminalTurn(terminalTurnIdsRef.current, turn.turn_id)) {
          continue;
        }
        const key = sessionKey(turn.session_id);
        const state = liveBySessionRef.current[key];
        if (state === undefined || state.turn === null || state.turn.id !== turn.turn_id) {
          attachTurn(client, turn, false);
        }
      }
      for (const turn of before) {
        if (nextIds.has(turn.turn_id)) {
          continue;
        }
        const entry = streamsRef.current.get(turn.turn_id);
        if (entry !== undefined) {
          entry.close();
          streamsRef.current.delete(turn.turn_id);
        }
        setStreamStates((previous) => ({ ...previous, [turn.turn_id]: "idle" }));
        setStoppingIds((previous) => {
          if (!previous.has(turn.turn_id)) {
            return previous;
          }
          const nextSet = new Set(previous);
          nextSet.delete(turn.turn_id);
          return nextSet;
        });
        const key = sessionKey(turn.session_id);
        if (!entry?.terminalSeen) {
          setLiveFor(key, (previous) =>
            previous.turn !== null && previous.turn.id === turn.turn_id
              ? clearActiveTurn(previous, "the turn ended; reloaded the stored session")
              : previous,
          );
          setLiveBySession((previous) => {
            const state = previous[key];
            if (state === undefined || state.turn === null || state.turn.id !== turn.turn_id) {
              return previous;
            }
            return withState(previous, key, (current) => clearActiveTurn(current, "the turn ended; reloaded the stored session"), () => createLiveState());
          });
          handlersRef.current.onTurnSettled(key);
        }
      }
      if (!sameTurnIds(before, next)) {
        setActiveTurns(next);
      } else {
        // Same ids: keep the fresh elapsed/output snapshot but avoid a second
        // state update when nothing changed at all.
        setActiveTurns((previous) => (JSON.stringify(previous) === JSON.stringify(next) ? previous : next));
      }
      // WEB-24 F5: another session's running frames only update the markers
      // and the Running panel; they never change the selected session.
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
    }, 2000);
    return () => {
      cancelled = true;
      if (timer !== undefined) {
        window.clearInterval(timer);
      }
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("focus", onVisibility);
    };
  }, [client, probeTurns, attachTurn, setLiveFor]);

  // settleTurn ends one local live turn when the server no longer reports it.
  const settleTurn = React.useCallback(
    (turnId: string, key: string): void => {
      rememberTerminalTurn(terminalTurnIdsRef.current, turnId);
      const entry = streamsRef.current.get(turnId);
      if (entry !== undefined) {
        entry.close();
        streamsRef.current.delete(turnId);
      }
      setLiveBySession((previous) => {
        const state = previous[key];
        if (state === undefined || state.turn === null || state.turn.id !== turnId) {
          return previous;
        }
        return withState(
          previous,
          key,
          (current) => clearActiveTurn(current, "the server reported no active turn; reloaded the stored session"),
          () => createLiveState(),
        );
      });
      setActiveTurns((previous) => removeActiveTurn(previous, turnId));
      setStoppingIds((previous) => {
        if (!previous.has(turnId)) {
          return previous;
        }
        const next = new Set(previous);
        next.delete(turnId);
        return next;
      });
      handlersRef.current.onTurnSettled(key);
    },
    [],
  );

  // handleTurnFrame reduces one stream's frame into exactly one session state.
  const handleTurnFrame = React.useCallback(
    (streamTurnId: string, frame: StreamFrame): void => {
      lastFrameAtRef.current = Date.now();
      const key = sessionKeyForTurn(streamTurnId);
      if (key.length === 0) {
        return;
      }
      const entry = streamsRef.current.get(streamTurnId);
      if (entry !== undefined && frame.id !== null) {
        entry.cursor = frame.id;
      }
      setLiveBySession((previous) => withState(previous, key, (state) => reduceLive(state, frame), () => createLiveState()));
      switch (frame.type) {
        case "turn_started":
          handlersRef.current.onSessionsChanged();
          break;
        case "turn_ended": {
          rememberTerminalTurn(terminalTurnIdsRef.current, streamTurnId);
          if (entry !== undefined) {
            entry.terminalSeen = true;
          }
          setActiveTurns((previous) => removeActiveTurn(previous, streamTurnId));
          setStoppingIds((previous) => {
            if (!previous.has(streamTurnId)) {
              return previous;
            }
            const next = new Set(previous);
            next.delete(streamTurnId);
            return next;
          });
          setStreamStates((previous) => ({ ...previous, [streamTurnId]: "idle" }));
          handlersRef.current.onTurnSettled(key);
          break;
        }
        case "stream_closed":
          rememberTerminalTurn(terminalTurnIdsRef.current, streamTurnId);
          if (entry !== undefined) {
            entry.terminalSeen = true;
          }
          break;
        case "context_reset":
          handlersRef.current.onSessionsChanged();
          break;
        default:
          break;
      }
    },
    [setLiveBySession, sessionKeyForTurn],
  );

  // Turns are discovered from the poll or from the local POST. The effect keeps
  // the stream of the shown one, see streamTargetsOf.
  const streamTargets = React.useMemo(() => streamTargetsOf(liveBySession, shown), [liveBySession, shown]);
  const streamTargetSignature = streamTargets.map((target) => `${target.turnId}:${target.key}`).join("|");
  const turnCursorsRef = React.useRef<Map<string, string>>(new Map());
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    const wanted = new Map(streamTargets.map((target) => [target.turnId, target.key]));
    for (const [turnId, entry] of streamsRef.current) {
      if (!wanted.has(turnId)) {
        entry.close();
        streamsRef.current.delete(turnId);
        // The stream of a turn that still runs goes on here when it is shown again.
        if (liveBySessionRef.current[entry.sessionKey]?.turn?.id !== turnId) {
          turnCursorsRef.current.delete(turnId);
        }
      }
    }
    for (const [turnId, key] of wanted) {
      if (streamsRef.current.has(turnId)) {
        continue;
      }
      const cursor = turnCursorsRef.current.get(turnId) ?? "";
      setStreamStates((previous) => ({ ...previous, [turnId]: "connecting" }));
      // While a mouse button is down the page stays as it is. A stream that was
      // closed meanwhile says nothing more.
      const inTurn = (update: () => void): void => {
        afterPress((waited) => {
          if (!waited || streamsRef.current.get(turnId)?.close === close) {
            update();
          }
        });
      };
      const close = client.openEvents(
        { turn: turnId, ...(cursor.length > 0 ? { lastEventId: cursor } : {}) },
        {
          onEvent: (frame) => {
            inTurn(() => {
              if (frame.id !== null) {
                turnCursorsRef.current.set(turnId, frame.id);
              }
              handleTurnFrame(turnId, frame);
            });
          },
          onOpen: () => {
            inTurn(() => {
              setStreamStates((previous) => ({ ...previous, [turnId]: "live" }));
              setLiveBySession((previous) =>
                withState(
                  previous,
                  key,
                  (state) =>
                    state.reconnecting
                      ? {
                          ...state,
                          reconnecting: false,
                          notices: state.notices.filter((notice) => !notice.text.includes("event stream dropped")),
                        }
                      : state,
                  () => createLiveState(),
                ),
              );
            });
          },
          onIdle: () => {
            inTurn(() => {
              setStreamStates((previous) => ({ ...previous, [turnId]: "idle" }));
              settleTurn(turnId, key);
            });
          },
          onReconnect: () => {
            inTurn(() => {
              setStreamStates((previous) => ({ ...previous, [turnId]: "reconnecting" }));
              setLiveBySession((previous) => withState(previous, key, (state) => setReconnecting(state, true), () => createLiveState()));
            });
          },
          onClosed: (reason: StreamCloseReason) => {
            inTurn(() => {
              setStreamStates((previous) => ({ ...previous, [turnId]: reason === "gave-up" ? "offline" : "idle" }));
              streamsRef.current.delete(turnId);
              if (reason === "terminal") {
                return;
              }
              if (reason === "idle") {
                settleTurn(turnId, key);
                return;
              }
              // gave-up: keep the local turn, the poll will retry via the epoch.
              setStreamEpoch((epoch) => epoch + 1);
            });
          },
          onError: (error: Error) => {
            inTurn(() => {
              setStreamStates((previous) => ({
                ...previous,
                [turnId]: error instanceof ApiError && (error.status === 401 || error.status === 403) ? "offline" : "reconnecting",
              }));
              if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
                handlersRef.current.onTokenLost();
              }
            });
          },
          probeActive: async (): Promise<"active" | "idle" | "unknown"> => {
            const turns = await probeTurns(client);
            const active = turns.some((turn) => turn.turn_id === turnId);
            return active ? "active" : "idle";
          },
        },
      );
      streamsRef.current.set(turnId, { close, cursor, terminalSeen: false, sessionKey: key });
    }
  }, [client, streamTargetSignature, streamEpoch, handleTurnFrame, settleTurn, probeTurns]);

  // R13: the elapsing labels tick while anything runs.
  React.useEffect(() => {
    if (totalRunning === 0) {
      return;
    }
    const tick = (): void => {
      setClock(Date.now());
      setLiveBySession((previous) => {
        let changed = false;
        const next: Record<string, LiveState> = { ...previous };
        for (const [key, state] of Object.entries(previous)) {
          if (state.turn !== null) {
            next[key] = tickLive(state, Date.now());
            changed = true;
          }
        }
        return changed ? next : previous;
      });
    };
    const timer = window.setInterval(() => afterPress(tick), 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [totalRunning]);

  // R13 self-heal: a running turn whose question frame was lost renders the
  // server snapshot's pending question once (existing WEB-21 behaviour).
  React.useEffect(() => {
    if (client === null || activeTurns.length === 0) {
      return;
    }
    const id = window.setInterval(() => {
      if (healBusyRef.current || Date.now() - lastFrameAtRef.current < 5000) {
        return;
      }
      healBusyRef.current = true;
      void (async (): Promise<void> => {
        try {
          const turns = await probeTurns(client);
          for (const turn of turns) {
            if (turn.pending_question === null) {
              continue;
            }
            const key = sessionKey(turn.session_id);
            setLiveBySession((previous) =>
              withState(previous, key, (state) => healPendingQuestion(state, turn), () => createLiveState()),
            );
          }
          lastFrameAtRef.current = Date.now();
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
  }, [client, activeTurns, probeTurns]);

  // A stopped turn can go on: its last question ends the stopping, not the
  // answer of the cancel route.
  React.useEffect(() => {
    const over = [...stoppingIds].filter((turnId) => stopIsOver(liveBySession[sessionKeyForTurn(turnId)], askedAtStopRef.current.get(turnId) ?? ""));
    if (over.length > 0) {
      setStoppingIds((previous) => new Set([...previous].filter((turnId) => !over.includes(turnId))));
    }
  }, [liveBySession, stoppingIds, sessionKeyForTurn]);

  // Stop one turn by id (used by the top bar, sidebar rows and the chat).
  const stopTurnById = React.useCallback(
    (turnId: string): void => {
      if (client === null || stoppingRef.current.has(turnId)) {
        return;
      }
      askedAtStopRef.current.set(turnId, liveBySessionRef.current[sessionKeyForTurn(turnId)]?.question?.question_id ?? "");
      setStoppingIds((previous) => new Set(previous).add(turnId));
      void client
        .cancelTurn(turnId)
        .catch((error: unknown) => {
          setStoppingIds((previous) => {
            if (!previous.has(turnId)) {
              return previous;
            }
            const next = new Set(previous);
            next.delete(turnId);
            return next;
          });
          if (error instanceof ApiError && (error.status === 404 || error.code === "not_found")) {
            const key = sessionKeyForTurn(turnId);
            settleTurn(turnId, key);
            return;
          }
          handlersRef.current.onStopFailed(error);
        });
    },
    [client, settleTurn, sessionKeyForTurn],
  );

  return {
    liveBySession,
    setLiveBySession,
    liveBySessionRef,
    setLiveFor,
    activeTurns,
    setActiveTurns,
    activeTurnsRef,
    stoppingIds,
    streamStates,
    clock,
    totalRunning,
    probeTurns,
    attachTurn,
    stopTurnById,
  };
}
