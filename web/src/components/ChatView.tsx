import * as React from "react";
import type {
  ApprovalPolicy,
  Bootstrap,
  Decision,
  HistoryMode,
  Message,
  ModelInfo,
  NoticeData,
  PlanData,
  Question,
  SessionDetail,
  ToolCall,
  TurnOutcome,
  TurnStats,
} from "../types";
import { lookupCommand, paletteEntries, parseSlashInput, readCommandInfo } from "../commands";
import type { PaletteEntry } from "../commands";
import { copyText } from "../clipboard";
import type { CommandRun } from "../commands";
import type { CommandInfo } from "../types";
import { cx, formatTokens, modelDisplayName, modelStatusLabel, statsSummary } from "../format";
import { createLiveState, sanitizeReason, turnOutcomeLabel } from "../live";
import type { LiveActivity as ReducerActivity } from "../live";
import type { AgentFlow, RecentSession } from "../home";
import { waitingText } from "../review";
import { turnEnd } from "../turnEnd";
import type { PageUndo } from "../turnEnd";
import { approvalTooltipFor, shouldRenderAnsweredQuestion, shouldRenderPlanCard, shouldRenderQuestion } from "../approval";
import { shouldStickToBottom } from "../layout";
import type { TurnSummary } from "../turnSummary";
import type { LiveState } from "../live";
import { orderLiveChat } from "../chatOrder";
import type { FileLinkResolver } from "../markdown";
import { buildConversation } from "../conversation";
import type { StoredClarify, StoredPlan } from "../conversation";
import { applyMention, mentionAt, mentionFiles, readMentions } from "../mention";
import type { MentionEntry, MentionList, MentionToken } from "../mention";
import "../styles.css";
import "../styles/chat.css";
import { CommandResults } from "./CommandResultView";
import { FlowButton } from "./FlowButton";
import { Home } from "./Home";
import { AnsweredQuestionCard, PlanApprovedCard, PlanCard, QuestionCard, questionUsesPlan } from "./QuestionCards";
import type { AnsweredQuestionView } from "./QuestionCards";
import { TurnView } from "./TurnView";
import type { TurnViewProps } from "./TurnView";
import { TodoPanel } from "./TodoPanel";
import { StatusBar } from "./StatusBar";
import { statusView } from "../status";
import { DEFAULT_EFFORT, EFFORT_PRESETS, effortLabel, effortTooltip, readEffort } from "../effort";
import type { EffortPreset } from "../effort";
import { activityLine, todoView } from "../todo";
import type { LiveAgent } from "../agents";
import {
  IconAssistant,
  IconChevron,
  IconClock,
  IconCloud,
  IconFile,
  IconFolder,
  IconInfo,
  IconStop,
  IconWarning,
} from "../icons";

// WEB-33 group 3d step 1: the turn renderer and the components it moved live in
// TurnView.tsx; re-export the public ones so existing imports keep working.
export { AnswerFooter, WorkCard, answerHtmlFromMarkdown } from "./TurnView";
export { ClarifyCard } from "./QuestionCards";
export type { AnsweredQuestionView } from "./QuestionCards";

/** The reducer's activity row (one per tool call). */
export type LiveActivity = ReducerActivity;

export interface DisplayMessage {
  readonly seq: number;
  /** "summary" is display-only: a finish reply rendered as the turn summary. */
  readonly role: Message["role"] | "summary";
  readonly content: string;
  readonly html: string | null;
  /** Stored tool calls: a tool-only assistant message renders as tool lines. */
  readonly toolCalls?: readonly ToolCall[] | null;
  /** R2 capped this tool message's content; never collapse it client-side. */
  readonly serverTruncated?: boolean;
  readonly live: boolean;
}

// Every renderer below receives data that may come from an older or broken
// server, so it reads strings and arrays through these two helpers and never
// trusts a field's declared type.
function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function safeArray<T>(value: readonly T[] | null | undefined): readonly T[] {
  return Array.isArray(value) ? value : [];
}

