import * as React from "react";
import type { Decision, PlanData, Question, SharedCard as SharedCardFacts } from "../types";
import { cx, humanKind, reveal } from "../format";
import { planPreviewAddsDetail, readPlan, readQuestionLoose } from "../live";
import { CLARIFY_TEXT_MAX, clarifyKeyAction, clarifyOptions, clarifyText } from "../clarify";
import { CHANGE_TEXT_MAX, groupNumbers, keepReviewDraft, onSelection, reviewDraft, selectExtra, selectedExtras } from "../answer";
import { parseUnifiedDiff, plainName, splitDiffs } from "../diff";
import { STILL_ASKS, accessFacts, countOf, fileRows, groupFiles, isLocalServiceQuestion, isWebSearchQuestion, keepGroups, reviewFacts, reviewHead } from "../review";
import type { CheckFacts, ExtraFacts, FactList, FactRow, FileGroup, KeepGroup, LookFacts, ReviewHead, Tone } from "../review";
import "../styles/ask.css";
import { WithCode } from "./CodeBlock";
import { CollapsibleText } from "./CollapsibleText";
import { DiffBlock } from "./DiffBlock";
import { HoldButton } from "./HoldButton";
import { PictureDialog, PictureImage } from "./Pictures";
import { PlanOutline } from "./ShownPlan";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import type { ShownPicture } from "../pictures";
import { caughtLine, filesLine, workersOf } from "../teamBoard";
import type { Board } from "../teamBoard";
import { effectOf } from "../effect";
import { askReason } from "../shownPlan";
import { dollars } from "../teams";
import { IconChevron, IconInfo, IconWarning } from "../icons";

type OnAnswer = (decision: Decision, text?: string) => void;
/** Opens the Changes page at the diff of this file. */
type OnOpenFile = (path: string) => void;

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
  show_plan: "Plan",
  start_app: "Start the app",
  start_teams: "Start teams",
};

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
  /** It opens the field of "Change something". */
  readonly change?: boolean;
  /** A click is not enough: it is held for a moment. */
  readonly hold?: boolean;
  readonly onClick: () => void;
}

function AnswerButtons({ buttons, answering }: { readonly buttons: readonly AnswerButtonView[]; readonly answering: boolean }): React.ReactElement {
  return (
    <div className="question-actions">
      {buttons.map((button) => button.hold === true ? (
        <HoldButton key={button.key} label={answering ? "Sending…" : button.label} disabled={answering} onDone={button.onClick} />
      ) : (
        <button
          key={button.key}
          type="button"
          className={cx("button", button.main ? "button--primary" : "button--ghost")}
          disabled={answering}
          aria-busy={answering}
          {...(button.change === true ? { "data-change": true } : {})}
          onClick={button.onClick}
        >
          {answering && button.main ? "Sending…" : button.label}
        </button>
      ))}
    </div>
  );
}

/** The lines of a file at the right side of its row, or how many files a folder has. */
export function Lines({ added, removed, files = 0 }: { readonly added: number; readonly removed: number; readonly files?: number }): React.ReactElement | null {
  if (added === 0 && removed === 0 && files === 0) {
    return null;
  }
  return (
    <span className="lines">
      {added > 0 ? <span className="lines__added">+{added}</span> : null}
      {added > 0 && removed > 0 ? " " : null}
      {removed > 0 ? <span className="lines__removed">−{removed}</span> : null}
      {files > 0 ? <span className="lines__files">{countOf(files, "file", "files")}</span> : null}
    </span>
  );
}

function RowText({ row }: { readonly row: FactRow | FileGroup }): React.ReactElement {
  return (
    <>
      <span className="fact__name">
        <code>{row.name}</code>
        {"matters" in row && row.matters.length > 0 ? <span className="fact__matters">{row.matters}</span> : null}
        {row.text.length > 0 ? <span className="fact__text">{row.text}</span> : null}
      </span>
      <Lines added={row.added} removed={row.removed} files={"files" in row ? row.files : 0} />
    </>
  );
}

/** useSelected is which extras of a question are selected, as "1,3". */
export function useSelected(id: string): string {
  const [selected, setSelected] = React.useState(() => selectedExtras(id));
  React.useEffect(() => {
    const read = (): void => { setSelected(selectedExtras(id)); };
    read();
    return onSelection(read);
  }, [id]);
  return selected;
}

/** The box of one extra. Nothing of it is kept until the user checks it. */
export function ExtraBox({ id, extra, answering, children }: { readonly id: string; readonly extra: ExtraFacts; readonly answering: boolean; readonly children: React.ReactNode }): React.ReactElement {
  const selected = useSelected(id);
  return (
    <label className="clarify-option">
      <input
        type="checkbox"
        checked={selected.split(",").includes(String(extra.number))}
        disabled={answering}
        onChange={(event: React.ChangeEvent<HTMLInputElement>) => { selectExtra(id, extra.number, event.target.checked); }}
      />
      <span>{children}</span>
    </label>
  );
}

