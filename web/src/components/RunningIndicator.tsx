import * as React from "react";
import type { RunningTurnView } from "../turns";
import { formatElapsed } from "../turns";
import { cx } from "../format";
import { IconChevron, IconStop } from "../icons";

/** phaseHeadline is the one-line "what is it doing" label of a running turn. */
export function phaseHeadline(view: RunningTurnView): string {
  if (view.waitingForAnswer) {
    return "waiting for your answer";
  }
  const tool = view.tools.find((item) => item.output.length === 0 || item.truncated || item.summary.length > 0);
  if (view.phase === "waiting_first_token") {
    return tool !== undefined ? `${tool.summary || tool.tool} · waiting for the first token` : "waiting for the first token";
  }
  if (view.phase === "thinking") {
    return tool !== undefined ? `${tool.summary || tool.tool} · thinking` : "thinking";
  }
  if (tool !== undefined) {
    return `${tool.tool} · ${formatElapsed(tool.elapsedMs)}`;
  }
  const tokens = view.tokens === null || view.tokens <= 0 ? "" : ` · ${view.tokens} tokens`;
  return `streaming${tokens}`;
}

/** workspaceName is the short label of a running turn's workspace. */
export function workspaceName(view: RunningTurnView): string {
  const parts = view.workspace.split("/").filter((part) => part.length > 0);
  return parts.length > 0 ? (parts[parts.length - 1] as string) : view.sessionId.length > 0 ? view.sessionId : "session";
}

export interface RunningTurnRowProps {
  readonly view: RunningTurnView;
  readonly onFocus: (sessionId: string) => void;
  readonly onStop: (turnId: string) => void;
  /** Compact rows hide the live-output preview. */
  readonly compact?: boolean;
}

/** RunningTurnRow is one running turn: focus it, see the phase, stop it. */
export function RunningTurnRow({ view, onFocus, onStop, compact = false }: RunningTurnRowProps): React.ReactElement {
  const name = workspaceName(view);
  const tools = view.tools;
  return (
    <li className={cx("running-row", view.stopping && "running-row--stopping")} data-turn-id={view.turnId}>
      <button
        type="button"
        className="running-row__focus"
        onClick={() => {
          onFocus(view.sessionId);
        }}
        aria-label={`Show the running turn in ${name}`}
      >
        <span className="badge badge--active">
          <span className="pulse-dot" aria-hidden="true" /> {phaseHeadline(view)}
        </span>
        <span className="running-row__meta">
          <span className="running-row__workspace">{name}</span>
          <span className="running-row__model">{view.model.length > 0 ? view.model : "main"}</span>
          <span className="running-row__elapsed">{formatElapsed(view.elapsedMs)}</span>
        </span>
        {tools.length > 0 && !compact ? (
          <ul className="running-row__tools" aria-label="Running tools">
            {tools.map((tool) => (
              <li key={tool.id} className="running-tool">
                <span className="running-tool__name">{tool.tool}</span>
                <span className="running-tool__summary">{tool.summary}</span>
                <span className="muted">{formatElapsed(tool.elapsedMs)}</span>
                {tool.output.length > 0 ? (
                  <pre className="running-tool__output">{tool.output.slice(-2000)}</pre>
                ) : null}
                {tool.truncated ? <span className="badge badge--warn">output truncated</span> : null}
              </li>
            ))}
          </ul>
        ) : null}
      </button>
      <button
        type="button"
        className="icon-button running-row__stop"
        onClick={() => {
          onStop(view.turnId);
        }}
        disabled={view.stopping}
        aria-label={`Stop the turn in ${name}`}
        title="Stop this turn"
      >
        <IconStop />
      </button>
    </li>
  );
}

export interface RunningListProps {
  readonly views: readonly RunningTurnView[];
  readonly onFocus: (sessionId: string) => void;
  readonly onStop: (turnId: string) => void;
  readonly compact?: boolean;
}

/** RunningList is the full running list used by the side panel and sidebar. */
export function RunningList({ views, onFocus, onStop, compact = false }: RunningListProps): React.ReactElement | null {
  if (views.length === 0) {
    return null;
  }
  return (
    <ul className="running-list" aria-label="Running turns">
      {views.map((view) => (
        <RunningTurnRow key={view.turnId} view={view} onFocus={onFocus} onStop={onStop} compact={compact} />
      ))}
    </ul>
  );
}

export interface RunningIndicatorProps {
  readonly views: readonly RunningTurnView[];
  readonly onFocus: (sessionId: string) => void;
  readonly onStop: (turnId: string) => void;
}

/** RunningIndicator is the top-bar "N running" dropdown (R13). */
export function RunningIndicator({ views, onFocus, onStop }: RunningIndicatorProps): React.ReactElement | null {
  const [open, setOpen] = React.useState(false);
  if (views.length === 0) {
    return null;
  }
  return (
    <span className="running-indicator">
      <button
        type="button"
        className="button button--ghost button--small running-indicator__toggle"
        aria-expanded={open}
        aria-haspopup="true"
        onClick={() => {
          setOpen((value) => !value);
        }}
      >
        <span className="pulse-dot" aria-hidden="true" /> {views.length} running
        <IconChevron className={cx("chevron", open && "chevron--open")} />
      </button>
      {open ? (
        <div className="running-indicator__menu">
          <RunningList views={views} onFocus={onFocus} onStop={onStop} />
        </div>
      ) : null}
    </span>
  );
}
