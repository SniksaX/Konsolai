// A run of a team as the page shows it: who does what, who waits for what, and
// what it costs. The readers of the API, the words and the places on the time
// line, without markup.

import { actionVerb } from "./answerView.ts";
import type { WorkRow } from "./answerView.ts";
import type { GlyphName } from "./glyphs.tsx";
import { isRecord, readArray, readNumber, readStringList, readText, readTrimmed } from "./read.ts";
import { dollars, minutes, readLine, sentence } from "./teams.ts";
import type { TeamLine, Tone } from "./teams.ts";
import { modelFullName } from "./format.ts";
import { hasPicture, readPage } from "./memberPage.ts";
import type { MemberPage } from "./memberPage.ts";
import type { ModelInfo } from "./types.ts";

export const LEAD = "lead";

export interface BoardMember {
  readonly name: string;
  readonly title: string;
  readonly role: string;
  readonly model: string;
  readonly effort: string;
  readonly spent: number;
  readonly state: string;
  /** Why the lead took it out. */
  readonly why?: string;
  readonly task: string;
  readonly files: readonly string[];
  readonly added: number;
  readonly removed: number;
  /** It changes no files. */
  readonly notes: boolean;
  /** The page of a designer as its last look saw it. */
  readonly page?: MemberPage | null;
}

export interface BoardSpan {
  readonly what: string;
  readonly task: string;
  /** A check that failed. */
  readonly red: boolean;
  readonly from: number;
  /** null: it goes on. */
  readonly to: number | null;
}

export interface BoardTask {
  readonly id: string;
  readonly title: string;
  readonly worker: string;
  readonly status: string;
  readonly needs: readonly string[];
  readonly why: string;
  /** It could start and waits for free memory. */
  readonly memory: boolean;
  readonly tries: number;
  /** The mistakes that the checks found in it. */
  readonly caught: number;
  readonly spans: readonly BoardSpan[];
}

/** A report that the general lead read. */
export interface ReadReport {
  readonly team: string;
  readonly sessionId: string;
  readonly title: string;
}

/** One team of a plan at work. */
export interface PlanRow {
  readonly team: string;
  readonly after: readonly string[];
  /** Its conversation, "" before it started. */
  readonly sessionId: string;
  readonly state: string;
  readonly why: string;
  readonly spent: number;
  readonly backs: number;
}

export interface TeamPlan {
  readonly rows: readonly PlanRow[];
  readonly money: number;
  readonly spent: number;
}

/** One way that the general lead offers. It never sends anything. */
export interface TeamChoice {
  readonly title: string;
  readonly line: string;
  /** "" for a team that is not there yet; message is what it should do. */
  readonly team: string;
  readonly teamId: number;
  readonly message: string;
}

export interface Board {
  readonly line: TeamLine;
  readonly general: boolean;
  readonly noFolder: boolean;
  readonly members: readonly BoardMember[];
  readonly tasks: readonly BoardTask[];
  /** The steps of the lead: the agreement and the checks. */
  readonly lead: readonly BoardSpan[];
  /** When it waited for the user: what is who asked, or "" for a run that stood still. */
  readonly waits: readonly BoardSpan[];
  readonly check: string;
  readonly outside: number;
  /** The user changed the card, and the run goes on with it. */
  readonly newCard: boolean;
  /** Whether somebody looked at the page at the end, or why not; "" without a page. */
  readonly look: string;
  readonly began: number | null;
  readonly reports: readonly ReadReport[];
  readonly choices: readonly TeamChoice[];
  /** What a general lead started, or null. */
  readonly plan: TeamPlan | null;
  /** The conversations that the user began from here. */
  readonly sent?: readonly SentTeam[];
}

/** A conversation of a team that a general lead follows. */
export interface SentTeam {
  readonly team: string;
  readonly teamId: number;
  readonly sessionId: string;
}

export interface TeamRun {
  readonly turn: number;
  /** The message that began it; null while the page does not know it. */
  readonly userSeq: number | null;
  readonly live: boolean;
  readonly board: Board;
  readonly report: string;
  readonly startedAt: number | null;
  readonly endedAt: number | null;
}

export interface TeamRuns {
  readonly id: number;
  readonly name: string;
  readonly general: boolean;
  /** The lead reads messages now. */
  readonly hears: boolean;
  readonly runs: readonly TeamRun[];
}

