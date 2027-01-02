// The work of a team in its conversation: one card with who does what and what
// it costs, and what a general lead offers.
import { LayoutTemplate, MessagesSquare } from "lucide-react";
import * as React from "react";

import "../styles/teams.css";
import { cx } from "../format";
import { Glyph } from "../glyphs";
import { IconChevron } from "../icons";
import { longLine } from "../memberNow";
import type { MemberNow, MembersNow } from "../memberNow";
import { LEAD, WAITS_FOR_USER, busyWorkers, leadLine, memberLine, memberState, planFoot, planState, runFoot } from "../teamBoard";
import type { Board, BoardMember, TeamChoice, TeamPlan, TeamRun } from "../teamBoard";
import type { FollowedTeam } from "../generalLead";
import { keep, readKeptText } from "../kept";
import { dollars, sentence } from "../teams";
import type { TeamLine, WaitingRow } from "../teams";
import type { WorkRow } from "../answerView";
import { saidText } from "../teamMember";
import type { TeamWords as Said } from "../teamTurns";
import { openMenu } from "./ContextMenu";
import { hasPicture } from "../memberPage";
import { MemberNowView } from "./MemberNow";
import { MenuButton } from "./Menu";
import type { MenuThing } from "./Menu";
import { TeamWords } from "./TeamWords";
import { StepRows, ThinkingBlock } from "./TurnView";

/** LeadWords is what the lead says between two steps. */
export function LeadWords({ text }: { readonly text: string }): React.ReactElement | null {
  return text.trim().length === 0 ? null : <TeamWords text={text} label="What the lead says" />;
}

/** TeamTalk is what was said while the team worked. */
export function TeamTalk({ words }: { readonly words: readonly Said[] }): React.ReactElement | null {
  return words.length === 0 ? null : (
    <>
      {words.map((word, index) =>
        word.by === "lead" ? (
          <LeadWords key={index} text={word.text} />
        ) : (
          <article key={index} className="message message--user" aria-label="Your message to the lead">
            <div className="message__body">
              <p>{saidText(word.text)}</p>
            </div>
          </article>
        ),
      )}
    </>
  );
}

/** pauseText says why a run waits, and when it can go on. While it goes on, the old reason is over. */
function pauseText(run: TeamRun, works: boolean): string {
  const { state, why } = run.board.line;
  if (state === "queued") {
    return "Only a few teams work at the same time. It starts by itself when another one ends. How many, you choose in the settings (team_runs).";
  }
  if (state !== "paused" || works) {
    return "";
  }
  return sentence(why);
}

export interface TeamRunCardProps {
  readonly run: TeamRun;
  /** What the lead did itself in it. */
  readonly steps?: readonly WorkRow[];
  /** What the lead thought in it. */
  readonly thinks?: string;
  /** What the lead does between two steps, or null. */
  readonly leadNow?: MemberNow | null;
  /** What each member does between two steps. */
  readonly membersNow?: MembersNow;
  readonly noSandbox?: boolean;
  /** Opens the conversation of a worker. */
  readonly onOpenMember?: ((name: string) => void) | undefined;
  /** Opens the page of a worker beside the chat, when it is not there. */
  readonly onOpenPage?: ((name?: string) => void) | undefined;
  readonly now: number;
  /** Its turn works in this page. */
  readonly live: boolean;
  readonly stopping: boolean;
  /** The member that asks the user something now, by its name. */
  readonly asks?: string | undefined;
  readonly onStop?: (() => void) | undefined;
  readonly onWatch?: (() => void) | undefined;
  /** Only for the newest run that is paused. */
  readonly onGoOn?: (() => void) | undefined;
  readonly onEdit?: (() => void) | undefined;
  /** Opens the daily limits of the models in the settings. */
  readonly onLimits?: (() => void) | undefined;
}

/** LimitButton leads to the one limit that paused the run, or to the card when a model does not answer. */
export function LimitButton({ line, onEdit, onLimits }: { readonly line: TeamLine; readonly onEdit?: (() => void) | undefined; readonly onLimits?: (() => void) | undefined }): React.ReactElement | null {
  const [text, open] = line.limit === "day" ? ["Change the daily limit", onLimits] : line.limit !== "" ? ["Change the money", onEdit] : line.trouble ? ["Edit team", onEdit] : ["", undefined];
  return open === undefined ? null : (
    <button type="button" className="button button--ghost" onClick={open}>
      {text}
    </button>
  );
}

/**
 * TeamRunCard is the card in the conversation. It stays there after the run. A run in which
 * only the lead worked leaves no card, only the line with its cost and its time.
 */
