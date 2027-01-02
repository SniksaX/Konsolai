// Teams: a lead and its workers on one project. The readers of the API and the
// words of the page, without markup.

import { reveal } from "./format.ts";
import type { GlyphName } from "./glyphs.tsx";
import { isRecord, readArray, readNumber, readStringList, readText, readTrimmed } from "./read.ts";
import type { SharedProject } from "./shared.ts";
import type { TeamsPlan } from "./types.ts";

/** What a worker may do. A web worker never sees the project. */
export type Access = "reads" | "changes" | "web";

export const ACCESS: readonly { readonly value: Access; readonly name: string; readonly note: string }[] = [
  { value: "reads", name: "Reads only", note: "Sees your project and writes notes for the team" },
  { value: "changes", name: "Builds and designs", note: "Works in its own copy of your project, and looks at its pages in a browser" },
  { value: "web", name: "Reads the web", note: "Never sees your project, only the job that the lead gives it" },
];

/** changesFiles reports an access that needs a folder. */
export function changesFiles(may: Access): boolean {
  return may === "changes";
}

export const NAME_MAX = 40;
/** The longest text about a job, as the server takes it. */
export const WORDS_MAX = 8000;

export interface CardLead {
  readonly title: string;
  readonly role: string;
  readonly model: string;
  readonly effort: string;
}

export interface CardWorker extends CardLead {
  /** The short name that the server made; "" for a new one. */
  readonly name: string;
  readonly may: Access;
  readonly mcp: readonly string[];
}

export interface TeamLimits {
  readonly money: number;
  readonly workers: number;
  readonly tries: number;
  /** Only a general lead: the most that the teams of one plan use together. */
  readonly all_teams?: number;
}

export interface TeamCard {
  readonly title: string;
  readonly goal: string;
  /** What the user wrote when the team was made. Only the lead gets it. */
  readonly words: string;
  readonly lead: CardLead;
  readonly workers: readonly CardWorker[];
  readonly limits: TeamLimits;
  /** The lead may not change the team. */
  readonly fixed: boolean;
  /** Only a general lead: it may start teams after a yes to its plan. */
  readonly starts?: boolean;
}

export type RunState = "queued" | "works" | "paused" | "over";

/** What can pause a run: the money of the run, that of the lead, or the daily limit of a model. */
export type LimitKind = "team" | "lead" | "day";

/** A run in one line. */
export interface TeamLine {
  readonly state: RunState;
  readonly working: number;
  readonly workers: number;
  readonly spent: number;
  readonly money: number;
  /** Which limit paused it. */
  readonly why: string;
  /** Which money that was: of the run, of the lead, or the daily limit of a model. */
  readonly limit: LimitKind | "";
  /** A model does not answer, so another one on the card can help. */
  readonly trouble: boolean;
  /** The error of the program, with addresses. */
  readonly details: string;
  readonly asks: string;
  /** The teams in the choices of a general lead. */
  readonly teams: readonly string[];
}

/** What waits for the user. */
export type TeamNeed = "keep" | "yes" | "decision" | "go_on";

export interface TeamConversation {
  readonly id: string;
  readonly title: string;
  readonly updatedAt: string;
  readonly line: TeamLine | null;
  readonly needs: TeamNeed | null;
  /** The conversations of its teams whose question a general lead shows here. */
  readonly asksFor?: readonly string[];
}

export interface Team {
  readonly id: number;
  /** null: "No project". */
  readonly projectId: number | null;
  readonly general: boolean;
  /** Its reports go to the general lead of the project. */
  readonly toGeneral: boolean;
  readonly name: string;
  readonly card: TeamCard;
  readonly updatedAt: string;
  readonly conversations: number;
  readonly sessions: readonly TeamConversation[];
}

export interface McpServer {
  readonly name: string;
  readonly on: boolean;
  /** People that the user does not know can write what it shows. */
  readonly strangers: boolean;
}

export interface TeamsState {
  readonly on: boolean;
  /** Why no team can start here, and what helps. */
  readonly why: string;
  readonly fix: string;
  readonly defaults: TeamLimits;
  readonly maxWorkers: number;
  readonly servers: readonly McpServer[];
  /** The hosts of the models that are remote, by their name in the settings. */
  readonly hosts: Readonly<Record<string, string>>;
  readonly teams: readonly Team[];
  /** The daily limits of the models that have one, by their name in the settings. */
  readonly days: Readonly<Record<string, DayLimit>>;
}

