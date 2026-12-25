import * as React from "react";
import type { ProjectGroup, SessionSummary } from "../types";
import type { RunningTurnView } from "../turns";
import { cx, formatAge, statusLabel } from "../format";
import { nowRows, projectName, sessionMark, sessionsOf, sessionTitle } from "../sessionRows";
import type { NowRow } from "../sessionRows";
import { Glyph } from "../glyphs";
import "../styles/sidebar.css";
import { BrandMark } from "../brand";
import { TitleText } from "./TitleText";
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
  readonly projects: readonly ProjectGroup[];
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
  readonly page: "usage" | "settings" | "home" | null;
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
}

const NO_TITLES: Readonly<Record<string, string>> = {};
const NO_RUNNING: ReadonlySet<string> = new Set<string>();
/** So many chats before "Show all". */
const CHATS_SHOWN = 10;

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
  /** Set for a row under "Now". */
  readonly now?: NowRow;
};

function SessionRow({
  sessionId,
  title,
  session,
  selected,
  now,
  onSelect,
  onRenameSession,
  onDeleteSession,
  onStopTurn,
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
  // What the row does not say: the project of a row under "Now", else how and when it ended.
  const hint = now !== undefined ? now.folder : failReason.length > 0 ? `failed · ${failReason}` : `${status} · ${formatAge(session?.age_ms)}`;
  const turnId = now?.turnId ?? null;
  // The open session has its Stop in the message box.
  const canStop = turnId !== null && onStopTurn !== undefined && !selected;
  const canRename = session !== null && onRenameSession !== undefined;
  const canDelete = session !== null && onDeleteSession !== undefined;
  return (
    <div className={cx("sb-row", now !== undefined && "sb-row--now", selected && "sb-row--active")}>
      <button
        type="button"
        className="sb-row__open"
        onClick={() => {
          onSelect(sessionId);
        }}
        aria-current={selected ? "page" : undefined}
        title={hint}
      >
        {now !== undefined ? (
          <Glyph name={now.mark} size={12} className="sb-row__mark" />
        ) : (
          <Glyph name={sessionMark(status)} label={status} size={12} className="sb-row__mark" />
        )}
        <span className="sb-row__body">
          <span className="sb-row__title">
            <TitleText text={title} room=".sb-row" />
          </span>
          {now !== undefined ? <span className={cx("sb-row__text", now.kind === "waiting" && "sb-row__text--waiting")}>{now.text}</span> : null}
        </span>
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
          {canRename ? (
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
          {canDelete ? (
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

/**
 * Sidebar: the way to Home, New session and Search, then "Now" (the sessions
 * that wait or run), the chats, then each project with its other sessions, and
 * at the bottom Consumption and Settings.
 */
export function Sidebar({
  projects,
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
  onRenameSession,
  onDeleteSession,
  renameId = null,
  renameValue = "",
  onRenameValueChange,
  onRenameCommit,
  onRenameCancel,
  actionsBusy = false,
  runningSessions = NO_RUNNING,
  runningViews = [],
  onStopTurn,
  onRenameProject,
  onMoveProject,
  initialProjectRenamePath,
  collapsedProjects = new Set<string>(),
  onToggleProject,
  searchOpen,
  onSearchOpenChange,
  liveTitles = NO_TITLES,
}: SidebarProps): React.ReactElement {
  const projectList = Array.isArray(projects) ? projects.filter((project) => project !== null && typeof project === "object") : [];
  const filtered = projectList.filter((project) => project.chats !== true && (sessionsOf(project).length > 0 || search.length === 0));
  const now = nowRows({ projects: projectList, views: runningViews, runningIds: runningSessions, titles: liveTitles, search });
  const nowIds = new Set(now.map((row) => row.sessionId));
  const chats = projectList.filter((project) => project.chats === true).flatMap(sessionsOf).filter((session) => !nowIds.has(session.id));
  const [allChats, setAllChats] = React.useState(false);
  // A search shows every hit.
  const shownChats = allChats || search.trim().length > 0 ? chats : chats.slice(0, CHATS_SHOWN);
  const [projectRenamePath, setProjectRenamePath] = React.useState<string | null>(initialProjectRenamePath ?? null);
  const [projectRenameValue, setProjectRenameValue] = React.useState("");
  const totalSessions = projectList.reduce((count, project) => count + sessionsOf(project).length, 0);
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
    renameId,
    renameValue,
    onRenameValueChange,
    onRenameCommit,
    onRenameCancel,
    actionsBusy,
  };
  // One entry is the current one: a page, or the session.
  const isOpen = (id: string): boolean => page === null && id === selectedId;
  return (
    <aside className="sidebar" aria-label="Sessions">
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

      <div className="sb-menu">
        <button type="button" className="sb-item" aria-current={page === "home" ? "page" : undefined} onClick={onNewSession}>
          <IconPlus />
          <span className="sb-item__name">New session</span>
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
      </div>

      <nav className="sb-list" aria-label="Projects and sessions">
        {now.length > 0 ? (
          <section className="sb-now" aria-label="Now">
            <h2 className="sb-now__title">Now</h2>
            <ul className="sb-rows">
              {now.map((row) => (
                <li key={row.sessionId}>
                  <SessionRow {...rowProps} sessionId={row.sessionId} title={row.title} session={row.session} selected={isOpen(row.sessionId)} now={row} />
                </li>
              ))}
            </ul>
          </section>
        ) : null}
        {chats.length > 0 ? (
          <section className="sb-now" aria-label="Chats">
            <h2 className="sb-now__title">Chats</h2>
            <ul className="sb-rows">
              {shownChats.map((session) => (
                <li key={session.id}>
                  <SessionRow {...rowProps} sessionId={session.id} title={sessionTitle(session)} session={session} selected={isOpen(session.id)} />
                </li>
              ))}
            </ul>
            {search.trim().length === 0 && chats.length > CHATS_SHOWN ? (
              <button type="button" className="sb-more" aria-expanded={allChats} onClick={() => setAllChats(!allChats)}>
                {allChats ? "Show fewer" : "Show all"}
              </button>
            ) : null}
          </section>
        ) : null}
        {filtered.length === 0 && now.length + chats.length > 0 ? null : projectList.length === 0 && totalSessions === 0 && search.trim().length === 0 ? (
          <p className="sb-empty">No sessions yet</p>
        ) : filtered.length === 0 ? (
          <p className="sb-empty">No sessions match {search}</p>
        ) : (
          filtered.map((project, index) => {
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
                      <SessionRow {...rowProps} sessionId={session.id} title={sessionTitle(session)} session={session} selected={isOpen(session.id)} />
                    </li>
                  ))}
                </ul>
              )}
            </section>
            );
          })
        )}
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
