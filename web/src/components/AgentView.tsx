import * as React from "react";
import type { LiveAgent } from "../agents";
import { agentLanes } from "../agents";
import { agentAnswerView, storedAgentAnswerView } from "../conversation";
import type { LiveState } from "../live";
import type { ApprovalPolicy, Bootstrap, FileChange, ModelInfo, SessionDetail, TrajectoryResponse } from "../types";
import type { FileLinkResolver } from "../markdown";
import { DEFAULT_TRAJECTORY_FILTERS } from "../trajectory";
import type { TrajectoryFilters } from "../trajectory";
import { formatTokens } from "../format";
import { formatElapsed } from "../turns";
import { IconStop } from "../icons";
import { AgentLanes } from "./AgentsSection";
import { answerHtmlFromMarkdown, Composer, WorkCard } from "./ChatView";
import { MarkdownBlock } from "./CodeBlock";
import { ChangesView } from "./ChangesView";
import { TrajectoryView } from "./TrajectoryView";

/** AgentViewTab is the three views inside one agent's own page. */
export type AgentViewTab = "chat" | "trajectory" | "changes";

export interface AgentViewProps {
  readonly agent: LiveAgent;
  /** The agent's own live state; null for a stored run (its transcript rows are shown). */
  readonly live: LiveState | null;
  readonly now: number;
  readonly onBack: () => void;
  /** Stop this agent while it runs; no handler, no Stop. */
  readonly onStop?: (agentId: string) => void;
  // WEB-33 agents-3b B: the agent page's Chat/Trajectory tabs. The data props
  // are optional so an older caller keeps compiling; without them Trajectory
  // shows a muted "not loaded" line.
  /** The session, for the workspace path and the Trajectory page. */
  readonly session?: SessionDetail | null;
  /** The session's trajectory (live events are merged by the caller). */
  readonly trajectory?: TrajectoryResponse | null;
  readonly trajectoryLoading?: boolean;
  readonly trajectoryError?: string | null;
  readonly onRefreshTrajectory?: () => void;
  /** v0.9.0: agent names by id, for the Trajectory's agent filter labels. */
  readonly agentNames?: Readonly<Record<string, string>>;
  /**
   * WEB-33 group 3c: the files THIS agent changed, shown on its Changes tab.
   * Read-only scouts have none, so the tab shows a clear empty state; a writer
   * agent passes its own stored rows here and they render through the lead's
   * ChangesView (same expansion and diff rendering) without any other change.
   * Defaults to none, so existing callers keep compiling.
   */
  readonly agentChanges?: readonly FileChange[];
  /** Refresh handler for the agent changes (the same seam the lead's Changes view has). */
  readonly onRefreshAgentChanges?: () => void;
  /** Test/SSR seam: open on Chat (default), Trajectory or Changes. */
  readonly initialTab?: AgentViewTab;
  /** The lead's file-link path: workspace root, resolver and open callback. */
  readonly workspaceRoot?: string;
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  readonly resolveFileLinks?: FileLinkResolver;
  /**
   * B) The lead's Composer is rendered at the bottom ONLY when a handler is
   * provided. There is no agent-chat backend route today (see report), so the
   * app does not pass one and nothing is faked.
   */
  readonly onSendToAgent?: (agentId: string, text: string) => void;
  /** Needed to render the lead Composer (models/approval come from here). */
  readonly bootstrap?: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly approvalMode?: ApprovalPolicy;
}

/** storedWorkAvailable is true when the stored run carries anything to rebuild
 *  Work rows from: the raw transcript, or the transcript-derived steps. */
function storedWorkAvailable(agent: LiveAgent): boolean {
  return (agent.transcript?.length ?? 0) > 0 || agent.steps.length > 0;
}

