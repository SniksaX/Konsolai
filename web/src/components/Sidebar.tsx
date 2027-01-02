import { CircleStop, Copy, FolderInput, MessageSquare, Pencil, Trash2 } from "lucide-react";
import * as React from "react";
import type { ProjectGroup, SessionKind, SessionSummary } from "../types";
import type { RunningTurnView } from "../turns";
import { cx, formatAge, statusLabel } from "../format";
import { nowRows, projectName, sessionMark, sessionsOf, sessionTitle } from "../sessionRows";
import type { NowRow } from "../sessionRows";
import { Glyph } from "../glyphs";
import "../styles/sidebar.css";
import { BrandMark } from "../brand";
import { chatDays, onSide } from "../side";
import type { Side } from "../side";
import { useSteady } from "../steady";
import { SideIcon, SideSwitch } from "./SideSwitch";
import { openMenu } from "./ContextMenu";
import { MenuButton } from "./Menu";
import type { MenuThing } from "./Menu";
import { copyOut } from "./Toast";
import { IconTeam, PlaceMenu, TeamGroups } from "./TeamsSide";
import type { TeamsSide } from "./TeamsSide";
import { conversationState, findTeams, placeName, teamsAt } from "../teams";
import type { ConversationState, Team, TeamConversation } from "../teams";
import { TitleText } from "./TitleText";
import { NO_PROJECT, byProject, moveChoices } from "../shared";
import type { MoveChoice, OpenProject, SharedProject, SideGroup } from "../shared";
import {
  IconCheck,
  IconClose,
  IconEdit,
  IconFolder,
  IconFolderOpen,
  IconPlus,
  IconSearch,
  IconSidebar,
  IconStop,
  IconTrash,
} from "../icons";

export interface SidebarProps {
  /** Of Chat and Code; a search shows all sides. */
  readonly projects: readonly ProjectGroup[];
  /** The side that is shown: only chats, only code sessions, or only teams. */
  readonly side: Side;
  /** How many sessions of each side wait for the user. */
  readonly waiting?: Readonly<Record<Side, number>>;
  readonly onSide: (side: Side) => void;
  /** null or absent: teams are off. */
  readonly team?: TeamsSide | null;
  readonly selectedId: string | null;
  readonly search: string;
  readonly onSearch: (value: string) => void;
  readonly onSelect: (id: string) => void;
  readonly onNewSession: () => void;
  readonly onClose: () => void;
  readonly onOpenHome: () => void;
  readonly onOpenUsage: () => void;
  readonly onOpenSettings: () => void;
  /** The page that is open instead of a session; its entry is marked. */
  readonly page: "usage" | "settings" | "home" | "project" | "team" | null;
  /** The projects of the database. null: this server has none, so the groups are the folders. */
  readonly shared?: readonly SharedProject[] | null;
  /** The project whose page is open. */
  readonly openProject?: OpenProject | null;
  readonly onOpenProject?: (open: OpenProject) => void;
  /** null takes the session out of its project. */
  readonly onMoveSession?: (session: SessionSummary, to: number | null) => void;
  /** History management (WEB-18). */
  readonly onRenameSession?: (session: SessionSummary) => void;
  readonly onDeleteSession?: (session: SessionSummary) => void;
  readonly renameId?: string | null;
  readonly renameValue?: string;
  readonly onRenameValueChange?: (value: string) => void;
  readonly onRenameCommit?: (sessionId: string) => void;
  readonly onRenameCancel?: () => void;
  readonly actionsBusy?: boolean;
  /** R8/R13: running turns and their per-session markers/stops. */
  readonly runningSessions?: ReadonlySet<string>;
  readonly runningViews?: readonly RunningTurnView[];
  readonly onStopTurn?: (turnId: string) => void;
  /** WEB-24 F4: project display preferences (display-only label/order/nest). */
  readonly onRenameProject?: (path: string, label: string) => void;
  readonly onMoveProject?: (fromPath: string, toPath: string, nest: boolean) => void;
  /** SSR/test seam: open the inline project rename form for this path. */
  readonly initialProjectRenamePath?: string;
  /** WEB-27 P6: collapsed project set (page-local; default expanded). */
  readonly collapsedProjects?: ReadonlySet<string>;
  readonly onToggleProject?: (path: string) => void;
  /** The search field opens from the Search row (or Ctrl+K). */
  readonly searchOpen?: boolean;
  readonly onSearchOpenChange?: (open: boolean) => void;
  /** The first message of a running session that is not stored, by session id. */
  readonly liveTitles?: Readonly<Record<string, string>>;
  /** Test seam: the time that Today is taken from. */
  readonly today?: number;
}

