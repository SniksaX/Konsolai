// The card of a team: who is in it, on which model, with which tools, and its
// limits. Nothing counts before Save, also in a card that is saved already.
import * as React from "react";

import "../styles/teams.css";
import { ApiError, describeApiError } from "../api";
import type { WebClient } from "../api";
import { ENTRY_PREFIX, modelChoices } from "../composer";
import { EFFORT_PRESETS, effortLabel, effortNote, readEffort } from "../effort";
import { cx, shortModel } from "../format";
import { IconClose } from "../icons";
import { ACCESS, NAME_MAX, NEEDS_FOLDER, NO_PLACE, WORDS_MAX, cardGap, cardHosts, cardSaves, changesFiles, dollars, keepTeamEdit, mayStart, placeName, readTeam, readTeamEdit, sameCard, sentence, serverNote, teamsAt, withWorker } from "../teams";
import type { Access, CardLead, CardWorker, KeptStorage, Team, TeamCard, TeamPlace, TeamsState } from "../teams";
import { newName, readSharedProject } from "../shared";
import type { SharedProject } from "../shared";
import type { ModelInfo } from "../types";
import { useEscape } from "../useEscape";
import { Dialog } from "./Dialog";
import { MenuButton, MenuCheck } from "./Menu";
import { MissingLine } from "./TeamNew";
import { homePath } from "../workspace";

export type TeamsClient = Pick<WebClient, "createTeam" | "changeTeam" | "deleteTeam" | "copyTeam" | "createProject">;

/** A card that is not saved yet. */
export interface CardDraft {
  readonly card: TeamCard;
  readonly general: boolean;
  /** Why the model made no card. */
  readonly why: string;
}

export interface TeamCardPageProps {
  readonly client: TeamsClient;
  readonly state: TeamsState;
  readonly projects: readonly SharedProject[];
  readonly models: readonly ModelInfo[];
  /** The project of the card, 0 for "No project". */
  readonly place: number;
  /** The home folder, so that a path is short. */
  readonly home?: string;
  /** null: draft is a new one. */
  readonly team: Team | null;
  readonly draft: CardDraft | null;
  readonly sidebarOpen: boolean;
  /** note: what did not work after the team was made, or "". */
  readonly onSaved: (team: Team, note: string) => void;
  /** Each change of a card that is not saved yet. */
  readonly onDraft?: ((card: TeamCard) => void) | undefined;
  readonly onChanged: () => void;
  /** The card was closed with changes that are not saved. They stay for the tab. why: what the server said, or "". */
  readonly onLost: (team: Team, why: string) => void;
  readonly onDeleted: (team: Team, conversations: number) => void;
  readonly onCopied: (team: Team) => void;
  /** The card stands in this project now. */
  readonly onPlace: (place: TeamPlace) => void;
  /** A project was made for a folder that the user chose. */
  readonly onProjects: () => void;
  /** Keeps the changes of a card that are not saved, for this tab. */
  readonly storage?: KeptStorage;
  /** Lets the user choose a folder on this machine. */
  readonly onPickFolder: (pick: (path: string) => void) => void;
  readonly onStart: (team: Team) => void;
  /** Opens the settings where the user says who can write what a server shows. */
  readonly onOpenServers: () => void;
  readonly onClose: () => void;
}

const ELSEWHERE = "The card was changed somewhere else meanwhile. Save puts yours in its place, Discard shows that one.";
const NO_TURNS: ReadonlyMap<number, boolean> = new Map();
const MONEY = [0.25, 0.5, 1, 2, 3, 5, 8, 10, 15, 20, 30, 50, 100, 200, 500, 1000];

function reason(error: unknown): string {
  // The server says these in whole sentences.
  return error instanceof ApiError && error.status >= 400 && error.status < 500 ? sentence(error.message.replace(/^team card: /, "")) : describeApiError(error);
}

/** projectWith gives the project of a folder, and makes one when there is none. */
async function projectWith(client: TeamsClient, folder: string, projects: readonly SharedProject[]): Promise<number> {
  const there = projects.find((project) => project.folder === folder);
  if (there !== undefined) {
    return there.id;
  }
  const taken = projects.map((project) => project.name);
  for (;;) {
    const name = newName(folder, taken);
    try {
      const made = readSharedProject(await client.createProject?.({ name, folder }));
      if (made === null) {
        throw new Error("The answer of the server could not be read.");
      }
      return made.id;
    } catch (error) {
      // Another page can have taken the name.
      if (!(error instanceof ApiError && error.status === 409 && /name/.test(error.message)) || taken.length > 1000) {
        throw error;
      }
      taken.push(name);
    }
  }
}

