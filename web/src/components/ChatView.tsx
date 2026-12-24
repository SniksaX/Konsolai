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
import { CHANGE_TEXT_MAX, groupNumbers, keepReviewDraft, reviewDraft } from "../answer";
import { parseUnifiedDiff, splitDiffs } from "../diff";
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
import { CommandResults } from "./CommandResultView";
import { CollapsibleText } from "./CollapsibleText";
import { DiffBlock } from "./DiffBlock";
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
  IconSend,
  IconStop,
  IconTool,
  IconWarning,
} from "../icons";

// WEB-33 group 3d step 1: the turn renderer and the components it moved live in
// TurnView.tsx; re-export the public ones so existing imports keep working.
export { AnswerFooter, WorkCard, answerHtmlFromMarkdown } from "./TurnView";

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
  host_command: "Needs more access",
  keep_files: "Keep files",
  check_running: "Last check",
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

/**
 * splitCommand takes the marked command out of the detail of a host_command
 * question. command is null when the detail is the command alone.
 */
function splitCommand(detail: string): { readonly lists: string; readonly command: string | null } {
  const lines = detail.split("\n");
  const at = lines.indexOf("Command:");
  const marked = lines.slice(at + 1);
  if (at < 0 || marked.length === 0 || !marked.every((line) => line.startsWith("  | "))) {
    return { lists: detail, command: null };
  }
  return { lists: lines.slice(0, at).join("\n"), command: marked.map((line) => line.slice(4)).join("\n") };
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

/** KeepFilesCard asks which groups of files, changed outside the plan, to keep. */
function KeepFilesCard({
  question,
  answering,
  onAnswer,
}: {
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: (decision: Decision, text?: string) => void;
}): React.ReactElement {
  const safe = readQuestionLoose(question);
  const groups = safe.options ?? [];
  const [checked, setChecked] = React.useState<Record<number, boolean>>({});
  const numbers = groupNumbers(groups.map((_, index) => checked[index] === true));
  return (
    <section className="card card--question card--pending card--clarify" role="group" aria-label="Keep files" aria-busy={answering}>
      <p className="card__waiting" role="status">
        <span className="card__waiting-dot" aria-hidden="true" /> Waiting for your answer
      </p>
      <header className="card__header">
        <span className="tag tag--ask">Keep files</span>
        <h2>{safe.title.length > 0 ? safe.title : "Keep these files?"}</h2>
      </header>
      <ul className="clarify-options">
        {groups.map((group, index) => (
          <li key={`${index}-${group}`}>
            <label className="clarify-option">
              <input
                type="checkbox"
                checked={checked[index] === true}
                disabled={answering}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                  const on = event.target.checked;
                  setChecked((previous) => ({ ...previous, [index]: on }));
                }}
              />
              <span>{group}</span>
            </label>
          </li>
        ))}
      </ul>
      {safe.detail.length > 0 ? (
        <div className="question-preview">
          <span className="question-preview__label muted">files</span>
          <CollapsibleText text={safe.detail} label="files" bodyClassName="card__detail card__detail--scroll" maxLines={12} />
        </div>
      ) : null}
      <p className="card__note">
        <IconWarning /> This question is never answered automatically, even with approve-all.
      </p>
      <div className="question-actions">
        <button
          type="button"
          className="button button--primary"
          disabled={answering || numbers.length === 0}
          onClick={() => {
            onAnswer("keep_some", numbers);
          }}
        >
          Keep selected
        </button>
        <button
          type="button"
          className="button button--outline"
          disabled={answering}
          onClick={() => {
            onAnswer("approve");
          }}
        >
          Keep all
        </button>
        <button
          type="button"
          className="button button--ghost"
          disabled={answering}
          onClick={() => {
            onAnswer("reject");
          }}
        >
          Keep nothing
        </button>
      </div>
    </section>
  );
}

/** More files than this start folded, so that the buttons stay near. */
const OPEN_DIFFS = 5;