const NO_TITLES: Readonly<Record<string, string>> = {};
const NO_RUNNING: ReadonlySet<string> = new Set<string>();
const NO_VIEWS: readonly RunningTurnView[] = [];
const NEW_PROJECT: OpenProject = { id: null, folder: "" };
const NONE_WAIT: Readonly<Record<Side, number>> = { chat: 0, code: 0, team: 0 };
const NO_TEAMS: readonly Team[] = [];

/** Both keys work everywhere; the row names the one of this system. */
function shortcut(key: string): string {
  const mac = typeof navigator !== "undefined" && /mac|iphone|ipad/i.test(navigator.platform ?? "");
  return mac ? `\u2318${key}` : `Ctrl ${key}`;
}

function IconBars(): React.ReactElement {
  return (
    <svg width={16} height={16} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden="true" focusable="false">
      <path d="M3 13V9M8 13V3M13 13V6.5" />
    </svg>
  );
}

function IconNewProject(): React.ReactElement {
  return (
    <svg width={16} height={16} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      <path d="M2 12.2V4.3c0-.5.4-.8.8-.8h3l1.5 1.7h5.9c.5 0 .8.4.8.8v2" />
      <path d="M2 12.2c0 .5.4.8.8.8H8M11.8 9.8v4.4M9.6 12H14" />
    </svg>
  );
}

function IconSliders(): React.ReactElement {
  return (
    <svg width={16} height={16} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden="true" focusable="false">
      <path d="M2 5h6M12 5h2M2 11h2M8 11h6" />
      <circle cx="10" cy="5" r="1.8" />
      <circle cx="6" cy="11" r="1.8" />
    </svg>
  );
}

/** What a session row can do, the same under "Now" and in a project. */
type RowProps = Pick<
  SidebarProps,
  | "onSelect"
  | "onRenameSession"
  | "onDeleteSession"
  | "onStopTurn"
  | "onMoveSession"
  | "renameId"
  | "renameValue"
  | "onRenameValueChange"
  | "onRenameCommit"
  | "onRenameCancel"
  | "actionsBusy"
> & {
  readonly sessionId: string;
  readonly title: string;
  readonly session: SessionSummary | null;
  readonly selected: boolean;
  /** Set for a session that waits or runs. */
  readonly now?: NowRow | undefined;
  /** What the team of the session does, in place of now. */
  readonly state?: ConversationState | undefined;
  /** Its side, in the results of a search. */
  readonly found?: SessionKind | undefined;
  /** Where it can go. With it the row has one menu for all it can do. */
  readonly moves?: readonly MoveChoice[] | undefined;
};

