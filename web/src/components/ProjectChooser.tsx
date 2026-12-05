// A new session asks where it works before anything is sent: one of the
// projects the sidebar lists, or another folder picked in the folder browser.
// The agent reads and writes only inside that folder, so the page never falls
// back to the folder `konsolai web` was started from.
import * as React from "react";

import { formatAge } from "../format";
import { IconFolder } from "../icons";
import type { ProjectChoice } from "../workspace";

export interface ProjectChooserProps {
  readonly choices: readonly ProjectChoice[];
  readonly onPick: (path: string) => void;
  readonly onBrowse: () => void;
}

function choiceFacts(choice: ProjectChoice): string {
  if (choice.sessions === 0) {
    return "No sessions yet";
  }
  const count = `${choice.sessions} ${choice.sessions === 1 ? "session" : "sessions"}`;
  return choice.lastAgeMs === null ? count : `${count} · ${formatAge(choice.lastAgeMs)}`;
}

export function ProjectChooser({ choices, onPick, onBrowse }: ProjectChooserProps): React.ReactElement {
  return (
    <section className="project-chooser" aria-labelledby="project-chooser-title">
      <h2 id="project-chooser-title">Where should this session work?</h2>
      <p className="project-chooser__lead">
        Konsolai reads and changes files only in the folder you choose. Pick a project or choose another folder.
      </p>
      {choices.length > 0 ? (
        <ul className="project-chooser__list" aria-label="Projects">
          {choices.map((choice) => (
            <li key={choice.path}>
              <button type="button" className="project-choice" onClick={() => onPick(choice.path)}>
                <span className="project-choice__icon" aria-hidden="true">
                  <IconFolder />
                </span>
                <span className="project-choice__text">
                  <span className="project-choice__name">{choice.name}</span>
                  <span className="project-choice__path">{choice.path}</span>
                </span>
                <span className="project-choice__facts">{choiceFacts(choice)}</span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      <div className="project-chooser__actions">
        <button type="button" className={choices.length > 0 ? "button button--outline" : "button button--primary"} onClick={onBrowse}>
          {choices.length > 0 ? "Choose another folder…" : "Choose a folder…"}
        </button>
      </div>
    </section>
  );
}
