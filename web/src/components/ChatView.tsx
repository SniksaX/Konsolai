import * as React from "react";
import type {
  ApprovalPolicy,
  Bootstrap,
  Decision,
  HistoryMode,
  ModelInfo,
  NoticeData,
  PlanData,
  Question,
  SessionDetail,
  TurnOutcome,
  TurnStats,
} from "../types";
import { copyText } from "../clipboard";
import type { CommandRun } from "../commands";
import type { CommandInfo, UseModel } from "../types";
import { readUseModel } from "../useModel";
import { cx } from "../format";
import { createLiveState } from "../live";
import type { LiveActivity as ReducerActivity } from "../live";
import type { AgentFlow } from "../home";
import { waitingText } from "../review";
import { startedOf } from "../apps";
import type { AppInfo } from "../apps";
import { turnEnd } from "../turnEnd";
import type { PageUndo } from "../turnEnd";
import { shouldRenderAnsweredQuestion, shouldRenderPlanCard, shouldRenderQuestion } from "../approval";
import type { LiveState } from "../live";
import { orderLiveChat } from "../chatOrder";
import type { FileLinkResolver } from "../markdown";
import { buildConversation } from "../conversation";
import type { StoredClarify, StoredPlan } from "../conversation";
import "../styles.css";
import "../styles/chat.css";
import { CommandResults } from "./CommandResultView";
import { Composer } from "./Composer";
import type { ComposerDraft, ComposerFolder } from "./Composer";
import { GeneralChoices, LeadWords, TeamPlanCard, TeamRunCard, TeamTalk } from "./TeamRun";
import { teamTurns } from "../teamTurns";
import type { TeamTurn } from "../teamTurns";
import { LEAD, whoAsks } from "../teamBoard";
import type { Board, TeamRun } from "../teamBoard";
import type { FollowedTeam } from "../generalLead";
import { Home } from "./Home";
import { MentionBox } from "./MentionBox";
import { PictureDialog } from "./Pictures";
import type { Picked } from "../pick";
import type { PickLevels } from "./PickCard";
import type { Picture, ShownPicture } from "../pictures";
import { AnsweredQuestionCard, PlanApprovedCard, PlanCard, QuestionCard, questionUsesPlan } from "./QuestionCards";
import type { AnsweredQuestionView } from "./QuestionCards";
import { TurnView } from "./TurnView";
import type { OpenAgent, TurnViewProps } from "./TurnView";
import { homePath } from "../workspace";
import { contextOf } from "../status";
import { useFollow } from "../useFollow";
import { TeamNowLine } from "./TeamPath";
import type { Keeper } from "../useFollow";
import { MOST_MENTIONS } from "../quote";
import type { Mention } from "../quote";
import { DEFAULT_EFFORT } from "../effort";
import type { EffortPreset } from "../effort";
import { boxModel, modelKey, placeholderFor } from "../composer";
import type { SubAgentsMode } from "../subAgents";
import { todoView } from "../todo";
import type { LiveAgent } from "../agents";
import { IconChevron, IconInfo, IconWarning } from "../icons";

// WEB-33 group 3d step 1: the turn renderer and the components it moved live in
// TurnView.tsx; re-export the public ones so existing imports keep working.
export { MessageActions, WorkCard, answerHtmlFromMarkdown } from "./TurnView";
export { ClarifyCard } from "./QuestionCards";
export type { AnsweredQuestionView } from "./QuestionCards";

/** The reducer's activity row (one per tool call). */
export type LiveActivity = ReducerActivity;

// Every renderer below receives data that may come from an older or broken
// server, so it reads strings and arrays through these two helpers and never
// trusts a field's declared type.
function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function safeArray<T>(value: readonly T[] | null | undefined): readonly T[] {
  return Array.isArray(value) ? value : [];
}

/** TeamChat is what a conversation with a team has in place of steps and menus. */
export interface TeamChat {
  readonly name: string;
  readonly general: boolean;
  readonly runs: readonly TeamRun[];
  /** Messages to the lead that the history does not have yet. */
  readonly said: readonly string[];
  /** A message that a general lead wrote for this team. The user sends it. */
  readonly write?: ComposerDraft | undefined;
  /** The start screen. */
  readonly menu: React.ReactNode;
  readonly money: string;
  readonly below: React.ReactNode;
  readonly missing: React.ReactNode;
  /** Stands over the box of a new and of an open conversation. */
  readonly today: React.ReactNode;
  /** Nothing can start here. */
  readonly blocked: boolean;
  readonly onGoOn: () => void;
  /** Opens the card of the team. */
  readonly onEdit: () => void;
  /** Opens the daily limits of the models. */
  readonly onLimits: () => void;
  readonly onWatch: () => void;
  /** Opens the conversation of one worker. */
  readonly onOpenMember: (name: string) => void;
  /** Opens the page of a worker beside the chat; undefined when it is there, or nowhere. */
  readonly onOpenPage?: ((name?: string) => void) | undefined;
  /** Sends the message of a choice, and the user stays here. */
  readonly onSendTo: (teamId: number, message: string, title: string) => Promise<void>;
  /** Opens that conversation with the message in its box. */
  readonly onWrite: (teamId: number, message: string) => void;
  /** How the teams stand that the user wrote to from this answer. */
  readonly follow: (board: Board) => readonly FollowedTeam[];
  /** The question of a team that a general lead shows. */
  readonly ask: React.ReactNode;
  /** Opens New team with these words in the box. */
  readonly onNewTeam: (words: string, title: string) => void;
  readonly onOpenReport: (sessionId: string) => void;
}

