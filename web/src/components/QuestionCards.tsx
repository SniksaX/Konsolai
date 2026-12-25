import * as React from "react";
import type { Decision, PlanData, Question } from "../types";
import { cx, humanKind, reveal } from "../format";
import { planPreviewAddsDetail, readPlan, readQuestionLoose } from "../live";
import { CLARIFY_TEXT_MAX, clarifyKeyAction, clarifyOptions, clarifyText } from "../clarify";
import { CHANGE_TEXT_MAX, groupNumbers, keepReviewDraft, reviewDraft } from "../answer";
import { parseUnifiedDiff, plainName, splitDiffs } from "../diff";
import { STILL_ASKS, accessFacts, countOf, reviewFacts, reviewHead } from "../review";
import type { CheckFacts, CommandFact, CommandFacts, FactList, FactRow, Tone } from "../review";
import "../styles/chat.css";
import { WithCode } from "./CodeBlock";
import { CollapsibleText } from "./CollapsibleText";
import { DiffBlock } from "./DiffBlock";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import { IconInfo, IconWarning } from "../icons";

type OnAnswer = (decision: Decision, text?: string) => void;

export interface AnsweredQuestionView {
  readonly question: Question;
  readonly label: string;
}

// The cards draw data that can come from another version of the server.
function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function safeArray<T>(value: readonly T[] | null | undefined): readonly T[] {
  return Array.isArray(value) ? value : [];
}

