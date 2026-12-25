import * as React from "react";
import type { Decision, KeptData, Question, Review, SessionDetail } from "../types";
import type { ReviewedQuestion } from "../live";
import { CHANGE_TEXT_MAX, keepReviewDraft, reviewDraft } from "../answer";
import {
  changeSummary,
  diffWords,
  lineName,
  mergeLiveFileChanges,
  noteText,
  parseUnifiedDiff,
  plainName,
  readFileChanges,
  splitDiffs,
} from "../diff";
import type { DiffLine, FileChangeView, LiveFileChangeInput } from "../diff";
import { cx } from "../format";
import { countOf, fileRow, reviewFacts, reviewHead } from "../review";
import type { CheckFacts, CommandFact, FactList, FactRow, ReviewFacts, Tone } from "../review";
import { lastTurn, lastTurnSeq, ofLastTurn } from "../undo";
import type { LastTurn } from "../undo";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import { CopyButton } from "./CodeBlock";
import { DiffBlock } from "./DiffBlock";
import { IconChat, IconChevron, IconDiff, IconRefresh } from "../icons";
import "../styles/changes.css";

export interface ChangesViewProps {
  readonly session: SessionDetail | null;
  /** The running turn's live file_changed rows (newest wins). */
  readonly liveChanges?: readonly LiveFileChangeInput[];
  readonly streaming?: boolean;
  readonly loading?: boolean;
  readonly error?: string | null;
  readonly onRefresh: () => void;
  readonly onBackToChat: () => void;
  /** The question that waits, only when its kind is keep_files. */
  readonly question?: Question | null;
  readonly answering?: boolean;
  readonly onAnswer?: (decision: Decision, text?: string) => void;
  /** The last question of the last turn and its answer in this page. */
  readonly reviewed?: ReviewedQuestion | null;
  readonly kept?: KeptData | null;
  readonly turnActive?: boolean;
  /** Opens the undo dialog. Without it there is no undo. */
  readonly onUndo?: () => void;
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

/** So many files of a question start open. */
const OPEN_FILES = 5;
const OPEN_LINES = 200;

function questionCards(question: Question): readonly FileCard[] {
  const diffs = [...splitDiffs(question.diff ?? "")];
  const card = (path: string, words: string, lines: { readonly added: number; readonly removed: number }, files: number, diff: string | null): FileCard => ({
    key: "",
    path,
    words,
    added: lines.added,
    removed: lines.removed,
    files,
    diff: diff !== null && diff.trim().length > 0 ? diff : null,
    truncated: false,
    bytes: null,
    live: false,
    noDiff: "The question has no diff of this path.",
  });
  const cards = (question.review?.files ?? []).map((file) => {
    const row = fileRow(file);
    const at = diffs.findIndex((entry) => entry.path === plainName(file.path));
    const diff = at < 0 ? null : (diffs.splice(at, 1)[0]?.diff ?? null);
    return card(row.name, row.text, row, row.files, diff);
  });
  // A diff that no fact names must not get lost.
  for (const entry of diffs) {
    cards.push(card(entry.path, diffWords(entry.diff), parseUnifiedDiff(entry.diff), 0, entry.diff));
  }
  return cards.map((item, index) => ({ ...item, key: `${question.question_id}-${index}-${item.path}` }));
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

function sums(cards: readonly FileCard[]): { readonly added: number; readonly removed: number } {
  return {
    added: cards.reduce((count, card) => count + card.added, 0),
    removed: cards.reduce((count, card) => count + card.removed, 0),
  };
}

function Lines({ added, removed }: { readonly added: number; readonly removed: number }): React.ReactElement | null {
  return added + removed === 0 ? null : (
    <span className="lines">
      {added > 0 ? <span className="lines__added">+{added}</span> : null}
      {added > 0 && removed > 0 ? " " : null}
      {removed > 0 ? <span className="lines__removed">−{removed}</span> : null}
    </span>
  );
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
const noteDrafts = new Map<string, Note>();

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

// ---- the bars --------------------------------------------------------------

const TONE_GLYPH: Readonly<Record<Tone, GlyphName>> = { ok: "ok", bad: "bad", warn: "warn", ask: "warn" };

const PLAIN_TITLE = "Keep these changes?";

/** WaitBar has the same answers as the card in the chat, and shares its draft. */
function WaitBar({
  question,
  answering,
  onAnswer,
  onBackToChat,
}: {
  readonly question: Question;
  readonly answering: boolean;
  readonly onAnswer: ((decision: Decision, text?: string) => void) | undefined;
  readonly onBackToChat: () => void;
}): React.ReactElement {
  const id = question.question_id;
  const head = reviewHead(question);
  const [typing, setTyping] = React.useState(() => reviewDraft(id).typing);
  const [draft, setDraft] = React.useState(() => reviewDraft(id).text);
  React.useEffect(() => {
    keepReviewDraft(id, { typing, text: draft });
  }, [id, typing, draft]);
  const bar = React.useRef<HTMLElement>(null);
  // Only a click moves the focus; the question itself never takes it.
  const clicked = React.useRef(false);
  React.useEffect(() => {
    if (clicked.current) {
      clicked.current = false;
      bar.current?.querySelector<HTMLElement>(typing ? "textarea" : "[data-change]")?.focus();
    }
  }, [typing]);
  const show = (on: boolean): void => {
    clicked.current = true;
    setTyping(on);
  };
  const wish = draft.trim();
  const groups = (question.options ?? []).length > 0;
  return (
    <section
      ref={bar}
      className={cx("chg-bar", "chg-bar--wait", head.tone === "bad" && "chg-bar--bad")}
      aria-label="Waiting for your yes"
      aria-busy={answering}
    >
      <Glyph name={TONE_GLYPH[head.tone]} />
      <div className="chg-bar__text">
        <p>
          <strong>Waiting for your yes</strong> <span>These changes are only in the sealed copy.</span>
        </p>
        {head.title !== PLAIN_TITLE ? <p className="chg-bar__title">{head.title}</p> : null}
        {onAnswer === undefined ? <p>Answer this question in the chat.</p> : groups ? <p>To keep only some of them, answer in the chat.</p> : null}
      </div>
      {typing && onAnswer !== undefined ? (
        <form
          className="chg-bar__form"
          onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
            event.preventDefault();
            if (wish.length > 0 && !answering) {
              onAnswer("change", wish);
            }
          }}
        >
          <textarea
            className="chg-bar__input"
            aria-label="What should change"
            placeholder="What should change?"
            rows={2}
            maxLength={CHANGE_TEXT_MAX}
            value={draft}
            disabled={answering}
            onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
              setDraft(event.target.value);
            }}
          />
          <div className="chg-bar__buttons">
            <button type="button" className="button button--ghost" disabled={answering} onClick={() => { show(false); }}>
              Back
            </button>
            <button type="submit" className="button button--primary" disabled={answering || wish.length === 0}>
              {answering ? "Sending…" : "Send"}
            </button>
          </div>
        </form>
      ) : (
        <div className="chg-bar__buttons">
          {groups || onAnswer === undefined ? (
            <button type="button" className="button button--ghost" onClick={onBackToChat}>
              Open chat
            </button>
          ) : null}
          {onAnswer === undefined
            ? null
            : head.buttons.map((button) => (
                <button
                  key={button.decision}
                  type="button"
                  className={cx("button", button.main ? "button--primary" : "button--ghost")}
                  disabled={answering}
                  {...(button.decision === "change" ? { "data-change": true } : {})}
                  onClick={() => {
                    if (button.decision === "change") {
                      show(true);
                    } else {
                      onAnswer(button.decision);
                    }
                  }}
                >
                  {button.label}
                </button>
              ))}
        </div>
      )}
    </section>
  );
}

