import { ClipboardType, Copy, RefreshCw } from "lucide-react";
import * as React from "react";
import type { ApprovalPolicy, UseModel } from "../types";
import { cx, formatSentAt, formatTimestamp } from "../format";
import { answerHtmlFromMarkdown, plainText } from "../markdown";
import type { FileLinkResolver } from "../markdown";
import { appAddress } from "../apps";
import type { Started } from "../apps";
import { actionVerb } from "../answerView";
import type { TurnAnswerView, WorkRow } from "../answerView";
import { stepsLine, turnTime, workingLine } from "../workSummary";
import { shouldRenderPlanCard } from "../approval";
import { mentionSegments } from "../mention";
import { newsOf, newsText } from "../generalLead";
import { splitQuote } from "../quote";
import type { LiveAgent } from "../agents";
import { subAgentsWhy } from "../subAgents";
import type { TodoView } from "../todo";
import { AgentCallStep, AgentStep } from "./AgentsSection";
import { TodoPanel } from "./TodoPanel";
import { EndLine } from "./EndLine";
import { ShownPlanLine, StoppedPlan } from "./ShownPlan";
import { CodeBlock, CopyButton, MarkdownBlock, useCopied } from "./CodeBlock";
import { CollapsibleText } from "./CollapsibleText";
import { openMenu } from "./ContextMenu";
import { DiffBlock } from "./DiffBlock";
import { MenuButton } from "./Menu";
import type { MenuThing } from "./Menu";
import { copyOut } from "./Toast";
import { ToolResult } from "./ToolResult";
import { foldedLabel, isAgentItem, isWorkGroup, rateLimitSummary, stepCount, stepItems, stepParts, thinkingHeadline } from "../transcript";
import type { StepItem, StepPart, WorkRowGroup } from "../transcript";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import type { TurnEnd } from "../turnEnd";
import { rateLimitSpanText } from "../trajectory";
import type { StoredClarify, StoredPlan } from "../conversation";
import type { TurnView as LeadTurn } from "../conversation";
import type { Picked } from "../pick";
import type { ShownPicture } from "../pictures";
import type { TurnShared } from "../shared";
import { SharedLine } from "./SharedLine";
import { PickCard } from "./PickCard";
import { PictureImage } from "./Pictures";
import { IconCheck, IconChevron, IconClock, IconCopy, IconFolder, IconInfo, IconRegenerate } from "../icons";
import "../styles/steps.css";

// Public re-exports kept for existing imports (ChatView re-exports too).
export { answerHtmlFromMarkdown } from "../markdown";

// One turn of the conversation: what the user asked, the steps, the answer and
// what became of the files. ChatView builds the turns, cards and notes; this
// component only presents one turn.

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
  children,
}: {
  readonly text: string;
  readonly html: string | null;
  readonly streaming: boolean;
  readonly workspaceRoot?: string;
  readonly onOpenFile?: OpenFile;
  readonly resolveFileLinks?: FileLinkResolver;
  /** The small buttons of the answer. */
  readonly children?: React.ReactNode;
}): React.ReactElement {
  const safeHtml = safeText(html);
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
          renderLiveAnswer(safeText(text))
        )}
      </div>
      {children}
    </section>
  );
}

/** messageThings is what can be done with a message or an answer. */
function messageThings(of: "answer" | "message", text: string, again: boolean): readonly MenuThing[] {
  return [
    ...(text.trim().length > 0
      ? [
          { value: "copy", name: `Copy the ${of}`, Icon: Copy },
          ...(of === "answer" ? [{ value: "plain", name: "Copy without formatting", Icon: ClipboardType }] : []),
        ]
      : []),
    ...(again ? [{ value: "again", name: "Regenerate", Icon: RefreshCw }] : []),
  ];
}

function pickThing(value: string, text: string, again: (() => void) | undefined): void {
  if (value === "again") {
    again?.();
  } else {
    copyOut(value === "plain" ? plainText(answerHtmlFromMarkdown(text)) : text);
  }
}