export const QUESTION_TAG: Record<string, string> = {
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

const NEVER_AUTOMATIC = "This question is never answered automatically, even with approve-all.";

// ---- parts of a card -------------------------------------------------------

/**
 * AskCard is the frame of every question: a title, the facts, which scroll when
 * they are long, and the buttons, which always stay in view.
 */
function AskCard({
  label,
  tag,
  title,
  side,
  tone = "ask",
  busy,
  waiting = true,
  className,
  children,
  actions,
}: {
  readonly label: string;
  readonly tag?: string;
  readonly title: string;
  readonly side?: React.ReactNode;
  readonly tone?: Tone;
  readonly busy: boolean;
  readonly waiting?: boolean;
  readonly className?: string;
  readonly children?: React.ReactNode;
  readonly actions: React.ReactNode;
}): React.ReactElement {
  return (
    <section
      className={cx("card", "card--question", `card--${tone}`, waiting && "card--pending", className)}
      role="group"
      aria-label={label}
      aria-busy={busy}
    >
      <div className="card__facts" tabIndex={0} role="region" aria-label="Question">
        <header className="card__header">
          {tag !== undefined ? <span className="card__tag">{tag}</span> : null}
          <h2>{title}</h2>
          {side}
        </header>
        {children}
      </div>
      {actions}
    </section>
  );
}

interface AnswerButtonView {
  readonly key: string;
  readonly label: string;
  readonly main: boolean;
  readonly onClick: () => void;
}

function AnswerButtons({ buttons, answering }: { readonly buttons: readonly AnswerButtonView[]; readonly answering: boolean }): React.ReactElement {
  return (
    <div className="question-actions">
      {buttons.map((button) => (
        <button
          key={button.key}
          type="button"
          className={cx("button", button.main ? "button--primary" : "button--ghost")}
          disabled={answering}
          aria-busy={answering}
          onClick={button.onClick}
        >
          {answering && button.main ? "Sending…" : button.label}
        </button>
      ))}
    </div>
  );
}

function Lines({ added, removed, files }: { readonly added: number; readonly removed: number; readonly files: number }): React.ReactElement | null {
  if (added === 0 && removed === 0 && files === 0) {
    return null;
  }
  return (
    <span className="lines">
      {added > 0 ? <span className="lines__added">+{added}</span> : null}
      {removed > 0 ? <span className="lines__removed">−{removed}</span> : null}
      {files > 0 ? <span className="lines__files">{countOf(files, "file", "files")}</span> : null}
    </span>
  );
}

/** One row of facts. A file with a diff opens it in place. */
function FactLine({ row, diff, open = false }: { readonly row: FactRow; readonly diff?: string; readonly open?: boolean }): React.ReactElement {
  const head = (
    <>
      <span className="fact__name">
        <code>{row.name}</code>
        {row.text.length > 0 ? <span className="fact__text">{row.text}</span> : null}
      </span>
      <Lines added={row.added} removed={row.removed} files={row.files} />
    </>
  );
  return (
    <li className="fact">
      {diff !== undefined && diff.trim().length > 0 ? (
        <details className="fact__file" open={open}>
          <summary className="fact__row">{head}</summary>
          <DiffBlock diff={diff} path={row.name} />
        </details>
      ) : (
        <div className="fact__row">{head}</div>
      )}
      {row.below.map((line) => (
        <p key={line} className="fact__below">
          {line}
        </p>
      ))}
    </li>
  );
}

/** More files than this start folded, so that the rest of the card stays near. */
const OPEN_DIFFS = 5;

/** FactLines lists files with their diffs. A diff without a row gets one, so nothing is lost. */
function FactLines({
  label,
  rows,
  diffs = [],
  open = false,
}: {
  readonly label: string;
  readonly rows: readonly FactRow[];
  readonly diffs?: ReturnType<typeof splitDiffs>;
  readonly open?: boolean;
}): React.ReactElement | null {
  const names = new Set(rows.map((row) => plainName(row.name)));
  const others = diffs.filter((diff) => !names.has(diff.path));
  if (rows.length === 0 && others.length === 0) {
    return null;
  }
  const opened = open && diffs.length <= OPEN_DIFFS;
  return (
    <ul className="facts" aria-label={label}>
      {rows.map((row, index) => {
        const diff = diffs.find((entry) => entry.path === plainName(row.name))?.diff;
        return <FactLine key={`${index}-${row.name}`} row={row} open={opened} {...(diff !== undefined ? { diff } : {})} />;
      })}
      {others.map((entry, index) => {
        const { added, removed } = parseUnifiedDiff(entry.diff);
        const row: FactRow = { name: entry.path, text: "", added, removed, files: 0, below: [], file: true };
        return <FactLine key={`diff-${index}-${entry.path}`} row={row} diff={entry.diff} open={opened} />;
      })}
    </ul>
  );
}

const TONE_GLYPH: Record<Tone, GlyphName> = { ok: "ok", bad: "bad", warn: "warn", ask: "warn" };

function CheckRow({ check }: { readonly check: CheckFacts }): React.ReactElement {
  return (
    <div className={cx("check", `check--${check.tone}`)}>
      <div className="check__head">
        <Glyph name={TONE_GLYPH[check.tone]} />
        <span className="check__text">
          {check.name.length > 0 ? <code>{check.name}</code> : null} {check.head}
        </span>
        {check.exit.length > 0 || check.time.length > 0 ? (
          <span className="check__side">{[check.exit, check.time].filter((part) => part.length > 0).join(", ")}</span>
        ) : null}
      </div>
      {check.command.length > 0 ? <pre className="check__command">{check.command}</pre> : null}
      {check.lines.map((line) => (
        <p key={line}>{line}</p>
      ))}
      {check.output.length > 0 ? (
        <pre className="check__output" aria-label="The last lines it printed">
          {check.output}
        </pre>
      ) : null}
      {check.notes.map((note) => (
        <p key={note} className="check__note">
          {note}
        </p>
      ))}
    </div>
  );
}

function FactLists({ lists }: { readonly lists: readonly FactList[] }): React.ReactElement {
  return (
    <>
      {lists.map((list) => (
        <div key={list.title} className={cx("fact-list", list.tone !== null && `fact-list--${list.tone}`)}>
          <p className="fact-list__title">{list.title}</p>
          <ul>
            {list.lines.map((line, index) => (
              <li key={`${index}-${line}`}>
                <code>{line}</code>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </>
  );
}

function CommandLine({ command }: { readonly command: CommandFact }): React.ReactElement {
  const place = command.place.length > 0 ? `${command.place}, ` : "";
  return (
    <li className="ran">
      <Glyph name={TONE_GLYPH[command.tone]} />
      <code className="ran__command">{command.command}</code>
      <span className={cx("ran__side", `ran__side--${command.place === "outside the sandbox" ? "bad" : command.place.length > 0 ? "warn" : command.tone}`)}>
        {place}
        {command.exit}
      </span>
      {command.note.length > 0 ? <span className="ran__note">{command.note}</span> : null}
    </li>
  );
}

function CommandsBlock({ commands }: { readonly commands: CommandFacts }): React.ReactElement {
  const listed = (label: string, items: readonly CommandFact[], more: number): React.ReactElement | null =>
    items.length === 0 ? null : (
      <ul className="ran-list" aria-label={label}>
        {items.map((command, index) => (
          <CommandLine key={`${index}-${command.command}`} command={command} />
        ))}
        {more > 0 ? <li className="ran-list__more">and {more} more</li> : null}
      </ul>
    );
  return (
    <div className="ran-block">
      <p>
        <strong>Commands</strong> {commands.counts}
      </p>
      {listed("Commands to look at", commands.named, commands.more)}
      {commands.partly.length > 0 ? <p>These ran without these changes or some of them, so none of them is a check:</p> : null}
      {listed("Commands without these changes", commands.partly, commands.morePartly)}
    </div>
  );
}

// ---- the last question -----------------------------------------------------

/**
 * ReviewCard is the one question at the end of a turn that worked first: what
 * the check said, what changed, and what happens now.
 */
export function ReviewCard({
  question,
  answering,
  onAnswer,
}: {
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: OnAnswer;
}): React.ReactElement {
  const safe = readQuestionLoose(question);
  const id = question.question_id;
  const [typing, setTyping] = React.useState(() => reviewDraft(id).typing);
  const [draft, setDraft] = React.useState(() => reviewDraft(id).text);
  React.useEffect(() => {
    keepReviewDraft(id, { typing, text: draft });
  }, [id, typing, draft]);
  const field = React.useRef<HTMLTextAreaElement>(null);
  // Only a click moves the focus. A card that comes back with a draft does not.
  const clicked = React.useRef(false);
  React.useEffect(() => {
    if (typing && clicked.current) {
      field.current?.focus();
    }
    clicked.current = false;
  }, [typing]);
  const head = reviewHead(safe);
  const review = safe.review;
  const canKeep = safe.choices.some((choice) => choice.decision === "approve");
  const facts = review !== undefined ? reviewFacts(review, canKeep) : null;
  const diffs = splitDiffs(safe.diff ?? "");
  const wish = draft.trim();
  const files = review?.files?.length ?? 0;
  const packages = review?.packages ?? 0;
  const side =
    review !== undefined && files + packages > 0 ? (
      <span className="card__side">
        {files > 0 ? countOf(files, "file", "files") : null}
        {files > 0 ? <Lines added={review.added} removed={review.removed} files={0} /> : null}
        {files > 0 && packages > 0 ? "and " : null}
        {packages > 0 ? countOf(packages, "package", "packages") : null}
      </span>
    ) : undefined;
  return (
    <AskCard
      label="Keep the changes"
      title={head.title}
      tone={head.tone}
      busy={answering}
      {...(side !== undefined ? { side } : {})}
      actions={
        typing ? (
          <form
            className="review-change"
            onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
              event.preventDefault();
              if (wish.length > 0 && !answering) {
                onAnswer("change", wish);
              }
            }}
          >
            <textarea
              ref={field}
              className="review-change__input"
              aria-label="What should change"
              placeholder="What should change? It goes on in the same sealed copy."
              rows={2}
              maxLength={CHANGE_TEXT_MAX}
              value={draft}
              disabled={answering}
              onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
                setDraft(event.target.value);
              }}
            />
            <div className="question-actions">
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
              <button type="submit" className="button button--primary" disabled={answering || wish.length === 0}>
                {answering ? "Sending…" : "Send"}
              </button>
            </div>
          </form>
        ) : (
          <AnswerButtons
            answering={answering}
            buttons={head.buttons.map((button) => ({
              key: button.decision,
              label: button.label,
              main: button.main,
              onClick: () => {
                if (button.decision === "change") {
                  clicked.current = true;
                  setTyping(true);
                } else {
                  onAnswer(button.decision);
                }
              },
            }))}
          />
        )
      }
    >
      {facts === null ? (
        <>
          {safe.detail.length > 0 ? (
            <CollapsibleText text={safe.detail} label="check and files" bodyClassName="card__detail" maxLines={60} maxChars={16000} />
          ) : null}
          <FactLines label="Files" rows={[]} diffs={diffs} open />
        </>
      ) : (
        <>
          {facts.alerts.map((alert) => (
            <p key={alert} className="card__alert">
              {alert}
            </p>
          ))}
          {facts.lists.filter((list) => list.tone === "bad").length > 0 ? <FactLists lists={facts.lists.filter((list) => list.tone === "bad")} /> : null}
          {facts.check !== null ? <CheckRow check={facts.check} /> : null}
          {facts.notTested.length > 0 ? (
            <div className="check check--warn">
              <div className="check__head">
                <Glyph name="warn" />
                <span className="check__text">{facts.notTested}</span>
              </div>
            </div>
          ) : null}
          <FactLines label="Files and packages" rows={[...facts.files, ...facts.installed]} diffs={diffs} />
          {facts.links.length > 0 ? <p className="card__quiet">{facts.links}</p> : null}
          {facts.locks.length > 0 ? <p className="card__quiet">Left by another command with network, without the diff:</p> : null}
          <FactLines label="Lock files" rows={facts.locks} />
          {facts.stays !== null ? (
            <div className="fact-list fact-list--warn">
              {facts.stays.texts.map((text) => (
                <p key={text} className="fact-list__title">
                  {text}
                </p>
              ))}
              <p>To get the new packages, run this in the project after you keep the changes:</p>
              <pre className="card__command">{facts.stays.command}</pre>
            </div>
          ) : null}
          <FactLists lists={facts.lists.filter((list) => list.tone !== "bad")} />
          {facts.commands !== null ? <CommandsBlock commands={facts.commands} /> : null}
          {facts.caches.length > 0 ? <p className="card__quiet">Left out: {facts.caches}.</p> : null}
        </>
      )}
      <p className="card__quiet">Nothing is in your project yet. {NEVER_AUTOMATIC}</p>
    </AskCard>
  );
}

/** CheckRunningCard shows the last check while it runs. */
function CheckRunningCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const safe = readQuestionLoose(question);
  return (
    <AskCard
      label="Last check"
      title={safe.title.length > 0 ? safe.title : "Checking the result again"}
      side={<Glyph name="run" />}
      busy={true}
      waiting={false}
      actions={
        <AnswerButtons
          answering={answering}
          buttons={[{ key: "skip", label: "Skip the check", main: false, onClick: () => { onAnswer("skip"); } }]}
        />
      }
    >
      <pre className="card__command">{safe.detail}</pre>
    </AskCard>
  );
}

/** KeepFilesCard asks which groups of files, changed outside the plan, to keep. */
function KeepFilesCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const safe = readQuestionLoose(question);
  const groups = safe.options ?? [];
  const [checked, setChecked] = React.useState<Record<number, boolean>>({});
  const numbers = groupNumbers(groups.map((_, index) => checked[index] === true));
  return (
    <AskCard
      label="Keep files"
      title={safe.title.length > 0 ? safe.title : "Keep these files?"}
      busy={answering}
      actions={
        <div className="question-actions">
          <button type="button" className="button button--ghost" disabled={answering} onClick={() => { onAnswer("reject"); }}>
            Keep nothing
          </button>
          <button type="button" className="button button--ghost" disabled={answering} onClick={() => { onAnswer("approve"); }}>
            Keep all
          </button>
          <button type="button" className="button button--primary" disabled={answering || numbers.length === 0} onClick={() => { onAnswer("keep_some", numbers); }}>
            Keep selected
          </button>
        </div>
      }
    >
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
      {safe.detail.length > 0 ? <CollapsibleText text={safe.detail} label="files" bodyClassName="card__detail" maxLines={12} /> : null}
      <p className="card__quiet">{NEVER_AUTOMATIC}</p>
    </AskCard>
  );
}

// ---- a command that needs more access --------------------------------------

const ACCESS_LABEL: Partial<Record<Decision, string>> = { approve: "Allow once", reject: "Refuse", quit: "Stop the turn" };

/** The buttons of a question in the order: stop, no, the other answers, and the main yes last. */
function orderedChoices(question: Question, labels: Partial<Record<Decision, string>>): readonly { readonly decision: Decision; readonly label: string; readonly main: boolean }[] {
  const choices = safeArray(question.choices).filter((choice) => choice !== null && typeof choice === "object" && safeText(choice.label).length > 0);
  const no: readonly Decision[] = ["quit", "reject", "no"];
  const main = choices.find((choice) => !no.includes(choice.decision));
  const rank = (decision: Decision): number => (no.includes(decision) ? no.indexOf(decision) : 3);
  const rest = choices.filter((choice) => choice !== main).sort((left, right) => rank(left.decision) - rank(right.decision));
  return [...rest, ...(main !== undefined ? [main] : [])].map((choice) => ({
    decision: choice.decision,
    label: labels[choice.decision] ?? safeText(choice.label),
    main: choice === main,
  }));
}

function choiceButtons(question: Question, onAnswer: OnAnswer, labels: Partial<Record<Decision, string>> = {}): readonly AnswerButtonView[] {
  return orderedChoices(question, labels).map((choice) => ({
    key: `${choice.decision}-${choice.label}`,
    label: choice.label,
    main: choice.main,
    onClick: () => {
      onAnswer(choice.decision);
    },
  }));
}

/** AccessCard asks about one command that wants the network or your machine. */
function AccessCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const access = question.access;
  if (access === undefined) {
    return <GenericCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  const facts = accessFacts(access);
  const diffs = splitDiffs(safeText(question.diff));
  return (
    <AskCard
      label={facts.title}
      title={facts.title}
      tone={facts.tone}
      busy={answering}
      actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, ACCESS_LABEL)} />}
    >
      <pre className="card__command">{facts.command}</pre>
      {facts.folder.length > 0 ? <p>It runs in {facts.folder}.</p> : null}
      {facts.lent.length > 0 || diffs.length > 0 ? (
        <div className="fact-list">
          <p className="fact-list__title">It gets these files as they wait in the sealed copy:</p>
          <FactLines label="Files it gets" rows={facts.lent} diffs={diffs} open />
        </div>
      ) : null}
      {facts.facts.map((fact) => (
        <p key={fact}>{fact}</p>
      ))}
      <FactLists lists={facts.lists} />
      {facts.warnings.map((note) => (
        <p key={note} className="card__note">
          <Glyph name="warn" /> <span>{note}</span>
        </p>
      ))}
      {facts.notes.map((note) => (
        <p key={note} className="card__quiet">
          {note}
        </p>
      ))}
      <p className="card__quiet">{NEVER_AUTOMATIC}</p>
    </AskCard>
  );
}

