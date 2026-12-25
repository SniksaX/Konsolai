// The page of a new session: one question and the message box.
import * as React from "react";

import { STARTERS } from "../home";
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
}

export function Home({ composer, starters, onStarter, notes }: HomeProps): React.ReactElement {
  return (
    <div className="home">
      <div className="home__column">
        <h1 className="home__title">What are we working on?</h1>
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