export interface ChatViewProps {
  readonly bootstrap: Bootstrap;
  /** R7: the composer is the only place models are shown, with live status. */
  readonly models?: readonly ModelInfo[];
  readonly session: SessionDetail | null;
  readonly loading: boolean;
  readonly messages: readonly DisplayMessage[];
  readonly activity: readonly LiveActivity[];
  readonly plan: PlanData | null;
  readonly question: Question | null;
  /** R4: the plan was approved; the plan card collapses in place. */
  readonly planApproved?: boolean;
  /** R4: the selected session's live state, used for chronological ordering. */
  readonly live?: LiveState;
  /** WEB-24 F12: the stored turn summary card (null when there is no data). */
  readonly turnSummary?: TurnSummary | null;
  readonly streamText: string;
  /** WEB-32: workspace root so answer file references become clickable. */
  readonly workspaceRoot?: string;
  /** WEB-32: App opens the resolved file position in the editor. */
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  /** WEB-32: optional server-backed resolver for file references. */
  readonly resolveFileLinks?: FileLinkResolver;
  readonly busyLabel: string | null;
  readonly stats: TurnStats | null;
  /** Live message/action counters while the turn runs (null when idle). */
  readonly liveCounts?: { readonly messages: number; readonly actions: number } | null;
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
  readonly onSend: (text: string, model: string) => void;
  readonly onStop: () => void;
  /** text is the typed answer of a clarifying question's option_4 (v0.8.2). */
  readonly onAnswer: (decision: Decision, text?: string) => void;
  readonly onRegenerate: () => void;
  /** R2: a regenerate request/dialog is in flight. */
  readonly regenerating?: boolean;
  /** F3: this server has no regenerate routes (404/405/501). */
  readonly regenerateUnavailable?: boolean;
  readonly onOpenTrajectory: () => void;
  /** WEB-18: server-side slash commands and their results (optional). */
  readonly commands?: readonly CommandInfo[];
  readonly commandRuns?: readonly CommandRun[];
  readonly onRunCommand?: (name: string, args: readonly string[]) => void;
  readonly onDismissCommandRun?: (id: string) => void;
  readonly onTerminalCommand?: (command: CommandInfo) => void;
  readonly onUnknownCommand?: (name: string) => void;
  readonly onOpenChanges?: () => void;
  /** R13: click a running tool line to focus the running details. */
  readonly onFocusRunning?: () => void;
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
  /** A new session's chosen folder, named above its first message. */
  readonly draftWorkspace?: { readonly name: string; readonly path: string };
  /** Go back to the project chooser to pick another folder. */
  readonly onChangeDraftWorkspace?: () => void;
  /** "@" in the composer: the folder this session works in, and its listing. */
  readonly mentionWorkspace?: string | null;
  readonly listMentions?: (workspace: string, query: string) => Promise<unknown>;
  /** Opens a file picked with @ (sent message or composer chip) in the right panel. */
  readonly onOpenMention?: (path: string) => void;
  /** v0.9.0: the session's agents (stored runs carry their turn, live ones 0), for the lead's compact row. */
  readonly agents?: readonly LiveAgent[];
  /** v0.9.0: open one agent's own view. */
  readonly onOpenAgent?: (agentId: string) => void;
  /** WEB-33 group 3e: a scope-fed turn list (agent scope) replaces the lead's
   *  conversation builder; null/absent keeps the lead's normal turns. */
  readonly turnViews?: readonly TurnViewProps[] | undefined;
  /** WEB-33 group 3e: the one composer's disabled state (a stored agent run). */
  readonly composerDisabled?: boolean | undefined;
  /** How a turn works, from the settings; null when the server does not say it. */
  readonly flow?: AgentFlow | null;
  readonly flowSaving?: boolean;
  readonly onFlowChange?: (flow: AgentFlow) => void;
  /** The sessions to go back to, on the page of an empty session. */
  readonly recent?: readonly RecentSession[];
  readonly onOpenSession?: (id: string) => void;
  /** An undo this page asked for, with what it does not cover. */
  readonly pageUndo?: PageUndo | null;
  readonly undoNote?: string;
  /** Asks first, then takes back what the last turn changed. */
  readonly onUndo?: () => void;
}

/** ComposerDraft puts text back into the composer; a new nonce applies it. */
export interface ComposerDraft {
  readonly text: string;
  readonly nonce: number;
}

/**
 * applyComposerDraft applies a draft the page hands the composer (0.7.1 A11).
 * A non-empty draft restores the text of a failed send into an empty composer
 * and remembers it; an empty draft (Retry sent it) clears the composer only
 * while it still holds that restored text, so words typed since then stay.
 */
