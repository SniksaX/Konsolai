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
import { cx, formatTokens, humanKind, modelDisplayName, modelStatusLabel, statsSummary } from "../format";
import { createLiveState, planPreviewAddsDetail, readPlan, readQuestionLoose, sanitizeReason, turnOutcomeLabel } from "../live";
import type { LiveActivity as ReducerActivity } from "../live";
import { CLARIFY_TEXT_MAX, clarifyKeyAction, clarifyOptions, clarifyText } from "../clarify";
import { approvalTooltipFor, shouldRenderAnsweredQuestion, shouldRenderPlanCard, shouldRenderQuestion } from "../approval";
import { shouldStickToBottom } from "../layout";
import type { TurnSummary } from "../turnSummary";
import type { LiveState } from "../live";
import { orderLiveChat } from "../chatOrder";
import { plainText } from "../markdown";
import type { FileLinkResolver } from "../markdown";
import type { AnswerFooterFacts, TurnAnswerView, WorkRow } from "../answerView";
import { buildConversation } from "../conversation";
import type { StoredClarify, StoredPlan } from "../conversation";
import { FILE_GROUP_THRESHOLD, groupSummaryFiles } from "../workSummary";
import type { SummaryCommand, SummaryFile } from "../workSummary";
import { applyMention, mentionAt, mentionFiles, mentionSegments, readMentions } from "../mention";
import type { MentionEntry, MentionList, MentionToken } from "../mention";
import "../styles.css";
import { CodeBlock, CopyButton, MarkdownBlock } from "./CodeBlock";
import { CommandResults } from "./CommandResultView";
import { CollapsibleText } from "./CollapsibleText";
import { DiffBlock } from "./DiffBlock";
import { ToolResult } from "./ToolResult";
import { TodoPanel } from "./TodoPanel";
import { StatusBar } from "./StatusBar";
import { statusView } from "../status";
import { DEFAULT_EFFORT, EFFORT_PRESETS, effortLabel, effortTooltip, readEffort } from "../effort";
import type { EffortPreset } from "../effort";
import { activityLine, todoView } from "../todo";
import { filterWorkRows, firstFailedRow, groupWorkRows, isWorkGroup, nextNavIndex, rateLimitSummary, rowDomId, rowFailed, rowKey, thinkingHeadline } from "../transcript";
import type { WorkRowGroup } from "../transcript";
import { rateLimitSpanText } from "../trajectory";
import { agentChatRow } from "../agents";
import type { LiveAgent } from "../agents";
import { AgentChatLine } from "./AgentsSection";
import { formatDurationShort } from "../answerView";
import {
  IconAssistant,
  IconChevron,
  IconClock,
  IconCloud,
  IconCopy,
  IconFile,
  IconFolder,
  IconInfo,
  IconRegenerate,
  IconRoute,
  IconSearch,
  IconSend,
  IconStop,
  IconTool,
  IconUser,
  IconWarning,
} from "../icons";

/** The reducer's activity row (one per tool call). */
export type LiveActivity = ReducerActivity;

export interface AnsweredQuestionView {
  readonly question: Question;
  readonly label: string;
}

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