/**
 * MessageActions is Copy and Regenerate below a message. The row always takes
 * its place, so nothing moves when the buttons show; without a text it is empty.
 */
export function MessageActions({
  of,
  text,
  at = null,
  onCopy,
  onRegenerate,
  regenerating = false,
  regenerateUnavailable = false,
}: {
  readonly of: "answer" | "message";
  readonly text: string;
  /** When it was sent (RFC 3339); without it no time stands here. */
  readonly at?: string | null | undefined;
  readonly onCopy: (value: string) => Promise<boolean> | void;
  /** Only the last answer can be made again. */
  readonly onRegenerate?: (() => void) | undefined;
  readonly regenerating?: boolean;
  readonly regenerateUnavailable?: boolean;
}): React.ReactElement {
  const [copied, copy] = useCopied(() => onCopy(text));
  const sent = formatSentAt(at);
  const things = messageThings(of, text, onRegenerate !== undefined && !regenerating && !regenerateUnavailable);
  return (
    <div className={cx("message-actions", `message-actions--${of}`, regenerating && "message-actions--busy")}>
      {sent.length > 0 ? (
        <time className="message-time" dateTime={at ?? undefined} title={formatTimestamp(at)}>
          {sent}
        </time>
      ) : null}
      {text.trim().length > 0 ? (
        <button type="button" className="message-action" aria-label={copied === "idle" ? `Copy ${of}` : copied === "copied" ? `Copy ${of}: Copied` : `Copy ${of}: Copy failed`} onClick={copy}>
          {copied === "copied" ? <IconCheck /> : <IconCopy />} {copied === "copied" ? "Copied" : copied === "failed" ? "Copy failed" : "Copy"}
        </button>
      ) : null}
      {onRegenerate !== undefined ? (
        <button
          type="button"
          className="message-action"
          onClick={onRegenerate}
          disabled={regenerating || regenerateUnavailable}
          aria-busy={regenerating}
          title={regenerateUnavailable ? "Regenerate is not available on this server" : undefined}
        >
          <IconRegenerate className="regenerate-icon" /> {regenerating ? "Regenerating…" : "Regenerate"}
        </button>
      ) : null}
      {of === "answer" && things.length > 0 ? <MenuButton dots label="Menu of the answer" text="" value={null} choices={things} onPick={(value: string) => pickThing(value, text, onRegenerate)} /> : null}
    </div>
  );
}

/** Opens the view of one agent, or with all the view of every agent of its call. */
export type OpenAgent = (agentId: string, all?: boolean) => void;

type OpenFile = (path: string, lineStart: number | null, lineEnd: number | null) => void;

/** clickOpens leaves the click to a button in the row, and to marked text. */
function clickOpens(event: React.MouseEvent<HTMLElement>): boolean {
  const target = event.target as HTMLElement | null;
  return target?.closest("button, a") === null && (window.getSelection()?.isCollapsed ?? true);
}

/** rowMark is the state of a step: the pixel mark and its word. */
function rowMark(row: WorkRow): { readonly name: GlyphName; readonly label: string } {
  if (row.running) {
    return { name: "run", label: "running" };
  }
  if (row.status === "not_run") {
    return { name: "dot", label: row.chip ?? "not run" };
  }
  return row.status === "ok" ? { name: "ok", label: "done" } : row.status === "waiting" ? { name: "warn", label: "waiting" } : { name: "bad", label: "failed" };
}