/** What a model may cost today and what it did cost, in dollars. */
export interface DayLimit {
  readonly limit: number;
  readonly spent: number;
}

const DEFAULT_LIMITS: TeamLimits = { money: 5, workers: 4, tries: 3 };

function readLimits(value: unknown, missing: TeamLimits): TeamLimits {
  const raw = isRecord(value) ? value : {};
  const all = readNumber(raw["all_teams"]) ?? 0;
  return {
    money: readNumber(raw["money"]) ?? missing.money,
    workers: readNumber(raw["workers"]) ?? missing.workers,
    tries: readNumber(raw["tries"]) ?? missing.tries,
    ...(all > 0 ? { all_teams: all } : {}),
  };
}

export function readCard(value: unknown): TeamCard {
  const raw = isRecord(value) ? value : {};
  const member = (of: unknown): CardLead => {
    const row = isRecord(of) ? of : {};
    return { title: readText(row["title"]), role: readText(row["role"]), model: readText(row["model"]), effort: readText(row["effort"]) };
  };
  return {
    title: readText(raw["title"]),
    goal: readText(raw["goal"]),
    words: readText(raw["words"]),
    lead: member(raw["lead"]),
    workers: readArray(raw["workers"])
      .filter(isRecord)
      .map((row) => ({
        ...member(row),
        name: readText(row["name"]),
        may: ACCESS.find((access) => access.value === row["may"])?.value ?? "reads",
        mcp: readStringList(row["mcp"]),
      })),
    limits: readLimits(raw["limits"], DEFAULT_LIMITS),
    fixed: raw["fixed"] === true,
    ...(raw["starts"] === true ? { starts: true } : {}),
  };
}

const STATES: readonly RunState[] = ["queued", "works", "paused", "over"];
const LIMITS: readonly LimitKind[] = ["team", "lead", "day"];
const NEEDS: readonly TeamNeed[] = ["keep", "yes", "decision", "go_on"];

export function readLine(value: unknown): TeamLine | null {
  const state = isRecord(value) ? STATES.find((known) => known === value["state"]) : undefined;
  if (!isRecord(value) || state === undefined) {
    return null;
  }
  return {
    state,
    working: readNumber(value["working"]) ?? 0,
    workers: readNumber(value["workers"]) ?? 0,
    spent: readNumber(value["spent"]) ?? 0,
    money: readNumber(value["money"]) ?? 0,
    why: readTrimmed(value["why"]),
    limit: LIMITS.find((known) => known === value["limit"]) ?? "",
    trouble: value["trouble"] === true,
    details: readTrimmed(value["details"]),
    asks: readTrimmed(value["asks"]),
    teams: readStringList(value["teams"]),
  };
}

/** readTeam reads one team; null when it is none. */
export function readTeam(value: unknown): Team | null {
  const id = isRecord(value) ? readNumber(value["id"]) : null;
  if (!isRecord(value) || id === null || id <= 0) {
    return null;
  }
  const project = readNumber(value["project_id"]);
  return {
    id,
    projectId: project !== null && project > 0 ? project : null,
    general: value["general"] === true,
    toGeneral: value["to_general"] === true,
    name: readTrimmed(value["name"]),
    card: readCard(value["card"]),
    updatedAt: readText(value["updated_at"]),
    conversations: readNumber(value["conversations"]) ?? 0,
    sessions: readArray(value["sessions"]).flatMap((row): readonly TeamConversation[] => {
      const session = isRecord(row) ? readTrimmed(row["id"]) : "";
      return isRecord(row) && session.length > 0
        ? [
            {
              id: session,
              title: readTrimmed(row["title"]) || "New conversation",
              updatedAt: readText(row["updated_at"]),
              line: readLine(row["line"]),
              needs: NEEDS.find((known) => known === row["needs"]) ?? null,
              ...(readStringList(row["asks_for"]).length > 0 ? { asksFor: readStringList(row["asks_for"]) } : {}),
            },
          ]
        : [];
    }),
  };
}

export function readServers(value: unknown): readonly McpServer[] {
  return readArray(value).flatMap((row): readonly McpServer[] => {
    const name = isRecord(row) ? readTrimmed(row["name"]) : "";
    return isRecord(row) && name.length > 0 ? [{ name, on: row["on"] === true, strangers: row["strangers"] !== false }] : [];
  });
}