function time(value: unknown): number | null {
  const at = Date.parse(readText(value));
  return Number.isFinite(at) ? at : null;
}

function readSpans(value: unknown): readonly BoardSpan[] {
  return readArray(value).flatMap((row): readonly BoardSpan[] => {
    const from = isRecord(row) ? time(row["from"]) : null;
    return isRecord(row) && from !== null ? [{ what: readText(row["what"]), task: readText(row["task"]), red: row["red"] === true, from, to: time(row["to"]) }] : [];
  });
}

export function readBoard(value: unknown): Board | null {
  const line = isRecord(value) ? readLine(value["line"]) : null;
  if (!isRecord(value) || line === null) {
    return null;
  }
  return {
    line,
    general: value["general"] === true,
    noFolder: value["no_folder"] === true,
    members: readArray(value["members"])
      .filter(isRecord)
      .map((row) => ({
        name: readText(row["name"]),
        title: readTrimmed(row["title"]) || readText(row["name"]),
        role: readText(row["role"]),
        model: readText(row["model"]),
        effort: readText(row["effort"]),
        spent: readNumber(row["spent"]) ?? 0,
        state: readText(row["state"]),
        why: readText(row["why"]),
        task: readText(row["task"]),
        files: readStringList(row["files"]),
        added: readNumber(row["added"]) ?? 0,
        removed: readNumber(row["removed"]) ?? 0,
        notes: row["notes"] === true,
        page: readPage(row["page"]),
      })),
    tasks: readArray(value["tasks"])
      .filter(isRecord)
      .map((row) => ({
        id: readText(row["id"]),
        title: readTrimmed(row["title"]) || readText(row["id"]),
        worker: readText(row["worker"]),
        status: readText(row["status"]),
        needs: readStringList(row["needs"]),
        why: readTrimmed(row["why"]),
        memory: row["memory"] === true,
        tries: readNumber(row["tries"]) ?? 0,
        caught: readNumber(row["caught"]) ?? 0,
        spans: readSpans(row["spans"]),
      })),
    lead: readSpans(value["lead"]),
    waits: readSpans(value["waits"]),
    check: readTrimmed(value["check"]),
    outside: readNumber(value["outside"]) ?? 0,
    newCard: value["new_card"] === true,
    look: readTrimmed(value["look"]),
    began: time(value["began"]),
    reports: readArray(value["reports"]).flatMap((row): readonly ReadReport[] => {
      const team = isRecord(row) ? readTrimmed(row["team"]) : "";
      return isRecord(row) && team.length > 0 ? [{ team, sessionId: readTrimmed(row["session_id"]), title: readTrimmed(row["title"]) }] : [];
    })
      // A team that was sent back has two reports in one conversation. One link is enough.
      .filter((row, index, all) => row.sessionId.length === 0 || all.findIndex((other) => other.sessionId === row.sessionId) === index),
    choices: readArray(value["choices"]).flatMap((row): readonly TeamChoice[] => {
      const teamId = isRecord(row) ? readNumber(row["team_id"]) : null;
      return isRecord(row) && teamId !== null
        ? [{ title: readTrimmed(row["title"]), line: readTrimmed(row["line"]), team: readTrimmed(row["team"]), teamId, message: readText(row["message"]) }]
        : [];
    }),
    plan: readPlan(value["plan"]),
    sent: readArray(value["sent"]).flatMap((row): readonly SentTeam[] => {
      const sessionId = isRecord(row) ? readTrimmed(row["session_id"]) : "";
      return isRecord(row) && sessionId.length > 0 ? [{ team: readTrimmed(row["team"]), teamId: readNumber(row["team_id"]) ?? 0, sessionId }] : [];
    }),
  };
}

function readPlan(value: unknown): TeamPlan | null {
  const rows = readArray(isRecord(value) ? value["rows"] : null)
    .filter(isRecord)
    .map((row) => ({
      team: readTrimmed(row["team"]),
      after: readStringList(row["after"]),
      sessionId: readTrimmed(row["session_id"]),
      state: readText(row["state"]),
      why: readTrimmed(row["why"]),
      spent: readNumber(row["spent"]) ?? 0,
      backs: readNumber(row["backs"]) ?? 0,
    }));
  return !isRecord(value) || rows.length === 0 ? null : { rows, money: readNumber(value["money"]) ?? 0, spent: readNumber(value["spent"]) ?? 0 };
}

