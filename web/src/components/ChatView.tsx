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
  TurnOutcome,
  TurnStats,
} from "../types";
import { filterSlashCommands } from "../slashCommands";
import type { SlashCommand } from "../slashCommands";
import { cx, formatNs, formatTokens, humanKind, statsSummary } from "../format";
import {
  IconAssistant,
  IconCheck,
  IconChevron,
  IconClock,
  IconCopy,
  IconFile,
  IconInfo,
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
  readonly status: "running" | "ok" | "error" | "rejected";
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
  readonly role: Message["role"];
  readonly content: string;
  readonly html: string | null;
  readonly live: boolean;
}

export interface ChatViewProps {
  readonly bootstrap: Bootstrap;
  readonly session: SessionDetail | null;
  readonly loading: boolean;
  readonly messages: readonly DisplayMessage[];
  readonly activity: readonly LiveActivity[];
  readonly plan: PlanData | null;
  readonly question: Question | null;
  readonly streamText: string;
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
  readonly history: HistoryMode;
  readonly onSend: (text: string, model: string) => void;
  readonly onStop: () => void;
  readonly onAnswer: (decision: Decision) => void;
  readonly onRegenerate: () => void;
  readonly onOpenTrajectory: () => void;
}

function ToolLine({ item }: { readonly item: LiveActivity }): React.ReactElement {
  const tone = item.status === "ok" ? "ok" : item.status === "running" ? "run" : "bad";
  return (
    <li className={cx("tool-line", `tool-line--${tone}`)}>
      <span className={cx("tool-line__mark", `tool-line__mark--${tone}`)} aria-hidden="true">
        {item.status === "ok" ? "✓" : item.status === "running" ? "…" : "✗"}
      </span>
      <span className="tool-line__dot" aria-hidden="true" />
      <span className="tool-line__tool">{item.tool}</span>
      <span className="tool-line__summary">{item.summary}</span>
      {item.reason !== null ? <span className="tool-line__reason">{item.reason}</span> : null}
      <span className="tool-line__meta">
        {item.inPlan ? <span className="tag tag--plan">in plan</span> : null}
        {item.status === "rejected" ? <span className="tag tag--warn">rejected</span> : null}
        {item.meta !== null ? <span>{item.meta}</span> : null}
        {item.durationNs !== null ? <span>{formatNs(item.durationNs)}</span> : null}
      </span>
    </li>
  );
}

function ActivityGroup({
  activity,
  busyLabel,
}: {
  readonly activity: readonly LiveActivity[];
  readonly busyLabel: string | null;
}): React.ReactElement | null {
  const [open, setOpen] = React.useState(true);
  if (activity.length === 0 && busyLabel === null) {
    return null;
  }
  const running = activity.filter((item) => item.status === "running").length + (busyLabel !== null ? 1 : 0);
  const failed = activity.filter((item) => item.status === "error" || item.status === "rejected").length;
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
          Activity <span className="muted">{activity.length}</span>
        </span>
        {running > 0 ? (
          <span className="badge badge--active">
            <span className="pulse-dot" aria-hidden="true" /> {busyLabel ?? "working"}
          </span>
        ) : null}
        {failed > 0 ? <span className="badge badge--failed">{failed} rejected</span> : null}
      </button>
      {open ? (
        activity.length > 0 ? (
          <ul className="activity__list">
            {activity.map((item) => (
              <ToolLine key={item.id} item={item} />
            ))}
          </ul>
        ) : (
          <p className="activity__empty">{busyLabel ?? "working"}</p>
        )
      ) : null}
    </section>
  );
}

