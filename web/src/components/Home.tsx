// The page of a new session: the box to type in (or the question for a folder
// while none is chosen), three starters and the sessions to go back to.
import * as React from "react";

import { cx } from "../format";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import { STARTERS, flowLine } from "../home";
import type { AgentFlow, RecentSession } from "../home";
import "../styles/home.css";

// The letters of the terminal banner (internal/banner/banner.go) without the
// empty columns: x of the first cell, then the seven rows.
const LETTERS: readonly (readonly [number, readonly string[]])[] = [
  [0, ["10001", "10010", "10100", "11000", "10100", "10010", "10001"]],
  [6, ["01110", "10001", "10001", "10001", "10001", "10001", "01110"]],
  [12, ["10001", "11001", "10101", "10011", "10001", "10001", "10001"]],
  [18, ["01111", "10000", "10000", "01110", "00001", "00001", "11110"]],
  [24, ["01110", "10001", "10001", "10001", "10001", "10001", "01110"]],
  [30, ["10000", "10000", "10000", "10000", "10000", "10000", "11111"]],
  [36, ["01110", "10001", "10001", "11111", "10001", "10001", "10001"]],
  [42, ["11111", "00100", "00100", "00100", "00100", "00100", "11111"]],
];

function letterPath([left, rows]: readonly [number, readonly string[]]): string {
  return rows.flatMap((row, y) => [...row].map((cell, x) => (cell === "1" ? `M${left + x} ${y}h.88v.88h-.88z` : ""))).join("");
}

function Wordmark(): React.ReactElement {
  return (
    <svg className="home__wordmark" role="img" aria-label="Konsolai" viewBox="0 0 47 7">
      {LETTERS.map((letter) => (
        <path key={letter[0]} className="home__letter" fill="currentColor" d={letterPath(letter)} />
      ))}
    </svg>
  );
}

const MARKS: Readonly<Record<RecentSession["state"], { readonly glyph: GlyphName; readonly label?: string }>> = {
  waiting: { glyph: "warn", label: "Waiting for you" },
  running: { glyph: "run", label: "Running" },
  failed: { glyph: "bad", label: "Failed" },
  rest: { glyph: "dot" },
};

function RecentRow({ session, onOpen }: { readonly session: RecentSession; readonly onOpen: (id: string) => void }): React.ReactElement {
  const { glyph, label } = MARKS[session.state];
  const text = session.text.length > 0 ? session.text : session.age;
  return (
    <li>
      <button type="button" className="home-recent__row" onClick={() => onOpen(session.id)}>
        <Glyph name={glyph} size={12} {...(label !== undefined ? { label } : {})} />
        <span className="home-recent__title">{session.title}</span>{" "}
        <span className={`home-recent__text home-recent__text--${session.state}`} title={text}>
          {text}
        </span>{" "}
        <span className="home-recent__action">{session.action}</span>
      </button>
    </li>
  );
}

export interface HomeProps {
  /** The box; null while no folder is chosen. */
  readonly composer: React.ReactNode | null;
  /** The question for a folder; it stands in the place of the box. */
  readonly chooser: React.ReactNode | null;
  readonly flow: AgentFlow | null;
  /** The badge text of the server; empty while the sandbox works. */
  readonly sandboxText: string;
  readonly recent: readonly RecentSession[];
  /** Fills in the box; nothing is sent. */
  readonly onStarter: (text: string) => void;
  readonly onOpenSession: (id: string) => void;
  /** Messages of the page, for example a setting that was not saved. */
  readonly notes?: React.ReactNode;
}

export function Home({ composer, chooser, flow, sandboxText, recent, onStarter, onOpenSession, notes }: HomeProps): React.ReactElement {
  const hasBox = composer !== null && composer !== undefined;
  const line = hasBox ? flowLine(flow, sandboxText) : null;
  return (
    <div className="home">
      <div className="home__column">
        <p className="home__name">
          <Wordmark />
        </p>
        {notes}
        <div className="home__box">
          {hasBox ? composer : chooser}
          {line !== null ? <p className={cx("home__line", line.tone === "warn" && "home__line--warn")}>{line.text}</p> : null}
        </div>
        {hasBox ? (
          <section className="home__starters" aria-label="Things to try">
            {STARTERS.map((starter) => (
              <button key={starter.title} type="button" className="home-starter" onClick={() => onStarter(starter.text)}>
                <span className="home-starter__title">{starter.title}</span> <span className="home-starter__note">{starter.note}</span>
              </button>
            ))}
          </section>
        ) : null}
        {recent.length > 0 ? (
          <section className="home-recent" aria-labelledby="home-recent-title">
            <h2 id="home-recent-title" className="home-recent__head">
              Pick up where you left off
            </h2>
            <ul>
              {recent.map((session) => (
                <RecentRow key={session.id} session={session} onOpen={onOpenSession} />
              ))}
            </ul>
          </section>
        ) : null}
      </div>
    </div>
  );
}