/** Build output and what test commands left, each with one box for all of it. */
function ExtraRows({ id, extras, answering, onOpen }: { readonly id: string; readonly extras: readonly ExtraFacts[]; readonly answering: boolean; readonly onOpen: OnOpenFile | undefined }): React.ReactElement {
  const part = (title: string, list: readonly ExtraFacts[]): React.ReactElement | null =>
    list.length === 0 ? null : (
      <div className="fact-list">
        <p className="fact-list__title">{title}</p>
        <ul aria-label={title}>
          {list.map((extra) => (
            <li key={extra.number}>
              <ExtraBox id={id} extra={extra} answering={answering}>
                {extra.tests ? extra.paths.map((path, index) => <React.Fragment key={path}>{index > 0 ? ", " : null}<code>{path}</code></React.Fragment>) : <code>{extra.name}</code>}
                <span className="fact__text"> {extra.text}</span>
              </ExtraBox>
              {onOpen !== undefined ? <button type="button" className="button button--ghost" onClick={() => { onOpen(extra.name); }}>Show files</button> : null}
            </li>
          ))}
        </ul>
      </div>
    );
  return (
    <>
      {part("Build output, not kept because a build makes it again. Select it to keep it too:", extras.filter((extra) => !extra.tests))}
      {part("Left by test commands, not kept. Select it to keep it too:", extras.filter((extra) => extra.tests))}
    </>
  );
}

