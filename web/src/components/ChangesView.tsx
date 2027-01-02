import { Copy, FileDiff } from "lucide-react";
import * as React from "react";
import type { Decision, KeptData, Question, SessionDetail } from "../types";
import type { ReviewedQuestion } from "../live";
import { CHANGE_TEXT_MAX } from "../answer";
import { FIRST_LINES, changeSummary, lineName, mergeLiveFileChanges, noteText, plainName, readFileChanges, splitDiffs } from "../diff";
import type { DiffLine, FileChangeView, LiveFileChangeInput } from "../diff";
import { cx } from "../format";
import { ofPackages } from "../changeCount";
import { countOf, fileRows, reviewFacts, reviewHead } from "../review";
import type { CheckFacts, CommandFacts, ExtraFacts, FactList, LockFact, PackageFacts, ReviewFacts } from "../review";
import type { TurnEnd } from "../turnEnd";
import { changedTurnSeq, lastTurn, lastTurnSeq, ofLastTurn } from "../undo";
import { Glyph } from "../glyphs";
import { CopyButton } from "./CodeBlock";
import { openMenu } from "./ContextMenu";
import { DiffBlock } from "./DiffBlock";
import { MenuButton } from "./Menu";
import type { MenuThing } from "./Menu";
import { copyOut } from "./Toast";
import { EndLine } from "./EndLine";
import { ChangeField, ChangeForm, ExtraBox, Lines, LookRow, ReviewAnswers, TONE_GLYPH, useChangeText, useSelected } from "./QuestionCards";
import { IconChevron, IconRefresh } from "../icons";
import "../styles/changes.css";

export interface ChangesViewProps {
  readonly session: SessionDetail | null;
  /** The running turn's live file_changed rows (newest wins). */
  readonly liveChanges?: readonly LiveFileChangeInput[];
  readonly streaming?: boolean;
  readonly loading?: boolean;
  readonly error?: string | null;
  /** Loads the session again after an error. */
  readonly onRefresh: () => void;
  /** The question that waits, only when its kind is keep_files. */
  readonly question?: Question | null;
  readonly answering?: boolean;
  readonly onAnswer?: (decision: Decision, text?: string) => void;
  /** The last question of the last turn and its answer in this page. */
  readonly reviewed?: ReviewedQuestion | null;
  readonly kept?: KeptData | null;
  readonly turnActive?: boolean;
  /** What became of the files of the last turn, in the place of the question. */
  readonly end?: TurnEnd | null;
  readonly undoNote?: string;
  /** Opens the undo dialog. Without it there is no undo. */
  readonly onUndo?: () => void;
  readonly onCommit?: () => void;
  /** Asks to start the app of the last turn. */
  readonly onStart?: () => void;
  /** Opens the question about the work of a "Keep nothing" again. */
  readonly onBringBack?: () => void;
  /** Why that work could not come back. */
  readonly bringError?: string;
  /** Sends a normal message. */
  readonly onSend?: (text: string) => void;
  /** Scrolls to this file and opens it, once for each nonce. */
  readonly focusPath?: { readonly path: string; readonly nonce: number } | null;
}

// ---- the files -------------------------------------------------------------

/** One file card, from a question or from the stored session. */
interface FileCard {
  readonly key: string;
  readonly path: string;
  /** Why to look at it first. Only the files of a question have it. */
  readonly matters?: string;
  readonly words: string;
  readonly added: number;
  readonly removed: number;
  readonly files: number;
  readonly diff: string | null;
  readonly truncated: boolean;
  readonly bytes: number | null;
  readonly live: boolean;
  /** Said in place of a diff. */
  readonly noDiff: string;
}

interface Section {
  readonly id: "question" | "last" | "earlier" | "all";
  readonly title: string;
  readonly cards: readonly FileCard[];
}

function questionCards(question: Question): readonly FileCard[] {
  const diffs = splitDiffs(question.diff ?? "");
  return fileRows(question).map((row, index) => {
    const diff = diffs.find((entry) => entry.path === plainName(row.name))?.diff ?? "";
    return {
      key: `${question.question_id}-${index}-${row.name}`,
      path: row.name,
      matters: row.matters,
      words: row.text,
      added: row.added,
      removed: row.removed,
      files: row.files,
      diff: diff.trim().length > 0 ? diff : null,
      truncated: false,
      bytes: null,
      live: false,
      noDiff: "The question has no diff of this path.",
    };
  });
}