export function TeamRunCard({ run, steps = [], thinks = "", leadNow = null, membersNow = {}, noSandbox = false, onOpenMember, onOpenPage, now, live, stopping, asks = "", onStop, onWatch, onGoOn, onEdit, onLimits }: TeamRunCardProps): React.ReactElement {
  const { board } = run;
  const [open, setOpen] = React.useState(false);
  const workers = busyWorkers(board);
  const did = steps.filter((step) => step.narration !== true); // its words stand in the chat
  const lead = board.members.find((member) => member.name === LEAD);
  const works = live && run.live;
  const why = pauseText(run, works);
  const alone = workers.length === 0 && !works;
  const row = (member: BoardMember, does: { readonly text: string; readonly quiet: boolean }): React.ReactElement => {
    const waits = asks === member.name;
    const state = waits ? WAITS_FOR_USER : memberState(board, member);
    const line = waits ? { text: state.text, quiet: false } : does;
    const isLead = member.name === LEAD;
    const cells = (
      <>
        <Glyph name={state.mark} label={state.text} className={`tone--${state.tone}`} />
        <span className="team-run__name" title={member.title}>
          {member.title}
        </span>
        <span className={cx("team-run__text", line.quiet && "team-run__text--quiet")} title={line.text}>
          {line.text}
        </span>
        <span className="team-run__cost">{dollars(member.spent)}</span>
        <IconChevron className={cx("chevron", isLead && open && "chevron--open")} />
      </>
    );
    const things: readonly MenuThing[] = isLead || onOpenMember === undefined
      ? []
      : [
          { value: "talk", name: "Open the conversation", Icon: MessagesSquare },
          ...(onOpenPage !== undefined && hasPicture(member.page) ? [{ value: "page", name: "Show the page", Icon: LayoutTemplate }] : []),
        ];
    const pick = (value: string): void => (value === "page" ? onOpenPage?.(member.name) : onOpenMember?.(member.name));
    return (
      <li key={member.name} className="team-run__member" onContextMenu={(event: React.MouseEvent<HTMLElement>) => openMenu(event, { label: `Menu of ${member.title}`, things, onPick: pick })}>
        {isLead ? (
          <button type="button" className="team-run__row team-run__row--opens" aria-expanded={open} title="What the lead does and thinks" onClick={() => setOpen(!open)}>
            {cells}
          </button>
        ) : (
          <button type="button" className="team-run__row team-run__row--opens" disabled={onOpenMember === undefined} title={`Open the conversation of ${member.title}`} onClick={() => onOpenMember?.(member.name)}>
            {cells}
          </button>
        )}
        {things.length > 1 ? (
          <span className="team-run__dots">
            <MenuButton dots align="right" label={`Menu of ${member.title}`} text="" value={null} choices={things} onPick={pick} />
          </span>
        ) : null}
        {isLead && open ? (
          <div className="team-run__lead">
            {did.length > 0 ? <StepRows rows={did} noSandbox={noSandbox} /> : null}
            <ThinkingBlock text={thinks} />
            {works && leadNow !== null ? <MemberNowView now={leadNow} title={member.title} /> : null}
            {did.length === 0 && thinks.trim().length === 0 && (!works || leadNow === null) ? <p className="team-talk__none">{works ? "It waits for its workers." : "Nothing more of it is stored."}</p> : null}
          </div>
        ) : null}
      </li>
    );
  };
  return (
    <section className={cx("team-run", alone && "team-run--alone")} aria-label={alone ? "What it cost" : "Who does what"}>
      {alone ? null : (
        <ul className="team-run__rows">
          {lead === undefined ? null : row(lead, { text: leadLine(board, works ? steps : []), quiet: false })}
          {workers.map((member) => {
            const long = works && member.state === "working" ? longLine(membersNow[member.name], now) : "";
            return row(member, long.length > 0 ? { text: long, quiet: false } : memberLine(board, member));
          })}
        </ul>
      )}
      {board.newCard ? <p className="team-run__note">Goes on with the new card</p> : null}
      {board.look.length > 0 ? <p className="team-run__note">{board.look}</p> : null}
      {why.length > 0 ? (
        <p className="team-run__why" role="status">
          {why}
        </p>
      ) : null}
      {why.length > 0 && board.line.details.length > 0 ? (
        <details className="team-run__details">
          <summary>Details</summary>
          <p>{board.line.details}</p>
        </details>
      ) : null}
      <div className="team-run__foot">
        <span className="team-run__sum" aria-live="off">{runFoot(run, now, true)}</span>
        {works && onStop !== undefined ? (
          <button type="button" className="button button--ghost" disabled={stopping} aria-busy={stopping} onClick={onStop}>
            {stopping ? "Stopping…" : "Stop all"}
          </button>
        ) : null}
        {onOpenPage !== undefined ? (
          <button type="button" className="button button--ghost" onClick={() => onOpenPage()}>
            Show the page
          </button>
        ) : null}
        {onWatch !== undefined && (!alone || steps.length > 0) ? (
          <button type="button" className="button button--ghost" onClick={onWatch}>
            {works ? "Watch the work" : "Show the work"}
          </button>
        ) : null}
        {onGoOn !== undefined ? <LimitButton line={board.line} onEdit={onEdit} onLimits={onLimits} /> : null}
        {onGoOn !== undefined ? (
          <button type="button" className="button button--primary" onClick={onGoOn}>
            Go on
          </button>
        ) : null}
      </div>
    </section>
  );
}