/** Stepper is a number with a button on each side. */
function Stepper({ name, text, less, more }: { readonly name: string; readonly text: string; readonly less: (() => void) | null; readonly more: (() => void) | null }): React.ReactElement {
  return (
    <div className="team-step" role="group" aria-label={name}>
      <div className="team-step__name">{name}</div>
      <div className="team-step__row">
        <button type="button" className="team-step__button" aria-label={`Less, ${name}`} aria-disabled={less === null} onClick={() => less?.()}>
          {"\u2212"}
        </button>
        <span className="team-step__value" aria-live="polite">
          {text}
        </span>
        <button type="button" className="team-step__button" aria-label={`More, ${name}`} aria-disabled={more === null} onClick={() => more?.()}>
          +
        </button>
      </div>
    </div>
  );
}

/** Member is one row: the name, the job, the model and what it may do. */
function Member({
  member,
  title,
  models,
  job,
  lead = false,
  children,
  end,
  onType,
  onPick,
}: {
  readonly member: CardLead;
  readonly title: string;
  readonly models: readonly ModelInfo[];
  /** What stands in the field without a job. */
  readonly job: string;
  /** Without an own name it is called "Lead". */
  readonly lead?: boolean;
  readonly children?: React.ReactNode;
  readonly end?: React.ReactNode;
  readonly onType: (change: Partial<CardLead>) => void;
  readonly onPick: (change: Partial<CardLead>) => void;
}): React.ReactElement {
  const choices = modelChoices(models)
    .filter((choice) => choice.value.startsWith(ENTRY_PREFIX))
    .map((choice) => ({ ...choice, value: choice.value.slice(ENTRY_PREFIX.length) }));
  const chosen = choices.find((choice) => choice.value === member.model);
  const effort = readEffort(member.effort);
  return (
    <div className="team-member" role="group" aria-label={title}>
      <div className="team-member__who">
        <label>
          <span className="sr-only">Name</span>
          <input className={cx("team-field team-member__name", lead && "team-member__name--lead")} type="text" autoComplete="off" maxLength={NAME_MAX} placeholder={title} value={member.title} onChange={(event: React.ChangeEvent<HTMLInputElement>) => onType({ title: event.target.value })} />
        </label>
        <label>
          <span className="sr-only">Job of {title}</span>
          {/* It grows with its words. A job is one line of the card, so Enter adds nothing. */}
          <textarea className="team-field team-member__job" rows={1} autoComplete="off" placeholder={job} value={member.role} onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => onType({ role: event.target.value.replace(/\s*\n\s*/g, " ") })} />
        </label>
      </div>
      <div className="team-member__menus">
        <span className="team-member__model">
          <MenuButton
            label={`Model of ${title}`}
            text={chosen?.name ?? (member.model.length > 0 ? shortModel(member.model) : "Choose a model")}
            full={chosen?.full ?? chosen?.name ?? (member.model.length > 0 ? member.model : undefined)}
            warn={chosen === undefined}
            detail={chosen === undefined && member.model.length > 0 ? "not in the settings" : ""}
            value={chosen === undefined ? null : member.model}
            choices={choices}
            onPick={(model) => onPick({ model })}
          />
        </span>
        <span className="team-member__effort">
          <MenuButton label={`Effort of ${title}`} text={effortLabel(effort)} value={effort} choices={EFFORT_PRESETS.map((preset) => ({ value: preset, name: effortLabel(preset), note: effortNote(preset) }))} onPick={(next) => onPick({ effort: next })} />
        </span>
        {children}
        <span className="team-member__end">{end}</span>
      </div>
    </div>
  );
}