/**
 * AgentView is one agent's own view (v0.9.0): the same Work card rows,
 * Thinking, command blocks and errors a turn shows, fed with this agent's
 * activity only, and a control back to the lead's conversation.
 *
 * WEB-33 agents-3b B: an older/finished agent has no live state, so its v0.8.3
 * Work rows are rebuilt from the stored transcript (tool calls + tool results)
 * through the same row builder the lead's finished turns use, never from the
 * reduced AgentLanes list. Chat/Trajectory tabs keep the agent's final summary
 * once (Chat only) and preset the Trajectory agent filter to this agent.
 */
export function AgentView(props: AgentViewProps): React.ReactElement {
  const {
    agent, live, now, onBack, onStop, session = null, trajectory = null, trajectoryLoading = false,
    trajectoryError = null, onRefreshTrajectory, agentNames = {}, initialTab = "chat", agentChanges = [],
    onRefreshAgentChanges, workspaceRoot = "", onOpenFile, resolveFileLinks, onSendToAgent,
  } = props;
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
      <AgentViewBody
        agent={agent}
        live={live}
        now={now}
        session={session}
        trajectory={trajectory}
        trajectoryLoading={trajectoryLoading}
        trajectoryError={trajectoryError}
        onRefreshTrajectory={onRefreshTrajectory}
        agentNames={agentNames}
        agentChanges={agentChanges}
        onRefreshAgentChanges={onRefreshAgentChanges}
        initialTab={initialTab}
        workspaceRoot={workspaceRoot}
        {...(onOpenFile !== undefined ? { onOpenFile } : {})}
        {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
      />
      {onSendToAgent !== undefined && props.bootstrap !== undefined ? (
        <Composer
          bootstrap={props.bootstrap}
          {...(props.models !== undefined ? { models: props.models } : {})}
          disabled={false}
          active={false}
          stopping={false}
          approvalMode={props.approvalMode ?? props.bootstrap.approval}
          onApprovalChange={() => undefined}
          onSend={(text: string) => {
            onSendToAgent(agent.id, text);
          }}
          onStop={() => undefined}
        />
      ) : null}
    </section>
  );
}

/** AgentViewBody is the tabbed content. Hooks live here, never in AgentView:
 *  existing SSR tests call AgentView() directly to reach its header handlers. */