/** TeamPlanCard is what a general lead started: one line for each team, which opens its conversation. */
export function TeamPlanCard({ board, plan, live, stopping, onStop, onOpen }: { readonly board: Board; readonly plan: TeamPlan; readonly live: boolean; readonly stopping: boolean; readonly onStop?: (() => void) | undefined; readonly onOpen: (sessionId: string) => void }): React.ReactElement {
  return (
    <section className="team-run" aria-label="The teams of this plan">
      <ul className="team-run__rows">
        {plan.rows.map((row) => {
          const state = planState(row);
          return (
            <li key={row.team} className="team-run__row team-run__row--plan">
              <Glyph name={state.mark} label={state.text} className={`tone--${state.tone}`} />
              <span className="team-run__name" title={row.team}>
                {row.team}
              </span>
              <span className="team-run__text" title={state.text}>
                {state.text}
              </span>
              <span className="team-run__cost">{dollars(row.spent)}</span>
              {row.sessionId.length > 0 ? (
                <button type="button" className={cx("button", state.tone === "warn" ? "button--primary" : "button--ghost", "team-run__open")} aria-label={`Open the conversation of ${row.team}`} onClick={() => onOpen(row.sessionId)}>
                  Open
                </button>
              ) : null}
            </li>
          );
        })}
      </ul>
      <div className="team-run__foot">
        <span className="team-run__sum" aria-live="off">
          {planFoot(board, plan)}
        </span>
        {live && onStop !== undefined ? (
          <button type="button" className="button button--ghost" disabled={stopping} aria-busy={stopping} onClick={onStop}>
            {stopping ? "Stopping…" : "Stop all"}
          </button>
        ) : null}
      </div>
    </section>
  );
}

/** One way that a general lead offers. Its message opens in place, and the user sends it. */
function ChoiceRow({ choice, name, busy, onSend, onWrite, onNewTeam }: { readonly choice: TeamChoice; readonly name: string; readonly busy: boolean; readonly onSend: (teamId: number, message: string, title: string) => Promise<void>; readonly onWrite: (teamId: number, message: string) => void; readonly onNewTeam: (words: string, title: string) => void }): React.ReactElement {
  const [draft, setDraft] = React.useState<string | null>(() => readKeptText(name) || null);
  const [sending, setSending] = React.useState(false);
  const [failed, setFailed] = React.useState("");
  const clicked = React.useRef(false);
  const field = React.useRef<HTMLTextAreaElement | null>(null);
  const write = (text: string | null): void => {
    setDraft(text);
    // The words of the general lead come back with a click, so only changed ones are kept.
    keep(name, text === choice.message ? null : text);
  };
  React.useEffect(() => {
    if (draft !== null && clicked.current) {
      clicked.current = false;
      field.current?.focus();
      field.current?.setSelectionRange(draft.length, draft.length);
    }
  }, [draft]);
  const send = (): void => {
    const text = (draft ?? "").trim();
    if (text.length === 0 || sending || busy) {
      return;
    }
    setSending(true);
    setFailed("");
    onSend(choice.teamId, text, choice.title)
      .then(() => write(null))
      .catch((error: unknown) => setFailed(error instanceof Error ? error.message : String(error)))
      .finally(() => setSending(false));
  };
  return (
    <li className="team-choices__row">
      <div className="team-choices__what">
        <p className="team-choices__title">{choice.title}</p>
        <p className="team-choices__line">{choice.line}</p>
      </div>
      {choice.team.length === 0 ? (
        <button type="button" className="button button--ghost team-choices__button" title="Opens New team with these words to check. Nothing is saved." onClick={() => onNewTeam(choice.message, choice.title)}>
          Make this team
        </button>
      ) : draft === null ? (
        <button
          type="button"
          className="button button--ghost team-choices__button"
          title="Shows the message first. Nothing is sent yet."
          onClick={() => {
            clicked.current = true;
            write(choice.message);
          }}
        >
          Write to {choice.team}
        </button>
      ) : (
        <form
          className="team-choices__form"
          onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
            event.preventDefault();
            send();
          }}
        >
          <textarea
            ref={field}
            className="team-choices__text"
            aria-label={`Message to ${choice.team}`}
            rows={4}
            value={draft}
            disabled={sending}
            onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => write(event.target.value)}
          />
          {failed.length > 0 ? (
            <p className="team-run__why" role="alert">
              {failed}
            </p>
          ) : null}
          <div className="team-choices__actions">
            <button type="submit" className="button button--primary" disabled={sending || busy || draft.trim().length === 0} aria-busy={sending} title={busy ? "The general lead still writes" : `You stay here, and hear when ${choice.team} is over`}>
              {sending ? "Sending…" : `Send to ${choice.team}`}
            </button>
            <button type="button" className="button button--ghost" disabled={sending} onClick={() => onWrite(choice.teamId, draft)}>
              Open its conversation
            </button>
            <button type="button" className="button button--ghost" disabled={sending} onClick={() => write(null)}>
              Cancel
            </button>
          </div>
        </form>
      )}
    </li>
  );
}