/** readRuns reads GET /api/sessions/{id}/team; null when it is no answer about a team. */
export function readRuns(value: unknown): TeamRuns | null {
  const team = isRecord(value) && isRecord(value["team"]) ? value["team"] : null;
  const id = team !== null ? readNumber(team["id"]) : null;
  if (!isRecord(value) || team === null || id === null) {
    return null;
  }
  return {
    id,
    name: readTrimmed(team["name"]),
    general: team["general"] === true,
    hears: value["hears"] === true,
    runs: readArray(value["runs"]).flatMap((row): readonly TeamRun[] => {
      const board = isRecord(row) ? readBoard(row["board"]) : null;
      return isRecord(row) && board !== null
        ? [
            {
              turn: readNumber(row["turn"]) ?? 0,
              userSeq: readNumber(row["user_seq"]),
              live: row["live"] === true,
              board,
              report: readTrimmed(row["report"]),
              startedAt: time(row["started_at"]),
              endedAt: time(row["ended_at"]),
            },
          ]
        : [];
    }),
  };
}

/** withModelNames calls the model of each member as the card does; a board has its name in the settings. */
export function withModelNames(runs: readonly TeamRun[], models: readonly ModelInfo[]): readonly TeamRun[] {
  const named = (name: string): string => modelFullName(models.find((model) => model.entry === name)) || name;
  return runs.map((run) => ({ ...run, board: { ...run.board, members: run.board.members.map((member) => ({ ...member, model: named(member.model) })) } }));
}

/** withLive puts the newest board of the stream into the run that works. */
export function withLive(runs: readonly TeamRun[], board: Board | null): readonly TeamRun[] {
  if (board === null) {
    return runs;
  }
  const at = runs.findIndex((run) => run.live);
  if (at < 0) {
    return [...runs, { turn: 0, userSeq: null, live: true, board, report: "", startedAt: board.began, endedAt: null }];
  }
  return runs.map((run, index) => (index === at ? { ...run, board } : run));
}

// ---- words -------------------------------------------------------------------

export interface MemberState {
  readonly mark: GlyphName;
  readonly tone: Tone;
  /** "Works", or "Sleeps, needs API". */
  readonly text: string;
}

function memberTitle(board: Board, name: string): string {
  return board.members.find((member) => member.name === name)?.title ?? name;
}

function taskOf(board: Board, member: BoardMember): BoardTask | null {
  return board.tasks.find((task) => task.id === member.task) ?? null;
}

const OVER: readonly string[] = ["done", "joined"];

/** needsOf names the workers whose open tasks this one waits for. */
export function needsOf(board: Board, task: BoardTask): readonly string[] {
  const open = task.needs.map((id) => board.tasks.find((other) => other.id === id)).filter((other): other is BoardTask => other !== undefined && other.status !== "joined");
  return [...new Set(open.map((other) => memberTitle(board, other.worker)))];
}

/** waitsFor says for whom the lead waits. Before the run begins that is a free place. */
function waitsFor(board: Board): string {
  const busy = workersOf(board).filter((worker) => worker.state === "working").map((worker) => worker.title);
  return busy.length > 0 ? `Waits for ${busy.join(", ")}` : board.tasks.length > 0 ? "Waits for its workers" : "Waits for a free place";
}

