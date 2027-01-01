// The page of a new session: one question and the message box.
import * as React from "react";

import { cx } from "../format";
import { STARTERS } from "../home";
import "../styles/home.css";

export interface HomeProps {
  /** The message box. */
  readonly composer: React.ReactNode;
  /** Only while there is no session at all. */
  readonly starters: boolean;
  /** They keep their place but cannot be seen, so the box does not move between the sides. */
  readonly startersHidden?: boolean;
  /** Fills in the box; nothing is sent. */
  readonly onStarter: (text: string) => void;
  /** Messages of the page, for example a setting that was not saved. */
  readonly notes?: React.ReactNode;
  readonly title?: string;
  /** What stands below the box in place of the starters. */
  readonly below?: React.ReactNode;
}

export function Home({ composer, starters, startersHidden = false, onStarter, notes, title = "What are we working on?", below }: HomeProps): React.ReactElement {
  return (
    <div className="home">
      <div className="home__column">
        <h1 className="home__title">{title}</h1>
        {notes}
        <div className="home__box">{composer}</div>
        {below}
        {starters ? (
          <section className={cx("home__starters", startersHidden && "home__starters--hidden")} aria-label="Things to try">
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