/** FollowedTeams are the conversations that the user began from here, each with how it stands. */
export function FollowedTeams({ rows, onOpen }: { readonly rows: readonly FollowedTeam[]; readonly onOpen: (sessionId: string) => void }): React.ReactElement | null {
  const waits = rows.some((row) => row.tone === "accent" || row.tone === "warn");
  return rows.length === 0 ? null : (
    <section className="team-run team-follow" aria-label="The teams of this general lead">
      <ul className="team-run__rows">
        {rows.map((row) => (
          <li key={row.sessionId} className="team-run__row team-run__row--plan">
            <Glyph name={row.mark} label={row.text} className={`tone--${row.tone}`} />
            <span className="team-run__name" title={row.team}>
              {row.team}
            </span>
            <span className="team-run__text">{row.text}</span>
            <span className="team-run__cost">{row.spent === null ? "" : dollars(row.spent)}</span>
            <button type="button" className="button button--ghost team-run__open" aria-label={`Open the conversation of ${row.team}`} onClick={() => onOpen(row.sessionId)}>
              Open
            </button>
          </li>
        ))}
      </ul>
      {waits ? <p className="team-run__note team-follow__note">The general lead writes here when a team is over.</p> : null}
    </section>
  );
}

/** GeneralChoices are the ways that a general lead offers, and the teams that the user wrote to. */
export function GeneralChoices({ board, name = "", busy = false, follow = [], onSend, onWrite, onNewTeam, onOpenReport }: {
  readonly board: Board;
  /** Names this answer, so a changed message is still there later. */
  readonly name?: string;
  /** The general lead still writes. */
  readonly busy?: boolean;
  readonly follow?: readonly FollowedTeam[];
  readonly onSend: (teamId: number, message: string, title: string) => Promise<void>;
  readonly onWrite: (teamId: number, message: string) => void;
  readonly onNewTeam: (words: string, title: string) => void;
  readonly onOpenReport: (sessionId: string) => void;
}): React.ReactElement | null {
  const { choices, reports } = board;
  if (choices.length === 0 && reports.length === 0 && follow.length === 0) {
    return null;
  }
  return (
    <>
      {choices.length > 0 ? (
        <p className="team-from">What you can do next. Nothing waits for it, and you can also answer in your own words.</p>
      ) : null}
      {choices.length > 0 ? (
        <ul className="team-choices" aria-label="What you can do">
          {choices.map((choice, index) => (
            <ChoiceRow key={`${index}-${choice.title}`} choice={choice} name={`choice ${name} ${index}`} busy={busy} onSend={onSend} onWrite={onWrite} onNewTeam={onNewTeam} />
          ))}
        </ul>
      ) : null}
      <FollowedTeams rows={follow} onOpen={onOpenReport} />
      {reports.length > 0 ? (
        <p className="team-from">
          From the reports of
          {reports.map((report, index) => (
            <React.Fragment key={`${index}-${report.sessionId}`}>
              {report.sessionId.length > 0 ? (
                <button type="button" className="team-from__report" title={report.title} onClick={() => onOpenReport(report.sessionId)}>
                  {report.team}
                </button>
              ) : (
                <span className="team-from__report">{report.team}</span>
              )}
            </React.Fragment>
          ))}
        </p>
      ) : null}
    </>
  );
}

/** WaitingList is what waits for the user in the teams of every project. */
export function WaitingList({ rows, onOpen }: { readonly rows: readonly WaitingRow[]; readonly onOpen: (sessionId: string) => void }): React.ReactElement | null {
  return rows.length === 0 ? null : (
    <section className="team-waiting" aria-labelledby="team-waiting-title">
      <h2 id="team-waiting-title" className="team-waiting__title">
        Waiting for you
      </h2>
      <ul>
        {rows.map((row) => (
          <li key={row.sessionId}>
            <button type="button" className="team-waiting__row" onClick={() => onOpen(row.sessionId)}>
              <Glyph name="warn" className="tone--warn" />
              <span className="team-waiting__name">{row.team}</span>
              <span className="team-waiting__text">{row.text}</span>
              <span className="team-waiting__of">{row.project}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