function readDays(value: unknown): Readonly<Record<string, DayLimit>> {
  return Object.fromEntries(
    Object.entries(isRecord(value) ? value : {}).flatMap(([name, row]): readonly (readonly [string, DayLimit])[] => {
      const limit = isRecord(row) ? (readNumber(row["limit"]) ?? 0) : 0;
      return isRecord(row) && limit > 0 ? [[name, { limit, spent: readNumber(row["spent"]) ?? 0 }]] : [];
    }),
  );
}

/** Under this part of its limit a model stops a run very soon. */
const NEARLY = 0.15;

/**
 * dayWarning says before a run that the daily limit of a model of this team is used up or
 * nearly used up, or "". Each call is checked against the limit in any case.
 */
export function dayWarning(card: TeamCard | null, days: Readonly<Record<string, DayLimit>>): string {
  const models = card === null ? [] : [...new Set([card.lead, ...card.workers].map((member) => member.model))];
  const low = models.flatMap((name) => {
    const day = days[name];
    return day === undefined || day.limit - day.spent >= day.limit * NEARLY ? [] : [{ name, ...day, left: Math.max(0, day.limit - day.spent) }];
  });
  const worst = [...low].sort((a, b) => a.left / a.limit - b.left / b.limit)[0];
  if (worst === undefined) {
    return "";
  }
  return `The daily limit of ${worst.name} is nearly used up: ${dollars(worst.spent)} of ${dollars(worst.limit)} today. The team will stop when it is reached.`;
}

/** readTeams reads GET /api/teams; null when it is no list. */
export function readTeams(value: unknown): TeamsState | null {
  if (!isRecord(value) || !Array.isArray(value["teams"])) {
    return null;
  }
  return {
    on: value["on"] === true,
    why: readTrimmed(value["why"]),
    fix: readTrimmed(value["fix"]),
    defaults: readLimits(value["defaults"], DEFAULT_LIMITS),
    maxWorkers: readNumber(value["max_workers"]) ?? 8,
    servers: readServers(value["servers"]),
    hosts: Object.fromEntries(Object.entries(isRecord(value["hosts"]) ? value["hosts"] : {}).filter((entry): entry is [string, string] => typeof entry[1] === "string")),
    days: readDays(value["day_limits"]),
    teams: value["teams"].map(readTeam).filter((team): team is Team => team !== null),
  };
}

// ---- cards -------------------------------------------------------------------

/** newCard is an empty card: a lead, and one worker for a team. */
export function newCard(general: boolean, model: string, effort: string, limits: TeamLimits, goal = ""): TeamCard {
  return general
    ? {
        title: "General lead",
        goal: goal.length > 0 ? goal : "Read what the teams did, compare it, and say what I have to decide.",
        words: "",
        lead: { title: "", role: "", model, effort },
        workers: [],
        limits: { money: 1, workers: 0, tries: 0 },
        fixed: false,
      }
    : { title: "", goal, words: goal, lead: { title: "", role: "", model, effort }, workers: [newWorker([], model, effort)], limits, fixed: false };
}

/** newWorker has a name that no other one of the team has. */
export function newWorker(others: readonly CardWorker[], model: string, effort: string): CardWorker {
  let number = others.length + 1;
  while (others.some((other) => other.title.trim().toLowerCase() === `worker ${number}`)) {
    number += 1;
  }
  return { name: "", title: `Worker ${number}`, role: "", model, effort, may: "reads", mcp: [] };
}

/** withWorker adds a worker. The number of workers grows with it, up to max. */
export function withWorker(card: TeamCard, max: number, model: string): TeamCard {
  if (card.workers.length >= max) {
    return card;
  }
  const last = card.workers.at(-1);
  const workers = [...card.workers, newWorker(card.workers, last?.model ?? model, last?.effort ?? "medium")];
  return { ...card, workers, limits: { ...card.limits, workers: Math.max(card.limits.workers, workers.length) } };
}

/** What stands on a card whose workers write files while the team has no folder. */
export const NEEDS_FOLDER = "These workers write files. Choose a project first.";

/** What all teams of a plan can use when the switch goes on for the first time. */
const ALL_TEAMS = 10;

/** mayStart turns the switch "May start teams" of a general lead. */
export function mayStart(card: TeamCard, on: boolean): TeamCard {
  const { starts: _, ...rest } = card;
  return on ? { ...rest, starts: true, limits: { ...card.limits, all_teams: card.limits.all_teams ?? ALL_TEAMS } } : rest;
}