// ---- the plan --------------------------------------------------------------

// A plan_approval question shows the plan only when it approves THIS plan: the
// core prefixes "plan: " in some places, so the title and the plan summary match
// exactly or one ends with the other. Any other plan_approval question (a second
// write confirmation) keeps its own title and detail.
function planCoversQuestion(question: Question, plan: PlanData): boolean {
  const title = question.title.trim();
  const summary = plan.summary.trim();
  if (title.length === 0 || summary.length === 0) {
    return false;
  }
  return title === summary || title.endsWith(summary) || summary.endsWith(title);
}

/** questionUsesPlan says that the question asks about the plan the page shows. */
export function questionUsesPlan(question: Question | null, plan: PlanData | null): boolean {
  if (question === null || plan === null || question.kind !== "plan_approval") {
    return false;
  }
  const safePlan = readPlan(plan);
  return safePlan !== null && planCoversQuestion(readQuestionLoose(question), safePlan);
}

function PlanColumn({
  title,
  items,
  className,
  note,
}: {
  readonly title: string;
  readonly items: readonly string[];
  readonly className?: string;
  readonly note?: (item: string) => string;
}): React.ReactElement | null {
  if (items.length === 0) {
    return null;
  }
  return (
    <div className={cx("plan-column", className)}>
      <h3>{title}</h3>
      <ul className="plan-list">
        {items.map((item, index) => (
          <li key={`${index}-${item}`}>
            <code>{item}</code>
            {note !== undefined && note(item).length > 0 ? <span className="plan-list__note">{note(item)}</span> : null}
          </li>
        ))}
      </ul>
    </div>
  );
}