/** memberState is what a member of the team does now, in a few words. */
export function memberState(board: Board, member: BoardMember): MemberState {
  if (member.name === LEAD) {
    // The row of a run that was cut off still says that the lead works.
    switch (board.line.state === "paused" ? "paused" : member.state) {
      case "working":
        return { mark: "work", tone: "accent", text: board.tasks.length === 0 ? "Makes the plan" : "Watches and joins" };
      case "waiting":
      case "queued":
        return { mark: "sleep", tone: "muted", text: waitsFor(board) };
      case "paused":
        return { mark: "warn", tone: "warn", text: "Paused" };
      default:
        return { mark: "ok", tone: "ok", text: "Done" };
    }
  }
  const task = taskOf(board, member);
  switch (member.state) {
    case "working":
      return { mark: "work", tone: "accent", text: "Works" };
    case "waiting": {
      const needs = task === null ? [] : needsOf(board, task);
      return { mark: "sleep", tone: "muted", text: task?.memory === true ? "Sleeps, waits for free memory" : needs.length > 0 ? `Sleeps, needs ${needs.join(" and ")}` : "Starts soon" };
    }
    case "paused":
      return { mark: "warn", tone: "warn", text: "Paused" };
    case "failed":
      return { mark: "bad", tone: "bad", text: task?.status === "blocked" ? "Did not start" : "Failed" };
    case "stopped":
      return { mark: "bad", tone: "muted", text: "Stopped" };
    case "gone":
      return { mark: "dot", tone: "muted", text: "Not in the team any more" };
    case "done":
      return { mark: "ok", tone: "ok", text: "Done" };
    default:
      return { mark: "dot", tone: "muted", text: board.line.state === "over" ? "Had no job" : "No job yet" };
  }
}

/** The member whose question is open. The server puts "mail asks: " before the words of a worker, or they begin with its title. */
export function whoAsks(board: Board, title: string | null): string {
  if (title === null) {
    return "";
  }
  return workersOf(board).find((worker) => title.startsWith(`${worker.title} asks: `) || title.startsWith(`${worker.title} wants to `))?.name ?? LEAD;
}

/** WAITS_FOR_USER is the state of the member whose question is open. */
export const WAITS_FOR_USER: MemberState = { mark: "warn", tone: "warn", text: "Waits for your yes" };

/** busyWorkers are the workers that had something to do in this run. */
export function busyWorkers(board: Board): readonly BoardMember[] {
  return workersOf(board).filter((worker) => board.tasks.some((task) => task.worker === worker.name));
}

/** hasJob is false for a worker that did nothing in this run. */
export function hasJob(board: Board, member: BoardMember): boolean {
  return member.name === LEAD || member.spent > 0 || (member.state !== "idle" && member.state !== "") || board.tasks.some((task) => task.worker === member.name);
}

/** leadLine is what the lead does now: it waits for its workers, or its own newest step. */
export function leadLine(board: Board, steps: readonly WorkRow[]): string {
  const lead = board.members.find((member) => member.name === LEAD);
  if (lead === undefined) {
    return "";
  }
  const state = memberState(board, lead).text;
  const step = steps.filter((row) => row.narration !== true).at(-1);
  if (lead.state !== "working" || board.line.state === "paused" || step === undefined || board.tasks.some((task) => task.status === "working")) {
    return state;
  }
  return step.description ?? `${step.running ? actionVerb(step.kind, true) : step.verb} ${step.target}`.trim();
}

/** memberLine is the row of a worker in the card of the conversation. */
export function memberLine(board: Board, member: BoardMember): { readonly text: string; readonly quiet: boolean } {
  const state = memberState(board, member);
  const task = taskOf(board, member);
  switch (member.state) {
    case "working":
    case "done":
      return { text: task?.title ?? state.text, quiet: false };
    case "failed":
      return { text: [state.text, task?.why ?? ""].filter((part) => part.length > 0).join(": "), quiet: false };
    case "paused":
    case "stopped":
      return { text: task === null ? state.text : `${state.text}: ${task.title}`, quiet: true };
    case "gone":
      return { text: [state.text, sentence(member.why ?? "")].filter((part) => part.length > 0).join(". "), quiet: true };
    default:
      return { text: state.text, quiet: true };
  }
}

/** workersOf are the members without the lead. */
export function workersOf(board: Board): readonly BoardMember[] {
  return board.members.filter((member) => member.name !== LEAD);
}

interface WorkTime {
  readonly end: number;
  /** The time of work up to a moment, without the times that waited for the user. */
  readonly worked: (at: number) => number;
}