export function applyComposerDraft(
  current: string,
  draft: ComposerDraft,
  restored: string | null,
): { readonly text: string; readonly restored: string | null } {
  if (draft.text.length > 0) {
    return current.trim().length === 0 ? { text: draft.text, restored: draft.text } : { text: current, restored: null };
  }
  return { text: restored !== null && current === restored ? "" : current, restored: null };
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

function StatsFooter({
  stats,
  session,
  history,
  sandbox,
  outcome,
  turnActive,
  liveCounts,
}: {
  readonly stats: TurnStats | null;
  readonly session: SessionDetail | null;
  readonly history: HistoryMode;
  readonly sandbox: string;
  readonly outcome: TurnOutcome | null;
  readonly turnActive: boolean;
  readonly liveCounts: { readonly messages: number; readonly actions: number } | null;
}): React.ReactElement {
  const safeOutcome: TurnOutcome | null =
    outcome !== null && typeof outcome === "object" && typeof outcome.exitCode === "number" && Number.isFinite(outcome.exitCode)
      ? {
          status:
            outcome.status === "finished" ||
            outcome.status === "aborted" ||
            outcome.status === "failed" ||
            outcome.status === "refused" ||
            outcome.status === "done_with_warnings"
              ? outcome.status
              : "failed",
          exitCode: outcome.exitCode,
          ...(sanitizeReason(outcome.reason).length > 0 ? { reason: sanitizeReason(outcome.reason) } : {}),
        }
      : null;
  // While a turn runs the footer shows the live counters (the stored session is
  // refreshed only after it ends); a reattached replay feeds the same counters.
  const live = turnActive ? liveCounts : null;
  const storedMessages = session !== null ? safeArray(session.messages).filter((message) => message.role !== "system") : [];
  const messageCount = live !== null ? live.messages : storedMessages.length;
  const actionCount = live !== null ? live.actions : session !== null ? safeArray(session.actions).length : 0;
  const hasCounts = live !== null || session !== null;
  return (
    <footer className="stats-footer" aria-label="Turn statistics">
      <span className="stats-footer__line">
        {stats !== null && typeof stats === "object"
          ? statsSummary(stats)
          : hasCounts
            ? `${messageCount} message${messageCount === 1 ? "" : "s"} · ${actionCount} action${actionCount === 1 ? "" : "s"}`
            : "no turn yet"}
        {safeOutcome !== null ? (
          <>
            {" · "}
            <span
              className={cx(
                "badge",
                safeOutcome.exitCode === 0
                  ? "badge--ok"
                  : safeOutcome.exitCode === 6 || safeOutcome.status === "done_with_warnings"
                    ? "badge--warn"
                    : "badge--failed",
              )}
              title={turnOutcomeLabel(safeOutcome)}
            >
              {safeOutcome.exitCode === 6
                ? `refused · exit ${safeOutcome.exitCode}`
                : safeOutcome.status === "done_with_warnings"
                  ? `done with warnings · exit ${safeOutcome.exitCode}`
                  : `exit ${safeOutcome.exitCode}`}
            </span>
            {sanitizeReason(safeOutcome.reason).length > 0 ? (
              <span className="stats-footer__reason">{sanitizeReason(safeOutcome.reason)}</span>
            ) : null}
          </>
        ) : null}
      </span>
      <span className="stats-footer__meta">
        {stats !== null && stats.prompt_tokens !== undefined ? (
          <React.Fragment>
            <IconClock /> {formatTokens(stats.prompt_tokens)} prompt
          </React.Fragment>
        ) : null}
        {history === "not-saved" ? (
          <span
            className="badge badge--warn"
            title="Sessions live in memory only: messages, tool activity and changes are lost when Konsolai restarts"
          >
            history not saved, lost on restart
          </span>
        ) : null}
        {sandbox.length > 0 ? (
          <span className="badge badge--warn" title="The model's shell commands run without the sandbox. /doctor says why.">
            {sandbox}
          </span>
        ) : null}
      </span>
    </footer>
  );
}


/** The id of a session that was not sent yet. */
const DRAFT_ID = "draft";

function basename(path: string): string {
  return path.split("/").filter((part) => part.length > 0).at(-1) ?? "";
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

/** MentionMenu lists the workspace files and folders an "@" token can name. */
export function MentionMenu({
  entries,
  active,
  capped,
  onPick,
}: {
  readonly entries: readonly MentionEntry[];
  readonly active: number;
  readonly capped: boolean;
  readonly onPick: (entry: MentionEntry) => void;
}): React.ReactElement {
  return (
    <ul className="slash-palette mention-menu" role="listbox" aria-label="Files">
      {entries.map((entry, index) => {
        const activeEntry = index === active;
        return (
          <li key={entry.path}>
            <button
              type="button"
              role="option"
              aria-selected={activeEntry}
              className={cx("slash-palette__item", activeEntry && "slash-palette__item--active")}
              title={entry.path}
              onMouseDown={(event: React.MouseEvent<HTMLButtonElement>) => {
                event.preventDefault();
                onPick(entry);
              }}
            >
              <span className="mention-menu__icon" aria-hidden="true">
                {entry.dir ? <IconFolder size={13} /> : <IconFile size={13} />}
              </span>
              <code>{entry.path}</code>
              {entry.dir ? <span className="slash-palette__description">folder</span> : null}
              {entry.sensitive ? <span className="tag tag--warn">sensitive</span> : null}
            </button>
          </li>
        );
      })}
      {capped ? <li className="mention-menu__more">More files here: keep typing to narrow the list.</li> : null}
    </ul>
  );
}

/** mentionKey names one completion request, so a late answer is never shown for a newer token. */
function mentionKey(workspace: string, query: string): string {
  return `${workspace}\n${query}`;
}

export function Composer({
  bootstrap,
  models,
  disabled,
  active,
  stopping,
  approvalMode,
  commands,
  onApprovalChange,
  effort,
  onEffortChange,
  onSend,
  onStop,
  onRunCommand,
  onTerminalCommand,
  onUnknownCommand,
  initialText = "",
  draft,
  mentionWorkspace = null,
  listMentions,
  onOpenMention,
  placeholder = "Ask a follow-up",
  chosen = null,
  onChoose,
  tools,
  starter,
}: {
  readonly bootstrap: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly disabled: boolean;
  readonly active: boolean;
  readonly stopping: boolean;
  readonly approvalMode: ApprovalPolicy;
  readonly commands?: readonly CommandInfo[];
  readonly onApprovalChange: (mode: ApprovalPolicy) => void;
  readonly effort?: EffortPreset;
  readonly onEffortChange?: (effort: EffortPreset) => void;
  readonly onSend: (text: string, model: string) => void;
  readonly onStop: () => void;
  readonly onRunCommand?: (name: string, args: readonly string[]) => void;
  readonly onDismissCommandRun?: (id: string) => void;
  readonly onTerminalCommand?: (command: CommandInfo) => void;
  readonly onUnknownCommand?: (name: string) => void;
  /** Testable initial draft; the page always starts empty. */
  readonly initialText?: string;
  /** 0.7.1 A11: a failed send puts its text back (applied once per nonce). */
  readonly draft?: ComposerDraft;
  /** "@" completion: the session's folder (null before one is chosen). */
  readonly mentionWorkspace?: string | null;
  readonly listMentions?: (workspace: string, query: string) => Promise<unknown>;
  /** Opens a file picked with @ in the right panel. */
  readonly onOpenMention?: (path: string) => void;
  readonly placeholder?: string;
  /** The chosen model; the page holds it, because the box moves between two places. */
  readonly chosen?: string | null;
  readonly onChoose?: (model: string) => void;
  /** Buttons before the selects: the folder and the flow. */
  readonly tools?: React.ReactNode;
  /** A starter of the home page: it goes into the box and nothing is sent. */
  readonly starter?: ComposerDraft;
}): React.ReactElement {
  const displayModels = safeArray(models ?? bootstrap.models).filter(
    (option): option is ModelInfo => option !== null && typeof option === "object",
  );
  const firstModel: ModelInfo | null = displayModels.length > 0 ? (displayModels[0] ?? null) : null;
  const [text, setText] = React.useState(initialText ?? "");
  const draftNonce = draft?.nonce ?? 0;
  const draftText = draft?.text ?? "";
  const textRef = React.useRef(text);
  textRef.current = text;
  const restoredRef = React.useRef<string | null>(null);
  React.useEffect(() => {
    if (draftNonce === 0) {
      return;
    }
    const next = applyComposerDraft(textRef.current, { text: draftText, nonce: draftNonce }, restoredRef.current);
    restoredRef.current = next.restored;
    if (next.text !== textRef.current) {
      setText(next.text);
    }
  }, [draftNonce, draftText]);
  const starterRef = React.useRef<string | null>(null);
  React.useEffect(() => {
    if (starter === undefined || starter.nonce === 0) {
      return;
    }
    const current = textRef.current;
    // Words of the user stay; an untouched starter is replaced by the next one.
    const next = current.trim().length === 0 || current === starterRef.current ? starter.text : `${current}\n${starter.text}`;
    starterRef.current = next;
    setText(next);
    textareaRef.current?.focus();
  }, [starter?.nonce]);
  const [ownModel, setOwnModel] = React.useState<string>(firstModel?.name ?? "main");
  const model = chosen ?? ownModel;
  const setModel = (name: string): void => {
    setOwnModel(name);
    onChoose?.(name);
  };
  const selectedModel: ModelInfo | null = displayModels.find((option) => option.name === model) ?? firstModel;
  const modelUp = selectedModel !== null && (selectedModel.status === "up" || selectedModel.status === "online");
  const [paletteIndex, setPaletteIndex] = React.useState(0);
  const [paletteHidden, setPaletteHidden] = React.useState(false);
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  // The box moves when the first message leaves Home, or a folder is picked: the keyboard goes with it.
  React.useEffect(() => {
    if (document.activeElement === document.body && navigator.userActivation?.hasBeenActive === true) {
      textareaRef.current?.focus();
    }
  }, []);
  const serverCommands: readonly CommandInfo[] = [];
  for (const raw of Array.isArray(commands) ? commands : []) {
    const command = readCommandInfo(raw);
    if (command !== null) {
      (serverCommands as CommandInfo[]).push(command);
    }
  }
  const suggestions = paletteEntries(serverCommands, text, paletteHidden);
  const canSend = !disabled && text.trim().length > 0;
  const selected = suggestions.length > 0 ? suggestions[Math.min(paletteIndex, suggestions.length - 1)] : undefined;
  React.useEffect(() => {
    setPaletteIndex(0);
  }, [text]);
  // "@" completion. The slash palette keeps priority; the menu follows the
  // cursor, so it opens on an @ token anywhere in the text.
  const [cursor, setCursor] = React.useState((initialText ?? "").length);
  const [mentionHidden, setMentionHidden] = React.useState(false);
  const [mentionIndex, setMentionIndex] = React.useState(0);
  const [mentionList, setMentionList] = React.useState<{ readonly key: string; readonly list: MentionList } | null>(null);
  const pendingCursorRef = React.useRef<number | null>(null);
  const workspace = typeof mentionWorkspace === "string" && mentionWorkspace.length > 0 ? mentionWorkspace : null;
  const token: MentionToken | null =
    suggestions.length === 0 && workspace !== null && listMentions !== undefined && !disabled ? mentionAt(text, cursor) : null;
  const tokenQuery = token?.query ?? null;
  React.useEffect(() => {
    if (tokenQuery === null || workspace === null || listMentions === undefined) {
      return;
    }
    let current = true;
    const key = mentionKey(workspace, tokenQuery);
    listMentions(workspace, tokenQuery)
      .then((body) => {
        if (current) {
          setMentionList({ key, list: readMentions(body) ?? { entries: [], capped: false } });
        }
      })
      .catch(() => {
        if (current) {
          setMentionList({ key, list: { entries: [], capped: false } });
        }
      });
    return () => {
      current = false;
    };
  }, [tokenQuery, workspace, listMentions]);
  React.useEffect(() => {
    setMentionIndex(0);
  }, [tokenQuery]);
  React.useEffect(() => {
    const next = pendingCursorRef.current;
    const area = textareaRef.current;
    if (next !== null && area !== null) {
      pendingCursorRef.current = null;
      area.setSelectionRange(next, next);
    }
  }, [text]);
  // While the answer for a longer prefix loads, the last list narrowed to the
  // new prefix keeps the menu steady (the server matches the same prefix).
  const mentionEntries: readonly MentionEntry[] =
    token === null || mentionHidden || mentionList === null
      ? []
      : mentionList.key === mentionKey(workspace ?? "", token.query)
        ? mentionList.list.entries
        : mentionList.list.entries.filter((entry) => entry.path.startsWith(token.query));
  const mentionCapped = mentionEntries.length > 0 && mentionList !== null && mentionList.list.capped;
  const activeMention = mentionEntries.length > 0 ? Math.min(mentionIndex, mentionEntries.length - 1) : 0;
  const pickMention = (entry: MentionEntry): void => {
    if (token === null) {
      return;
    }
    const next = applyMention(text, token, entry);
    pendingCursorRef.current = next.cursor;
    setText(next.text);
    setCursor(next.cursor);
    setMentionHidden(false);
    textareaRef.current?.focus();
  };
  const pickedFiles = mentionFiles(text);
  const trackCursor = (area: HTMLTextAreaElement): void => {
    setCursor(area.selectionStart ?? area.value.length);
  };
  const complete = (entry: PaletteEntry): void => {
    setText(`${entry.name} `);
    setPaletteHidden(true);
    textareaRef.current?.focus();
  };
  const submit = (): void => {
    const trimmed = text.trim();
    if (trimmed.length === 0 || disabled) {
      return;
    }
    // With the commands API present, a slash input is a command invocation,
    // never a model prompt; without it the old send behaviour is kept.
    if (serverCommands.length > 0 && trimmed.startsWith("/")) {
      const parsed = parseSlashInput(trimmed);
      if (parsed === null) {
        setPaletteHidden(false);
        return;
      }
      const command = lookupCommand(serverCommands, parsed.name);
      setText("");
      setPaletteHidden(false);
      if (command === null) {
        onUnknownCommand?.(parsed.name);
        return;
      }
      if (!command.runnable || command.class === "interactive" || command.class === "terminal_only") {
        onTerminalCommand?.(command);
        return;
      }
      onRunCommand?.(command.name, parsed.args);
      textareaRef.current?.focus();
      return;
    }
    onSend(trimmed, model);
    setText("");
    setPaletteHidden(false);
  };
  return (
    <div className="composer">
      <label className="sr-only" htmlFor="composer-text">
        Ask Konsolai
      </label>
      {suggestions.length > 0 ? (
        <ul className="slash-palette" role="listbox" aria-label="Slash commands">
          {suggestions.map((entry, index) => {
            const activeEntry = index === paletteIndex;
            return (
              <li key={entry.name}>
                <button
                  type="button"
                  role="option"
                  aria-selected={activeEntry}
                  aria-disabled={entry.terminalOnly ? true : undefined}
                  disabled={entry.terminalOnly}
                  className={cx(
                    "slash-palette__item",
                    activeEntry && "slash-palette__item--active",
                    entry.terminalOnly && "slash-palette__item--disabled",
                  )}
                  title={entry.usage.length > 0 ? `${entry.name} ${entry.usage}` : entry.name}
                  onMouseDown={(event: React.MouseEvent<HTMLButtonElement>) => {
                    event.preventDefault();
                    if (!entry.terminalOnly) {
                      complete(entry);
                    }
                  }}
                >
                  <code>{entry.name}</code>
                  {entry.usage.length > 0 ? <span className="slash-palette__usage">{entry.usage}</span> : null}
                  <span className="slash-palette__description">{entry.description}</span>
                  {entry.terminalOnly ? <span className="tag tag--warn">terminal only</span> : null}
                </button>
              </li>
            );
          })}
        </ul>
      ) : null}
      {mentionEntries.length > 0 ? (
        <MentionMenu entries={mentionEntries} active={activeMention} capped={mentionCapped} onPick={pickMention} />
      ) : null}
      {onOpenMention !== undefined && pickedFiles.length > 0 ? (
        <div className="composer__mentions" aria-label="Attached files" role="group">
          {pickedFiles.map((path) => (
            <button
              key={path}
              type="button"
              className="mention-chip"
              title={`Open ${path}`}
              onClick={() => {
                onOpenMention(path);
              }}
            >
              <IconFile size={13} />
              <span className="mention-chip__path">{path}</span>
            </button>
          ))}
        </div>
      ) : null}
      <textarea
        id="composer-text"
        ref={textareaRef}
        className="composer__text"
        rows={1}
        value={text}
        placeholder={placeholder}
        title="/ for commands, @ for files, Enter sends, Shift+Enter makes a new line"
        onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
          setText(event.target.value);
          setPaletteHidden(false);
          setMentionHidden(false);
          trackCursor(event.target);
        }}
        onSelect={(event: React.FormEvent<HTMLTextAreaElement>) => {
          trackCursor(event.currentTarget);
        }}
        aria-autocomplete="list"
        onKeyDown={(event: React.KeyboardEvent<HTMLTextAreaElement>) => {
          if (mentionEntries.length > 0) {
            if (event.key === "ArrowDown") {
              event.preventDefault();
              setMentionIndex((activeMention + 1) % mentionEntries.length);
              return;
            }
            if (event.key === "ArrowUp") {
              event.preventDefault();
              setMentionIndex((activeMention - 1 + mentionEntries.length) % mentionEntries.length);
              return;
            }
            if (event.key === "Tab" || (event.key === "Enter" && !event.shiftKey)) {
              event.preventDefault();
              const entry = mentionEntries[activeMention];
              if (entry !== undefined) {
                pickMention(entry);
              }
              return;
            }
            if (event.key === "Escape") {
              event.preventDefault();
              event.stopPropagation();
              setMentionHidden(true);
              return;
            }
          }
          if (suggestions.length > 0) {
            if (event.key === "ArrowDown") {
              event.preventDefault();
              setPaletteIndex((index) => (index + 1) % suggestions.length);
              return;
            }
            if (event.key === "ArrowUp") {
              event.preventDefault();
              setPaletteIndex((index) => (index - 1 + suggestions.length) % suggestions.length);
              return;
            }
            if (event.key === "Tab" || (event.key === "Enter" && !event.shiftKey)) {
              event.preventDefault();
              if (selected === undefined) {
                return;
              }
              if (selected.terminalOnly) {
                if (event.key === "Enter" && selected.command !== null) {
                  onTerminalCommand?.(selected.command);
                }
                return;
              }
              complete(selected);
              return;
            }
            if (event.key === "Escape") {
              event.preventDefault();
              event.stopPropagation();
              setPaletteHidden(true);
              return;
            }
          }
          if (event.key === "Enter" && !event.shiftKey) {
            event.preventDefault();
            submit();
          }
        }}
        disabled={disabled}
      />
      <div className="composer__tools">
        {tools}
        <label className="composer__pick" title={approvalTooltipFor(approvalMode)} aria-label="Session approval mode">
          <span className="sr-only">Approval</span>
          <select
            value={approvalMode}
            onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
              onApprovalChange(event.target.value === "all_safe" ? "all_safe" : "ask");
            }}
            disabled={disabled}
          >
            <option value="ask">Ask</option>
            <option value="all_safe">Don&apos;t ask</option>
          </select>
        </label>
        {onEffortChange !== undefined ? (
          <label className="composer__pick" title={effortTooltip(effort ?? DEFAULT_EFFORT)} aria-label="Turn effort">
            <span className="sr-only">Effort</span>
            <select
              value={effort ?? DEFAULT_EFFORT}
              onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
                onEffortChange(readEffort(event.target.value));
              }}
              disabled={disabled}
            >
              {EFFORT_PRESETS.map((preset) => (
                <option key={preset} value={preset}>
                  {effortLabel(preset)} effort
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <span className="composer__spacer" />
        <label className="composer__pick">
          <span className="sr-only">Model</span>
          {selectedModel !== null ? (
            <span className="composer__model-status" title={`${modelDisplayName(selectedModel)} · ${modelStatusLabel(selectedModel.status)}`}>
              <span
                className={cx("status-dot", `status-dot--${modelUp ? "online" : selectedModel.status}`)}
                aria-hidden="true"
              />
              <span className={modelUp ? "sr-only" : "muted"}>{modelStatusLabel(selectedModel.status)}</span>
              {selectedModel.remote === true ? <IconCloud size={12} /> : null}
            </span>
          ) : null}
          <select
            value={model}
            onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
              setModel(event.target.value);
            }}
            disabled={disabled}
          >
            {displayModels.length === 0 ? <option value="">(no models configured)</option> : null}
            {displayModels.map((option, index) => {
              const name = safeText(option.name);
              return (
                <option key={name.length > 0 ? name : `model-${index}`} value={name}>
                  {modelDisplayName(option)}
                  {name.length > 0 && name !== modelDisplayName(option) ? ` · ${name}` : ""}
                  {option.remote === true ? " · remote" : ""}
                </option>
              );
            })}
          </select>
        </label>
        {active ? (
          <button
            type="button"
            className="composer__send composer__send--stop"
            aria-label={stopping ? "Stopping…" : "Stop"}
            title={stopping ? "Stopping…" : "Stop"}
            onClick={onStop}
            disabled={stopping}
            aria-busy={stopping}
          >
            <IconStop />
          </button>
        ) : (
          <button type="button" className="composer__send" aria-label="Send" title="Send" disabled={!canSend} onClick={submit}>
            <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <path d="M8 13V3M3.5 7.5 8 3l4.5 4.5" />
            </svg>
          </button>
        )}
      </div>
    </div>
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
  onOpenFile,
  resolveFileLinks,
  plan,
  question,
  planApproved = false,
  live,
  regenerateUnavailable = false,
  stats,
  liveCounts = null,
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
  onSend,
  onStop,
  onAnswer,
  onRegenerate,
  regenerating = false,
  onOpenTrajectory,
  commands,
  commandRuns,
  onRunCommand,
  onDismissCommandRun,
  onTerminalCommand,
  onUnknownCommand,
  onOpenChanges,
  onFocusRunning,
  hasOlder = false,
  agents = [],
  onOpenAgent,
  turnViews,
  composerDisabled,
  loadingOlder = false,
  onLoadOlder,
  now,
  draft,
  onRetry,
  draftWorkspace,
  onChangeDraftWorkspace,
  mentionWorkspace,
  listMentions,
  onOpenMention,
  flow = null,
  flowSaving = false,
  onFlowChange,
  recent = [],
  onOpenSession,
  pageUndo = null,
  undoNote = "",
  onUndo,
}: ChatViewProps): React.ReactElement {
  const scroller = React.useRef<HTMLDivElement | null>(null);
  // 0.7.1: follow new content while the reader is at the bottom; scrolling up
  // stops following and shows "Jump to latest"; sending always re-sticks.
  const stickToBottom = React.useRef(true);
  const [starter, setStarter] = React.useState<ComposerDraft>({ text: "", nonce: 0 });
  const [atBottom, setAtBottom] = React.useState(true);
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
  const turns = session !== null ? buildConversation({ session, live: liveState, turnActive, now: clock }) : [];
  // v0.8.3: the status bar under the composer.
  const storedTurns = session !== null ? safeArray(session.turns) : [];
  const status =
    session !== null && (storedTurns.length > 0 || turnActive)
      ? statusView(
          storedTurns,
          liveState !== undefined
            ? {
                trajectory: safeArray(liveState.trajectory),
                contextWindow: typeof liveState.contextWindow === "number" ? liveState.contextWindow : null,
                lastPromptTokens: typeof liveState.lastPromptTokens === "number" ? liveState.lastPromptTokens : null,
              }
            : null,
          turnActive,
        )
      : null;
  // v0.8.3: the approved plan's to-do panel, docked above the composer.
  const todo =
    liveState !== undefined && Array.isArray(liveState.planProgress)
      ? todoView(
          liveState.plan?.steps ?? [],
          liveState.planProgress,
          liveState.planEnded === true,
          clock,
          liveState.activity.map((item) => ({ id: item.id, startedAtMs: item.startedAtMs ?? null })),
        )
      : null;
  const lastTurn = turns.length > 0 ? turns[turns.length - 1] : undefined;
  const followKey = [
    turns.length,
    lastTurn?.work.rows.length ?? 0,
    lastTurn?.answerText.length ?? 0,
    lastTurn?.failureReason ?? "",
    live?.question?.question_id ?? "",
    safeArray(commandRuns).length,
  ].join("|");
  const lastTop = React.useRef(0);
  const toBottom = (): void => {
    const node = scroller.current;
    if (node !== null) {
      node.scrollTop = node.scrollHeight;
      lastTop.current = node.scrollTop;
    }
  };
  React.useEffect(() => {
    if (stickToBottom.current) {
      toBottom();
    }
  }, [followKey]);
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
  // Any change inside the log (a Work card collapsing at the end of a turn,
  // the run summary appearing, a streamed line) keeps a reader who is at the
  // bottom there; those changes do not always re-render ChatView itself.
  const hasLog = !loading && session !== null;
  React.useEffect(() => {
    const node = scroller.current;
    if (node === null || typeof MutationObserver === "undefined") {
      return undefined;
    }
    const observer = new MutationObserver(() => {
      if (stickToBottom.current) {
        toBottom();
      }
    });
    observer.observe(node, { childList: true, subtree: true, characterData: true });
    // The log gets lower when a question opens under it.
    const sizes =
      typeof ResizeObserver === "undefined"
        ? null
        : new ResizeObserver(() => {
            if (stickToBottom.current) {
              toBottom();
            }
          });
    sizes?.observe(node);
    return () => {
      observer.disconnect();
      sizes?.disconnect();
    };
  }, [hasLog]);
  // A newly opened session starts at its latest turn.
  const sessionId = session !== null ? safeText(session.id) : "";
  // The chosen model stays while a new session gets its id with the first message.
  const [chosen, setChosen] = React.useState<{ readonly model: string; readonly session: string } | null>(null);
  const carried = chosen !== null && chosen.session === DRAFT_ID && turnActive;
  const chosenModel = chosen !== null && (chosen.session === sessionId || carried) ? chosen.model : null;
  React.useEffect(() => {
    if (carried && sessionId !== DRAFT_ID) {
      setChosen((previous) => (previous === null ? null : { ...previous, session: sessionId }));
    }
  }, [carried, sessionId]);
  React.useEffect(() => {
    stickToBottom.current = true;
    setAtBottom(true);
    toBottom();
  }, [sessionId, loading]);
  const jumpToLatest = (): void => {
    stickToBottom.current = true;
    setAtBottom(true);
    toBottom();
  };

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
    return (
      <div className="chat chat--empty">
        <div className="empty-state">
          <span className="empty-state__mark" aria-hidden="true">
            <IconAssistant size={30} />
          </span>
          <h2>Pick a session, or start a new one</h2>
          <p>
            Konsolai runs locally. The sidebar lists projects and sessions; the composer below starts a turn in the
            selected session.
          </p>
          <ul className="empty-state__list">
            <li>Ask a question about the project.</li>
            <li>Request a change; a plan is shown before writes.</li>
            <li>Open Trajectory to inspect the model and tool timeline.</li>
          </ul>
        </div>
      </div>
    );
  }

  const copyValue = (value: string): void => {
    void copyText(value);
  };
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
      // The plan the open question asks about is always on the page.
      const asks = questionUsesPlan(pendingQuestion, item);
      if (!asks && !shouldRenderPlanCard(approvalMode)) {
        return;
      }
      if (planApproved && !asks) {
        leading.push(<PlanApprovedCard key={key} plan={item} />);
      } else {
        trailing.push(<PlanCard key={key} plan={item} {...(asks ? { detail: safeText(pendingQuestion?.detail) } : {})} />);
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
  const isHome = turnViews === undefined && turns.length === 0 && !hasOlder && !turnActive && pendingQuestion === null;
  const project = basename(safeText(session.cwd)) || basename(workspaceRoot);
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
      disabled={composerDisabled ?? turnActive}
      active={turnActive}
      stopping={stopping}
      approvalMode={approvalMode}
      onApprovalChange={onApprovalChange ?? (() => undefined)}
      {...(onEffortChange !== undefined ? { onEffortChange, effort: effort ?? DEFAULT_EFFORT } : {})}
      onSend={(text: string, model: string) => {
        jumpToLatest();
        onSend(text, model);
      }}
      onStop={onStop}
      placeholder={isHome ? "What are we fixing today?" : "Ask a follow-up"}
      chosen={chosenModel}
      onChoose={(model: string) => {
        setChosen({ model, session: sessionId });
      }}
      starter={starter}
      tools={
        <>
          {isHome && draftWorkspace !== undefined ? (
            <button
              type="button"
              className="composer__folder"
              title={draftWorkspace.path}
              aria-label={`New session in ${draftWorkspace.name}, ${draftWorkspace.path}. Change the folder`}
              disabled={onChangeDraftWorkspace === undefined}
              onClick={onChangeDraftWorkspace}
            >
              <IconFolder size={15} /> <span>{draftWorkspace.name}</span>
            </button>
          ) : null}
          {onFlowChange !== undefined && turnViews === undefined ? <FlowButton flow={flow} saving={flowSaving} noSandbox={sandbox.trim().length > 0} onChange={onFlowChange} /> : null}
        </>
      }
      {...(draft !== undefined ? { draft } : {})}
      {...(mentionWorkspace !== undefined ? { mentionWorkspace } : {})}
      {...(listMentions !== undefined ? { listMentions } : {})}
      {...(onOpenMention !== undefined ? { onOpenMention } : {})}
      {...(commands !== undefined ? { commands } : {})}
      {...(onRunCommand !== undefined ? { onRunCommand } : {})}
      {...(onTerminalCommand !== undefined ? { onTerminalCommand } : {})}
      {...(onUnknownCommand !== undefined ? { onUnknownCommand } : {})}
    />
  );
  const footer = (
    <StatsFooter stats={stats} session={session} history={history} sandbox={sandbox} outcome={outcome} turnActive={turnActive} liveCounts={liveCounts} />
  );

  if (isHome) {
    return (
      <div className="chat-column chat-column--home">
        <Home
          composer={composer}
          chooser={null}
          flow={flow}
          sandboxText={sandbox}
          recent={recent}
          onStarter={(text: string) => {
            setStarter((previous) => ({ text, nonce: previous.nonce + 1 }));
          }}
          onOpenSession={onOpenSession ?? (() => undefined)}
          notes={safeArray(commandRuns).length > 0 || otherNotices.length > 0 ? <div>{extras}</div> : null}
        />
        <div className="chat-foot">{footer}</div>
      </div>
    );
  }

  return (
    <div className={cx("chat-column", pendingQuestion !== null && "chat-column--asking")}>
      <div
        className="chat"
        ref={scroller}
        role="log"
        aria-live="polite"
        aria-label="Conversation"
        onScroll={(event: { readonly currentTarget: HTMLDivElement }) => {
          const node = event.currentTarget;
          const bottom =
            shouldStickToBottom(node.scrollTop, node.clientHeight, node.scrollHeight) ||
            // Not the reader: a card opened under the log before this event came.
            (stickToBottom.current && node.scrollTop >= lastTop.current);
          if (bottom && stickToBottom.current) {
            toBottom();
          }
          lastTop.current = node.scrollTop;
          stickToBottom.current = bottom;
          setAtBottom(bottom);
        }}
      >
        {turnViews === undefined && hasOlder && onLoadOlder !== undefined ? (
          <div className="chat__older">
            <button type="button" className="button button--ghost button--small" onClick={onLoadOlder} disabled={loadingOlder} aria-busy={loadingOlder}>
              {loadingOlder ? "Loading older messages…" : "Load older messages"}
            </button>
          </div>
        ) : null}
        {turnViews !== undefined
          ? turnViews.map((props) => <TurnView key={props.turn.key} {...props} />)
          : turns.map((turn, index) => (
          <TurnView
            key={turn.key}
            // While a question waits the answer is complete.
            turn={asking && turn.streaming ? { ...turn, streaming: false } : turn}
            index={index}
            clock={clock}
            agents={agents}
            hasOlder={hasOlder}
            approvalMode={approvalMode}
            regenerating={regenerating}
            regenerateUnavailable={regenerateUnavailable}
            onRegenerate={onRegenerate}
            copyValue={copyValue}
            onOpenTrajectory={onOpenTrajectory}
            liveTurnCards={liveTurnCards}
            storedLeading={storedLeading}
            workNotes={workNotes}
            linkProps={linkProps}
            {...(onOpenAgent !== undefined ? { onOpenAgent } : {})}
            {...(onRetry !== undefined ? { onRetry } : {})}
            {...(onOpenMention !== undefined ? { onOpenMention } : {})}
            {...(onOpenFile !== undefined ? { onOpenFile } : {})}
            folder={safeText(session.folder)}
            {...(onFocusRunning !== undefined ? { onFocusRunning } : {})}
            {...(onOpenChanges !== undefined ? { onOpenChanges } : {})}
            end={
              turn.running
                ? null
                : turnEnd({
                    flow: turn.flow,
                    kept: turn.last ? (live?.kept ?? null) : null,
                    decision: turn.last ? (live?.review?.decision ?? null) : null,
                    pageUndo: turn.last ? pageUndo : null,
                    changes: turn.files.length,
                    project,
                  })
            }
            {...(turn.last && undoNote.length > 0 ? { undoNote } : {})}
            {...(turn.last && !turnActive
              ? {
                  onCommit: () => {
                    onSend("commit these changes", chosenModel ?? safeText(bootstrap.models[0]?.name));
                  },
                  ...(onUndo !== undefined ? { onUndo } : {}),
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
      {!atBottom ? (
        <button type="button" className="chat__jump" onClick={jumpToLatest}>
          <IconChevron className="chevron chevron--open" /> Jump to latest
        </button>
      ) : null}
      {todo !== null ? (
        <TodoPanel view={todo} now={clock} activity={liveState !== undefined && liveState.turn !== null ? activityLine(todo, liveState.activity) : null} />
      ) : null}
      {pendingQuestion !== null ? (
        <div className="ask-dock" ref={askDock} tabIndex={-1}>
          <QuestionCard key={pendingQuestion.question_id} question={pendingQuestion} plan={plan} answering={answering} onAnswer={onAnswer} onCancel={onStop} />
        </div>
      ) : null}
      {/* The box stays mounted, so a draft in it is not lost. */}
      <div className="composer-dock" ref={composerDock} hidden={asking && turnActive}>
        {composer}
      </div>
      <p className="sr-only" role="status">
        {pendingQuestion !== null ? waitingText(pendingQuestion) : ""}
      </p>
      <div className="chat-foot">
        {status !== null ? <StatusBar view={status} {...(onEffortChange !== undefined ? { effort: effort ?? DEFAULT_EFFORT } : {})} /> : null}
        {footer}
      </div>
    </div>
  );
}