/** readTeamsPlan reads what a start_teams question is about; null without a team. */
export function readTeamsPlan(value: unknown): TeamsPlan | null {
  const parts = readArray(isRecord(value) ? value["parts"] : null).flatMap((row): TeamsPlan["parts"] => {
    const team = isRecord(row) ? reveal(readTrimmed(row["team"])) : "";
    return isRecord(row) && team.length > 0
      ? [{ team, message: reveal(readText(row["message"])), after: readStringList(row["after"]).map(reveal), money: readNumber(row["money"]) ?? 0 }]
      : [];
  });
  return !isRecord(value) || parts.length === 0 ? null : { parts, teams: readNumber(value["teams"]) ?? 0, lead: readNumber(value["lead"]) ?? 0, back: value["back"] === true };
}

/** cardGap says what a card still needs before it can be saved, or "". */
export function cardGap(card: TeamCard, general: boolean, noFolder = false): string {
  if (card.title.trim().length === 0) {
    return "The team needs a name.";
  }
  if (general) {
    return "";
  }
  if (card.goal.trim().length === 0) {
    return "The team needs a goal.";
  }
  if (card.workers.length === 0) {
    return "The team needs a worker.";
  }
  if (card.workers.some((worker) => worker.title.trim().length === 0)) {
    return "Every worker needs a name.";
  }
  const names = card.workers.map((worker) => worker.title.trim().toLowerCase());
  const twice = card.workers.find((worker, index) => names.indexOf(worker.title.trim().toLowerCase()) !== index);
  if (twice !== undefined) {
    return `Two workers have the name ${twice.title.trim()}.`;
  }
  return noFolder && card.workers.some((worker) => changesFiles(worker.may)) ? NEEDS_FOLDER : "";
}

/** serverNote says whether a worker can have a server, in plain words. */
export function serverNote(server: McpServer, may: Access): { readonly note: string; readonly blocked: boolean } {
  if (!server.on) {
    return { note: "Off in the settings", blocked: true };
  }
  if (server.strangers && may !== "web") {
    return { note: "People you don't know can write what it shows, so only a worker that never sees your project can have it", blocked: true };
  }
  if (!server.strangers && may === "web") {
    return { note: "It shows your own things, so a worker that reads the web cannot have it", blocked: true };
  }
  return { note: server.strangers ? "People you don't know can write what it shows" : "Only you or your team write what it shows", blocked: false };
}

let saving: Promise<unknown> = Promise.resolve();

/** cardSaves notes a card that is on its way to the server. */
export function cardSaves(work: Promise<unknown>): void {
  saving = Promise.allSettled([saving, work]);
}

/** cardsSaved ends when no card is on its way, so that a turn starts with the newest one. */
export async function cardsSaved(): Promise<void> {
  await saving;
}

// ---- words -------------------------------------------------------------------

/** dollars is "$1.13", and "$5" for a round amount. */
export function dollars(amount: number): string {
  if (amount > 0 && amount < 0.005) {
    return "<$0.01";
  }
  const cents = Math.round(amount * 100);
  return cents % 100 === 0 ? `$${cents / 100}` : `$${(cents / 100).toFixed(2)}`;
}

/** minutes is "11 minutes"; a run shorter than one says its seconds. */
export function minutes(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000));
  if (seconds < 60) {
    return seconds === 1 ? "1 second" : `${seconds} seconds`;
  }
  const whole = Math.round(seconds / 60);
  if (whole < 60) {
    return whole === 1 ? "1 minute" : `${whole} minutes`;
  }
  const rest = whole % 60;
  return `${Math.floor(whole / 60)} h${rest > 0 ? ` ${rest} min` : ""}`;
}

export type Tone = "accent" | "warn" | "ok" | "bad" | "muted";

export interface ConversationState {
  readonly mark: GlyphName;
  readonly tone: Tone;
  /** Read out for the mark. */
  readonly label: string;
  /** The line below the title, or "". */
  readonly text: string;
}

