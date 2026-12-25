import * as React from "react";
import type { Bootstrap, ModelInfo, ProjectGroup, SessionSummary } from "../types";
import type { RunningTurnView } from "../turns";
import { cx, formatAge, modelDisplayName, modelStatusLabel, statusLabel } from "../format";
import { nowRows, projectName, sessionMark, sessionsOf, sessionTitle } from "../sessionRows";
import type { NowRow } from "../sessionRows";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import "../styles/sidebar.css";
import { BrandMark } from "../brand";
import {
  IconCheck,
  IconClose,
  IconEdit,
  IconFolder,
  IconFolderOpen,
  IconFolderPlus,
  IconPlus,
  IconSearch,
  IconSidebar,
  IconStop,
  IconTrash,
} from "../icons";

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
  /** The search field opens from the Search row (or Ctrl+K). */
  readonly searchOpen?: boolean;
  readonly onSearchOpenChange?: (open: boolean) => void;
  /** The configured models with their state; the first one is the main model. */
  readonly models?: readonly ModelInfo[];
  /** The badge text when commands run without the sandbox, else "". */
  readonly sandboxText?: string;
  /** The server says that the sandbox works. */
  readonly sandboxOn?: boolean;
  /** Session id to the end of its turn ("Kept, 3 files"), for turns that ended in this page. */
  readonly keptSessions?: Readonly<Record<string, string>>;
  /** The first message of a running session that is not stored, by session id. */
  readonly liveTitles?: Readonly<Record<string, string>>;
}

const NO_KEPT: Readonly<Record<string, string>> = {};
const NO_RUNNING: ReadonlySet<string> = new Set<string>();

/** Both keys work everywhere; the row names the one of this system. */
function shortcut(key: string): string {
  const mac = typeof navigator !== "undefined" && /mac|iphone|ipad/i.test(navigator.platform ?? "");
  return mac ? `\u2318${key}` : `Ctrl ${key}`;
}

const NOW_STATUS = { waiting: "waiting for you", running: "running", kept: "finished" } as const;

const MODEL_DOT: Readonly<Record<string, string>> = {
  up: "sb-foot__dot--online",
  online: "sb-foot__dot--online",
  checking: "sb-foot__dot--checking",
  degraded: "sb-foot__dot--degraded",
  offline: "sb-foot__dot--offline",
};

function IconSliders(): React.ReactElement {
  return (
    <svg width={17} height={17} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" aria-hidden="true" focusable="false">
      <path d="M2 5h6M12 5h2M2 11h2M8 11h6" />
      <circle cx="10" cy="5" r="1.8" />
      <circle cx="6" cy="11" r="1.8" />
    </svg>
  );
}

interface SandboxState {
  readonly mark: GlyphName;
  readonly title: string;
  readonly text: string;
}