export interface ChatViewProps {
  readonly bootstrap: Bootstrap;
  /** R7: the composer is the only place models are shown, with live status. */
  readonly models?: readonly ModelInfo[];
  readonly session: SessionDetail | null;
  readonly loading: boolean;
  readonly activity: readonly LiveActivity[];
  readonly plan: PlanData | null;
  readonly question: Question | null;
  /** R4: the plan was approved; the plan card collapses in place. */
  readonly planApproved?: boolean;
  /** R4: the selected session's live state, used for chronological ordering. */
  readonly live?: LiveState;
  readonly streamText: string;
  /** WEB-32: workspace root so answer file references become clickable. */
  readonly workspaceRoot?: string;
  /** The home folder, to write where the files were kept. */
  readonly home?: string;
  /** WEB-32: App opens the resolved file position in the editor. */
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  /** WEB-32: optional server-backed resolver for file references. */
  readonly resolveFileLinks?: FileLinkResolver;
  readonly busyLabel: string | null;
  readonly stats: TurnStats | null;
  readonly notices: readonly NoticeData[];
  readonly turnActive: boolean;
  readonly answering?: boolean;
  readonly stopping?: boolean;
  readonly outcome?: TurnOutcome | null;
  readonly answeredQuestion?: AnsweredQuestionView | null;
  readonly approvalMode?: ApprovalPolicy;
  readonly onApprovalChange?: (mode: ApprovalPolicy) => void;
  /** v0.9.0: the composer's effort preset; no handler, no select. */
  readonly effort?: EffortPreset;
  readonly onEffortChange?: (effort: EffortPreset) => void;
  readonly history: HistoryMode;
  /** The badge text when shell commands run without the sandbox, or "". */
  readonly sandbox?: string;
  /** Why, and what the user can do about it. */
  readonly sandboxWhy?: string;
  readonly sandboxFix?: string;
  readonly onSend: (text: string, model: string, pictures?: readonly Picture[]) => void;
  /** Sends a question about a marked part of an answer. What waits in the box stays there. */
  readonly mentions?: readonly Mention[];
  readonly onMentions?: (next: readonly Mention[]) => void;
  /** The model of the box; the page holds it, because every way to send uses it. */
  readonly chosenModel?: string | null;
  readonly onChooseModel?: (model: string) => void;
  readonly onStop: () => void;
  /** text is the typed answer of a clarifying question's option_4 (v0.8.2). */
  readonly onAnswer: (decision: Decision, text?: string) => void;
  /** Keeps the text of the message box that is not sent, for this tab. */
  readonly storage?: Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;
  /** Remembers where the user was reading. */
  readonly keeper?: Keeper | null;
  readonly onRegenerate: () => void;
  /** R2: a regenerate request/dialog is in flight. */
  readonly regenerating?: boolean;
  /** F3: this server has no regenerate routes (404/405/501). */
  readonly regenerateUnavailable?: boolean;
  /** Opens a changed file of the question in Changes. */
  readonly onOpenChange?: (path: string) => void;
  /** WEB-18: server-side slash commands and their results (optional). */
  readonly commands?: readonly CommandInfo[];
  readonly commandRuns?: readonly CommandRun[];
  readonly onRunCommand?: (name: string, args: readonly string[]) => void;
  readonly onDismissCommandRun?: (id: string) => void;
  readonly onTerminalCommand?: (command: CommandInfo) => void;
  readonly onUnknownCommand?: (name: string) => void;
  /** R2: an older page of messages exists. */
  readonly hasOlder?: boolean;
  readonly loadingOlder?: boolean;
  readonly onLoadOlder?: () => void;
  /** 0.7.1 A8: the page clock; the running Work header ticks with it. */
  readonly now?: number;
  /** 0.7.1 A11: a draft to put back in the composer (a failed send). */
  readonly draft?: ComposerDraft;
  /** 0.7.1 A2: retry a failed turn with the same request. */
  readonly onRetry?: (text: string) => void;
  /** Goes on with a turn that failed because of the connection; worked: it had taken steps. */
  readonly onGoOn?: (text: string, worked: boolean) => void;
  /** Saves the model that the server offers and sends the message again. */
  readonly onUseModel?: (use: UseModel, text: string) => void;
  /** Where a new session works, only on Home. */
  readonly folder?: ComposerFolder;
  /** There is no session yet, so Home shows what to try. */
  readonly starters?: boolean;
  /** "@" in the composer: the folder this session works in, and its listing. */
  readonly mentionWorkspace?: string | null;
  readonly listMentions?: (workspace: string, query: string) => Promise<unknown>;
  /** Opens a file picked with @ (sent message or composer chip) in the right panel. */
  readonly onOpenMention?: (path: string) => void;
  /** Opens the page of a project, from the shared files under an answer. */
  readonly onOpenProject?: (id: number) => void;
  /** v0.9.0: the session's agents (stored runs carry their turn, live ones 0), for the lead's compact row. */
  readonly agents?: readonly LiveAgent[];
  /** v0.9.0: open the own view of one agent, or of every agent of a call. */
  readonly onOpenAgent?: OpenAgent;
  readonly onStopAgent?: (agentId: string) => void;
  readonly onRenameAgent?: (agentId: string, name: string) => void;
  /** WEB-33 group 3e: a scope-fed turn list (agent scope) replaces the lead's
   *  conversation builder; null/absent keeps the lead's normal turns. */
  readonly turnViews?: readonly TurnViewProps[] | undefined;
  /** WEB-33 group 3e: the one composer's disabled state (a stored agent run). */
  readonly composerDisabled?: boolean | undefined;
  /** How a turn works, from the settings; null when the server does not say it. */
  readonly flow?: AgentFlow | null;
  readonly flowSaving?: boolean;
  readonly onFlowChange?: (flow: AgentFlow) => void;
  /** An undo this page asked for, with what it does not cover. */
  readonly pageUndo?: PageUndo | null;
  readonly undoNote?: string;
  /** Asks first, then takes back what the last turn changed. */
  readonly onUndo?: () => void;
  /** Asks to start the app of the last turn; absent while an app of the project runs. */
  readonly onStart?: () => void;
  /** The app of the project, over the message box. */
  readonly appBar?: React.ReactNode;
  /** The element of the running app that goes with the next message. */
  readonly picked?: Picked | null;
  readonly pickLevels?: PickLevels | null;
  readonly onRemovePick?: () => void;
  /** The app of the project now, for the line under the answer whose turn started it. */
  readonly app?: AppInfo | null;
  /** Opens the question about the work of a "Keep nothing" again. */
  readonly onBringBack?: () => void;
  /** Why that work could not come back. */
  readonly bringError?: string;
  /** A chat without a folder. */
  readonly chat?: boolean;
  /** When the turns of this session may use sub-agents. */
  readonly subAgents?: SubAgentsMode | null;
  readonly onSubAgentsChange?: (mode: SubAgentsMode) => void;
  /** Set when a team works in this conversation. */
  readonly team?: TeamChat | null;
}