const GONE: Readonly<Record<NonNullable<LastTurn["why"]>, string>> = {
  no: "None of the changes of the last turn was kept.",
  stopped: "The last turn stopped, and none of its changes was kept.",
  undone: "The changes of the last turn were taken back.",
};

function TurnBar({
  turn,
  kept,
  turnActive,
  onUndo,
}: {
  readonly turn: LastTurn;
  readonly kept: KeptData | null;
  readonly turnActive: boolean;
  readonly onUndo: (() => void) | undefined;
}): React.ReactElement {
  const undo = turn.canUndo ? onUndo : undefined;
  const size = kept !== null && kept.size.length > 0 ? `${kept.size.join(" and ")}.` : "";
  const can = turnActive ? "Undo is possible when the turn has ended." : "Undo takes back what the last turn changed.";
  const text = turn.state === "gone" ? GONE[turn.why ?? "no"] : [size, undo !== undefined ? can : size.length > 0 ? "" : "The changes of the last turn are there."].filter((part) => part.length > 0).join(" ");
  return (
    <section className="chg-bar" aria-label="Changes of the last turn">
      <Glyph name={turn.state === "kept" ? "ok" : "dot"} />
      <div className="chg-bar__text" role="status">
        <p>
          <strong>{turn.state === "kept" ? "Kept in your project" : "Not in your project"}</strong> <span>{text}</span>
        </p>
      </div>
      {undo !== undefined ? (
        <div className="chg-bar__buttons">
          <button type="button" className="button chg-bar__undo" disabled={turnActive} onClick={undo}>
            Undo all of it
          </button>
        </div>
      ) : null}
    </section>
  );
}

