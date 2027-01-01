// The card of a team: who is in it, on which model, with which tools, and its
// limits. A saved card has no Save button: every change saves by itself.
import * as React from "react";

import "../styles/teams.css";
import { ApiError, describeApiError } from "../api";
import type { WebClient } from "../api";
import { ENTRY_PREFIX, modelChoices } from "../composer";
import { EFFORT_PRESETS, effortLabel, effortNote, readEffort } from "../effort";
import { cx, shortModel } from "../format";
import { IconClose } from "../icons";
import { ACCESS, NAME_MAX, NEEDS_FOLDER, NO_PLACE, WORDS_MAX, cardGap, cardHosts, cardSaves, changesFiles, dollars, mayStart, placeName, readTeam, sentence, serverNote, teamsAt, withWorker } from "../teams";
import type { Access, CardLead, CardWorker, Team, TeamCard, TeamPlace, TeamsState } from "../teams";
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
  /** The last change was not saved, and the card is closed already. */
  readonly onLost: (team: Team, why: string) => void;
  readonly onDeleted: (team: Team, conversations: number) => void;
  readonly onCopied: (team: Team) => void;
  /** The card stands in this project now. */
  readonly onPlace: (place: TeamPlace) => void;
  /** Lets the user choose a folder on this machine. */
  readonly onPickFolder: (pick: (path: string) => void) => void;
  readonly onStart: (team: Team) => void;
  /** Opens the settings where the user says who can write what a server shows. */
  readonly onOpenServers: () => void;
  readonly onClose: () => void;
}