function AgentViewBody({
  agent,
  live,
  now,
  session,
  trajectory,
  trajectoryLoading,
  trajectoryError,
  onRefreshTrajectory,
  agentNames,
  agentChanges,
  onRefreshAgentChanges,
  initialTab,
  workspaceRoot = "",
  onOpenFile,
  resolveFileLinks,
}: {
  readonly agent: LiveAgent;
  readonly live: LiveState | null;
  readonly now: number;
  readonly session: SessionDetail | null;
  readonly trajectory: TrajectoryResponse | null;
  readonly trajectoryLoading: boolean;
  readonly trajectoryError: string | null;
  readonly onRefreshTrajectory: (() => void) | undefined;
  readonly agentNames: Readonly<Record<string, string>>;
  readonly agentChanges: readonly FileChange[];
  readonly onRefreshAgentChanges: (() => void) | undefined;
  readonly initialTab: AgentViewTab;
  readonly workspaceRoot?: string;
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  readonly resolveFileLinks?: FileLinkResolver;
}): React.ReactElement {
  const [tab, setTab] = React.useState<AgentViewTab>(initialTab);
  const workspace = typeof session?.cwd === "string" ? session.cwd : "";
  const storedView = React.useMemo(
    () => (live === null && storedWorkAvailable(agent) ? storedAgentAnswerView(agent, now, workspace) : null),
    [agent, live, now, workspace],
  );
  const showWork = live !== null || storedView !== null;
  const names = { ...agentNames, [agent.id]: agent.name.length > 0 ? agent.name : agent.id };
  const filters: TrajectoryFilters = { ...DEFAULT_TRAJECTORY_FILTERS, agent: agent.id };
  // The Changes tab reuses the lead's ChangesView with the session's metadata
  // but THIS agent's file rows, so its header names the agent and only that
  // agent's files can appear.
  const agentChangesSession: SessionDetail = {
    id: session?.id ?? agent.id,
    title: agent.name.length > 0 ? agent.name : agent.id,
    status: session?.status ?? "finished",
    created_at: session?.created_at ?? "",
    updated_at: session?.updated_at ?? "",
    messages: session?.messages ?? [],
    actions: session?.actions ?? [],
    file_changes: agentChanges,
  };
  return (
    <>
      <div className="tabs tabs--small" role="tablist" aria-label="Agent views">
        <button
          type="button"
          className={tab === "chat" ? "tab tab--active" : "tab"}
          role="tab"
          aria-selected={tab === "chat"}
          onClick={() => {
            setTab("chat");
          }}
        >
          Chat
        </button>
        <button
          type="button"
          className={tab === "trajectory" ? "tab tab--active" : "tab"}
          role="tab"
          aria-selected={tab === "trajectory"}
          onClick={() => {
            setTab("trajectory");
          }}
        >
          Trajectory
        </button>
        <button
          type="button"
          className={tab === "changes" ? "tab tab--active" : "tab"}
          role="tab"
          aria-selected={tab === "changes"}
          onClick={() => {
            setTab("changes");
          }}
        >
          Changes
        </button>
      </div>
      {tab === "chat" ? (
        <>
          {agent.task.length > 0 ? <p className="agent-view__task">{agent.task}</p> : null}
          {showWork ? (
            live !== null ? (
              <WorkCard
                view={agentAnswerView(live, now)}
                now={now}
                files={[]}
                commands={[]}
                notes={[]}
                defaultOpen
                {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              />
            ) : (
              <WorkCard
                view={storedView as NonNullable<typeof storedView>}
                now={now}
                files={[]}
                commands={[]}
                notes={[]}
                defaultOpen
                {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              />
            )
          ) : (
            // An old row predating the transcript/steps still shows its lane
            // list, so an old-turn agent always renders something.
            <AgentLanes lanes={agentLanes([agent])} />
          )}
          {agent.status === "failed" && agent.error.length > 0 ? (
            <p className="error-line agent-view__error">{agent.error}</p>
          ) : null}
          {/* The run's final summary appears exactly once, on Chat. */}
          {/* The run's final summary appears exactly once, on Chat, rendered
              through the lead Answer's markdown path. */}
          {agent.summary.length > 0 ? (
            <div className="agent-view__summary markdown">
              <MarkdownBlock
                html={answerHtmlFromMarkdown(agent.summary)}
                {...(workspaceRoot.length > 0 ? { workspaceRoot } : {})}
                {...(onOpenFile !== undefined ? { onOpenFile } : {})}
                {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
              />
            </div>
          ) : null}
        </>
      ) : tab === "trajectory" ? (
        <div className="trajectory">
          {trajectory !== null || onRefreshTrajectory !== undefined ? (
            <TrajectoryView
              trajectory={trajectory}
              session={session}
              loading={trajectoryLoading}
              error={trajectoryError}
              onRefresh={onRefreshTrajectory ?? (() => {})}
              onBackToChat={() => {
                setTab("chat");
              }}
              agentNames={names}
              initialFilters={filters}
            />
          ) : (
            <p className="muted" data-agent-filter={agent.id}>
              The trajectory for this agent is not loaded.
            </p>
          )}
        </div>
      ) : agentChanges.length === 0 ? (
        // Scouts are read-only: their Changes tab states that plainly instead of
        // inventing a file list.
        <div className="empty-state empty-state--inline">
          <h3>This agent made no changes</h3>
          <p className="muted">Read-only scouts never write files. A writer agent&apos;s files appear here.</p>
        </div>
      ) : (
        // The same Changes view the lead uses, scoped to this agent's rows only.
        <ChangesView
          session={agentChangesSession}
          onRefresh={onRefreshAgentChanges ?? (() => {})}
          onBackToChat={() => {
            setTab("chat");
          }}
        />
      )}
    </>
  );
}
