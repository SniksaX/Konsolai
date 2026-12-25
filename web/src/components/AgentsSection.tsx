import * as React from "react";
import { agentCallView, agentRowView } from "../agents";
import type { LiveAgent } from "../agents";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import { IconEdit, IconStop } from "../icons";

export interface AgentStepProps {
  readonly agent: LiveAgent;
  /** The turn that started it still runs, so it can be stopped and renamed. */
  readonly turnRunning: boolean;
  readonly onOpen?: ((agentId: string) => void) | undefined;
  readonly onStop?: ((agentId: string) => void) | undefined;
  readonly onRename?: ((agentId: string, name: string) => void) | undefined;
  /** Test seam: start with the name open for a change. */
  readonly initialEditing?: boolean;
}

const MARKS: Readonly<Record<LiveAgent["status"], GlyphName>> = {
  running: "run",
  done: "ok",
  partial: "warn",
  failed: "bad",
  stopped: "bad",
};

/** AgentCallStep is the agents of one call as one step. A click opens their own view. */
export function AgentCallStep({ agents, onOpen }: { readonly agents: readonly LiveAgent[]; readonly onOpen?: (() => void) | undefined }): React.ReactElement {
  const call = agentCallView(agents);
  const words = (
    <>
      <span className="work-row__toggle work-row__toggle--empty">
        <Glyph name={MARKS[call.status]} label={call.status} />
      </span>
      <span className="work-row__verb">{call.label}</span>
      <span className="work-row__does" title={call.names}>
        {call.names}
      </span>
      <span className="work-row__space" />
      {call.side.length > 0 ? <span className={`work-row__side work-row__side--${call.status}`}>{call.side}</span> : null}
    </>
  );
  return (
    <li>
      {onOpen === undefined ? (
        <div className="work-row">{words}</div>
      ) : (
        <button type="button" className="work-row work-row--button work-row--opens" onClick={onOpen}>
          {words}
        </button>
      )}
    </li>
  );
}

/** AgentStep is one agent in its own view: its name, what it does and its state. */
export function AgentStep({ agent, turnRunning, onOpen, onStop, onRename, initialEditing = false }: AgentStepProps): React.ReactElement {
  const row = agentRowView(agent, turnRunning);
  const name = row.name.length > 0 ? row.name : row.id;
  const [draft, setDraft] = React.useState<string | null>(initialEditing ? name : null);
  const save = (): void => {
    const next = (draft ?? "").trim();
    setDraft(null);
    if (next.length > 0 && next !== row.name) {
      onRename?.(row.id, next);
    }
  };
  return (
    <li>
      <div className="work-row" data-agent-id={row.id}>
        <span className="work-row__toggle work-row__toggle--empty">
          <Glyph name={MARKS[row.status]} label={row.statusLabel} />
        </span>
        {draft !== null && onRename !== undefined ? (
          <input
            className="work-row__rename"
            aria-label={`New name for ${name}`}
            value={draft}
            maxLength={32}
            autoFocus
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setDraft(event.target.value);
            }}
            onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
              if (event.key === "Enter") {
                event.preventDefault();
                save();
              } else if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                setDraft(null);
              }
            }}
            onBlur={() => {
              setDraft(null);
            }}
          />
        ) : onOpen !== undefined ? (
          <button
            type="button"
            className="work-row__verb work-row__verb--button"
            aria-label={`Open ${name}`}
            onClick={() => {
              onOpen(row.id);
            }}
          >
            {name}
          </button>
        ) : (
          <span className="work-row__verb">{name}</span>
        )}
        <span className="work-row__does" title={row.does}>
          {row.does}
        </span>
        <span className="work-row__space" />
        {row.canRename && onRename !== undefined && draft === null ? (
          <button
            type="button"
            className="icon-button work-row__tool"
            aria-label={`Rename ${name}`}
            title="Rename"
            onClick={() => {
              setDraft(name);
            }}
          >
            <IconEdit />
          </button>
        ) : null}
        <span className={`work-row__side work-row__side--${row.status}`}>{row.statusLabel}</span>
        {row.status === "running" && turnRunning && onStop !== undefined ? (
          <button
            type="button"
            className="icon-button"
            aria-label={`Stop ${name}`}
            title="Stop"
            disabled={!row.canStop}
            onClick={() => {
              onStop(row.id);
            }}
          >
            <IconStop size={12} />
          </button>
        ) : null}
      </div>
    </li>
  );
}
