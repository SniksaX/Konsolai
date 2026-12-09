import * as React from "react";
import type { Bootstrap, SessionDetail } from "../types";
import type { RunningTurnView } from "../turns";
import { cx } from "../format";
import { RunningIndicator } from "./RunningIndicator";
import { AgentPopover } from "./AgentsSection";
import type { AgentPopoverGroup } from "./AgentsSection";
import { IconChat, IconChevron, IconDiff, IconGear, IconInfo, IconMenu, IconMore, IconPlus, IconRoute, IconStop } from "../icons";
import { menuKeyAction, SETTINGS_MENU_LABEL } from "../layout";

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
  /** WEB-24 F6: the optimistic title of a not-yet-created session. */
  readonly titleOverride?: string;
  /** WEB-24 F10: the small top-bar menu with a Settings entry. */
  readonly menuOpen?: boolean;
  readonly onToggleMenu?: () => void;
  readonly onCloseMenu?: () => void;
  readonly onOpenSettings?: () => void;
  readonly onTab: (tab: ViewTab) => void;
  readonly onToggleSidebar: () => void;
  readonly onNewSession: () => void;
  /** R8: stop the selected session's turn. */
  readonly onStop?: () => void;
  readonly onTogglePanel?: () => void;
  /** v0.9.0 3b: the session's agents, newest first, grouped by turn. */
  readonly agentGroups?: readonly AgentPopoverGroup[];
  /** v0.9.0 3c: the agent whose own view is open, or null for the lead chat. */
  readonly viewedAgentId?: string | null;
  readonly onOpenAgent?: (agentId: string) => void;
  /** v0.9.0 3c: clicking the Lead entry returns to the lead's chat. */
  readonly onOpenLead?: () => void;
  readonly onStopAgent?: (agentId: string) => void;
  readonly onRenameAgent?: (agentId: string, name: string) => void;
  /** Test seam: render the agents popover already open. */
  readonly initialAgentsOpen?: boolean;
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
  titleOverride = "",
  menuOpen = false,
  onToggleMenu,
  onCloseMenu,
  onOpenSettings,
  onTab,
  onToggleSidebar,
  onNewSession,
  onStop,
  onTogglePanel,
  agentGroups,
  viewedAgentId = null,
  onOpenAgent,
  onOpenLead,
  onStopAgent,
  onRenameAgent,
  initialAgentsOpen = false,
}: TopBarProps): React.ReactElement {
  const [agentsOpen, setAgentsOpen] = React.useState(initialAgentsOpen === true);
  const agentsBox = React.useRef<HTMLDivElement | null>(null);
  const agentsChip = React.useRef<HTMLButtonElement | null>(null);
  React.useEffect(() => {
    if (!agentsOpen) {
      return;
    }
    const onMouseDown = (event: MouseEvent): void => {
      const target = event.target as Node | null;
      if (agentsBox.current !== null && target !== null && !agentsBox.current.contains(target)) {
        setAgentsOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === "Escape") {
        setAgentsOpen(false);
        agentsChip.current?.focus?.();
      }
    };
    document.addEventListener("mousedown", onMouseDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onMouseDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [agentsOpen]);
  const sessionTitle = session !== null ? safeText(session.title).trim() : "";
  const title = sessionTitle.length > 0 ? sessionTitle : safeText(titleOverride).trim().length > 0 ? safeText(titleOverride) : "Konsolai";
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
  // v0.9.0 3c: ONE source for the switcher and the chip count - the agents of
  // the current turn/session (the newest group). Older turns are counted only
  // by the popover's own "Earlier (N)" group and never inflate this number.
  const currentRows = agentGroups?.[0]?.rows ?? [];
  const agentCount = currentRows.length;
  const agentCountLabel = `${agentCount} agent${agentCount === 1 ? "" : "s"}`;
  const anyAgentRunning = currentRows.some((row) => row.status === "running");
  const showAgents = agentCount > 0 && onOpenAgent !== undefined;
  const status = waitingForAnswer ? "waiting for you" : turnActive ? "running" : null;
  return (
    <header className={cx("topbar", agentsOpen && "topbar--agents-open")}>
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
        {showAgents ? (
          <div className="topbar__agents" ref={agentsBox}>
            <div className="topbar__agent-switcher" role="group" aria-label="Switch between the lead chat and its agents">
              <button
                type="button"
                id="topbar-lead-chip"
                className={cx(
                  "topbar__agent-switch",
                  "topbar__agent-switch--lead",
                  viewedAgentId === null && "topbar__agent-switch--active",
                )}
                aria-pressed={viewedAgentId === null}
                title={`Lead · ${agentCountLabel}`}
                onClick={() => {
                  setAgentsOpen(false);
                  onOpenLead?.();
                }}
              >
                <span className="topbar__agent-switch-name">Lead</span>
                <span className="topbar__agent-switch-count" aria-hidden="true">
                  {agentCount}
                </span>
              </button>
              {currentRows.map((row) => (
                <button
                  key={row.id}
                  type="button"
                  data-agent-id={row.id}
                  className={cx(
                    "topbar__agent-switch",
                    viewedAgentId === row.id && "topbar__agent-switch--active",
                    row.status === "running" && "topbar__agent-switch--running",
                  )}
                  aria-pressed={viewedAgentId === row.id}
                  title={`${row.name.length > 0 ? row.name : row.id} · ${row.title}`}
                  onClick={() => {
                    setAgentsOpen(false);
                    onOpenAgent?.(row.id);
                  }}
                >
                  <span className={cx("agent-dot", `agent-dot--${row.status}`)} aria-hidden="true" />
                  <span className="topbar__agent-switch-name">{row.name.length > 0 ? row.name : row.id}</span>
                </button>
              ))}
            </div>
            <div className="topbar__agents-anchor">
              <button
                type="button"
                id="topbar-agents-chip"
                ref={agentsChip}
                className={cx("topbar__agents-chip", agentsOpen && "topbar__agents-chip--open")}
                aria-haspopup="listbox"
                aria-expanded={agentsOpen}
                aria-controls="topbar-agents-popover"
                onClick={() => {
                  setAgentsOpen((value) => !value);
                }}
                onKeyDown={(event: React.KeyboardEvent<HTMLButtonElement>) => {
                  if (event.key === "Escape") {
                    event.preventDefault();
                    setAgentsOpen(false);
                  }
                }}
              >
                {anyAgentRunning ? <span className="topbar__agents-spinner" aria-hidden="true" /> : null}
                <span className="topbar__agents-count">{agentCountLabel}</span>
                <IconChevron className={cx("chevron", agentsOpen && "chevron--open")} />
              </button>
              {agentsOpen && agentGroups !== undefined ? (
                <AgentPopover
                  id="topbar-agents-popover"
                  labelledBy="topbar-agents-chip"
                  groups={agentGroups}
                  onOpen={(agentId: string) => {
                    setAgentsOpen(false);
                    onOpenAgent(agentId);
                  }}
                  {...(onStopAgent !== undefined ? { onStop: onStopAgent } : {})}
                  {...(onRenameAgent !== undefined ? { onRename: onRenameAgent } : {})}
                  onClose={() => {
                    setAgentsOpen(false);
                    agentsChip.current?.focus?.();
                  }}
                />
              ) : null}
            </div>
          </div>
        ) : null}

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

        {runningViews.length > 0 && onTogglePanel !== undefined ? (
          <RunningIndicator views={runningViews} open={panelOpen} onToggle={onTogglePanel} />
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

        <div className="topbar__more">
          <button
            type="button"
            className="icon-button topbar__more-button"
            aria-haspopup="menu"
            aria-expanded={menuOpen}
            aria-label="More actions"
            title="More actions"
            onClick={onToggleMenu}
            onKeyDown={(event: React.KeyboardEvent<HTMLButtonElement>) => {
              const action = menuKeyAction(event.key);
              if (action === "none") {
                return;
              }
              event.preventDefault();
              if (action === "close") {
                onCloseMenu?.();
              } else {
                onToggleMenu?.();
              }
            }}
          >
            <IconMore />
          </button>
          {menuOpen ? (
            <div
              className="topbar__menu-panel"
              role="menu"
              aria-label="More actions"
              onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
                if (event.key === "Escape") {
                  event.preventDefault();
                  onCloseMenu?.();
                }
              }}
            >
              <button
                type="button"
                role="menuitem"
                className="topbar__menu-item"
                onClick={() => {
                  onOpenSettings?.();
                  onCloseMenu?.();
                }}
              >
                <IconGear /> {SETTINGS_MENU_LABEL}
              </button>
            </div>
          ) : null}
        </div>
        <button type="button" className="icon-button topbar__new" onClick={onNewSession} aria-label="New session" title="New session (⌘N)">
          <IconPlus />
        </button>
      </div>
    </header>
  );
}
