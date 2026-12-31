// The work of a team in its conversation: one card with who does what and what
// it costs, and what a general lead offers.
import * as React from "react";

import "../styles/teams.css";
import { cx } from "../format";
import { Glyph } from "../glyphs";
import { memberLine, memberState, runFoot, workersOf } from "../teamBoard";
import type { Board, TeamRun } from "../teamBoard";
import { dollars, sentence } from "../teams";
import type { WaitingRow } from "../teams";
import type { TeamWords } from "../teamTurns";

/** LeadWords is what the lead says between two steps. */
export function LeadWords({ text }: { readonly text: string }): React.ReactElement | null {
  return text.trim().length === 0 ? null : <p className="team-words">{text}</p>;
}

/** TeamTalk is what was said while the team worked. */
export function TeamTalk({ words }: { readonly words: readonly TeamWords[] }): React.ReactElement | null {
  return words.length === 0 ? null : (
    <>
      {words.map((word, index) =>
        word.by === "lead" ? (
          <LeadWords key={index} text={word.text} />
        ) : (
          <article key={index} className="message message--user" aria-label="Your message to the lead">
            <div className="message__body">
              <p>{word.text}</p>
            </div>
          </article>
        ),
      )}
    </>
  );
}

/** pauseText says why a run waits, and when it can go on. */
function pauseText(run: TeamRun): string {
  const { state, why } = run.board.line;
  if (state === "queued") {
    return "It waits for another team. It starts by itself.";
  }
  if (state !== "paused") {
    return "";
  }
  return sentence(why);
}

export interface TeamRunCardProps {
  readonly run: TeamRun;
  readonly now: number;
  /** Its turn works in this page. */
  readonly live: boolean;
  readonly stopping: boolean;
  /** The worker that asks the user something now, by its name. */
  readonly asks?: string | undefined;
  readonly onStop?: (() => void) | undefined;
  readonly onWatch?: (() => void) | undefined;
  /** Only for the newest run that is paused. */
  readonly onGoOn?: (() => void) | undefined;
  readonly onEdit?: (() => void) | undefined;
}

/** TeamRunCard is the card in the conversation. It stays there after the run. */
export function TeamRunCard({ run, now, live, stopping, asks: asking = "", onStop, onWatch, onGoOn, onEdit }: TeamRunCardProps): React.ReactElement {
  const { board } = run;
  const workers = workersOf(board);
  const why = pauseText(run);
  const works = live && run.live;
  const row = (key: string, mark: React.ReactNode, name: string, text: string, quiet: boolean, spent: number): React.ReactElement => (
    <li key={key} className="team-run__row">
      {mark}
      <span className="team-run__name" title={name}>
        {name}
      </span>
      <span className={cx("team-run__text", quiet && "team-run__text--quiet")} title={text}>
        {text}
      </span>
      <span className="team-run__cost">{dollars(spent)}</span>
    </li>
  );
  const lead = board.members.find((member) => !workers.includes(member));
  return (
    <section className="team-run" aria-label="Who does what">
      <ul className="team-run__rows">
        {board.tasks.length === 0 && lead !== undefined
          ? row("lead", <LeadMark board={board} />, lead.title, memberState(board, lead).text, false, lead.spent)
          : null}
        {workers.map((member) => {
          const state = memberState(board, member);
          const asks = asking.length > 0 && member.title === asking;
          const line = asks ? { text: "Waits for your yes", quiet: false } : memberLine(board, member);
          return row(member.name, <Glyph name={asks ? "warn" : state.mark} label={asks ? "waits for you" : state.text} className={`tone--${asks ? "warn" : state.tone}`} />, member.title, line.text, line.quiet, member.spent);
        })}
      </ul>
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
        <span className="team-run__sum">{runFoot(run, now, true)}</span>
        {works && onStop !== undefined ? (
          <button type="button" className="button button--ghost" disabled={stopping} aria-busy={stopping} onClick={onStop}>
            {stopping ? "Stopping…" : "Stop all"}
          </button>
        ) : null}
        {onWatch !== undefined ? (
          <button type="button" className="button button--ghost" onClick={onWatch}>
            {works ? "Watch the work" : "Show the work"}
          </button>
        ) : null}
        {onGoOn !== undefined && onEdit !== undefined && board.line.trouble ? (
          <button type="button" className="button button--ghost" onClick={onEdit}>
            Edit team
          </button>
        ) : null}
        {onGoOn !== undefined ? (
          <button type="button" className="button button--primary" onClick={onGoOn}>
            Go on
          </button>
        ) : null}
      </div>
    </section>
  );
}

function LeadMark({ board }: { readonly board: Board }): React.ReactElement {
  const lead = board.members.find((member) => !workersOf(board).includes(member));
  const state = lead === undefined ? null : memberState(board, lead);
  return <Glyph name={state?.mark ?? "dot"} label={state?.text ?? ""} className={`tone--${state?.tone ?? "muted"}`} />;
}

/** GeneralChoices are the ways that a general lead offers. A click writes a message, and never sends it. */
export function GeneralChoices({ board, onWrite, onOpenReport }: { readonly board: Board; readonly onWrite: (teamId: number, message: string) => void; readonly onOpenReport: (sessionId: string) => void }): React.ReactElement | null {
  const { choices, reports } = board;
  if (choices.length === 0 && reports.length === 0) {
    return null;
  }
  return (
    <>
      {choices.length > 0 ? (
        <ul className="team-choices" aria-label="What you can do">
          {choices.map((choice, index) => (
            <li key={`${index}-${choice.title}`} className="team-choices__row">
              <div className="team-choices__what">
                <p className="team-choices__title">{choice.title}</p>
                <p className="team-choices__line">{choice.line}</p>
              </div>
              <button type="button" className="button button--ghost team-choices__button" title="Opens its conversation with a message to check. Nothing is sent." onClick={() => onWrite(choice.teamId, choice.message)}>
                Write to {choice.team}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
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