/** workTime is the one clock of a run, for its words and for its time line. */
function workTime(run: TeamRun, clock: number): WorkTime {
  const { board } = run;
  const tasks = board.tasks.flatMap((task) => task.spans.map((span) => ({ who: task.worker, from: span.from, to: span.to })));
  const lead = board.lead.map((span) => ({ who: LEAD, from: span.from, to: span.to }));
  const work = [...lead, ...tasks];
  const start = Math.min(board.began ?? Number.POSITIVE_INFINITY, ...work.map((span) => span.from));
  const from = Number.isFinite(start) ? start : (run.startedAt ?? clock);
  const last = Math.max(from, run.live ? clock : (run.endedAt ?? from), ...work.map((span) => span.to ?? (run.live ? clock : span.from)));
  const over = (span: { readonly from: number; readonly to: number | null }, a: number, b: number): boolean => span.from <= a && (span.to ?? last) >= b;
  const marks = [...new Set([from, last, ...[...work, ...board.waits].flatMap((span) => [span.from, span.to ?? last])])].filter((mark) => mark >= from && mark <= last).sort((a, b) => a - b);
  const cuts: { readonly from: number; readonly to: number }[] = [];
  marks.slice(1).forEach((b, index) => {
    const a = marks[index] as number;
    const waits = board.waits.filter((span) => over(span, a, b));
    const works = work.some((span) => over(span, a, b) && !waits.some((wait) => wait.what === span.who));
    if (waits.some((wait) => wait.what === "") || (waits.length > 0 && !works)) {
      cuts.push({ from: a, to: b });
    }
  });
  return { end: last, worked: (at) => at - from - cuts.reduce((sum, cut) => sum + Math.max(0, Math.min(at, cut.to) - cut.from), 0) };
}

/** runLength is how long a run worked, or works until now. The time that waits for the user does not count. */
export function runLength(run: TeamRun, now: number): number {
  const { end, worked } = workTime(run, now);
  return Math.max(0, worked(end));
}

/** runFoot is "$1.13 of $5 with the lead, 11 minutes". */
export function runFoot(run: TeamRun, now: number, lead: boolean): string {
  const { spent, money } = run.board.line;
  const length = runLength(run, now);
  return `${dollars(spent)} of ${dollars(money)}${lead ? " with the lead" : ""}${length > 0 ? `, ${minutes(length)}` : ""}`;
}

/** planState is the mark and the words of one team of a plan. */
export function planState(row: PlanRow): { readonly mark: GlyphName; readonly tone: Tone; readonly text: string } {
  const say = (mark: GlyphName, tone: Tone, text: string): { readonly mark: GlyphName; readonly tone: Tone; readonly text: string } => ({ mark, tone, text });
  switch (row.state) {
    case "waits":
      return say("sleep", "muted", row.why || (row.after.length > 0 ? `Waits for the files of ${row.after.join(" and ")}` : "Waits"));
    case "queued":
      return say("sleep", "muted", "Waits for a free place, until another team ends");
    case "works":
      return say("work", "accent", row.backs > 0 ? "Works again, it was sent back" : "Works");
    case "asks":
      return say("warn", "warn", WAITS_FOR_USER.text);
    case "kept":
      return say("ok", "ok", "Done, you kept the files");
    case "done":
      return say("ok", "ok", "Done");
    case "no":
      return say("dot", "muted", "Done, you did not keep the files");
    case "paused":
      return say("warn", "warn", `Did not finish${row.why.length > 0 ? `. ${sentence(row.why)}` : ""}`);
    default:
      return say("dot", "muted", `Did not start${row.why.length > 0 ? `. ${sentence(row.why)}` : ""}`);
  }
}

/** planFoot is what the teams and the general lead used. */
export function planFoot(board: Board, plan: TeamPlan): string {
  return `${dollars(plan.spent)} of ${dollars(plan.money)} for the teams, ${dollars(board.line.spent)} for the general lead`;
}

/** boardTitle is "2 workers at work, 1 sleeps". */
export function boardTitle(board: Board): string {
  const { line } = board;
  if (line.state === "queued") {
    return "Waits for a free place";
  }
  if (line.state === "over") {
    return "The team is done";
  }
  if (line.state === "paused") {
    return "The team is paused";
  }
  const workers = workersOf(board);
  const many = (state: string): number => workers.filter((worker) => worker.state === state).length;
  const say = (number: number, one: string, more: string): readonly string[] => (number === 0 ? [] : [`${number} ${number === 1 ? one : more}`]);
  const works = say(many("working"), "worker at work", "workers at work");
  return [...(works.length > 0 ? works : ["The lead works"]), ...say(many("waiting"), "sleeps", "sleep")].join(", ");
}

