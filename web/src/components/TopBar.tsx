import * as React from "react";
import type { SessionDetail } from "../types";
import { OTHER_FOLDER, folderChoices } from "../composer";
import type { FolderRef } from "../composer";
import { cx } from "../format";
import { IconChevron, IconSidebar } from "../icons";
import { MenuButton } from "./Menu";
import { TitleText } from "./TitleText";

export type ViewTab = "chat" | "trajectory" | "changes";

export interface TopBarProps {
  readonly session: SessionDetail | null;
  /** The first message of a session that the server does not have yet. */
  readonly titleOverride?: string;
  /** The folder of the session and its full path. */
  readonly folder?: string;
  readonly folderPath?: string;
  /** The git branch of the folder; null without git, undefined while it is not known. */
  readonly branch?: string | null | undefined;
  readonly tab: ViewTab;
  readonly onTab: (tab: ViewTab) => void;
  /** How many files the Changes tab lists. */
  readonly changeCount?: number;
  readonly sidebarOpen: boolean;
  readonly onOpenSidebar: () => void;
  /** Only trouble is shown; null hides the badge. */
  readonly connection?: "reconnecting" | "offline" | null;
  /** The agent whose own view is open, and the way back from it. */
  readonly agentName?: string | null;
  readonly onBackToLead?: () => void;
  /** A chat changes no files, so it has no Changes tab. */
  readonly chat?: boolean;
  /** Makes the chat a code session in a folder, with the folder menu of Home. */
  readonly openIn?:
    | { readonly recent: readonly FolderRef[]; readonly disabled: boolean; readonly onPick: (path: string) => void; readonly onBrowse: () => void }
    | undefined;
}

const TABS: readonly { readonly id: ViewTab; readonly label: string }[] = [
  { id: "chat", label: "Chat" },
  { id: "changes", label: "Changes" },
  { id: "trajectory", label: "Trajectory" },
];

/** barTitle is "" on Home, where nothing has a title yet. */
function barTitle(session: SessionDetail | null, titleOverride: string): string {
  if (session === null || session.id === "draft") {
    return titleOverride.trim();
  }
  const title = typeof session.title === "string" ? session.title.trim() : "";
  return title.length > 0 ? title : "Untitled session";
}

/**
 * TopBar is the header of a session: its title, its folder and branch, and the
 * tabs. The button for the sidebar is here only while the sidebar is closed,
 * and on Home the header has nothing else.
 */
export function TopBar({
  session,
  titleOverride = "",
  folder = "",
  folderPath = "",
  branch,
  tab,
  onTab,
  changeCount = 0,
  sidebarOpen,
  onOpenSidebar,
  connection = null,
  agentName = null,
  onBackToLead,
  chat = false,
  openIn,
}: TopBarProps): React.ReactElement | null {
  const title = barTitle(session, titleOverride);
  if (title.length === 0 && sidebarOpen && connection === null) {
    return null;
  }
  const place = folder.length === 0 || branch === undefined ? folder : `${folder} / ${branch ?? "no git"}`;
  const tabs = chat ? TABS.filter((item) => item.id !== "changes") : TABS;
  const cycleTab = (direction: 1 | -1): void => {
    const index = tabs.findIndex((item) => item.id === tab);
    const next = tabs[(index + direction + tabs.length) % tabs.length];
    if (next !== undefined) {
      onTab(next.id);
      document.getElementById(`tab-${next.id}`)?.focus();
    }
  };
  return (
    <header className="topbar">
      <div className="topbar__leading">
        {sidebarOpen ? null : (
          <button type="button" className="icon-button topbar__sidebar" onClick={onOpenSidebar} aria-label="Open the sidebar" title="Open the sidebar">
            <IconSidebar size={18} />
          </button>
        )}
        {agentName !== null && onBackToLead !== undefined ? (
          <button type="button" className="button button--ghost button--small topbar__back" onClick={onBackToLead}>
            <IconChevron className="topbar__back-icon" />
            Back to chat
          </button>
        ) : null}
        {title.length > 0 ? (
          <div className="topbar__heading">
            <h1>
              <TitleText key={place} text={agentName ?? title} room=".topbar__heading" />
            </h1>
            {place.length > 0 ? (
              <span className="topbar__folder" title={folderPath}>
                {place}
              </span>
            ) : null}
          </div>
        ) : null}
      </div>

      <div className="topbar__trailing">
        {connection !== null ? (
          <span className={cx("badge", connection === "offline" ? "badge--failed" : "badge--warn")} title={`event stream ${connection}`}>
            {connection}
          </span>
        ) : null}
        {title.length > 0 ? (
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
                <span>{item.label}</span>
                {item.id === "changes" && changeCount > 0 ? <span className="tab__count">{changeCount}</span> : null}
              </button>
            ))}
          </div>
        ) : null}
        {title.length > 0 && openIn !== undefined ? (
          <div className="topbar__open">
            <MenuButton
              label="Folder"
              text="Open in a folder"
              value={null}
              choices={folderChoices(null, openIn.recent)}
              disabled={openIn.disabled}
              align="right"
              onPick={(path) => {
                if (path === OTHER_FOLDER) {
                  openIn.onBrowse();
                } else {
                  openIn.onPick(path);
                }
              }}
            />
          </div>
        ) : null}
      </div>
    </header>
  );
}
