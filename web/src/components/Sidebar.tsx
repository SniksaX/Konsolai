import * as React from "react";
import type { Bootstrap, ProjectGroup, SessionSummary } from "../types";
import type { RunningTurnView } from "../turns";
import { cx, formatAge, statusLabel } from "../format";
import "../styles/sidebar.css";
import { BrandMark } from "../brand";
import {
  IconCheck,
  IconClose,
  IconEdit,
  IconFolder,
  IconFolderOpen,
  IconFolderPlus,
  IconGear,
  IconPlus,
  IconSearch,
  IconSidebar,
  IconStop,
  IconTrash,
} from "../icons";

function sessionsOf(project: ProjectGroup): readonly SessionSummary[] {
  return Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : [];
}

export interface SidebarProps {
  readonly bootstrap: Bootstrap;
  readonly projects: readonly ProjectGroup[];
  readonly selectedId: string | null;
  readonly search: string;
  readonly onSearch: (value: string) => void;
  readonly onSelect: (id: string) => void;
  readonly onNewSession: () => void;
  readonly onClose: () => void;
  /** History management (WEB-18). */
  readonly onRenameSession?: (session: SessionSummary) => void;
  readonly onDeleteSession?: (session: SessionSummary) => void;
  readonly onClearHistory?: () => void;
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
  /** R5/R9 entry points (shown only when wired). */
  readonly onOpenFolder?: () => void;
  readonly onOpenSettings?: () => void;
  /** WEB-24 F1: the sidebar Running action toggles the same right Details panel. */
  readonly runningPanelOpen?: boolean;
  readonly onToggleRunningPanel?: () => void;
  /** WEB-24 F11: the logo reflects the page attention state. */
  readonly attentionTone?: "question" | "error" | "working" | "idle";
  /** WEB-24 F4: project display preferences (display-only label/order/nest). */
  readonly onRenameProject?: (path: string, label: string) => void;
  readonly onMoveProject?: (fromPath: string, toPath: string, nest: boolean) => void;
  /** SSR/test seam: open the inline project rename form for this path. */
  readonly initialProjectRenamePath?: string;
  /** WEB-27 P6: collapsed project set (page-local; default expanded). */
  readonly collapsedProjects?: ReadonlySet<string>;
  readonly onToggleProject?: (path: string) => void;
  /** The search field opens from the Workspaces header (or Ctrl+K). */
  readonly searchOpen?: boolean;
  readonly onSearchOpenChange?: (open: boolean) => void;
}

function sessionTitle(session: SessionSummary): string {
  return typeof session.title === "string" && session.title.trim().length > 0 ? session.title.trim() : "Untitled session";
}

/** shortAge is the compact age at the end of a session row ("5m", "2h", "3d"). */
function shortAge(ageMs: number | null | undefined): string {
  return formatAge(ageMs).replace(/ ago$/, "");
}

/** A status dot shows only when a row needs attention; a finished row stays plain. */
function showsDot(status: string, running: boolean): boolean {
  return running || status === "failed" || status === "aborted" || status === "active";
}

/**
 * Sidebar: New session, the app entries, then the Workspaces list (each
 * project a folder row, its sessions under it with their age). R8 keeps the
 * per-session running marker with its own Stop.
 */