function SessionRow({
  sessionId,
  title,
  session,
  selected,
  now,
  state,
  found,
  moves,
  onSelect,
  onRenameSession,
  onDeleteSession,
  onStopTurn,
  onMoveSession,
  renameId,
  renameValue = "",
  onRenameValueChange,
  onRenameCommit,
  onRenameCancel,
  actionsBusy = false,
}: RowProps): React.ReactElement {
  if (renameId === sessionId) {
    return (
      <form
        className="sb-rename"
        onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
          event.preventDefault();
          onRenameCommit?.(sessionId);
        }}
      >
        <label className="sr-only" htmlFor={`session-rename-${sessionId}`}>
          Rename session
        </label>
        <input
          id={`session-rename-${sessionId}`}
          type="text"
          value={renameValue}
          maxLength={120}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
            onRenameValueChange?.(event.target.value);
          }}
          onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
            if (event.key === "Escape") {
              event.preventDefault();
              event.stopPropagation();
              onRenameCancel?.();
            }
          }}
        />
        <button type="submit" className="icon-button sb-action" aria-label="Save session name" disabled={actionsBusy}>
          <IconCheck />
        </button>
        <button type="button" className="icon-button sb-action" aria-label="Cancel rename" onClick={() => onRenameCancel?.()}>
          <IconClose />
        </button>
      </form>
    );
  }
  const failReason = session?.status === "failed" && typeof session.last_reason === "string" ? session.last_reason.trim() : "";
  const status = statusLabel(session?.status ?? "finished");
  // What the row does not say: the project of a row under "Now", else its state and age.
  const hint = state !== undefined ? state.label : now !== undefined && now.side === "code" ? now.folder : failReason.length > 0 ? `failed · ${failReason}` : `${status} · ${formatAge(session?.age_ms)}`;
  const turnId = now?.turnId ?? null;
  // The open session has its Stop in the message box.
  const canStop = turnId !== null && onStopTurn !== undefined && !selected;
  const canRename = session !== null && onRenameSession !== undefined;
  const canDelete = session !== null && onDeleteSession !== undefined;
  const things: readonly MenuThing[] = [
    ...(selected ? [] : [{ value: "open", name: "Open", Icon: MessageSquare }]),
    ...(canRename ? [{ value: "rename", name: "Rename", Icon: Pencil }] : []),
    ...(moves ?? []).map((move) => ({ value: `move:${move.to ?? ""}`, name: move.name, note: move.note, Icon: FolderInput })),
    { value: "copy", name: "Copy the title", Icon: Copy },
    ...(canStop ? [{ value: "stop", name: "Stop the turn", Icon: CircleStop, disabled: now?.stopping === true }] : []),
    ...(canDelete ? [{ value: "delete", name: "Delete", Icon: Trash2, danger: true }] : []),
  ];
  const pick = (value: string): void => {
    if (value === "open") {
      onSelect(sessionId);
    } else if (value === "copy") {
      copyOut(title);
    } else if (value === "stop") {
      if (turnId !== null) {
        onStopTurn?.(turnId);
      }
    } else if (session === null) {
      return;
    } else if (value === "rename") {
      onRenameSession?.(session);
    } else if (value === "delete") {
      onDeleteSession?.(session);
    } else {
      const to = value.slice("move:".length);
      onMoveSession?.(session, to.length > 0 ? Number(to) : null);
    }
  };
  return (
    <div onContextMenu={(event: React.MouseEvent<HTMLDivElement>) => openMenu(event, { label: `Menu of ${title}`, things, onPick: pick })} className={cx("sb-row", (now !== undefined || (state !== undefined && state.text.length > 0)) && "sb-row--now", selected && "sb-row--active")}>
      <button
        type="button"
        className="sb-row__open"
        onClick={() => {
          onSelect(sessionId);
        }}
        aria-current={selected ? "page" : undefined}
        title={hint}
      >
        {state !== undefined ? (
          <Glyph name={state.mark} label={state.label} size={12} className={`sb-row__mark tone--${state.tone}`} />
        ) : now !== undefined ? (
          <Glyph name={now.mark} size={12} className="sb-row__mark" />
        ) : (
          <Glyph name={sessionMark(status)} label={status} size={12} className="sb-row__mark" />
        )}
        <span className="sb-row__body">
          <span className="sb-row__title">
            <TitleText text={title} room=".sb-row" />
          </span>
          {now !== undefined ? <span className={cx("sb-row__text", now.kind === "waiting" && "sb-row__text--waiting")}>{now.text}</span> : null}
          {state !== undefined && state.text.length > 0 ? <span className={cx("sb-row__text", state.tone === "warn" ? "sb-row__text--waiting" : state.tone === "muted" && "sb-row__text--quiet")}>{state.text}</span> : null}
        </span>
        {found !== undefined ? (
          <span className="sb-row__side">
            <SideIcon side={found} label={found === "chat" ? "Chat" : "Code"} />
          </span>
        ) : null}
      </button>
      {canStop || canRename || canDelete ? (
        <span className="sb-row__actions">
          {canStop ? (
            <button
              type="button"
              className="icon-button sb-action sb-action--danger session-row__stop"
              aria-label={`Stop the turn in ${title}`}
              title="Stop this session's turn"
              disabled={now?.stopping === true}
              onClick={() => {
                onStopTurn(turnId);
              }}
            >
              <IconStop />
            </button>
          ) : null}
          {session !== null && moves !== undefined ? (
            <MenuButton
              dots
              align="right"
              label={`Menu of ${title}`}
              text=""
              value={null}
              choices={things}
              onPick={pick}
            />
          ) : null}
          {canRename && moves === undefined ? (
            <button
              type="button"
              className="icon-button sb-action"
              aria-label={`Rename ${title}`}
              title="Rename session"
              onClick={() => {
                onRenameSession(session);
              }}
            >
              <IconEdit />
            </button>
          ) : null}
          {canDelete && moves === undefined ? (
            <button
              type="button"
              className="icon-button sb-action sb-action--danger"
              aria-label={`Delete ${title}`}
              title="Delete session"
              onClick={() => {
                onDeleteSession(session);
              }}
            >
              <IconTrash />
            </button>
          ) : null}
        </span>
      ) : null}
    </div>
  );
}