export function TeamCardPage(props: TeamCardPageProps): React.ReactElement {
  const { client, state, projects, models, team, draft, onOpenServers } = props;
  const latest = React.useRef(props);
  latest.current = props;
  const general = team?.general ?? draft?.general ?? false;
  const [edit] = React.useState(() => (team === null ? null : readTeamEdit(props.storage ?? null, team.id)));
  // The project that was chosen for a saved team, until the server has it.
  const [moved, setMoved] = React.useState(edit?.moved ?? null);
  const place = team === null ? props.place : (moved?.id ?? props.place);
  const folder = projects.find((project) => project.id === place)?.folder ?? moved?.folder ?? "";
  const paper = place === NO_PLACE || folder.length === 0;
  const started = (team?.conversations ?? 0) > 0;
  const [choosing, setChoosing] = React.useState(false);
  // The worker that shall change files as soon as there is a folder.
  const wants = React.useRef<{ readonly row: number; readonly may: Access } | null>(null);
  const others = teamsAt(state.teams, place).filter((one) => !one.general);
  const hasLead = state.teams.some((one) => one.general && (one.projectId ?? NO_PLACE) === place);

  const [card, setCard] = React.useState<TeamCard>(edit?.card ?? team?.card ?? (draft as CardDraft).card);
  const [reports, setReports] = React.useState(edit?.reports ?? team?.toGeneral ?? hasLead);
  // The teams that the user put under this general lead, or took out.
  const [turned, setTurned] = React.useState<ReadonlyMap<number, boolean>>(edit?.turned ?? NO_TURNS);
  const isUnder = (one: Team): boolean => turned.get(one.id) ?? (team === null || one.toGeneral);
  const [note, setNote] = React.useState(edit !== null && team !== null && !sameCard(edit.base, team.card) ? ELSEWHERE : sentence(draft?.why ?? ""));
  const [busy, setBusy] = React.useState(false);
  const [done, setDone] = React.useState(false);
  const [asksDelete, setAsksDelete] = React.useState(false);
  const typed = React.useRef(card);
  // What the server has, and the time it says with that.
  const [base, setBase] = React.useState({ card: team?.card ?? card, reports: team?.toGeneral ?? false, place: props.place, at: team?.updatedAt ?? "" });
  const saved = React.useRef(base);
  saved.current = base;
  const turns = general ? others.filter((one) => isUnder(one) !== one.toGeneral) : [];
  const dirty = team !== null && (!sameCard(card, base.card) || (!general && reports !== base.reports) || place !== base.place || turns.length > 0);
  const unsaved = React.useRef(dirty);
  unsaved.current = dirty;
  const queue = React.useRef<Promise<void>>(Promise.resolve());
  const waits = React.useRef(0);
  // The server refused a change, because the card is another one now.
  const refused = React.useRef(false);
  const closed = React.useRef(false);
  const say = (text: string): void => {
    if (closed.current && latest.current.team !== null) {
      latest.current.onLost(latest.current.team, text);
    } else {
      setNote(text);
    }
  };
  const hostsBefore = React.useRef(cardHosts(card, state.hosts));

  const inTurn = (work: () => Promise<void>): Promise<void> => {
    waits.current += 1;
    queue.current = queue.current
      .then(work)
      .catch((error: unknown) => say(reason(error)))
      .finally(() => {
        waits.current -= 1;
      });
    cardSaves(queue.current);
    return queue.current;
  };
  const show = (next: TeamCard): void => {
    typed.current = next;
    setCard(next);
    setDone(false);
    if (latest.current.team === null) {
      latest.current.onDraft?.(next);
    }
  };
  /** change sends one change of this team. */
  const change = async (what: { readonly card?: TeamCard; readonly to_general?: boolean; readonly project_id?: number }): Promise<Team> => {
    const id = latest.current.team?.id ?? 0;
    try {
      const next = readTeam(await client.changeTeam?.(id, { updated_at: saved.current.at, ...what }));
      if (next === null) {
        throw new Error("The answer of the server could not be read.");
      }
      return next;
    } catch (error) {
      // The newest card comes with the list; see the effect below.
      refused.current = error instanceof ApiError && error.code === "changed";
      throw error;
    } finally {
      latest.current.onChanged();
    }
  };
  /** turn tells the other teams whether they report to this lead, and gives those that could not be changed. */
  const turn = async (all: readonly Team[], to: (one: Team) => boolean): Promise<readonly string[]> => {
    const missed: string[] = [];
    for (const one of all) {
      try {
        await client.changeTeam?.(one.id, { updated_at: one.updatedAt, to_general: to(one) });
      } catch {
        missed.push(one.name);
      }
    }
    return missed;
  };
  const save = (): void => {
    if (team === null || busy || !dirty) {
      return;
    }
    const sent = typed.current;
    const gap = cardGap(sent, general, paper);
    if (gap.length > 0) {
      setNote(gap);
      return;
    }
    const what = {
      ...(sameCard(sent, base.card) ? {} : { card: sent }),
      ...(general || reports === base.reports ? {} : { to_general: reports }),
      ...(place === base.place ? {} : { project_id: place }),
    };
    setBusy(true);
    void inTurn(async () => {
      try {
        if (Object.keys(what).length > 0) {
          const next = await change(what);
          // The server gives the short names. What was typed since stays.
          const since = typed.current;
          show(since === sent ? next.card : since.workers.length === next.card.workers.length ? { ...since, workers: since.workers.map((worker, index) => ({ ...worker, name: next.card.workers[index]?.name ?? "" })) } : since);
          setBase({ card: next.card, reports: next.toGeneral, place: next.projectId ?? NO_PLACE, at: next.updatedAt });
          if (what.project_id !== undefined) {
            latest.current.onPlace(next.projectId ?? NO_PLACE);
          }
        }
        const missed = await turn(turns, isUnder);
        if (turns.length > 0) {
          latest.current.onChanged();
        }
        if (missed.length > 0) {
          say(`${missed.join(" and ")} could not be changed. Look at its card who reports to it.`);
        } else {
          setNote("");
          setDone(typed.current === sent || sameCard(typed.current, sent));
        }
        if (closed.current) {
          keepTeamEdit(latest.current.storage ?? null, team.id, null);
        }
      } finally {
        setBusy(false);
      }
    });
  };
  const discard = (): void => {
    wants.current = null;
    show(base.card);
    setReports(base.reports);
    setMoved(null);
    setTurned(NO_TURNS);
    setNote("");
  };
  React.useEffect(() => {
    if (team !== null) {
      keepTeamEdit(latest.current.storage ?? null, team.id, dirty ? { base: base.card, card, reports, moved, turned } : null);
    }
  }, [team?.id, dirty, base, card, reports, moved, turned]);
  React.useEffect(() => {
    // The tab keeps the changes over a reload, and not when it is closed.
    const asks = (event: BeforeUnloadEvent): void => {
      if (unsaved.current) {
        event.preventDefault();
      }
    };
    closed.current = false;
    window.addEventListener("beforeunload", asks);
    return () => {
      window.removeEventListener("beforeunload", asks);
      closed.current = true;
      if (unsaved.current && waits.current === 0 && latest.current.team !== null) {
        latest.current.onLost(latest.current.team, "");
      }
    };
  }, []);
  React.useEffect(() => {
    if (moved !== null && moved.id === props.place) {
      setMoved(null);
    }
  }, [moved, props.place]);
  React.useEffect(() => {
    if (team === null || team.updatedAt === saved.current.at || waits.current > 0) {
      return;
    }
    const before = saved.current;
    setBase({ card: team.card, reports: team.toGeneral, place: team.projectId ?? NO_PLACE, at: team.updatedAt });
    if (sameCard(typed.current, before.card)) {
      show(team.card);
    } else if (refused.current || !sameCard(team.card, before.card)) {
      setNote(ELSEWHERE);
    }
    setReports((now) => (now === before.reports ? team.toGeneral : now));
    refused.current = false;
  }, [team]);
  useEscape(props.onClose, props.sidebarOpen);

  const lead = (part: Partial<CardLead>): TeamCard => ({ ...typed.current, lead: { ...typed.current.lead, ...part } });
  const worker = (at: number, part: Partial<CardWorker>): TeamCard => ({ ...typed.current, workers: typed.current.workers.map((one, index) => (index === at ? { ...one, ...part } : one)) });
  const setMay = (at: number, may: Access): void => {
    const before = typed.current.workers[at];
    if (before === undefined) {
      return;
    }
    // A server that this access cannot have goes away with it.
    const mcp = before.mcp.filter((name) => state.servers.some((server) => server.name === name && !serverNote(server, may).blocked));
    show(worker(at, { may, mcp }));
    const lost = before.mcp.filter((name) => !mcp.includes(name));
    if (lost.length > 0) {
      setNote(`${before.title} cannot have ${lost.join(" and ")} any more.`);
    }
  };
  const setLimit = (part: Partial<TeamCard["limits"]>): void => show({ ...typed.current, limits: { ...typed.current.limits, ...part } });

  /** settle puts the team into a project, with what a worker waited for. */
  const settle = (to: TeamPlace, its: string): void => {
    const at = wants.current;
    wants.current = null;
    if (at !== null && its.length > 0) {
      show(worker(at.row, { may: at.may }));
    }
    setNote("");
    setDone(false);
    if (latest.current.team === null) {
      latest.current.onPlace(to);
    } else {
      setMoved(to === latest.current.place ? null : { id: to, folder: its });
    }
  };
  const choose = (to: TeamPlace): void => settle(to, projects.find((project) => project.id === to)?.folder ?? "");
  const chooseFolder = (path: string): void => {
    void inTurn(async () => {
      const id = await projectWith(client, path, latest.current.projects);
      latest.current.onProjects();
      settle(id, path);
    });
  };

  const create = (): void => {
    const gap = cardGap(typed.current, general, paper);
    if (gap === NEEDS_FOLDER) {
      setNote("");
      setChoosing(true);
      return;
    }
    if (gap.length > 0 || client.createTeam === undefined || busy) {
      setNote(gap);
      return;
    }
    setBusy(true);
    void inTurn(async () => {
      try {
        const made = readTeam(await client.createTeam?.({ project_id: place, general, to_general: !general && reports, card: typed.current }));
        if (made === null) {
          throw new Error("The answer of the server could not be read.");
        }
        // The general lead is there now, also when one of the teams could not be changed.
        const missed = await turn(turns, isUnder);
        latest.current.onSaved(made, missed.length === 0 ? "" : `The general lead is saved, but ${missed.join(" and ")} could not be changed. Look at its card who reports to it.`);
      } finally {
        setBusy(false);
      }
    });
  };
  const setUnderLead = (one: Team, to: boolean): void => {
    setDone(false);
    setTurned((now) => new Map(now).set(one.id, to));
  };
  const copy = (to: number): void => {
    if (team !== null) {
      void inTurn(async () => {
        const made = readTeam(await client.copyTeam?.(team.id, to === NO_PLACE ? null : to));
        if (made !== null) {
          latest.current.onCopied(made);
        }
      });
    }
  };
  const remove = (): void => {
    if (team === null) {
      return;
    }
    setBusy(true);
    void inTurn(async () => {
      try {
        await client.deleteTeam?.(team.id);
        unsaved.current = false;
        keepTeamEdit(latest.current.storage ?? null, team.id, null);
        latest.current.onDeleted(team, team.conversations);
      } finally {
        setBusy(false);
        setAsksDelete(false);
      }
    });
  };

  const seeing = { ...card, workers: card.workers.filter((one) => one.may !== "web") };
  const hosts = cardHosts(seeing, state.hosts);
  const fresh = team === null ? [] : cardHosts(card, state.hosts).filter((host) => !hostsBefore.current.includes(host));
  const goes = general ? "The reports go" : paper ? "Your words go" : "Your project goes";
  const status = [
    hosts.length > 0 ? `${goes} to ${hosts.join(" and ")}.` : general ? "The reports stay on your own models." : paper ? "Your words stay on your own models." : "Your project stays on your own models.",
    fresh.length > 0 ? `New for this team: ${fresh.join(" and ")}.` : "",
    card.workers.some((one) => one.mcp.length > 0) ? "Sending something out with a tool asks you first." : "",
  ]
    .filter((line) => line.length > 0)
    .join(" ");
  const money = (to: 1 | -1): (() => void) | null => {
    const now = card.limits.money;
    const next = to > 0 ? MONEY.find((amount) => amount > now) : MONEY.filter((amount) => amount < now).at(-1);
    return next === undefined ? null : () => setLimit({ money: next });
  };
  const all = card.limits.all_teams ?? 0;
  const forAll = (to: 1 | -1): (() => void) | null => {
    const next = to > 0 ? MONEY.find((amount) => amount > all) : MONEY.filter((amount) => amount < all).at(-1);
    return next === undefined ? null : () => setLimit({ all_teams: next });
  };
  const number = (key: "workers" | "tries", low: number, high: number, to: 1 | -1): (() => void) | null => {
    const next = card.limits[key] + to;
    return next < low || next > high ? null : () => setLimit({ [key]: next });
  };
  const shownTeams = others.filter(isUnder);
  const outside = others.filter((one) => !shownTeams.includes(one));
  const full = card.workers.length >= state.maxWorkers;
  const firstModel = card.lead.model;
  const gapOfFolder = !general && paper && card.workers.some((one) => changesFiles(one.may));
  return (
    <div className="team-page">
      <section className="team-card" aria-label="Team card">
        <div className="team-card__head">
          <div className="team-card__what">
            <label>
              <span className="sr-only">Name of the team</span>
              <input
                className="team-field team-card__name"
                type="text"
                autoComplete="off"
                maxLength={NAME_MAX}
                placeholder="Name of the team"
                autoFocus={team === null}
                value={card.title}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => show({ ...typed.current, title: event.target.value })}
              />
            </label>
            <label>
              <span className="sr-only">Goal</span>
              <textarea className="team-field team-card__goal" rows={2} placeholder={general ? "What should it tell you?" : "What is done when the team is done?"} value={card.goal} onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => show({ ...typed.current, goal: event.target.value })} />
            </label>
            {general ? null : (
              <label className="team-card__words">
                <span className="team-card__label">Your words, only for the lead</span>
                <textarea className="team-field team-card__goal" rows={2} maxLength={WORDS_MAX} placeholder="What you want, in your own words" value={card.words} onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => show({ ...typed.current, words: event.target.value })} />
              </label>
            )}
          </div>
          {team !== null ? (
            <button
              type="button"
              className="button button--primary"
              disabled={dirty || (state.why.length > 0 && !general)}
              title={dirty ? "Save or discard the changes first" : undefined}
              onClick={() => props.onStart(team)}
            >
              New conversation
            </button>
          ) : (
            <button type="button" className="button button--primary" disabled={busy} aria-busy={busy} onClick={create}>
              {general ? "Save the general lead" : "Save the team"}
            </button>
          )}
        </div>
        {general ? null : (
          <div className="team-card__project">
            <span className="team-card__label">Project</span>
            {started ? (
              <span className="team-card__you">{placeName(place, projects)}</span>
            ) : (
              <MenuButton
                label="Project"
                text={placeName(place, projects)}
                accent={gapOfFolder}
                value={String(place)}
                choices={[...projects.map((project) => ({ value: String(project.id), name: project.name, note: project.folder.length > 0 ? homePath(project.folder, props.home ?? "") : "No folder, so only words" })), { value: String(NO_PLACE), name: "No project", note: "Only words, no files" }]}
                open={choosing}
                onOpenChange={(open) => {
                  if (open) {
                    wants.current = null;
                  }
                  setChoosing(open);
                }}
                onPick={(to) => choose(Number(to))}
              >
                <button
                  type="button"
                  role="menuitem"
                  tabIndex={-1}
                  className="menu__item menu__item--plain"
                  onClick={() => {
                    setChoosing(false);
                    props.onPickFolder(chooseFolder);
                  }}
                >
                  <span className="menu__words">
                    <span className="menu__name">New project</span> <span className="menu__note">Choose a folder on this machine</span>
                  </span>
                </button>
              </MenuButton>
            )}
            {folder.length > 0 ? (
              <span className="team-card__path" title={folder}>
                {homePath(folder, props.home ?? "")}
              </span>
            ) : null}
            {gapOfFolder ? (
              <span className="team-card__needs" role="status">
                {NEEDS_FOLDER}
              </span>
            ) : null}
          </div>
        )}
        <MissingLine why={general ? "" : state.why} fix={state.fix} />
        {note.length > 0 ? (
          <p className="team-card__note" role="alert">
            {note}
          </p>
        ) : null}
        <div>
          <Member
            member={card.lead}
            title="Lead"
            lead
            models={models}
            job={general ? "Reads the reports, talks to you" : "Agrees the plan with the workers, joins the work"}
            onType={(part) => show(lead(part))}
            onPick={(part) => show(lead(part))}
          >
            <span className="team-member__may team-member__said">{general ? "" : "Joins the work"}</span>
            <span className="team-member__tools team-member__said">{general || !card.workers.some((one) => one.mcp.length > 0) ? "" : "All tools below that show your own things"}</span>
          </Member>
          {general
            ? shownTeams.map((one) => (
                <div key={one.id} className="team-under">
                  <div>
                    <div className="team-under__name">{one.name}</div>
                    <div className="team-under__goal">{one.card.goal}</div>
                  </div>
                  <span className="team-under__many">
                    Lead and {one.card.workers.length} {one.card.workers.length === 1 ? "worker" : "workers"}
                  </span>
                  <button type="button" className="icon-button team-remove" aria-label={`Take ${one.name} out`} title={`Take ${one.name} out`} onClick={() => setUnderLead(one, false)}>
                    <IconClose size={12} />
                  </button>
                </div>
              ))
            : card.workers.map((one, at) => {
                const title = one.title.trim() || `Worker ${at + 1}`;
                const has = one.mcp.length;
                return (
                  <Member
                    key={at}
                    member={one}
                    title={title}
                    models={models}
                    job="What is its job?"
                    onType={(part) => show(worker(at, part))}
                    onPick={(part) => show(worker(at, part))}
                    end={
                      <button type="button" className="icon-button team-remove" aria-label={`Remove ${title}`} title={`Remove ${title}`} onClick={() => show({ ...typed.current, workers: typed.current.workers.filter((_, index) => index !== at) })}>
                        <IconClose size={12} />
                      </button>
                    }
                  >
                    <span className="team-member__may">
                      <MenuButton
                        label={`What ${title} may do`}
                        text={ACCESS.find((access) => access.value === one.may)?.name ?? ""}
                        value={one.may}
                        choices={ACCESS.map((access) => (changesFiles(access.value) && paper && !changesFiles(one.may) ? (started ? { ...access, note: "This team has no folder. Copy it to a project first", disabled: true } : { ...access, note: "Choose a project with a folder first", quiet: true }) : paper && access.value === "reads" ? { ...access, note: "Writes notes for the team" } : access))}
                        onPick={(may) => {
                          if (changesFiles(may) && paper) {
                            wants.current = { row: at, may };
                            setChoosing(true);
                          } else {
                            setMay(at, may);
                          }
                        }}
                      />
                    </span>
                    <span className="team-member__tools">
                      <MenuButton
                        label={`MCP servers of ${title}`}
                        text={has === 0 ? "No servers" : has === 1 ? (one.mcp[0] ?? "") : `${has} servers`}
                        value={null}
                        choices={[]}
                        align="right"
                        onPick={() => undefined}
                      >
                        {[...state.servers, ...one.mcp.filter((name) => !state.servers.some((server) => server.name === name)).map((name) => ({ name, on: false, strangers: true }))].map((server) => {
                          const said = serverNote(server, one.may);
                          const on = one.mcp.includes(server.name);
                          return (
                            <MenuCheck
                              key={server.name}
                              name={server.name}
                              note={said.note}
                              on={on}
                              disabled={said.blocked && !on}
                              onChange={(next) => show(worker(at, { mcp: next ? [...one.mcp, server.name] : one.mcp.filter((name) => name !== server.name) }))}
                            />
                          );
                        })}
                        {state.servers.length === 0 ? <p className="team-menu__none">There are no MCP servers in the settings yet.</p> : null}
                        <button type="button" role="menuitem" tabIndex={-1} className="menu__item menu__item--plain" onClick={onOpenServers}>
                          <span className="menu__words">
                            <span className="menu__name">Open the servers in the settings</span> <span className="menu__note">Say there who can write what a server shows</span>
                          </span>
                        </button>
                      </MenuButton>
                    </span>
                  </Member>
                );
              })}
          <div className="team-card__below">
            {general ? (
              outside.length > 0 ? (
                <MenuButton label="Teams that do not report" text="Add a team" value={null} choices={outside.map((one) => ({ value: String(one.id), name: one.name, note: one.card.goal }))} onPick={(id) => outside.filter((one) => String(one.id) === id).forEach((one) => setUnderLead(one, true))} />
              ) : null
            ) : (
              <button
                type="button"
                className="button button--ghost"
                disabled={full}
                onClick={() => show(withWorker(typed.current, state.maxWorkers, firstModel))}
              >
                {full ? `A team has up to ${state.maxWorkers} workers` : "Add a worker"}
              </button>
            )}
            <p className="team-card__status" role="status">
              {general ? `It gets the reports of these teams, never the code. ${status}` : status}
            </p>
          </div>
        </div>
        <div className="team-card__limits">
          <Stepper name={general ? "Money for one answer" : "Money for one run"} text={dollars(card.limits.money)} less={money(-1)} more={money(1)} />
          {general ? (
            card.starts === true ? <Stepper name="Money for all teams" text={dollars(all)} less={forAll(-1)} more={forAll(1)} /> : null
          ) : (
            <>
              <Stepper name="Workers at most" text={String(card.limits.workers)} less={number("workers", Math.max(1, card.workers.length), state.maxWorkers, -1)} more={number("workers", 1, state.maxWorkers, 1)} />
              <Stepper name="Failed tries before it stops" text={String(card.limits.tries)} less={number("tries", 1, 10, -1)} more={number("tries", 1, 10, 1)} />
            </>
          )}
        </div>
        {general ? (
          <button type="button" role="switch" className="team-switch" aria-checked={card.starts === true} onClick={() => show(mayStart(typed.current, typed.current.starts !== true))}>
            <span>
              <span className="team-switch__name">May start teams</span>
              <span className="team-switch__note">It shows you a plan and asks once. Each team still asks you about its files.</span>
            </span>
            <span className={cx("menu__switch", card.starts === true && "menu__switch--on")} aria-hidden="true" />
          </button>
        ) : (
          <button type="button" role="switch" className="team-switch" aria-checked={!card.fixed} onClick={() => show({ ...typed.current, fixed: !typed.current.fixed })}>
            <span>
              <span className="team-switch__name">The lead may change the team</span>
              <span className="team-switch__note">Only inside your limits. A new provider, more access or more money asks you.</span>
            </span>
            <span className={cx("menu__switch", !card.fixed && "menu__switch--on")} aria-hidden="true" />
          </button>
        )}
        <div className="team-card__foot">
          <span className="team-card__label">Reports to</span>
          {general ? (
            <span className="team-card__you">You</span>
          ) : (
            <MenuButton
              label="Reports to"
              text={reports ? "General lead" : "You"}
              value={reports ? "general" : "you"}
              choices={[
                { value: "you", name: "You", note: "The report stands in the conversation" },
                { value: "general", name: "General lead", note: hasLead ? "It reads the reports too, and compares them" : "This project has none yet" },
              ]}
              onPick={(to) => {
                setDone(false);
                setReports(to === "general");
              }}
            />
          )}
          {team !== null ? (
            <span className="team-card__more">
              {general ? null : (
                <MenuButton
                  label="Copy the card"
                  text="Copy to another project"
                  value={null}
                  align="right"
                  choices={[...projects.map((project) => project.id), NO_PLACE].filter((to) => to !== place).map((to) => ({ value: String(to), name: placeName(to, projects), note: "The card only, no conversation" }))}
                  onPick={(to) => copy(Number(to))}
                />
              )}
              <button type="button" className="button button--ghost" onClick={() => setAsksDelete(true)}>
                Delete team
              </button>
            </span>
          ) : null}
        </div>
        {dirty || done ? (
          <div className="team-card__save">
            <p role="status">{dirty ? "Not saved yet." : "Saved. It counts from your next message to the team on."}</p>
            {dirty ? (
              <>
                <button type="button" className="button button--ghost" disabled={busy} onClick={discard}>
                  Discard
                </button>
                <button type="button" className="button button--primary" disabled={busy} aria-busy={busy} onClick={save}>
                  {busy ? "Saving\u2026" : "Save"}
                </button>
              </>
            ) : null}
          </div>
        ) : null}
      </section>
      {asksDelete && team !== null ? (
        <Dialog
          title={`Delete the team ${team.name}?`}
          description={`${team.conversations === 0 ? "It has no conversations." : team.conversations === 1 ? "Its conversation is deleted with it." : `Its ${team.conversations} conversations are deleted with it.`} The files of your project stay as they are.`}
          onClose={() => setAsksDelete(false)}
          footer={
            <>
              <button type="button" className="button button--ghost" onClick={() => setAsksDelete(false)}>
                Cancel
              </button>
              <button type="button" className="button button--danger" disabled={busy} aria-busy={busy} onClick={remove}>
                Delete
              </button>
            </>
          }
        />
      ) : null}
    </div>
  );
}
