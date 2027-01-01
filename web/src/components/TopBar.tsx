import * as React from "react";
import type { SessionDetail } from "../types";
import { cx } from "../format";
import { IconChevron, IconSidebar } from "../icons";
import { knowsText } from "../shared";
import type { SharedProject } from "../shared";
import { FolderMenu } from "./FolderMenu";
import { LeadButton } from "./LeadButton";
import { MenuButton } from "./Menu";
import { TitleText } from "./TitleText";

export type ViewTab = "chat" | "trajectory" | "changes" | "work";

export interface TopBarProps {
  readonly session: SessionDetail | null;
  /** The first message of a session that the server does not have yet. */
  readonly titleOverride?: string;
  /** The full path of the folder of the session. */
  readonly folderPath?: string;
  /** The home folder: the path is shown from there. */
  readonly home?: string;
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
  /** The project of a chat, and where the chat can go. Absent without projects. */
  readonly project?: ChatProject | undefined;
  /** The team of the conversation. */
  readonly team?: BarTeam | undefined;
  /** The way back to the general lead of the project; null on its own pages and without one. */
  readonly lead?: LeadWay | null;
  /** What waits on the hidden sides of the sidebar, such as "Code: 1 session waits for you". */
  readonly waiting?: string;
  /** The button with the pages and files of the conversation. */
  readonly shelf?: React.ReactNode;
}

export interface BarTeam {
  readonly name: string;
  readonly general: boolean;
  /** It changes no files. */
  readonly noFolder: boolean;
  /** Opens its card. */
  readonly onOpen: () => void;
}

export interface LeadWay {
  readonly name: string;
  /** Opens its last conversation, or a new one. */
  readonly onOpen: () => void;
}

export interface ChatProject {
  /** null: the chat stands by itself. */
  readonly current: { readonly id: number; readonly name: string } | null;
  readonly projects: readonly SharedProject[];
  readonly onPick: (id: number | null) => void;
}

const TABS: readonly { readonly id: ViewTab; readonly label: string }[] = [
  { id: "chat", label: "Chat" },
  { id: "changes", label: "Changes" },
  { id: "trajectory", label: "Trajectory" },
];

const TEAM_TABS: readonly { readonly id: ViewTab; readonly label: string }[] = [
  { id: "chat", label: "Conversation" },
  { id: "work", label: "Work" },
  { id: "changes", label: "Changes" },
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
  folderPath = "",
  home = "",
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
  project,
  team,
  lead = null,
  waiting = "",
  shelf = null,
}: TopBarProps): React.ReactElement | null {
  const title = barTitle(session, titleOverride);
  if (title.length === 0 && sidebarOpen && connection === null && project === undefined && lead === null) {
    return null;
  }
  const openLabel = waiting.length > 0 ? `Open the sidebar. ${waiting}` : "Open the sidebar";
  const tabs = team !== undefined ? TEAM_TABS.filter((item) => !(team.noFolder || team.general) || item.id !== "changes") : chat ? TABS.filter((item) => item.id !== "changes") : TABS;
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
      <div className={cx("topbar__leading", project !== undefined && "topbar__leading--project")}>
        {sidebarOpen ? null : (
          <button type="button" className="icon-button topbar__sidebar" onClick={onOpenSidebar} aria-label={openLabel} title={openLabel}>
            <IconSidebar size={18} />
            {waiting.length > 0 ? <span className="topbar__wait" /> : null}
          </button>
        )}
        {agentName !== null && onBackToLead !== undefined ? (
          <button type="button" className="button button--ghost button--small topbar__back" onClick={onBackToLead}>
            <IconChevron className="topbar__back-icon" />
            Back to chat
          </button>
        ) : null}
        {lead !== null ? <LeadButton name={lead.name} onClick={lead.onOpen} /> : null}
        {title.length > 0 ? (
          <div className="topbar__heading">
            {team !== undefined ? (
              <>
                <button type="button" className="topbar__team" title={`Card of the team ${team.name}`} onClick={team.onOpen}>
                  {team.name}
                </button>
                <span className="topbar__slash" aria-hidden="true">
                  /
                </span>
              </>
            ) : null}
            <h1>
              <TitleText key={`${folderPath} ${branch ?? ""}`} text={agentName ?? title} room=".topbar__heading" />
            </h1>
            {folderPath.length > 0 ? <FolderMenu path={folderPath} home={home} branch={branch} /> : null}
          </div>
        ) : null}
        {project !== undefined && agentName === null ? (
          <MenuButton
            label="Project"
            text={project.current?.name ?? "No project"}
            value={String(project.current?.id ?? "")}
            choices={[
              ...project.projects.map((one) => ({ value: String(one.id), name: one.name, note: knowsText(one) })),
              { value: "", name: "No project", note: "A chat by itself" },
            ]}
            onPick={(id: string) => {
              project.onPick(id.length > 0 ? Number(id) : null);
            }}
          />
        ) : null}
      </div>

      <div className="topbar__trailing">
        {connection !== null ? (
          <span className={cx("badge", connection === "offline" ? "badge--failed" : "badge--warn")} role="status" title="The page lost its connection. What runs goes on, and the page shows it as soon as it is back.">
            {connection === "offline" ? "No connection, the work goes on" : "Connecting again"}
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
        {shelf}
      </div>
    </header>
  );
}