/** Files whose diffs are the question: each one opens in place. A diff without a row gets one, so nothing is lost. */
function DiffRows({ label, rows, diffs }: { readonly label: string; readonly rows: readonly FactRow[]; readonly diffs: ReturnType<typeof splitDiffs> }): React.ReactElement | null {
  if (rows.length === 0) {
    return null;
  }
  // More files than this start folded, so that the rest of the card stays near.
  const open = diffs.length <= 5;
  return (
    <ul className="facts" aria-label={label}>
      {rows.map((row, index) => {
        const diff = diffs.find((entry) => entry.path === plainName(row.name))?.diff ?? "";
        return (
          <li key={`${index}-${row.name}`}>
            {diff.trim().length > 0 ? (
              <details className="fact__file" open={open}>
                <summary className="fact__row">
                  <RowText row={row} />
                </summary>
                <DiffBlock diff={diff} path={row.name} />
              </details>
            ) : (
              <div className="fact__row">
                <RowText row={row} />
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** One plain row. Its diff is on the Changes page, one click away. */
function PlainRow({ row, onOpen }: { readonly row: FactRow; readonly onOpen: OnOpenFile | undefined }): React.ReactElement {
  return onOpen === undefined ? (
    <div className="fact__row">
      <RowText row={row} />
    </div>
  ) : (
    <button type="button" className="fact__row fact__row--opens" onClick={() => { onOpen(row.name); }}>
      <RowText row={row} />
    </button>
  );
}

function PlainRows({ label, rows, onOpen }: { readonly label: string; readonly rows: readonly (FactRow | FileGroup)[]; readonly onOpen: OnOpenFile | undefined }): React.ReactElement | null {
  return rows.length === 0 ? null : (
    <ul className="facts" aria-label={label}>
      {rows.map((row, index) => (
        <li key={`${index}-${row.name}`}>
          {"rows" in row ? (
            <details className="fact__group">
              <summary className="fact__row">
                <RowText row={row} />
              </summary>
              <PlainRows label={row.name} rows={row.rows} onOpen={onOpen} />
            </details>
          ) : (
            <PlainRow row={row} onOpen={onOpen} />
          )}
        </li>
      ))}
    </ul>
  );
}

export const TONE_GLYPH: Readonly<Record<Tone, GlyphName>> = { ok: "ok", bad: "bad", warn: "warn", ask: "warn" };

function CheckRow({ check }: { readonly check: CheckFacts }): React.ReactElement {
  return (
    <div className={cx("check", `check--${check.tone}`)}>
      <div className="check__head">
        <Glyph name={TONE_GLYPH[check.tone]} />
        <span className="check__text">
          {check.name.length > 0 ? <code>{check.name}</code> : null} {check.head}
        </span>
        {check.side.length > 0 ? <span className="check__side">{check.side}</span> : null}
      </div>
      {check.command.length > 0 ? <pre className="check__command">{check.command}</pre> : null}
      {check.lines.map((line) => (
        <p key={line} className="check__note">
          {line}
        </p>
      ))}
      {check.output.length > 0 && check.tone !== "ok" ? (
        <pre className="check__output" tabIndex={0} aria-label="The last lines it printed">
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

/** LookRow is what was looked at and found, with the pictures. The Changes page has the same. */
export function LookRow({ look, question }: { readonly look: LookFacts; readonly question: string }): React.ReactElement {
  const [opened, setOpened] = React.useState<ShownPicture | null>(null);
  return (
    <div className={cx("check", look.tone === "warn" && "check--warn")}>
      <div className="check__head">
        <Glyph name={look.tone === "warn" ? "warn" : "dot"} />
        <span className="check__text">{look.head}</span>
      </div>
      {look.output.length > 0 ? (
        <pre className="check__output" tabIndex={0} aria-label="The last lines the app printed">
          {look.output}
        </pre>
      ) : null}
      {look.found.map((line, index) => (
        <p key={`${index}-${line}`} className="check__note check__note--found">
          {line}
        </p>
      ))}
      {look.pictures.length > 0 ? (
        <div className="check__pictures">
          {look.pictures.map(({ hash, name, width, height }) => {
            const picture: ShownPicture = { src: `/api/questions/${encodeURIComponent(question)}/pictures/${hash}`, name, width, height };
            return (
              <button key={hash} type="button" className="look-picture" aria-label={`${name}, open it large`} onClick={() => { setOpened(picture); }}>
                <PictureImage picture={picture} className="look-picture__image" />
              </button>
            );
          })}
        </div>
      ) : null}
      {look.notes.map((note) => (
        <p key={note} className="check__note">
          {note}
        </p>
      ))}
      {opened !== null ? <PictureDialog picture={opened} onClose={() => { setOpened(null); }} /> : null}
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

// ---- the last question -----------------------------------------------------

export interface ChangeText {
  readonly id: string;
  readonly typing: boolean;
  readonly draft: string;
  readonly setDraft: (text: string) => void;
  readonly show: (on: boolean) => void;
  /** The form around the answers and the field. */
  readonly form: { current: HTMLFormElement | null };
}

/** useChangeText is the field of "Change something". The card and the Changes page share its draft. */
export function useChangeText(id: string): ChangeText {
  const [typing, setTyping] = React.useState(() => reviewDraft(id).typing);
  const [draft, setDraft] = React.useState(() => reviewDraft(id).text);
  React.useEffect(() => {
    keepReviewDraft(id, { typing, text: draft });
  }, [id, typing, draft]);
  const form = React.useRef<HTMLFormElement>(null);
  // Only a click moves the focus. A question that comes back with a draft does not.
  const clicked = React.useRef(false);
  React.useEffect(() => {
    if (clicked.current) {
      clicked.current = false;
      form.current?.querySelector<HTMLElement>(typing ? "textarea" : "[data-change]")?.focus();
    }
  }, [typing]);
  const show = (on: boolean): void => {
    clicked.current = true;
    setTyping(on);
  };
  return { id, typing, draft, setDraft, show, form };
}

export function ChangeForm({ change, answering, onAnswer, className, children }: { readonly change: ChangeText; readonly answering: boolean; readonly onAnswer: OnAnswer | undefined; readonly className: string; readonly children: React.ReactNode }): React.ReactElement {
  return (
    <form
      ref={change.form}
      className={className}
      onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const wish = change.draft.trim();
        if (change.typing && wish.length > 0 && !answering) {
          onAnswer?.("change", wish);
          keepReviewDraft(change.id, { typing: false, text: "" });
        }
      }}
    >
      {children}
    </form>
  );
}

export function ChangeField({
  change,
  answering,
  placeholder = "What should change? It goes on in the same sealed copy.",
}: {
  readonly change: ChangeText;
  readonly answering: boolean;
  readonly placeholder?: string;
}): React.ReactElement {
  return (
    <textarea
      className="change-field"
      aria-label="What should change"
      placeholder={placeholder}
      rows={2}
      maxLength={CHANGE_TEXT_MAX}
      value={change.draft}
      disabled={answering}
      onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
        change.setDraft(event.target.value);
      }}
    />
  );
}

/** ReviewAnswers are the buttons of the last question, or Back and Send while the user types. */
export function ReviewAnswers({ head, change, answering, onAnswer }: { readonly head: ReviewHead; readonly change: ChangeText; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  if (change.typing) {
    return (
      <div className="question-actions">
        <button type="button" className="button button--ghost" disabled={answering} onClick={() => { change.show(false); }}>
          Back
        </button>
        <button type="submit" className="button button--primary" disabled={answering || change.draft.trim().length === 0}>
          {answering ? "Sending…" : "Send"}
        </button>
      </div>
    );
  }
  return (
    <AnswerButtons
      answering={answering}
      buttons={head.buttons.map((button) => ({
        key: button.decision === "change" && button.text !== undefined ? "both" : button.decision,
        label: button.label,
        main: button.main,
        change: button.decision === "change" && button.text === undefined,
        onClick: () => {
          if (button.decision === "change" && button.text === undefined) {
            change.show(true);
          } else {
            onAnswer(button.decision, button.text);
          }
        },
      }))}
    />
  );
}

/** TeamRows is what each worker leaves, over the files. */
function TeamRows({ board }: { readonly board: Board }): React.ReactElement | null {
  const workers = workersOf(board).filter((member) => member.files.length > 0);
  return workers.length === 0 ? null : (
    <ul className="team-kept" aria-label="Who changed what">
      {workers.map((member) => (
        <li key={member.name}>
          <span className="team-kept__name">{member.title}</span>
          <span className="team-kept__files">{filesLine(member)}</span>
          <Lines added={member.added} removed={member.removed} />
        </li>
      ))}
    </ul>
  );
}

/**
 * ReviewCard is the one question at the end of a turn that worked first. It has
 * what matters for the yes; everything else is on the Changes page.
 */
function ReviewCard({
  question,
  answering,
  onAnswer,
  onOpenFile,
  board,
}: {
  readonly board: Board | null;
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: OnAnswer;
  readonly onOpenFile?: OnOpenFile | undefined;
}): React.ReactElement {
  const safe = readQuestionLoose(question);
  const change = useChangeText(question.question_id);
  const head = reviewHead(safe, useSelected(question.question_id));
  const canKeep = safe.choices.some((choice) => choice.decision === "approve");
  const facts = safe.review !== undefined ? reviewFacts(safe.review, canKeep) : null;
  const caught = board === null ? "" : caughtLine(board);
  const files = groupFiles(fileRows(safe));
  // The files of a team are one line for each worker. What can run code later stays in sight.
  const team = board !== null && workersOf(board).some((member) => member.files.length > 0);
  const inSight = team ? files.filter((row) => !("matters" in row) || row.matters.length > 0) : files;
  const folded = files.filter((row) => !inSight.includes(row));
  return (
    <AskCard
      label="Keep the changes"
      title={board !== null && head.title === "Keep these changes?" ? "Keep the work of the team?" : head.title}
      tone={head.tone}
      busy={answering}
      actions={
        <ChangeForm className="card__answers" change={change} answering={answering} onAnswer={onAnswer}>
          {change.typing ? <ChangeField change={change} answering={answering} /> : null}
          <ReviewAnswers head={head} change={change} answering={answering} onAnswer={onAnswer} />
        </ChangeForm>
      }
    >
      {facts === null ? (
        // An older server sends no facts, so the text and the diffs are the question.
        <>
          {safe.detail.length > 0 ? (
            <CollapsibleText text={safe.detail} label="check and files" bodyClassName="card__detail" maxLines={60} maxChars={16000} />
          ) : null}
          <DiffRows label="Files" rows={fileRows(safe)} diffs={splitDiffs(safe.diff ?? "")} />
        </>
      ) : (
        <>
          {facts.alerts.map((alert) => (
            <p key={alert} className="card__alert">
              {alert}
            </p>
          ))}
          <FactLists lists={facts.lists.filter((list) => list.tone === "bad")} />
          {facts.check !== null ? <CheckRow check={caught.length > 0 ? { ...facts.check, notes: [`On the way ${caught}.`, ...facts.check.notes] } : facts.check} /> : null}
          {facts.notTested.length > 0 ? (
            <div className="check check--warn">
              <div className="check__head">
                <Glyph name="warn" />
                <span className="check__text">{facts.notTested}</span>
              </div>
            </div>
          ) : null}
          {facts.notWhole.length > 0 ? <p className="card__alert">{facts.notWhole}</p> : null}
          {facts.look !== null ? <LookRow look={facts.look} question={question.question_id} /> : null}
          {team && board !== null ? <TeamRows board={board} /> : null}
          <PlainRows label="Files and packages" rows={[...inSight, ...facts.packages]} onOpen={onOpenFile} />
          {folded.length > 0 ? (
            <details className="fact__group">
              <summary className="fact__row team-kept__all">
                <IconChevron size={10} className="chevron" />
                <span className="fact__name">{folded.length === files.length ? "All files" : "The other files"}</span>
              </summary>
              <PlainRows label="Files" rows={folded} onOpen={onOpenFile} />
            </details>
          ) : null}
          <ExtraRows id={question.question_id} extras={facts.extras} answering={answering} onOpen={onOpenFile} />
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
        </>
      )}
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

/** What one group of a KeepFilesCard is about: a diff that opens, or its lines. */
function GroupFiles({ group, diffs }: { readonly group: KeepGroup; readonly diffs: ReturnType<typeof splitDiffs> }): React.ReactElement | null {
  const { row, lines } = group;
  const diff = row === null ? "" : diffs.find((entry) => entry.path === plainName(row.name))?.diff ?? "";
  if (row === null || diff.trim().length === 0) {
    return lines.length > 0 ? <CollapsibleText text={lines} label="files" className="keep-group" bodyClassName="card__detail" maxLines={6} /> : null;
  }
  return (
    <details className="fact__file keep-group" open={diffs.length <= 5}>
      <summary className="fact__row">
        <span className="fact__text">{`${row.kind}, +${row.added} -${row.removed}`}</span>
      </summary>
      <DiffBlock diff={diff} path={row.name} />
    </details>
  );
}

/** KeepFilesCard asks which groups of files to keep. Each group has its diff or its files below it. */
function KeepFilesCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const safe = readQuestionLoose(question);
  const { groups, first, rest } = keepGroups(safe);
  const diffs = splitDiffs(safe.diff ?? "");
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
            None of these
          </button>
          <button type="button" className="button button--ghost" disabled={answering} onClick={() => { onAnswer("approve"); }}>
            All of these
          </button>
          <button type="button" className="button button--primary" disabled={answering || numbers.length === 0} onClick={() => { onAnswer("keep_some", numbers); }}>
            Keep selected
          </button>
        </div>
      }
    >
      <DiffRows label="Look at these first" rows={first} diffs={diffs.filter((entry) => first.some((item) => plainName(item.name) === entry.path))} />
      <ul className="clarify-options">
        {groups.map((group, index) => (
          <li key={`${index}-${group.text}`}>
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
              <span>{group.text}</span>
            </label>
            <GroupFiles group={group} diffs={diffs} />
          </li>
        ))}
      </ul>
      {rest.length > 0 ? <CollapsibleText text={rest} label="files" bodyClassName="card__detail" maxLines={12} /> : null}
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

const USE_LABEL: Partial<Record<Decision, string>> = { approve: "Yes, use it", reject: "Don't use it", quit: "Stop the team" };
const PROVIDER = /^The team (.+) wants to use (\S+)\. (The files, .+)$/;

/** ProviderCard asks before the members of a team send their work to another computer. */
function ProviderCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const [, team = "", host = "", rest = ""] = PROVIDER.exec(question.title) ?? [];
  const title = `May ${team} use ${host}?`;
  return (
    <AskCard label={title} title={title} tone="warn" busy={answering} actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, USE_LABEL)} />}>
      <p>{rest}</p>
      <pre className="card__command">{question.detail}</pre>
    </AskCard>
  );
}

const BUILDER = /^The team (.+) has no worker that may change files\. Add a builder\?$/;
const BUILDER_LABEL: Partial<Record<Decision, string>> = { approve: "Add the builder", reject: "No, the lead builds", quit: "Stop the team" };

/** BuilderCard asks whether a team without one gets a worker that changes files. */
function BuilderCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const title = `Add a builder to ${BUILDER.exec(question.title)?.[1] ?? "the team"}?`;
  return (
    <AskCard label={title} title={title} tone="ask" busy={answering} actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, BUILDER_LABEL)} />}>
      <p>No worker of this team may change files, and this job needs files.</p>
      {question.detail.split("\n").map((line) => (
        <p key={line} className="card__quiet">
          {line}
        </p>
      ))}
    </AskCard>
  );
}

const OUTSIDE = "it acts outside the sandbox";
const SEND_LABEL: Partial<Record<Decision, string>> = { approve: "Send", reject: "Do not send", quit: "Stop the team" };
const PAGE_LABEL: Partial<Record<Decision, string>> = { approve: "Open it", reject: "Do not open", quit: "Stop the team" };
const CALL_LABEL: Partial<Record<Decision, string>> = { approve: "Allow this call", reject: "Refuse", quit: "Stop the team" };

/** ActCard asks before a worker of a team does something outside, such as a message. The whole call stands in it. */
function ActCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const tool = / wants to use (\S+)\. /.exec(question.title)?.[1] ?? "";
  const sends = /send|post|mail|message|reply|notify/i.test(tool.split("__").at(-1) ?? "");
  const title = sends ? "Send this message?" : "Allow this call?";
  return (
    <AskCard label={title} title={title} tone="warn" busy={answering} actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, sends ? SEND_LABEL : CALL_LABEL)} />}>
      <p>{question.title.replace(/^\S+ asks: /, "")}</p>
      <pre className="card__command">{question.access?.command ?? question.detail}</pre>
    </AskCard>
  );
}

