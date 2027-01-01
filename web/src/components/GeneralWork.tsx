// The Work page of a general lead: it stands on top, and below it each team with who
// does what. A click opens the work of that team, or the talk of one of its members.
import * as React from "react";

import "../styles/general.css";
import type { WebClient } from "../api";
import { cx } from "../format";
import { leadCost, leadTitle, underLead } from "../generalLead";
import type { UnderLead } from "../generalLead";
import { Glyph } from "../glyphs";
import { IconChevron } from "../icons";
import { LEAD, busyWorkers, leadLine, memberLine, memberState, runFoot } from "../teamBoard";
import type { Board, BoardMember, TeamRun } from "../teamBoard";
import { conversationState } from "../teams";
import type { ConversationState, Team } from "../teams";
import { useTeamBoards } from "../useGeneral";

export interface GeneralWorkProps {
  readonly client: Pick<WebClient, "teamRuns">;
  readonly name: string;
  /** How the general lead itself stands. */
  readonly state: ConversationState;
  /** The teams of its project. */
  readonly teams: readonly Team[];
  readonly now: number;
  /** Opens the work of a team; member: the talk of that one. */
  readonly onOpen: (sessionId: string, member: string | null) => void;
  /** A new conversation with a team that has none. */
  readonly onStart: (team: Team) => void;
}

function MemberRow({ board, member, onOpen }: { readonly board: Board; readonly member: BoardMember; readonly onOpen: () => void }): React.ReactElement {
  const state = memberState(board, member);
  const line = member.name === LEAD ? leadLine(board, []) : memberLine(board, member).text;
  return (
    <li>
      <button type="button" className="general-member" title={`Open what ${member.title} does`} onClick={onOpen}>
        <Glyph name={state.mark} label={state.text} className={`tone--${state.tone}`} />
        <span className="general-member__name">{member.title}</span>
        <span className="general-member__text" title={line}>
          {line}
        </span>
      </button>
    </li>
  );
}

function TeamNode({ row, run, now, onOpen, onStart }: { readonly row: UnderLead; readonly run: TeamRun | null; readonly now: number; readonly onOpen: GeneralWorkProps["onOpen"]; readonly onStart: GeneralWorkProps["onStart"] }): React.ReactElement {
  const { team, session } = row;
  if (session === null) {
    return (
      <li className="general-team">
        <button type="button" className="general-team__head" onClick={() => onStart(team)}>
          <Glyph name="dot" label="No work yet" className="tone--muted" />
          <span className="general-team__name">{team.name}</span>
          <IconChevron className="chevron" />
          <span className="general-team__state">No work yet. Write to it.</span>
        </button>
      </li>
    );
  }
  const state = conversationState(session, false);
  const board = run?.board ?? null;
  const members = board === null ? [] : [...board.members.filter((member) => member.name === LEAD), ...busyWorkers(board)];
  return (
    <li className={cx("general-team", state.tone === "warn" && "general-team--asks", state.tone === "accent" && "general-team--works")}>
      <button type="button" className="general-team__head" title={`Open the work of ${team.name}`} onClick={() => onOpen(session.id, null)}>
        <Glyph name={state.mark} label={state.label} className={`tone--${state.tone}`} />
        <span className="general-team__name">{team.name}</span>
        <IconChevron className="chevron" />
        <span className={cx("general-team__state", `tone--${state.tone}`)}>{state.label}</span>
      </button>
      <p className="general-team__job" title={session.title}>
        {session.title}
      </p>
      {board !== null && members.length > 0 ? (
        <ul className="general-team__members" aria-label={`Who works in ${team.name}`}>
          {members.map((member) => (
            <MemberRow key={member.name} board={board} member={member} onOpen={() => onOpen(session.id, member.name === LEAD ? null : member.name)} />
          ))}
        </ul>
      ) : null}
      {run !== null ? <p className="general-team__foot">{runFoot(run, now, true)}</p> : null}
    </li>
  );
}

export function GeneralWork({ client, name, state, teams, now, onOpen, onStart }: GeneralWorkProps): React.ReactElement {
  const rows = underLead(teams);
  const alone = teams.filter((team) => !team.general && !team.toGeneral);
  const ids = rows.flatMap((row) => (row.session === null ? [] : [row.session.id]));
  const works = rows.some((row) => row.session?.line?.state === "works" || row.session?.line?.state === "queued");
  const boards = useTeamBoards(client, ids, works);
  return (
    <section className="general-work" aria-label="The work of all teams">
      <div className="general-work__body">
        <header className="general-work__head">
          <h2>{leadTitle(rows)}</h2>
          <p>{leadCost(rows)}</p>
        </header>
        <div className="general-lead">
          <Glyph name={state.mark} label={state.label} className={`tone--${state.tone}`} />
          <span className="general-team__name">{name}</span>
          <span className="general-team__state">{state.label}</span>
        </div>
        {rows.length > 0 ? (
          <ul className="general-work__teams" aria-label="Its teams">
            {rows.map((row) => (
              <TeamNode key={row.team.id} row={row} run={row.session === null ? null : (boards.get(row.session.id)?.runs.at(-1) ?? null)} now={now} onOpen={onOpen} onStart={onStart} />
            ))}
          </ul>
        ) : (
          <p className="general-work__none">No team reports to it yet. On the card of a team, &quot;Its reports go to&quot; changes that.</p>
        )}
        {alone.length > 0 ? <p className="general-work__none">Reports to you only: {alone.map((team) => team.name).join(", ")}.</p> : null}
      </div>
    </section>
  );
}