/** The files of one extra. They start closed: a program made them. */
interface ExtraCards {
  readonly key: string;
  readonly facts: ExtraFacts;
  readonly cards: readonly FileCard[];
}

function extraCards(facts: readonly ExtraFacts[], diff: string): readonly ExtraCards[] {
  const diffs = splitDiffs(diff);
  return facts.map((item, at) => ({
    key: `extra-${at}`,
    facts: item,
    cards: item.paths.map((path, index) => {
      const own = diffs.find((entry) => entry.path === plainName(path))?.diff ?? "";
      return { key: `extra-${at}-${index}`, path, words: "", added: 0, removed: 0, files: 0, truncated: false, bytes: null, live: false, noDiff: "What is in it is not shown here.", diff: own.trim().length > 0 ? own : null };
    }),
  }));
}

function storedCard(change: FileChangeView, index: number, live: boolean): FileCard {
  const summary = changeSummary(change);
  const plain = change.existed && !change.deleted && change.fileCount === 0;
  return {
    key: live ? `live-${change.path}` : `${change.seq ?? `at-${index}`}-${change.path}`,
    path: change.path,
    words: plain ? "changed" : summary,
    added: change.parsed.added,
    removed: change.parsed.removed,
    files: 0,
    diff: change.diff,
    truncated: change.truncated,
    bytes: change.bytes,
    live,
    noDiff: "The diff was not recorded for this file.",
  };
}

/** So many lines of diffs are drawn at once. The files after them start closed. */
const OPEN_LINES = 2000;

function openAtFirst(cards: readonly FileCard[]): ReadonlySet<string> {
  const open = new Set<string>();
  let room = OPEN_LINES;
  for (const card of cards) {
    if (room > 0) {
      open.add(card.key);
    }
    room -= Math.min(FIRST_LINES, (card.diff ?? "").split("\n").length);
  }
  return open;
}

// ---- a note on a line ------------------------------------------------------

interface Note {
  /** The key of the file card and the place of the line in its diff. */
  readonly file: string;
  readonly index: number;
  /** Such as "slug.js, line 1". */
  readonly name: string;
  readonly text: string;
  /** The question that it was sent to, until the page knows how that ended. */
  readonly to?: string;
  readonly sent?: boolean;
}

/** The unsent note of each session: another tab of the page unmounts this view. */
export const noteDrafts = new Map<string, Note>();

function NoteField({
  note,
  max,
  sending,
  blocked,
  onText,
  onDiscard,
  onAsk,
}: {
  readonly note: Note;
  readonly max: number | undefined;
  readonly sending: boolean;
  /** Why it cannot be sent now, or "". */
  readonly blocked: string;
  readonly onText: (text: string) => void;
  readonly onDiscard: () => void;
  readonly onAsk: (text: string) => void;
}): React.ReactElement {
  const [text, setText] = React.useState(note.text);
  return (
    <form
      className="chg-note"
      onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (text.trim().length > 0 && blocked.length === 0 && !sending) {
          onAsk(text);
        }
      }}
    >
      <textarea
        className="chg-note__input"
        aria-label={`Note on ${note.name}`}
        aria-describedby={blocked.length > 0 ? "changes-note-why" : undefined}
        placeholder="Ask about this line, or say what to change"
        rows={2}
        maxLength={max}
        value={text}
        disabled={sending}
        onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
          setText(event.target.value);
          onText(event.target.value);
        }}
      />
      {blocked.length > 0 ? (
        <p id="changes-note-why" className="chg-note__why">
          {blocked}
        </p>
      ) : null}
      <div className="chg-note__foot">
        <span className="chg-note__name">{note.name}</span>
        <button type="button" className="button button--ghost" disabled={sending} onClick={onDiscard}>
          Discard
        </button>
        <button type="submit" className="button button--primary" disabled={sending || blocked.length > 0 || text.trim().length === 0}>
          {sending ? "Sending…" : "Ask in chat"}
        </button>
      </div>
    </form>
  );
}

// ---- the question ----------------------------------------------------------