// ---- the left column -------------------------------------------------------

function Fact({ name, value }: { readonly name: string; readonly value: string | number }): React.ReactElement {
  return (
    <div className="chg-fact">
      <dt>{name}</dt>
      <dd>{value}</dd>
    </div>
  );
}

function facts(entries: readonly (readonly [string, number])[]): React.ReactElement {
  // A number that is not 0 always shows; the first one also says that there is none.
  return (
    <dl className="chg-facts">
      {entries.map(([name, value], index) => (value > 0 || index === 0 ? <Fact key={name} name={name} value={value} /> : null))}
    </dl>
  );
}

function LockRow({ row }: { readonly row: FactRow }): React.ReactElement {
  return (
    <div className="chg-lock">
      <span className="chg-lock__head">
        <code>{row.name}</code>
        <Lines added={row.added} removed={row.removed} />
      </span>
      {row.text.length > 0 ? <p>{row.text}</p> : null}
    </div>
  );
}

function List({ list }: { readonly list: FactList }): React.ReactElement {
  return (
    <div className="chg-list">
      <p>{list.title}</p>
      <ul>
        {list.lines.map((line, index) => (
          <li key={`${index}-${line}`}>{line}</li>
        ))}
      </ul>
    </div>
  );
}

/** The one list of the facts that is about installed packages, and not about what stayed out. */
function aboutPackages(list: FactList): boolean {
  return list.title.startsWith("Other parts of the installed packages");
}

