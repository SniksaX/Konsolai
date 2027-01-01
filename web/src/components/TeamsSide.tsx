// The side of the sidebar with the teams: the project at the top, and below it
// its teams with their conversations.
import { ChevronRight, MessageSquarePlus, Pencil, Trash2 } from "lucide-react";
import * as React from "react";

import { cx } from "../format";
import { Glyph } from "../glyphs";
import { IconFolder } from "../icons";
import { NO_PLACE, foldedState, inTree, placeName, placeRows } from "../teams";
import type { Team, TeamConversation, TeamPlace } from "../teams";
import type { SharedProject } from "../shared";
import { openMenu } from "./ContextMenu";
import { Dialog } from "./Dialog";
import { MenuButton } from "./Menu";
import type { MenuThing } from "./Menu";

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
  /** Begins a conversation with this team. */
  readonly onStart?: (team: Team) => void;
  /** Asks before it deletes. */
  readonly onDelete?: (team: Team) => void;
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

/** foldKey names a team in the list of what is folded. */
export const foldKey = (team: Pick<Team, "id">): string => `team:${team.id}`;

interface GroupsProps {
  readonly teams: readonly Team[];
  readonly openCard: number | null;
  readonly onOpenCard: (id: number) => void;
  readonly onStart?: ((team: Team) => void) | undefined;
  readonly onDelete?: ((team: Team) => void) | undefined;
  /** Without it nothing folds, as in the results of a search. */
  readonly onFold?: ((key: string) => void) | undefined;
  readonly folded?: ReadonlySet<string>;
  /** Says the project of a team, in the results of a search. */
  readonly project?: ((team: Team) => string) | undefined;
  readonly isOpen?: (sessionId: string) => boolean;
  readonly row: (session: TeamConversation, team: Team) => React.ReactNode;
}

/**
 * TeamGroups are the teams, each a title that opens its card, with its conversations. The
 * teams that report to the general lead stand inside it. The title of a folded team says
 * what works or waits for the user in it.
 */
export function TeamGroups(props: GroupsProps): React.ReactElement {
  const { teams, project } = props;
  const tree = project !== undefined ? teams.map((team) => ({ team, under: [] as readonly Team[] })) : inTree(teams);
  return (
    <>
      {tree.map(({ team, under }) => (
        <TeamGroup key={team.id} {...props} team={team} under={under} />
      ))}
    </>
  );
}

function TeamGroup({ team, under, ...props }: GroupsProps & { readonly team: Team; readonly under: readonly Team[] }): React.ReactElement {
  const { openCard, onOpenCard, onStart, onDelete, onFold, folded = new Set<string>(), project, isOpen = () => false, row } = props;
  const closed = onFold !== undefined && folded.has(foldKey(team));
  const inside = [team, ...under].flatMap((one) => one.sessions);
  const hides = closed && inside.some((session) => isOpen(session.id));
  const state = closed ? foldedState([team, ...under]) : null;
  const things: readonly MenuThing[] = [
    ...(onStart !== undefined ? [{ value: "start", name: "New conversation", Icon: MessageSquarePlus }] : []),
    { value: "edit", name: "Edit", Icon: Pencil },
    ...(onDelete !== undefined ? [{ value: "delete", name: "Delete", Icon: Trash2, danger: true }] : []),
  ];
  const pick = (value: string): void => {
    if (value === "start") {
      onStart?.(team);
    } else if (value === "edit") {
      onOpenCard(team.id);
    } else {
      onDelete?.(team);
    }
  };
  const label = `Menu of the team ${team.name}`;
  return (
    <section className={cx("project", "team-group", team.general && "team-group--general")} aria-label={`Team ${team.name}`}>
      <h2
        className={cx("project__title project__title--opens", openCard === team.id && "project__title--open")}
        onContextMenu={(event: React.MouseEvent<HTMLElement>) => openMenu(event, { label, things, onPick: pick })}
      >
        {onFold !== undefined && inside.length + under.length > 0 ? (
          <button type="button" className={cx("icon-button team-group__fold", closed && "team-group__fold--folded")} aria-expanded={!closed} aria-label={`${closed ? "Expand" : "Collapse"} ${team.name}`} onClick={() => onFold(foldKey(team))}>
            <ChevronRight size={14} strokeWidth={1.7} aria-hidden="true" />
          </button>
        ) : (
          <span className="team-group__fold" />
        )}
        <button type="button" className="project__open" aria-label={`Card of the team ${team.name}`} aria-current={openCard === team.id ? "page" : undefined} onClick={() => onOpenCard(team.id)}>
          <span className="project__name">{team.name}</span>
          {project !== undefined ? <span className="sb-place__of">{project(team)}</span> : null}
        </button>
        {state !== null ? (
          <span className="project__selected-marker" title={state.label}>
            <Glyph name={state.mark} label={state.label} className={`tone--${state.tone}`} />
          </span>
        ) : hides ? (
          <span className="project__selected-marker" role="img" title="The open conversation is in it" aria-label="The open conversation is in it">
            <span className="team-group__dot" />
          </span>
        ) : null}
        <span className="team-group__dots">
          <MenuButton dots align="right" label={label} text="" value={null} choices={things} onPick={pick} />
        </span>
      </h2>
      {!closed && team.sessions.length > 0 ? (
        <ul className="sb-rows">
          {team.sessions.map((session) => (
            <li key={session.id}>{row(session, team)}</li>
          ))}
        </ul>
      ) : null}
      {!closed && under.length > 0 ? (
        <div className="team-group__under">
          {under.map((one) => (
            <TeamGroup key={one.id} {...props} team={one} under={[]} />
          ))}
        </div>
      ) : null}
    </section>
  );
}

/** DeleteTeamDialog asks before a team goes, with everything that goes with it. */
export function DeleteTeamDialog({ team, busy, onConfirm, onCancel }: { readonly team: Team; readonly busy: boolean; readonly onConfirm: () => void; readonly onCancel: () => void }): React.ReactElement {
  return (
    <Dialog
      title={`Delete the team ${team.name}?`}
      description={`${team.conversations === 0 ? "It has no conversations." : team.conversations === 1 ? "Its conversation is deleted with it." : `Its ${team.conversations} conversations are deleted with it.`} The files of your project stay as they are.`}
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="button button--ghost" onClick={onCancel}>
            Cancel
          </button>
          <button type="button" className="button button--danger" disabled={busy} aria-busy={busy} onClick={onConfirm}>
            Delete
          </button>
        </>
      }
    />
  );
}