/** ProjectTitle opens the page of its project. The folder at its end folds the sessions. */
function ProjectTitle({
  group,
  open,
  folded,
  hides,
  onOpen,
  onFold,
  onMove,
}: {
  readonly group: SideGroup;
  readonly open: boolean;
  readonly folded: boolean;
  /** The open session is in it and folded away. */
  readonly hides: boolean;
  readonly onOpen: () => void;
  readonly onFold?: () => void;
  readonly onMove?: (from: string, to: string, nest: boolean) => void;
}): React.ReactElement {
  return (
    <h2
      className={cx("project__title project__title--opens", open && "project__title--open")}
      draggable={onMove !== undefined}
      onDragStart={(event: DragEvent) => {
        event.dataTransfer?.setData("text/plain", group.key);
      }}
      onDragOver={(event: DragEvent) => {
        if (onMove !== undefined) {
          event.preventDefault();
        }
      }}
      onDrop={(event: DragEvent) => {
        event.preventDefault();
        const source = event.dataTransfer?.getData("text/plain") ?? "";
        if (source.startsWith("/") && source !== group.key) {
          onMove?.(source, group.key, event.altKey);
        }
      }}
    >
      <button type="button" className="project__open" aria-label={`Project ${group.name}`} aria-current={open ? "page" : undefined} title={group.folder.length > 0 ? group.folder : undefined} onClick={onOpen}>
        <span className="project__name">{group.name}</span>
      </button>
      {hides ? (
        <span className="project__selected-marker" role="img" title="Contains the selected session" aria-label="Contains the selected session">
          <Glyph name="dot" size={12} className="sb-row__mark--active" />
        </span>
      ) : null}
      {onFold !== undefined ? (
        <button type="button" className={cx("icon-button sb-action project__fold", folded && "project__fold--folded")} aria-expanded={!folded} aria-label={`${folded ? "Expand" : "Collapse"} project ${group.name}`} onClick={onFold}>
          {folded ? <IconFolder size={14} /> : <IconFolderOpen size={14} />}
        </button>
      ) : null}
    </h2>
  );
}

/**
 * Sidebar: the way to Home, the switch between Chat, Code and Teams, New, Search
 * and New project or New team. Then the sessions of that side, each under its project. Without a
 * database there are no projects: then the chats stand by day, and the code
 * sessions under "Now" (those that wait or run) and under their folders. At the
 * bottom Consumption and Settings.
 */
