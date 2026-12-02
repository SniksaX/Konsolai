import * as React from "react";
import type { Bootstrap, SessionDetail } from "../types";
import type { RunningTurnView } from "../turns";
import { cx } from "../format";
import { RunningIndicator } from "./RunningIndicator";
import { IconChat, IconDiff, IconInfo, IconMenu, IconPlus, IconRoute, IconStop } from "../icons";

export type ViewTab = "chat" | "trajectory" | "changes";

export type StreamState = "connecting" | "live" | "idle" | "reconnecting" | "offline";

export interface TopBarProps {
  readonly bootstrap: Bootstrap;
  readonly session: SessionDetail | null;
  readonly tab: ViewTab;
  /** The selected session has a running turn (R8/R7). */
  readonly turnActive: boolean;
  readonly stopping?: boolean;
  /** WEB-21: a pending question is waiting for the user. */
  readonly waitingForAnswer?: boolean;
  /** R7: only reconnecting/offline is shown; null hides the connection badge. */
  readonly connection?: "reconnecting" | "offline" | null;
  /** R13: every running turn in this process. */
  readonly runningViews?: readonly RunningTurnView[];
  readonly panelOpen?: boolean;
  readonly onTab: (tab: ViewTab) => void;
  readonly onToggleSidebar: () => void;
  readonly onNewSession: () => void;
  /** R8: stop the selected session's turn. */
  readonly onStop?: () => void;
  /** R8/R13: focus or stop one specific running turn. */
  readonly onFocusTurn?: (sessionId: string) => void;
  readonly onStopTurn?: (turnId: string) => void;
  readonly onTogglePanel?: () => void;
}

function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

/**
 * TopBar shows each fact once (R7): session title, one status (running /
 * waiting for you / nothing when idle), the tabs, the running indicator and a
 * Stop for the selected turn. The connection badge appears only when the page
 * is reconnecting or offline; model information lives only in the composer.
 */
export function TopBar({
  bootstrap,
  session,
  tab,
  turnActive,
  stopping = false,
  waitingForAnswer = false,
  connection = null,
  runningViews = [],
  panelOpen = false,
  onTab,
  onToggleSidebar,
  onNewSession,
  onStop,
  onFocusTurn,
  onStopTurn,
  onTogglePanel,
}: TopBarProps): React.ReactElement {
  const title = session !== null && safeText(session.title).trim().length > 0 ? safeText(session.title) : "Konsolai";
  const capabilities = (bootstrap as unknown as { capabilities?: { trajectory?: boolean; files?: boolean } })?.capabilities;
  const trajectoryEnabled = capabilities?.trajectory === true;
  const changesEnabled = capabilities?.files === true && session !== null;
  const tabs: readonly {
    readonly id: ViewTab;
    readonly label: string;
    readonly icon: React.ReactElement;
    readonly disabled: boolean;
  }[] = [
    { id: "chat", label: "Chat", icon: <IconChat />, disabled: false },
    { id: "trajectory", label: "Trajectory", icon: <IconRoute />, disabled: !trajectoryEnabled },
    { id: "changes", label: "Changes", icon: <IconDiff />, disabled: !changesEnabled },
  ];
  const enabledTabs = tabs.filter((item) => !item.disabled);
  const cycleTab = (direction: 1 | -1): void => {
    if (enabledTabs.length === 0) {
      return;
    }
    const index = enabledTabs.findIndex((item) => item.id === tab);
    const next = enabledTabs[(index < 0 ? 0 : index + direction + enabledTabs.length) % enabledTabs.length];
    if (next !== undefined) {
      onTab(next.id);
    }
  };
  const status = waitingForAnswer ? "waiting for you" : turnActive ? "running" : null;
  return (
    <header className="topbar">
      <div className="topbar__leading">
        <button type="button" className="icon-button topbar__menu" onClick={onToggleSidebar} aria-label="Open sessions">
          <IconMenu />
        </button>
        <div className="topbar__title">
          <div className="topbar__heading">
            <h1>{title}</h1>
            {status !== null ? (
              <span className={cx("badge", waitingForAnswer ? "badge--warn" : "badge--active")} data-status={status}>
                <span className="pulse-dot" aria-hidden="true" /> {status}
              </span>
            ) : null}
          </div>
        </div>
      </div>

      <div className="topbar__trailing">
        {connection !== null ? (
          <span className={cx("badge", connection === "offline" ? "badge--failed" : "badge--warn")} title={`event stream ${connection}`}>
            {connection}
          </span>
        ) : null}

        <div className="tabs" role="tablist" aria-label="Session views">
          {tabs.map((item) => (
            <button
              key={item.id}
              id={`tab-${item.id}`}
              type="button"
              role="tab"
              className={cx("tab", tab === item.id && "tab--active")}
              aria-selected={tab === item.id}
              aria-controls={`panel-${item.id}`}
              tabIndex={tab === item.id ? 0 : -1}
              disabled={item.disabled}
              onClick={() => {
                onTab(item.id);
              }}
              onKeyDown={(event: React.KeyboardEvent<HTMLButtonElement>) => {
                if (event.key === "ArrowRight") {
                  event.preventDefault();
                  cycleTab(1);
                } else if (event.key === "ArrowLeft") {
                  event.preventDefault();
                  cycleTab(-1);
                }
              }}
            >
              {item.icon}
              <span>{item.label}</span>
            </button>
          ))}
        </div>

        {runningViews.length > 0 && onFocusTurn !== undefined && onStopTurn !== undefined ? (
          <RunningIndicator views={runningViews} onFocus={onFocusTurn} onStop={onStopTurn} />
        ) : null}

        {onTogglePanel !== undefined ? (
          <button
            type="button"
            className={cx("icon-button topbar__panel-toggle", panelOpen && "topbar__panel-toggle--open")}
            onClick={onTogglePanel}
            aria-label={panelOpen ? "Hide details" : "Show details"}
            aria-expanded={panelOpen}
            title={panelOpen ? "Hide details" : "Show the plan and running details"}
          >
            <IconInfo />
          </button>
        ) : null}

        {turnActive && onStop !== undefined ? (
          <button
            type="button"
            className="button button--danger button--small topbar__stop"
            onClick={onStop}
            disabled={stopping}
            aria-busy={stopping}
          >
            <IconStop /> {stopping ? "Stopping…" : "Stop"}
          </button>
        ) : null}

        <button type="button" className="icon-button topbar__new" onClick={onNewSession} aria-label="New session" title="New session (⌘N)">
          <IconPlus />
        </button>
      </div>
    </header>
  );
}
