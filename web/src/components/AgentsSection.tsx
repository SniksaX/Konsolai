import * as React from "react";
import type { AgentLane, AgentRowView } from "../agents";
import { cx, formatTokens } from "../format";
import { formatElapsed } from "../turns";
import { IconEdit, IconStop } from "../icons";

export interface AgentRowsProps {
  readonly rows: readonly AgentRowView[];
  readonly onStop: (agentId: string) => void;
  /** v0.9.0: rename one agent of the running turn; no handler, no Rename. */
  readonly onRename?: (agentId: string, name: string) => void;
}

/**
 * AgentRows is the Details panel section of the read-only scouts (v0.8): one
 * row per scout with its status, time, tokens and steps, and Stop while it
 * runs. Stopping one scout leaves the main agent and the other scouts going.
 */
export function AgentRows({ rows, onStop, onRename }: AgentRowsProps): React.ReactElement | null {
  const [editing, setEditing] = React.useState<string | null>(null);
  const [draft, setDraft] = React.useState("");
  if (rows.length === 0) {
    return null;
  }
  return (
    <ul className="agent-list" aria-label="Scouts">
      {rows.map((row) => (
        <li
          key={row.id}
          className={cx(
            "agent-row",
            row.status === "running" && "agent-row--running",
            row.status === "failed" && "agent-row--failed",
            row.stopping && "agent-row--stopping",
          )}
          data-agent-id={row.id}
        >
          <span className="agent-row__body">
            <span className="agent-row__head">
              <span className="agent-row__id">{row.id}</span>
              {editing === row.id && onRename !== undefined ? (
                <input
                  className="agent-row__name-input"
                  aria-label={`New name for scout ${row.id}`}
                  value={draft}
                  maxLength={32}
                  autoFocus
                  onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                    setDraft(event.target.value);
                  }}
                  onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
                    if (event.key === "Enter") {
                      event.preventDefault();
                      if (draft.trim().length > 0) {
                        onRename(row.id, draft.trim());
                      }
                      setEditing(null);
                    } else if (event.key === "Escape") {
                      setEditing(null);
                    }
                  }}
                  onBlur={() => {
                    setEditing(null);
                  }}
                />
              ) : row.name.length > 0 ? (
                <span className="agent-row__name">{row.name}</span>
              ) : null}
              <span className="agent-row__task">{row.title}</span>
            </span>
            <span className="agent-row__meta">
              <span className="tag agent-row__status">{row.statusLabel}</span>
              {row.elapsedMs !== null ? <span>{formatElapsed(row.elapsedMs)}</span> : null}
              {row.tokens > 0 ? <span>{`${formatTokens(row.tokens)} tokens`}</span> : null}
              <span>{row.steps === 1 ? "1 step" : `${row.steps} steps`}</span>
            </span>
          </span>
          {row.canRename && onRename !== undefined && editing !== row.id ? (
            <button
              type="button"
              className="icon-button agent-row__rename"
              onClick={() => {
                setDraft(row.name);
                setEditing(row.id);
              }}
              aria-label={`Rename scout ${row.id}`}
              title="Rename this scout"
            >
              <IconEdit />
            </button>
          ) : null}
          {row.canStop || row.stopping ? (
            <button
              type="button"
              className="icon-button agent-row__stop"
              onClick={() => {
                onStop(row.id);
              }}
              disabled={!row.canStop}
              aria-label={`Stop scout ${row.id}`}
              title="Stop this scout"
            >
              <IconStop />
            </button>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

export interface AgentLanesProps {
  readonly lanes: readonly AgentLane[];
}

/** AgentLanes is the Trajectory lane of each scout: its steps in order. */
export function AgentLanes({ lanes }: AgentLanesProps): React.ReactElement | null {
  if (lanes.length === 0) {
    return null;
  }
  return (
    <section className="agent-lanes" aria-label="Scout lanes">
      <h3 className="agent-lanes__title">Scouts</h3>
      {lanes.map((lane) => (
        <div key={lane.id} className="agent-lane" data-agent-id={lane.id}>
          <div className="agent-lane__head">
            <span className="agent-lane__label">{lane.label}</span>
            <span className="tag agent-row__status">{lane.status}</span>
          </div>
          {lane.steps.length === 0 ? (
            <p className="muted agent-lane__empty">No tool steps.</p>
          ) : (
            <ol className="agent-lane__steps">
              {lane.steps.map((step, index) => (
                <li
                  key={`${step.id}-${index}`}
                  className={cx(
                    "agent-step",
                    step.status === "running" && "agent-step--running",
                    step.status === "error" && "agent-step--error",
                    step.status === "rejected" && "agent-step--rejected",
                  )}
                >
                  <span className="agent-step__tool">{step.tool}</span>
                  <span className="agent-step__target">{step.target}</span>
                  {step.result.length > 0 && step.status !== "ok" ? <span className="agent-step__result">{step.result}</span> : null}
                </li>
              ))}
            </ol>
          )}
          {lane.summary.length > 0 ? <p className="agent-lane__summary">{lane.summary}</p> : null}
        </div>
      ))}
    </section>
  );
}
