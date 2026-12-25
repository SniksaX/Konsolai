// WEB-33 group 3e: one chat page, two scopes (the lead or one agent).
//
// The selector is pure: the App reads it once and feeds the SAME page widgets
// (ChatView, TrajectoryView, ChangesView, the composer, the status bar) with
// the returned data. No widget is rendered twice and no separate agent page
// exists after this cutover.
//
// Lead scope: the App's existing data is passed through unchanged (the ChatView
// keeps building its stored/live lead turns itself; turnViews is null).
// Agent scope: an agent run (stored or live) becomes ONE lead-equivalent turn
// through the existing `agentTurnViewProps` adapter, so the agent's Chat uses
// the same TurnView structure as a lead turn. The Trajectory is filtered by the
// event's `agent` attribution, the Changes view keeps the normal empty state
// (scouts write no files), the composer sends through the agent-message route
// with the agent id, and every agent-local action (regenerate/edit) is disabled
// through the existing disabled state rather than hidden.

import type { ApprovalPolicy, SessionDetail, TrajectoryResponse } from "./types.ts";
import type { AgentLane, LiveAgent } from "./agents.ts";
import { agentTurnViewProps, subAgentsText } from "./agents.ts";
import { storedAgentAnswerView } from "./conversation.ts";
import type { TurnView as LeadTurn } from "./conversation.ts";
import { answerHtmlFromMarkdown, previewText } from "./markdown.ts";
import type { LinkProps, TurnViewProps } from "./components/TurnView.tsx";
import { createLiveState } from "./live.ts";
import type { LiveFileChange, LiveState } from "./live.ts";

/** Scope is the page's whole navigation state: the lead chat or one agent. */
export type Scope =
  | { readonly kind: "lead" }
  /** all: with the other agents that the same call started. */
  | { readonly kind: "agent"; readonly id: string; readonly all?: boolean };

/** ScopeInputs is everything the App already has; no widget state is added. */
export interface ScopeInputs {
  readonly agents: readonly LiveAgent[];
  /** The live state of each running agent, keyed by agent id. */
  readonly agentLive: Readonly<Record<string, LiveState>>;
  /** The lead's live state (the selected session's turn). */
  readonly live: LiveState;
  readonly session: SessionDetail | null;
  readonly now: number;
  readonly turnActive: boolean;
  readonly workspaceRoot?: string;
  readonly approvalMode: ApprovalPolicy;
  readonly linkProps?: LinkProps;
  /** The running turn id an agent message may be sent to, or null. */
  readonly agentTurnId: string | null;
  readonly sendLead: (text: string, model?: string) => void;
  readonly sendAgentMessage?: (turnId: string, agentId: string, text: string) => Promise<unknown>;
  /** Group 3f: resume a finished/reloaded agent via the session route. */
  readonly resumeAgentMessage?: (sessionId: string, agentId: string, text: string) => Promise<unknown>;
  /** Group 3f: report a send failure (409 another turn, 404, ...) to the page. */
  readonly onSendError?: (error: unknown) => void;
  readonly trajectory: TrajectoryResponse | null;
  readonly agentNames: Readonly<Record<string, string>>;
  readonly copy?: (value: string) => void;
}

/** ChatScopeData feeds the one ChatView. `turnViews` null means the lead's
 *  normal conversation builder (the ChatView keeps building lead turns). */
export interface ScopeChatData {
  readonly turnViews: readonly TurnViewProps[] | null;
  readonly live: LiveState;
  readonly agents: readonly LiveAgent[];
  readonly composerDisabled: boolean;
}

/** TrajectoryScopeData feeds the one TrajectoryView. */
export interface ScopeTrajectoryData {
  readonly trajectory: TrajectoryResponse | null;
  readonly live: boolean;
  readonly agentNames: Readonly<Record<string, string>>;
  readonly agentLanes: readonly AgentLane[];
}

/** ChangesScopeData feeds the one ChangesView. */
export interface ScopeChangesData {
  readonly session: SessionDetail | null;
  readonly liveChanges: readonly LiveFileChange[];
  readonly streaming: boolean;
}

/** ComposerScopeData is the one composer's send handler. */
export interface ScopeComposerData {
  readonly send: (text: string) => void;
  readonly disabled: boolean;
  readonly agentId: string | null;
}

/** ScopeStatusData is the one status bar's live stats shape. */
export interface ScopeStatusData {
  readonly live: LiveState;
  readonly agentId: string | null;
  /** Agent scope keeps regenerate disabled through the existing disabled state. */
  readonly regenerateDisabled: boolean;
}