function WorkRowLine({
  row,
  noSandbox,
  onOpenFile,
  onOpened,
}: {
  readonly row: WorkRow;
  readonly noSandbox: boolean;
  readonly onOpenFile?: OpenFile | undefined;
  /** The user opened the output of this step. */
  readonly onOpened: () => void;
}): React.ReactElement {
  const [expanded, setExpanded] = React.useState(false);
  if (row.narration === true) {
    return (
      <li>
        <p className="work-row work-row--narration">{row.target}</p>
      </li>
    );
  }
  const edit = row.kind === "edit" || row.kind === "create";
  const hasDiff = typeof row.diff === "string" && row.diff.length > 0;
  // A good edit opens its diff. The tool's own text says nothing more.
  const detail = edit && row.status === "ok" ? "" : row.detail;
  const expandable = detail.length > 0 || hasDiff;
  const toggle = (): void => {
    if (!expandable) {
      return;
    }
    if (!expanded) {
      onOpened();
    }
    setExpanded(!expanded);
  };
  const command = row.kind === "run";
  const linked = row.filePath !== undefined && row.filePath.length > 0 && onOpenFile !== undefined;
  const target = linked ? (
    <button
      type="button"
      className="work-row__link"
      title={`Open ${row.filePath}`}
      onClick={() => {
        onOpenFile?.(row.filePath ?? "", row.lineStart ?? null, row.lineEnd ?? null);
      }}
    >
      {row.target}
    </button>
  ) : command ? (
    <code className="work-row__target">{row.target}</code>
  ) : (
    <span className="work-row__target">{row.target}</span>
  );
  const refused = row.status === "blocked" || row.status === "denied" || (row.status === "error" && row.exitCode === undefined);
  // The mark says that a command went well.
  const chip = row.chip !== undefined ? (row.status === "ok" && row.exitCode === 0 ? "" : row.chip) : row.status === "ok" || row.running ? "" : row.status;
  const { name, label } = rowMark(row);
  const glyph = <Glyph name={name} label={label} />;
  return (
    <li>
      <div
        className={cx("work-row", expandable && "work-row--opens", row.status === "not_run" && "work-row--not-run")}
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
            aria-label={`${expanded ? "Hide" : "Show"} the ${detail.length > 0 ? "output" : "diff"} of ${row.target}`}
            onClick={toggle}
          >
            {glyph}
          </button>
        ) : (
          <span className="work-row__toggle work-row__toggle--empty">{glyph}</span>
        )}
        <span className="work-row__verb" title={row.description !== undefined ? `${row.verb} ${row.target}` : undefined}>
          {row.description ?? (row.running ? actionVerb(row.kind, true) : row.verb)}
        </span>
        {target}
        {command && row.cwd !== undefined && row.cwd.length > 0 ? (
          <span className="work-row__cwd" title={`Ran in ${row.cwd}`}>
            <IconFolder size={11} /> {row.cwd}
          </span>
        ) : null}
        <span className="work-row__space" />
        {command && row.command.length > 0 ? <CopyButton text={row.command} label="Copy command" /> : null}
        <span className={cx("work-row__side", `work-row__side--${row.status}`)}>
          {row.place === "network" ? <span className="work-row__place">network</span> : null}
          {row.app === true && row.place === "host" ? <span className="work-row__place">on your machine</span> : null}
          {row.app !== true && row.place === "host" && !noSandbox ? <span className="work-row__place">your machine</span> : null}
          {(row.added ?? 0) > 0 ? <span>+{row.added}</span> : null}
          {(row.removed ?? 0) > 0 ? <span>−{row.removed}</span> : null}
          {refused && row.reason !== undefined && row.reason.length > 0 ? <span className="work-row__reason">{row.reason}</span> : null}
          {chip.length > 0 ? <span title={row.reason}>{chip}</span> : null}
          {row.meta !== undefined ? <span>{row.meta}</span> : null}
        </span>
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
  noSandbox,
  onOpenFile,
  onOpened,
}: {
  readonly group: WorkRowGroup;
  readonly noSandbox: boolean;
  readonly onOpenFile?: OpenFile | undefined;
  readonly onOpened: () => void;
}): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const toggle = (): void => {
    if (!open) {
      onOpened();
    }
    setOpen(!open);
  };
  return (
    <li>
      <div
        className="work-row work-row--opens"
        onClick={(event: React.MouseEvent<HTMLDivElement>) => {
          if (clickOpens(event)) {
            toggle();
          }
        }}
      >
        <button type="button" className="work-row__toggle" aria-expanded={open} aria-label={open ? `Hide: ${group.label}` : `Show: ${group.label}`} onClick={toggle}>
          <Glyph name="ok" label="done" />
        </button>
        <span className="work-row__verb">{group.label}</span>
      </div>
      {open ? (
        <ul className="work-group__rows">
          {group.rows.map((row) => (
            <WorkRowLine key={row.id} row={row} noSandbox={noSandbox} onOpenFile={onOpenFile} onOpened={onOpened} />
          ))}
        </ul>
      ) : null}
    </li>
  );
}