export function Sidebar({
  projects,
  selectedId,
  search,
  onSearch,
  onSelect,
  onNewSession,
  onClose,
  onRenameSession,
  onDeleteSession,
  onClearHistory,
  renameId = null,
  renameValue = "",
  onRenameValueChange,
  onRenameCommit,
  onRenameCancel,
  actionsBusy = false,
  runningSessions = new Set<string>(),
  runningViews = [],
  onStopTurn,
  onOpenFolder,
  onOpenSettings,
  runningPanelOpen = false,
  onToggleRunningPanel,
  attentionTone = "idle",
  onRenameProject,
  onMoveProject,
  initialProjectRenamePath,
  collapsedProjects = new Set<string>(),
  onToggleProject,
  searchOpen,
  onSearchOpenChange,
}: SidebarProps): React.ReactElement {
  const projectList = Array.isArray(projects) ? projects.filter((project) => project !== null && typeof project === "object") : [];
  const filtered = projectList.filter((project) => sessionsOf(project).length > 0 || search.length === 0);
  const runningBySession = new Map(runningViews.map((view) => [view.sessionId, view]));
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
  return (
    <aside className="sidebar" aria-label="Sessions">
      <div className="sidebar__brand">
        <span
          className={cx("brand-mark", attentionTone !== "idle" && `brand-mark--${attentionTone}`)}
          data-attention={attentionTone}
          title={attentionTone === "idle" ? "Konsolai" : attentionTone === "question" ? "waiting for your answer" : attentionTone === "error" ? "attention needed" : "working"}
          aria-hidden="true"
        >
          <BrandMark size={22} />
        </span>
        <span className="brand-text">
          <strong>Konsolai</strong>
        </span>
        <button type="button" className="icon-button sidebar__close" onClick={onClose} aria-label="Close sessions" title="Hide the sidebar">
          <IconSidebar size={17} />
        </button>
      </div>

      <button type="button" className="button sidebar__new" onClick={onNewSession}>
        <IconPlus />
        <span>New session</span>
        <kbd className="kbd">⌘N</kbd>
      </button>

      {onOpenSettings !== undefined || runningViews.length > 0 ? (
        <div className="sidebar__nav">
          {runningViews.length > 0 ? (
            <section className="sidebar__running" aria-label="Running turns">
              <button
                type="button"
                className="sidebar__nav-item sidebar__running-title"
                aria-expanded={runningPanelOpen}
                aria-controls="details-panel"
                title="Show the running turns in the Details panel"
                onClick={onToggleRunningPanel ?? (() => undefined)}
              >
                <span className="pulse-dot" aria-hidden="true" />
                Running <span className="badge badge--active">{runningViews.length}</span>
                <span className="muted sidebar__running-hint">Details</span>
              </button>
            </section>
          ) : null}
          {onOpenSettings !== undefined ? (
            <button type="button" className="sidebar__nav-item sidebar__settings" onClick={onOpenSettings}>
              <IconGear size={16} /> Settings
            </button>
          ) : null}
        </div>
      ) : null}

      <div className="sidebar__section-head">
        <span className="sidebar__section-title">Workspaces</span>
        <span className="sidebar__section-actions">
          <button
            type="button"
            className={cx("icon-button sidebar__section-action", searching && "sidebar__section-action--on")}
            aria-label="Search sessions"
            aria-expanded={searching}
            title="Search sessions (⌘K)"
            onClick={() => {
              if (searching) {
                onSearch("");
              }
              setSearching(!searching);
            }}
          >
            <IconSearch size={16} />
          </button>
          {onOpenFolder !== undefined ? (
            <button type="button" className="icon-button sidebar__section-action" aria-label="Open folder" title="Open another folder" onClick={onOpenFolder}>
              <IconFolderPlus size={16} />
            </button>
          ) : null}
        </span>
      </div>

      {searching ? (
        <div className="search-field">
          <IconSearch className="search-field__icon" />
          <input
            id="session-search"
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
        </div>
      ) : null}

      <nav className="sidebar__sessions" aria-label="Projects and sessions">
        {projectList.length === 0 && totalSessions === 0 && search.trim().length === 0 ? (
          <p className="sidebar__empty">No sessions yet</p>
        ) : filtered.length === 0 ? (
          <p className="sidebar__empty">No sessions match {search}</p>
        ) : (
          filtered.map((project) => {
            const projectPath = project.workspace ?? project.id;
            const projectDisplay = project.label !== undefined && project.label.trim().length > 0 ? project.label : project.name;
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
                  <button type="submit" className="icon-button" aria-label="Save project name">
                    <IconCheck />
                  </button>
                  <button type="button" className="icon-button" aria-label="Cancel project rename" onClick={() => setProjectRenamePath(null)}>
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
                    {collapsedProjects.has(projectPath) ? (
                      <IconFolder size={16} className="project__icon" />
                    ) : (
                      <IconFolderOpen size={16} className="project__icon project__icon--open" />
                    )}
                    <span className="project__name">{projectDisplay}</span>
                  </button>
                  {collapsedProjects.has(projectPath) &&
                  sessionsOf(project).some((session) => session.id === selectedId) ? (
                    <span
                      className="project__selected-marker"
                      title="Contains the selected session"
                      aria-label="Contains the selected session"
                    >
                      ●
                    </span>
                  ) : null}
                  {onRenameProject !== undefined ? (
                    <button
                      type="button"
                      className="icon-button project__action project__rename-button"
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
              {collapsedProjects.has(projectPath) ? null : sessionsOf(project).length === 0 ? (
                <p className="project__empty">No sessions in this project yet.</p>
              ) : (
                <ul className="session-list" id={`project-sessions-${projectPath}`}>
                  {sessionsOf(project).map((session) => {
                    const title = sessionTitle(session);
                    const runningView = runningBySession.get(session.id);
                    const isRunning = runningView !== undefined || runningSessions.has(session.id);
                    if (renameId === session.id) {
                      return (
                        <li key={session.id}>
                          <form
                            className="session-rename"
                            onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
                              event.preventDefault();
                              onRenameCommit?.(session.id);
                            }}
                          >
                            <label className="sr-only" htmlFor={`session-rename-${session.id}`}>
                              Rename session
                            </label>
                            <input
                              id={`session-rename-${session.id}`}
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
                            <button type="submit" className="icon-button" aria-label="Save session name" disabled={actionsBusy}>
                              <IconCheck />
                            </button>
                            <button type="button" className="icon-button" aria-label="Cancel rename" onClick={() => onRenameCancel?.()}>
                              <IconClose />
                            </button>
                          </form>
                        </li>
                      );
                    }
                    const failReason = session.status === "failed" && typeof session.last_reason === "string" ? session.last_reason.trim() : "";
                    const status = isRunning ? "running" : statusLabel(session.status);
                    return (
                      <li key={session.id}>
                        <div className={cx("session-row", isRunning && "session-row--running")}>
                          <button
                            type="button"
                            className={cx("session-item", session.id === selectedId && "session-item--active")}
                            onClick={() => {
                              onSelect(session.id);
                            }}
                            aria-current={session.id === selectedId ? "page" : undefined}
                            title={failReason.length > 0 ? `failed · ${failReason}` : `${status} · ${formatAge(session.age_ms)}`}
                          >
                            {showsDot(session.status, isRunning) ? (
                              <span
                                className={cx("status-dot", isRunning ? "status-dot--running" : `status-dot--${session.status}`)}
                                aria-hidden="true"
                              />
                            ) : null}
                            <span className="session-item__title">{title}</span>
                            <span className="sr-only">{status}</span>
                            <span className="session-item__age">{shortAge(session.age_ms)}</span>
                          </button>
                          <span className="session-row__actions">
                            {runningView !== undefined && onStopTurn !== undefined ? (
                              <button
                                type="button"
                                className="icon-button session-row__action session-row__action--danger session-row__stop"
                                aria-label={`Stop the turn in ${title}`}
                                title="Stop this session's turn"
                                onClick={() => {
                                  onStopTurn(runningView.turnId);
                                }}
                              >
                                <IconStop />
                              </button>
                            ) : null}
                            {(onRenameSession !== undefined || onDeleteSession !== undefined) ? (
                              <>
                                {onRenameSession !== undefined ? (
                                  <button
                                    type="button"
                                    className="icon-button session-row__action"
                                    aria-label={`Rename ${title}`}
                                    title="Rename session"
                                    onClick={() => {
                                      onRenameSession(session);
                                    }}
                                  >
                                    <IconEdit />
                                  </button>
                                ) : null}
                                {onDeleteSession !== undefined ? (
                                  <button
                                    type="button"
                                    className="icon-button session-row__action session-row__action--danger"
                                    aria-label={`Delete ${title}`}
                                    title="Delete session"
                                    onClick={() => {
                                      onDeleteSession(session);
                                    }}
                                  >
                                    <IconTrash />
                                  </button>
                                ) : null}
                              </>
                            ) : null}
                          </span>
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
            );
          })
        )}
      </nav>

      {onClearHistory !== undefined ? (
        <footer className="sidebar__footer sidebar__footer--clean">
          <button type="button" className="sidebar__nav-item sidebar__clear" onClick={onClearHistory}>
            <IconTrash size={16} /> Clear history…
          </button>
        </footer>
      ) : null}
    </aside>
  );
}
