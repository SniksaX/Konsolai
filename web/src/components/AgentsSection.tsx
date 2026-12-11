import * as React from "react";
import type { AgentChatRow, AgentLane, AgentRowView } from "../agents";
import { filterAgentTaskRows, TASK_FILTERS } from "../tasks";
import type { AgentTaskRow, TaskFilter } from "../tasks";
import { cx, formatTokens } from "../format";
import { previewText } from "../markdown";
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
          <span className="agent-row__task">{previewText(row.title, 120)}</span>
        </span>
        {row.step.length > 0 ? <span className="agent-row__step">{previewText(row.step, 120)}</span> : null}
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


// ---------------------------------------------------------------------------
// v0.9.0 3b part A: the top-bar agents popover rows (also the compact mirror).
// ---------------------------------------------------------------------------

export interface AgentPopoverGroup {
  readonly key: string;
  readonly label: string;
  /** Newest first, as the lead computes them. */
  readonly rows: readonly AgentRowView[];
}

export type AgentPopoverKeyAction = "previous" | "next" | "open" | "none";

/** agentPopoverKeyAction maps one key to the popover list movement. */
export function agentPopoverKeyAction(key: string): AgentPopoverKeyAction {
  if (key === "ArrowUp") {
    return "previous";
  }
  if (key === "ArrowDown") {
    return "next";
  }
  if (key === "Enter" || key === " ") {
    return "open";
  }
  return "none";
}

/** nextAgentPopoverIndex wraps the active row for ArrowUp/ArrowDown (no wrap is
 * allowed to leave the list; -1 means "no active row yet"). */
export function nextAgentPopoverIndex(current: number, count: number, action: AgentPopoverKeyAction): number {
  if (count <= 0) {
    return -1;
  }
  if (action === "next") {
    return current < 0 ? 0 : (current + 1) % count;
  }
  if (action === "previous") {
    return current < 0 ? count - 1 : (current - 1 + count) % count;
  }
  return current < 0 ? 0 : Math.min(count - 1, current);
}

function firstWords(text: string, words = 6): string {
  const parts = text.trim().split(/\s+/).filter((part) => part.length > 0);
  return parts.slice(0, words).join(" ");
}

export interface AgentPopoverRowProps {
  readonly row: AgentRowView;
  readonly older?: boolean;
  readonly active?: boolean;
  readonly onOpen: (agentId: string) => void;
  readonly onStop?: (agentId: string) => void;
  /** Same rename action/API as the Details row; disabled when not renameable. */
  readonly onRename?: (agentId: string, name: string) => void;
  /** Test seam: start with the inline name editor open. */
  readonly initialEditing?: boolean;
  readonly onEditingChange?: (editing: boolean) => void;
}

/**
 * AgentPopoverRow is ONE compact agent row: status dot, name (inline rename
 * when allowed), task, current step/summary line, tokens, elapsed, chevron and
 * a Stop while running. The popover and the RightPanel mirror share it.
 */
export function AgentPopoverRow({
  row,
  older = false,
  active = false,
  onOpen,
  onStop,
  onRename,
  initialEditing = false,
  onEditingChange,
}: AgentPopoverRowProps): React.ReactElement {
  const [editing, setEditing] = React.useState(initialEditing);
  const [draft, setDraft] = React.useState(row.name);
  const running = row.status === "running";
  const line = running && row.step.length > 0 ? previewText(row.step, 120) : previewText(firstWords(row.step.length > 0 ? row.step : row.title, 8), 120);
  const setEditingState = (next: boolean): void => {
    setEditing(next);
    if (next) {
      setDraft(row.name);
    }
    onEditingChange?.(next);
  };
  const commit = (): void => {
    const name = draft.trim();
    setEditingState(false);
    if (onRename !== undefined && name.length > 0 && name !== row.name) {
      onRename(row.id, name);
    }
  };
  return (
    <div
      role="option"
      aria-selected={active}
      tabIndex={-1}
      className={cx(
        "agent-popover-row",
        `agent-popover-row--${row.status}`,
        older && "agent-popover-row--older",
        active && "agent-popover-row--active",
      )}
      data-agent-id={row.id}
      data-agent-status={row.status}
      onClick={() => {
        onOpen(row.id);
      }}
    >
      <span
        className={cx("agent-dot", `agent-dot--${row.status}`, running && "agent-dot--spinning")}
        aria-label={row.statusLabel}
        title={row.statusLabel}
      />
      {editing ? (
        <form
          className="agent-popover-row__rename-form"
          onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
            event.preventDefault();
            commit();
          }}
          onClick={(event: React.MouseEvent<HTMLFormElement>) => {
            event.stopPropagation();
          }}
        >
          <input
            className="agent-popover-row__rename-input"
            value={draft}
            maxLength={48}
            aria-label={`Rename agent ${row.name.length > 0 ? row.name : row.id}`}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setDraft(event.target.value);
            }}
            onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
              if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                setEditingState(false);
              }
            }}
          />
          <button type="submit" className="button button--ghost button--small agent-popover-row__rename-save" aria-label="Save agent name">
            Save
          </button>
          <button
            type="button"
            className="button button--ghost button--small agent-popover-row__rename-cancel"
            aria-label="Cancel agent rename"
            onClick={(event: React.MouseEvent<HTMLButtonElement>) => {
              event.stopPropagation();
              setEditingState(false);
            }}
          >
            Cancel
          </button>
        </form>
      ) : (
        <span className="agent-popover-row__name">{row.name.length > 0 ? row.name : row.id}</span>
      )}
      {row.canRename && onRename !== undefined && !editing ? (
        <button
          type="button"
          className="icon-button agent-popover-row__rename"
          aria-label={`Rename agent ${row.name.length > 0 ? row.name : row.id}`}
          title="Rename this agent"
          onClick={(event: React.MouseEvent<HTMLButtonElement>) => {
            event.stopPropagation();
            setEditingState(true);
          }}
        >
          <IconEdit />
        </button>
      ) : null}
      <span className="agent-popover-row__task">{previewText(firstWords(row.title, 5), 80)}</span>
      <span className="agent-popover-row__line" title={line}>
        {line}
      </span>
      {row.tokens > 0 ? <span className="agent-popover-row__tokens">{formatTokens(row.tokens)}</span> : null}
      {row.elapsedMs !== null ? <span className="agent-popover-row__time">{formatElapsed(row.elapsedMs)}</span> : null}
      {running && onStop !== undefined ? (
        <button
          type="button"
          className="icon-button agent-popover-row__stop"
          disabled={row.stopping}
          aria-label={`Stop agent ${row.name.length > 0 ? row.name : row.id}`}
          title="Stop this agent"
          onClick={(event: React.MouseEvent<HTMLButtonElement>) => {
            event.stopPropagation();
            onStop(row.id);
          }}
        >
          <IconStop />
        </button>
      ) : null}
      <IconChevron className="chevron agent-popover-row__chevron" />
    </div>
  );
}