function PlanCard({ plan }: { readonly plan: PlanData }): React.ReactElement {
  const safe = readPlan(plan);
  if (safe === null) {
    return (
      <section className="card card--plan" aria-label="Proposed plan">
        <header className="card__header">
          <span className="tag tag--plan">plan</span>
          <h2>Proposed plan</h2>
        </header>
        <p className="muted">The plan details could not be read from this event.</p>
      </section>
    );
  }
  const steps = safeArray(safe.steps);
  const files = safeArray(safe.files);
  const commands = safeArray(safe.commands);
  const mcpTools = safeArray(safe.mcp_tools);
  const absolutePaths = safeArray(safe.absolute_paths);
  const preview = safeText(safe.preview);
  return (
    <section className="card card--plan" aria-label="Proposed plan">
      <header className="card__header">
        <span className="tag tag--plan">plan</span>
        <h2>{safeText(safe.summary) || "Proposed plan"}</h2>
      </header>
      {preview.length > 0 && planPreviewAddsDetail(preview, safe) ? <p className="card__preview">{preview}</p> : null}
      <div className="plan-grid">
        {steps.length > 0 ? (
          <div className="plan-column">
            <h3>Steps</h3>
            <ol className="plan-steps">
              {steps.map((step, index) => (
                <li key={`${index}-${step}`}>{step}</li>
              ))}
            </ol>
          </div>
        ) : null}
        {files.length > 0 ? (
          <div className="plan-column">
            <h3>Files</h3>
            <ul className="plan-list">
              {files.map((file) => (
                <li key={file}>
                  <IconFile />
                  <code>{file}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {commands.length > 0 ? (
          <div className="plan-column">
            <h3>Commands</h3>
            <ul className="plan-list">
              {commands.map((command) => (
                <li key={command}>
                  <IconTool />
                  <code>{command}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {mcpTools.length > 0 ? (
          <div className="plan-column">
            <h3>MCP tools</h3>
            <ul className="plan-list">
              {mcpTools.map((tool) => (
                <li key={tool}>
                  <IconTool />
                  <code>{tool}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {absolutePaths.length > 0 ? (
          <div className="plan-column plan-column--wide">
            <h3>Named write roots</h3>
            <ul className="plan-list">
              {absolutePaths.map((item) => (
                <li key={item}>
                  <IconFile />
                  <code>{item}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>
    </section>
  );
}

const QUESTION_TAG: Record<string, string> = {
  plan_approval: "Plan approval",
  confirm_action: "Confirm action",
  outside_plan: "Outside the plan",
  remote_confirm: "Remote model",
  mcp_private: "Private MCP server",
  set_confirm: "Change a setting",
  index_confirm: "Index the project",
  run_confirm: "Run a command",
  undo_confirm: "Undo file changes",
  sensitive_write: "Code-running write",
  run_written_file: "Run a written file",
};

// A plan_approval question shows the plan grid only when it approves THIS
// plan: the core prefixes "plan: " in some places, so the title and the plan
// summary match exactly or one ends with the other. Any other plan_approval
// question (a second write confirmation) keeps its own title and detail.
function planCoversQuestion(question: Question, plan: PlanData): boolean {
  const title = question.title.trim();
  const summary = plan.summary.trim();
  if (title.length === 0 || summary.length === 0) {
    return false;
  }
  return title === summary || title.endsWith(summary) || summary.endsWith(title);
}

function numberedPreview(detail: string): string {
  const width = String(detail.split("\n").length).length;
  return detail
    .split("\n")
    .map((line, index) => `${String(index + 1).padStart(width, " ")}  ${line}`)
    .join("\n");
}

function whatLeaves(kind: Question["kind"], subject: string): readonly string[] {
  if (kind === "remote_confirm") {
    return [
      `Your prompts, project context and file contents go to ${subject}.`,
      "The model's answer comes back from that host.",
      "Nothing is sent until you approve this question.",
    ];
  }
  if (kind === "mcp_private") {
    return [
      `Tool results from the private MCP server ${subject} go to the remote model.`,
      "The tool arguments and the server command line are not shown to it.",
      "Nothing is sent until you approve this question.",
    ];
  }
  return [];
}

const LOCAL_SERVICE_ADDRESS = /(127\.0\.0\.1|localhost|\[::1\])/i;

/**
 * WEB-32c: the local-service hint reuses the remote_confirm backend kind. It is
 * told apart by its loopback address or its three continue/start/stop choices,
 * so it never wears the remote-model/host-upload framing while a real remote
 * model confirmation keeps it.
 */
function isLocalServiceQuestion(question: {
  readonly kind: string;
  readonly title: string;
  readonly detail: string;
  readonly choices: readonly { readonly label: string }[];
}): boolean {
  if (question.kind !== "remote_confirm") {
    return false;
  }
  const labels = question.choices.map((choice) => choice.label.toLowerCase());
  if (labels.some((label) => label.includes("continue without this check") || label.includes("start it and retry"))) {
    return true;
  }
  return LOCAL_SERVICE_ADDRESS.test(`${question.title}\n${question.detail}`);
}

// A plan_approval question already renders the plan grid; the standalone plan
// card would show the same plan twice.
function questionUsesPlan(question: Question | null, plan: PlanData | null): boolean {
  if (question === null || plan === null || question.kind !== "plan_approval") {
    return false;
  }
  const safePlan = readPlan(plan);
  return safePlan !== null && planCoversQuestion(readQuestionLoose(question), safePlan);
}

// isTypingTarget reports a key pressed inside a text field, which the clarify
// card's shortcuts must never take over (the composer included).
function isTypingTarget(target: EventTarget | null): boolean {
  if (target === null || typeof target !== "object") {
    return false;
  }
  const element = target as { tagName?: unknown; isContentEditable?: unknown };
  const tag = typeof element.tagName === "string" ? element.tagName.toLowerCase() : "";
  return tag === "input" || tag === "textarea" || tag === "select" || element.isContentEditable === true;
}

/**
 * v0.8.2: the clarifying question, inline in the chat with the REPL's keys:
 * 1 to 3 pick an option, 4 types something else, s skips, c cancels the turn
 * (the Stop path). It renders the same from a live frame or from the pending
 * question of a reopened tab.
 */
export function ClarifyCard({
  question,
  answering,
  onAnswer,
  onCancel,
  initialTyping = false,
}: {
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: (decision: Decision, text?: string) => void;
  readonly onCancel: () => void;
  readonly initialTyping?: boolean;
}): React.ReactElement {
  const safe = readQuestionLoose(question);
  const title = safeText(safe.title).trim();
  const options = clarifyOptions(question);
  const [typing, setTyping] = React.useState(initialTyping);
  const [draft, setDraft] = React.useState("");
  const input = React.useRef<HTMLInputElement | null>(null);
  const typed = clarifyText(draft);

  React.useEffect(() => {
    if (typing) {
      input.current?.focus();
    }
  }, [typing]);

  React.useEffect(() => {
    if (answering) {
      return undefined;
    }
    const onKeyDown = (event: KeyboardEvent): void => {
      const action = clarifyKeyAction(
        event.key,
        isTypingTarget(event.target),
        event.ctrlKey || event.metaKey || event.altKey,
      );
      if (action === null) {
        return;
      }
      event.preventDefault();
      if (action.kind === "option") {
        onAnswer(action.decision);
      } else if (action.kind === "type") {
        setTyping(true);
      } else if (action.kind === "skip") {
        onAnswer("skip");
      } else {
        onCancel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [answering, onAnswer, onCancel]);

  const submitTyped = (): void => {
    if (typed !== null && !answering) {
      onAnswer("option_4", typed);
    }
  };

  return (
    <section className="card card--question card--pending card--clarify" role="group" aria-label="Clarifying question" aria-busy={answering}>
      <p className="card__waiting" role="status">
        <span className="card__waiting-dot" aria-hidden="true" /> Waiting for your answer
      </p>
      <header className="card__header">
        <span className="tag tag--ask">Clarifying question</span>
        <h2>{title.length > 0 ? title : "Which do you mean?"}</h2>
      </header>
      <ol className="clarify-options">
        {options.map((option, index) => (
          <li key={`${index}-${option}`}>
            <button
              type="button"
              className="clarify-option"
              disabled={answering}
              onClick={() => {
                onAnswer(`option_${index + 1}` as Decision);
              }}
            >
              <kbd className="clarify-key">{index + 1}</kbd>
              <span>{option}</span>
            </button>
          </li>
        ))}
        <li>
          {typing ? (
            <form
              className="clarify-other"
              onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
                event.preventDefault();
                submitTyped();
              }}
            >
              <kbd className="clarify-key">4</kbd>
              <input
                ref={input}
                className="clarify-other__input"
                type="text"
                aria-label="Something else"
                placeholder="Something else…"
                maxLength={CLARIFY_TEXT_MAX}
                value={draft}
                disabled={answering}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                  setDraft(event.target.value);
                }}
                onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
                  if (event.key === "Escape") {
                    event.preventDefault();
                    setTyping(false);
                  }
                }}
              />
              <button type="submit" className="button button--primary" disabled={answering || typed === null}>
                {answering ? "Sending…" : "Send"}
              </button>
            </form>
          ) : (
            <button
              type="button"
              className="clarify-option"
              disabled={answering}
              onClick={() => {
                setTyping(true);
              }}
            >
              <kbd className="clarify-key">4</kbd>
              <span>Something else</span>
            </button>
          )}
        </li>
      </ol>
      <div className="question-actions">
        <button
          type="button"
          className="button button--outline"
          disabled={answering}
          onClick={() => {
            onAnswer("skip");
          }}
        >
          <kbd className="clarify-key">s</kbd> Skip
        </button>
        <button type="button" className="button button--ghost" disabled={answering} onClick={onCancel}>
          <kbd className="clarify-key">c</kbd> Cancel
        </button>
      </div>
    </section>
  );
}

function QuestionCard({
  question,
  plan,
  answering,
  onAnswer,
  onCancel,
}: {
  readonly question: Question;
  readonly plan: PlanData | null;
  readonly answering: boolean;
  readonly onAnswer: (decision: Decision, text?: string) => void;
  readonly onCancel: () => void;
}): React.ReactElement {
  if (question.kind === "clarify") {
    return <ClarifyCard question={question} answering={answering} onAnswer={onAnswer} onCancel={onCancel} />;
  }
  // Defensive read: a malformed or unknown-kind question still renders a
  // generic card with a heading and its offered choices instead of throwing.
  const safe = readQuestionLoose(question);
  const kind = safe.kind;
  const title = safeText(safe.title).trim();
  const detail = safeText(safe.detail);
  const choices = safeArray(safe.choices).filter(
    (choice) => choice !== null && typeof choice === "object" && safeText(choice.label).length > 0,
  );
  const localService = isLocalServiceQuestion({ kind, title, detail, choices });
  const neverAuto = kind === "sensitive_write" || kind === "run_written_file";
  const tag = localService
    ? "Local service"
    : (QUESTION_TAG[kind] ?? (safeText(kind).length > 0 ? humanKind(kind) : "Question"));
  const leaves = localService ? [] : whatLeaves(kind, detail);
  const heading = localService ? "Local service unreachable" : title.length > 0 ? title : "Confirmation required";
  const safePlan = readPlan(plan);
  const matchedPlan =
    kind === "plan_approval" && safePlan !== null && planCoversQuestion(safe, safePlan) ? safePlan : null;
  const numbered = kind === "sensitive_write";
  return (
    <section className="card card--question card--pending" role="group" aria-label={tag} aria-busy={answering}>
      <p className="card__waiting" role="status">
        <span className="card__waiting-dot" aria-hidden="true" /> Waiting for your answer
      </p>
      <header className="card__header">
        <span className="tag tag--ask">{tag}</span>
        <h2>{matchedPlan !== null ? safeText(matchedPlan.summary) : heading}</h2>
        {safeText(safe.default).length > 0 ? <span className="card__default muted">default: {safeText(safe.default)}</span> : null}
      </header>
      {matchedPlan !== null ? (
        <div className="plan-grid">
          {safeArray(matchedPlan.steps).length > 0 ? (
            <div className="plan-column">
              <h3>Steps</h3>
              <ol className="plan-steps">
                {safeArray(matchedPlan.steps).map((step, index) => (
                  <li key={`${index}-${step}`}>{step}</li>
                ))}
              </ol>
            </div>
          ) : null}
          {safeArray(matchedPlan.files).length > 0 ? (
            <div className="plan-column">
              <h3>Files</h3>
              <ul className="plan-list">
                {safeArray(matchedPlan.files).map((file) => (
                  <li key={file}>
                    <IconFile />
                    <code>{file}</code>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {safeArray(matchedPlan.commands).length > 0 ? (
            <div className="plan-column">
              <h3>Commands</h3>
              <ul className="plan-list">
                {safeArray(matchedPlan.commands).map((command) => (
                  <li key={command}>
                    <IconTool />
                    <code>{command}</code>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {safeArray(matchedPlan.mcp_tools).length > 0 ? (
            <div className="plan-column">
              <h3>MCP tools</h3>
              <ul className="plan-list">
                {safeArray(matchedPlan.mcp_tools).map((tool) => (
                  <li key={tool}>
                    <IconTool />
                    <code>{tool}</code>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      ) : null}
      {leaves.length > 0 ? (
        <div className="question-leaves">
          <h3>What leaves this machine</h3>
          <ul>
            {leaves.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
        </div>
      ) : null}
      {detail.length > 0 && (matchedPlan === null || planPreviewAddsDetail(detail, matchedPlan)) ? (
        <div className="question-preview">
          <span className="question-preview__label muted">{numbered ? "preview (numbered)" : "preview"}</span>
          <CollapsibleText text={numbered ? numberedPreview(detail) : detail} label="preview" bodyClassName="card__detail card__detail--scroll" maxLines={40} maxChars={16000} />
        </div>
      ) : null}
      {localService ? (
        <p className="card__note">
          <IconInfo /> This is a service running on this machine; no project data leaves it.
        </p>
      ) : null}
      {kind === "outside_plan" ? (
        <p className="card__note">
          <IconWarning /> This call is outside the approved plan and will ask again.
        </p>
      ) : null}
      {neverAuto ? (
        <p className="card__note">
          <IconWarning /> This question is never answered automatically, even with approve-all.
        </p>
      ) : null}
      <div className="question-actions">
        {choices.length === 0 ? (
          <p className="muted">No choices were offered by the core.</p>
        ) : (
          choices.map((choice, index) => (
            <button
              key={`${safeText(choice.decision)}-${safeText(choice.label)}`}
              type="button"
              className={cx(
                "button",
                // 0.7.1 A19: one primary action; the other approvals are
                // outlined so nothing looks already chosen.
                choice.decision === "reject" || choice.decision === "quit" || choice.decision === "no"
                  ? "button--ghost"
                  : index === choices.findIndex((other) => other.decision !== "reject" && other.decision !== "quit" && other.decision !== "no")
                    ? "button--primary"
                    : "button--outline",
              )}
              disabled={answering}
              aria-busy={answering}
              onClick={() => {
                onAnswer(choice.decision);
              }}
            >
              {answering ? "Sending…" : safeText(choice.label)}
            </button>
          ))
        )}
      </div>
    </section>
  );
}

function PlanApprovedCard({ plan }: { readonly plan: PlanData }): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const safe = readPlan(plan);
  const files = safeArray(safe?.files).length;
  const commands = safeArray(safe?.commands).length;
  const steps = safeArray(safe?.steps).length;
  const parts = [
    `${files} file${files === 1 ? "" : "s"}`,
    `${commands} command${commands === 1 ? "" : "s"}`,
    ...(steps > 0 ? [`${steps} step${steps === 1 ? "" : "s"}`] : []),
  ];
  return (
    <section className="card card--plan-approved" aria-label="Approved plan">
      <button
        type="button"
        className="plan-approved__summary"
        aria-expanded={open}
        onClick={() => {
          setOpen((value) => !value);
        }}
      >
        <span className="tag tag--ok">plan approved</span>
        <span className="plan-approved__text">Plan approved · {parts.join(" · ")}</span>
        <span className="plan-approved__toggle">{open ? "Hide" : "Show"}</span>
      </button>
      {open ? <PlanCard plan={plan} /> : null}
    </section>
  );
}

function AnsweredQuestionCard({ item }: { readonly item: AnsweredQuestionView }): React.ReactElement {
  const safe = readQuestionLoose(item?.question);
  const tag = QUESTION_TAG[safe.kind] ?? (safeText(safe.kind).length > 0 ? humanKind(safe.kind) : "Question");
  // 0.7.1 A19: an answered question collapses to one muted line.
  return (
    <p className="answered-line" aria-label={`Answered: ${tag}`}>
      <span className="answered-line__tag">{tag}</span>
      <span className="answered-line__title">{safeText(safe.title)}</span>
      <span className="answered-line__answer">You answered: {safeText(item?.label) || "answered"}</span>
    </p>
  );
}

function renderLiveAnswer(text: string): React.ReactNode[] {
  const parts = text.split("```");
  const nodes: React.ReactNode[] = [];
  parts.forEach((part, index) => {
    if (index % 2 === 1) {
      const newline = part.indexOf("\n");
      const language = newline >= 0 ? part.slice(0, newline).trim() : "";
      const code = newline >= 0 ? part.slice(newline + 1) : part;
      nodes.push(
        <CodeBlock key={`code-${index}`} language={language} text={code.replace(/\n$/, "")} />,
      );
      return;
    }
    for (const paragraph of part.split(/\n{2,}/).filter((value) => value.trim().length > 0)) {
      nodes.push(<p key={`text-${index}-${paragraph.length}-${nodes.length}`}>{paragraph}</p>);
    }
  });
  return nodes;
}

function AnswerPanel({
  text,
  html,
  streaming,
  workspaceRoot = "",
  onOpenFile,
  resolveFileLinks,
}: {
  readonly text: string;
  readonly html: string | null;
  readonly streaming: boolean;
  readonly onCopy: (value: string) => void;
  readonly onRegenerate: () => void;
  /** R2: a regenerate request/dialog is in flight. */
  readonly regenerating?: boolean;
  /** R2: disabled while the session already has a running turn. */
  readonly turnActive?: boolean;
  /** F3: the server does not offer regenerate. */
  readonly regenerateUnavailable?: boolean;
  readonly workspaceRoot?: string;
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  readonly resolveFileLinks?: FileLinkResolver;
  readonly onOpenTrajectory: () => void;
}): React.ReactElement {
  const safeHtml = safeText(html);
  const safeAnswerText = safeText(text);
  // Every code block gets its own Copy button; the fallback is the whole answer.
  return (
    <section className={cx("answer", streaming && "answer--streaming")} aria-label="Answer">
      <div className="answer__body">
        {safeHtml.length > 0 ? (
          // The server sanitizes this HTML: goldmark with raw HTML and unsafe
          // links disabled. MarkdownBlock lifts fenced code blocks into
          // CodeBlock components with Copy buttons and language labels.
          <MarkdownBlock
            html={safeHtml}
            {...(workspaceRoot.length > 0 ? { workspaceRoot } : {})}
            {...(onOpenFile !== undefined ? { onOpenFile } : {})}
            {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
          />
        ) : (
          renderLiveAnswer(safeAnswerText)
        )}
      </div>
      {streaming ? (
        <p className="answer__streaming" role="status">
          streaming…
        </p>
      ) : null}
    </section>
  );
}


/** answerHtmlFromMarkdown renders agent-owned plain markdown (final summary,
 *  generated answer, warning text) as the same sanitised HTML shape the lead
 *  Answer panel consumes: escaped text, paragraphs, fenced code blocks, inline
 *  code and bold. Lead answers keep their server markdown HTML unchanged. */
export function answerHtmlFromMarkdown(text: unknown): string {
  const value = typeof text === "string" ? text : "";
  if (value.trim().length === 0) {
    return "";
  }
  const escape = (part: string): string =>
    part.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const inline = (part: string): string =>
    escape(part)
      .replace(/`([^`]+)`/g, "<code>$1</code>")
      .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
      .replace(/\n/g, "<br/>");
  const blocks = value.split("```");
  const out: string[] = [];
  blocks.forEach((block, index) => {
    if (index % 2 === 1) {
      const newline = block.indexOf("\n");
      const language = newline >= 0 ? block.slice(0, newline).trim() : "";
      const code = newline >= 0 ? block.slice(newline + 1) : block;
      const languageClass = language.length > 0 ? ` class="language-${escape(language)}"` : "";
      out.push(`<pre><code${languageClass}>${escape(code.replace(/\n$/, ""))}</code></pre>`);
      return;
    }
    for (const paragraph of block.split(/\n{2,}/)) {
      const trimmed = paragraph.trim();
      if (trimmed.length === 0) {
        continue;
      }
      out.push(`<p>${inline(trimmed)}</p>`);
    }
  });
  return out.join("");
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
  outcome,
  turnActive,
  liveCounts,
}: {
  readonly stats: TurnStats | null;
  readonly session: SessionDetail | null;
  readonly history: HistoryMode;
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
        {history === "not-saved" ? <span className="badge badge--warn">history not saved</span> : null}
      </span>
    </footer>
  );
}


function chipLabel(chip: TurnAnswerView["header"]["chip"]): string {
  return chip === "ok" ? "done" : chip === "warnings" ? "done with warnings" : chip;
}

type OpenFile = (path: string, lineStart: number | null, lineEnd: number | null) => void;

function WorkRowLine({
  row,
  now,
  onOpenFile,
  onFocusRunning,
}: {
  readonly row: WorkRow;
  /** v0.8.3: the clock for a running row's live timer. */
  readonly now?: number;
  readonly onOpenFile?: OpenFile;
  readonly onFocusRunning?: () => void;
}): React.ReactElement {
  const failed = rowFailed(row);
  // v0.8.3: an error opens itself, also when the row fails while shown.
  const [expanded, setExpanded] = React.useState(failed);
  const wasFailed = React.useRef(failed);
  React.useEffect(() => {
    if (failed && !wasFailed.current) {
      setExpanded(true);
    }
    wasFailed.current = failed;
  }, [failed]);
  if (row.narration === true) {
    return (
      <li>
        <p className="work-row work-row--narration">{row.target}</p>
      </li>
    );
  }
  const hasDiff = typeof row.diff === "string" && row.diff.length > 0;
  const expandable = row.detail.length > 0 || hasDiff;
  const toggle = (): void => {
    if (expandable) {
      setExpanded((value) => !value);
    }
  };
  const command = row.kind === "run";
  const linked = row.filePath !== undefined && row.filePath.length > 0 && onOpenFile !== undefined;
  const className = cx("work-row", `work-row--${row.kind}`, `work-row--${row.status}`);
  const target = linked ? (
    <button
      type="button"
      className="work-row__link"
      title={`Open ${row.filePath}`}
      onClick={(event: { stopPropagation: () => void }) => {
        event.stopPropagation();
        onOpenFile?.(row.filePath ?? "", row.lineStart ?? null, row.lineEnd ?? null);
      }}
    >
      {row.target}
    </button>
  ) : command ? (
    <code className="work-row__command">
      <span className="work-row__target">{row.target}</span>
    </code>
  ) : (
    <span className="work-row__target">{row.target}</span>
  );
  const elapsed =
    row.running && typeof row.startedAtMs === "number" && typeof now === "number" && Number.isFinite(now)
      ? formatDurationShort(Math.max(0, now - row.startedAtMs))
      : "";
  const facts = (
    <>
      {row.added !== undefined ? <span className="work-row__added">+{row.added}</span> : null}
      {row.removed !== undefined ? <span className="work-row__removed">−{row.removed}</span> : null}
      {row.meta !== undefined ? <span className="work-row__meta">{row.meta}</span> : null}
      {(row.status === "blocked" || row.status === "denied" || (row.status === "error" && row.exitCode === undefined)) &&
      row.reason !== undefined &&
      row.reason.length > 0 ? (
        <span className="work-row__reason">{row.reason}</span>
      ) : null}
      {elapsed.length > 0 ? <span className="work-row__timer">{elapsed}</span> : null}
      {row.chip !== undefined ? (
        <span className={cx("work-row__chip", `work-row__chip--${row.status}`)} title={row.reason}>
          {row.chip}
        </span>
      ) : row.status === "running" ? (
        <span className="work-row__spinner" aria-label="running" />
      ) : row.status !== "ok" ? (
        <span className={cx("work-row__chip", `work-row__chip--${row.status}`)}>{row.status}</span>
      ) : null}
    </>
  );
  return (
    <li>
      <div
        className={className}
        id={rowDomId(rowKey(row))}
        data-row-nav=""
        tabIndex={0}
        onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
          if (event.key === "Enter" && event.target === event.currentTarget) {
            event.preventDefault();
            toggle();
          }
        }}
      >
        {expandable ? (
          <button
            type="button"
            className="work-row__toggle"
            aria-expanded={expanded}
            aria-label={expanded ? `Hide the output of ${row.target}` : `Show the output of ${row.target}`}
            onClick={toggle}
          >
            <IconChevron className={cx("chevron", expanded && "chevron--open")} />
          </button>
        ) : (
          <span className="work-row__toggle work-row__toggle--empty" aria-hidden="true" />
        )}
        {command ? <span className={cx("work-row__dot", `work-row__dot--${row.status}`)} aria-hidden="true" /> : null}
        {command && row.cwd !== undefined && row.cwd.length > 0 ? (
          <span className="work-row__cwd" title={`Ran in ${row.cwd}`}>
            <IconFolder size={11} /> {row.cwd}
          </span>
        ) : null}
        {row.description !== undefined ? (
          // v0.8.3: the model's description reads first; the target stays as
          // a muted hint (and the file link).
          <span className="work-row__desc" title={`${row.verb} ${row.target}`}>
            {row.description}
          </span>
        ) : row.running && onFocusRunning !== undefined ? (
          <button type="button" className="work-row__verb work-row__verb--button" onClick={onFocusRunning} aria-label="Show the running action">
            {row.verb}
          </button>
        ) : (
          <span className="work-row__verb">{row.verb}</span>
        )}
        {target}
        {command && row.command.length > 0 ? <CopyButton text={row.command} label="Copy command" /> : null}
        {facts}
      </div>
      {expanded && row.detail.length > 0 ? (
        row.mcp === true ? (
          <ToolResult text={row.detail} bodyClassName="work-row__detail" />
        ) : (
          <CollapsibleText text={row.detail} label="lines" bodyClassName="work-row__detail" maxLines={40} maxChars={16000} />
        )
      ) : null}
      {expanded && hasDiff ? (
        <div className="work-row__diff">
          <DiffBlock diff={row.diff ?? ""} path={row.filePath ?? row.target} truncated={row.diffTruncated === true} />
        </div>
      ) : null}
    </li>
  );
}

/** WorkGroupLine is a run of same-kind rows ("Read 4 files"), opened to show each. */
function WorkGroupLine({
  group,
  now,
  onOpenFile,
}: {
  readonly group: WorkRowGroup;
  readonly now?: number;
  readonly onOpenFile?: OpenFile;
}): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const toggle = (): void => {
    setOpen((value) => !value);
  };
  return (
    <li className="work-group">
      <div
        className={cx("work-row", "work-row--group", `work-row--${group.kind}`)}
        id={rowDomId(group.id)}
        data-row-nav=""
        tabIndex={0}
        onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
          if (event.key === "Enter" && event.target === event.currentTarget) {
            event.preventDefault();
            toggle();
          }
        }}
      >
        <button type="button" className="work-row__toggle" aria-expanded={open} aria-label={open ? `Hide: ${group.label}` : `Show: ${group.label}`} onClick={toggle}>
          <IconChevron className={cx("chevron", open && "chevron--open")} />
        </button>
        <span className="work-row__verb work-group__label">{group.label}</span>
        <span className="work-row__target work-group__names">{group.rows.map((row) => row.target).join(", ")}</span>
      </div>
      {open ? (
        <ul className="work-group__rows">
          {group.rows.map((row) => (
            <WorkRowLine key={row.id} row={row} {...(now !== undefined ? { now } : {})} {...(onOpenFile !== undefined ? { onOpenFile } : {})} />
          ))}
        </ul>
      ) : null}
    </li>
  );
}

/** ThinkingBlock is the live reasoning, collapsed, its first line in the header. */
function ThinkingBlock({ text }: { readonly text: string }): React.ReactElement | null {
  const [open, setOpen] = React.useState(false);
  if (text.trim().length === 0) {
    return null;
  }
  return (
    <div className="thinking">
      <button
        type="button"
        className="thinking__head"
        aria-expanded={open}
        onClick={() => {
          setOpen((value) => !value);
        }}
      >
        <IconChevron className={cx("chevron", open && "chevron--open")} />
        <span className="thinking__label">Thinking</span>
        <span className="thinking__line">{thinkingHeadline(text)}</span>
      </button>
      {open ? <CollapsibleText text={text} label="thinking" bodyClassName="thinking__body" maxLines={40} /> : null}
    </div>
  );
}

/** RateLimitRow is the turn's 429 waits as one collapsed row. */
function RateLimitRow({ spans }: { readonly spans: TurnAnswerView["rateLimits"] }): React.ReactElement | null {
  if (spans.length === 0) {
    return null;
  }
  return (
    <details className="work-limits">
      <summary className="work-limits__summary">
        <IconClock /> {rateLimitSummary(spans)}
      </summary>
      <ul className="work-limits__list">
        {spans.map((span, index) => (
          <li key={`${span.attempt}-${index}`}>{rateLimitSpanText(span)}</li>
        ))}
      </ul>
    </details>
  );
}

/** SummaryFiles is the files table: +N −M per file, grouped by folder above 8. */
function SummaryFiles({
  files,
  onOpenFile,
}: {
  readonly files: readonly SummaryFile[];
  readonly onOpenFile?: OpenFile;
}): React.ReactElement | null {
  const [showAll, setShowAll] = React.useState(false);
  if (files.length === 0) {
    return null;
  }
  const grouped = groupSummaryFiles(files);
  let budget = showAll ? Number.POSITIVE_INFINITY : FILE_GROUP_THRESHOLD;
  const groups = grouped.groups
    .map((group) => {
      const visible = group.files.slice(0, Math.max(0, budget));
      budget -= visible.length;
      return { ...group, files: visible };
    })
    .filter((group) => group.files.length > 0);
  return (
    <div className="work-summary__section">
      <h3 className="work-summary__title">Files</h3>
      <table className="work-files">
        <tbody>
          {groups.map((group) => (
            <React.Fragment key={`group-${group.folder}`}>
              {grouped.grouped ? (
                <tr className="work-files__folder">
                  <th colSpan={4} scope="rowgroup">
                    {group.folder === "." ? "./" : `${group.folder}/`}
                  </th>
                </tr>
              ) : null}
              {group.files.map((file) => (
                <tr key={`file-${file.path}`} className="work-files__row">
                  <td className="work-files__path">
                    {onOpenFile !== undefined && !file.isDeleted ? (
                      <button type="button" className="work-files__link" title={`Open ${file.path}`} onClick={() => onOpenFile(file.path, null, null)}>
                        {file.name}
                      </button>
                    ) : (
                      <span>{file.name}</span>
                    )}
                  </td>
                  <td className="work-files__added">+{file.added}</td>
                  <td className="work-files__removed">−{file.removed}</td>
                  <td className="work-files__badge">
                    {file.isNew ? <span className="work-badge work-badge--new">new</span> : null}
                    {file.isDeleted ? <span className="work-badge work-badge--deleted">deleted</span> : null}
                  </td>
                </tr>
              ))}
            </React.Fragment>
          ))}
        </tbody>
      </table>
      {grouped.total > FILE_GROUP_THRESHOLD ? (
        <button
          type="button"
          className="button button--ghost button--small"
          onClick={() => {
            setShowAll((value) => !value);
          }}
        >
          {showAll ? "Show fewer" : `Show all ${grouped.total}`}
        </button>
      ) : null}
    </div>
  );
}

/** SummaryCommands lists each shell command with its duration and exit chip. */
function SummaryCommands({ commands }: { readonly commands: readonly SummaryCommand[] }): React.ReactElement | null {
  const [showAll, setShowAll] = React.useState(false);
  if (commands.length === 0) {
    return null;
  }
  const visible = showAll ? commands : commands.slice(0, FILE_GROUP_THRESHOLD);
  return (
    <div className="work-summary__section">
      <h3 className="work-summary__title">Commands</h3>
      <ul className="work-commands">
        {visible.map((command) => (
          <li key={command.id} className="work-commands__row">
            <code className="work-commands__line">{command.command}</code>
            {command.duration.length > 0 ? <span className="work-commands__duration">{command.duration}</span> : null}
            {command.refused === true && command.reason.length > 0 ? <span className="work-row__reason">{command.reason}</span> : null}
            {command.chip.length > 0 ? (
              <span className={cx("work-commands__chip", `work-commands__chip--${command.tone}`)} title={command.reason || undefined}>
                {command.chip}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
      {commands.length > FILE_GROUP_THRESHOLD ? (
        <button
          type="button"
          className="button button--ghost button--small"
          onClick={() => {
            setShowAll((value) => !value);
          }}
        >
          {showAll ? "Show fewer" : `Show all ${commands.length}`}
        </button>
      ) : null}
    </div>
  );
}

/**
 * WorkCard is a turn's one collapsible Work block: the header line (wall time,
 * actions, files, commands and the status chip; it ticks while running), the
 * rows, the turn's notes and cards, then the run summary (files table and
 * commands). Running work is expanded; the end collapses the rows unless the
 * turn failed, and a user toggle wins. The run summary of a finished turn
 * stays visible under the header either way.
 */
export function WorkCard({
  view,
  files,
  commands,
  notes,
  onOpenFile,
  onFocusRunning,
  onOpenChanges,
  defaultOpen,
  leading,
  children,
  now,
}: {
  readonly view: TurnAnswerView;
  readonly files: readonly SummaryFile[];
  readonly commands: readonly SummaryCommand[];
  readonly notes: readonly string[];
  readonly onOpenFile?: OpenFile;
  readonly onFocusRunning?: () => void;
  readonly onOpenChanges?: () => void;
  /** Start expanded (a finished turn starts collapsed unless it failed). */
  readonly defaultOpen?: boolean;
  /** Cards that lead the rows: the decided plan and answered questions. */
  readonly leading?: React.ReactNode;
  /** Cards after the rows: a pending question or plan. */
  readonly children?: React.ReactNode;
  /** v0.8.3: the clock for running rows' live timers. */
  readonly now?: number;
}): React.ReactElement | null {
  const [open, setOpen] = React.useState(defaultOpen ?? (view.header.running || view.header.chip === "failed"));
  // v0.8.3: "/" opens a search inside the turn; null is closed.
  const [query, setQuery] = React.useState<string | null>(null);
  const sectionRef = React.useRef<HTMLElement | null>(null);
  const searchRef = React.useRef<HTMLInputElement | null>(null);
  const pendingJump = React.useRef<string | null>(null);
  React.useEffect(() => {
    if (query !== null) {
      searchRef.current?.focus();
    }
  }, [query !== null]);
  React.useEffect(() => {
    const id = pendingJump.current;
    if (id === null || !open) {
      return;
    }
    pendingJump.current = null;
    const target = typeof document !== "undefined" ? document.getElementById(rowDomId(id)) : null;
    target?.scrollIntoView({ block: "center" });
    target?.focus();
  });
  const userToggled = React.useRef(false);
  const wasRunning = React.useRef(view.header.running);
  React.useEffect(() => {
    if (wasRunning.current && !view.header.running) {
      wasRunning.current = false;
      if (!userToggled.current) {
        setOpen(view.header.chip === "failed" || view.header.chip === "cancelled");
      }
      return;
    }
    if (!wasRunning.current && view.header.running && !userToggled.current) {
      setOpen(true);
    }
    wasRunning.current = view.header.running;
  }, [view.header.running, view.header.chip]);
  const present = (node: React.ReactNode): boolean =>
    Array.isArray(node)
      ? node.some((child: unknown) => child !== null && child !== undefined && child !== false)
      : node !== null && node !== undefined && node !== false;
  const hasChildren = present(children) || present(leading);
  if (view.rows.length === 0 && !view.header.running && !hasChildren && notes.length === 0 && files.length === 0) {
    return null;
  }
  const currentAction = view.visibleRows.some((row) => row.target === view.header.currentAction) ? "" : view.header.currentAction;
  const failedRow = firstFailedRow(view.rows);
  const shownRows = filterWorkRows(open && !view.header.running ? view.rows : view.visibleRows, query ?? "");
  const items = groupWorkRows(shownRows);
  const jumpToError = (): void => {
    if (failedRow === null) {
      return;
    }
    userToggled.current = true;
    pendingJump.current = rowKey(failedRow);
    setQuery(null);
    setOpen(true);
  };
  const onBodyKey = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    const target = event.target as HTMLElement | null;
    const typing = target !== null && (target.tagName === "INPUT" || target.tagName === "TEXTAREA");
    if (typing || event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }
    if (event.key === "/") {
      event.preventDefault();
      setQuery((value) => value ?? "");
      return;
    }
    if (event.key !== "j" && event.key !== "k") {
      return;
    }
    const nav = Array.from(sectionRef.current?.querySelectorAll<HTMLElement>("[data-row-nav]") ?? []);
    if (nav.length === 0) {
      return;
    }
    event.preventDefault();
    const current = nav.findIndex((element) => element === document.activeElement || element.contains(document.activeElement));
    nav[nextNavIndex(current, nav.length, event.key)]?.focus();
  };
  const hasSummary = (files.length > 0 || commands.length > 0) && !view.header.running;
  const summary = hasSummary ? (
    <div className="work-summary">
      <SummaryFiles files={files} {...(onOpenFile !== undefined ? { onOpenFile } : {})} />
      <SummaryCommands commands={commands} />
      {files.length > 0 && onOpenChanges !== undefined ? (
        <div className="work__actions">
          <button type="button" className="button button--ghost button--small" onClick={onOpenChanges}>
            View changes
          </button>
        </div>
      ) : null}
    </div>
  ) : null;
  return (
    <section className={cx("work", `work--${view.header.chip}`)} aria-label="Work" ref={sectionRef}>
      <div className="work__head">
      <button
        type="button"
        className="work__header"
        aria-expanded={open}
        onClick={() => {
          userToggled.current = true;
          setOpen((value) => !value);
        }}
      >
        {view.header.running ? <span className="work__spinner" aria-hidden="true" /> : <IconChevron className={cx("chevron", open && "chevron--open")} />}
        <span className="work__title">{view.header.title}</span>
        <span className={cx("work-chip", `work-chip--${view.header.chip}`)}>{chipLabel(view.header.chip)}</span>
        {currentAction.length > 0 ? <span className="work__current">{currentAction}</span> : null}
      </button>
      {failedRow !== null ? (
        <button type="button" className="button button--ghost button--small work__jump" onClick={jumpToError}>
          <IconWarning /> Jump to error
        </button>
      ) : null}
      {view.rows.length > 1 ? (
        <button
          type="button"
          className="button button--ghost button--small work__search-toggle"
          aria-label="Search this turn"
          aria-pressed={query !== null}
          title="Search this turn (/)"
          onClick={() => {
            if (!open) {
              userToggled.current = true;
              setOpen(true);
            }
            setQuery((value) => (value === null ? "" : null));
          }}
        >
          <IconSearch />
        </button>
      ) : null}
      </div>
      {/* A pending question is never hidden by a collapsed card. */}
      {open ? (
        <div className="work__body" onKeyDown={onBodyKey}>
          {query !== null ? (
            <input
              ref={searchRef}
              type="search"
              className="work__search"
              placeholder="Search this turn"
              aria-label="Search this turn"
              value={query}
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                setQuery(event.target.value);
              }}
              onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
                if (event.key === "Escape") {
                  event.preventDefault();
                  setQuery(null);
                }
              }}
            />
          ) : null}
          <ThinkingBlock text={view.reasoning} />
          <RateLimitRow spans={view.rateLimits} />
          {notes.map((note) => (
            <p key={note} className="work__note">
              <IconInfo /> {note}
            </p>
          ))}
          {leading}
          {view.rows.length > 0 ? (
            <ul className="work__row-list">
              {items.map((item) =>
                isWorkGroup(item) ? (
                  <WorkGroupLine
                    key={item.id}
                    group={item}
                    {...(now !== undefined ? { now } : {})}
                    {...(onOpenFile !== undefined ? { onOpenFile } : {})}
                  />
                ) : (
                  <WorkRowLine
                    key={item.id}
                    row={item}
                    {...(now !== undefined ? { now } : {})}
                    {...(onOpenFile !== undefined ? { onOpenFile } : {})}
                    {...(onFocusRunning !== undefined ? { onFocusRunning } : {})}
                  />
                ),
              )}
            </ul>
          ) : null}
          {query !== null && query.trim().length > 0 && shownRows.length === 0 ? <p className="muted work__no-match">No step matches “{query.trim()}”.</p> : null}
          {children}
          {summary}
        </div>
      ) : hasChildren || hasSummary ? (
        <div className="work__body">
          {leading}
          {children}
          {summary}
        </div>
      ) : null}
    </section>
  );
}

export function AnswerFooter({
  facts,
  last = false,
  generated = false,
  onCopy,
  onRegenerate,
  regenerating = false,
  regenerateUnavailable = false,
  onOpenTrajectory,
}: {
  readonly facts: AnswerFooterFacts;
  readonly last?: boolean;
  /** A generated fallback summary: never show a fake zero provider-stats line. */
  readonly generated?: boolean;
  readonly onCopy: (value: string) => void;
  readonly onRegenerate: () => void;
  readonly regenerating?: boolean;
  readonly regenerateUnavailable?: boolean;
  readonly onOpenTrajectory: () => void;
}): React.ReactElement {
  const noProviderCall =
    (facts.promptTokens === null || facts.promptTokens === 0) &&
    (facts.completionTokens === null || facts.completionTokens === 0) &&
    (facts.durationLabel === "0ms" || facts.durationLabel === "");
  const showProviderStats = !(generated && noProviderCall);
  return (
    <footer className="answer-footer" aria-label="Answer details">
      <button type="button" className="button button--ghost button--small" onClick={() => onCopy(facts.markdownSource)}>
        <IconCopy /> Copy answer
      </button>
      {last ? (
        <button
          type="button"
          className="button button--ghost button--small"
          onClick={onRegenerate}
          disabled={regenerating || regenerateUnavailable}
          aria-busy={regenerating}
          title={regenerateUnavailable ? "Regenerate is not available on this server" : undefined}
        >
          <IconRegenerate className="regenerate-icon" /> {regenerating ? "Regenerating…" : "Regenerate"}
        </button>
      ) : null}
      <button type="button" className="button button--ghost button--small" onClick={onOpenTrajectory}>
        <IconRoute /> View trajectory
      </button>
      <span className="answer-footer__facts">
        {facts.model.length > 0 ? <span className="answer-footer__model">{facts.model}</span> : null}
        {showProviderStats ? (
          <>
            {facts.promptTokens !== null ? <span>{formatTokens(facts.promptTokens)} prompt</span> : null}
            {facts.completionTokens !== null ? <span>{formatTokens(facts.completionTokens)} completion</span> : null}
            <span>{facts.durationLabel}</span>
          </>
        ) : null}
        {facts.time.length > 0 ? <span>{facts.time}</span> : null}
      </span>
    </footer>
  );
}

function UserBubble({ text, onOpenMention }: { readonly text: string; readonly onOpenMention?: (path: string) => void }): React.ReactElement {
  // A file picked with @ opens in the right panel; without a folder to open
  // from, the message stays plain text.
  const body =
    text.length === 0
      ? "(empty message)"
      : onOpenMention === undefined
        ? text
        : mentionSegments(text).map((segment, index) =>
            segment.path === undefined ? (
              <React.Fragment key={index}>{segment.text}</React.Fragment>
            ) : (
              <button
                key={index}
                type="button"
                className="mention-link"
                title={`Open ${segment.path}`}
                onClick={() => {
                  onOpenMention(segment.path ?? "");
                }}
              >
                {segment.text}
              </button>
            ),
          );
  return (
    <article className="message message--user">
      <div className="message__avatar" aria-hidden="true">
        <IconUser />
      </div>
      <div className="message__body">
        <p>{body}</p>
      </div>
    </article>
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
      <span className="answered-line__tag">Clarify</span>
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
  const [model, setModel] = React.useState<string>(firstModel?.name ?? "main");
  const selectedModel: ModelInfo | null = displayModels.find((option) => option.name === model) ?? firstModel;
  const [paletteIndex, setPaletteIndex] = React.useState(0);
  const [paletteHidden, setPaletteHidden] = React.useState(false);
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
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
        rows={3}
        value={text}
        placeholder="Ask Konsolai…  / commands, @ files, ? shortcuts"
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
        <label className="field">
          <span>Model</span>
          {selectedModel !== null ? (
            <span className="composer__model-status" title={`${modelDisplayName(selectedModel)} · ${modelStatusLabel(selectedModel.status)}`}>
              <span
                className={cx("status-dot", `status-dot--${selectedModel.status === "up" || selectedModel.status === "online" ? "online" : selectedModel.status}`)}
                aria-hidden="true"
              />
              <span className="muted">{modelStatusLabel(selectedModel.status)}</span>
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
        <label
          className="field"
          title={approvalTooltipFor(approvalMode)}
          aria-label="Session approval mode"
        >
          <span>Approval</span>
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
          <label className="field" title={effortTooltip(effort ?? DEFAULT_EFFORT)} aria-label="Turn effort">
            <span>Effort</span>
            <select
              value={effort ?? DEFAULT_EFFORT}
              onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
                onEffortChange(readEffort(event.target.value));
              }}
              disabled={disabled}
            >
              {EFFORT_PRESETS.map((preset) => (
                <option key={preset} value={preset}>
                  {effortLabel(preset)}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <span className="composer__spacer" />
        <span className="composer__hint">
          <kbd className="kbd">Enter</kbd> send · <kbd className="kbd">Shift+Enter</kbd> newline
        </span>
        {active ? (
          <button type="button" className="button button--danger" onClick={onStop} disabled={stopping} aria-busy={stopping}>
            <IconStop /> {stopping ? "Stopping…" : "Stop"}
          </button>
        ) : (
          <button type="button" className="button button--primary" disabled={!canSend} onClick={submit}>
            <IconSend /> Send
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
}: ChatViewProps): React.ReactElement {
  const scroller = React.useRef<HTMLDivElement | null>(null);
  // 0.7.1: follow new content while the reader is at the bottom; scrolling up
  // stops following and shows "Jump to latest"; sending always re-sticks.
  const stickToBottom = React.useRef(true);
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
  React.useEffect(() => {
    const node = scroller.current;
    if (node !== null && stickToBottom.current) {
      node.scrollTop = node.scrollHeight;
    }
  }, [followKey]);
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
        node.scrollTop = node.scrollHeight;
      }
    });
    observer.observe(node, { childList: true, subtree: true, characterData: true });
    return () => {
      observer.disconnect();
    };
  }, [hasLog]);
  // A newly opened session starts at its latest turn.
  const sessionId = session !== null ? safeText(session.id) : "";
  React.useEffect(() => {
    stickToBottom.current = true;
    setAtBottom(true);
    const node = scroller.current;
    if (node !== null) {
      node.scrollTop = node.scrollHeight;
    }
  }, [sessionId, loading]);
  const jumpToLatest = (): void => {
    stickToBottom.current = true;
    setAtBottom(true);
    const node = scroller.current;
    if (node !== null) {
      node.scrollTop = node.scrollHeight;
    }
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

  const title = safeText(session.title).trim().length > 0 ? safeText(session.title) : "Untitled session";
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
  const liveCards = (): { readonly leading: React.ReactNode[]; readonly trailing: React.ReactNode[] } => {
    const leading: React.ReactNode[] = [];
    const nodes: React.ReactNode[] = [];
    const pendingQuestion = live?.question ?? question;
    // A20: an approved plan card already says the plan was approved; the
    // "You answered: Yes" line for that same question would say it twice.
    const approvedPlanShown = (kind: string): boolean =>
      kind === "plan_approval" && planApproved && plan !== null && shouldRenderPlanCard(approvalMode);
    liveItems.forEach((item, index) => {
      if (item.kind === "plan") {
        // A20: the pending approval card carries the plan; the plan card shows
        // only when no approval covers it.
        if (!shouldRenderPlanCard(approvalMode) || questionUsesPlan(pendingQuestion ?? null, item.plan)) {
          return;
        }
        if (planApproved) {
          leading.push(<PlanApprovedCard key={`plan-${index}`} plan={item.plan} />);
        } else {
          nodes.push(<PlanCard key={`plan-${index}`} plan={item.plan} />);
        }
        return;
      }
      if (item.kind === "question") {
        if (!shouldRenderQuestion(item.question.kind, approvalMode)) {
          return;
        }
        nodes.push(
          <QuestionCard
            key={`question-${item.question.question_id}-${index}`}
            question={item.question}
            plan={plan}
            answering={answering}
            onAnswer={onAnswer}
            onCancel={onStop}
          />,
        );
        return;
      }
      if (item.kind === "answered") {
        if (!shouldRenderAnsweredQuestion(item.question.kind, approvalMode) || approvedPlanShown(item.question.kind)) {
          return;
        }
        leading.push(<AnsweredQuestionCard key={`answered-${item.question.question_id}-${index}`} item={{ question: item.question, label: item.label }} />);
      }
    });
    if (liveItems.length === 0) {
      if (plan !== null && shouldRenderPlanCard(approvalMode) && !questionUsesPlan(question, plan)) {
        if (planApproved) {
          leading.push(<PlanApprovedCard key="plan" plan={plan} />);
        } else {
          nodes.push(<PlanCard key="plan" plan={plan} />);
        }
      }
      if (question !== null && shouldRenderQuestion(question.kind, approvalMode)) {
        nodes.push(<QuestionCard key="question" question={question} plan={plan} answering={answering} onAnswer={onAnswer} onCancel={onStop} />);
      } else if (
        answeredQuestion !== null &&
        shouldRenderAnsweredQuestion(answeredQuestion.question.kind, approvalMode) &&
        !approvedPlanShown(answeredQuestion.question.kind)
      ) {
        leading.push(<AnsweredQuestionCard key="answered" item={answeredQuestion} />);
      }
    }
    return { leading, trailing: nodes };
  };
  const liveTurnCards = turns.some((turn) => turn.live) ? liveCards() : null;

  return (
    <div className="chat-column">
      <div
        className="chat"
        ref={scroller}
        role="log"
        aria-live="polite"
        aria-label="Conversation"
        onScroll={(event: { readonly currentTarget: HTMLDivElement }) => {
          const node = event.currentTarget;
          const bottom = shouldStickToBottom(node.scrollTop, node.clientHeight, node.scrollHeight);
          stickToBottom.current = bottom;
          setAtBottom(bottom);
        }}
      >
        {hasOlder && onLoadOlder !== undefined ? (
          <div className="chat__older">
            <button type="button" className="button button--ghost button--small" onClick={onLoadOlder} disabled={loadingOlder} aria-busy={loadingOlder}>
              {loadingOlder ? "Loading older messages…" : "Load older messages"}
            </button>
          </div>
        ) : null}
        {turns.length === 0 ? (
          <div className="session-intro">
            <h2>{title}</h2>
            <p>This session is empty. Ask for an explanation, a change, or a plan.</p>
            {draftWorkspace !== undefined ? (
              <p className="session-intro__workspace">
                <span>
                  New session in <strong>{draftWorkspace.name}</strong>
                </span>
                <code className="session-intro__path">{draftWorkspace.path}</code>
                {onChangeDraftWorkspace !== undefined ? (
                  <button type="button" className="button button--ghost button--small" onClick={onChangeDraftWorkspace}>
                    Change
                  </button>
                ) : null}
              </p>
            ) : null}
          </div>
        ) : null}
        {turns.map((turn, index) => (
          <section key={turn.key} className={cx("turn", turn.live && "turn--live")} aria-label={`Turn ${index + 1}`}>
            {turn.userSeq !== null || turn.userText.length > 0 ? <UserBubble text={turn.userText} {...(onOpenMention !== undefined ? { onOpenMention } : {})} /> : null}
            <WorkCard
              view={turn.work}
              now={clock}
              files={turn.files}
              commands={turn.commands}
              notes={turn.live ? [...turn.notes, ...workNotes] : turn.notes}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(onFocusRunning !== undefined && turn.running ? { onFocusRunning } : {})}
              {...(onOpenChanges !== undefined ? { onOpenChanges } : {})}
              leading={
                turn.live
                  ? liveTurnCards?.leading ?? null
                  : storedLeading(turn.plan !== null && shouldRenderPlanCard(approvalMode) ? turn.plan : null, turn.clarify ?? null)
              }
            >
              {turn.live ? liveTurnCards?.trailing ?? null : null}
            </WorkCard>
            {(() => {
              // v0.9.0: the lead's compact row of the agents this turn spawned.
              const row = agentChatRow(agents.filter((agent) => (turn.live ? agent.turn === 0 : !hasOlder && agent.turn === index + 1)));
              return row !== null ? <AgentChatLine row={row} {...(onOpenAgent !== undefined ? { onOpen: onOpenAgent } : {})} /> : null;
            })()}
            {turn.failureReason !== null ? (
              <div className="answer__failure" role="alert">
                <strong>Turn failed</strong>
                <span>{turn.failureReason}</span>
                {turn.last && onRetry !== undefined && turn.userText.length > 0 ? (
                  <button type="button" className="button button--ghost button--small" onClick={() => onRetry(turn.userText)}>
                    Retry
                  </button>
                ) : null}
              </div>
            ) : null}
            {turn.failureReason === null && (turn.warningReason ?? null) !== null ? (
              <div className="answer__failure answer__failure--warning" role="status">
                <strong>Done with warnings</strong>
                <span>{turn.warningReason}</span>
              </div>
            ) : null}
            {turn.answerGenerated && turn.answerText.trim().length > 0 ? (
              <p className="muted answer__generated">Summary generated from the recorded actions</p>
            ) : null}
            {turn.answerText.trim().length > 0 || turn.answerHtml !== null ? (
              <AnswerPanel
                regenerating={regenerating}
                regenerateUnavailable={regenerateUnavailable}
                turnActive={turn.running}
                text={turn.answerHtml !== null ? plainText(turn.answerHtml) : turn.answerText}
                html={turn.answerHtml !== null ? turn.answerHtml : turn.answerGenerated ? answerHtmlFromMarkdown(turn.answerText) : null}
                streaming={turn.streaming}
                onCopy={copyValue}
                onRegenerate={onRegenerate}
                onOpenTrajectory={onOpenTrajectory}
                {...linkProps}
              />
            ) : null}
            {turn.footer !== null ? (
              <AnswerFooter
                facts={turn.footer}
                last={turn.last && !turn.answerGenerated}
                generated={turn.answerGenerated}
                onCopy={copyValue}
                onRegenerate={onRegenerate}
                regenerating={regenerating}
                regenerateUnavailable={regenerateUnavailable}
                onOpenTrajectory={onOpenTrajectory}
              />
            ) : null}
          </section>
        ))}
        {!turns.some((turn) => turn.live) ? (
          // A pending question without a live turn (an older server or a
          // reattach before the replay) is still answerable.
          <div className="turn-cards">
            {(() => {
              // Only what still waits for the user: a decided plan or answer
              // belongs to its finished turn, which already shows it.
              return liveCards().trailing;
            })()}
          </div>
        ) : null}
        <CommandResults runs={safeArray(commandRuns)} {...(onDismissCommandRun !== undefined ? { onDismiss: onDismissCommandRun } : {})} />
        <NoticeList notices={otherNotices} />
      </div>
      {!atBottom ? (
        <button type="button" className="chat__jump" onClick={jumpToLatest}>
          <IconChevron className="chevron chevron--open" /> Jump to latest
        </button>
      ) : null}
      {todo !== null ? (
        <TodoPanel view={todo} now={clock} activity={liveState !== undefined && liveState.turn !== null ? activityLine(todo, liveState.activity) : null} />
      ) : null}
      <Composer
        bootstrap={bootstrap}
        models={models ?? bootstrap.models}
        disabled={turnActive}
        active={turnActive}
        stopping={stopping}
        approvalMode={approvalMode}
        onApprovalChange={onApprovalChange ?? (() => undefined)}
        {...(onEffortChange !== undefined ? { onEffortChange, effort: effort ?? DEFAULT_EFFORT } : {})}
        onSend={(text: string, model: string) => {
          stickToBottom.current = true;
          setAtBottom(true);
          const node = scroller.current;
          if (node !== null) {
            node.scrollTop = node.scrollHeight;
          }
          onSend(text, model);
        }}
        onStop={onStop}
        {...(draft !== undefined ? { draft } : {})}
        {...(mentionWorkspace !== undefined ? { mentionWorkspace } : {})}
        {...(listMentions !== undefined ? { listMentions } : {})}
        {...(onOpenMention !== undefined ? { onOpenMention } : {})}
        {...(commands !== undefined ? { commands } : {})}
        {...(onRunCommand !== undefined ? { onRunCommand } : {})}
        {...(onTerminalCommand !== undefined ? { onTerminalCommand } : {})}
        {...(onUnknownCommand !== undefined ? { onUnknownCommand } : {})}
      />
      {status !== null ? <StatusBar view={status} {...(onEffortChange !== undefined ? { effort: effort ?? DEFAULT_EFFORT } : {})} /> : null}
      <StatsFooter stats={stats} session={session} history={history} outcome={outcome} turnActive={turnActive} liveCounts={liveCounts} />
    </div>
  );
}