/** filesLine is "4 new files in db/" in the words that the board knows: how many files, and where. */
export function filesLine(member: BoardMember): string {
  if (member.files.length === 0) {
    return member.notes ? "Notes for the team" : "No files changed";
  }
  if (member.files.length === 1) {
    return member.files[0] ?? "";
  }
  const folders = [...new Set(member.files.map((file) => (file.includes("/") ? `${file.slice(0, file.indexOf("/"))}/` : "")))];
  const where = folders.length === 1 && folders[0] !== "" ? ` in ${folders[0]}` : "";
  return `${member.files.length} files${where}`;
}

/** caughtLine is "it caught one mistake on the way", or "". */
export function caughtLine(board: Board): string {
  const caught = board.tasks.reduce((sum, task) => sum + task.caught, 0);
  return caught === 0 ? "" : caught === 1 ? "it caught one mistake on the way" : `it caught ${caught} mistakes on the way`;
}

// ---- the time line -----------------------------------------------------------

export interface Bar {
  readonly key: string;
  readonly text: string;
  readonly kind: "done" | "now" | "waits" | "failed";
  /** Both in percent of the width. */
  readonly left: number;
  readonly width: number;
}

export interface Join {
  readonly key: string;
  readonly at: number;
  readonly ok: boolean;
  /** null: it runs. */
  readonly label: string;
  readonly running: boolean;
}

export interface TimeLine {
  /** The bars of each member, by its name. */
  readonly bars: Readonly<Record<string, readonly Bar[]>>;
  readonly joins: readonly Join[];
  /** Where now is, or the end of a run that is over. */
  readonly now: number;
  readonly ticks: readonly { readonly at: number; readonly text: string; readonly now: boolean }[];
  /** The curves between the rows, for a view of 1000 wide and ROW high for each row. */
  readonly links: string;
}

/** The height of a row of the board, also in the styles. */
export const ROW = 72;
/** The part of the width up to now while something still waits. */
const NOW_AT = 78.5;
const STEPS = [5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14_400, 28_800, 86_400];

/** stepsOf are the round times below the board: at most four, without the last tenth. */
function stepsOf(length: number): readonly { readonly ms: number; readonly text: string }[] {
  const step = STEPS.find((seconds) => length / (seconds * 1000) <= 5) ?? 86_400;
  const out: { readonly ms: number; readonly text: string }[] = [];
  for (let ms = step * 1000; ms < length * 0.88; ms += step * 1000) {
    const seconds = ms / 1000;
    out.push({ ms, text: seconds % 3600 === 0 ? `${seconds / 3600} h` : seconds % 60 === 0 ? `${seconds / 60} min` : `${seconds} s` });
  }
  return out;
}

