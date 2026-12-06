import * as React from "react";
import type { AgentLane, AgentRowView } from "../agents";
import { cx, formatTokens } from "../format";
import { formatElapsed } from "../turns";
import { IconStop } from "../icons";

export interface AgentRowsProps {
  readonly rows: readonly AgentRowView[];
  readonly onStop: (agentId: string) => void;
}

/**
 * AgentRows is the Details panel section of the read-only scouts (v0.8): one
 * row per scout with its status, time, tokens and steps, and Stop while it
 * runs. Stopping one scout leaves the main agent and the other scouts going.
 */
export function AgentRows({ rows, onStop }: AgentRowsProps): React.ReactElement | null {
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
              <span className="agent-row__task">{row.title}</span>
            </span>
            <span className="agent-row__meta">
              <span className="tag agent-row__status">{row.statusLabel}</span>
              {row.elapsedMs !== null ? <span>{formatElapsed(row.elapsedMs)}</span> : null}
              {row.tokens > 0 ? <span>{`${formatTokens(row.tokens)} tokens`}</span> : null}
              <span>{row.steps === 1 ? "1 step" : `${row.steps} steps`}</span>
            </span>
          </span>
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