/** PlanCard is the plan in the chat: numbered steps, then files, commands and MCP tools. */
export function PlanCard({ plan, detail = "", label = "Proposed plan" }: { readonly plan: PlanData; readonly detail?: string; readonly label?: string }): React.ReactElement {
  const safe = readPlan(plan);
  if (safe === null) {
    return (
      <section className="plan" aria-label={label}>
        <h2>Plan</h2>
        <p className="muted">The plan details could not be read from this event.</p>
      </section>
    );
  }
  const steps = safeArray(safe.steps);
  const later = safeArray(safe.later);
  const summary = safeText(safe.summary).trim().replace(/^plan:\s*/i, "");
  const texts = [safeText(safe.preview), detail].filter((text) => text.length > 0 && planPreviewAddsDetail(text, safe));
  return (
    <section className="plan" aria-label={label}>
      <h2>Plan</h2>
      {summary.length > 0 ? (
        <p className="plan__summary">
          <WithCode text={summary} />
        </p>
      ) : null}
      {steps.length > 0 ? (
        <ol className="plan-steps" aria-label="Steps">
          {steps.map((step, index) => (
            <li key={`${index}-${step}`}>
              <span>
                <WithCode text={step} />
              </span>
            </li>
          ))}
        </ol>
      ) : null}
      <PlanColumn title="Files" items={safeArray(safe.files)} note={(file) => (later.includes(file) ? "runs code later, so it asks again" : "")} />
      <PlanColumn title="Commands" items={safeArray(safe.commands)} className="plan-column--commands" />
      <PlanColumn title="MCP tools" items={safeArray(safe.mcp_tools)} />
      <PlanColumn title="Named write roots" items={safeArray(safe.absolute_paths)} />
      {[...new Set(texts)].map((text) => (
        <CollapsibleText key={text} text={text} label="preview" bodyClassName="card__detail" maxLines={40} maxChars={16000} />
      ))}
    </section>
  );
}