function Installed({ review, all }: { readonly review: Review; readonly all: ReviewFacts }): React.ReactElement | null {
  const installs = review.installs ?? [];
  const parts = all.lists.filter(aboutPackages);
  if (installs.length + parts.length + all.links.length === 0) {
    return null;
  }
  return (
    <section className="chg-block">
      <h3>Installed</h3>
      {installs.map((install, index) => {
        const folders = install.folders ?? [];
        return (
          <div key={`${index}-${install.command}`} className="chg-install">
            <p>
              <code>{install.command}</code>, which you approved
            </p>
            {folders.length === 0
              ? facts([
                  ["Packages", install.packages],
                  ["Files", install.files],
                  ["Programs", install.programs],
                  ["Files replaced", install.replaced ?? 0],
                  ["Files deleted", install.deleted ?? 0],
                ])
              : folders.map((folder) => (
                  <React.Fragment key={folder.path}>
                    {facts([
                      [folders.length > 1 ? `Packages in ${folder.path}` : "Packages", folder.packages],
                      [`Files in ${folder.path}`, folder.files],
                      ["Programs", folder.programs],
                      ["Packages there before", folder.old ?? 0],
                      ["Files replaced", folder.replaced ?? 0],
                      ["Files deleted", folder.deleted ?? 0],
                    ])}
                  </React.Fragment>
                ))}
            {(install.lock ?? []).map((item) => (
              <LockRow
                key={item.path}
                row={{ name: item.path, text: [item.text ?? "", item.approved === true ? "you approved it" : ""].filter((part) => part.length > 0).join(", "), added: item.added ?? 0, removed: item.removed ?? 0, files: 0, below: [], file: false }}
              />
            ))}
          </div>
        );
      })}
      {all.links.length > 0 ? <p>{all.links}</p> : null}
      {parts.map((list) => (
        <List key={list.title} list={list} />
      ))}
    </section>
  );
}

function LastCheck({ check, notTested }: { readonly check: CheckFacts | null; readonly notTested: string }): React.ReactElement | null {
  if (check === null && notTested.length === 0) {
    return null;
  }
  return (
    <section className="chg-block">
      <h3>Last check</h3>
      {check === null ? (
        <div className="chg-check">
          <Glyph name="warn" />
          <span className="chg-check__text">{notTested}</span>
        </div>
      ) : (
        <>
          <div className="chg-check">
            <Glyph name={TONE_GLYPH[check.tone]} />
            <span className="chg-check__text">
              {check.name.length > 0 ? <code>{check.name}</code> : null} {check.head}
            </span>
            {check.exit.length > 0 || check.time.length > 0 ? (
              <span className="chg-check__side">{[check.exit, check.time].filter((part) => part.length > 0).join(", ")}</span>
            ) : null}
          </div>
          {check.command.length > 0 ? <pre className="chg-output">{check.command}</pre> : null}
          {check.lines.map((line) => (
            <p key={line}>{line}</p>
          ))}
          {check.output.length > 0 && check.tone === "bad" ? (
            <pre className="chg-output" tabIndex={0} aria-label="The last lines it printed">
              {check.output}
            </pre>
          ) : null}
          {check.notes.map((note) => (
            <p key={note}>{note}</p>
          ))}
        </>
      )}
    </section>
  );
}

function CommandRow({ command, partly = false }: { readonly command: CommandFact; readonly partly?: boolean }): React.ReactElement {
  return (
    <li>
      <span className="chg-check">
        {/* A green mark would read like a check of these changes. */}
        <Glyph name={partly ? "dot" : TONE_GLYPH[command.tone]} />
        <code className="chg-check__text">{command.command}</code>
        <span className="chg-check__side">{command.exit}</span>
      </span>
      {command.place.length > 0 ? <p className="chg-place">{command.place}</p> : null}
      {command.note.length > 0 ? <p>{command.note}</p> : null}
    </li>
  );
}

function Commands({ commands }: { readonly commands: NonNullable<ReviewFacts["commands"]> }): React.ReactElement {
  const more = (n: number): React.ReactElement | null => (n > 0 ? <p>and {n} more</p> : null);
  return (
    <section className="chg-block">
      <h3>Commands</h3>
      <p>{commands.counts}</p>
      {commands.named.length > 0 ? (
        <ul className="chg-commands">
          {commands.named.map((command, index) => (
            <CommandRow key={`${index}-${command.command}`} command={command} />
          ))}
        </ul>
      ) : null}
      {more(commands.more)}
      {commands.partly.length > 0 ? (
        <>
          <p>These ran without these changes or some of them, so they do not test them:</p>
          <ul className="chg-commands">
            {commands.partly.map((command, index) => (
              <CommandRow key={`${index}-${command.command}`} command={command} partly />
            ))}
          </ul>
        </>
      ) : null}
      {more(commands.morePartly)}
    </section>
  );
}