/** KeepBar is the question at the bottom: the page above it is its list of files. */
function KeepBar({
  question,
  facts,
  answering,
  onAnswer,
}: {
  readonly question: Question;
  readonly facts: ReviewFacts | null;
  readonly answering: boolean;
  readonly onAnswer: ((decision: Decision, text?: string) => void) | undefined;
}): React.ReactElement {
  const head = reviewHead(question, useSelected(question.question_id));
  const change = useChangeText(question.question_id);
  const groups = (question.options ?? []).length > 0;
  const [check, notTested] = [facts?.check ?? null, facts?.notTested ?? ""];
  // What weakens the check stands beside it, so that the yes never looks safer than it is.
  const more = check === null ? [] : [...check.lines, ...check.notes];
  return (
    <section className={cx("keep-bar", `keep-bar--${head.tone}`)} aria-label="Keep the changes" aria-busy={answering}>
      <ChangeForm className="keep-bar__form" change={change} answering={answering} onAnswer={onAnswer}>
        <div className="keep-bar__said">
          <h2>{head.title}</h2>
          {(facts?.alerts ?? []).map((alert) => (
            <p key={alert} className="card__alert">
              {alert}
            </p>
          ))}
          {check !== null || notTested.length > 0 ? (
            <div className="keep-bar__check">
              <Glyph name={check === null ? "warn" : TONE_GLYPH[check.tone]} />
              <span>
                {check === null ? notTested : check.name.length > 0 ? <code>{check.name}</code> : null} {check?.head}
                {more.map((line) => (
                  <span key={line} className="keep-bar__more">
                    {line}
                  </span>
                ))}
              </span>
            </div>
          ) : null}
          {facts !== null && facts.notWhole.length > 0 ? <p className="card__alert">{facts.notWhole}</p> : null}
          {facts?.look?.tone === "warn" ? (
            <div className="keep-bar__check">
              <Glyph name="warn" />
              <span>
                {facts.look.head}
                {facts.look.found.map((line, index) => (
                  <span key={`${index}-${line}`} className="keep-bar__more">
                    {line}
                  </span>
                ))}
              </span>
            </div>
          ) : null}
          {onAnswer === undefined ? <p>Answer this question in the chat.</p> : groups ? <p>To keep only some of them, answer in the chat.</p> : null}
        </div>
        {onAnswer !== undefined ? <ReviewAnswers head={head} change={change} answering={answering} onAnswer={onAnswer} /> : null}
        {change.typing && onAnswer !== undefined ? <ChangeField change={change} answering={answering} /> : null}
      </ChangeForm>
    </section>
  );
}

// ---- the facts under the diffs ---------------------------------------------

function List({ list }: { readonly list: FactList }): React.ReactElement {
  return (
    <div className="chg-list">
      <p>{list.title}</p>
      <ul>
        {list.lines.map((line, index) => (
          <li key={`${index}-${line}`}>
            <code>{line}</code>
          </li>
        ))}
      </ul>
    </div>
  );
}

function LockLine({ lock }: { readonly lock: LockFact }): React.ReactElement {
  return (
    <p className="chg-lock">
      <code>{lock.name}</code>
      {lock.text.length > 0 ? <span>{lock.text}</span> : null}
      <Lines added={lock.added} removed={lock.removed} />
    </p>
  );
}

function PackageBlock({ id, facts }: { readonly id: string; readonly facts: PackageFacts }): React.ReactElement {
  return (
    <section className="chg-block" data-file={id} tabIndex={-1} aria-label={facts.name}>
      <h2>
        <code>{facts.name}</code>
        <span>
          <code>{facts.command}</code>, which you approved
        </span>
      </h2>
      <p>
        {facts.lines.join(" ")} {facts.runs.length > 0 ? <span className="chg-block__runs">{facts.runs}</span> : null}
      </p>
      {facts.locks.map((lock) => (
        <LockLine key={lock.name} lock={lock} />
      ))}
    </section>
  );
}

/** CheckBlock says about the check what the question has no room for. */
function CheckBlock({ check }: { readonly check: CheckFacts }): React.ReactElement | null {
  const said = [check.run, check.side.length === 0 ? "" : check.side.startsWith("exit") ? `It ended with ${check.side}.` : `It ${check.side}.`].join(" ").trim();
  return said.length + check.command.length + check.output.length === 0 ? null : (
    <section className="chg-block" aria-label="The check">
      <h2>
        {check.name.length > 0 ? <code>{check.name}</code> : null}
        <span>The check</span>
      </h2>
      {check.command.length > 0 ? <pre className="chg-output">{check.command}</pre> : null}
      {said.length > 0 ? <p>{said}</p> : null}
      {check.output.length > 0 ? (
        <pre className="chg-output" tabIndex={0} aria-label="The last lines it printed">
          {check.output}
        </pre>
      ) : null}
    </section>
  );
}