const PAUSE_MS = 600;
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
  const { client, state, projects, models, place, team, draft, onOpenServers } = props;
  const latest = React.useRef(props);
  latest.current = props;
  const general = team?.general ?? draft?.general ?? false;
  const folder = projects.find((project) => project.id === place)?.folder ?? "";
  const paper = place === NO_PLACE || folder.length === 0;
  const started = (team?.conversations ?? 0) > 0;
  const [choosing, setChoosing] = React.useState(false);
  // The worker that shall change files as soon as there is a folder.
  const wants = React.useRef<{ readonly row: number; readonly may: Access } | null>(null);
  const others = teamsAt(state.teams, place).filter((one) => !one.general);
  const hasLead = state.teams.some((one) => one.general && (one.projectId ?? NO_PLACE) === place);

  const [card, setCard] = React.useState<TeamCard>(team?.card ?? (draft as CardDraft).card);
  const [reports, setReports] = React.useState(team?.toGeneral ?? hasLead);
  // The teams that a new general lead is over.
  const [under, setUnder] = React.useState<ReadonlySet<number>>(() => new Set(others.map((one) => one.id)));
  const [note, setNote] = React.useState(sentence(draft?.why ?? ""));
  // What a change took away. It stands there until the next change is saved.
  const told = React.useRef("");
  const [busy, setBusy] = React.useState(false);
  const [asksDelete, setAsksDelete] = React.useState(false);
  const typed = React.useRef(card);
  // The card as the server has it, and the time it says with that.
  const saved = React.useRef({ card, at: team?.updatedAt ?? "" });
  const timer = React.useRef(0);
  const queue = React.useRef<Promise<void>>(Promise.resolve());
  const waits = React.useRef(0);
  const gone = React.useRef(false);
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
    if (latest.current.team === null) {
      latest.current.onDraft?.(next);
    }
  };
  const take = (next: Team): void => {
    saved.current = { card: next.card, at: next.updatedAt };
    setReports(next.toGeneral);
    show(next.card);
  };
  /** caughtUp takes over what the server made of a card that was sent. What was typed since stays. */
  const caughtUp = (sent: TeamCard, next: Team): void => {
    // The server gives the short names.
    const named = typed.current.workers.length === next.card.workers.length ? { ...typed.current, workers: typed.current.workers.map((worker, index) => ({ ...worker, name: next.card.workers[index]?.name ?? "" })) } : typed.current;
    const same = typed.current === sent;
    show(named);
    saved.current = { card: same ? named : next.card, at: next.updatedAt };
  };
  /** change sends one change; the card of somebody else wins over it. */
  const change = async (what: { readonly card?: TeamCard; readonly to_general?: boolean; readonly project_id?: number }, last = false): Promise<Team | null> => {
    const id = latest.current.team?.id;
    if (id === undefined || client.changeTeam === undefined || gone.current) {
      return null;
    }
    try {
      const next = readTeam(await client.changeTeam(id, { updated_at: saved.current.at, ...what }, last));
      latest.current.onChanged();
      return next;
    } catch (error) {
      if (error instanceof ApiError && error.code === "changed") {
        // The newest card comes with the list; see the effect below.
        saved.current = { ...saved.current, at: "" };
        latest.current.onChanged();
      }
      throw error;
    }
  };
  const save = (last = false): void => {
    window.clearTimeout(timer.current);
    if (latest.current.team === null || typed.current === saved.current.card) {
      return;
    }
    void inTurn(async () => {
      const now = typed.current;
      if (now === saved.current.card) {
        return;
      }
      const gap = cardGap(now, general, paper);
      if (gap.length > 0) {
        say(closed.current ? gap : `${gap} It is not saved yet.`);
        return;
      }
      const next = await change({ card: now }, last);
      if (next === null) {
        return;
      }
      setNote(told.current);
      told.current = "";
      caughtUp(now, next);
    });
  };
  const type = (next: TeamCard): void => {
    show(next);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => save(), PAUSE_MS);
  };
  const pick = (next: TeamCard): void => {
    show(next);
    save();
  };
  const saveRef = React.useRef(save);
  saveRef.current = save;
  React.useEffect(() => {
    const now = (): void => saveRef.current(true);
    closed.current = false;
    window.addEventListener("pagehide", now);
    return () => {
      window.removeEventListener("pagehide", now);
      closed.current = true;
      now();
    };
  }, []);
  React.useEffect(() => {
    if (team === null || team.updatedAt === saved.current.at || waits.current > 0) {
      return;
    }
    if (saved.current.at === "") {
      setNote("The card was changed somewhere else meanwhile. This is the newest one.");
      take(team);
    } else if (typed.current === saved.current.card) {
      take(team);
    }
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
    pick(worker(at, { may, mcp }));
    const lost = before.mcp.filter((name) => !mcp.includes(name));
    if (lost.length > 0) {
      told.current = `${before.title} cannot have ${lost.join(" and ")} any more.`;
      setNote(told.current);
    }
  };
  const setLimit = (part: Partial<TeamCard["limits"]>): void => pick({ ...typed.current, limits: { ...typed.current.limits, ...part } });

  /** settle puts the team into a project, with what a worker waited for. */
  const settle = async (to: TeamPlace, hasFolder: boolean): Promise<void> => {
    const at = wants.current;
    wants.current = null;
    const next = at !== null && hasFolder ? worker(at.row, { may: at.may }) : typed.current;
    if (latest.current.team === null) {
      show(next);
      setNote("");
    } else {
      const before = typed.current;
      const gap = cardGap(next, false);
      const moved = await change({ project_id: to, ...(gap.length === 0 ? { card: next } : {}) });
      if (moved === null) {
        return;
      }
      setNote(gap.length === 0 ? "" : `${gap} It is not saved yet.`);
      setReports(moved.toGeneral);
      if (gap.length === 0 && typed.current === before) {
        show(next);
        caughtUp(next, moved);
      } else {
        // What was typed meanwhile, or cannot be saved yet, stays and is saved later.
        show(at !== null && hasFolder ? worker(at.row, { may: at.may }) : typed.current);
        saved.current = { card: moved.card, at: moved.updatedAt };
      }
    }
    latest.current.onPlace(to);
  };
  const choose = (to: TeamPlace): void => {
    window.clearTimeout(timer.current);
    void inTurn(() => settle(to, (projects.find((project) => project.id === to)?.folder ?? "").length > 0));
  };
  const chooseFolder = (path: string): void => {
    window.clearTimeout(timer.current);
    void inTurn(async () => settle(await projectWith(client, path, latest.current.projects), true));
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
        const missed: string[] = [];
        for (const one of general ? others.filter((other) => other.toGeneral !== under.has(other.id)) : []) {
          try {
            await client.changeTeam?.(one.id, { updated_at: one.updatedAt, to_general: under.has(one.id) });
          } catch {
            missed.push(one.name);
          }
        }
        latest.current.onSaved(made, missed.length === 0 ? "" : `The general lead is saved, but ${missed.join(" and ")} could not be changed. Look at its card who reports to it.`);
      } finally {
        setBusy(false);
      }
    });
  };
  const report = (to: boolean): void => {
    setReports(to);
    if (team !== null) {
      void inTurn(async () => {
        const next = await change({ to_general: to });
        if (next !== null) {
          saved.current = { ...saved.current, at: next.updatedAt };
        }
      });
    }
  };
  const setUnderLead = (one: Team, to: boolean): void => {
    if (team === null) {
      const next = new Set(under);
      if (to) {
        next.add(one.id);
      } else {
        next.delete(one.id);
      }
      setUnder(next);
      return;
    }
    void inTurn(async () => {
      await client.changeTeam?.(one.id, { updated_at: one.updatedAt, to_general: to });
      latest.current.onChanged();
    });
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
    gone.current = true;
    typed.current = saved.current.card;
    void inTurn(async () => {
      try {
        await client.deleteTeam?.(team.id);
        latest.current.onDeleted(team, team.conversations);
      } catch (error) {
        gone.current = false;
        throw error;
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
  const shownTeams = others.filter((one) => (team === null ? under.has(one.id) : one.toGeneral));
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
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => type({ ...typed.current, title: event.target.value })}
              />
            </label>
            <label>
              <span className="sr-only">Goal</span>
              <textarea className="team-field team-card__goal" rows={2} placeholder={general ? "What should it tell you?" : "What is done when the team is done?"} value={card.goal} onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => type({ ...typed.current, goal: event.target.value })} />
            </label>
            {general ? null : (
              <label className="team-card__words">
                <span className="team-card__label">Your words, only for the lead</span>
                <textarea className="team-field team-card__goal" rows={2} maxLength={WORDS_MAX} placeholder="What you want, in your own words" value={card.words} onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => type({ ...typed.current, words: event.target.value })} />
              </label>
            )}
          </div>
          {team !== null ? (
            <button
              type="button"
              className="button button--primary"
              disabled={state.why.length > 0 && !general}
              onClick={() => {
                save();
                void queue.current.then(() => props.onStart(team));
              }}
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
            onType={(part) => type(lead(part))}
            onPick={(part) => pick(lead(part))}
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
                    onType={(part) => type(worker(at, part))}
                    onPick={(part) => pick(worker(at, part))}
                    end={
                      <button type="button" className="icon-button team-remove" aria-label={`Remove ${title}`} title={`Remove ${title}`} onClick={() => pick({ ...typed.current, workers: typed.current.workers.filter((_, index) => index !== at) })}>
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
                              onChange={(next) => pick(worker(at, { mcp: next ? [...one.mcp, server.name] : one.mcp.filter((name) => name !== server.name) }))}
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
                onClick={() => pick(withWorker(typed.current, state.maxWorkers, firstModel))}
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
          <button type="button" role="switch" className="team-switch" aria-checked={card.starts === true} onClick={() => pick(mayStart(typed.current, typed.current.starts !== true))}>
            <span>
              <span className="team-switch__name">May start teams</span>
              <span className="team-switch__note">It shows you a plan and asks once. Each team still asks you about its files.</span>
            </span>
            <span className={cx("menu__switch", card.starts === true && "menu__switch--on")} aria-hidden="true" />
          </button>
        ) : (
          <button type="button" role="switch" className="team-switch" aria-checked={!card.fixed} onClick={() => pick({ ...typed.current, fixed: !typed.current.fixed })}>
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
              onPick={(to) => report(to === "general")}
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