const PAGE = /^\S+ asks: (.+ wants to open a page of .+)$/s;

/** PageCard asks before a web worker of a team opens a page. */
function PageCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  return (
    <AskCard label="Open this page?" title="Open this page?" tone="warn" busy={answering} actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, PAGE_LABEL)} />}>
      <p>{PAGE.exec(question.title)?.[1]}</p>
      <pre className="card__command">{question.detail}</pre>
    </AskCard>
  );
}

/** AccessCard asks about one command that wants the network or your machine. */
function AccessCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const access = question.access;
  if (access === undefined) {
    if (PAGE.test(question.title)) {
      return <PageCard question={question} answering={answering} onAnswer={onAnswer} />;
    }
    if (BUILDER.test(question.title)) {
      return <BuilderCard question={question} answering={answering} onAnswer={onAnswer} />;
    }
    return PROVIDER.test(question.title) ? <ProviderCard question={question} answering={answering} onAnswer={onAnswer} /> : <GenericCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  if (access.why === OUTSIDE && question.title.includes(" wants to use ")) {
    return <ActCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  const facts = accessFacts(access);
  const effect = effectOf(access);
  const buttons = choiceButtons(question, onAnswer, effect.length > 0 ? { ...ACCESS_LABEL, approve: "Hold to allow once" } : ACCESS_LABEL);
  const diff = safeText(question.diff);
  const lent = fileRows({ review: { added: 0, removed: 0, packages: 0, files: access.lent ?? [] }, diff });
  const diffs = splitDiffs(diff);
  return (
    <AskCard
      label={facts.title}
      title={facts.title}
      tone={facts.tone}
      busy={answering}
      actions={<AnswerButtons answering={answering} buttons={buttons.map((button) => ({ ...button, hold: effect.length > 0 && button.main }))} />}
    >
      {effect.length > 0 ? <p className="card__effect">{effect}</p> : null}
      <pre className="card__command">{facts.command}</pre>
      {facts.facts.length > 0 ? <p>{facts.facts.join(" ")}</p> : null}
      {lent.length > 0 ? (
        <div className="fact-list">
          <p className="fact-list__title">It gets these files as they wait in the sealed copy:</p>
          <DiffRows label="Files it gets" rows={lent} diffs={diffs} />
        </div>
      ) : null}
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
    </AskCard>
  );
}

const SHARED_LABEL: Partial<Record<Decision, string>> = { no: "Answer without them", reject: "Answer without them", yes: "Yes, let it read them", approve: "Yes, let it read them" };

/** SharedCard asks before the files of a project go to a remote host for the first time. */
function SharedCard({ question, shared, answering, onAnswer, onStop }: { readonly question: Question; readonly shared: SharedCardFacts; readonly answering: boolean; readonly onAnswer: OnAnswer; readonly onStop: () => void }): React.ReactElement {
  const title = `May ${shared.host} read the files of ${shared.project}?`;
  return (
    <AskCard
      label={title}
      title={title}
      tone="warn"
      busy={answering}
      actions={<AnswerButtons answering={answering} buttons={[{ key: "stop", label: "Stop", main: false, onClick: onStop }, ...choiceButtons(question, onAnswer, SHARED_LABEL)]} />}
    >
      <p>
        They leave this machine. A yes counts for every session of this project, also for files that you add later, until you take it back on the page of the project. A no counts for this chat only. What you wrote about the project goes along either way.
      </p>
      <ul className="card__files" aria-label="Files of the project">
        {shared.files.map((name) => (
          <li key={name}>{name}</li>
        ))}
      </ul>
    </AskCard>
  );
}

// ---- the plan of Auto, and its app -----------------------------------------

const BUILD_LABEL: Partial<Record<Decision, string>> = { reject: "Stop", change: "Change something", approve: "Build it" };

/** BuildCard asks before the first change of a big or unclear job. Without a readable plan the text is the plan. */
function BuildCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const { plan } = question;
  const change = useChangeText(question.question_id);
  const reason = askReason(plan?.because ?? "");
  const offered = safeArray(question.choices).map((choice) => choice?.decision);
  const buttons = (["reject", "change", "approve"] as const)
    .filter((decision) => offered.includes(decision))
    .map((decision) => ({ decision, label: BUILD_LABEL[decision] ?? decision, main: decision === "approve" }));
  const title = "Build it like this?";
  return (
    <AskCard
      label="Plan"
      title={title}
      busy={answering}
      {...(reason.length > 0 ? { side: <span className="card__side">{reason}</span> } : {})}
      actions={
        <ChangeForm className="card__answers" change={change} answering={answering} onAnswer={onAnswer}>
          {change.typing ? <ChangeField change={change} answering={answering} placeholder="What should change? You get a new plan." /> : null}
          <ReviewAnswers head={{ title, tone: "ask", buttons }} change={change} answering={answering} onAnswer={onAnswer} />
        </ChangeForm>
      }
    >
      {plan !== undefined ? (
        <PlanOutline plan={plan} />
      ) : (
        <CollapsibleText text={safeText(question.detail)} label="plan" bodyClassName="card__detail" maxLines={40} maxChars={16000} defaultOpen />
      )}
    </AskCard>
  );
}