export interface ScopeData {
  readonly scope: Scope;
  readonly agent: LiveAgent | null;
  /** The name over the view of the agents, or null. */
  readonly title: string | null;
  readonly chat: ScopeChatData;
  readonly trajectory: ScopeTrajectoryData;
  readonly changes: ScopeChangesData;
  readonly composer: ScopeComposerData;
  readonly status: ScopeStatusData;
}

/** agentByName finds the selected agent in the merged stored+live list. */
function agentByName(agents: readonly LiveAgent[], id: string): LiveAgent | null {
  for (const agent of agents) {
    if (agent.id === id) {
      return agent;
    }
  }
  return null;
}

/** scopeAgentLive is the agent's own live state, or null for a stored run. */
function scopeAgentLive(inputs: ScopeInputs, id: string, agent: LiveAgent | null): LiveState | null {
  if (agent !== null && agent.turn !== 0) {
    // A stored run of an earlier turn has no live state.
    return null;
  }
  return inputs.agentLive[id] ?? null;
}

/** filterAgentTrajectory keeps the events the server attributed to these agents. */
export function filterAgentTrajectory(
  trajectory: TrajectoryResponse | null,
  ...agentIds: readonly string[]
): TrajectoryResponse | null {
  if (trajectory === null) {
    return null;
  }
  const events = trajectory.events.filter((event) => event.agent !== undefined && agentIds.includes(event.agent));
  return { events, total_count: events.length };
}

/** agentScopeChanges is the Changes view of an agent: scouts write no files, so
 *  the normal empty state shows (the session is kept for its title/shell). */
function agentScopeChanges(inputs: ScopeInputs): ScopeChangesData {
  const session = inputs.session === null ? null : { ...inputs.session, file_changes: [] };
  return { session, liveChanges: [], streaming: false };
}

/** agentFollowUpTurns turns the resumed exchanges in a stored transcript into
 *  extra lead-equivalent turns: the follow-up user message is the bubble, its
 *  tool calls/results the Work rows and its last assistant text the Answer (the
 *  same markdown path as the lead). The first user message is the scout brief,
 *  already the first turn. */
function agentFollowUpTurns(agent: LiveAgent, base: TurnViewProps, now: number, workspace: string): readonly TurnViewProps[] {
  const messages = agent.transcript ?? [];
  if (messages.length === 0) {
    return [];
  }
  const userIndexes: number[] = [];
  messages.forEach((message, index) => {
    if (message.role === "user") {
      userIndexes.push(index);
    }
  });
  if (userIndexes.length <= 1) {
    return [];
  }
  return userIndexes.slice(1).map((start, order) => {
    const userMessage = messages[start];
    const nextUser = userIndexes[userIndexes.indexOf(start) + 1] ?? messages.length;
    const segment = messages.slice(start, nextUser);
    let answer = "";
    for (const message of segment) {
      if (message.role === "assistant" && message.content.trim().length > 0) {
        answer = message.content.trim();
      }
    }
    const synthetic: LiveAgent = { ...agent, transcript: segment, steps: [], summary: answer, status: "done" };
    const work = storedAgentAnswerView(synthetic, now, workspace);
    const { warningReason: _warning, ...rest } = base.turn;
    const turn: LeadTurn = {
      ...rest,
      key: `agent-${agent.id}-msg-${order + 1}`,
      userSeq: null,
      userText: previewText(userMessage?.content ?? "", 400),
      live: false,
      running: false,
      work,
      answerHtml: answer.length > 0 ? answerHtmlFromMarkdown(answer) : null,
      answerText: answer,
      answerGenerated: false,
      streaming: false,
      failureReason: null,
      files: [],
      plan: null,
      clarify: null,
      notes: [],
      last: false,
    };
    return { ...base, turn, index: order + 1, liveTurnCards: null, workNotes: [] };
  });
}

/** agentViews are the turns of one agent: its task, and what it was told after that. */
function agentViews(agent: LiveAgent, live: LiveState | null, inputs: ScopeInputs): readonly TurnViewProps[] {
  const base: TurnViewProps = {
    ...agentTurnViewProps(agent, {
      now: inputs.now,
      ...(inputs.workspaceRoot !== undefined ? { workspaceRoot: inputs.workspaceRoot } : {}),
      approvalMode: inputs.approvalMode,
      ...(inputs.linkProps !== undefined ? { linkProps: inputs.linkProps } : {}),
      ...(inputs.copy !== undefined ? { onCopy: inputs.copy } : {}),
      live,
    }),
    ...(inputs.linkProps?.onOpenFile !== undefined ? { onOpenFile: inputs.linkProps.onOpenFile } : {}),
  };
  const followUps = agentFollowUpTurns(agent, base, inputs.now, inputs.workspaceRoot ?? "");
  const head = { run: agent, turnRunning: inputs.turnActive && agent.turn === 0 };
  return [{ ...base, agent: head, turn: { ...base.turn, last: followUps.length === 0 } }, ...followUps];
}

