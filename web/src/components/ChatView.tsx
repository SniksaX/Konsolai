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
import { cx, formatNs, formatTokens, humanKind, modelDisplayName, modelStatusLabel, statsSummary } from "../format";
import { planPreviewAddsDetail, readPlan, readQuestionLoose, sanitizeReason, toolCallLines, turnOutcomeLabel } from "../live";
import { approvalTooltipFor, shouldRenderAnsweredQuestion, shouldRenderPlanCard, shouldRenderQuestion } from "../approval";
import { isSuppressedFinishReplyText } from "../turnSummary";
import { shouldStickToBottom } from "../layout";
import type { TurnSummary } from "../turnSummary";
import type { LiveState } from "../live";
import { orderLiveChat } from "../chatOrder";
import { plainText } from "../markdown";
import type { FileLinkResolver } from "../markdown";
import { buildAnswerView } from "../answerView";
import type { AnswerFooterFacts, TurnAnswerView, WorkRow } from "../answerView";
import "../styles.css";
import { CodeBlock, MarkdownBlock } from "./CodeBlock";
import { CollapsibleText } from "./CollapsibleText";
import { CommandResults } from "./CommandResultView";
import {
  IconAssistant,
  IconChevron,
  IconClock,
  IconCloud,
  IconCopy,
  IconFile,
  IconInfo,
  IconRegenerate,
  IconRoute,
  IconSend,
  IconStop,
  IconTerminal,
  IconTool,
  IconUser,
  IconWarning,
} from "../icons";

export interface LiveActivity {
  readonly id: string;
  readonly tool: string;
  readonly summary: string;
  readonly status: "running" | "ok" | "error" | "rejected" | "waiting";
  readonly meta: string | null;
  readonly durationNs: number | null;
  readonly reason: string | null;
  readonly inPlan: boolean;
}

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
  readonly history: HistoryMode;
  readonly onSend: (text: string, model: string) => void;
  readonly onStop: () => void;
  readonly onAnswer: (decision: Decision) => void;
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
}

function ToolLine({ item, onFocus }: { readonly item: LiveActivity; readonly onFocus?: () => void }): React.ReactElement | null {
  if (item === null || typeof item !== "object") {
    return null;
  }
  const status =
    item.status === "ok" || item.status === "running" || item.status === "error" || item.status === "rejected" || item.status === "waiting"
      ? item.status
      : "error";
  const tool = safeText(item.tool) || "tool";
  const summary = safeText(item.summary) || tool;
  const reason = safeText(item.reason);
  const meta = safeText(item.meta);
  const durationNs = typeof item.durationNs === "number" && Number.isFinite(item.durationNs) ? item.durationNs : null;
  const tone = status === "ok" ? "ok" : status === "running" || status === "waiting" ? "run" : "bad";
  return (
    <li className={cx("tool-line", `tool-line--${tone}`)}>
      <span className={cx("tool-line__mark", `tool-line__mark--${tone}`)} aria-hidden="true">
        {status === "ok" ? "✓" : status === "waiting" ? "?" : status === "running" ? "…" : "✗"}
      </span>
      <span className="tool-line__dot" aria-hidden="true" />
      {onFocus !== undefined && status === "running" ? (
        <button type="button" className="tool-line__focus" onClick={onFocus} aria-label={`Show the running ${tool}`}>
          <span className="tool-line__tool">{tool}</span>
          <span className="tool-line__summary">{summary}</span>
        </button>
      ) : (
        <>
          <span className="tool-line__tool">{tool}</span>
          <span className="tool-line__summary">{summary}</span>
        </>
      )}
      {status === "waiting" ? <span className="tool-line__waiting">waiting for your answer</span> : null}
      {reason.length > 0 ? <span className="tool-line__reason">{reason}</span> : null}
      <span className="tool-line__meta">
        {item.inPlan === true ? <span className="tag tag--plan">in plan</span> : null}
        {status === "rejected" ? <span className="tag tag--warn">rejected</span> : null}
        {meta.length > 0 ? <span>{meta}</span> : null}
        {durationNs !== null ? <span>{formatNs(durationNs)}</span> : null}
      </span>
    </li>
  );
}