const PLAN_LABEL: Partial<Record<Decision, string>> = { approve: "Run plan", approve_all: "Run it and ask less", reject: "Reject", quit: "Stop" };

/** PlanQuestionCard asks for the yes to the plan above it. */
function PlanQuestionCard({ question, plan, answering, onAnswer }: { readonly question: Question; readonly plan: PlanData; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const count = (items: readonly string[] | undefined, one: string, many: string): string[] =>
    safeArray(items).length > 0 ? [countOf(safeArray(items).length, one, many)] : [];
  const size = [...count(plan.files, "file", "files"), ...count(plan.commands, "command", "commands"), ...count(plan.mcp_tools, "MCP tool", "MCP tools")];
  const less = safeArray(question.choices).some((choice) => choice.decision === "approve_all");
  return (
    <AskCard
      label="Plan approval"
      title="Run this plan?"
      busy={answering}
      {...(size.length > 0 ? { side: <span className="card__side">{size.join(", ")}</span> } : {})}
      actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, PLAN_LABEL)} />}
    >
      {plan.sealed === true ? (
        <p className="card__quiet">
          Linux keeps every command inside this plan. Any other file it changes stays out of your project until you say yes at the end.
        </p>
      ) : null}
      {less ? <p className="card__quiet">Run it and ask less: {STILL_ASKS}</p> : null}
    </AskCard>
  );
}