export function Sidebar({
  projects: newestProjects,
  side,
  waiting = NONE_WAIT,
  onSide: changeSide,
  team: newestTeam = null,
  selectedId,
  search,
  onSearch,
  onSelect,
  onNewSession,
  onClose,
  onOpenHome,
  onOpenUsage,
  onOpenSettings,
  page = null,
  shared: newestShared = null,
  openProject = null,
  onOpenProject,
  onMoveSession,
  onRenameSession,
  onDeleteSession,
  renameId = null,
  renameValue = "",
  onRenameValueChange,
  onRenameCommit,
  onRenameCancel,
  actionsBusy = false,
  runningSessions: newestRunning = NO_RUNNING,
  runningViews: newestViews = NO_VIEWS,
  onStopTurn,
  onRenameProject,
  onMoveProject,
  initialProjectRenamePath,
  collapsedProjects = new Set<string>(),
  onToggleProject,
  searchOpen,
  onSearchOpenChange,
  liveTitles = NO_TITLES,
  today,
}: SidebarProps): React.ReactElement {
  // A turn that starts or ends moves the rows. While the mouse moves over them
  // they stay; what the user does here counts at once.
  const [{ projects, shared, runningSessions, runningViews, teams }, onMove] = useSteady(
    { projects: newestProjects, shared: newestShared, runningSessions: newestRunning, runningViews: newestViews, teams: newestTeam?.teams ?? NO_TEAMS },
    [side, search, selectedId, page, newestTeam?.place ?? "", renameId, actionsBusy, [...collapsedProjects].join("\n")].join("\n"),
  );
  const projectList = Array.isArray(projects) ? projects.filter((project) => project !== null && typeof project === "object") : [];
  const filtered = onSide(projectList, "code").filter((project) => (sessionsOf(project).length > 0 || search.length === 0));
  const live = nowRows({ projects: projectList, views: runningViews, runningIds: runningSessions, titles: liveTitles, search });
  const now = live.filter((row) => row.side === "code");
  const nowIds = new Set(now.map((row) => row.sessionId));
  const liveChats = new Map(live.filter((row) => row.side === "chat").map((row) => [row.sessionId, row]));
  const chats = onSide(projectList, "chat").flatMap(sessionsOf);
  // A chat that runs and is not in the list yet stands first.
  const unlisted = [...liveChats.values()].filter((row) => row.session === null);
  const looking = search.trim().length > 0;
  const codeShown = looking || side === "code";
  const chatsShown = looking || side === "chat";
  const [projectRenamePath, setProjectRenamePath] = React.useState<string | null>(initialProjectRenamePath ?? null);
  const [projectRenameValue, setProjectRenameValue] = React.useState("");
  const [localSearchOpen, setLocalSearchOpen] = React.useState(false);
  const searching = (searchOpen ?? localSearchOpen) || search.length > 0;
  const setSearching = (open: boolean): void => {
    if (onSearchOpenChange !== undefined) {
      onSearchOpenChange(open);
    } else {
      setLocalSearchOpen(open);
    }
  };
  const rowProps = {
    onSelect,
    onRenameSession,
    onDeleteSession,
    onStopTurn,
    onMoveSession,
    renameId,
    renameValue,
    onRenameValueChange,
    onRenameCommit,
    onRenameCancel,
    actionsBusy,
  };
  // One entry is the current one: a page, or the session.
  const isOpen = (id: string): boolean => page === null && id === selectedId;
  const found = (kind: SessionKind): SessionKind | undefined => (looking ? kind : undefined);
  const chatList = (
    <>
      {unlisted.length > 0 ? (
        <ul className="sb-rows">
          {unlisted.map((row) => (
            <li key={row.sessionId}>
              <SessionRow {...rowProps} sessionId={row.sessionId} title={row.title} session={null} selected={isOpen(row.sessionId)} now={row} />
            </li>
          ))}
        </ul>
      ) : null}
      {chatDays(chats, today ?? Date.now()).map((group) => (
        <section key={group.name} className="sb-now" aria-label={group.name}>
          <h2 className="sb-now__title">{group.name}</h2>
          <ul className="sb-rows">
            {group.sessions.map((session) => (
              <li key={session.id}>
                <SessionRow {...rowProps} sessionId={session.id} title={sessionTitle(session)} session={session} selected={isOpen(session.id)} now={liveChats.get(session.id)} found={found("chat")} />
              </li>
            ))}
          </ul>
        </section>
      ))}
    </>
  );
  const codeList = (
    <>
      {now.length > 0 ? (
        <section className="sb-now" aria-label="Now">
          <h2 className="sb-now__title">Now</h2>
          <ul className="sb-rows">
            {now.map((row) => (
              <li key={row.sessionId}>
                <SessionRow {...rowProps} sessionId={row.sessionId} title={row.title} session={row.session} selected={isOpen(row.sessionId)} now={row} found={found("code")} />
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      {filtered.map((project, index) => {
        const projectPath = project.workspace ?? project.id;
        const projectDisplay = projectName(project);
        const all = sessionsOf(project);
        const rest = all.filter((session) => !nowIds.has(session.id));
        const isEmpty = all.length === 0 && !runningViews.some((view) => view.workspace === projectPath);
        // All its sessions stand under "Now": its name comes back with the
        // first one that ends. A project with others inside it stays.
        if (rest.length === 0 && !isEmpty && filtered[index + 1]?.depth !== 1) {
          return null;
        }
        return (
        <section
          key={projectPath}
          className={cx("project", project.depth === 1 && "project--nested", project.hidden === true && "project--hidden")}
          aria-level={project.depth === 1 ? 2 : 1}
        >
          {projectRenamePath === projectPath ? (
            <form
              className="project__rename-form"
              onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
                event.preventDefault();
                if (projectRenameValue.trim().length > 0) {
                  onRenameProject?.(projectPath, projectRenameValue);
                }
                setProjectRenamePath(null);
              }}
            >
              <label className="sr-only" htmlFor={`project-rename-${projectPath}`}>
                Rename project
              </label>
              <input
                id={`project-rename-${projectPath}`}
                type="text"
                maxLength={80}
                value={projectRenameValue}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => setProjectRenameValue(event.target.value)}
                onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
                  if (event.key === "Escape") {
                    event.preventDefault();
                    setProjectRenamePath(null);
                  }
                }}
              />
              <button type="submit" className="icon-button sb-action" aria-label="Save project name">
                <IconCheck />
              </button>
              <button type="button" className="icon-button sb-action" aria-label="Cancel project rename" onClick={() => setProjectRenamePath(null)}>
                <IconClose />
              </button>
            </form>
          ) : (
            <h2
              className="project__title"
              onClick={(event: React.MouseEvent<HTMLHeadingElement>) => {
                const target = event.target as HTMLElement;
                if (target.closest("button") !== null || onToggleProject === undefined) {
                  return;
                }
                onToggleProject(projectPath);
              }}
              draggable={onMoveProject !== undefined}
              onDragStart={(event: DragEvent) => {
                const transfer = event.dataTransfer;
                if (transfer === null) {
                  return;
                }
                transfer.setData("text/plain", projectPath);
                transfer.effectAllowed = "move";
              }}
              onDragOver={(event: DragEvent) => {
                if (onMoveProject !== undefined) {
                  event.preventDefault();
                }
              }}
              onDrop={(event: DragEvent) => {
                event.preventDefault();
                const transfer = event.dataTransfer;
                const source = transfer === null ? "" : transfer.getData("text/plain");
                if (source.length > 0 && source !== projectPath) {
                  onMoveProject?.(source, projectPath, event.altKey);
                }
              }}
              title={onMoveProject !== undefined ? "Drag to reorder; Alt+drop to nest one level" : undefined}
            >
              <button
                type="button"
                className="project__collapse"
                aria-expanded={!collapsedProjects.has(projectPath)}
                aria-controls={`project-sessions-${projectPath}`}
                aria-label={`${collapsedProjects.has(projectPath) ? "Expand" : "Collapse"} project ${projectDisplay}`}
                onClick={(event: React.MouseEvent<HTMLButtonElement>) => {
                  event.stopPropagation();
                  onToggleProject?.(projectPath);
                }}
              >
                <span className="project__name">{projectDisplay}</span>
                {collapsedProjects.has(projectPath) ? (
                  <IconFolder size={14} className="project__icon" />
                ) : (
                  <IconFolderOpen size={14} className="project__icon project__icon--open" />
                )}
              </button>
              {collapsedProjects.has(projectPath) &&
              rest.some((session) => isOpen(session.id)) ? (
                <span
                  className="project__selected-marker"
                  role="img"
                  title="Contains the selected session"
                  aria-label="Contains the selected session"
                >
                  <Glyph name="dot" size={12} className="sb-row__mark--active" />
                </span>
              ) : null}
              {onRenameProject !== undefined ? (
                <button
                  type="button"
                  className="icon-button sb-action project__action project__rename-button"
                  aria-label={`Rename project ${projectDisplay}`}
                  onClick={() => {
                    setProjectRenamePath(projectPath);
                    setProjectRenameValue(projectDisplay);
                  }}
                >
                  <IconEdit />
                </button>
              ) : null}
            </h2>
          )}
          {collapsedProjects.has(projectPath) ? null : rest.length === 0 ? (
            isEmpty ? (
              <p className="sb-note" id={`project-sessions-${projectPath}`}>
                No sessions in this project yet.
              </p>
            ) : null
          ) : (
            <ul className="sb-rows" id={`project-sessions-${projectPath}`}>
              {rest.map((session) => (
                <li key={session.id}>
                  <SessionRow {...rowProps} sessionId={session.id} title={sessionTitle(session)} session={session} selected={isOpen(session.id)} found={found("code")} />
                </li>
              ))}
            </ul>
          )}
        </section>
        );
      })}
    </>
  );
  const team = newestTeam === null ? null : { ...newestTeam, teams };
  const teamRow = (session: TeamConversation, of: Team): React.ReactElement => {
    const summary: SessionSummary = { id: session.id, title: session.title, status: "finished", age_ms: 0, updated_at: session.updatedAt };
    return <SessionRow {...rowProps} sessionId={session.id} title={session.title} session={summary} selected={isOpen(session.id)} state={conversationState(session, of.general)} moves={[]} />;
  };
  const wanted = search.trim().toLowerCase();
  const foundTeams = team === null || !looking ? [] : findTeams(team.teams, wanted);
  const placeTeams = team === null || looking || side !== "team" ? [] : teamsAt(team.teams, team.place);
  const teamList =
    team === null ? null : (
      <TeamGroups
        teams={looking ? foundTeams : placeTeams}
        openCard={page === "team" ? team.openCard : null}
        onOpenCard={team.onOpenCard}
        onStart={team.onStart}
        onDelete={team.onDelete}
        folded={collapsedProjects}
        isOpen={isOpen}
        {...(looking ? { project: (one: Team) => placeName(one.projectId ?? 0, team.projects) } : { onFold: onToggleProject })}
        row={teamRow}
      />
    );
  const liveById = new Map(live.map((row) => [row.sessionId, row]));
  const groups = shared === null ? [] : byProject(projectList, shared, [...(codeShown ? (["code"] as const) : []), ...(chatsShown ? (["chat"] as const) : [])], looking);
  // What runs and is not in the list yet stands first.
  const starting = live.filter((row) => row.session === null && (row.side === "code" ? codeShown : chatsShown));
  const byProjects = (
    <>
      {starting.length > 0 ? (
        <ul className="sb-rows">
          {starting.map((row) => (
            <li key={row.sessionId}>
              <SessionRow {...rowProps} sessionId={row.sessionId} title={row.title} session={null} selected={isOpen(row.sessionId)} now={row} found={found(row.side)} />
            </li>
          ))}
        </ul>
      ) : null}
      {groups.map((group) => {
        const folded = !looking && collapsedProjects.has(group.key);
        // What waits or runs never hides in a folded project.
        const live = group.sessions.filter(({ session }) => liveById.has(session.id));
        const rows = folded ? live : [...live, ...group.sessions.filter(({ session }) => !liveById.has(session.id))];
        const open = page === "project" && openProject !== null && (group.id !== null ? openProject.id === group.id : openProject.id === null && group.folder.length > 0 && openProject.folder === group.folder);
        return (
          <section key={group.key} className={cx("project", group.depth === 1 && "project--nested")} aria-level={group.depth === 1 ? 2 : 1} aria-label={group.name}>
            {group.key === NO_PROJECT ? (
              <h2 className="project__title project__title--none">{group.name}</h2>
            ) : (
              <ProjectTitle
                group={group}
                open={open}
                folded={folded}
                hides={folded && group.sessions.some(({ session }) => isOpen(session.id) && !liveById.has(session.id))}
                onOpen={() => onOpenProject?.({ id: group.id, folder: group.folder })}
                {...(onToggleProject !== undefined && group.sessions.length > 0 && !looking ? { onFold: () => onToggleProject(group.key) } : {})}
                {...(onMoveProject !== undefined && group.folder.length > 0 ? { onMove: onMoveProject } : {})}
              />
            )}
            {rows.length > 0 ? (
              <ul className="sb-rows">
                {rows.map(({ session, side: kind }) => (
                  <li key={session.id}>
                    <SessionRow
                      {...rowProps}
                      sessionId={session.id}
                      title={sessionTitle(session)}
                      session={session}
                      selected={isOpen(session.id)}
                      now={liveById.get(session.id)}
                      found={found(kind)}
                      moves={onMoveSession === undefined ? undefined : moveChoices({ ...session, kind }, shared ?? [])}
                    />
                  </li>
                ))}
              </ul>
            ) : null}
          </section>
        );
      })}
    </>
  );
  const nothing = foundTeams.length + placeTeams.length > 0 ? false : side === "team" && !looking ? true : shared !== null ? groups.length + starting.length === 0 : (!codeShown || now.length + filtered.length === 0) && (!chatsShown || chats.length + unlisted.length === 0);
  return (
    <aside className="sidebar" aria-label="Sessions" onPointerMove={onMove}>
      <div className="sb-brand">
        <a
          className="sb-brand__home"
          href="/"
          aria-label="Konsolai, go to Home"
          onClick={(event: React.MouseEvent<HTMLAnchorElement>) => {
            // A click that opens another tab stays the browser's.
            if (event.ctrlKey || event.metaKey || event.shiftKey) {
              return;
            }
            event.preventDefault();
            onOpenHome();
          }}
        >
          <span className="brand-mark" aria-hidden="true">
            <BrandMark size={26} />
          </span>
          <span className="sb-brand__name">Konsolai</span>
        </a>
        <button type="button" className="icon-button sb-brand__close" onClick={onClose} aria-label="Close the sidebar" title="Close the sidebar">
          <IconSidebar size={18} />
        </button>
      </div>

      <SideSwitch side={side} waiting={waiting} teams={newestTeam !== null} onSide={changeSide} />

      {side === "team" && team !== null ? <PlaceMenu side={team} /> : null}

      <div className="sb-menu">
        <button type="button" className="sb-item" aria-current={page === "home" ? "page" : undefined} onClick={onNewSession}>
          <IconPlus />
          <span className="sb-item__name">{side === "team" ? "New conversation" : side === "chat" ? "New chat" : "New session"}</span>
          <kbd className="sb-item__key">{shortcut("N")}</kbd>
        </button>
        <button
          type="button"
          className="sb-item"
          aria-label="Search sessions"
          aria-expanded={searching}
          title={`Search sessions (${shortcut("K")})`}
          onClick={() => {
            if (searching) {
              onSearch("");
            }
            setSearching(!searching);
          }}
        >
          <IconSearch />
          <span className="sb-item__name">Search</span>
          <kbd className="sb-item__key">{shortcut("K")}</kbd>
        </button>
        {searching ? (
          <input
            id="session-search"
            className="sb-search"
            type="search"
            value={search}
            autoFocus={search.length === 0}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              onSearch(event.target.value);
            }}
            onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
              if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                onSearch("");
                setSearching(false);
              }
            }}
            placeholder="Search sessions"
            aria-label="Search sessions"
          />
        ) : null}
        {side === "team" && team !== null ? (
          <button type="button" className="sb-item" aria-current={page === "team" && team.openCard === 0 ? "page" : undefined} onClick={team.onNewTeam}>
            <IconTeam />
            <span className="sb-item__name">New team</span>
          </button>
        ) : null}
        {shared !== null ? (
          <button
            type="button"
            className="sb-item"
            aria-current={page === "project" && openProject?.id === null && openProject.folder.length === 0 ? "page" : undefined}
            onClick={() => {
              onOpenProject?.(NEW_PROJECT);
            }}
          >
            <IconNewProject />
            <span className="sb-item__name">New project</span>
          </button>
        ) : null}
      </div>

      {/* The key makes the list of the other side a new one, which comes in from its side. */}
      <nav key={looking ? "found" : side === "team" ? `team-${team?.place ?? 0}` : side} className={`sb-list sb-list--${looking ? "found" : side}`} aria-label={looking ? "Found" : side === "team" ? "Teams" : side === "chat" ? "Chats" : "Projects and sessions"}>
        {side === "team" ? teamList : null}
        {side === "team" && !looking ? null : shared !== null ? (
          byProjects
        ) : (
          <>
            {looking && side === "chat" ? chatList : null}
            {codeShown ? codeList : null}
            {chatsShown && !(looking && side === "chat") ? chatList : null}
          </>
        )}
        {side !== "team" ? teamList : null}
        {nothing ? (
          <div className="sb-empty">
            <p>{looking ? `No sessions match ${search.trim()}` : side === "team" ? "No team here yet" : side === "chat" ? "No chats yet" : "No sessions yet"}</p>
            {looking ? (
              <button type="button" className="team-link" onClick={() => onSearch("")}>
                Clear the search
              </button>
            ) : (
              <p className="sb-empty__hint">{side === "team" ? "A team splits a big job. New team makes one." : side === "chat" ? "Ask anything. Your chats stay here." : "Say what to build or fix. Your sessions stay here."}</p>
            )}
          </div>
        ) : null}
      </nav>

      <footer className="sb-foot">
        <button type="button" className="sb-item" aria-current={page === "usage" ? "page" : undefined} onClick={onOpenUsage}>
          <IconBars />
          <span className="sb-item__name">Consumption</span>
        </button>
        <button type="button" className="sb-item" aria-current={page === "settings" ? "page" : undefined} onClick={onOpenSettings}>
          <IconSliders />
          <span className="sb-item__name">Settings</span>
        </button>
      </footer>
    </aside>
  );
}
