import * as React from "react";
import type { SessionDetail } from "../types";
import { changeSummary, mergeLiveFileChanges, readFileChanges } from "../diff";
import type { FileChangeView, LiveFileChangeInput } from "../diff";
import { cx } from "../format";
import { DiffBlock } from "./DiffBlock";
import { IconChat, IconChevron, IconDiff, IconFile, IconRefresh } from "../icons";

export interface ChangesViewProps {
  readonly session: SessionDetail | null;
  /** R6: the running turn's live file_changed rows (newest wins). */
  readonly liveChanges?: readonly LiveFileChangeInput[];
  readonly streaming?: boolean;
  readonly loading?: boolean;
  readonly error?: string | null;
  readonly onRefresh: () => void;
  readonly onBackToChat: () => void;
}

function fileKey(change: FileChangeView, index: number): string {
  return `${index}-${change.path}`;
}

/**
 * ChangesView is the per-session file-change inspector. Every file starts
 * collapsed; expanding shows the highlighted unified diff the server stored
 * (already redacted and possibly capped by the server).
 */
export function ChangesView({
  session,
  liveChanges = [],
  streaming = false,
  loading = false,
  error = null,
  onRefresh,
  onBackToChat,
}: ChangesViewProps): React.ReactElement {
  const [expanded, setExpanded] = React.useState<Record<string, boolean>>({});
  const storedChanges = session !== null ? readFileChanges(session.file_changes) : [];
  const changes = streaming && liveChanges.length > 0 ? mergeLiveFileChanges(storedChanges, liveChanges) : storedChanges;
  const livePaths = new Set(liveChanges.map((change) => change.path));
  const title =
    session !== null && typeof session.title === "string" && session.title.trim().length > 0 ? session.title.trim() : "No session";
  const added = changes.reduce((count, change) => count + change.parsed.added, 0);
  const removed = changes.reduce((count, change) => count + change.parsed.removed, 0);

  if (loading) {
    return (
      <div className="changes changes--loading" role="status" aria-label="Loading changes">
        <div className="skeleton skeleton--block" />
      </div>
    );
  }
  if (error !== null) {
    return (
      <div className="changes changes--error">
        <p className="error-line">{error}</p>
        <button type="button" className="button button--ghost" onClick={onRefresh}>
          <IconRefresh /> Retry
        </button>
      </div>
    );
  }
  return (
    <div className="changes">
      <header className="changes__header">
        <div>
          <h2>
            <IconDiff /> Changes {streaming ? <span className="tag tag--live">live</span> : null}
          </h2>
          <p className="muted">
            {title} · {session?.file_changes_more === true ? "the newest " : ""}
            {changes.length} changed file{changes.length === 1 ? "" : "s"}
            {changes.length > 0 ? ` · +${added} −${removed}` : ""}
          </p>
        </div>
        <div className="changes__actions">
          <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
            <IconRefresh /> Refresh
          </button>
          <button type="button" className="button button--ghost button--small" onClick={onBackToChat}>
            <IconChat /> Chat
          </button>
        </div>
      </header>
      {session === null ? (
        <div className="empty-state empty-state--inline">
          <h3>Pick a session</h3>
          <p className="muted">Select a session to see the files its turns changed.</p>
        </div>
      ) : changes.length === 0 ? (
        <div className="empty-state empty-state--inline">
          <h3>No file changes recorded for this session</h3>
          <p className="muted">Turns that write files record their diffs here.</p>
          <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
            <IconRefresh /> Refresh
          </button>
        </div>
      ) : (
        <ul className="change-list">
          {changes.map((change, index) => {
            const key = fileKey(change, index);
            const open = expanded[key] === true;
            return (
              <li key={key} className="change-file">
                <button
                  type="button"
                  className="change-file__header"
                  aria-expanded={open}
                  onClick={() => {
                    setExpanded((previous) => ({ ...previous, [key]: !open }));
                  }}
                >
                  <IconChevron className={cx("chevron", open && "chevron--open")} />
                  <IconFile />
                  <span className="change-file__path">{change.path}</span>
                  <span className="change-file__summary">{changeSummary(change)}</span>
                  {streaming && livePaths.has(change.path) ? <span className="tag tag--live">live</span> : null}
                  {!change.existed && change.fileCount === 0 ? <span className="tag tag--plan">new</span> : null}
                  {change.truncated ? <span className="badge badge--warn">truncated</span> : null}
                  {change.diff === null ? <span className="badge badge--muted">no diff</span> : null}
                </button>
                {open ? (
                  <div className="change-file__body">
                    {change.diff !== null ? (
                      <DiffBlock diff={change.diff} path={change.path} truncated={change.truncated} bytes={change.bytes} />
                    ) : (
                      <p className="muted">The diff was not recorded for this file.</p>
                    )}
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