function NoticeList({ notices }: { readonly notices: readonly NoticeData[] }): React.ReactElement | null {
  const items = safeArray(notices).filter(
    (notice): notice is NoticeData => notice !== null && typeof notice === "object" && safeText(notice.text).length > 0,
  );
  if (items.length === 0) {
    return null;
  }
  return (
    <ul className="notices" aria-label="Notices">
      {items.map((notice, index) => {
        const level =
          notice.level === "warn" || notice.level === "error" || notice.level === "muted" ? notice.level : "info";
        return (
          <li key={`${index}-${notice.text}`} className={cx("notice", `notice--${level}`)}>
            {level === "warn" || level === "error" ? <IconWarning /> : <IconInfo />}
            <span>{safeText(notice.text)}</span>
          </li>
        );
      })}
    </ul>
  );
}

/**
 * storedLeading is what leads a stored turn's Work card: its plan line and
 * (v0.8.3) the answered Clarify line, the same line the live turn showed.
 */
function storedLeading(plan: StoredPlan | null, clarify: StoredClarify | null): React.ReactNode {
  if (plan === null && clarify === null) {
    return null;
  }
  return (
    <>
      {clarify !== null ? <StoredClarifyLine clarify={clarify} /> : null}
      {plan !== null ? <StoredPlanLine plan={plan} /> : null}
    </>
  );
}

/** StoredClarifyLine is the answered clarifying question of a stored turn. */
function StoredClarifyLine({ clarify }: { readonly clarify: StoredClarify }): React.ReactElement {
  return (
    <p className="answered-line" aria-label="Answered: Clarify">
      <span>Clarify</span>
      <span className="answered-line__title">{clarify.question}</span>
      <span className="answered-line__answer">You answered: {clarify.answer}</span>
    </p>
  );
}

