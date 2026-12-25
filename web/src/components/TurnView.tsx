import * as React from "react";
import type { ApprovalPolicy } from "../types";
import { cx, formatTokens } from "../format";
import { answerHtmlFromMarkdown, plainText } from "../markdown";
import type { FileLinkResolver } from "../markdown";
import type { AnswerFooterFacts, TurnAnswerView, WorkRow } from "../answerView";
import { formatDurationShort } from "../answerView";
import { folderText } from "../diff";
import { FILE_GROUP_THRESHOLD, groupSummaryFiles, openablePath } from "../workSummary";
import type { SummaryCommand, SummaryFile } from "../workSummary";
import { shouldRenderPlanCard } from "../approval";
import { mentionSegments } from "../mention";
import { agentChatRow } from "../agents";
import type { LiveAgent } from "../agents";
import { AgentChatLine } from "./AgentsSection";
import { CodeBlock, CopyButton, MarkdownBlock } from "./CodeBlock";
import { CollapsibleText } from "./CollapsibleText";
import { DiffBlock } from "./DiffBlock";
import { ToolResult } from "./ToolResult";
import { filterWorkRows, firstFailedRow, groupWorkRows, isWorkGroup, nextNavIndex, rateLimitSummary, rowDomId, rowFailed, rowKey, thinkingHeadline } from "../transcript";
import type { WorkRowGroup } from "../transcript";
import { countOf } from "../review";
import { Glyph } from "../glyphs";
import type { TurnEnd } from "../turnEnd";
import { rateLimitSpanText } from "../trajectory";
import type { StoredClarify, StoredPlan } from "../conversation";
import type { TurnView as LeadTurn } from "../conversation";
import {
  IconChevron,
  IconClock,
  IconCopy,
  IconFolder,
  IconInfo,
  IconRegenerate,
  IconRoute,
  IconSearch,
  IconWarning,
} from "../icons";

// Public re-exports kept for existing imports (ChatView re-exports too).
export { answerHtmlFromMarkdown } from "../markdown";

// WEB-33 group 3d step 1: the lead turn renderer, extracted verbatim from
// ChatView. ChatView keeps building the turns, cards and notes; this component
// only presents one turn. Moving the Work card, the Answer panel and the
// footer here keeps TurnView free of a ChatView import (no cycle); ChatView
// re-exports the public components the tests and AgentView already import.

function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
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





function chipLabel(chip: TurnAnswerView["header"]["chip"]): string {
  return chip === "ok" ? "done" : chip === "warnings" ? "done with warnings" : chip;
}

type OpenFile = (path: string, lineStart: number | null, lineEnd: number | null) => void;