function StayedOut({ review, all }: { readonly review: Review; readonly all: ReviewFacts }): React.ReactElement | null {
  const lists = all.lists.filter((list) => list.tone === null && !aboutPackages(list));
  const caches = all.caches.length > 0 ? (review.left_out ?? []).filter((item) => item.text === "tool cache") : [];
  if (lists.length === 0 && all.caches.length === 0 && all.stays === null) {
    return null;
  }
  return (
    <section className="chg-block">
      <h3>Stayed out of your project</h3>
      {caches.length > 0 ? (
        <>
          {facts([["Tool caches", caches.length]])}
          <p className="chg-names">{caches.map((item) => item.path).join(", ")}</p>
        </>
      ) : null}
      {lists.map((list) => (
        <List key={list.title} list={list} />
      ))}
      {all.stays !== null ? (
        <div className="chg-list">
          {all.stays.texts.map((text, index) => (
            <p key={`${index}-${text}`}>{text}</p>
          ))}
          <p>To get the new packages, run this in the project after you keep the changes:</p>
          <pre className="chg-output" tabIndex={0} aria-label="Command to get the new packages">
            {all.stays.command}
          </pre>
          <CopyButton text={all.stays.command} label="Copy the command to get the new packages" />
        </div>
      ) : null}
    </section>
  );
}

