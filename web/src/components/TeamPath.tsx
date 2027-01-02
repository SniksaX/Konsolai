// The way through a team: one click goes from the lead to a worker and back.
import * as React from "react";

import { cx } from "../format";
import { Glyph } from "../glyphs";
import { LEAD, busyWorkers, leadLine, memberLine, memberState, pathOf } from "../teamBoard";
import type { Board } from "../teamBoard";
import type { WorkRow } from "../answerView";
import "../styles/teams.css";

export interface TeamPathProps {
  readonly board: Board;
  /** Whose conversation is open; "" is the view of all. */
  readonly open: string;
  readonly onOpen: (name: string) => void;
}

export function TeamPath({ board, open, onOpen }: TeamPathProps): React.ReactElement | null {
  const members = pathOf(board, open);
  return members.length < 2 ? null : (
    <nav className="team-path" aria-label="The conversations of the team">
      {members.map((member) => {
        const state = memberState(board, member);
        const here = member.name === open;
        return (
          <button key={member.name} type="button" className={cx("team-path__one", here && "team-path__one--here")} aria-current={here ? "page" : undefined} title={member.name === LEAD ? "Your conversation with the lead" : memberLine(board, member).text} onClick={() => onOpen(member.name)}>
            <Glyph name={state.mark} label={state.text} size={11} className={`tone--${state.tone}`} />
            {member.title}
          </button>
        );
      })}
    </nav>
  );
}

/** TeamNowLine says above the message box who works, and on what. */
export function TeamNowLine({ board, steps, onOpen }: { readonly board: Board; readonly steps: readonly WorkRow[]; readonly onOpen: (name: string) => void }): React.ReactElement {
  const working = busyWorkers(board).filter((member) => member.state === "working");
  const lead = board.members.find((member) => member.name === LEAD);
  return (
    <p className="team-busy" role="status" aria-label="Who works now">
      <Glyph name="run" size={11} />
      {working.length === 0 ? (
        <span className="team-busy__one">
          <b>{lead?.title ?? "Lead"}</b> {leadLine(board, steps)}
        </span>
      ) : (
        working.map((member) => (
          <button key={member.name} type="button" className="team-busy__one" title={`Open the conversation of ${member.title}`} onClick={() => onOpen(member.name)}>
            <b>{member.title}</b> {memberLine(board, member).text}
          </button>
        ))
      )}
    </p>
  );
}
