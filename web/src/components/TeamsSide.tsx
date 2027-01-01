// The side of the sidebar with the teams: the project at the top, and below it
// its teams with their conversations.
import { Pencil } from "lucide-react";
import * as React from "react";

import { cx } from "../format";
import { IconFolder } from "../icons";
import { NO_PLACE, placeName, placeRows } from "../teams";
import type { Team, TeamConversation, TeamPlace } from "../teams";
import type { SharedProject } from "../shared";
import { openMenu } from "./ContextMenu";
import { MenuButton } from "./Menu";

/** What the sidebar shows of the teams. */
export interface TeamsSide {
  readonly teams: readonly Team[];
  readonly projects: readonly SharedProject[];
  readonly place: TeamPlace;
  readonly onPlace: (place: TeamPlace) => void;
  /** Opens the page of a project, where its name, folder and notes are changed. */
  readonly onEditProject?: (id: number) => void;
  /** The team whose card is open; 0 for a new one, null for none. */
  readonly openCard: number | null;
  readonly onOpenCard: (id: number) => void;
  readonly onNewTeam: () => void;
}

export function IconTeam(): React.ReactElement {
  return (
    <svg width={16} height={16} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      <circle cx="8" cy="4" r="1.9" />
      <circle cx="3.4" cy="12" r="1.6" />
      <circle cx="12.6" cy="12" r="1.6" />
      <path d="M8 6v2.2M3.4 10.3V9.6a1.4 1.4 0 0 1 1.4-1.4h6.4a1.4 1.4 0 0 1 1.4 1.4v.7" />
    </svg>
  );
}

/** PlaceMenu is the project whose teams are shown. */
export function PlaceMenu({ side }: { readonly side: TeamsSide }): React.ReactElement {
  return (
    <div className="sb-place">
      <MenuButton
        apart
        label="Project"
        text={placeName(side.place, side.projects)}
        icon={<IconFolder size={16} />}
        value={String(side.place)}
        choices={placeRows(side.teams, side.projects).map((row) => ({ value: String(row.place), name: row.name, note: row.note }))}
        onPick={(place) => side.onPlace(Number(place))}
        onChoiceMenu={(event, value, close) => {
          const place = Number(value);
          if (place !== NO_PLACE && side.onEditProject !== undefined) {
            openMenu(event, {
              label: `Menu of ${placeName(place, side.projects)}`,
              things: [{ value: "edit", name: "Edit project", Icon: Pencil }],
              onPick: () => {
                close();
                side.onEditProject?.(place);
              },
            });
          }
        }}
      />
    </div>
  );
}

/** TeamGroups are the teams, each a title that opens its card, with its conversations. */
export function TeamGroups({
  teams,
  openCard,
  onOpenCard,
  project,
  row,
}: {
  readonly teams: readonly Team[];
  readonly openCard: number | null;
  readonly onOpenCard: (id: number) => void;
  /** Says the project of a team, in the results of a search. */
  readonly project?: ((team: Team) => string) | undefined;
  readonly row: (session: TeamConversation, team: Team) => React.ReactNode;
}): React.ReactElement {
  return (
    <>
      {teams.map((team) => (
        <section key={team.id} className="project" aria-label={`Team ${team.name}`}>
          <h2 className={cx("project__title project__title--opens", openCard === team.id && "project__title--open")}>
            <button type="button" className="project__open" aria-label={`Card of the team ${team.name}`} aria-current={openCard === team.id ? "page" : undefined} onClick={() => onOpenCard(team.id)}>
              <span className="project__name">{team.name}</span>
              {project !== undefined ? <span className="sb-place__of">{project(team)}</span> : null}
            </button>
          </h2>
          {team.sessions.length > 0 ? (
            <ul className="sb-rows">
              {team.sessions.map((session) => (
                <li key={session.id}>{row(session, team)}</li>
              ))}
            </ul>
          ) : null}
        </section>
      ))}
    </>
  );
}