/** conversationState is what a row of the sidebar says. */
export function conversationState(session: Pick<TeamConversation, "line" | "needs">, general: boolean): ConversationState {
  const say = (mark: GlyphName, tone: Tone, text: string, shown = true): ConversationState => ({ mark, tone, label: text, text: shown ? text : "" });
  const { line, needs } = session;
  switch (needs) {
    case "keep":
      return say("warn", "warn", "Asks to keep the work");
    case "yes":
      return say("warn", "warn", "Waits for your yes");
    case "decision":
      return say("dot", "accent", "Offers next steps");
    case "go_on":
      return say("warn", "warn", "Paused, can go on");
    default:
  }
  if (line === null) {
    return say("dot", "muted", "No work yet", false);
  }
  switch (line.state) {
    case "queued":
      return say("sleep", "muted", "Waits for a free place");
    case "works":
      return general
        ? say("work", "accent", line.working === 0 ? "Reads the reports" : `${line.working} ${line.working === 1 ? "team works" : "teams work"}`)
        : say("work", "accent", line.working === 0 ? "The lead works" : `${line.working} of ${line.workers} ${line.working === 1 ? "works" : "work"}`);
    case "paused":
      return say("dot", "muted", "Stopped", false);
    default:
      return say("ok", "muted", "Finished", false);
  }
}

function count(many: number, one: string, more: string): string {
  return `${many} ${many === 1 ? one : more}`;
}

/** teamWorks: one of its conversations is at work, or waits for its place. */
export function teamWorks(team: Team): boolean {
  return team.sessions.some((session) => session.line !== null && (session.line.state === "works" || session.line.state === "queued") && session.needs === null);
}

/** asksUser: something stands still until the user answers. What a general lead offers waits for nobody. */
export function asksUser(session: Pick<TeamConversation, "needs">): boolean {
  return session.needs !== null && session.needs !== "decision";
}

export function questionsOf(teams: readonly Team[]): number {
  return teams.reduce((sum, team) => sum + team.sessions.filter(asksUser).length, 0);
}

/** projectLine is "2 teams work, 1 question for you". */
export function projectLine(teams: readonly Team[], noProject: boolean): string {
  if (teams.length === 0) {
    return "No team yet";
  }
  const working = teams.filter(teamWorks).length;
  const questions = questionsOf(teams);
  const first = working > 0 ? count(working, "team works", "teams work") : count(teams.length, "team", "teams");
  const last = questions > 0 ? `, ${count(questions, "question", "questions")} for you` : noProject ? ", texts only" : "";
  return first + last;
}

/** The place of a team: a project, or 0 for "No project". */
export type TeamPlace = number;
export const NO_PLACE: TeamPlace = 0;

export function teamsAt(teams: readonly Team[], place: TeamPlace): readonly Team[] {
  return teams
    .filter((team) => (team.projectId ?? NO_PLACE) === place)
    .sort((a, b) => Number(b.general) - Number(a.general) || a.name.localeCompare(b.name));
}

export interface TeamNode {
  readonly team: Team;
  /** The teams that report to it. */
  readonly under: readonly Team[];
}

/** inTree puts the teams that report to the general lead of their project inside it. */
export function inTree(teams: readonly Team[]): readonly TeamNode[] {
  const lead = (team: Team): Team | undefined => (team.general || !team.toGeneral ? undefined : teams.find((one) => one.general && one.projectId === team.projectId));
  return teams.filter((team) => lead(team) === undefined).map((team) => ({ team, under: teams.filter((one) => lead(one) === team) }));
}

/** isLive is a conversation that works or waits for the user. */
export function isLive(session: TeamConversation): boolean {
  return asksUser(session) || session.line?.state === "works" || session.line?.state === "queued";
}

/** foldedState is what the title of a folded team says: first what waits for the user, then what works. */
export function foldedState(teams: readonly Team[]): ConversationState | null {
  const inside = teams.flatMap((team) => team.sessions.map((session) => ({ session, general: team.general })));
  const first = inside.find(({ session }) => asksUser(session)) ?? inside.find(({ session }) => isLive(session));
  return first === undefined ? null : conversationState(first.session, first.general);
}

/** generalOver is the general lead of the project of a team; null for itself and without one. */
export function generalOver(teams: readonly Team[], team: Pick<Team, "id" | "projectId"> | null): Team | null {
  return team === null ? null : (teams.find((one) => one.general && one.projectId === team.projectId && one.id !== team.id) ?? null);
}

/** findTeams looks for conversations. The name of a team finds all of its conversations. */
export function findTeams(teams: readonly Team[], wanted: string): readonly Team[] {
  const fits = (text: string): boolean => text.toLowerCase().includes(wanted);
  return teams.map((team) => (fits(team.name) ? team : { ...team, sessions: team.sessions.filter((session) => fits(session.title)) })).filter((team) => fits(team.name) || team.sessions.length > 0);
}