function PartlyBlock({ commands }: { readonly commands: CommandFacts }): React.ReactElement {
  return (
    <section className="chg-block" aria-label="Commands without these changes">
      <p>These ran without these changes or some of them, so none of them is a check:</p>
      <ul>
        {commands.list.map((command, index) => (
          <li key={`${index}-${command.command}`}>
            <code>{command.command}</code>
            <span className={cx("chg-ran", command.place.length > 0 && "chg-ran--warn")}>{[command.place, command.exit].filter((part) => part.length > 0).join(", ")}</span>
            {command.note.length > 0 ? <span className="chg-ran">{command.note}</span> : null}
          </li>
        ))}
        {commands.more > 0 ? <li>and {commands.more} more</li> : null}
      </ul>
    </section>
  );
}

/** MoreFacts is everything that the card in the chat has no room for. */
function MoreFacts({ facts, waiting, question }: { readonly facts: ReviewFacts; readonly waiting: boolean; readonly question: string }): React.ReactElement {
  const packages = facts.links.length > 0 || facts.locks.length > 0 || facts.more.length > 0;
  const lists = facts.lists.filter((list) => list.tone === null);
  return (
    <>
      {facts.installs.map((item, index) => (
        <PackageBlock key={`${index}-${item.name}`} id={packageKey(index)} facts={item} />
      ))}
      {packages ? (
        <section className="chg-block" aria-label="More about the packages">
          {facts.links.length > 0 ? <p>{facts.links}</p> : null}
          {facts.locks.length > 0 ? <p>Left by another command with network, without the diff:</p> : null}
          {facts.locks.map((lock) => (
            <LockLine key={lock.name} lock={lock} />
          ))}
          {facts.more.map((list) => (
            <List key={list.title} list={list} />
          ))}
        </section>
      ) : null}
      {waiting && facts.check !== null ? <CheckBlock check={facts.check} /> : null}
      {waiting && facts.look !== null ? (
        <section className="chg-block" aria-label="The look at the page">
          <LookRow look={facts.look} question={question} />
        </section>
      ) : null}
      {waiting && facts.partly !== null ? <PartlyBlock commands={facts.partly} /> : null}
      {lists.length > 0 || facts.caches.length > 0 || facts.stays !== null ? (
        <section className="chg-block" aria-label="What stays out">
          {lists.map((list) => (
            <List key={list.title} list={list} />
          ))}
          {facts.caches.length > 0 ? <p>Left out: {facts.caches}.</p> : null}
          {facts.stays !== null ? (
            <>
              {facts.stays.texts.map((text, index) => (
                <p key={`${index}-${text}`}>{text}</p>
              ))}
              <p>To get the new packages, run this in the project after you keep the changes:</p>
              <pre className="chg-output" tabIndex={0} aria-label="Command to get the new packages">
                {facts.stays.command}
              </pre>
              <CopyButton text={facts.stays.command} label="Copy the command to get the new packages" />
            </>
          ) : null}
        </section>
      ) : null}
    </>
  );
}

// ---- the left column -------------------------------------------------------

function packageKey(index: number): string {
  return `packages-${index}`;
}

function Name({ name, onOpen, children }: { readonly name: string; readonly onOpen: () => void; readonly children: React.ReactNode }): React.ReactElement {
  return (
    <button type="button" className="chg-name" onClick={onOpen}>
      <code>{name}</code>
      {children}
    </button>
  );
}

function FileNames({
  section,
  alone,
  extras,
  installs,
  onOpen,
}: {
  readonly section: Section;
  /** There is no other section, so this one needs no name. */
  readonly alone: boolean;
  readonly extras: readonly ExtraCards[];
  readonly installs: readonly PackageFacts[];
  readonly onOpen: (key: string) => void;
}): React.ReactElement {
  return (
    <nav aria-label={alone ? "Changed files" : `Changed files: ${section.title}`}>
      {alone ? null : <h3>{section.title}</h3>}
      {section.cards.map((card) => (
        <Name key={card.key} name={card.path} onOpen={() => { onOpen(card.key); }}>
          <Lines added={card.added} removed={card.removed} files={card.files} />
        </Name>
      ))}
      {extras.map((item) => (
        <Name key={item.key} name={item.facts.name} onOpen={() => { onOpen(item.key); }}>
          <span className="lines lines__files">{countOf(item.cards.length + item.facts.more, "file", "files")}</span>
        </Name>
      ))}
      {installs.map((item, index) => (
        <Name key={packageKey(index)} name={item.name} onOpen={() => { onOpen(packageKey(index)); }}>
          <span className="lines lines__files">{item.size}</span>
        </Name>
      ))}
    </nav>
  );
}