/** clickOpens leaves the click to a button in the row, and to marked text. */
function clickOpens(event: React.MouseEvent<HTMLElement>): boolean {
  const target = event.target as HTMLElement | null;
  return target?.closest("button, a") === null && (window.getSelection()?.isCollapsed ?? true);
}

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
  const className = cx("work-row", `work-row--${row.kind}`, `work-row--${row.status}`, expandable && "work-row--opens");
  // The diff of an edit says more than the tool's own line.
  const detail = hasDiff && row.status === "ok" ? "" : row.detail;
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
  const mark = row.running ? "run" : row.status === "ok" ? "ok" : row.status === "waiting" ? "warn" : "bad";
  const facts = (
    <span className={cx("work-row__side", `work-row__side--${row.status}`)}>
      {row.place === "network" || row.place === "host" ? (
        <span className={`work-row__place--${row.place}`}>{row.place === "network" ? "network" : "outside the sandbox"}</span>
      ) : null}
      {row.added !== undefined ? <span className="work-row__added">+{row.added}</span> : null}
      {row.removed !== undefined ? <span>−{row.removed}</span> : null}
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
      ) : row.status !== "ok" && row.status !== "running" ? (
        <span className={cx("work-row__chip", `work-row__chip--${row.status}`)}>{row.status}</span>
      ) : null}
      {row.meta !== undefined ? <span className="work-row__meta">{row.meta}</span> : null}
    </span>
  );
  const glyph = <Glyph name={mark} label={mark === "run" ? "running" : mark === "ok" ? "done" : mark === "warn" ? "waiting" : "failed"} />;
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
        onClick={(event: React.MouseEvent<HTMLDivElement>) => {
          if (clickOpens(event)) {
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
            {glyph}
          </button>
        ) : (
          <span className="work-row__toggle work-row__toggle--empty">{glyph}</span>
        )}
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
        <span className="work-row__space" />
        {command && row.command.length > 0 ? <CopyButton text={row.command} label="Copy command" /> : null}
        {facts}
      </div>
      {expanded && detail.length > 0 ? (
        row.mcp === true ? (
          <ToolResult text={detail} bodyClassName="work-row__detail" />
        ) : (
          <CollapsibleText text={detail} label="lines" bodyClassName="work-row__detail" maxLines={40} maxChars={16000} />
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
  const groupMark = group.rows.some((row) => row.running) ? "run" : group.rows.some((row) => rowFailed(row)) ? "bad" : "ok";
  return (
    <li>
      <div
        className={cx("work-row", "work-row--opens", `work-row--${group.kind}`)}
        id={rowDomId(group.id)}
        data-row-nav=""
        tabIndex={0}
        onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
          if (event.key === "Enter" && event.target === event.currentTarget) {
            event.preventDefault();
            toggle();
          }
        }}
        onClick={(event: React.MouseEvent<HTMLDivElement>) => {
          if (clickOpens(event)) {
            toggle();
          }
        }}
      >
        <button type="button" className="work-row__toggle" aria-expanded={open} aria-label={open ? `Hide: ${group.label}` : `Show: ${group.label}`} onClick={toggle}>
          <Glyph name={groupMark} />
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
  folder,
  onOpenFile,
}: {
  readonly files: readonly SummaryFile[];
  readonly folder?: string;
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
              {group.files.map((file) => {
                const target = file.isDeleted || file.fileCount > 0 ? null : openablePath(file.path, folder);
                return (
                <tr key={`file-${file.path}`} className="work-files__row">
                  <td className="work-files__path">
                    {onOpenFile !== undefined && target !== null ? (
                      <button type="button" className="work-files__link" title={`Open ${file.path}`} onClick={() => onOpenFile(target, null, null)}>
                        {file.name}
                      </button>
                    ) : (
                      <span>{file.name}</span>
                    )}
                  </td>
                  <td className="work-files__added">{file.fileCount === 0 ? <>+{file.added}</> : null}</td>
                  <td className="work-files__removed">{file.fileCount === 0 ? <>−{file.removed}</> : null}</td>
                  <td className="work-files__badge">
                    {file.isNew ? (
                      <span className="work-badge">{file.fileCount > 0 ? folderText(file.fileCount) : "new"}</span>
                    ) : null}
                    {file.isDeleted ? <span className="work-badge work-badge--deleted">deleted</span> : null}
                  </td>
                </tr>
                );
              })}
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
  folder,
  onOpenFile,
  onFocusRunning,
  onOpenChanges,
  defaultOpen,
  last = false,
  leading,
  children,
  now,
}: {
  readonly view: TurnAnswerView;
  readonly files: readonly SummaryFile[];
  readonly commands: readonly SummaryCommand[];
  readonly notes: readonly string[];
  /** The session's folder below the project root, "" at the root. */
  readonly folder?: string;
  readonly onOpenFile?: OpenFile;
  readonly onFocusRunning?: () => void;
  readonly onOpenChanges?: () => void;
  /** Start expanded (a finished turn starts collapsed unless it failed). */
  readonly defaultOpen?: boolean;
  /** The last turn keeps its steps open at the end. */
  readonly last?: boolean;
  /** Cards that lead the rows: the decided plan and answered questions. */
  readonly leading?: React.ReactNode;
  /** Cards after the rows. */
  readonly children?: React.ReactNode;
  /** v0.8.3: the clock for running rows' live timers. */
  readonly now?: number;
}): React.ReactElement | null {
  const [open, setOpen] = React.useState(defaultOpen ?? (view.header.running || last || view.header.chip === "failed"));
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
  const wasLast = React.useRef(last);
  React.useEffect(() => {
    if (wasLast.current && !last && !userToggled.current) {
      setOpen(view.header.chip === "failed" || view.header.chip === "cancelled");
    }
    wasLast.current = last;
  }, [last]);
  React.useEffect(() => {
    if (wasRunning.current && !view.header.running) {
      wasRunning.current = false;
      if (!userToggled.current) {
        setOpen(last || view.header.chip === "failed" || view.header.chip === "cancelled");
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
  const currentAction = view.rows.some((row) => row.target === view.header.currentAction) ? "" : view.header.currentAction;
  const failedRow = firstFailedRow(view.rows);
  const shownRows = filterWorkRows(view.rows, query ?? "");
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
    <details className="work-summary">
      <summary>{[...(files.length > 0 ? [countOf(files.length, "file", "files")] : []), ...(commands.length > 0 ? [countOf(commands.length, "command", "commands")] : [])].join(" and ")}</summary>
      <SummaryFiles files={files} {...(folder !== undefined ? { folder } : {})} {...(onOpenFile !== undefined ? { onOpenFile } : {})} />
      <SummaryCommands commands={commands} />
      {files.length > 0 && onOpenChanges !== undefined ? (
        <div className="work__actions">
          <button type="button" className="button button--ghost button--small" onClick={onOpenChanges}>
            View changes
          </button>
        </div>
      ) : null}
    </details>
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
        <IconChevron className={cx("chevron", open && "chevron--open")} />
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
          className="button button--ghost button--small"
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
          {query !== null && query.trim().length > 0 && shownRows.length === 0 ? <p className="muted">No step matches “{query.trim()}”.</p> : null}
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
      <div className="message__body">
        <p>{body}</p>
      </div>
    </article>
  );
}

/** The leading/trailing cards of the running turn, built by ChatView. */
export interface LiveTurnCards {
  readonly leading: React.ReactNode[];
  readonly trailing: React.ReactNode[];
}

/** LinkProps is the workspace/link context ChatView already builds. */
export interface LinkProps {
  readonly workspaceRoot?: string;
  readonly onOpenFile?: OpenFile;
  readonly resolveFileLinks?: FileLinkResolver;
}

export interface TurnViewProps {
  readonly turn: LeadTurn;
  readonly index: number;
  readonly clock: number;
  readonly agents: readonly LiveAgent[];
  readonly hasOlder: boolean;
  readonly approvalMode: ApprovalPolicy;
  readonly regenerating: boolean;
  readonly regenerateUnavailable: boolean;
  readonly onRegenerate: () => void;
  readonly copyValue: (value: string) => void;
  readonly onOpenTrajectory: () => void;
  readonly liveTurnCards: LiveTurnCards | null;
  readonly storedLeading: (plan: StoredPlan | null, clarify: StoredClarify | null) => React.ReactNode;
  readonly workNotes: readonly string[];
  readonly linkProps: LinkProps;
  readonly onOpenAgent?: ((agentId: string) => void) | undefined;
  readonly onRetry?: ((text: string) => void) | undefined;
  readonly onOpenMention?: ((path: string) => void) | undefined;
  readonly onOpenFile?: OpenFile | undefined;
  /** The session's folder below the project root, "" at the root. */
  readonly folder?: string | undefined;
  readonly onFocusRunning?: (() => void) | undefined;
  readonly onOpenChanges?: (() => void) | undefined;
  /** What became of the turn's files, for the line under the answer. */
  readonly end?: TurnEnd | null | undefined;
  /** What an undo in this page did not take back. */
  readonly undoNote?: string | undefined;
  readonly onCommit?: (() => void) | undefined;
  readonly onUndo?: (() => void) | undefined;
}

/** TurnEndLine says what became of the files, with what can be done now. */
function TurnEndLine({
  end,
  note = "",
  onCommit,
  onOpenChanges,
  onUndo,
}: {
  readonly end: TurnEnd;
  readonly note?: string;
  readonly onCommit?: (() => void) | undefined;
  readonly onOpenChanges?: (() => void) | undefined;
  readonly onUndo?: (() => void) | undefined;
}): React.ReactElement {
  const inProject = end.kind === "kept" || end.kind === "changed";
  const buttons = [
    ...(end.commit && onCommit !== undefined ? [{ label: "Commit", className: "button", onClick: onCommit }] : []),
    ...((inProject || end.undo) && onOpenChanges !== undefined ? [{ label: "Open changes", className: "button button--ghost", onClick: onOpenChanges }] : []),
    ...(end.undo && onUndo !== undefined ? [{ label: "Undo all of it", className: "button button--ghost", onClick: onUndo }] : []),
  ];
  return (
    <div className={cx("turn-end", `turn-end--${end.kind}`)}>
      <p className="turn-end__text" role="status">
        <Glyph name={end.kind === "kept" ? "ok" : end.kind === "changed" ? "dot" : "bad"} /> {end.text}
      </p>
      {note.length > 0 ? <p className="turn-end__note">{note}</p> : null}
      {buttons.length > 0 ? (
        <div className="turn-end__actions">
          {buttons.map((button) => (
            <button key={button.label} type="button" className={button.className} onClick={button.onClick}>
              {button.label}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}

/**
 * TurnView is one lead turn: the user bubble, the one Work card, the compact
 * agent row, the failure/warning/generated-note blocks, the Answer panel, a
 * waiting plan, what became of the files and the Answer footer, in that order. Purely presentational: every fact and
 * handler comes from ChatView.
 */
export function TurnView(props: TurnViewProps): React.ReactElement {
  const {
    turn,
    index,
    clock,
    agents,
    hasOlder,
    approvalMode,
    regenerating,
    regenerateUnavailable,
    onRegenerate,
    copyValue,
    onOpenTrajectory,
    liveTurnCards,
    storedLeading,
    workNotes,
    linkProps,
    onOpenAgent,
    onRetry,
    onOpenMention,
    folder,
    onOpenFile,
    onFocusRunning,
    onOpenChanges,
    end = null,
    undoNote,
    onCommit,
    onUndo,
  } = props;
  return (
          <section key={turn.key} className={cx("turn", turn.live && "turn--live")} aria-label={`Turn ${index + 1}`}>
            {turn.userSeq !== null || turn.userText.length > 0 ? <UserBubble text={turn.userText} {...(onOpenMention !== undefined ? { onOpenMention } : {})} /> : null}
            {turn.tryFirst === true ? (
              <p className="sealed-line">
                {turn.running ? "Trying it in a sealed copy. Your project stays as it is until you say yes." : "Tried in a sealed copy."}
              </p>
            ) : null}
            <WorkCard
              view={turn.work}
              last={turn.last}
              now={clock}
              files={turn.files}
              commands={turn.commands}
              notes={turn.live ? [...turn.notes, ...workNotes] : turn.notes}
              {...(folder !== undefined ? { folder } : {})}
              {...(onOpenFile !== undefined ? { onOpenFile } : {})}
              {...(onFocusRunning !== undefined && turn.running ? { onFocusRunning } : {})}
              {...(onOpenChanges !== undefined ? { onOpenChanges } : {})}
              leading={
                turn.live
                  ? liveTurnCards?.leading ?? null
                  : storedLeading(turn.plan !== null && shouldRenderPlanCard(approvalMode) ? turn.plan : null, turn.clarify ?? null)
              }
            />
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
                html={turn.answerHtml !== null ? turn.answerHtml : turn.answerGenerated || !turn.streaming ? answerHtmlFromMarkdown(turn.answerText) : null}
                streaming={turn.streaming}
                onCopy={copyValue}
                onRegenerate={onRegenerate}
                onOpenTrajectory={onOpenTrajectory}
                {...linkProps}
              />
            ) : null}
            {turn.live && (liveTurnCards?.trailing.length ?? 0) > 0 ? liveTurnCards?.trailing : null}
            {end !== null && !turn.running ? <TurnEndLine end={end} {...(undoNote !== undefined ? { note: undoNote } : {})} onCommit={onCommit} onOpenChanges={onOpenChanges} onUndo={onUndo} /> : null}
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
  );
}