/** timeLine places the work of a run on a line from its start to now, and what waits after it. */
export function timeLine(run: TeamRun, clock: number): TimeLine {
  const { board } = run;
  const { end, worked } = workTime(run, clock);
  const length = Math.max(1, worked(end));
  const waiting = run.live ? board.tasks.filter((task) => task.status === "waiting") : [];
  // A little room at the end, so the last mark is whole.
  const nowAt = waiting.length > 0 ? NOW_AT : 98;
  const at = (moment: number): number => (Math.max(0, Math.min(length, worked(moment))) / length) * nowAt;
  const bars: Record<string, Bar[]> = Object.fromEntries(board.members.map((member) => [member.name, []]));
  const add = (member: string, bar: Bar): void => {
    (bars[member] ??= []).push(bar);
  };
  for (const span of board.lead) {
    if (span.what === "agreement") {
      add(LEAD, { key: `agreement-${span.from}`, text: "Agreement", kind: "done", left: at(span.from), width: at(span.to ?? end) - at(span.from) });
    }
  }
  for (const task of board.tasks) {
    task.spans.forEach((span, index) => {
      const open = span.to === null && run.live;
      const lastOne = index === task.spans.length - 1;
      add(task.worker, {
        key: `${task.id}-${index}`,
        text: index === 0 ? task.title : `${task.title}, again`,
        kind: open ? "now" : lastOne && (task.status === "failed" || task.status === "stopped") ? "failed" : "done",
        left: at(span.from),
        width: at(span.to ?? end) - at(span.from),
      });
    });
  }
  // What waits stands behind now, each after what it needs.
  const depth = (task: BoardTask, seen: readonly string[] = []): number => {
    const needs = waiting.filter((other) => task.needs.includes(other.id) && !seen.includes(other.id));
    return needs.length === 0 ? 0 : 1 + Math.max(...needs.map((other) => depth(other, [...seen, task.id])));
  };
  const slots = new Map<string, number>();
  const taken = new Map<string, number>();
  for (const task of [...waiting].sort((a, b) => depth(a) - depth(b))) {
    const slot = Math.max(depth(task), taken.get(task.worker) ?? 0);
    slots.set(task.id, slot);
    taken.set(task.worker, slot + 1);
  }
  const room = (98.5 - NOW_AT - 1.5) / Math.max(1, ...taken.values());
  for (const task of waiting) {
    add(task.worker, { key: task.id, text: task.title, kind: "waits", left: NOW_AT + 1.5 + (slots.get(task.id) ?? 0) * room, width: room - 0.5 });
  }
  const titleOf = (id: string): string => board.tasks.find((task) => task.id === id)?.title ?? "All of it";
  const joins = board.lead
    .filter((span) => span.what === "check" && span.task.length > 0)
    .map((span, index): Join => {
      const running = span.to === null && run.live;
      return {
        key: `${span.task}-${index}`,
        at: at(span.to ?? end),
        ok: !span.red,
        running,
        label: running ? `${titleOf(span.task)}: the checks run` : span.red ? `${titleOf(span.task)}: the checks failed` : `${titleOf(span.task)} joined, checks passed`,
      };
    });
  const row = (member: string): number => Math.max(0, board.members.findIndex((one) => one.name === member)) * ROW + ROW / 2;
  const curve = (x1: number, y1: number, x2: number, y2: number): string => {
    const [a, b] = [x1 * 10, x2 * 10];
    const middle = (a + b) / 2;
    const n = (value: number): string => String(Math.round(value * 10) / 10);
    return `M${n(a)} ${y1}C${n(middle)} ${y1} ${n(middle)} ${y2} ${n(b)} ${y2}`;
  };
  const agreed = board.lead.find((span) => span.what === "agreement" && span.to !== null);
  const links: string[] = [];
  for (const task of board.tasks) {
    const first = task.spans[0];
    const waits = bars[task.worker]?.find((bar) => bar.key === task.id && bar.kind === "waits");
    const begins = first !== undefined ? at(first.from) : waits?.left;
    if (begins === undefined) {
      continue;
    }
    // From what it needs, else from the agreement.
    const needed = task.needs
      .map((id) => board.lead.filter((span) => span.what === "check" && span.task === id && !span.red && span.to !== null).at(-1))
      .filter((span): span is BoardSpan => span !== undefined);
    const source = needed.length > 0 ? Math.max(...needed.map((span) => at(span.to ?? end))) : task.needs.length === 0 && agreed !== undefined ? at(agreed.to ?? end) : null;
    if (source !== null && source <= begins) {
      links.push(curve(source, row(LEAD), begins, row(task.worker)));
    }
    const done = task.spans.at(-1)?.to ?? null;
    const joined = board.lead.filter((span) => span.what === "check" && span.task === task.id && !span.red && span.to !== null).at(-1);
    if (done !== null && joined !== undefined && OVER.includes(task.status)) {
      links.push(curve(at(done), row(task.worker), at(joined.to ?? end), row(LEAD)));
    }
  }
  const ticks = [
    { at: 0, text: "start", now: false },
    ...stepsOf(length).map(({ ms, text }) => ({ at: (ms / length) * nowAt, text, now: false })),
    { at: nowAt, text: run.live ? "now" : "end", now: true },
  ];
  return { bars, joins, now: nowAt, ticks, links: links.join("") };
}

/** pathOf are the lead and the workers with a job, and the one that is open. */
export function pathOf(board: Board, open: string): readonly BoardMember[] {
  return board.members.filter((member) => member.name === LEAD || member.name === open || hasJob(board, member));
}

/**
 * pageNow is the worker whose page stands beside the chat: the one that works on
 * its page now, else the one that was there.
 */
export function pageNow(board: Board, shown: string): string {
  const makes = (member: BoardMember): boolean => member.state === "working" && hasPicture(member.page);
  const working = board.members.filter(makes);
  return working.length === 0 || working.some((member) => member.name === shown) ? shown : (working.at(-1)?.name ?? shown);
}
