import * as React from "react";
import type { Bootstrap, ModelInfo, SessionDetail } from "../types";
import { cx, formatTimestamp, modelDisplayName, modelStatusLabel, statusLabel } from "../format";
import { IconChat, IconCloud, IconDiff, IconMenu, IconPlus, IconRoute, IconStop } from "../icons";

export type ViewTab = "chat" | "trajectory" | "changes";

export type StreamState = "connecting" | "live" | "idle" | "reconnecting" | "offline";

export interface TopBarProps {
  readonly bootstrap: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly session: SessionDetail | null;
  readonly tab: ViewTab;
  readonly turnActive: boolean;
  readonly stopping?: boolean;
  /** WEB-21: a pending question is waiting for the user. */
  readonly waitingForAnswer?: boolean;
  readonly streamState?: StreamState;
  readonly onTab: (tab: ViewTab) => void;
  readonly onToggleSidebar: () => void;
  readonly onNewSession: () => void;
  /** C3: Stop is visible here whenever the server has an active turn. */
  readonly onStop?: () => void;
}

function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

export function TopBar({
  bootstrap,
  models,
  session,
  tab,
  turnActive,
  stopping = false,
  waitingForAnswer = false,
  streamState = "connecting",
  onTab,
  onToggleSidebar,
  onNewSession,
  onStop,
}: TopBarProps): React.ReactElement {
  const displayModels = (Array.isArray(models) ? models : Array.isArray(bootstrap?.models) ? bootstrap.models : []).filter(
    (model): model is ModelInfo => model !== null && typeof model === "object",
  );
  const title = session !== null && safeText(session.title).trim().length > 0 ? safeText(session.title) : "Konsolai";
  const capabilities = (bootstrap as unknown as { capabilities?: { trajectory?: boolean; files?: boolean } })?.capabilities;
  const trajectoryEnabled = capabilities?.trajectory === true;
  const changesEnabled = capabilities?.files === true && session !== null;
  const remoteModels = displayModels.filter((model) => model.remote);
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
  return (
    <header className="topbar">
      <div className="topbar__leading">
        <button type="button" className="icon-button topbar__menu" onClick={onToggleSidebar} aria-label="Open sessions">
          <IconMenu />
        </button>
        <div className="topbar__title">
          <div className="topbar__heading">
            <h1>{title}</h1>
            {session !== null ? (
              <span className={cx("badge", `badge--${session.status}`)}>
                {waitingForAnswer ? (
                  <React.Fragment>
                    <span className="pulse-dot" aria-hidden="true" /> waiting for you
                  </React.Fragment>
                ) : turnActive ? (
                  <React.Fragment>
                    <span className="pulse-dot" aria-hidden="true" /> running
                  </React.Fragment>
                ) : (
                  statusLabel(session.status)
                )}
              </span>
            ) : (
              <span className="badge badge--muted">no session</span>
            )}
          </div>
          <p className="topbar__subtitle">
            <code>{bootstrap.cwd}</code>
            {session !== null ? <span>updated {formatTimestamp(session.updated_at)}</span> : null}
          </p>
        </div>
      </div>

      <div className="topbar__trailing">
        <div className="model-chips" aria-label="Active models">
          {displayModels.slice(0, 2).map((model, index) => {
            const label = modelDisplayName(model);
            const role = safeText(model.name);
            const status = safeText(model.status).length > 0 ? model.status : "unknown";
            return (
              <span
                key={`${label}-${role}-${index}`}
                className="model-chip"
                title={`${label}${role.length > 0 && role !== label ? ` (${role})` : ""} · ${modelStatusLabel(status)}`}
              >
                <span className={cx("status-dot", `status-dot--${status}`)} aria-hidden="true" />
                <span className="model-chip__name">{label}</span>
                {role.length > 0 && role !== label ? <span className="model-chip__role">{role}</span> : null}
                <span className="muted">{modelStatusLabel(status)}</span>
                {model.remote === true ? (
                  <span className="tag tag--remote">
                    <IconCloud size={12} /> remote
                  </span>
                ) : null}
              </span>
            );
          })}
          {remoteModels.length > 0 ? <span className="sr-only">{remoteModels.length} remote models configured</span> : null}
        </div>

        <span
          className={cx(
            "badge",
            streamState === "live" ? "badge--ok" : streamState === "offline" ? "badge--failed" : streamState === "reconnecting" ? "badge--warn" : "badge--muted",
          )}
          title={
            streamState === "live"
              ? "event stream connected"
              : streamState === "idle"
                ? "no active turn (the session stream is idle)"
                : streamState === "reconnecting"
                  ? "event stream reconnecting with Last-Event-ID"
                  : streamState === "offline"
                    ? "event stream unavailable"
                    : "event stream connecting"
          }
        >
          {streamState}
        </span>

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

        <button type="button" className="icon-button" onClick={onNewSession} aria-label="New session" title="New session (⌘N)">
          <IconPlus />
        </button>
      </div>
    </header>
  );
}