/** DiffFiles shows the diffs of a question, one per file. */
function DiffFiles({ files }: { readonly files: ReturnType<typeof splitDiffs> }): React.ReactElement {
  return (
    <>
      {files.map((file, index) => (
        <details key={`${index}-${file.path}`} className="review-file" open={files.length <= OPEN_DIFFS}>
          <summary>{file.path}</summary>
          <DiffBlock diff={file.diff} path={file.path} />
        </details>
      ))}
    </>
  );
}

/**
 * ReviewCard is the one question at the end of a turn that worked first: what
 * changed, what the last check said, and what happens now.
 */
function ReviewCard({
  question,
  answering,
  onAnswer,
}: {
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: (decision: Decision, text?: string) => void;
}): React.ReactElement {
  const safe = readQuestionLoose(question);
  const id = question.question_id;
  const [typing, setTyping] = React.useState(() => reviewDraft(id).typing);
  const [draft, setDraft] = React.useState(() => reviewDraft(id).text);
  React.useEffect(() => {
    keepReviewDraft(id, { typing, text: draft });
  }, [id, typing, draft]);
  const field = React.useRef<HTMLTextAreaElement>(null);
  React.useEffect(() => {
    if (typing) {
      field.current?.focus();
    }
  }, [typing]);
  const offers = (decision: Decision): boolean => safe.choices.some((choice) => choice.decision === decision);
  const files = splitDiffs(safe.diff ?? "");
  const wish = draft.trim();
  return (
    <section className="card card--question card--pending" role="group" aria-label="Keep the changes" aria-busy={answering}>
      <p className="card__waiting" role="status">
        <span className="card__waiting-dot" aria-hidden="true" /> Waiting for your answer
      </p>
      <header className="card__header">
        <span className="tag tag--ask">Keep files</span>
        <h2>{safe.title.length > 0 ? safe.title : "Keep these changes?"}</h2>
      </header>
      {safe.detail.length > 0 ? (
        <div className="question-preview">
          <CollapsibleText text={safe.detail} label="check and files" bodyClassName="card__detail card__detail--scroll" maxLines={60} maxChars={16000} />
        </div>
      ) : null}
      <DiffFiles files={files} />
      <p className="card__note">
        <IconWarning /> Nothing is in your project yet. This question is never answered automatically, even with approve-all.
      </p>
      {typing ? (
        <form
          className="review-change"
          onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
            event.preventDefault();
            if (wish.length > 0) {
              onAnswer("change", wish);
            }
          }}
        >
          <textarea
            ref={field}
            className="review-change__input"
            aria-label="What should change"
            placeholder="What should change?"
            rows={3}
            maxLength={CHANGE_TEXT_MAX}
            value={draft}
            disabled={answering}
            onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
              setDraft(event.target.value);
            }}
          />
          <div className="question-actions">
            <button type="submit" className="button button--primary" disabled={answering || wish.length === 0}>
              {answering ? "Sending…" : "Send"}
            </button>
            <button
              type="button"
              className="button button--ghost"
              disabled={answering}
              onClick={() => {
                setTyping(false);
              }}
            >
              Back
            </button>
          </div>
        </form>
      ) : (
        <div className="question-actions">
          {offers("approve") ? (
            <button type="button" className="button button--primary" disabled={answering} onClick={() => { onAnswer("approve"); }}>
              Keep all
            </button>
          ) : null}
          {offers("change") ? (
            <button type="button" className="button button--outline" disabled={answering} onClick={() => { setTyping(true); }}>
              Change something
            </button>
          ) : null}
          {offers("continue") ? (
            <button type="button" className="button button--outline" disabled={answering} onClick={() => { onAnswer("continue"); }}>
              Continue
            </button>
          ) : null}
          <button type="button" className="button button--ghost" disabled={answering} onClick={() => { onAnswer("reject"); }}>
            Keep nothing
          </button>
        </div>
      )}
    </section>
  );
}