/** AgentTaskBoardRow is one task-board row: title, owner agent name, status,
 *  dependency ("after t1") and tokens. Clicking an owned task opens its agent
 *  scope through the existing popover open callback. */
export function AgentTaskBoardRow({
  row,
  onOpen,
}: {
  readonly row: AgentTaskRow;
  readonly onOpen?: (agentId: string) => void;
}): React.ReactElement {
  const canOpen = row.ownerAgentId.length > 0 && onOpen !== undefined;
  return (
    <div
      className="agent-task-row"
      data-task-id={row.key}
      data-task-status={row.status}
      role={canOpen ? "button" : "listitem"}
      tabIndex={canOpen ? 0 : -1}
      aria-label={`Task ${row.key}: ${row.title}, ${row.statusLabel}${row.ownerName.length > 0 ? `, ${row.ownerName}` : ""}`}
      onClick={() => {
        if (canOpen) {
          onOpen(row.ownerAgentId);
        }
      }}
      onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
        if (!canOpen) {
          return;
        }
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          onOpen(row.ownerAgentId);
        }
      }}
    >
      <span className={cx("agent-task-dot", `agent-task-dot--${row.status}`)} aria-label={row.statusLabel} title={row.statusLabel} />
      <span className="agent-task-row__body">
        <span className="agent-task-row__title">{row.title}</span>
        <span className="agent-task-row__meta">
          <span className="agent-task-row__owner">{row.ownerName.length > 0 ? row.ownerName : "unassigned"}</span>
          <span className="agent-task-row__status">{row.statusLabel}</span>
          {row.dependsLabel.length > 0 ? <span className="agent-task-row__dep">{row.dependsLabel}</span> : null}
          {row.tokens > 0 ? <span className="agent-task-row__tokens">{formatTokens(row.tokens)}</span> : null}
        </span>
      </span>
      {canOpen ? <IconChevron className="chevron agent-task-row__chevron" /> : null}
    </div>
  );
}

export interface AgentMirrorProps {
  readonly rows: readonly AgentRowView[];
  readonly onStop: (agentId: string) => void;
  readonly onRename?: (agentId: string, name: string) => void;
  readonly onOpen?: (agentId: string) => void;
}

/** AgentMirror is the RightPanel's compact mirror of the popover rows. */
export function AgentMirror({ rows, onStop, onRename, onOpen }: AgentMirrorProps): React.ReactElement | null {
  if (rows.length === 0) {
    return null;
  }
  return (
    <div className="agent-mirror">
      <div className="agent-mirror__list" role="list" aria-label="Agents">
        {[...rows].reverse().map((row) => (
          <AgentPopoverRow
            key={row.id}
            row={row}
            onOpen={onOpen ?? (() => undefined)}
            onStop={onStop}
            {...(onRename !== undefined ? { onRename } : {})}
          />
        ))}
      </div>
    </div>
  );
}