/**
 * selectScopeData returns the exact shapes the page widgets need for one scope.
 * Pure: it only reads ScopeInputs and calls the existing pure adapters.
 */
export function selectScopeData(scope: Scope, inputs: ScopeInputs): ScopeData {
  if (scope.kind === "lead") {
    return {
      scope,
      agent: null,
      title: null,
      chat: {
        turnViews: null,
        live: inputs.live,
        agents: inputs.agents,
        composerDisabled: inputs.turnActive,
      },
      trajectory: {
        trajectory: inputs.trajectory,
        live: inputs.live.turn !== null,
        agentNames: inputs.agentNames,
        agentLanes: [],
      },
      changes: {
        session: inputs.session,
        liveChanges: inputs.live.liveFileChanges,
        streaming: inputs.turnActive,
      },
      composer: { send: inputs.sendLead, disabled: inputs.turnActive, agentId: null },
      status: { live: inputs.live, agentId: null, regenerateDisabled: false },
    };
  }

  const named = agentByName(inputs.agents, scope.id);
  const group = named === null ? [] : scope.all === true ? inputs.agents.filter((one) => one.callId === named.callId && one.turn === named.turn) : [named];
  const agent = group.find((one) => one.status === "running") ?? named;
  const agentLive = agent === null ? null : scopeAgentLive(inputs, agent.id, agent);
  const running = agent !== null && agent.status === "running";
  const liveTurnId = agentLive?.turn?.id !== undefined && agentLive.turn.id.length > 0 && agentLive.turn.id !== "pending" ? agentLive.turn.id : null;
  // The App's selected turn id is the parent turn the agent belongs to; the
  // agent's own live turn id is only a fallback for a reattached run.
  const messageTurnId = inputs.agentTurnId ?? liveTurnId;
  const sessionId = inputs.session !== null && inputs.session.id.length > 0 ? inputs.session.id : null;
  // Group 3f: a running agent takes the turn route; a finished/reloaded agent
  // resumes through the session route. The composer is disabled only when
  // another (lead) turn already runs, because that resume would 409.
  const canSendRunning = running && messageTurnId !== null && inputs.sendAgentMessage !== undefined;
  const canResume = !running && sessionId !== null && inputs.resumeAgentMessage !== undefined;
  const otherTurnRunning = inputs.turnActive && !running;
  const canSend = agent !== null && group.length === 1 && !otherTurnRunning && (canSendRunning || canResume);
  const turnViews = group.flatMap((one) => agentViews(one, scopeAgentLive(inputs, one.id, one), inputs)).map((view, index) => ({
    ...view,
    index,
    // All agents of one call were there for the same reason.
    ...(index === 0 && view.agent !== undefined && view.agent.run.why.length > 0 ? { agent: { ...view.agent, why: view.agent.run.why } } : {}),
  }));
  return {
    scope,
    agent,
    title: agent === null ? null : group.length > 1 ? subAgentsText(group.length) : agent.name || agent.id,
    chat: {
      turnViews,
      // Not the turn of the lead: its open question is answered in its own chat.
      live: agentLive ?? createLiveState(inputs.now),
      agents: [],
      composerDisabled: !canSend,
    },
    trajectory: {
      trajectory: filterAgentTrajectory(inputs.trajectory, ...(group.length > 0 ? group.map((one) => one.id) : [scope.id])),
      live: running && agentLive !== null,
      agentNames: Object.fromEntries(group.map((one) => [one.id, one.name || one.id])),
      agentLanes: [],
    },
    changes: agentScopeChanges(inputs),
    composer: {
      send: (text: string) => {
        if (!canSend || agent === null) {
          return;
        }
        try {
          const result =
            canSendRunning && messageTurnId !== null && inputs.sendAgentMessage !== undefined
              ? inputs.sendAgentMessage(messageTurnId, scope.id, text)
              : inputs.resumeAgentMessage !== undefined && sessionId !== null
                ? inputs.resumeAgentMessage(sessionId, scope.id, text)
                : Promise.resolve();
          Promise.resolve(result).catch((error: unknown) => {
            inputs.onSendError?.(error);
          });
        } catch (error: unknown) {
          inputs.onSendError?.(error);
        }
      },
      disabled: !canSend,
      agentId: scope.id,
    },
    status: { live: agentLive ?? inputs.live, agentId: scope.id, regenerateDisabled: true },
  };
}
