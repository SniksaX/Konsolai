import * as React from "react";
import type { LiveAgent } from "../agents";
import { agentLanes } from "../agents";
import { agentAnswerView } from "../conversation";
import type { LiveState } from "../live";
import { formatTokens } from "../format";
import { formatElapsed } from "../turns";
import { IconStop } from "../icons";
import { AgentLanes } from "./AgentsSection";
import { WorkCard } from "./ChatView";

export interface AgentViewProps {
  readonly agent: LiveAgent;
  /** The agent's own live state; null for a stored run (its steps are shown). */
  readonly live: LiveState | null;
  readonly now: number;
  readonly onBack: () => void;
  /** Stop this agent while it runs; no handler, no Stop. */
  readonly onStop?: (agentId: string) => void;
}

/**
 * AgentView is one agent's own view (v0.9.0): the same Work card rows,
 * Thinking, command blocks and errors a turn shows, fed with this agent's
 * activity only, and a control back to the lead's conversation.
 */
export function AgentView({ agent, live, now, onBack, onStop }: AgentViewProps): React.ReactElement {
  const running = agent.status === "running";
  const elapsed = agent.durationMs ?? (running && agent.startedAtMs !== null ? Math.max(0, now - agent.startedAtMs) : null);
  const tokens = agent.tokensIn + agent.tokensOut;
  return (
    <section className="agent-view" aria-label={`Agent ${agent.name || agent.id}`} data-agent-id={agent.id}>
      <header className="agent-view__head">
        <button type="button" className="button button--ghost agent-view__back" onClick={onBack}>
          ← Back to lead
        </button>
        <span className="agent-view__name">{agent.name || agent.id}</span>
        <span className="tag agent-row__status">{agent.stopping ? "stopping" : agent.status}</span>
        {agent.effort.length > 0 ? <span className="tag agent-row__effort">{agent.effort}</span> : null}
        {elapsed !== null ? <span className="muted">{formatElapsed(elapsed)}</span> : null}
        {tokens > 0 ? <span className="muted">{`${formatTokens(tokens)} tokens`}</span> : null}
        {onStop !== undefined && running ? (
          <button
            type="button"
            className="icon-button agent-row__stop"
            disabled={agent.stopping}
            onClick={() => {
              onStop(agent.id);
            }}
            aria-label={`Stop agent ${agent.name || agent.id}`}
            title="Stop this agent"
          >
            <IconStop />
          </button>
        ) : null}
      </header>
      {agent.task.length > 0 ? <p className="agent-view__task">{agent.task}</p> : null}
      {live !== null ? (
        <WorkCard view={agentAnswerView(live, now)} now={now} files={[]} commands={[]} notes={[]} defaultOpen />
      ) : (
        <AgentLanes lanes={agentLanes([agent])} />
      )}
      {agent.status === "failed" && agent.error.length > 0 ? <p className="error-line agent-view__error">{agent.error}</p> : null}
      {agent.summary.length > 0 ? <p className="agent-view__summary">{agent.summary}</p> : null}
    </section>
  );
}