export function PlanApprovedCard({ plan }: { readonly plan: PlanData }): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const safe = readPlan(plan);
  const files = safeArray(safe?.files).length;
  const commands = safeArray(safe?.commands).length;
  const steps = safeArray(safe?.steps).length;
  const parts = [countOf(files, "file", "files"), countOf(commands, "command", "commands"), ...(steps > 0 ? [countOf(steps, "step", "steps")] : [])];
  return (
    <section className="card--plan-approved" aria-label="Approved plan">
      <button
        type="button"
        className="plan-approved__summary"
        aria-expanded={open}
        onClick={() => {
          setOpen((value) => !value);
        }}
      >
        <Glyph name="ok" />
        <span className="plan-approved__text">Plan approved · {parts.join(" · ")}</span>
        <span className="plan-approved__toggle">{open ? "Hide" : "Show"}</span>
      </button>
      {open ? <PlanCard plan={plan} /> : null}
    </section>
  );
}

export function AnsweredQuestionCard({ item }: { readonly item: AnsweredQuestionView }): React.ReactElement {
  const safe = readQuestionLoose(item?.question);
  const tag = QUESTION_TAG[safe.kind] ?? (safeText(safe.kind).length > 0 ? humanKind(safe.kind) : "Question");
  // 0.7.1 A19: an answered question collapses to one muted line.
  return (
    <p className="answered-line" aria-label={`Answered: ${tag}`}>
      <span>{tag}</span>
      <span className="answered-line__title">{reveal(safeText(safe.title))}</span>
      <span className="answered-line__answer">You answered: {safeText(item?.label) || "answered"}</span>
    </p>
  );
}