/** StartAppCard asks before an app starts that goes on running on this machine. */
function StartAppCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const { app } = question;
  if (app === undefined) {
    return <GenericCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  const root = app.folder.length === 0 || app.folder === ".";
  return (
    <AskCard
      label="Start the app"
      title="Start this app on your machine?"
      tone="warn"
      busy={answering}
      actions={<AnswerButtons answering={answering} buttons={choiceButtons(question, onAnswer, { reject: "Do not start", approve: "Start it" })} />}
    >
      <pre className="card__command">{app.command}</pre>
      <p>
        It runs in {root ? "the folder of the project" : <code>{app.folder}</code>}
        {app.port > 0 ? `, on port ${app.port}` : ""}, outside the sandbox and with your access to files and the network. It keeps running until you stop it or Konsolai ends.
      </p>
      {app.replaces.length > 0 ? (
        <div className="fact-list">
          <p className="fact-list__title">It takes the place of the app that runs now:</p>
          <pre className="card__command">{app.replaces}</pre>
        </div>
      ) : null}
    </AskCard>
  );
}

/** StartTeamsCard is the one question before a general lead starts anything. It shows every message whole. */
function StartTeamsCard({ question, answering, onAnswer }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer }): React.ReactElement {
  const { teams } = question;
  const change = useChangeText(question.question_id);
  if (teams === undefined) {
    return <GenericCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  const label: Partial<Record<Decision, string>> = teams.back ? { reject: "Don't send", approve: "Send it" } : { reject: "Don't start", change: "Change something", approve: "Start" };
  const offered = safeArray(question.choices).map((choice) => choice?.decision);
  const buttons = (["reject", "change", "approve"] as const)
    .filter((decision) => offered.includes(decision))
    .map((decision) => ({ decision, label: label[decision] ?? decision, main: decision === "approve" }));
  const title = reveal(question.title);
  return (
    <AskCard
      label="Start teams"
      title={title}
      busy={answering}
      actions={
        <ChangeForm className="card__answers" change={change} answering={answering} onAnswer={onAnswer}>
          {change.typing ? <ChangeField change={change} answering={answering} placeholder="What should change? You get a new plan." /> : null}
          <ReviewAnswers head={{ title, tone: "ask", buttons }} change={change} answering={answering} onAnswer={onAnswer} />
        </ChangeForm>
      }
    >
      <ul className="start-teams" aria-label="Who gets what">
        {teams.parts.map((part) => (
          <li key={part.team}>
            <div className="start-teams__head">
              <span className="start-teams__team">{part.team}</span>
              <span className="start-teams__side">
                {part.after.length > 0 ? `after you kept the files of ${part.after.join(" and ")}, ` : ""}at most {dollars(part.money)}
              </span>
            </div>
            <p className="start-teams__message">{part.message}</p>
          </li>
        ))}
      </ul>
      <p>
        {teams.parts.length === 1 ? "This can cost" : "Together they can cost"} at most {dollars(teams.teams)}, and the general lead at most {dollars(teams.lead)}.{" "}
        {teams.back ? "It read text that people you don't know can write, so you see its message first." : "Each team still asks you about its files."}
      </p>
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

/** PlanParts are the numbered steps, then files, commands and MCP tools, and what only the text says. */
function PlanParts({ plan, detail }: { readonly plan: PlanData; readonly detail: string }): React.ReactElement {
  const steps = safeArray(plan.steps);
  const later = safeArray(plan.later);
  const summary = safeText(plan.summary).trim().replace(/^plan:\s*/i, "");
  const texts = [safeText(plan.preview), detail].filter((text) => text.length > 0 && planPreviewAddsDetail(text, plan));
  return (
    <>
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
      <PlanColumn title="Files" items={safeArray(plan.files)} note={(file) => (later.includes(file) ? "runs code later, so it asks again" : "")} />
      <PlanColumn title="Commands" items={safeArray(plan.commands)} className="plan-column--commands" />
      <PlanColumn title="MCP tools" items={safeArray(plan.mcp_tools)} />
      <PlanColumn title="Named write roots" items={safeArray(plan.absolute_paths)} />
      {[...new Set(texts)].map((text) => (
        <CollapsibleText key={text} text={text} label="preview" bodyClassName="card__detail" maxLines={40} maxChars={16000} />
      ))}
    </>
  );
}

/** PlanCard is a plan in the chat that no open question is about. */
export function PlanCard({ plan, detail = "", label = "Proposed plan" }: { readonly plan: PlanData; readonly detail?: string; readonly label?: string }): React.ReactElement {
  const safe = readPlan(plan);
  return (
    <section className="plan" aria-label={label}>
      <h2>Plan</h2>
      {safe === null ? <p className="muted">The plan details could not be read from this event.</p> : <PlanParts plan={safe} detail={detail} />}
    </section>
  );
}

const PLAN_LABEL: Partial<Record<Decision, string>> = { approve: "Run plan", approve_all: "Run it and ask less", reject: "Reject", quit: "Stop" };

/** PlanQuestionCard is the plan with the question about it. */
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
      <PlanParts plan={plan} detail={safeText(question.detail)} />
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
  const id = question.question_id;
  const [typing, setTyping] = React.useState(() => initialTyping || reviewDraft(id).typing);
  const [draft, setDraft] = React.useState(() => reviewDraft(id).text);
  React.useEffect(() => {
    keepReviewDraft(id, { typing, text: draft });
  }, [id, typing, draft]);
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
      // An answer that did not go stays in the field of this card.
      keepReviewDraft(id, { typing: false, text: "" });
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
      {safeText(safe.detail).trim().length > 0 ? <p className="clarify-plan">{safeText(safe.detail).trim()}</p> : null}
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

/** The server names the host in the title, and says in the detail that something leaves. */
function remoteHost(title: string): string | undefined {
  return /^Allow remote model host (.+)\?$/.exec(title)?.[1];
}

const NOT_YET = "Nothing is sent until you approve this question.";
const THIS_CHAT = "A yes counts for this chat only.";
const ALL_CHATS = "\u201cAlways for this host\u201d counts for every chat of this page, also new ones, until you take it back in Settings, Models and keys.";

function whatLeaves(kind: Question["kind"], subject: string, always: boolean): readonly string[] {
  if (kind === "remote_confirm") {
    return [
      `Your prompts, project context, file contents and pictures go to ${subject}.`,
      "The model's answer comes back from that host.",
      THIS_CHAT,
      ...(always ? [ALL_CHATS] : []),
      NOT_YET,
    ];
  }
  if (kind === "mcp_private") {
    return [
      `Tool results from the private MCP server ${subject} go to the remote model.`,
      "The tool arguments and the server command line are not shown to it.",
      THIS_CHAT,
      NOT_YET,
    ];
  }
  return [];
}

/** GenericCard draws a question from its title, its text and its choices. */
function GenericCard({ question, answering, onAnswer, onStop }: { readonly question: Question; readonly answering: boolean; readonly onAnswer: OnAnswer; readonly onStop?: () => void }): React.ReactElement {
  // Defensive read: a malformed or unknown-kind question still renders a
  // generic card with a heading and its offered choices instead of throwing.
  const safe = readQuestionLoose(question);
  const kind = safe.kind;
  const title = safeText(safe.title).trim();
  const detail = safeText(safe.detail);
  const choices = safeArray(safe.choices).filter((choice) => choice !== null && typeof choice === "object" && safeText(choice.label).length > 0);
  const localService = isLocalServiceQuestion(safe);
  const search = isWebSearchQuestion(safe);
  const tag = localService ? "Local service unreachable" : search ? "Web search" : (QUESTION_TAG[kind] ?? (safeText(kind).length > 0 ? humanKind(kind) : "Question"));
  // The question for one session says itself what goes to the host.
  const ownText = search || (kind === "remote_confirm" && remoteHost(title) === undefined && detail.includes(" "));
  const leaves = localService ? [] : ownText ? [detail, THIS_CHAT, NOT_YET] : whatLeaves(kind, remoteHost(title) ?? detail, choices.some((choice) => choice.decision === "always"));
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
          <AnswerButtons
            answering={answering}
            buttons={[
              // The message box with its Stop is away while a question is open.
              ...(leaves.length > 0 && onStop !== undefined ? [{ key: "stop", label: "Stop", main: false, onClick: onStop }] : []),
              ...choiceButtons(safe, onAnswer, kind === "host_command" ? ACCESS_LABEL : kind === "plan_approval" ? { approve_all: "Run it and ask less" } : {}),
            ]}
          />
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
      {diff.length > 0 ? <DiffRows label="Files it gets" rows={fileRows({ diff })} diffs={splitDiffs(diff)} /> : null}
      {isDiff ? (
        <DiffBlock diff={detail} path={/^\+\+\+ b\/(.+)$/m.exec(detail)?.[1] ?? "the change"} />
      ) : !ownText && lists.length > 0 && planPreviewAddsDetail(detail, null) ? (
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

/** QuestionCard picks the card of a question. The card of a plan question has the plan in it. */
export function QuestionCard({
  question: asked,
  plan,
  answering,
  onAnswer,
  onCancel,
  onOpenFile,
  board = null,
}: {
  /** The work of the team, when a team asks. */
  readonly board?: Board | null;
  readonly question: Question;
  readonly plan: PlanData | null;
  readonly answering: boolean;
  readonly onAnswer: OnAnswer;
  readonly onCancel: () => void;
  /** Opens the Changes page at one file. Without it the rows of files are plain text. */
  readonly onOpenFile?: OnOpenFile;
}): React.ReactElement {
  const question = shownQuestion(asked);
  if (question.kind === "clarify") {
    return <ClarifyCard question={question} answering={answering} onAnswer={onAnswer} onCancel={onCancel} />;
  }
  if (question.kind === "check_running") {
    return <CheckRunningCard question={question} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "keep_files") {
    return (question.options ?? []).length === 0 ? (
      <ReviewCard question={question} answering={answering} onAnswer={onAnswer} onOpenFile={onOpenFile} board={board} />
    ) : (
      <KeepFilesCard question={question} answering={answering} onAnswer={onAnswer} />
    );
  }
  if (question.shared !== undefined) {
    return <SharedCard question={question} shared={question.shared} answering={answering} onAnswer={onAnswer} onStop={onCancel} />;
  }
  if (question.kind === "host_command") {
    return <AccessCard question={readQuestionLoose(question)} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "show_plan") {
    return <BuildCard question={readQuestionLoose(question)} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "start_teams") {
    return <StartTeamsCard question={readQuestionLoose(question)} answering={answering} onAnswer={onAnswer} />;
  }
  if (question.kind === "start_app") {
    return <StartAppCard question={readQuestionLoose(question)} answering={answering} onAnswer={onAnswer} />;
  }
  const safePlan = readPlan(plan);
  if (safePlan !== null && questionUsesPlan(question, safePlan)) {
    return <PlanQuestionCard question={readQuestionLoose(question)} plan={safePlan} answering={answering} onAnswer={onAnswer} />;
  }
  return <GenericCard question={question} answering={answering} onAnswer={onAnswer} onStop={onCancel} />;
}