function PlanCard({ plan }: { readonly plan: PlanData }): React.ReactElement {
  return (
    <section className="card card--plan" aria-label="Proposed plan">
      <header className="card__header">
        <span className="tag tag--plan">plan</span>
        <h2>{plan.summary}</h2>
      </header>
      {plan.preview !== undefined && plan.preview.length > 0 ? <p className="card__preview">{plan.preview}</p> : null}
      <div className="plan-grid">
        {plan.steps !== undefined && plan.steps.length > 0 ? (
          <div className="plan-column">
            <h3>Steps</h3>
            <ol className="plan-steps">
              {plan.steps.map((step, index) => (
                <li key={`${index}-${step}`}>{step}</li>
              ))}
            </ol>
          </div>
        ) : null}
        {plan.files !== undefined && plan.files.length > 0 ? (
          <div className="plan-column">
            <h3>Files</h3>
            <ul className="plan-list">
              {plan.files.map((file) => (
                <li key={file}>
                  <IconFile />
                  <code>{file}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {plan.commands !== undefined && plan.commands.length > 0 ? (
          <div className="plan-column">
            <h3>Commands</h3>
            <ul className="plan-list">
              {plan.commands.map((command) => (
                <li key={command}>
                  <IconTool />
                  <code>{command}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {plan.mcp_tools !== undefined && plan.mcp_tools.length > 0 ? (
          <div className="plan-column">
            <h3>MCP tools</h3>
            <ul className="plan-list">
              {plan.mcp_tools.map((tool) => (
                <li key={tool}>
                  <IconTool />
                  <code>{tool}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {plan.absolute_paths !== undefined && plan.absolute_paths.length > 0 ? (
          <div className="plan-column plan-column--wide">
            <h3>Named write roots</h3>
            <ul className="plan-list">
              {plan.absolute_paths.map((path) => (
                <li key={path}>
                  <IconFile />
                  <code>{path}</code>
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
  const neverAuto = question.kind === "sensitive_write" || question.kind === "run_written_file";
  const tag = QUESTION_TAG[question.kind] ?? humanKind(question.kind);
  const leaves = whatLeaves(question.kind, question.detail);
  const matchedPlan = question.kind === "plan_approval" && plan !== null && planCoversQuestion(question, plan) ? plan : null;
  const numbered = question.kind === "sensitive_write";
  return (
    <section className="card card--question" role="group" aria-label={tag} aria-busy={answering}>
      <header className="card__header">
        <span className="tag tag--ask">{tag}</span>
        <h2>{matchedPlan !== null ? matchedPlan.summary : question.title}</h2>
        {question.default !== undefined && question.default.length > 0 ? (
          <span className="card__default muted">default: {question.default}</span>
        ) : null}
      </header>
      {matchedPlan !== null ? (
        <div className="plan-grid">
          {matchedPlan.steps !== undefined && matchedPlan.steps.length > 0 ? (
            <div className="plan-column">
              <h3>Steps</h3>
              <ol className="plan-steps">
                {matchedPlan.steps.map((step, index) => (
                  <li key={`${index}-${step}`}>{step}</li>
                ))}
              </ol>
            </div>
          ) : null}
          {matchedPlan.files !== undefined && matchedPlan.files.length > 0 ? (
            <div className="plan-column">
              <h3>Files</h3>
              <ul className="plan-list">
                {matchedPlan.files.map((file) => (
                  <li key={file}>
                    <IconFile />
                    <code>{file}</code>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {matchedPlan.commands !== undefined && matchedPlan.commands.length > 0 ? (
            <div className="plan-column">
              <h3>Commands</h3>
              <ul className="plan-list">
                {matchedPlan.commands.map((command) => (
                  <li key={command}>
                    <IconTool />
                    <code>{command}</code>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {matchedPlan.mcp_tools !== undefined && matchedPlan.mcp_tools.length > 0 ? (
            <div className="plan-column">
              <h3>MCP tools</h3>
              <ul className="plan-list">
                {matchedPlan.mcp_tools.map((tool) => (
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
      {question.detail.length > 0 ? (
        <div className="question-preview">
          <span className="question-preview__label muted">{numbered ? "preview (numbered)" : "preview"}</span>
          <pre className="card__detail card__detail--scroll">{numbered ? numberedPreview(question.detail) : question.detail}</pre>
        </div>
      ) : null}
      {question.kind === "outside_plan" ? (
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
        {question.choices.length === 0 ? (
          <p className="muted">No choices were offered by the core.</p>
        ) : (
          question.choices.map((choice) => (
            <button
              key={`${choice.decision}-${choice.label}`}
              type="button"
              className={cx("button", choice.decision === "reject" || choice.decision === "quit" ? "button--ghost" : "button--primary")}
              disabled={answering}
              aria-busy={answering}
              onClick={() => {
                onAnswer(choice.decision);
              }}
            >
              {answering ? "Sending…" : choice.label}
            </button>
          ))
        )}
      </div>
    </section>
  );
}

function AnsweredQuestionCard({ item }: { readonly item: AnsweredQuestionView }): React.ReactElement {
  const tag = QUESTION_TAG[item.question.kind] ?? humanKind(item.question.kind);
  return (
    <section className="card card--answered" aria-label={`Answered: ${tag}`}>
      <span className="tag tag--ask">{tag}</span>
      <span className="answered__title">{item.question.title}</span>
      <span className="badge badge--ok">{item.label}</span>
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
        <pre key={`code-${index}`} className="answer__code">
          <code className={language.length > 0 ? `language-${language}` : undefined}>{code.replace(/\n$/, "")}</code>
        </pre>,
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
  onOpenTrajectory,
}: {
  readonly text: string;
  readonly html: string | null;
  readonly streaming: boolean;
  readonly onCopy: () => void;
  readonly onRegenerate: () => void;
  readonly onOpenTrajectory: () => void;
}): React.ReactElement {
  return (
    <section className={cx("answer", streaming && "answer--streaming")} aria-label="Answer">
      <div className="answer__body">
        {html !== null ? (
          // The server sanitizes this HTML: goldmark with raw HTML and unsafe
          // links disabled, chroma classes only. The browser never parses model
          // HTML anywhere else.
          <div className="markdown" dangerouslySetInnerHTML={{ __html: html }} />
        ) : (
          renderLiveAnswer(text)
        )}
      </div>
      {streaming ? (
        <p className="answer__streaming" role="status">
          streaming…
        </p>
      ) : (
        <div className="action-row">
          <button type="button" className="button button--ghost button--small" onClick={onCopy}>
            <IconCopy /> Copy
          </button>
          <button type="button" className="button button--ghost button--small" onClick={onRegenerate}>
            <IconCheck /> Regenerate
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
  if (notices.length === 0) {
    return null;
  }
  return (
    <ul className="notices" aria-label="Notices">
      {notices.map((notice, index) => (
        <li key={`${index}-${notice.text}`} className={cx("notice", `notice--${notice.level}`)}>
          {notice.level === "warn" || notice.level === "error" ? <IconWarning /> : <IconInfo />}
          <span>{notice.text}</span>
        </li>
      ))}
    </ul>
  );
}

function StatsFooter({
  stats,
  session,
  history,
  outcome,
}: {
  readonly stats: TurnStats | null;
  readonly session: SessionDetail | null;
  readonly history: HistoryMode;
  readonly outcome: TurnOutcome | null;
}): React.ReactElement {
  return (
    <footer className="stats-footer" aria-label="Turn statistics">
      <span className="stats-footer__line">
        {stats !== null ? statsSummary(stats) : session !== null ? `${session.messages.length} messages · ${session.actions.length} actions` : "no turn yet"}
        {outcome !== null ? (
          <>
            {" · "}
            <span
              className={cx("badge", outcome.exitCode === 0 ? "badge--ok" : outcome.exitCode === 6 ? "badge--warn" : "badge--failed")}
              title="last turn exit code"
            >
              {outcome.exitCode === 6 ? `refused · exit ${outcome.exitCode}` : `exit ${outcome.exitCode}`}
            </span>
          </>
        ) : null}
      </span>
      <span className="stats-footer__meta">
        {stats !== null && stats.prompt_tokens !== undefined ? (
          <React.Fragment>
            <IconClock /> {formatTokens(stats.prompt_tokens)} prompt
          </React.Fragment>
        ) : null}
        <span className={cx("badge", history === "saved" ? "badge--ok" : "badge--warn")}>
          {history === "saved" ? "history saved" : "history not saved"}
        </span>
      </span>
    </footer>
  );
}

function MessageRow({ message }: { readonly message: DisplayMessage }): React.ReactElement {
  if (message.role === "user") {
    return (
      <article className="message message--user">
        <div className="message__avatar" aria-hidden="true">
          <IconUser />
        </div>
        <div className="message__body">
          <p>{message.content}</p>
        </div>
      </article>
    );
  }
  if (message.role === "tool") {
    return (
      <article className="message message--tool">
        <IconTerminal />
        <pre>{message.content}</pre>
      </article>
    );
  }
  return (
    <article className="message message--assistant">
      <div className="message__avatar" aria-hidden="true">
        <IconAssistant />
      </div>
      <div className="message__body">
        {message.html !== null ? (
          // Server-sanitized HTML, see AnswerPanel.
          <div className="markdown" dangerouslySetInnerHTML={{ __html: message.html }} />
        ) : (
          <p>{message.content}</p>
        )}
        {message.live ? <span className="tag tag--live">live</span> : null}
      </div>
    </article>
  );
}

function Composer({
  bootstrap,
  models,
  disabled,
  active,
  stopping,
  approvalMode,
  onApprovalChange,
  onSend,
  onStop,
}: {
  readonly bootstrap: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly disabled: boolean;
  readonly active: boolean;
  readonly stopping: boolean;
  readonly approvalMode: ApprovalPolicy;
  readonly onApprovalChange: (mode: ApprovalPolicy) => void;
  readonly onSend: (text: string, model: string) => void;
  readonly onStop: () => void;
}): React.ReactElement {
  const displayModels = models ?? bootstrap.models;
  const [text, setText] = React.useState("");
  const [model, setModel] = React.useState<string>(displayModels[0]?.name ?? "main");
  const [paletteIndex, setPaletteIndex] = React.useState(0);
  const [paletteHidden, setPaletteHidden] = React.useState(false);
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  const suggestions: readonly SlashCommand[] = paletteHidden ? [] : filterSlashCommands(text);
  const canSend = !disabled && text.trim().length > 0;
  React.useEffect(() => {
    setPaletteIndex(0);
  }, [text]);
  const complete = (item: SlashCommand): void => {
    setText(`${item.command} `);
    setPaletteHidden(true);
    textareaRef.current?.focus();
  };
  const submit = (): void => {
    const trimmed = text.trim();
    if (trimmed.length === 0 || disabled) {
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
          {suggestions.map((item, index) => (
            <li key={item.command}>
              <button
                type="button"
                role="option"
                aria-selected={index === paletteIndex}
                className={cx("slash-palette__item", index === paletteIndex && "slash-palette__item--active")}
                onMouseDown={(event: React.MouseEvent<HTMLButtonElement>) => {
                  event.preventDefault();
                  complete(item);
                }}
              >
                <code>{item.command}</code>
                <span>{item.description}</span>
              </button>
            </li>
          ))}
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
              const item = suggestions[Math.min(paletteIndex, suggestions.length - 1)];
              if (item !== undefined) {
                complete(item);
              }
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
          <select
            value={model}
            onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
              setModel(event.target.value);
            }}
            disabled={disabled}
          >
            {displayModels.map((option) => (
              <option key={option.name} value={option.name}>
                {option.model} · {option.name}
                {option.remote ? " · remote" : ""}
              </option>
            ))}
          </select>
        </label>
        <label className="field" title="Sent with the turn: ask keeps every confirmation; all_safe auto-approves safe questions only.">
          <span>Approval</span>
          <select
            value={approvalMode}
            onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
              onApprovalChange(event.target.value === "all_safe" ? "all_safe" : "ask");
            }}
            disabled={disabled}
          >
            <option value="ask">ask</option>
            <option value="all_safe">all_safe</option>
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
  session,
  loading,
  messages,
  activity,
  plan,
  question,
  streamText,
  busyLabel,
  stats,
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
  onOpenTrajectory,
}: ChatViewProps): React.ReactElement {
  const scroller = React.useRef<HTMLDivElement | null>(null);
  const lastCount = messages.length;
  React.useEffect(() => {
    const node = scroller.current;
    if (node !== null) {
      node.scrollTop = node.scrollHeight;
    }
  }, [lastCount, streamText, activity.length, question]);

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

  const lastAssistant = [...messages].reverse().find((message) => message.role === "assistant");
  const copyText = (value: string): void => {
    if (value.length > 0) {
      void navigator.clipboard.writeText(value);
    }
  };

  return (
    <div className="chat-column">
      <div className="chat" ref={scroller} role="log" aria-live="polite" aria-label="Conversation">
        {messages.length === 0 ? (
          <div className="session-intro">
            <h2>{session.title}</h2>
            <p>This session is empty. Ask for an explanation, a change, or a plan.</p>
          </div>
        ) : null}
        {messages.map((message) => (
          <MessageRow key={`${message.seq}-${message.role}`} message={message} />
        ))}
        <ActivityGroup activity={activity} busyLabel={busyLabel} />
        {plan !== null ? <PlanCard plan={plan} /> : null}
        {question !== null ? (
          <QuestionCard question={question} plan={plan} answering={answering} onAnswer={onAnswer} />
        ) : answeredQuestion !== null ? (
          <AnsweredQuestionCard item={answeredQuestion} />
        ) : null}
        {streamText.length > 0 ? (
          <AnswerPanel
            text={streamText}
            html={null}
            streaming={turnActive}
            onCopy={() => {
              copyText(streamText);
            }}
            onRegenerate={onRegenerate}
            onOpenTrajectory={onOpenTrajectory}
          />
        ) : null}
        {!turnActive && lastAssistant !== undefined ? (
          <div className="action-row action-row--history">
            <button
              type="button"
              className="button button--ghost button--small"
              onClick={() => {
                copyText(lastAssistant.content);
              }}
            >
              <IconCopy /> Copy answer
            </button>
            <button type="button" className="button button--ghost button--small" onClick={onRegenerate}>
              <IconCheck /> Regenerate
            </button>
            <button type="button" className="button button--ghost button--small" onClick={onOpenTrajectory}>
              <IconRoute /> View trajectory
            </button>
          </div>
        ) : null}
        <NoticeList notices={notices} />
      </div>
      <Composer
        bootstrap={bootstrap}
        models={bootstrap.models}
        disabled={turnActive}
        active={turnActive}
        stopping={stopping}
        approvalMode={approvalMode}
        onApprovalChange={onApprovalChange ?? (() => undefined)}
        onSend={onSend}
        onStop={onStop}
      />
      <StatsFooter stats={stats} session={session} history={history} outcome={outcome} />
    </div>
  );
}
