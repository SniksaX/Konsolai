import * as React from "react";
import type { Bootstrap, ModelInfo, ProjectGroup } from "../types";
import { cx, formatAge, formatVersion, modelStatusLabel, statusLabel } from "../format";
import { IconClose, IconFile, IconFolder, IconLogo, IconPlus, IconSearch } from "../icons";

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
  const displayModels = models ?? bootstrap.models;
  const totalSessions = projects.reduce((count, project) => count + project.sessions.length, 0);
  const filtered = projects.filter((project) => project.sessions.length > 0 || search.length === 0);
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
                <span className="project__count">{project.sessions.length}</span>
              </h2>
              {project.sessions.length === 0 ? (
                <p className="project__empty">No sessions in this project yet.</p>
              ) : (
                <ul className="session-list">
                  {project.sessions.map((session) => (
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
            {formatVersion(bootstrap.app)} · {totalSessions} sessions
          </span>
        </div>
        <div className="model-list" aria-label="Models">
          {displayModels.map((model) => (
            <span key={model.name} className="model-pill" title={`${model.name}: ${model.model} · ${modelStatusLabel(model.status)}`}>
              <span className={cx("status-dot", `status-dot--${model.status}`)} aria-hidden="true" />
              <span>{model.model}</span>
              <span className="muted">{modelStatusLabel(model.status)}</span>
              {model.remote ? <span className="tag tag--remote">remote</span> : null}
            </span>
          ))}
        </div>
      </footer>
    </aside>
  );
}