// ---- the page --------------------------------------------------------------

/**
 * ChangesView shows what a turn wants to keep while its question waits, and
 * else the stored file changes of the session with what became of the last
 * turn. The diffs are as the server sent them, already masked and maybe capped.
 */
export function ChangesView(props: ChangesViewProps): React.ReactElement {
  // Open files and a note belong to one session.
  return <ChangesPage key={props.session?.id ?? ""} {...props} />;
}

function ChangesPage({
  session,
  liveChanges = [],
  streaming = false,
  loading = false,
  error = null,
  onRefresh,
  question = null,
  answering = false,
  onAnswer,
  reviewed = null,
  kept = null,
  turnActive = false,
  end = null,
  undoNote,
  onUndo,
  onCommit,
  onStart,
  onBringBack,
  bringError,
  onSend,
  focusPath = null,
}: ChangesViewProps): React.ReactElement {
  const waiting = question !== null && question.kind === "keep_files" ? question : null;
  const scope = session?.id ?? "";

  const stored = React.useMemo(() => (session !== null ? readFileChanges(session.file_changes) : []), [session]);
  const hasLive = streaming && liveChanges.length > 0;
  const changes = React.useMemo(() => (hasLive ? mergeLiveFileChanges(stored, liveChanges) : stored), [stored, hasLive, liveChanges]);
  const state = waiting !== null || session === null ? null : lastTurn({ session, changes: stored, reviewed, kept, turnActive });

  // The diffs of an answered question stay as long as the session has no newer word about them.
  const running = turnActive || streaming;
  const ofLast = running ? [] : ofLastTurn(changes, lastTurnSeq(session));
  const answered = reviewed !== null && reviewed.decision !== null && state !== null ? reviewed.question : null;
  const shown = waiting ?? (answered !== null && !hasLive && ofLast.length === 0 ? answered : null);
  const asked = React.useMemo(() => (shown === null ? [] : questionCards(shown)), [shown]);

  const sections = React.useMemo((): readonly Section[] => {
    const livePaths = new Set(hasLive ? liveChanges.map((change) => change.path) : []);
    const cards = changes.map((change, index) => ({ change, card: storedCard(change, index, livePaths.has(change.path)) }));
    // Packages alone are a section too.
    const own: readonly Section[] =
      asked.length + (shown?.review?.installs ?? []).length + (shown?.review?.extras ?? []).length > 0
        ? [{ id: "question", title: waiting !== null ? "in the sealed copy" : state === "gone" ? "last turn, not in your project" : "last turn", cards: asked }]
        : [];
    const some = (id: Section["id"], title: string, list: readonly FileCard[]): readonly Section[] => (list.length > 0 ? [{ id, title, cards: list }] : []);
    if (waiting !== null) {
      return [...own, ...some("all", "recorded in this session", cards.map(({ card }) => card))];
    }
    // The newest changes come first: those of the running turn, or of the last turn that changed files.
    const last = new Set(hasLive ? changes.filter((change) => livePaths.has(change.path)) : own.length > 0 ? [] : ofLastTurn(changes, changedTurnSeq(session, changes)));
    const pick = (inLast: boolean): readonly FileCard[] => cards.filter(({ change }) => last.has(change) === inLast).sort((a, b) => Number(ofPackages(a.change.path, a.change.fileCount)) - Number(ofPackages(b.change.path, b.change.fileCount))).map(({ card }) => card);
    return [
      ...own,
      ...some("last", hasLive ? "this turn" : ofLast.length > 0 ? "last turn" : "last changes", pick(true)),
      ...(last.size + own.length > 0 ? some("earlier", "earlier turns", pick(false)) : some("all", "this session", pick(false))),
    ];
  }, [shown, changes, session, hasLive, liveChanges, waiting !== null, state, ofLast.length > 0]);

  const review = shown?.review ?? (answered !== null && state === "kept" ? answered.review : undefined);
  // After a no or an undo nothing is installed, so nothing is said about it.
  const facts = review === undefined || state === "gone" ? null : reviewFacts(review, shown === null || shown.choices.some((choice) => choice.decision === "approve"));
  // After the answer the files of the session say what was kept.
  const extras = waiting === null ? [] : extraCards(facts?.extras ?? [], waiting.diff ?? "");
  const cards = [...sections.flatMap((section) => section.cards), ...extras.flatMap((item) => item.cards)];
  const startOpen = React.useMemo(() => openAtFirst(sections[0] === undefined || sections[0].id === "all" ? [] : sections[0].cards), [sections]);
  const [note, setNote] = React.useState<Note | null>(() => noteDrafts.get(scope) ?? null);
  const [opened, setOpened] = React.useState<Readonly<Record<string, boolean>>>(() => (note !== null ? { [note.file]: true } : {}));
  const isOpen = (key: string): boolean => opened[key] ?? startOpen.has(key);
  const page = React.useRef<HTMLDivElement>(null);

  const inPage = (selector: string): HTMLElement | null => page.current?.querySelector<HTMLElement>(selector) ?? null;
  const cardOf = (key: string): HTMLElement | null => inPage(`[data-file="${CSS.escape(key)}"]`);

  const goTo = (key: string): void => {
    setOpened((previous) => ({ ...previous, [key]: true }));
    const [root, card] = [page.current, cardOf(key)];
    if (root === null || card === null) {
      return;
    }
    root.scrollTop += card.getBoundingClientRect().top - root.getBoundingClientRect().top - 12;
    (card.querySelector<HTMLElement>("button[aria-expanded]") ?? card).focus({ preventScroll: true });
  };

  const focused = React.useRef<number | null>(null);
  const wanted = (section: Pick<Section, "cards">): readonly FileCard[] => section.cards.filter((card) => focusPath !== null && plainName(card.path) === plainName(focusPath.path));
  // The first part of the page is the newest one, and so is the last change of a path in it.
  const focusKey = extras.find((item) => item.facts.name === focusPath?.path)?.key ?? [...extras, ...sections].map(wanted).find((found) => found.length > 0)?.at(-1)?.key;
  React.useEffect(() => {
    // The file can come later than the wish, with the session.
    if (focusPath !== null && focusKey !== undefined && focused.current !== focusPath.nonce) {
      focused.current = focusPath.nonce;
      goTo(focusKey);
    }
  }, [focusPath?.nonce, focusKey]);

  // ---- the note

  const keepNote = (next: Note | null): void => {
    if (next === null || next.sent === true) {
      noteDrafts.delete(scope);
    } else {
      noteDrafts.set(scope, next);
    }
  };
  const putNote = (next: Note | null): void => {
    keepNote(next);
    setNote(next);
  };
  const sentTo = note?.to;
  const arrived = sentTo !== undefined && reviewed?.question.question_id === sentTo && reviewed.decision === "change";
  React.useEffect(() => {
    if (note !== null && arrived) {
      putNote({ file: note.file, index: note.index, name: note.name, text: noteDrafts.get(scope)?.text ?? note.text, sent: true });
    }
  }, [arrived]);

  const change = waiting?.choices.some((choice) => choice.decision === "change") === true && onAnswer !== undefined;
  const canNote = waiting !== null ? onAnswer !== undefined : onSend !== undefined;
  const blocked =
    waiting !== null
      ? change
        ? ""
        : "This question takes no text. Answer it first."
      : turnActive
        ? "A turn is running. You can ask when it has ended."
        : onSend === undefined
          ? "A message cannot be sent from here."
          : "";

  const onLine = (card: FileCard, line: DiffLine, index: number): void => {
    // What was typed moves with the field to the new line.
    const text = note !== null && note.sent !== true ? (noteDrafts.get(scope)?.text ?? note.text) : "";
    putNote({ file: card.key, index, name: lineName(card.path, line), text });
    // Wait for the field to be there.
    window.setTimeout(() => {
      inPage(".chg-note textarea")?.focus();
    }, 0);
  };

  const noteView = (current: Note): React.ReactElement =>
    current.sent === true ? (
      <div className="chg-note chg-note--sent" role="status">
        <span>{noteText(current.name, current.text)}</span>
        <button
          type="button"
          className="button button--ghost"
          onClick={() => {
            putNote(null);
          }}
        >
          Sent, close
        </button>
      </div>
    ) : (
      <NoteField
        // The field moves when its question goes away or comes back, and then starts from the draft.
        note={{ ...current, text: noteDrafts.get(scope)?.text ?? current.text }}
        max={waiting !== null ? CHANGE_TEXT_MAX - noteText(current.name, "").length : undefined}
        sending={answering}
        blocked={blocked}
        onText={(text) => {
          keepNote({ ...current, text });
        }}
        onDiscard={() => {
          putNote(null);
          cardOf(current.file)?.querySelector<HTMLElement>(`[data-line="${current.index}"] button`)?.focus();
        }}
        onAsk={(text) => {
          const message = noteText(current.name, text);
          if (waiting !== null) {
            putNote({ ...current, text, to: waiting.question_id });
            onAnswer?.("change", message);
          } else {
            putNote({ ...current, text, sent: true });
            onSend?.(message);
          }
        }}
      />
    );
  // A note whose line is gone, for example after an answer in the chat, stays at the top.
  const lost = note !== null && !cards.some((card) => card.key === note.file && card.diff !== null);

  // ---- parts of the page

  if (loading && waiting === null) {
    return (
      <div className="chg changes--loading" role="status" aria-label="Loading changes">
        <div className="skeleton skeleton--block" />
      </div>
    );
  }
  const failure =
    error === null ? null : (
      <div className="chg-error">
        <p className="error-line">{error}</p>
        <button type="button" className="button" onClick={onRefresh}>
          <IconRefresh /> Retry
        </button>
      </div>
    );
  if (failure !== null && waiting === null) {
    return <div className="chg changes--error">{failure}</div>;
  }

  const conflicts = waiting !== null && facts !== null ? facts.lists.filter((list) => list.tone !== null) : [];
  const alone = sections.length <= 1 && state !== "gone";
  const leftOut = facts?.leftOut ?? "";
  // The facts belong to the files of the question, so older files come after them.
  const [newest, ...rest] = sections;
  // What the facts describe is not a second row: a package folder.
  const described = new Set((facts?.installs ?? []).map((item) => item.name));
  const first = newest === undefined ? undefined : { ...newest, cards: newest.cards.filter((card) => !described.has(card.path.replace(/\/$/, ""))) };

  const names = (section: Section, ownExtras: readonly ExtraCards[], own: readonly PackageFacts[]): React.ReactElement => (
    <FileNames key={section.id} section={section} alone={alone} extras={ownExtras} installs={own} onOpen={goTo} />
  );
  const fileList = (list: readonly FileCard[]): React.ReactElement => (
    <ul className="chg-files">
      {list.map((card) => {
        const open = isOpen(card.key);
        const things: readonly MenuThing[] = [
          { value: "path", name: "Copy the path", Icon: Copy },
          ...(card.diff !== null ? [{ value: "diff", name: "Copy the change", Icon: FileDiff }] : []),
        ];
        const pick = (value: string): void => copyOut(value === "diff" ? (card.diff ?? "") : plainName(card.path));
        return (
          <li key={card.key} className="chg-file" data-file={card.key}>
            <div className="chg-file__head" onContextMenu={(event: React.MouseEvent<HTMLElement>) => openMenu(event, { label: `Menu of ${card.path}`, things, onPick: pick })}>
              <button
                type="button"
                className="chg-file__toggle"
                aria-expanded={open}
                onClick={() => {
                  setOpened((previous) => ({ ...previous, [card.key]: !open }));
                }}
              >
                <span className="chg-file__path">{card.path}</span>
                {(card.matters ?? "").length > 0 ? <span className="chg-file__words fact__matters">{card.matters}</span> : null}
                <span className="chg-file__words change-file__summary">{card.words}</span>
                {card.live ? <span className="tag tag--live">live</span> : null}
                {card.truncated ? <span className="badge badge--warn">truncated</span> : null}
                <IconChevron className={cx("chevron", open && "chevron--open")} />
              </button>
              {open && card.diff !== null ? <CopyButton text={card.diff} label={`Copy diff for ${card.path}`} /> : null}
              <MenuButton dots align="right" label={`Menu of ${card.path}`} text="" value={null} choices={things} onPick={pick} />
            </div>
            {!open ? null : card.diff === null ? (
              <p className="chg-file__none">{card.noDiff}</p>
            ) : (
              <DiffBlock
                bare
                diff={card.diff}
                path={card.path}
                truncated={card.truncated}
                bytes={card.bytes}
                {...(canNote ? { onLine: (line: DiffLine, index: number) => { onLine(card, line, index); } } : {})}
                note={note !== null && note.file === card.key ? { index: note.index, content: noteView(note) } : null}
              />
            )}
          </li>
        );
      })}
    </ul>
  );
  const files = (section: Section): React.ReactElement => (
    <section key={section.id} aria-label={`Files, ${section.title}`}>
      {alone ? null : <h2 className="chg-title">{section.title}</h2>}
      {fileList(section.cards)}
    </section>
  );

  return (
    <div className="chg" ref={page}>
      <div className="chg-body">
        {failure}
        {conflicts.length > 0 ? (
          <div className="chg-alert">
            {conflicts.map((list) => (
              <List key={list.title} list={list} />
            ))}
          </div>
        ) : null}
        {note !== null && lost ? noteView(note) : null}
        {waiting !== null && waiting.review === undefined && (waiting.detail.length > 0 || (waiting.options ?? []).length > 0) ? (
          <div className="chg-detail">
            {(waiting.options ?? []).length > 0 ? (
              <ul>
                {(waiting.options ?? []).map((option, index) => (
                  <li key={`${index}-${option}`}>{option}</li>
                ))}
              </ul>
            ) : null}
            {waiting.detail.length > 0 ? (
              <pre tabIndex={0} aria-label="What the question says">
                {waiting.detail}
              </pre>
            ) : null}
          </div>
        ) : null}
        {session === null && waiting === null ? (
          <div className="chg-empty">
            <h2>Pick a session</h2>
            <p>Select a session to see the files its turns changed.</p>
          </div>
        ) : cards.length === 0 && facts === null ? (
          waiting !== null ? null : (
            <div className="chg-empty">
              <h2>{running ? "Konsolai is still working" : "No file changes recorded for this session"}</h2>
              <p>{running ? "Nothing has changed in your project yet." : "Turns that write files record their diffs here."}</p>
            </div>
          )
        ) : (
          <div className="chg-cols">
            <aside className="chg-side" aria-label="Files">
              {first !== undefined ? names(first, extras, facts?.installs ?? []) : null}
              {leftOut.length > 0 ? <p>{leftOut}</p> : null}
              {rest.map((section) => names(section, [], []))}
              {session?.file_changes_more === true ? <p>Older changes are not listed.</p> : null}
            </aside>
            <div className="chg-main">
              {first !== undefined ? files(first) : null}
              {extras.map((item) => (
                <section key={item.key} className="chg-block" data-file={item.key} tabIndex={-1} aria-label={item.facts.name}>
                  <h2>
                    <code>{item.facts.name}</code>
                    <span>{item.facts.text}</span>
                  </h2>
                  {waiting !== null && onAnswer !== undefined ? (
                    <ExtraBox id={waiting.question_id} extra={item.facts} answering={answering}>
                      Not kept, unless you select it here
                    </ExtraBox>
                  ) : null}
                  {fileList(item.cards)}
                  {item.facts.more > 0 ? <p>and {item.facts.more} more</p> : null}
                </section>
              ))}
              {facts !== null ? <MoreFacts facts={facts} waiting={waiting !== null} question={waiting?.question_id ?? ""} /> : null}
              {rest.map(files)}
            </div>
          </div>
        )}
        {loading ? (
          <div role="status" aria-label="Loading changes">
            <div className="skeleton skeleton--block" />
          </div>
        ) : null}
      </div>
      {waiting !== null ? (
        <div className="chg-dock">
          <KeepBar key={waiting.question_id} question={waiting} facts={facts} answering={answering} onAnswer={onAnswer} />
        </div>
      ) : end !== null ? (
        <div className="chg-dock">
          <EndLine
            end={end}
            {...(undoNote !== undefined ? { undoNote } : {})}
            {...(onUndo !== undefined && !running ? { onUndo } : {})}
            {...(onCommit !== undefined && !running ? { onCommit } : {})}
            {...(onStart !== undefined && !running ? { onStart } : {})}
            {...(onBringBack !== undefined && !running ? { onBringBack } : {})}
            {...(bringError !== undefined ? { bringError } : {})}
          />
        </div>
      ) : null}
    </div>
  );
}