// ---- the clarifying question -----------------------------------------------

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
    <AskCard
      label="Clarifying question"
      title={title.length > 0 ? title : "Which do you mean?"}
      busy={answering}
      actions={
        <div className="question-actions">
          <button type="button" className="button button--ghost" disabled={answering} onClick={onCancel}>
            <kbd className="clarify-key">c</kbd> Cancel
          </button>
          <button
            type="button"
            className="button button--ghost"
            disabled={answering}
            onClick={() => {
              onAnswer("skip");
            }}
          >
            <kbd className="clarify-key">s</kbd> Skip
          </button>
        </div>
      }
    >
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
    </AskCard>
  );
}

// ---- every other question --------------------------------------------------

function numberedPreview(detail: string): string {
  const width = String(detail.split("\n").length).length;
  return detail
    .split("\n")
    .map((line, index) => `${String(index + 1).padStart(width, " ")}  ${line}`)
    .join("\n");
}

/**
 * splitCommand takes the marked command out of the detail of a host_command
 * question that has only text. command is null when the detail is the command
 * alone.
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

/**
 * WEB-32c: the local-service hint reuses the remote_confirm backend kind. It is
 * told apart by its three choices alone: a remote host can have a name that looks
 * local, and then the card has to say what leaves this machine.
 */
function isLocalServiceQuestion(question: {
  readonly kind: string;
  readonly choices: readonly { readonly label: string }[];
}): boolean {
  if (question.kind !== "remote_confirm") {
    return false;
  }
  const labels = question.choices.map((choice) => choice.label.toLowerCase());
  return labels.some((label) => label.includes("continue without this check") || label.includes("start it and retry"));
}