export interface AgentPopoverProps {
  readonly groups: readonly AgentPopoverGroup[];
  readonly onOpen: (agentId: string) => void;
  readonly onStop?: (agentId: string) => void;
  /** Close + return focus to the chip (TopBar owns the focus return). */
  readonly onClose: () => void;
  readonly labelledBy?: string;
  readonly id?: string;
  /** Test seam: open the inline rename editor on this row. */
  readonly initialRenameId?: string;
  /** v0.10.0 group 4: the session's task board rows. */
  readonly tasks?: readonly AgentTaskRow[];
  /** Test seam: the task board opens on this filter. */
  readonly initialTaskFilter?: TaskFilter;
  /** Same rename action/API as the Details row. */
  readonly onRename?: (agentId: string, name: string) => void;
}

/**
 * AgentPopover is the chip's listbox: newest-first rows for the latest turn
 * that had agents, older turns under a collapsed Earlier group. Arrow keys move
 * the active row, Enter opens it, Escape closes. Every row shows the status dot,
 * name/task, current step (or brief line), tokens, elapsed time, a Stop while
 * running and a chevron.
 */
export function AgentPopover({ groups, onOpen, onStop, onRename, onClose, labelledBy, id, initialRenameId, tasks = [], initialTaskFilter = "all" }: AgentPopoverProps): React.ReactElement {
  const [active, setActive] = React.useState(-1);
  const [earlierOpen, setEarlierOpen] = React.useState(false);
  const [taskFilter, setTaskFilter] = React.useState<TaskFilter>(initialTaskFilter);
  const list = React.useRef<HTMLDivElement | null>(null);
  React.useEffect(() => {
    list.current?.focus();
  }, []);
  const latest = groups[0];
  const earlier = groups.slice(1);
  const earlierRows = earlier.flatMap((group) => group.rows);
  const visible: readonly { readonly row: AgentRowView; readonly older: boolean }[] = [
    ...(latest?.rows ?? []).map((row) => ({ row, older: false })),
    ...(earlierOpen ? earlierRows : []).map((row) => ({ row, older: true })),
  ];
  const focusRow = (index: number): void => {
    setActive(Math.max(0, Math.min(visible.length - 1, index)));
  };
  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose();
      return;
    }
    const action = agentPopoverKeyAction(event.key);
    if (action === "none") {
      return;
    }
    event.preventDefault();
    if (action === "open") {
      const row = visible[nextAgentPopoverIndex(active, visible.length, action)]?.row;
      if (row !== undefined) {
        onOpen(row.id);
      }
      return;
    }
    if (visible.length === 0) {
      return;
    }
    focusRow(nextAgentPopoverIndex(active, visible.length, action));
  };
  const renderRow = (entry: { readonly row: AgentRowView; readonly older: boolean }, index: number): React.ReactElement => (
    <AgentPopoverRow
      key={entry.row.id}
      row={entry.row}
      older={entry.older}
      active={index === active}
      initialEditing={initialRenameId === entry.row.id}
      onOpen={onOpen}
      {...(onStop !== undefined ? { onStop } : {})}
      {...(onRename !== undefined ? { onRename } : {})}
    />
  );
  return (
    <div className="agents-popover" role="presentation" aria-labelledby={labelledBy} id={id}>
      <div className="agents-popover__list" role="listbox" aria-label="Agents" tabIndex={-1} ref={list} onKeyDown={onKeyDown}>
        {visible.map(renderRow)}
        {visible.length === 0 ? <p className="agents-popover__empty muted">No agents in this turn.</p> : null}
      </div>
      {tasks.length > 0 ? (
        <section className="agent-task-board" aria-label="Task board">
          <div className="tabs tabs--small" role="tablist" aria-label="Task filters">
            {TASK_FILTERS.map((filter) => (
              <button
                key={filter}
                type="button"
                className={cx("tab", taskFilter === filter && "tab--active")}
                role="tab"
                aria-selected={taskFilter === filter}
                onClick={() => {
                  setTaskFilter(filter);
                }}
              >
                {filter === "all" ? "All tasks" : filter === "done" ? "Done" : filter === "pending" ? "Pending" : "Running"}
              </button>
            ))}
          </div>
          <div className="agent-task-board__list" role="list" aria-label="Task board rows">
            {filterAgentTaskRows(tasks, taskFilter).map((row) => (
              <AgentTaskBoardRow key={row.key} row={row} onOpen={onOpen} />
            ))}
            {filterAgentTaskRows(tasks, taskFilter).length === 0 ? (
              <p className="agents-popover__empty muted">No tasks match this filter.</p>
            ) : null}
          </div>
        </section>
      ) : null}
      {earlierRows.length > 0 ? (
        <button
          type="button"
          className="agents-popover__earlier"
          aria-expanded={earlierOpen}
          onClick={() => {
            setEarlierOpen((value) => !value);
            setActive(-1);
          }}
        >
          <IconChevron className={cx("chevron", earlierOpen && "chevron--open")} />
          <span>{earlierOpen ? "Earlier" : `Earlier (${earlierRows.length})`}</span>
        </button>
      ) : null}
    </div>
  );
}