export interface PlaceRow {
  readonly place: TeamPlace;
  readonly name: string;
  readonly note: string;
}

export function placeName(place: TeamPlace, projects: readonly SharedProject[]): string {
  return place === NO_PLACE ? "No project" : (projects.find((project) => project.id === place)?.name ?? "Project");
}

/** placeRows are the projects with teams, then "No project", then all others. */
export function placeRows(teams: readonly Team[], projects: readonly SharedProject[]): readonly PlaceRow[] {
  const row = (place: TeamPlace): PlaceRow => ({ place, name: placeName(place, projects), note: projectLine(teamsAt(teams, place), place === NO_PLACE) });
  const sorted = [...projects].sort((a, b) => a.name.localeCompare(b.name));
  const has = (project: SharedProject): boolean => teams.some((team) => team.projectId === project.id);
  return [...sorted.filter(has).map((project) => row(project.id)), row(NO_PLACE), ...sorted.filter((project) => !has(project)).map((project) => row(project.id))];
}

const PLACE_KEY = "konsolai.teams.project";

/** readPlace is the last project of this browser, else the first one with a team, else the first. */
export function readPlace(teams: readonly Team[], projects: readonly SharedProject[], store: Pick<Storage, "getItem"> | null): TeamPlace {
  let kept: string | null = null;
  try {
    kept = store?.getItem(PLACE_KEY) ?? null;
  } catch {
    // Storage is closed in some private windows.
  }
  const place = kept !== null && /^\d+$/.test(kept) ? Number(kept) : null;
  if (place !== null && (place === NO_PLACE || projects.some((project) => project.id === place))) {
    return place;
  }
  return placeRows(teams, projects).find((row) => teamsAt(teams, row.place).length > 0)?.place ?? projects[0]?.id ?? NO_PLACE;
}

export function writePlace(place: TeamPlace, store: Pick<Storage, "setItem"> | null): void {
  try {
    store?.setItem(PLACE_KEY, String(place));
  } catch {
    // The choice counts for this visit.
  }
}

/** A card that is not saved yet, kept for this tab with its project. */
export interface KeptCard {
  readonly place: TeamPlace;
  readonly general: boolean;
  readonly card: TeamCard;
  /** The words that the card was made of. They are the first message to the team. */
  readonly job?: string;
}

export type KeptStorage = Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;
const CARD_KEY = "konsolai.web.team.card";

export function readKeptCard(storage: KeptStorage): KeptCard | null {
  try {
    const value: unknown = JSON.parse(storage?.getItem(CARD_KEY) ?? "null");
    if (!isRecord(value) || !isRecord(value["card"])) {
      return null;
    }
    const job = readTrimmed(value["job"]);
    return { place: readNumber(value["place"]) ?? NO_PLACE, general: value["general"] === true, card: readCard(value["card"]), ...(job.length > 0 ? { job } : {}) };
  } catch {
    return null;
  }
}

/** keepText keeps a text for this tab, and forgets an empty one. */
function keepText(storage: KeptStorage, key: string, text: string): void {
  try {
    if (text.length === 0) {
      storage?.removeItem(key);
    } else {
      storage?.setItem(key, text);
    }
  } catch {
    // Storage is closed in some private windows.
  }
}

export function keepCard(storage: KeptStorage, kept: KeptCard | null): void {
  keepText(storage, CARD_KEY, kept === null ? "" : JSON.stringify(kept));
}

/** sameCard reports that two cards say the same. */
export function sameCard(one: TeamCard, other: TeamCard): boolean {
  return one === other || JSON.stringify(one) === JSON.stringify(other);
}

/** The changes of a saved card that are not saved yet. */
export interface TeamEdit {
  /** The card that was changed, to see whether it is another one meanwhile. */
  readonly base: TeamCard;
  readonly card: TeamCard;
  readonly reports: boolean;
  readonly moved: { readonly id: TeamPlace; readonly folder: string } | null;
  /** The teams that a general lead gets, or loses. */
  readonly turned: ReadonlyMap<number, boolean>;
}

const editKey = (team: number): string => `konsolai.web.team.edit.${team}`;