/** CheckRunningCard shows the last check while it runs. */
function CheckRunningCard({
  question,
  answering,
  onAnswer,
}: {
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: (decision: Decision, text?: string) => void;
}): React.ReactElement {
  const safe = readQuestionLoose(question);
  return (
    <section className="card card--question" role="group" aria-label="Last check" aria-busy={true}>
      <header className="card__header">
        <span className="tag">Last check</span>
        <h2>{safe.title}</h2>
      </header>
      <CollapsibleText text={safe.detail} label="command" bodyClassName="card__detail card__detail--scroll" maxLines={6} />
      <div className="question-actions">
        <button type="button" className="button button--ghost" disabled={answering} onClick={() => { onAnswer("skip"); }}>
          Skip the check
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
  if (question.kind === "check_running") {
    return <CheckRunningCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "keep_files" && (question.options ?? []).length === 0) {
    return <ReviewCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "keep_files") {
    return <KeepFilesCard question={question} answering={answering} onAnswer={onAnswer} />;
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
  const neverAuto = kind === "sensitive_write" || kind === "run_written_file" || kind === "host_command";
  const tag = localService
    ? "Local service"
    : (QUESTION_TAG[kind] ?? (safeText(kind).length > 0 ? humanKind(kind) : "Question"));
  const leaves = localService ? [] : whatLeaves(kind, detail);
  const heading = localService ? "Local service unreachable" : title.length > 0 ? title : "Confirmation required";
  const safePlan = readPlan(plan);
  const matchedPlan =
    kind === "plan_approval" && safePlan !== null && planCoversQuestion(safe, safePlan) ? safePlan : null;
  const isDiff = kind === "sensitive_write" && parseUnifiedDiff(detail).hasHunks;
  const numbered = kind === "sensitive_write" && safe.plain !== true;
  const { lists, command } = kind === "host_command" ? splitCommand(detail) : { lists: detail, command: null };
  const diff = kind === "host_command" ? safeText(safe.diff) : "";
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
      {command !== null ? (
        <div className="question-preview">
          <span className="question-preview__label muted">Command</span>
          <CollapsibleText text={command} label="command" bodyClassName="card__detail card__detail--scroll" maxLines={40} maxChars={16000} />
        </div>
      ) : null}
      {isDiff ? (
        <DiffBlock diff={detail} path={/^\+\+\+ b\/(.+)$/m.exec(detail)?.[1] ?? "the change"} />
      ) : lists.length > 0 && (matchedPlan === null || planPreviewAddsDetail(detail, matchedPlan)) ? (
        <div className="question-preview">
          <span className="question-preview__label muted">{numbered ? "preview (numbered)" : "preview"}</span>
          {/* Without a diff the lists could be lines of a command that imitates the mark, so they start open. */}
          <CollapsibleText text={numbered ? numberedPreview(lists) : lists} label="preview" bodyClassName="card__detail card__detail--scroll" maxLines={40} maxChars={16000} defaultOpen={command !== null && diff.length === 0} />
        </div>
      ) : null}
      {kind === "host_command" ? <DiffFiles files={splitDiffs(diff)} /> : null}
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
        {turnViews === undefined && hasOlder && onLoadOlder !== undefined ? (
          <div className="chat__older">
            <button type="button" className="button button--ghost button--small" onClick={onLoadOlder} disabled={loadingOlder} aria-busy={loadingOlder}>
              {loadingOlder ? "Loading older messages…" : "Load older messages"}
            </button>
          </div>
        ) : null}
        {turnViews === undefined && turns.length === 0 ? (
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
        {turnViews !== undefined
          ? turnViews.map((props) => <TurnView key={props.turn.key} {...props} />)
          : turns.map((turn, index) => (
          <TurnView
            key={turn.key}
            turn={turn}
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
          />
          ))}
        {turnViews === undefined && !turns.some((turn) => turn.live) ? (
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
        disabled={composerDisabled ?? turnActive}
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
      <StatsFooter stats={stats} session={session} history={history} sandbox={sandbox} outcome={outcome} turnActive={turnActive} liveCounts={liveCounts} />
    </div>
  );
}