/** Without a word from the server nothing is promised, and a warning wins over "on". */
function sandboxState(label: string, on: boolean): SandboxState {
  if (label === "container, no inner sandbox") {
    return { mark: "warn", title: "Container, no inner sandbox", text: "The container is the only wall" };
  }
  if (label.length > 0) {
    return { mark: "warn", title: label[0]!.toUpperCase() + label.slice(1), text: "Commands run on your machine" };
  }
  return on
    ? { mark: "sealed", title: "Sandbox on", text: "Commands run in a sealed copy" }
    : { mark: "dot", title: "Checking the sandbox", text: "" };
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
  const age = formatAge(session?.age_ms);
  const status = now !== undefined ? NOW_STATUS[now.kind] : statusLabel(session?.status ?? "finished");
  const hint =
    now !== undefined
      ? [now.text, now.folder, failReason.length > 0 ? `failed · ${failReason}` : "", session !== null ? age : ""].filter((part) => part.length > 0).join(" · ")
      : failReason.length > 0
        ? `failed · ${failReason}`
        : `${status} · ${age}`;
  const turnId = now?.turnId ?? null;
  const canStop = turnId !== null && onStopTurn !== undefined;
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
        <Glyph
          name={now?.mark ?? sessionMark(status)}
          size={12}
          className={cx("sb-row__mark", now === undefined && status === "active" && "sb-row__mark--active")}
        />
        <span className="sb-row__body">
          <span className="sb-row__title">{title}</span>
          <span className="sr-only">{status}</span>
          {now !== undefined ? (
            <span className="sb-row__line">
              <span className={cx("sb-row__text", now.kind === "waiting" && "sb-row__text--waiting", now.kind === "kept" && now.mark === "ok" && "sb-row__text--kept")}>
                {now.text}
              </span>
              {now.folder.length > 0 ? <span className="sb-row__folder">{now.folder}</span> : null}
            </span>
          ) : null}
        </span>
        {now === undefined ? <span className="session-item__age">{age.replace(/ ago$/, "")}</span> : null}
      </button>
      {canStop || canRename || canDelete ? (
        <span className="sb-row__actions">
          {canStop ? (
            <button
              type="button"
              className="icon-button sb-action sb-action--danger session-row__stop"
              aria-label={`Stop the turn in ${title}`}
              title="Stop this session's turn"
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
 * Sidebar: New session, Search and Open folder, then "Now" (sessions that wait,
 * run, or ended a turn in this page), then each project with its other
 * sessions, and at the bottom the sandbox, the main model and Settings.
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
  runningSessions = NO_RUNNING,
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
  models,
  sandboxText = "",
  sandboxOn = false,
  keptSessions = NO_KEPT,
  liveTitles = NO_KEPT,
}: SidebarProps): React.ReactElement {
  const projectList = Array.isArray(projects) ? projects.filter((project) => project !== null && typeof project === "object") : [];
  const filtered = projectList.filter((project) => sessionsOf(project).length > 0 || search.length === 0);
  const now = nowRows({ projects: projectList, views: runningViews, runningIds: runningSessions, kept: keptSessions, titles: liveTitles, search });
  const nowIds = new Set(now.map((row) => row.sessionId));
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
  const sandbox = sandboxState(sandboxText.trim(), sandboxOn);
  // The composer starts with the first model too.
  const mainModel = (Array.isArray(models) ? models : []).find((model) => model !== null && typeof model === "object");
  return (
    <aside className="sidebar" aria-label="Sessions">
      <div className="sb-brand">
        <span
          className={cx("brand-mark", attentionTone !== "idle" && `brand-mark--${attentionTone}`)}
          data-attention={attentionTone}
          title={attentionTone === "idle" ? "Konsolai" : attentionTone === "question" ? "waiting for your answer" : attentionTone === "error" ? "attention needed" : "working"}
          aria-hidden="true"
        >
          <BrandMark size={26} />
        </span>
        <span className="sb-brand__name">Konsolai</span>
        <button type="button" className="icon-button sb-brand__close" onClick={onClose} aria-label="Close sessions" title="Hide the sidebar">
          <IconSidebar size={17} />
        </button>
      </div>

      <div className="sb-menu">
        <button type="button" className="sb-item" onClick={onNewSession}>
          <IconPlus />
          <span className="sb-item__name">New session</span>
          <kbd className="sb-item__key">{shortcut("N")}</kbd>
        </button>
        <button
          type="button"
          className={cx("sb-item", searching && "sb-item--on")}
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
        {onOpenFolder !== undefined ? (
          <button type="button" className="sb-item" aria-label="Open folder" title="Open another folder" onClick={onOpenFolder}>
            <IconFolderPlus size={16} />
            <span className="sb-item__name">Open folder</span>
          </button>
        ) : null}
      </div>

      <nav className="sb-list" aria-label="Projects and sessions">
        {now.length > 0 || runningViews.length > 0 ? (
          <section className="sb-now" aria-label="Now">
            <div className="sb-now__head">
              <h2 className="sb-now__title">Now</h2>
              {runningViews.length > 0 ? (
                <button
                  type="button"
                  className="sb-now__details"
                  aria-expanded={runningPanelOpen}
                  aria-controls="details-panel"
                  title="Show the running turns in the Details panel"
                  onClick={onToggleRunningPanel ?? (() => undefined)}
                >
                  <span className="sb-now__count">Running {runningViews.length}</span> Details
                </button>
              ) : null}
            </div>
            {now.length > 0 ? (
              <ul className="sb-rows">
                {now.map((row) => (
                  <li key={row.sessionId}>
                    <SessionRow {...rowProps} sessionId={row.sessionId} title={row.title} session={row.session} selected={row.sessionId === selectedId} now={row} />
                  </li>
                ))}
              </ul>
            ) : null}
          </section>
        ) : null}
        {filtered.length === 0 && now.length > 0 ? null : projectList.length === 0 && totalSessions === 0 && search.trim().length === 0 ? (
          <p className="sb-empty">No sessions yet</p>
        ) : filtered.length === 0 ? (
          <p className="sb-empty">No sessions match {search}</p>
        ) : (
          filtered.map((project) => {
            const projectPath = project.workspace ?? project.id;
            const projectDisplay = projectName(project);
            const all = sessionsOf(project);
            const rest = all.filter((session) => !nowIds.has(session.id));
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
                  all.some((session) => session.id === selectedId) ? (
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
                <p className="sb-note" id={`project-sessions-${projectPath}`}>
                  {all.length === 0 && !runningViews.some((view) => view.workspace === projectPath) ? "No sessions in this project yet." : all.length <= 1 ? "Its session is under Now." : "Its sessions are under Now."}
                </p>
              ) : (
                <ul className="sb-rows" id={`project-sessions-${projectPath}`}>
                  {rest.map((session) => (
                    <li key={session.id}>
                      <SessionRow {...rowProps} sessionId={session.id} title={sessionTitle(session)} session={session} selected={session.id === selectedId} />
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
        {onClearHistory !== undefined ? (
          <button type="button" className="sb-foot__clear" onClick={onClearHistory}>
            <IconTrash size={14} /> Clear history…
          </button>
        ) : null}
        <div className="sb-foot__line">
          <Glyph name={sandbox.mark} size={12} />
          <span className="sb-foot__body">
            <span className="sb-foot__name">{sandbox.title}</span>
            {sandbox.text.length > 0 ? <span className="sb-foot__text">{sandbox.text}</span> : null}
          </span>
        </div>
        {mainModel !== undefined || models !== undefined || onOpenSettings !== undefined ? (
          <div className="sb-foot__line">
            {mainModel !== undefined ? (
              <>
                <span className={cx("sb-foot__dot", MODEL_DOT[mainModel.status])} aria-hidden="true" />
                <span className="sb-foot__body" title={`Main model: ${modelDisplayName(mainModel)}`}>
                  <span className="sb-foot__name sb-foot__name--model">{modelDisplayName(mainModel)}</span>
                  <span className="sb-foot__text sb-foot__text--mono">
                    {`${mainModel.remote === true ? "remote" : "local"}, ${modelStatusLabel(mainModel.status)}`}
                  </span>
                </span>
              </>
            ) : (
              <span className="sb-foot__body sb-foot__text">{models !== undefined ? "No model configured" : ""}</span>
            )}
            {onOpenSettings !== undefined ? (
              <button type="button" className="icon-button sidebar__settings" aria-label="Settings" title="Settings" onClick={onOpenSettings}>
                <IconSliders />
              </button>
            ) : null}
          </div>
        ) : null}
      </footer>
    </aside>
  );
}