/** GenericCard draws a question from its title, its text and its choices. */
function GenericCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  // Defensive read: a malformed or unknown-kind question still renders a
  // generic card with a heading and its offered choices instead of throwing.
  const safe = readQuestionLoose(question);
  const kind = safe.kind;
  const title = safeText(safe.title).trim();
  const detail = safeText(safe.detail);
  const choices = safeArray(safe.choices).filter((choice) => choice !== null && typeof choice === "object" && safeText(choice.label).length > 0);
  const localService = isLocalServiceQuestion({ kind, choices });
  const neverAuto = kind === "sensitive_write" || kind === "run_written_file" || kind === "host_command";
  const tag = localService ? "Local service unreachable" : (QUESTION_TAG[kind] ?? (safeText(kind).length > 0 ? humanKind(kind) : "Question"));
  const leaves = localService ? [] : whatLeaves(kind, detail);
  const heading = title.length > 0 ? title : "Confirmation required";
  const isDiff = kind === "sensitive_write" && parseUnifiedDiff(detail).hasHunks;
  const numbered = kind === "sensitive_write" && safe.plain !== true;
  const { lists, command } = kind === "host_command" ? splitCommand(detail) : { lists: detail, command: null };
  const diff = kind === "host_command" ? safeText(safe.diff) : "";
  const less = kind === "plan_approval" && choices.some((choice) => choice.decision === "approve_all");
  return (
    <AskCard
      label={tag}
      tag={tag}
      title={heading}
      tone={kind === "host_command" ? "warn" : "ask"}
      busy={answering}
      {...(safeText(safe.default).length > 0 ? { side: <span className="card__side">default: {safeText(safe.default)}</span> } : {})}
      actions={
        choices.length === 0 ? (
          <p className="muted card__none">No choices were offered by the core.</p>
        ) : (
          <AnswerButtons answering={answering} buttons={choiceButtons(safe, onAnswer, kind === "host_command" ? ACCESS_LABEL : kind === "plan_approval" ? { approve_all: "Run it and ask less" } : {})} />
        )
      }
    >
      {leaves.length > 0 ? (
        <div className="fact-list">
          <h3 className="fact-list__title">What leaves this machine</h3>
          <ul>
            {leaves.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
        </div>
      ) : null}
      {command !== null ? <pre className="card__command">{command}</pre> : null}
      {kind === "host_command" ? <FactLines label="Files it gets" rows={[]} diffs={splitDiffs(diff)} open /> : null}
      {isDiff ? (
        <DiffBlock diff={detail} path={/^\+\+\+ b\/(.+)$/m.exec(detail)?.[1] ?? "the change"} />
      ) : lists.length > 0 && planPreviewAddsDetail(detail, null) ? (
        <CollapsibleText
          text={numbered ? numberedPreview(lists) : lists}
          label="preview"
          bodyClassName="card__detail"
          maxLines={40}
          maxChars={16000}
          // It can be the command that waits for the yes, so nothing of it is folded away.
          defaultOpen
        />
      ) : null}
      {localService ? (
        <p className="card__quiet">
          <IconInfo /> This is a service running on this machine; no project data leaves it.
        </p>
      ) : null}
      {kind === "outside_plan" ? (
        <p className="card__note">
          <IconWarning /> This call is outside the approved plan and will ask again.
        </p>
      ) : null}
      {less ? <p className="card__quiet">Run it and ask less: {STILL_ASKS}</p> : null}
      {neverAuto ? <p className="card__quiet">{NEVER_AUTOMATIC}</p> : null}
    </AskCard>
  );
}

/** shownQuestion has every hidden character of the texts named. */
function shownQuestion(question: Question): Question {
  return {
    ...question,
    title: reveal(safeText(question.title)),
    detail: reveal(safeText(question.detail)),
    ...(typeof question.diff === "string" ? { diff: reveal(question.diff) } : {}),
    ...(Array.isArray(question.options) ? { options: question.options.filter((option) => typeof option === "string").map(reveal) } : {}),
  };
}

/** QuestionCard picks the card of a question. The plan itself stands in the chat (PlanCard). */
export function QuestionCard({
  question: asked,
  plan,
  answering,
  onAnswer,
  onCancel,
}: {
  readonly question: Question;
  readonly plan: PlanData | null;
  readonly answering: boolean;
  readonly onAnswer: OnAnswer;
  readonly onCancel: () => void;
}): React.ReactElement {
  const question = shownQuestion(asked);
  if (question.kind === "clarify") {
    return <ClarifyCard question={question} answering={answering} onAnswer={onAnswer} onCancel={onCancel} />;
  }
  if (question.kind === "check_running") {
    return <CheckRunningCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "keep_files") {
    const Card = (question.options ?? []).length === 0 ? ReviewCard : KeepFilesCard;
    return <Card question={question} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "host_command") {
    return <AccessCard question={readQuestionLoose(question)} answering={answering} onAnswer={onAnswer} />;
  }
  const safePlan = readPlan(plan);
  if (safePlan !== null && questionUsesPlan(question, safePlan)) {
    return <PlanQuestionCard question={readQuestionLoose(question)} plan={safePlan} answering={answering} onAnswer={onAnswer} />;
  }
  return <GenericCard question={question} answering={answering} onAnswer={onAnswer} />;
}
