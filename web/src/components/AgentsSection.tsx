import * as React from "react";
import type { AgentChatRow, AgentLane, AgentRowView } from "../agents";
import { cx, formatTokens } from "../format";
import { formatElapsed } from "../turns";
import { IconChevron, IconEdit, IconStop } from "../icons";

export interface AgentRowsProps {
  readonly rows: readonly AgentRowView[];
  readonly onStop: (agentId: string) => void;
  /** v0.9.0: rename one agent of the running turn; no handler, no Rename. */
  readonly onRename?: (agentId: string, name: string) => void;
  /** v0.9.0: open the agent's own view; no handler, the row is not clickable. */
  readonly onOpen?: (agentId: string) => void;
}

/**
 * AgentRows is the Details panel section of the read-only scouts (v0.8): one
 * row per scout with its status, time, tokens and steps, and Stop while it
 * runs. Stopping one scout leaves the main agent and the other scouts going.
 */
export function AgentRows({ rows, onStop, onRename, onOpen }: AgentRowsProps): React.ReactElement | null {
  const [editing, setEditing] = React.useState<string | null>(null);
  const [draft, setDraft] = React.useState("");
  if (rows.length === 0) {
    return null;
  }
  return (
    <ul className="agent-list" aria-label="Agents">
      {rows.map((row) => (
        <AgentRowItem
          key={row.id}
          row={row}
          editing={editing === row.id}
          draft={draft}
          onStop={onStop}
          {...(onRename !== undefined
            ? {
                onRename: (name: string) => {
                  onRename(row.id, name);
                },
              }
            : {})}
          {...(onOpen !== undefined ? { onOpen } : {})}
          onEdit={(next: boolean) => {
            if (next) {
              setDraft(row.name);
            }
            setEditing(next ? row.id : null);
          }}
          onDraft={setDraft}
        />
      ))}
    </ul>
  );
}

export interface AgentRowItemProps {
  readonly row: AgentRowView;
  /** The inline name editor is open on this row. */
  readonly editing: boolean;
  readonly draft: string;
  readonly onStop: (agentId: string) => void;
  /** Commit a new name; no handler, no Rename. */
  readonly onRename?: (name: string) => void;
  readonly onOpen?: (agentId: string) => void;
  /** Open (true) or close (false) the inline name editor. */
  readonly onEdit: (editing: boolean) => void;
  readonly onDraft: (draft: string) => void;
}

/**
 * AgentRowItem is one agent row (v0.9.0: name, effort, status, current step,
 * live tokens, elapsed time, Stop, inline rename and open). It holds no
 * state: AgentRows owns the editor, so the row's controls are plain props.
 */
export function AgentRowItem({ row, editing, draft, onStop, onRename, onOpen, onEdit, onDraft }: AgentRowItemProps): React.ReactElement {
  return (
    <li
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
          {editing && onRename !== undefined ? (
            <input
              className="agent-row__name-input"
              aria-label={`New name for scout ${row.id}`}
              value={draft}
              maxLength={32}
              autoFocus
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                onDraft(event.target.value);
              }}
              onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  if (draft.trim().length > 0) {
                    onRename(draft.trim());
                  }
                  onEdit(false);
                } else if (event.key === "Escape") {
                  onEdit(false);
                }
              }}
              onBlur={() => {
                onEdit(false);
              }}
            />
          ) : row.name.length > 0 ? (
            <span className="agent-row__name">{row.name}</span>
          ) : null}
          <span className="agent-row__task">{row.title}</span>
        </span>
        {row.step.length > 0 ? <span className="agent-row__step">{row.step}</span> : null}
        <span className="agent-row__meta">
          <span className="tag agent-row__status">{row.statusLabel}</span>
          {row.effort.length > 0 ? <span className="tag agent-row__effort">{row.effort}</span> : null}
          {row.elapsedMs !== null ? <span>{formatElapsed(row.elapsedMs)}</span> : null}
          {row.tokens > 0 ? <span>{`${formatTokens(row.tokens)} tokens`}</span> : null}
          <span>{row.steps === 1 ? "1 step" : `${row.steps} steps`}</span>
        </span>
      </span>
      {onOpen !== undefined ? (
        <button
          type="button"
          className="icon-button agent-row__open"
          onClick={() => {
            onOpen(row.id);
          }}
          aria-label={`Open agent ${row.name || row.id}`}
          title="Show this agent's activity"
        >
          <IconChevron />
        </button>
      ) : null}
      {row.canRename && onRename !== undefined && !editing ? (
        <button
          type="button"
          className="icon-button agent-row__rename"
          onClick={() => {
            onEdit(true);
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

export interface AgentChatLineProps {
  readonly row: AgentChatRow;
  /** Open one agent's own view; no handler, the names are plain text. */
  readonly onOpen?: (agentId: string) => void;
}

/**
 * AgentChatLine is the lead's compact chat row of the agents it spawned
 * (v0.9.0): "2 agents: repo-scan running, deps-check done", each clickable.
 */
export function AgentChatLine({ row, onOpen }: AgentChatLineProps): React.ReactElement {
  return (
    <p className="agent-chat-line" aria-label="Agents of this turn">
      <span className="agent-chat-line__title">{`${row.title}:`}</span>{" "}
      {row.items.map((item, index) => (
        <React.Fragment key={item.id}>
          {index > 0 ? ", " : null}
          {onOpen !== undefined ? (
            <button
              type="button"
              className={cx("agent-chat-line__item", "agent-chat-line__button", `agent-chat-line__item--${item.status}`)}
              data-agent-id={item.id}
              onClick={() => {
                onOpen(item.id);
              }}
            >
              {item.label}
            </button>
          ) : (
            <span className={cx("agent-chat-line__item", `agent-chat-line__item--${item.status}`)} data-agent-id={item.id}>
              {item.label}
            </span>
          )}
        </React.Fragment>
      ))}
    </p>
  );
}