function ActivityGroup({
  activity,
  busyLabel,
  onOpenChanges,
  onFocusRunning,
}: {
  readonly activity: readonly LiveActivity[];
  readonly busyLabel: string | null;
  readonly onOpenChanges?: () => void;
  /** R13: click a running tool line to focus the running details. */
  readonly onFocusRunning?: () => void;
}): React.ReactElement | null {
  const [open, setOpen] = React.useState(true);
  const items = safeArray(activity).filter((item): item is LiveActivity => item !== null && typeof item === "object");
  const label = safeText(busyLabel) || null;
  if (items.length === 0 && label === null) {
    return null;
  }
  const running = items.filter((item) => item.status === "running").length + (label !== null ? 1 : 0);
  const failed = items.filter((item) => item.status === "error" || item.status === "rejected").length;
  return (
    <section className="activity" aria-label="Tool activity">
      <button
        type="button"
        className="activity__header"
        onClick={() => {
          setOpen((value) => !value);
        }}
        aria-expanded={open}
      >
        <IconChevron className={cx("chevron", open && "chevron--open")} />
        <span className="activity__title">
          Activity <span className="muted">{items.length}</span>
        </span>
        {running > 0 ? (
          <span className="badge badge--active">
            <span className="pulse-dot" aria-hidden="true" /> {label ?? "working"}
          </span>
        ) : null}
        {failed > 0 ? <span className="badge badge--failed">{failed} rejected</span> : null}
      </button>
      {open ? (
        items.length > 0 ? (
          <ul className="activity__list">
            {items.map((item, index) => (
              <ToolLine
                key={safeText(item.id) || `activity-${index}`}
                item={item}
                {...(onFocusRunning !== undefined ? { onFocus: onFocusRunning } : {})}
              />
            ))}
          </ul>
        ) : (
          <p className="activity__empty">{label ?? "working"}</p>
        )
      ) : null}
      {onOpenChanges !== undefined && items.some((item) => item.tool === "file" || item.tool === "diff") ? (
        <div className="activity__footer">
          <button type="button" className="button button--ghost button--small" onClick={onOpenChanges}>
            View changes
          </button>
        </div>
      ) : null}
    </section>
  );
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

// A plan_approval question already renders the plan grid; the standalone plan
// card would show the same plan twice.
function questionUsesPlan(question: Question | null, plan: PlanData | null): boolean {
  if (question === null || plan === null || question.kind !== "plan_approval") {
    return false;
  }
  const safePlan = readPlan(plan);
  return safePlan !== null && planCoversQuestion(readQuestionLoose(question), safePlan);
}

function QuestionCard({
  question,
  plan,
  answering,
  onAnswer,
}: {
  readonly question: Question;
  readonly plan: PlanData | null;
  readonly answering: boolean;
  readonly onAnswer: (decision: Decision) => void;
}): React.ReactElement {
  // Defensive read: a malformed or unknown-kind question still renders a
  // generic card with a heading and its offered choices instead of throwing.
  const safe = readQuestionLoose(question);
  const kind = safe.kind;
  const title = safeText(safe.title).trim();
  const detail = safeText(safe.detail);
  const choices = safeArray(safe.choices).filter(
    (choice) => choice !== null && typeof choice === "object" && safeText(choice.label).length > 0,
  );
  const neverAuto = kind === "sensitive_write" || kind === "run_written_file";
  const tag = QUESTION_TAG[kind] ?? (safeText(kind).length > 0 ? humanKind(kind) : "Question");
  const leaves = whatLeaves(kind, detail);
  const safePlan = readPlan(plan);
  const matchedPlan =
    kind === "plan_approval" && safePlan !== null && planCoversQuestion(safe, safePlan) ? safePlan : null;
  const numbered = kind === "sensitive_write";
  return (
    <section className="card card--question" role="group" aria-label={tag} aria-busy={answering}>
      <header className="card__header">
        <span className="tag tag--ask">{tag}</span>
        <h2>{matchedPlan !== null ? safeText(matchedPlan.summary) : title.length > 0 ? title : "Confirmation required"}</h2>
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
          <pre className="card__detail card__detail--scroll">{numbered ? numberedPreview(detail) : detail}</pre>
        </div>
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
          choices.map((choice) => (
            <button
              key={`${safeText(choice.decision)}-${safeText(choice.label)}`}
              type="button"
              className={cx(
                "button",
                choice.decision === "reject" || choice.decision === "quit" || choice.decision === "no"
                  ? "button--ghost"
                  : "button--primary",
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
  return (
    <section className="card card--answered" aria-label={`Answered: ${tag}`}>
      <span className="tag tag--ask">{tag}</span>
      <span className="answered__title">{safeText(safe.title)}</span>
      <span className="badge badge--ok">{safeText(item?.label) || "answered"}</span>
    </section>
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
  onCopy,
  onRegenerate,
  regenerating = false,
  turnActive = false,
  regenerateUnavailable = false,
  workspaceRoot = "",
  onOpenFile,
  resolveFileLinks,
  onOpenTrajectory,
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
  const copyValue = safeHtml.length > 0 ? plainText(safeHtml) : safeAnswerText;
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
      ) : (
        <div className="action-row">
          <button type="button" className="button button--ghost button--small" onClick={() => onCopy(copyValue)}>
            <IconCopy /> Copy
          </button>
          <button
            type="button"
            className="button button--ghost button--small"
            onClick={onRegenerate}
            disabled={regenerating || turnActive || regenerateUnavailable}
            aria-busy={regenerating}
            title={regenerateUnavailable ? "Regenerate is not available on this server" : undefined}
          >
            <IconRegenerate className="regenerate-icon" /> {regenerating ? "Regenerating…" : "Regenerate"}
          </button>
          <button type="button" className="button button--ghost button--small" onClick={onOpenTrajectory}>
            <IconRoute /> View trajectory
          </button>
        </div>
      )}
    </section>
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
            outcome.status === "refused"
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
              className={cx("badge", safeOutcome.exitCode === 0 ? "badge--ok" : safeOutcome.exitCode === 6 ? "badge--warn" : "badge--failed")}
              title={turnOutcomeLabel(safeOutcome)}
            >
              {safeOutcome.exitCode === 6 ? `refused · exit ${safeOutcome.exitCode}` : `exit ${safeOutcome.exitCode}`}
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
  return chip === "ok" ? "done" : chip;
}

function WorkRowLine({
  row,
  onOpenFile,
}: {
  readonly row: WorkRow;
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
}): React.ReactElement {
  const [expanded, setExpanded] = React.useState(false);
  const [showAll, setShowAll] = React.useState(false);
  const detailLines = row.detail.length > 0 ? row.detail.split("\n") : [];
  const openFile = (): void => {
    if (row.filePath !== undefined && onOpenFile !== undefined) {
      onOpenFile(row.filePath, row.lineStart ?? null, row.lineEnd ?? null);
    }
  };
  if (row.narration === true) {
    return (
      <li>
        <p className="work-row work-row--narration">{row.target}</p>
      </li>
    );
  }
  const content = (
    <>
      <span className="work-row__verb">{row.verb}</span>
      <span className="work-row__target">{row.target}</span>
      {row.status !== "ok" ? <span className="work-row__status">{row.status}</span> : null}
    </>
  );
  const className = cx("work-row", `work-row--${row.kind}`, `work-row--${row.status}`);
  return (
    <li>
      {detailLines.length > 0 ? (
        <button
          type="button"
          className={className}
          aria-expanded={expanded}
          onClick={() => {
            setExpanded((value) => !value);
          }}
        >
          {content}
        </button>
      ) : row.filePath !== undefined && row.filePath.length > 0 && onOpenFile !== undefined ? (
        <button type="button" className={className} onClick={openFile}>
          {content}
        </button>
      ) : (
        <div className={className}>{content}</div>
      )}
      {expanded && detailLines.length > 0 ? (
        <>
          <pre className="work-row__detail">{showAll ? detailLines.join("\n") : detailLines.slice(0, 40).join("\n")}</pre>
          {detailLines.length > 40 ? (
            <button
              type="button"
              className="button button--ghost button--small"
              onClick={() => {
                setShowAll((value) => !value);
              }}
            >
              {showAll ? "Show less" : "Show all"}
            </button>
          ) : null}
        </>
      ) : null}
    </li>
  );
}

/**
 * WorkCard is the one collapsible Work block: a running header (spinner, elapsed,
 * actions, current action) or the finished summary line with its status chip.
 * Running work is expanded with the last four rows; the end collapses it unless
 * the turn failed, and a user toggle wins for the rest of the session.
 */
function WorkCard({
  view,
  onOpenFile,
  children,
}: {
  readonly view: TurnAnswerView;
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  readonly children?: React.ReactNode;
}): React.ReactElement | null {
  // A stored turn is complete when it reaches the page, so its Work starts
  // expanded (the user can collapse it); a live turn auto-collapses at the end.
  const [open, setOpen] = React.useState(view.open || view.rows.length === 0 || !view.header.running);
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
    wasRunning.current = view.header.running;
  }, [view.header.running, view.header.chip]);
  if (view.rows.length === 0 && view.header.actionCount === 0) {
    return <>{children}</>;
  }
  return (
    <section className={cx("work", `work--${view.header.chip}`)} aria-label="Work">
      <button
        type="button"
        className="work__header"
        aria-expanded={open}
        onClick={() => {
          userToggled.current = true;
          setOpen((value) => !value);
        }}
      >
        {view.header.running ? (
          <span className="work__spinner" aria-hidden="true" />
        ) : (
          <IconChevron className={cx("chevron", open && "chevron--open")} />
        )}
        <span className="work__title">{view.header.title}</span>
        <span className={cx("work-chip", `work-chip--${view.header.chip}`)}>{chipLabel(view.header.chip)}</span>
        {view.header.currentAction.length > 0 ? <span className="work__current">{view.header.currentAction}</span> : null}
      </button>
      {open ? (
        <div className="work__body">
          {children}
          {view.rows.length > 0 ? (
            <ul className="work__row-list">
              {view.visibleRows.map((row) => (
                <WorkRowLine key={row.id} row={row} {...(onOpenFile !== undefined ? { onOpenFile } : {})} />
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}

function AnswerFooter({
  facts,
  onCopy,
}: {
  readonly facts: AnswerFooterFacts;
  readonly onCopy: (value: string) => void;
}): React.ReactElement {
  return (
    <footer className="answer-footer" aria-label="Answer details">
      <button type="button" className="button button--ghost button--small" onClick={() => onCopy(facts.markdownSource)}>
        <IconCopy /> Copy answer
      </button>
      {facts.model.length > 0 ? <span className="answer-footer__model">{facts.model}</span> : null}
      {facts.promptTokens !== null ? <span>{facts.promptTokens} prompt</span> : null}
      {facts.completionTokens !== null ? <span>{facts.completionTokens} completion</span> : null}
      <span>{facts.durationLabel}</span>
      {facts.time.length > 0 ? <span>{facts.time}</span> : null}
    </footer>
  );
}

function turnDurationLabel(durationMs: number | null): string {
  if (durationMs === null || !Number.isFinite(durationMs) || durationMs < 0) {
    return "";
  }
  if (durationMs < 1000) {
    return `${Math.round(durationMs)} ms`;
  }
  return `${Math.round(durationMs / 100) / 10} s`;
}

/** WEB-24 F12: the stored turn summary card. Missing values are omitted. */
function TurnSummaryCard({
  summary,
  onOpenChanges,
}: {
  readonly summary: TurnSummary;
  readonly onOpenChanges?: () => void;
}): React.ReactElement | null {
  if (!summary.hasData) {
    return null;
  }
  const duration = turnDurationLabel(summary.durationMs);
  const tokens =
    summary.totalTokens !== null
      ? `${formatTokens(summary.totalTokens)} tokens`
      : summary.completionTokens !== null
        ? `${formatTokens(summary.completionTokens)} completion tokens`
        : "";
  return (
    <section className="card card--turn-summary" aria-label="Turn summary">
      <header className="turn-summary__head">
        <h3>Turn summary</h3>
        <span className="muted">
          {[duration, tokens].filter((part) => part.length > 0).join(" · ")}
        </span>
      </header>
      {summary.files.length > 0 ? (
        <div className="turn-summary__section">
          <h4>Files</h4>
          <ul className="turn-summary__files">
            {summary.files.map((file) => (
              <li key={file.path}>
                <code className="turn-summary__path">{file.path}</code>
                <span className="ok-text">+{file.added}</span>
                <span className="bad-text">−{file.removed}</span>
                {file.isNew ? <span className="tag tag--plan">new</span> : null}
                {file.isDeleted ? <span className="tag tag--warn">deleted</span> : null}
                {onOpenChanges !== undefined ? (
                  <button
                    type="button"
                    className="button button--ghost button--small"
                    aria-label={`Open the Changes tab for ${file.path}`}
                    onClick={onOpenChanges}
                  >
                    Changes
                  </button>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {summary.commands.length > 0 ? (
        <div className="turn-summary__section">
          <h4>Commands</h4>
          <ul className="turn-summary__commands">
            {summary.commands.map((command, index) => (
              <li key={`${command.label}-${index}`}>
                <code>{command.label}</code>
                {command.exitCode !== null ? (
                  <span className={cx("badge", command.exitCode === 0 ? "badge--ok" : "badge--failed")}>
                    exit {command.exitCode}
                  </span>
                ) : command.failed ? (
                  <span className="badge badge--failed">failed</span>
                ) : (
                  <span className="badge badge--muted">exit not recorded</span>
                )}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {summary.tests.length > 0 ? (
        <div className="turn-summary__section">
          <h4>Tests</h4>
          <ul className="turn-summary__tests">
            {summary.tests.map((test) => (
              <li key={test.label}>
                <span className={cx("badge", test.status === "passed" ? "badge--ok" : test.status === "failed" ? "badge--failed" : "badge--muted")}>
                  {test.status}
                </span>
                <span>{test.label}</span>
                {test.detail.length > 0 ? <span className="muted">{test.detail}</span> : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </section>
  );
}

function MessageRow({
  message,
  workspaceRoot = "",
  onOpenFile,
  resolveFileLinks,
}: {
  readonly message: DisplayMessage;
  readonly workspaceRoot?: string;
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  readonly resolveFileLinks?: FileLinkResolver;
}): React.ReactElement | null {
  const role = safeText(message?.role);
  const content = safeText(message?.content);
  const html = safeText(message?.html);
  const live = message?.live === true;
  const toolLines = toolCallLines(message?.toolCalls);
  if (role === "summary") {
    // WEB-24 F12: the synthetic "not executed: turn ended" reply and Track F's
    // "turn ended before the finish call was executed" reply are never rows;
    // a real legacy finish summary renders IN FULL, never truncated.
    if (isSuppressedFinishReplyText(content)) {
      return null;
    }
    return (
      <article className="message message--summary" aria-label="Finish summary">
        <span className="tag tag--plan">summary</span>
        <div className="message__body message__body--finish">
          {html.length > 0 ? (
            <MarkdownBlock
              html={html}
              {...(workspaceRoot.length > 0 ? { workspaceRoot } : {})}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ) : (
            renderLiveAnswer(content)
          )}
        </div>
      </article>
    );
  }
  if (role === "system") {
    // An internal reminder is never the user's words: it renders as a small
    // muted note and never as a user bubble.
    const note = content.includes("propose_plan")
      ? "the agent was reminded to propose a plan"
      : "an internal reminder was sent to the agent";
    return (
      <article className="message message--note" aria-label="Internal note">
        <span className="muted">{note}</span>
      </article>
    );
  }
  if (role === "user") {
    return (
      <article className="message message--user">
        <div className="message__avatar" aria-hidden="true">
          <IconUser />
        </div>
        <div className="message__body">
          <p>{content.length > 0 ? content : "(empty message)"}</p>
        </div>
      </article>
    );
  }
  if (role === "tool") {
    return (
      <article className="message message--tool">
        <IconTerminal />
        <CollapsibleText
          text={content.length > 0 ? content : "(no output recorded)"}
          serverTruncated={message?.serverTruncated === true}
          label="tool output"
        />
      </article>
    );
  }
  // C5: a tool-call-only assistant message (empty content, no HTML) is a
  // compact tool line list, not an empty assistant bubble.
  if (content.trim().length === 0 && html.length === 0) {
    if (toolLines.length === 0) {
      return null;
    }
    return (
      <article className="message message--assistant message--tools">
        <div className="message__avatar" aria-hidden="true">
          <IconAssistant />
        </div>
        <div className="message__body message__body--tools">
          <ul className="tool-call-list" aria-label="Tool calls">
            {toolLines.map((line) => (
              <li key={line.id} className="tool-line tool-line--ok">
                <span className="tool-line__mark tool-line__mark--ok" aria-hidden="true">
                  ✓
                </span>
                <span className="tool-line__tool">{line.name === "finish" ? "summary" : line.name}</span>
                {line.summary.length > 0 ? <span className="tool-line__summary">{line.summary}</span> : null}
              </li>
            ))}
          </ul>
          {live ? <span className="tag tag--live">live</span> : null}
        </div>
      </article>
    );
  }
  return (
    <article className="message message--assistant">
      <div className="message__avatar" aria-hidden="true">
        <IconAssistant />
      </div>
      <div className="message__body">
        {html.length > 0 ? (
          // Server-sanitized markdown; fenced code becomes copyable CodeBlocks.
          <MarkdownBlock
            html={html}
            {...(workspaceRoot.length > 0 ? { workspaceRoot } : {})}
            {...(onOpenFile !== undefined ? { onOpenFile } : {})}
            {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
          />
        ) : (
          <p>{content.length > 0 ? content : "(empty message)"}</p>
        )}
        {live ? <span className="tag tag--live">live</span> : null}
      </div>
    </article>
  );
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
  onSend,
  onStop,
  onRunCommand,
  onTerminalCommand,
  onUnknownCommand,
  initialText = "",
}: {
  readonly bootstrap: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly disabled: boolean;
  readonly active: boolean;
  readonly stopping: boolean;
  readonly approvalMode: ApprovalPolicy;
  readonly commands?: readonly CommandInfo[];
  readonly onApprovalChange: (mode: ApprovalPolicy) => void;
  readonly onSend: (text: string, model: string) => void;
  readonly onStop: () => void;
  readonly onRunCommand?: (name: string, args: readonly string[]) => void;
  readonly onDismissCommandRun?: (id: string) => void;
  readonly onTerminalCommand?: (command: CommandInfo) => void;
  readonly onUnknownCommand?: (name: string) => void;
  /** Testable initial draft; the page always starts empty. */
  readonly initialText?: string;
}): React.ReactElement {
  const displayModels = safeArray(models ?? bootstrap.models).filter(
    (option): option is ModelInfo => option !== null && typeof option === "object",
  );
  const firstModel: ModelInfo | null = displayModels.length > 0 ? (displayModels[0] ?? null) : null;
  const [text, setText] = React.useState(initialText ?? "");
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
        }}
        onKeyDown={(event: React.KeyboardEvent<HTMLTextAreaElement>) => {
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
  messages,
  activity,
  workspaceRoot = "",
  onOpenFile,
  resolveFileLinks,
  plan,
  question,
  planApproved = false,
  live,
  turnSummary = null,
  regenerateUnavailable = false,
  streamText,
  busyLabel,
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
  loadingOlder = false,
  onLoadOlder,
}: ChatViewProps): React.ReactElement {
  const scroller = React.useRef<HTMLDivElement | null>(null);
  // WEB-28 Q17: only follow new deltas while the user was already at the
  // bottom; sending always re-sticks.
  const stickToBottom = React.useRef(true);
  const rows = safeArray(messages);
  const activityItems = safeArray(activity);
  const lastCount = rows.length;
  const commandRunCount = safeArray(commandRuns).length;
  React.useEffect(() => {
    const node = scroller.current;
    if (node !== null && stickToBottom.current) {
      node.scrollTop = node.scrollHeight;
    }
  }, [lastCount, streamText, activityItems.length, question, commandRunCount]);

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

  const orderedLiveItems = turnActive && live !== undefined ? orderLiveChat(live, planApproved) : [];
  const title = safeText(session.title).trim().length > 0 ? safeText(session.title) : "Untitled session";
  const lastAssistant = [...rows].reverse().find((message) => safeText(message?.role) === "assistant");
  const copyValue = (value: string): void => {
    void copyText(value);
  };

  // WEB-32 A1: one pure model feeds the live and the stored render path.
  const lastAssistantHtml = lastAssistant !== undefined ? safeText(lastAssistant.html) : "";
  const answerMarkdown =
    lastAssistant !== undefined
      ? lastAssistantHtml.length > 0
        ? plainText(lastAssistantHtml)
        : safeText(lastAssistant.content)
      : turnActive
        ? safeText(streamText)
        : "";
  const modelName = safeText(safeArray(models ?? bootstrap.models)[0]?.model);
  const liveAnswers: string[] = [];
  for (const item of orderedLiveItems) {
    if (item.kind === "answer") {
      liveAnswers.push(item.text);
    }
  }
  const workView = buildAnswerView({
    sessionId: safeText(session.id),
    actions: safeArray(session.actions),
    liveActivity: activityItems
      .filter((item): item is LiveActivity => item !== null && typeof item === "object")
      .map((item) => ({
      id: safeText(item.id),
      tool: safeText(item.tool),
      summary: safeText(item.summary),
      status: safeText(item.status),
      durationNs: typeof item.durationNs === "number" ? item.durationNs : null,
      reason: safeText(item.reason),
    })),
    turnActive,
    outcome:
      outcome !== null && outcome !== undefined
        ? {
            status: outcome.status,
            exitCode: outcome.exitCode,
            ...(safeText(outcome.reason).length > 0 ? { reason: safeText(outcome.reason) } : {}),
          }
        : null,
    turnSummary:
      turnSummary !== null && turnSummary !== undefined
        ? { files: safeArray(turnSummary.files), durationMs: turnSummary.durationMs }
        : null,
    model: modelName,
    finishedAt:
      safeText(session.updated_at).length > 0 && Number.isFinite(Date.parse(safeText(session.updated_at)))
        ? new Date(safeText(session.updated_at))
        : null,
    answerMarkdown,
    currentAction: safeText(busyLabel),
    busyLabel,
    stats,
    durationMs: turnSummary !== null && turnSummary !== undefined ? turnSummary.durationMs : null,
  });
  const storedAnswer = turnActive ? undefined : lastAssistant;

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
          stickToBottom.current = shouldStickToBottom(node.scrollTop, node.clientHeight, node.scrollHeight);
        }}
      >
        {hasOlder && onLoadOlder !== undefined ? (
          <div className="chat__older">
            <button
              type="button"
              className="button button--ghost button--small"
              onClick={onLoadOlder}
              disabled={loadingOlder}
              aria-busy={loadingOlder}
            >
              {loadingOlder ? "Loading older messages…" : "Load older messages"}
            </button>
          </div>
        ) : null}
        {rows.length === 0 ? (
          <div className="session-intro">
            <h2>{title}</h2>
            <p>This session is empty. Ask for an explanation, a change, or a plan.</p>
          </div>
        ) : null}
        {rows
          .filter((message) => safeText(message?.role) !== "assistant")
          .map((message, index) => (
            <MessageRow
              key={`${safeText(message?.seq)}-${safeText(message?.role)}-${index}`}
              message={message}
              workspaceRoot={workspaceRoot}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ))}
        <WorkCard view={workView} {...(onOpenFile !== undefined ? { onOpenFile } : {})}>
          {rows
            .filter((message) => safeText(message?.role) === "assistant" && toolCallLines(message?.toolCalls).length > 0)
            .map((message, index) => (
              <MessageRow
                key={`work-${safeText(message?.seq)}-${index}`}
                message={message}
                workspaceRoot={workspaceRoot}
                {...(onOpenFile !== undefined ? { onOpenFile } : {})}
                {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
              />
            ))}
        <ActivityGroup
          activity={activityItems}
          busyLabel={busyLabel}
          {...(onOpenChanges !== undefined ? { onOpenChanges } : {})}
          {...(onFocusRunning !== undefined ? { onFocusRunning } : {})}
        />
        <CommandResults
          runs={safeArray(commandRuns)}
          {...(onDismissCommandRun !== undefined ? { onDismiss: onDismissCommandRun } : {})}
        />
        {orderedLiveItems.length > 0 ? (
          <div className="chat-live-timeline" aria-label="Chronological activity">
            {orderedLiveItems.map((item, index) => {
              if (item.kind === "tool") {
                return (
                  <ul key={`tool-${item.item.id}-${index}`} className="activity__list activity__list--ordered">
                    <ToolLine item={item.item} {...(onFocusRunning !== undefined ? { onFocus: onFocusRunning } : {})} />
                  </ul>
                );
              }
              if (item.kind === "plan") {
                // WEB-24 F8: an all_safe session auto-answers the plan, so no
                // plan card/approved line is painted for it.
                if (!shouldRenderPlanCard(approvalMode)) {
                  return null;
                }
                return planApproved ? (
                  <PlanApprovedCard key={`plan-${index}`} plan={item.plan} />
                ) : (
                  <PlanCard key={`plan-${index}`} plan={item.plan} />
                );
              }
              if (item.kind === "question") {
                // WEB-24 F8: under Don't ask the core auto-answers everything
                // except the four never-auto kinds; a stale frame must not show
                // a card the user must not see.
                if (!shouldRenderQuestion(item.question.kind, approvalMode)) {
                  return null;
                }
                return (
                  <QuestionCard
                    key={`question-${item.question.question_id}-${index}`}
                    question={item.question}
                    plan={plan}
                    answering={answering}
                    onAnswer={onAnswer}
                  />
                );
              }
              if (item.kind === "answered") {
                if (!shouldRenderAnsweredQuestion(item.question.kind, approvalMode)) {
                  return null;
                }
                // A plan approval collapses into the plan line above (R4).
                return item.question.kind === "plan_approval" ? null : (
                  <AnsweredQuestionCard key={`answered-${index}`} item={{ question: item.question, label: item.label }} />
                );
              }
              // The answer is rendered after the Work card, never inside it.
              return null;
            })}
          </div>
        ) : (
          <>
            {plan !== null && shouldRenderPlanCard(approvalMode) && !questionUsesPlan(question, plan) ? (
              planApproved ? <PlanApprovedCard plan={plan} /> : <PlanCard plan={plan} />
            ) : null}
            {question !== null && shouldRenderQuestion(question.kind, approvalMode) ? (
              <QuestionCard question={question} plan={plan} answering={answering} onAnswer={onAnswer} />
            ) : answeredQuestion !== null && shouldRenderAnsweredQuestion(answeredQuestion.question.kind, approvalMode) ? (
              <AnsweredQuestionCard item={answeredQuestion} />
            ) : null}
          </>
        )}
        </WorkCard>
        <section className="answer-block" aria-label="Answer">
          {workView.failureReason !== null ? (
            <div className="answer__failure" role="alert">
              <strong>Turn failed</strong>
              <span>{workView.failureReason}</span>
            </div>
          ) : null}
          {liveAnswers.map((text, index) => (
            <AnswerPanel
              key={`live-answer-${index}`}
              regenerating={regenerating}
              regenerateUnavailable={regenerateUnavailable}
              turnActive={false}
              text={text}
              html={null}
              streaming={false}
              onCopy={copyValue}
              onRegenerate={onRegenerate}
              onOpenTrajectory={onOpenTrajectory}
              workspaceRoot={workspaceRoot}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ))}
          {turnActive && safeText(streamText).length > 0 ? (
            <AnswerPanel
              regenerating={regenerating}
              regenerateUnavailable={regenerateUnavailable}
              turnActive={turnActive}
              text={safeText(streamText)}
              html={null}
              streaming={turnActive}
              onCopy={copyValue}
              onRegenerate={onRegenerate}
              onOpenTrajectory={onOpenTrajectory}
              workspaceRoot={workspaceRoot}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ) : null}
          {storedAnswer !== undefined && safeText(storedAnswer.html).length > 0 ? (
            <AnswerPanel
              regenerating={regenerating}
              regenerateUnavailable={regenerateUnavailable}
              turnActive={turnActive}
              text={plainText(safeText(storedAnswer.html))}
              html={safeText(storedAnswer.html)}
              streaming={false}
              onCopy={copyValue}
              onRegenerate={onRegenerate}
              onOpenTrajectory={onOpenTrajectory}
              workspaceRoot={workspaceRoot}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ) : storedAnswer !== undefined && safeText(storedAnswer.content).length > 0 ? (
            <AnswerPanel
              regenerating={regenerating}
              regenerateUnavailable={regenerateUnavailable}
              turnActive={turnActive}
              text={safeText(storedAnswer.content)}
              html={null}
              streaming={false}
              onCopy={copyValue}
              onRegenerate={onRegenerate}
              onOpenTrajectory={onOpenTrajectory}
              workspaceRoot={workspaceRoot}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ) : !turnActive && liveAnswers.length === 0 && safeText(streamText).length > 0 ? (
            <AnswerPanel
              regenerating={regenerating}
              regenerateUnavailable={regenerateUnavailable}
              turnActive={false}
              text={safeText(streamText)}
              html={null}
              streaming={false}
              onCopy={copyValue}
              onRegenerate={onRegenerate}
              onOpenTrajectory={onOpenTrajectory}
              workspaceRoot={workspaceRoot}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(resolveFileLinks !== undefined ? { resolveFileLinks } : {})}
            />
          ) : null}
          {!turnActive ? <AnswerFooter facts={workView.footer} onCopy={copyValue} /> : null}
        </section>
        {!turnActive ? <TurnSummaryCard summary={turnSummary ?? { files: [], commands: [], tests: [], durationMs: null, promptTokens: null, completionTokens: null, totalTokens: null, hasData: false }} onOpenChanges={onOpenChanges} /> : null}
        {!turnActive && lastAssistant !== undefined ? (
          <div className="action-row action-row--history">
            <button
              type="button"
              className="button button--ghost button--small"
              onClick={() => {
                const stored = safeText(lastAssistant.html);
                copyValue(stored.length > 0 ? plainText(stored) : safeText(lastAssistant.content));
              }}
            >
              <IconCopy /> Copy answer
            </button>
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
            <button type="button" className="button button--ghost button--small" onClick={onOpenTrajectory}>
              <IconRoute /> View trajectory
            </button>
          </div>
        ) : null}
        <NoticeList notices={safeArray(notices)} />
      </div>
      <Composer
        bootstrap={bootstrap}
        models={models ?? bootstrap.models}
        disabled={turnActive}
        active={turnActive}
        stopping={stopping}
        approvalMode={approvalMode}
        onApprovalChange={onApprovalChange ?? (() => undefined)}
        onSend={(text: string, model: string) => {
          stickToBottom.current = true;
          const node = scroller.current;
          if (node !== null) {
            node.scrollTop = node.scrollHeight;
          }
          onSend(text, model);
        }}
        onStop={onStop}
        {...(commands !== undefined ? { commands } : {})}
        {...(onRunCommand !== undefined ? { onRunCommand } : {})}
        {...(onTerminalCommand !== undefined ? { onTerminalCommand } : {})}
        {...(onUnknownCommand !== undefined ? { onUnknownCommand } : {})}
      />
      <StatsFooter
        stats={stats}
        session={session}
        history={history}
        outcome={outcome}
        turnActive={turnActive}
        liveCounts={liveCounts}
      />
    </div>
  );
}
