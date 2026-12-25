// The page of a new session: one question and the message box.
import * as React from "react";

import { cx } from "../format";
import { HOME_KINDS, STARTERS } from "../home";
import type { SessionKind } from "../types";
import "../styles/home.css";

export interface HomeProps {
  /** The message box. */
  readonly composer: React.ReactNode;
  /** Only while there is no session at all. */
  readonly starters: boolean;
  /** Fills in the box; nothing is sent. */
  readonly onStarter: (text: string) => void;
  /** Messages of the page, for example a setting that was not saved. */
  readonly notes?: React.ReactNode;
  /** What the box starts, and the switch for it. */
  readonly kind?: SessionKind;
  readonly onKind?: ((kind: SessionKind) => void) | undefined;
}

export function Home({ composer, starters, onStarter, notes, kind = "code", onKind }: HomeProps): React.ReactElement {
  return (
    <div className="home">
      <div className="home__column">
        <h1 className="home__title">What are we working on?</h1>
        {onKind !== undefined ? (
          <div className="tabs home__kinds" role="group" aria-label="Kind of session">
            {HOME_KINDS.map((one) => (
              <button key={one.kind} type="button" className={cx("tab", one.kind === kind && "tab--active")} aria-pressed={one.kind === kind} onClick={() => onKind(one.kind)}>
                {one.name}
              </button>
            ))}
          </div>
        ) : null}
        {notes}
        <div className="home__box">{composer}</div>
        {starters ? (
          <section className="home__starters" aria-label="Things to try">
            {STARTERS.map((starter) => (
              <button key={starter.title} type="button" className="home-starter" onClick={() => onStarter(starter.text)}>
                <span className="home-starter__title">{starter.title}</span> <span className="home-starter__note">{starter.note}</span>
              </button>
            ))}
          </section>
        ) : null}
      </div>
    </div>
  );
}