function FileNames({
  section,
  alone,
  onFile,
}: {
  readonly section: Section;
  /** There is no other section, so this one needs no name. */
  readonly alone: boolean;
  readonly onFile: (key: string) => void;
}): React.ReactElement {
  const total = sums(section.cards);
  return (
    <nav className="chg-names-list" aria-label={alone ? "Changed files" : `Changed files: ${section.title}`}>
      <h3>
        <span>
          {countOf(section.cards.length, "file", "files")}
          {alone ? null : <span className="chg-names-list__of">{section.title}</span>}
        </span>
        <Lines added={total.added} removed={total.removed} />
      </h3>
      {section.cards.map((card) => (
        <button key={card.key} type="button" className="chg-name" onClick={() => { onFile(card.key); }}>
          <span className="chg-name__text">
            <code>{card.path}</code>
            <span>{card.words}</span>
          </span>
          <Lines added={card.added} removed={card.removed} />
          {card.files > 0 ? <span className="lines">{countOf(card.files, "file", "files")}</span> : null}
        </button>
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
  onBackToChat,
  question = null,
  answering = false,
  onAnswer,
  reviewed = null,
  kept = null,
  turnActive = false,
  onUndo,
  onSend,
  focusPath = null,
}: ChangesViewProps): React.ReactElement {
  const waiting = question !== null && question.kind === "keep_files" ? question : null;
  const scope = session?.id ?? "";

  const stored = React.useMemo(() => (session !== null ? readFileChanges(session.file_changes) : []), [session]);
  const hasLive = streaming && liveChanges.length > 0;
  const changes = React.useMemo(() => (hasLive ? mergeLiveFileChanges(stored, liveChanges) : stored), [stored, hasLive, liveChanges]);
  const turn: LastTurn =
    waiting !== null || session === null
      ? { state: null, why: null, canUndo: false }
      : lastTurn({ session, changes: stored, reviewed, kept, turnActive });

  // The diffs of an answered question stay as long as the session has no newer word about them.
  const running = turnActive || streaming;
  const from = running ? null : lastTurnSeq(session);
  const recent = ofLastTurn(changes, from);
  const answered = reviewed !== null && reviewed.decision !== null && turn.state !== null ? reviewed.question : null;
  const shown = waiting ?? (answered !== null && !hasLive && recent.length === 0 ? answered : null);
  const asked = React.useMemo(() => (shown === null ? [] : questionCards(shown)), [shown]);

  const sections = React.useMemo((): readonly Section[] => {
    const livePaths = new Set(hasLive ? liveChanges.map((change) => change.path) : []);
    const cards = changes.map((change, index) => ({ change, card: storedCard(change, index, livePaths.has(change.path)) }));
    const last = new Set(recent);
    const some = (id: Section["id"], title: string, list: readonly FileCard[]): readonly Section[] => (list.length > 0 ? [{ id, title, cards: list }] : []);
    const pick = (inLast: boolean): readonly FileCard[] => cards.filter(({ change }) => last.has(change) === inLast).map(({ card }) => card);
    if (waiting !== null) {
      return [...some("question", "in the sealed copy", asked), ...some("all", "recorded in this session", cards.map(({ card }) => card))];
    }
    return [
      ...some("question", turn.state === "gone" ? "last turn, not in your project" : "last turn", asked),
      ...some("last", "last turn", pick(true)),
      ...some(last.size > 0 || asked.length > 0 ? "earlier" : "all", last.size > 0 || asked.length > 0 ? "earlier turns" : "this session", pick(false)),
    ];
    // recent comes from changes and from.
  }, [asked, changes, from, hasLive, liveChanges, waiting !== null, turn.state]);

  const cards = sections.flatMap((section) => section.cards);
  // The files of the question or of the last turn, without a lock file of hundreds of lines.
  const newest = waiting !== null ? asked : sections.flatMap((section) => (section.id === "question" || section.id === "last" ? section.cards : []));
  const startOpen = new Set(
    newest
      .filter((card) => waiting !== null || (card.diff !== null && card.added + card.removed <= OPEN_LINES))
      .slice(0, OPEN_FILES)
      .map((card) => card.key),
  );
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
    // The bar covers the top of the page, and its height depends on its text.
    const bar = inPage(".chg-bar--wait")?.offsetHeight ?? 0;
    root.scrollTop += card.getBoundingClientRect().top - root.getBoundingClientRect().top - bar - 12;
    card.querySelector<HTMLElement>("button[aria-expanded]")?.focus({ preventScroll: true });
  };

  const focused = React.useRef<number | null>(null);
  const wanted = (section: Section): readonly FileCard[] => section.cards.filter((card) => focusPath !== null && plainName(card.path) === plainName(focusPath.path));
  // The first part of the page is the newest one, and so is the last change of a path in it.
  const focusKey = sections.map(wanted).find((found) => found.length > 0)?.at(-1)?.key;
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
            onBackToChat();
          }}
        >
          Sent, open chat
        </button>
      </div>
    ) : (
      <NoteField
        note={current}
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
        <button type="button" className="button button--ghost" onClick={onRefresh}>
          <IconRefresh /> Retry
        </button>
      </div>
    );
  if (failure !== null && waiting === null) {
    return <div className="chg changes--error">{failure}</div>;
  }

  const title = typeof session?.title === "string" && session.title.trim().length > 0 ? session.title.trim() : "No session";
  // While a question waits the page is about its files; the stored ones have their own count.
  const counted = waiting !== null ? asked : cards;
  const total = sums(counted);
  const review = shown?.review ?? (answered !== null && turn.state === "kept" ? answered.review : undefined);
  const all = review === undefined ? null : reviewFacts(review, shown === null || shown.choices.some((choice) => choice.decision === "approve"));
  const alerts = waiting !== null && all !== null ? all.alerts : [];
  const conflicts = waiting !== null && all !== null ? all.lists.filter((list) => list.tone !== null) : [];
  const alone = sections.length <= 1 && turn.state !== "gone";
  // After a no or an undo nothing is installed, so only the check still says something.
  const both = turn.state !== "gone";

  return (
    <div className="chg" ref={page}>
      {waiting !== null ? (
        <WaitBar key={waiting.question_id} question={waiting} answering={answering} onAnswer={onAnswer} onBackToChat={onBackToChat} />
      ) : turn.state !== null ? (
        <TurnBar turn={turn} kept={kept} turnActive={running} onUndo={onUndo} />
      ) : null}
      <header className="chg-head">
        <div>
          <h2>
            <IconDiff /> Changes {streaming ? <span className="tag tag--live">live</span> : null}
          </h2>
          <p>
            {title} · {waiting === null && session?.file_changes_more === true ? "the newest " : ""}
            {counted.length} changed file{counted.length === 1 ? "" : "s"}
            {counted.length > 0 ? ` · +${total.added} −${total.removed}` : ""}
          </p>
        </div>
        <div className="chg-head__actions">
          <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
            <IconRefresh /> Refresh
          </button>
          <button type="button" className="button button--ghost button--small" onClick={onBackToChat}>
            <IconChat /> Chat
          </button>
        </div>
      </header>
      {failure}
      {alerts.length + conflicts.length > 0 ? (
        <div className="chg-alert">
          {alerts.map((alert) => (
            <p key={alert}>
              <Glyph name="bad" /> {alert}
            </p>
          ))}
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
          <h3>Pick a session</h3>
          <p>Select a session to see the files its turns changed.</p>
        </div>
      ) : cards.length === 0 && all === null ? (
        waiting !== null ? null : (
          <div className="chg-empty">
            <h3>No file changes recorded for this session</h3>
            <p>Turns that write files record their diffs here.</p>
            <button type="button" className="button button--ghost button--small" onClick={onRefresh}>
              <IconRefresh /> Refresh
            </button>
          </div>
        )
      ) : (
        <div className="chg-cols">
          <aside className="chg-side" aria-label="Files and facts">
            {sections.slice(0, 1).map((section) => (
              <FileNames key={section.id} section={section} alone={alone} onFile={goTo} />
            ))}
            {all !== null && review !== undefined ? (
              <>
                {both ? <Installed review={review} all={all} /> : null}
                {both && all.locks.length > 0 ? (
                  <section className="chg-block">
                    <h3>Lock files</h3>
                    {all.locks.map((row) => (
                      <LockRow key={row.name} row={row} />
                    ))}
                  </section>
                ) : null}
                <LastCheck check={all.check} notTested={all.notTested} />
                {all.commands !== null ? <Commands commands={all.commands} /> : null}
                {both ? <StayedOut review={review} all={all} /> : null}
              </>
            ) : null}
            {sections.slice(1).map((section) => (
              <FileNames key={section.id} section={section} alone={false} onFile={goTo} />
            ))}
          </aside>
          <div className="chg-main">
            {sections.map((section) => (
              <section key={section.id} aria-label={`Files, ${section.title}`}>
                {alone ? null : <h3 className="chg-section__title">{section.title}</h3>}
                <ul className="chg-files">
                  {section.cards.map((card) => {
                    const open = isOpen(card.key);
                    return (
                      <li key={card.key} className="chg-file" data-file={card.key}>
                        <div className="chg-file__head">
                          <button
                            type="button"
                            className="chg-file__toggle"
                            aria-expanded={open}
                            onClick={() => {
                              setOpened((previous) => ({ ...previous, [card.key]: !open }));
                            }}
                          >
                            <IconChevron className={cx("chevron", open && "chevron--open")} />
                            <span className="chg-file__path">{card.path}</span>
                            <span className="chg-file__words change-file__summary">{card.words}</span>
                            <Lines added={card.added} removed={card.removed} />
                            {card.live ? <span className="tag tag--live">live</span> : null}
                            {card.truncated ? <span className="badge badge--warn">truncated</span> : null}
                            {card.diff === null ? <span className="badge badge--muted">no diff</span> : null}
                          </button>
                          {open && card.diff !== null ? <CopyButton text={card.diff} label={`Copy diff for ${card.path}`} /> : null}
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
              </section>
            ))}
          </div>
        </div>
      )}
      {loading ? (
        <div role="status" aria-label="Loading changes">
          <div className="skeleton skeleton--block" />
        </div>
      ) : null}
    </div>
  );
}