/** StoredPlanLine is the compact plan line of a stored turn. */
function StoredPlanLine({ plan }: { readonly plan: StoredPlan }): React.ReactElement {
  const label = plan.decision === "approved" ? "plan approved" : plan.decision === "rejected" ? "plan rejected" : "plan";
  return (
    <p className={cx("work__plan", `work__plan--${plan.decision}`)}>
      <span className={cx("tag", plan.decision === "rejected" ? "tag--warn" : "tag--ok")}>{label}</span>
      <span className="work__plan-text">{plan.summary}</span>
    </p>
  );
}

export function ChatView({
  bootstrap,
  models,
  session,
  loading,
  activity,
  streamText,
  busyLabel,
  workspaceRoot = "",
  home = "",
  onOpenFile,
  resolveFileLinks,
  plan,
  question,
  planApproved = false,
  live,
  regenerateUnavailable = false,
  stats,
  notices,
  turnActive,
  answering = false,
  stopping = false,
  outcome = null,
  answeredQuestion = null,
  approvalMode = bootstrap.approval,
  onApprovalChange,
  effort,
  onEffortChange,
  history,
  sandbox = "",
  sandboxWhy = "",
  sandboxFix = "",
  onSend,
  mentions = [],
  onMentions,
  chosenModel = null,
  onChooseModel,
  onStop,
  onAnswer,
  storage = null,
  keeper = null,
  onRegenerate,
  regenerating = false,
  commands,
  commandRuns,
  onRunCommand,
  onDismissCommandRun,
  onTerminalCommand,
  onUnknownCommand,
  hasOlder = false,
  agents = [],
  onOpenAgent,
  onStopAgent,
  onRenameAgent,
  turnViews,
  composerDisabled,
  loadingOlder = false,
  onLoadOlder,
  now,
  draft,
  onRetry,
  onGoOn,
  onUseModel,
  folder,
  starters = false,
  mentionWorkspace,
  listMentions,
  onOpenMention,
  onOpenProject,
  onOpenChange,
  flow = null,
  flowSaving = false,
  onFlowChange,
  pageUndo = null,
  undoNote = "",
  onUndo,
  onStart,
  appBar = null,
  picked = null,
  pickLevels = null,
  onRemovePick,
  app = null,
  onBringBack,
  bringError = "",
  chat = false,
  subAgents = null,
  onSubAgentsChange,
  team = null,
}: ChatViewProps): React.ReactElement {
  const [starter, setStarter] = React.useState<ComposerDraft>({ text: "", nonce: 0 });
  const clock = typeof now === "number" && Number.isFinite(now) ? now : live?.nowMs ?? Date.now();
  // A running turn always has a live state (the page passes it; a bare
  // turnActive still shows the running Work header).
  const propActivity = safeArray(activity).filter(
    (item): item is LiveActivity => item !== null && typeof item === "object" && typeof item.id === "string",
  );
  const propStream = safeText(streamText);
  const liveState: LiveState | undefined =
    live ??
    (turnActive || propActivity.length > 0 || propStream.length > 0 || outcome !== null
      ? {
          ...createLiveState(clock),
          turn: turnActive ? { id: "pending", sessionId: session !== null ? safeText(session.id) : "", pending: true } : null,
          activity: propActivity,
          streamText: propStream,
          outcome: outcome !== null && typeof outcome === "object" && typeof outcome.exitCode === "number" ? outcome : null,
          busyLabel: typeof busyLabel === "string" ? busyLabel : null,
          stats: stats !== null && typeof stats === "object" ? stats : null,
        }
      : undefined);
  const built = session !== null ? buildConversation({ session, live: liveState, turnActive, now: clock }) : [];
  const teamParts: readonly TeamTurn[] | null = team === null ? null : teamTurns(built, team.runs, team.said, session?.messages ?? []);
  const turns = teamParts?.map((part) => part.turn) ?? built;
  // v0.8.3: the approved plan's to-do panel, docked above the composer.
  const todo =
    liveState !== undefined && Array.isArray(liveState.planProgress)
      ? todoView(
          liveState.plan?.steps ?? [],
          liveState.planProgress,
          liveState.planEnded === true,
        )
      : null;
  // A question takes the place of the box, and the focus that nothing else has.
  const askDock = React.useRef<HTMLDivElement>(null);
  const composerDock = React.useRef<HTMLDivElement>(null);
  const askedId = live?.question !== null && live?.question !== undefined && live.question.kind !== "check_running" ? live.question.question_id : "";
  React.useLayoutEffect(() => {
    const active = document.activeElement;
    if (askedId.length > 0 && (active === null || active === document.body || composerDock.current?.contains(active) === true)) {
      askDock.current?.focus({ preventScroll: true });
    }
  }, [askedId]);
  const sessionId = session !== null ? safeText(session.id) : "";
  const { model: inBox } = boxModel(models ?? bootstrap.models, chosenModel);
  // The picture of a message that is shown large.
  const [opened, setOpened] = React.useState<{ readonly picture: ShownPicture; readonly session: string } | null>(null);
  const { ref: followRef, behind, follow: jumpToLatest } = useFollow(turnViews === undefined ? sessionId : `${sessionId} agent`, turnViews === undefined ? keeper : null);
  const logElement = React.useRef<HTMLElement | null>(null);
  // How many messages came while the reader was further up.
  const [unread, setUnread] = React.useState<{ readonly page: string; readonly from: number | null; readonly now: number }>({ page: "", from: null, now: 0 });
  const readPage = turnViews === undefined ? sessionId : `${sessionId} agent`;
  React.useLayoutEffect(() => {
    const now = logElement.current?.querySelectorAll(".message").length ?? 0;
    const from = !behind ? null : unread.page === readPage && unread.from !== null ? unread.from : now;
    if (unread.page !== readPage || unread.from !== from || unread.now !== now) {
      setUnread({ page: readPage, from, now });
    }
  });
  const logRef = React.useCallback(
    (node: HTMLDivElement | null): void => {
      logElement.current = node;
      followRef(node);
    },
    [followRef],
  );

  if (loading) {
    return (
      <div className="chat chat--loading" role="status" aria-label="Loading session">
        <div className="skeleton skeleton--title" />
        <div className="skeleton skeleton--line" />
        <div className="skeleton skeleton--line skeleton--short" />
        <div className="skeleton skeleton--block" />
      </div>
    );
  }

  if (session === null) {
    // The session that was picked is not here yet.
    return <div className="chat chat--empty" />;
  }

  const copyValue = copyText;
  // 0.7.1 A18: muted notices (MCP root outside the project, router lines) are
  // one line inside the running turn's Work card, never a card of their own.
  const allNotices = safeArray(notices).filter(
    (notice): notice is NoticeData => notice !== null && typeof notice === "object" && safeText(notice.text).length > 0,
  );
  const workNotes = allNotices.filter((notice) => notice.level === "muted").map((notice) => safeText(notice.text));
  const otherNotices = allNotices.filter((notice) => notice.level !== "muted");
  const liveItems = live !== undefined ? orderLiveChat(live, planApproved) : [];
  const linkProps = {
    ...(workspaceRoot.length > 0 ? { workspaceRoot } : {}),
    ...(onOpenFile !== undefined ? { onOpenFile } : {}),
    ...(resolveFileLinks !== undefined ? { resolveFileLinks } : {}),
  };

  // 0.7.1: a decided plan and answered questions lead the Work card (they
  // shaped the work below them); a pending question or plan follows the rows.
  const asked = live?.question ?? question;
  const pendingQuestion = asked !== null && shouldRenderQuestion(asked.kind, approvalMode) ? asked : null;
  const liveCards = (): { readonly leading: React.ReactNode[]; readonly trailing: React.ReactNode[] } => {
    const leading: React.ReactNode[] = [];
    const trailing: React.ReactNode[] = [];
    // A20: an approved plan card already says the plan was approved; the
    // "You answered: Yes" line for that same question would say it twice.
    const approvedPlanShown = (kind: string): boolean =>
      kind === "plan_approval" && planApproved && plan !== null && shouldRenderPlanCard(approvalMode);
    const addPlan = (item: PlanData, key: string): void => {
      // The card of the open question shows the plan it asks about.
      if (questionUsesPlan(pendingQuestion, item) || !shouldRenderPlanCard(approvalMode)) {
        return;
      }
      if (planApproved && todo !== null) {
        // The line with the step of the plan is its place while the turn runs.
        return;
      }
      if (planApproved) {
        leading.push(<PlanApprovedCard key={key} plan={item} />);
      } else {
        trailing.push(<PlanCard key={key} plan={item} />);
      }
    };
    const addAnswered = (item: AnsweredQuestionView, key: string): void => {
      if (shouldRenderAnsweredQuestion(item.question.kind, approvalMode) && !approvedPlanShown(item.question.kind)) {
        leading.push(<AnsweredQuestionCard key={key} item={{ question: item.question, label: item.label }} />);
      }
    };
    liveItems.forEach((item, index) => {
      if (item.kind === "plan") {
        addPlan(item.plan, `plan-${index}`);
      } else if (item.kind === "answered") {
        addAnswered(item, `answered-${item.question.question_id}-${index}`);
      }
    });
    if (liveItems.length === 0) {
      if (plan !== null) {
        addPlan(plan, "plan");
      }
      if (pendingQuestion === null && answeredQuestion !== null) {
        addAnswered(answeredQuestion, "answered");
      }
    }
    return { leading, trailing };
  };
  const liveTurnCards = turns.some((turn) => turn.live) ? liveCards() : null;
  // While a turn waits for an answer the box cannot send, so the question takes its place.
  const asking = pendingQuestion !== null && pendingQuestion.kind !== "check_running";
  // A chat runs no commands.
  const noSandbox = chat ? "" : sandbox;
  const isHome = turnViews === undefined && turns.length === 0 && !hasOlder && !turnActive && pendingQuestion === null;
  // The view of a call with several agents. A message goes to one of them.
  const several = (turnViews ?? []).filter((view) => view.agent !== undefined).length > 1;
  const extras = (
    <>
      <CommandResults runs={safeArray(commandRuns)} {...(onDismissCommandRun !== undefined ? { onDismiss: onDismissCommandRun } : {})} />
      <NoticeList notices={otherNotices} />
    </>
  );
  const composer = (
    <Composer
      bootstrap={bootstrap}
      models={models ?? bootstrap.models}
      disabled={composerDisabled ?? (team === null ? turnActive : team.blocked || (team.general && turnActive))}
      active={turnActive}
      stopping={stopping}
      approvalMode={approvalMode}
      onApprovalChange={onApprovalChange ?? (() => undefined)}
      {...(onEffortChange !== undefined ? { onEffortChange, effort: effort ?? DEFAULT_EFFORT } : {})}
      onSend={(text: string, model: string, ...pictures: [(readonly Picture[])?]) => {
        jumpToLatest();
        onSend(text, model, ...pictures);
      }}
      owner={sessionId}
      takesPictures={turnViews === undefined && (team === null || (!team.general && !turnActive))}
      {...(team !== null
        ? {
            team: {
              label: isHome ? `Message to ${team.name}` : team.general ? "Message to the general lead" : `Message to the lead of ${team.name}`,
              start: isHome,
              ...(isHome ? { menu: team.menu, note: team.money } : {}),
            },
          }
        : {})}
      picked={turnViews === undefined ? picked : null}
      pickLevels={turnViews === undefined ? pickLevels : null}
      {...(onRemovePick !== undefined ? { onRemovePick } : {})}
      mentions={mentions}
      {...(onMentions !== undefined ? { onMentions } : {})}
      onStop={onStop}
      chat={chat}
      {...(isHome ? { placeholder: placeholderFor({ home: true, chat, active: false, disabled: false }), autoFocus: true, ...(folder !== undefined ? { folder } : {}) } : {})}
      {...(team !== null
        ? { placeholder: team.general ? "Ask about your teams" : isHome ? "Say what you want. The lead splits it for the workers." : `Write to the lead of ${team.name}` }
        : {})}
      {...(several ? { placeholder: "Open one sub-agent to write to it" } : {})}
      noSandbox={noSandbox}
      sandboxWhy={sandboxWhy}
      sandboxFix={sandboxFix}
      context={team === null ? contextOf(liveState) : null}
      chosen={chosenModel}
      {...(onChooseModel !== undefined ? { onChoose: onChooseModel } : {})}
      starter={team?.write ?? starter}
      storage={turnViews === undefined ? storage : null}
      {...(onFlowChange !== undefined && turnViews === undefined ? { flow, flowSaving, onFlowChange } : {})}
      {...(onSubAgentsChange !== undefined && turnViews === undefined ? { subAgents, onSubAgentsChange } : {})}
      {...(draft !== undefined ? { draft } : {})}
      {...(mentionWorkspace !== undefined && !chat ? { mentionWorkspace } : {})}
      {...(listMentions !== undefined ? { listMentions } : {})}
      {...(onOpenMention !== undefined ? { onOpenMention } : {})}
      {...(commands !== undefined ? { commands } : {})}
      {...(onRunCommand !== undefined ? { onRunCommand } : {})}
      {...(onTerminalCommand !== undefined ? { onTerminalCommand } : {})}
      {...(onUnknownCommand !== undefined ? { onUnknownCommand } : {})}
    />
  );
  const boardNow = team !== null && turnActive && pendingQuestion === null ? team.runs.at(-1) : undefined;
  const teamNow = boardNow?.live === true && boardNow.board.plan === null ? <TeamNowLine board={boardNow.board} steps={teamParts?.at(-1)?.steps ?? []} onOpen={team?.onOpenMember ?? (() => undefined)} /> : null;
  const historyLine =
    history === "not-saved" ? <p className="history-line">History is not saved. It is gone when Konsolai restarts.</p> : null;

  /** What a turn of a team has in place of the steps, and after the report. */
  const teamProps = (index: number): Pick<TurnViewProps, "team"> => {
    const part = teamParts?.[index];
    if (team === null || part === undefined) {
      return {};
    }
    const { run, turn } = part;
    const paused = run !== null && turn.last && !turnActive && run.board.line.state === "paused";
    return {
      team: {
        work: (
          <>
            <LeadWords text={part.first} />
            {run !== null && run.board.plan !== null ? (
              <TeamPlanCard board={run.board} plan={run.board.plan} live={turn.live && turnActive} stopping={stopping} {...(turn.live ? { onStop } : {})} onOpen={team.onOpenReport} />
            ) : run === null || (team.general && !turn.running) ? null : (
              <TeamRunCard
                run={run}
                steps={part.steps}
                thinks={part.thinks}
                leadNow={turn.live ? (live?.membersNow[LEAD] ?? null) : null}
                {...(turn.live && live !== null && live !== undefined ? { membersNow: live.membersNow } : {})}
                {...(turn.last ? { onOpenMember: team.onOpenMember, onOpenPage: team.onOpenPage } : {})}
                now={clock}
                live={turn.live && turnActive}
                stopping={stopping}
                asks={turn.live ? whoAsks(run.board, pendingQuestion === null ? null : safeText(pendingQuestion.title)) : ""}
                {...(turn.live ? { onStop } : {})}
                {...(!team.general && turn.last ? { onWatch: team.onWatch } : {})}
                {...(paused ? { onGoOn: team.onGoOn, onEdit: team.onEdit, onLimits: team.onLimits } : {})}
              />
            )}
            <TeamTalk words={part.then} />
          </>
        ),
        after: run === null ? null : <GeneralChoices board={run.board} name={`${sessionId} ${run.turn}`} busy={turnActive} follow={team.follow(run.board)} onSend={team.onSendTo} onWrite={team.onWrite} onNewTeam={team.onNewTeam} onOpenReport={team.onOpenReport} />,
      },
    };
  };

  if (isHome) {
    return (
      <div className="chat-column chat-column--home">
        <Home
          composer={
            <>
              {historyLine}
              {team?.missing}
              {team?.today}
              {composer}
            </>
          }
          {...(team !== null ? { title: team.general ? "What do you want to know?" : "What should your team do?", below: team.below } : {})}
          starters={starters && team === null}
          startersHidden={chat}
          onStarter={(text: string) => {
            setStarter((previous) => ({ text, nonce: previous.nonce + 1 }));
          }}
          notes={safeArray(commandRuns).length > 0 || otherNotices.length > 0 ? <div>{extras}</div> : null}
        />
      </div>
    );
  }

  // Over the box and all that stands above it, or at the top while a question is open.
  const fresh = behind && unread.from !== null ? Math.max(0, unread.now - unread.from) : 0;
  const jump = behind ? (
    <button type="button" className="chat__jump" onClick={jumpToLatest}>
      <IconChevron className="chevron chevron--open" /> {fresh > 0 ? `${fresh} new message${fresh === 1 ? "" : "s"}` : "Jump to latest"}
    </button>
  ) : null;
  return (
    <div className={cx("chat-column", pendingQuestion !== null && "chat-column--asking")}>
      <div
        className="chat"
        ref={logRef}
        role="log"
        aria-live="polite"
        aria-label="Conversation"
      >
        {turnViews === undefined && hasOlder && onLoadOlder !== undefined ? (
          <div className="chat__older">
            <button type="button" className="button button--ghost button--small" onClick={onLoadOlder} disabled={loadingOlder} aria-busy={loadingOlder}>
              {loadingOlder ? "Loading older messages…" : "Load older messages"}
            </button>
          </div>
        ) : null}
        {turnViews !== undefined
          ? turnViews.map((props) => (
              <TurnView
                key={props.turn.key}
                {...props}
                {...(several && onOpenAgent !== undefined ? { onOpenAgent } : {})}
                {...(onStopAgent !== undefined ? { onStopAgent } : {})}
                {...(onRenameAgent !== undefined ? { onRenameAgent } : {})}
              />
            ))
          : turns.map((turn, index) => (
          <TurnView
            // The rest of a turn whose start is on an older page: when that page
            // comes, this is another turn and must not take its place.
            key={turn.key.startsWith("turn-head") ? `${turn.key}-${session.messages[0]?.seq ?? 0}` : turn.key}
            // While a question waits the answer is complete. A chat works in no project and no copy of one.
            turn={{ ...turn, streaming: turn.streaming && !asking, ...(chat ? { tryFirst: null } : {}) }}
            index={index}
            noSandbox={noSandbox.trim().length > 0}
            todo={turn.live ? todo : null}
            agents={team === null ? agents : []}
            {...teamProps(index)}
            hasOlder={hasOlder}
            approvalMode={approvalMode}
            regenerating={regenerating}
            regenerateUnavailable={regenerateUnavailable}
            onRegenerate={onRegenerate}
            copyValue={copyValue}
            liveTurnCards={liveTurnCards}
            storedLeading={storedLeading}
            workNotes={workNotes}
            linkProps={linkProps}
            {...(onOpenAgent !== undefined ? { onOpenAgent } : {})}
            {...(onRetry !== undefined && (teamParts === null || teamParts[index]?.run === null) ? { onRetry } : {})}
            {...(turn.last && !turnActive && team === null && onGoOn !== undefined && (live?.outcome?.goOn ?? session.go_on) === true ? { onGoOn } : {})}
            {...(turn.last && !turnActive && onUseModel !== undefined ? { onUseModel, useModel: live?.outcome?.useModel ?? readUseModel(session.use_model) } : {})}
            {...(onOpenMention !== undefined ? { onOpenMention } : {})}
            {...(onOpenProject !== undefined ? { onOpenProject } : {})}
            onOpenPicture={(picture: ShownPicture) => setOpened({ picture, session: sessionId })}
            {...(onOpenFile !== undefined ? { onOpenFile } : {})}
            {...(onStopAgent !== undefined ? { onStopAgent } : {})}
            {...(onRenameAgent !== undefined ? { onRenameAgent } : {})}
            started={startedOf(turns, index, app, sessionId)}
            end={
              turn.running || turn.broughtBack === true
                ? null
                : turnEnd({
                    flow: turn.flow,
                    folder: homePath(workspaceRoot, home),
                    kept: turn.last ? (live?.kept ?? null) : null,
                    decision: turn.last ? (live?.review?.decision ?? null) : null,
                    pageUndo: turn.last ? pageUndo : null,
                    changes: turn.files.length,
                    onMachine: turn.onMachine,
                    bringBack: turn.last && session.bring_back === true,
                    start: turn.last && !turnActive && onStart !== undefined ? (live?.outcome?.start ?? turn.flow?.start) : undefined,
                    atPlan: turn.shownPlans?.at(-1)?.answer === "stopped",
                    teamPaused: teamParts?.[index]?.run?.board.line.state === "paused",
                  })
            }
            {...(turn.last && undoNote.length > 0 ? { undoNote } : {})}
            {...(turn.last && bringError.length > 0 ? { bringError } : {})}
            {...(turn.last && !turnActive
              ? {
                  ...(team === null
                    ? {
                        onCommit: () => {
                          onSend("commit these changes", inBox !== null ? modelKey(inBox) : (chosenModel ?? ""));
                        },
                      }
                    : {}),
                  ...(onUndo !== undefined ? { onUndo } : {}),
                  ...(onStart !== undefined ? { onStart } : {}),
                  ...(onBringBack !== undefined ? { onBringBack } : {}),
                }
              : {})}
          />
          ))}
        {turnViews === undefined && !turns.some((turn) => turn.live) ? (
          // A plan that waits without a live turn (an older server or a
          // reattach before the replay). A decided one belongs to its turn.
          <div className="turn-cards">{liveCards().trailing}</div>
        ) : null}
        {extras}
      </div>
      {pendingQuestion !== null ? jump : null}
      {pendingQuestion !== null ? (
        <div className="ask-dock" ref={askDock} tabIndex={-1}>
          <QuestionCard key={pendingQuestion.question_id} question={pendingQuestion} plan={plan} answering={answering} onAnswer={onAnswer} onCancel={onStop} {...(team !== null ? { board: teamParts?.at(-1)?.run?.board ?? null } : {})} {...(onOpenChange !== undefined ? { onOpenFile: onOpenChange } : {})} />
        </div>
      ) : null}
      {pendingQuestion === null ? (team?.ask ?? null) : null}
      {/* The box stays mounted, so a draft in it is not lost. */}
      <div className="composer-dock" ref={composerDock} hidden={asking && turnActive}>
        {pendingQuestion === null ? jump : null}
        {historyLine}
        {teamNow}
        {turnActive ? null : team?.today}
        {chat ? null : appBar}
        {composer}
      </div>
      {onMentions !== undefined ? (
        <MentionBox
          key={sessionId}
          log={logElement}
          onAttach={(mention: Mention) => onMentions([...mentions, mention].slice(-MOST_MENTIONS))}
        />
      ) : null}
      {opened !== null && opened.session === sessionId ? <PictureDialog picture={opened.picture} onClose={() => setOpened(null)} /> : null}
      <p className="sr-only" role="status">
        {pendingQuestion !== null ? waitingText(pendingQuestion) : ""}
      </p>
    </div>
  );
}