/** PartSteps is the steps after one thing that a worker said. What is over is one line. */
function PartSteps({ part, noSandbox }: { readonly part: StepPart; readonly noSandbox: boolean }): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const stay = (): void => undefined;
  const list = (items: readonly StepItem[]): React.ReactElement | null =>
    items.length === 0 ? null : (
      <ul className="work__row-list">
        {items.map((item) =>
          isAgentItem(item) ? (
            <AgentCallStep key={item.id} agents={item.agents} onOpen={undefined} />
          ) : isWorkGroup(item) ? (
            <WorkGroupLine key={item.id} group={item} noSandbox={noSandbox} onOpened={stay} />
          ) : (
            <WorkRowLine key={item.id} row={item} noSandbox={noSandbox} onOpened={stay} />
          ),
        )}
      </ul>
    );
  return (
    <li className="work-part">
      {part.said !== null ? <p className="work-part__said">{part.said.target}</p> : null}
      {part.folded.length > 0 ? (
        <>
          <button type="button" className="work-part__fold" aria-expanded={open} onClick={() => setOpen(!open)}>
            <IconChevron size={10} className={cx("chevron", open && "chevron--open")} />
            <span>{foldedLabel(part.folded)}</span>
          </button>
          {open ? <div className="work-part__folded">{list(part.folded)}</div> : null}
        </>
      ) : null}
      {list(part.shown)}
    </li>
  );
}

/** StepRows is the plain list of steps of one worker of a team. */
export function StepRows({ rows, noSandbox }: { readonly rows: readonly WorkRow[]; readonly noSandbox: boolean }): React.ReactElement {
  const opened = (): void => undefined;
  return (
    <ul className="work__row-list">
      {stepItems(rows, []).map((item) =>
        isAgentItem(item) ? null : isWorkGroup(item) ? <WorkGroupLine key={item.id} group={item} noSandbox={noSandbox} onOpened={opened} /> : <WorkRowLine key={item.id} row={item} noSandbox={noSandbox} onOpened={opened} />,
      )}
    </ul>
  );
}