export function readTeamEdit(storage: KeptStorage, team: number): TeamEdit | null {
  try {
    const value: unknown = JSON.parse(storage?.getItem(editKey(team)) ?? "null");
    if (!isRecord(value) || !isRecord(value["base"]) || !isRecord(value["card"])) {
      return null;
    }
    const moved = isRecord(value["moved"]) ? value["moved"] : null;
    const id = moved === null ? null : readNumber(moved["id"]);
    return {
      base: readCard(value["base"]),
      card: readCard(value["card"]),
      reports: value["reports"] === true,
      moved: moved === null || id === null ? null : { id, folder: readTrimmed(moved["folder"]) },
      turned: new Map(
        readArray(value["turned"]).flatMap((row): readonly (readonly [number, boolean])[] => {
          const at = Array.isArray(row) ? readNumber(row[0]) : null;
          return Array.isArray(row) && at !== null ? [[at, row[1] === true]] : [];
        }),
      ),
    };
  } catch {
    return null;
  }
}

export function keepTeamEdit(storage: KeptStorage, team: number, edit: TeamEdit | null): void {
  keepText(storage, editKey(team), edit === null ? "" : JSON.stringify({ ...edit, turned: [...edit.turned] }));
}

const wordsKey = (place: TeamPlace): string => `konsolai.web.team.new.${place}`;

/** readTeamWords is what was typed for a new team in this project. */
export function readTeamWords(storage: KeptStorage, place: TeamPlace): string {
  try {
    return storage?.getItem(wordsKey(place)) ?? "";
  } catch {
    return "";
  }
}

export function keepTeamWords(storage: KeptStorage, place: TeamPlace, text: string): void {
  keepText(storage, wordsKey(place), text);
}

/** dropTeamWords forgets the words of a team that is saved now, in whichever project they were typed. */
export function dropTeamWords(storage: KeptStorage, places: readonly TeamPlace[], job: string): void {
  for (const place of places) {
    if (readTeamWords(storage, place).trim() === job.trim()) {
      keepTeamWords(storage, place, "");
    }
  }
}

/** sentence begins with a capital letter and ends with a full stop. */
export function sentence(text: string): string {
  return text.length === 0 ? text : `${text[0]?.toUpperCase()}${text.slice(1)}${/[.!?]$/.test(text) ? "" : "."}`;
}

/** One row of "Waiting for you". */
export interface WaitingRow {
  readonly sessionId: string;
  readonly team: string;
  readonly text: string;
  readonly project: string;
}

export function waitingRows(teams: readonly Team[], projects: readonly SharedProject[]): readonly WaitingRow[] {
  const through = askedThrough(teams);
  return teams
    .flatMap((team) =>
      team.sessions
        .filter((session) => asksUser(session) && !through.has(session.id))
        .map((session) => {
          const why = session.needs === "go_on" ? sentence(session.line?.why ?? "") : "";
          return {
            at: session.updatedAt,
            row: {
              sessionId: session.id,
              team: team.name,
              text: `${conversationState(session, team.general).text}: ${session.title}${why.length > 0 ? `${/[.!?\u2026]$/.test(session.title) ? "" : "."} ${why}` : ""}`,
              project: placeName(team.projectId ?? NO_PLACE, projects),
            },
          };
        }),
    )
    .sort((a, b) => b.at.localeCompare(a.at))
    .map(({ row }) => row);
}

/** askedThrough are the conversations whose question stands in that of a general lead, so the user is told once. */
export function askedThrough(teams: readonly Team[]): ReadonlySet<string> {
  return new Set(teams.flatMap((team) => team.sessions.flatMap((session) => session.asksFor ?? [])));
}

/** teamOf is the team of a conversation in the list. */
export function teamOf(teams: readonly Team[], sessionId: string | null): Team | null {
  return sessionId === null ? null : (teams.find((team) => team.sessions.some((session) => session.id === sessionId)) ?? null);
}

/** anyTeamWorks says whether the list changes by itself. */
export function anyTeamWorks(teams: readonly Team[]): boolean {
  return teams.some((team) => team.sessions.some((session) => session.line !== null && (session.line.state === "works" || session.line.state === "queued")));
}

/** cardHosts are the providers that a card sends its work to. */
export function cardHosts(card: TeamCard, hosts: Readonly<Record<string, string>>): readonly string[] {
  return [...new Set([card.lead, ...card.workers].map((member) => hosts[member.model] ?? "").filter((host) => host.length > 0))];
}
