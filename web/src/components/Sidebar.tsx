import * as React from "react";
import type { Bootstrap, ModelInfo, ProjectGroup, SessionSummary } from "../types";
import { cx, formatAge, formatVersion, modelDisplayName, modelStatusLabel, sessionCountLabel, statusLabel } from "../format";
import { IconClose, IconFile, IconFolder, IconLogo, IconPlus, IconSearch } from "../icons";

function sessionsOf(project: ProjectGroup): readonly SessionSummary[] {
  return Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : [];
}

export interface SidebarProps {
  readonly bootstrap: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly projects: readonly ProjectGroup[];
  readonly selectedId: string | null;
  readonly search: string;
  readonly onSearch: (value: string) => void;
  readonly onSelect: (id: string) => void;
  readonly onNewSession: () => void;
  readonly onClose: () => void;
}

export function Sidebar({
  bootstrap,
  models,
  projects,
  selectedId,
  search,
  onSearch,
  onSelect,
  onNewSession,
  onClose,
}: SidebarProps): React.ReactElement {
  const projectList = Array.isArray(projects) ? projects.filter((project) => project !== null && typeof project === "object") : [];
  const displayModels = (Array.isArray(models) ? models : Array.isArray(bootstrap?.models) ? bootstrap.models : []).filter(
    (model): model is ModelInfo => model !== null && typeof model === "object",
  );
  const totalSessions = projectList.reduce((count, project) => count + sessionsOf(project).length, 0);
  const filtered = projectList.filter((project) => sessionsOf(project).length > 0 || search.length === 0);
  return (
    <aside className="sidebar" aria-label="Sessions">
      <div className="sidebar__brand">
        <span className="brand-mark" aria-hidden="true">
          <IconLogo size={22} />
        </span>
        <span className="brand-text">
          <strong>Konsolai</strong>
          <small>local coding agent</small>
        </span>
        <button type="button" className="icon-button sidebar__close" onClick={onClose} aria-label="Close sessions">
          <IconClose />
        </button>
      </div>

      <button type="button" className="button button--primary sidebar__new" onClick={onNewSession}>
        <IconPlus />
        <span>New session</span>
        <kbd className="kbd">⌘N</kbd>
      </button>

      <div className="search-field">
        <IconSearch className="search-field__icon" />
        <input
          id="session-search"
          type="search"
          value={search}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
            onSearch(event.target.value);
          }}
          placeholder="Search sessions"
          aria-label="Search sessions"
        />
        <kbd className="kbd">⌘K</kbd>
      </div>

      <nav className="sidebar__sessions" aria-label="Projects and sessions">
        {filtered.length === 0 ? (
          <p className="sidebar__empty">No sessions match “{search}”.</p>
        ) : (
          filtered.map((project) => (
            <section key={project.id} className="project">
              <h2 className="project__title">
                <IconFolder className="project__icon" />
                <span>{project.name}</span>
                <span className="project__count">{sessionsOf(project).length}</span>
              </h2>
              {sessionsOf(project).length === 0 ? (
                <p className="project__empty">No sessions in this project yet.</p>
              ) : (
                <ul className="session-list">
                  {sessionsOf(project).map((session) => (
                    <li key={session.id}>
                      <button
                        type="button"
                        className={cx("session-item", session.id === selectedId && "session-item--active")}
                        onClick={() => {
                          onSelect(session.id);
                          onClose();
                        }}
                        aria-current={session.id === selectedId ? "page" : undefined}
                      >
                        <span className={cx("status-dot", `status-dot--${session.status}`)} aria-hidden="true" />
                        <span className="session-item__body">
                          <span className="session-item__title">{session.title}</span>
                          <span className="session-item__meta">
                            {statusLabel(session.status)} · {formatAge(session.age_ms)}
                          </span>
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          ))
        )}
      </nav>

      <footer className="sidebar__footer">
        <div className="footer-line" title={bootstrap.cwd}>
          <IconFile />
          <code>{bootstrap.cwd}</code>
        </div>
        <div className="footer-line footer-line--split">
          <span className={cx("badge", bootstrap.history === "saved" ? "badge--ok" : "badge--warn")}>
            {bootstrap.history === "saved" ? "history saved" : "history not saved"}
          </span>
          <span className="muted">
            {formatVersion(bootstrap.app)} · {sessionCountLabel(totalSessions)}
          </span>
        </div>
        <div className="model-list" aria-label="Models">
          {displayModels.map((model, index) => {
            const label = modelDisplayName(model);
            const status = typeof model.status === "string" && model.status.length > 0 ? model.status : "unknown";
            return (
              <span
                key={`${label}-${index}`}
                className="model-pill"
                title={`${label}${typeof model.name === "string" && model.name.length > 0 ? ` (${model.name})` : ""} · ${modelStatusLabel(status)}`}
              >
                <span className={cx("status-dot", `status-dot--${status}`)} aria-hidden="true" />
                <span>{label}</span>
                <span className="muted">{modelStatusLabel(status)}</span>
                {model.remote === true ? <span className="tag tag--remote">remote</span> : null}
              </span>
            );
          })}
        </div>
      </footer>
    </aside>
  );
}