/** ThinkingBlock is the live reasoning, collapsed, its first line in the header. */
export function ThinkingBlock({ text }: { readonly text: string }): React.ReactElement | null {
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

function present(node: React.ReactNode): boolean {
  return Array.isArray(node) ? node.some(present) : node !== null && node !== undefined && node !== false;
}

export interface WorkCardProps {
  readonly view: TurnAnswerView;
  /** The turn works now. Its steps are listed and cannot be folded. */
  readonly live: boolean;
  readonly tryFirst?: boolean | null | undefined;
  readonly noSandbox?: boolean | undefined;
  /** The text of the answer comes in, so nothing else runs. */
  readonly answering?: boolean;
  readonly notes?: readonly string[];
  /** The agents of this turn: those of one call are one step. */
  readonly agents?: readonly LiveAgent[];
  /** The approved plan, while the turn works on it. */
  readonly todo?: TodoView | null | undefined;
  /** The decided plan and answered questions, over the steps. */
  readonly leading?: React.ReactNode;
  /** The steps stand below what the worker said, and those that are over are folded. */
  readonly inParts?: boolean;
  readonly onOpenFile?: OpenFile | undefined;
  readonly onOpenAgent?: OpenAgent | undefined;
  readonly defaultOpen?: boolean;
}

/**
 * WorkCard is the steps of a turn. While it works they are listed under a line
 * that says where; at the end they fold into one line, unless the user opened
 * them. A click on that line opens them.
 */
export function WorkCard({
  view,
  live,
  tryFirst,
  noSandbox = false,
  answering = false,
  notes = [],
  agents = [],
  todo = null,
  leading,
  inParts = false,
  onOpenFile,
  onOpenAgent,
  defaultOpen = false,
}: WorkCardProps): React.ReactElement | null {
  const [open, setOpen] = React.useState(defaultOpen);
  const items = stepItems(view.rows, agents);
  const steps = stepCount(items);
  if (!live && items.length === 0 && notes.length === 0 && view.rateLimits.length === 0 && !present(leading)) {
    return null;
  }
  const line = live ? workingLine({ rows: view.rows, tryFirst, noSandbox }) : stepsLine({ steps, rows: view.rows, tryFirst, noSandbox });
  const time = turnTime(view.header.durationMs);
  // Only the start of an app: the line over it would say the same again.
  const bare = !live && agents.length === 0 && view.rows.length > 0 && view.rows.every((row) => row.app === true);
  const words = (
    <>
      <span className={cx("work__title", line.warn && "work__title--warn")}>{line.text}</span>
      {time.length > 0 ? (
        <span className="work__time" aria-live="off">
          {time}
        </span>
      ) : null}
    </>
  );
  const onOpened = (): void => {
    setOpen(true);
  };
  const runs = view.rows.some((row) => row.running) || agents.some((agent) => agent.status === "running");
  const thinking = live && view.reasoning.trim().length > 0;
  const doing = view.header.currentAction;
  return (
    <section className="work" aria-label="Steps">
      {live ? (
        <p className="work__header">{words}</p>
      ) : steps > 0 && !bare ? (
        <button
          type="button"
          className="work__header"
          aria-expanded={open}
          onClick={() => {
            setOpen(!open);
          }}
        >
          <IconChevron size={10} className={cx("chevron", open && "chevron--open")} />
          {words}
        </button>
      ) : null}
      {live || open || bare || steps === 0 ? (
        <div className="work__body">
          {todo !== null ? <TodoPanel view={todo} /> : null}
          {leading}
          {notes.map((note) => (
            <p key={note} className="work__note">
              <IconInfo /> {note}
            </p>
          ))}
          <RateLimitRow spans={view.rateLimits} />
          {items.length > 0 && inParts ? (
            <ul className="work-parts">
              {stepParts(items, live).map((part) => (
                <PartSteps key={part.id} part={part} noSandbox={noSandbox} />
              ))}
            </ul>
          ) : items.length > 0 ? (
            <ul className="work__row-list">
              {items.map((item) =>
                isAgentItem(item) ? (
                  <AgentCallStep key={item.id} agents={item.agents} onOpen={onOpenAgent === undefined ? undefined : () => { onOpenAgent(item.agents[0]?.id ?? "", true); }} />
                ) : isWorkGroup(item) ? (
                  <WorkGroupLine key={item.id} group={item} noSandbox={noSandbox} onOpenFile={onOpenFile} onOpened={onOpened} />
                ) : (
                  <WorkRowLine key={item.id} row={item} noSandbox={noSandbox} onOpenFile={onOpenFile} onOpened={onOpened} />
                ),
              )}
            </ul>
          ) : null}
          {thinking ? <ThinkingBlock text={view.reasoning} /> : null}
          {live && !runs && !answering && !thinking && doing.length > 0 ? (
            <p className="work-row">
              <span className="work-row__toggle work-row__toggle--empty">
                <Glyph name="run" />
              </span>
              <span className="work-row__verb">{doing.charAt(0).toUpperCase() + doing.slice(1)}</span>
            </p>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}

function UserBubble({
  text,
  pictures,
  picked,
  onOpenFile,
  onOpenPicture,
  onOpenMention,
  children,
}: {
  readonly text: string;
  readonly pictures: readonly ShownPicture[];
  readonly picked: Picked | null;
  readonly onOpenFile: ((path: string, lineStart: number | null, lineEnd: number | null) => void) | undefined;
  readonly onOpenPicture: ((picture: ShownPicture) => void) | undefined;
  readonly onOpenMention?: (path: string) => void;
  /** Its buttons, below it. */
  readonly children?: React.ReactNode;
}): React.ReactElement {
  // A quote names no file, so nothing in it is a link.
  const { quote, text: said } = splitQuote(text);
  // A file picked with @ opens in the right panel; without a folder to open
  // from, the message stays plain text.
  const body =
    text.length === 0
      ? "(empty message)"
      : onOpenMention === undefined
        ? said
        : mentionSegments(said).map((segment, index) =>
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
    <div className="message-block">
      <article className="message message--user">
        {picked !== null ? (
          <PickCard
            picked={picked}
            {...(onOpenFile !== undefined && picked.file?.startsWith("../") === false ? { onOpen: (file: string, line: number) => onOpenFile(file, line, line) } : {})}
          />
        ) : null}
        {pictures.length > 0 ? (
          <ul className="message__pictures" aria-label="Pictures">
            {pictures.map((picture, index) => (
              <li key={index}>
                <button type="button" className="message__picture" title={`Open ${picture.name}`} onClick={() => onOpenPicture?.(picture)}>
                  <PictureImage picture={picture} className="picture-thumb" />
                </button>
              </li>
            ))}
          </ul>
        ) : null}
        {quote !== null ? <blockquote className="message__quote">{quote}</blockquote> : null}
        {quote === null || said.length > 0 ? (
          <div className="message__body">
            <p>{body}</p>
          </div>
        ) : null}
      </article>
      {children}
    </div>
  );
}

/** StartedLine says how the app of a turn started. */
function StartedLine({ text, url, ok }: Started): React.ReactElement {
  const address = appAddress(url);
  return (
    <div className="turn-end turn-end--started">
      <Glyph name={ok ? "ok" : "bad"} />
      <p className="turn-end__text" role="status">
        {text}
        {address === null ? null : (
          <>
            {" "}
            {address.href === null ? (
              address.text
            ) : (
              <a href={address.href} target="_blank" rel="noopener">
                {address.text}
              </a>
            )}
          </>
        )}
      </p>
    </div>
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
  readonly agents: readonly LiveAgent[];
  /** The agent that this turn belongs to, said over its first turn in its own view. */
  readonly agent?: { readonly run: LiveAgent; readonly turnRunning: boolean; readonly why?: string } | undefined;
  readonly hasOlder: boolean;
  readonly approvalMode: ApprovalPolicy;
  /** This machine has no sandbox, so every command runs on it. */
  readonly noSandbox?: boolean | undefined;
  readonly regenerating: boolean;
  readonly regenerateUnavailable: boolean;
  readonly onRegenerate: () => void;
  readonly copyValue: (value: string) => Promise<boolean> | void;
  readonly liveTurnCards: LiveTurnCards | null;
  readonly storedLeading: (plan: StoredPlan | null, clarify: StoredClarify | null) => React.ReactNode;
  readonly workNotes: readonly string[];
  /** The approved plan, while the turn works on it. */
  readonly todo?: TodoView | null | undefined;
  readonly linkProps: LinkProps;
  readonly onOpenAgent?: OpenAgent | undefined;
  readonly onStopAgent?: ((agentId: string) => void) | undefined;
  readonly onRenameAgent?: ((agentId: string, name: string) => void) | undefined;
  readonly onRetry?: ((text: string) => void) | undefined;
  /** Set when only the connection to the model failed: one button goes on from there. */
  readonly onGoOn?: ((text: string, worked: boolean) => void) | undefined;
  /** The model that would have served the failed turn, and what saves it and sends the message again. */
  readonly useModel?: UseModel | null | undefined;
  readonly onUseModel?: ((use: UseModel, text: string) => void) | undefined;
  readonly onOpenMention?: ((path: string) => void) | undefined;
  /** Shows a picture of the user message large. */
  readonly onOpenPicture?: ((picture: ShownPicture) => void) | undefined;
  readonly onOpenFile?: OpenFile | undefined;
  /** How the app started that the turn asked for. The answer was written before that. */
  readonly started?: Started | null | undefined;
  /** Opens the page of a project, from the shared files under an answer. */
  readonly onOpenProject?: ((id: number) => void) | undefined;
  /** What became of the turn's files, for the line under the answer. */
  readonly end?: TurnEnd | null | undefined;
  /** What an undo in this page did not take back. */
  readonly undoNote?: string | undefined;
  readonly onCommit?: (() => void) | undefined;
  readonly onUndo?: (() => void) | undefined;
  readonly onStart?: (() => void) | undefined;
  readonly onBringBack?: (() => void) | undefined;
  /** Why the work of this turn could not come back. */
  readonly bringError?: string | undefined;
  /** A turn of a team: what stands in place of the steps, and what follows the report. */
  readonly team?: { readonly work: React.ReactNode; readonly after: React.ReactNode } | undefined;
}

/**
 * TurnView is one lead turn: the user bubble, the steps, the
 * failure/warning/generated-note blocks, the answer, a waiting plan and what
 * became of the files, in that order. Purely presentational: every fact and
 * handler comes from ChatView.
 */
export function TurnView(props: TurnViewProps): React.ReactElement {
  const { turn, index, agents, hasOlder, approvalMode, liveTurnCards, storedLeading, linkProps, onRetry, onOpenMention, end = null } = props;
  const use = turn.last && turn.failureReason !== null && turn.userText.length > 0 ? (props.useModel ?? null) : null;
  // The plan that the last turn stopped at stays open. The others are one line each.
  const plans = turn.shownPlans ?? [];
  const final = plans.at(-1);
  const stopped = turn.last && !turn.running && final?.answer === "stopped" ? final : undefined;
  const lines = plans.filter((shown) => shown !== stopped);
  const own = turn.live
    ? liveTurnCards?.leading ?? null
    : storedLeading(turn.plan !== null && shouldRenderPlanCard(approvalMode) ? turn.plan : null, turn.clarify ?? null);
  // What Konsolai tells a general lead is no message of the user.
  const news = newsOf(turn.userText);
  const hasAnswer = turn.answerText.trim().length > 0 || turn.answerHtml !== null;
  const actions = {
    onCopy: props.copyValue,
    // The report of a sub-agent cannot be made again.
    onRegenerate: props.agent === undefined && props.team === undefined && hasAnswer && !turn.running && turn.last && !turn.answerGenerated ? props.onRegenerate : undefined,
    regenerating: props.regenerating,
    regenerateUnavailable: props.regenerateUnavailable,
  };
  const onContextMenu = (event: React.MouseEvent<HTMLElement>): void => {
    const target = event.target instanceof Element ? event.target : null;
    const of = target?.closest(".message-block") != null ? "message" : target?.closest(".answer") != null ? "answer" : null;
    const text = of === "message" ? turn.userText : of === "answer" && !turn.running ? turn.answerText : "";
    if (of !== null) {
      const again = actions.onRegenerate !== undefined && !actions.regenerating && !actions.regenerateUnavailable;
      openMenu(event, { label: `Menu of the ${of}`, things: messageThings(of, text, again), onPick: (value) => pickThing(value, text, actions.onRegenerate) });
    }
  };
  return (
    <section onContextMenu={onContextMenu} className={cx("turn", turn.live && "turn--live")} data-seq={turn.userSeq ?? undefined} aria-label={`Turn ${index + 1}`}>
      {props.agent !== undefined ? (
        <ul className="work__row-list">
          <AgentStep agent={props.agent.run} turnRunning={props.agent.turnRunning} onOpen={props.onOpenAgent} onStop={props.onStopAgent} onRename={props.onRenameAgent} />
          {props.agent.why !== undefined ? <li className="work__note">Why sub-agents: {subAgentsWhy(props.agent.why)}</li> : null}
        </ul>
      ) : null}
      {news !== null ? (
        <p className="team-news" role="note">
          {newsText(news)}
        </p>
      ) : turn.userSeq !== null || turn.userText.length > 0 ? (
        <UserBubble text={turn.userText} pictures={turn.pictures ?? []} picked={turn.picked ?? null} onOpenFile={turn.live ? undefined : props.onOpenFile} onOpenPicture={props.onOpenPicture} {...(onOpenMention !== undefined ? { onOpenMention } : {})}>
          <MessageActions of="message" text={turn.userText} at={turn.sentAt} {...actions} />
        </UserBubble>
      ) : null}
      {props.team !== undefined ? props.team.work : <WorkCard
        view={turn.work}
        live={turn.running && turn.reviewing !== true}
        tryFirst={turn.tryFirst}
        noSandbox={props.noSandbox}
        answering={turn.streaming}
        notes={turn.live ? [...turn.notes, ...props.workNotes] : turn.notes}
        agents={agents.filter((agent) => (turn.live ? agent.turn === 0 : !hasOlder && agent.turn === index + 1))}
        todo={props.todo}
        leading={
          lines.length === 0 ? (
            own
          ) : (
            <>
              {own}
              {lines.map((shown) => (
                <ShownPlanLine key={shown.id} shown={shown} />
              ))}
            </>
          )
        }
        onOpenFile={props.onOpenFile}
        onOpenAgent={props.onOpenAgent}
      />}
      {turn.failureReason !== null ? (
        <div className="answer__failure" role="alert">
          <strong>Turn failed</strong>
          <span>
            {turn.failureReason}
            {use !== null ? <code className="answer__model">{use.model}</code> : null}
          </span>
          {use !== null && props.onUseModel !== undefined ? (
            <button type="button" className="button button--primary button--small" onClick={() => props.onUseModel?.(use, turn.userText)}>
              Use this model
            </button>
          ) : null}
          {turn.last && props.onGoOn !== undefined && turn.userText.length > 0 ? (
            <button type="button" className="button button--primary button--small" onClick={() => props.onGoOn?.(turn.userText, turn.work.rows.length > 0)}>
              Go on
            </button>
          ) : turn.last && onRetry !== undefined && turn.userText.length > 0 ? (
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
      {hasAnswer ? (
        <AnswerPanel
          text={turn.answerHtml !== null ? plainText(turn.answerHtml) : turn.answerText}
          html={turn.answerHtml !== null ? turn.answerHtml : turn.answerGenerated || !turn.streaming ? answerHtmlFromMarkdown(turn.answerText) : null}
          streaming={turn.streaming}
          {...linkProps}
        >
          <MessageActions of="answer" text={turn.running ? "" : turn.answerText} at={turn.answeredAt} {...actions} />
        </AnswerPanel>
      ) : null}
      {hasAnswer && !turn.running && (turn.shared ?? null) !== null ? <SharedLine shared={turn.shared as TurnShared} onOpen={props.onOpenProject} /> : null}
      {props.team?.after}
      {turn.live ? liveTurnCards?.trailing : null}
      {stopped !== undefined ? <StoppedPlan plan={stopped.plan} /> : null}
      {props.started !== undefined && props.started !== null ? <StartedLine {...props.started} /> : null}
      {turn.running ? null : end !== null ? (
        <EndLine end={end} undoNote={props.undoNote} onUndo={props.onUndo} onCommit={props.onCommit} onStart={props.onStart} onBringBack={props.onBringBack} bringError={props.bringError} />
      ) : turn.work.header.chip === "cancelled" && stopped === undefined ? (
        <p className="work__note">Stopped before it was done.</p>
      ) : null}
    </section>
  );
}
