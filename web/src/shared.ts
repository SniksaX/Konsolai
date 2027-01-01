// Projects: a name, a folder, rules and files that every session of the project
// knows. The readers of the API and the words of the page, without markup.

import { isRecord, readArray, readNumber, readText, readTrimmed } from "./read.ts";
import { sessionsOf } from "./sessionRows.ts";
import type { ProjectGroup, SessionKind, SessionSummary, SharedCard } from "./types.ts";
import { basename } from "./workspace.ts";

/** One project of GET /api/projects. */
export interface SharedProject {
  readonly id: number;
  readonly name: string;
  /** False for a folder that nobody gave a name. */
  readonly named: boolean;
  readonly folder: string;
  /** What sessions get: the notes, joined. */
  readonly rules: string;
  readonly notes: readonly string[];
  /** The providers that may read the files. */
  readonly hosts: readonly string[];
  readonly sessions: number;
  readonly files: number;
}

/** How a message uses a file. "none": the model cannot see pictures. */
export type FileUse = "whole" | "search" | "ask" | "none";

export interface SharedFile {
  readonly id: number;
  readonly name: string;
  readonly use: FileUse;
  /** The file holds the text of a PDF. */
  readonly pdf: boolean;
}

export interface ProjectDetail {
  readonly project: SharedProject;
  readonly files: readonly SharedFile[];
  readonly sessions: readonly SessionSummary[];
  /** The tokens of the rules and the files that go with each message. */
  readonly tokens: number;
}

export function readSharedProject(value: unknown): SharedProject | null {
  if (!isRecord(value)) {
    return null;
  }
  const id = readNumber(value["id"]);
  const name = readTrimmed(value["name"]);
  if (id === null || id <= 0 || name.length === 0) {
    return null;
  }
  return {
    id,
    name,
    named: value["named"] === true,
    folder: readTrimmed(value["folder"]),
    rules: readText(value["rules"]),
    notes: readArray(value["notes"]).filter((note): note is string => typeof note === "string" && note.length > 0),
    hosts: readArray(value["remote_hosts"]).filter((host): host is string => typeof host === "string" && host.length > 0),
    sessions: readNumber(value["sessions"]) ?? 0,
    files: readNumber(value["files"]) ?? 0,
  };
}

/** readSharedProjects reads GET /api/projects; null when it is no list. */
export function readSharedProjects(value: unknown): readonly SharedProject[] | null {
  if (!isRecord(value) || !Array.isArray(value["projects"])) {
    return null;
  }
  return value["projects"].map(readSharedProject).filter((project): project is SharedProject => project !== null);
}

const USES: readonly FileUse[] = ["whole", "search", "ask", "none"];

/** readProjectDetail reads GET /api/projects/{id}. The caller reads the sessions, as those of the sidebar. */
export function readProjectDetail(value: unknown, readSessions: (rows: unknown) => readonly SessionSummary[]): ProjectDetail | null {
  const project = isRecord(value) ? readSharedProject(value["project"]) : null;
  if (project === null || !isRecord(value)) {
    return null;
  }
  const files = readArray(value["files"]).flatMap((raw): readonly SharedFile[] => {
    const id = isRecord(raw) ? readNumber(raw["id"]) : null;
    const use = isRecord(raw) ? USES.find((known) => known === raw["use"]) : undefined;
    return isRecord(raw) && id !== null && use !== undefined ? [{ id, name: readText(raw["name"]), use, pdf: raw["pdf"] === true }] : [];
  });
  return { project, files, sessions: readSessions(value["sessions"]), tokens: readNumber(value["message_tokens"]) ?? 0 };
}

/**
 * holdsNothing says that a project is only a name. It counts what the server sent, not
 * what this page could read of it, because the answer decides about deleting.
 */
export function holdsNothing(value: unknown): boolean {
  const project = isRecord(value) ? readSharedProject(value["project"]) : null;
  if (project === null || !isRecord(value) || !Array.isArray(value["files"]) || !Array.isArray(value["sessions"])) {
    return false;
  }
  return value["files"].length + value["sessions"].length + project.files + project.sessions + project.notes.length + project.hosts.length === 0 && project.folder.length === 0 && project.rules.trim().length === 0;
}

/** readSharedCard reads what a question about shared files is about. */
export function readSharedCard(value: unknown): SharedCard | null {
  if (!isRecord(value)) {
    return null;
  }
  const project = readTrimmed(value["project"]);
  const host = readTrimmed(value["host"]);
  const files = readArray(value["files"]).filter((name): name is string => typeof name === "string" && name.length > 0);
  return project.length > 0 && host.length > 0 && files.length > 0 ? { project, host, files } : null;
}

// ---- the sidebar -------------------------------------------------------------

/** One title of the sidebar with what stands under it. */
export interface SideGroup {
  /** Names the group when it is folded or dragged: its folder, or its number. */
  readonly key: string;
  /** null: a folder that is no project yet, or "No project". */
  readonly id: number | null;
  readonly name: string;
  readonly folder: string;
  readonly depth: number;
  readonly sessions: readonly { readonly session: SessionSummary; readonly side: SessionKind }[];
}

export const NO_PROJECT = "none";

/**
 * byProject puts the sessions under their projects. groups are the folders in
 * the order of the user, and the group of the chats; the sessions of a search
 * are already chosen. First the projects without a folder, then the folders,
 * then what belongs to no project. A project that somebody made stands on both
 * sides, also without a session. A plain folder stands where it has sessions.
 */
export function byProject(
  groups: readonly ProjectGroup[],
  projects: readonly SharedProject[],
  sides: readonly SessionKind[],
  searching: boolean,
): readonly SideGroup[] {
  const folders = groups.filter((group) => group.chats !== true);
  const known = new Map(projects.map((project) => [project.id, project]));
  const atFolder = new Map(projects.filter((project) => project.folder.length > 0).map((project) => [project.folder, project]));
  const under = new Map<string, { readonly session: SessionSummary; readonly side: SessionKind }[]>();
  for (const group of groups) {
    const side: SessionKind = group.chats === true ? "chat" : "code";
    if (!sides.includes(side)) {
      continue;
    }
    const folder = group.workspace ?? group.id;
    for (const session of sessionsOf(group)) {
      // A row that the server has not sent yet has no number: its folder says it.
      const project = (session.project_id !== undefined ? known.get(session.project_id) : undefined) ?? (side === "code" ? atFolder.get(folder) : undefined);
      const key = project !== undefined ? keyOf(project) : side === "code" ? folder : NO_PROJECT;
      under.set(key, [...(under.get(key) ?? []), { session, side }]);
    }
  }
  const group = (key: string, id: number | null, name: string, folder: string, depth: number): SideGroup => ({ key, id, name, folder, depth, sessions: under.get(key) ?? [] });
  const made = (project: SharedProject): boolean => project.named || project.files > 0 || project.rules.trim().length > 0;
  const free = projects.filter((project) => project.folder.length === 0).sort((a, b) => a.name.localeCompare(b.name));
  const listed = new Set(folders.map((folder) => folder.workspace ?? folder.id));
  // A project whose folder has no session of its own is not in the list of folders.
  const away = projects.filter((project) => project.folder.length > 0 && !listed.has(project.folder));
  const shown = (one: SideGroup, always: boolean): boolean => one.sessions.length > 0 || (always && !searching);
  return [
    ...free.map((project) => group(keyOf(project), project.id, project.name, "", 0)).filter((one) => shown(one, true)),
    ...folders
      .map((folder) => {
        const path = folder.workspace ?? folder.id;
        const project = atFolder.get(path);
        return { project, one: group(path, project?.id ?? null, project?.name ?? folder.label ?? folder.name, path, folder.depth ?? 0) };
      })
      .filter(({ project, one }) => shown(one, sides.includes("code") || (project !== undefined && made(project))))
      .map(({ one }) => one),
    ...away.map((project) => group(project.folder, project.id, project.name, project.folder, 0)).filter((one) => shown(one, true)),
    ...[group(NO_PROJECT, null, "No project", "", 0)].filter((one) => one.sessions.length > 0),
  ];
}

function keyOf(project: SharedProject): string {
  return project.folder.length > 0 ? project.folder : `project:${project.id}`;
}

// ---- words ---------------------------------------------------------------------

function count(number: number, one: string, none: string): string {
  return number === 0 ? none : number === 1 ? `1 ${one}` : `${number} ${one}s`;
}

/** knowsText is "4 files, 3 lines of text". The text holds facts and rules. */
export function knowsText(project: SharedProject): string {
  const lines = project.rules.split("\n").filter((line) => line.trim().length > 0).length;
  return `${count(project.files, "file", "No files")}, ${lines === 0 ? "no text" : `${count(lines, "line", "")} of text`}`;
}

/** hasMasked says that the server saved the text with a mark in place of a secret. */
export function hasMasked(project: SharedProject | null): boolean {
  return project !== null && project.rules.includes("[REDACTED:");
}

/** noteTitle is the first line of a note. */
export function noteTitle(note: string): string {
  return (note.split("\n").find((line) => line.trim().length > 0) ?? "").trim();
}

/** noteLines is "3 lines", or "" for a note of one line. */
export function noteLines(note: string): string {
  const lines = note.split("\n").filter((line) => line.trim().length > 0).length;
  return lines > 1 ? `${lines} lines` : "";
}

/** noteHint is the line below the box for a new note. */
export function noteHint(text: string): string {
  return text.trim().length === 0 ? "The first line is the title." : "Enter saves it. Shift + Enter makes a new line.";
}

/** placeOfNote finds a note that the page saw at a place. It moves when another one is removed. -1: it is gone. */
export function placeOfNote(notes: readonly string[], at: number, was: string): number {
  return notes[at] === was ? at : notes.indexOf(was);
}

/** Text of notes that is not saved: the box, and a note that is open. No session gets it. */
export interface NoteDraft {
  readonly text: string;
  readonly open: { readonly at: number; readonly was: string; readonly text: string } | null;
}

export const NO_DRAFT: NoteDraft = { text: "", open: null };

/** draftKey names the draft of a project, or of one that is not made yet. */
export function draftKey(project: number | null, folder: string): string {
  return `konsolai.web.note.${project ?? `new:${folder}`}`;
}

export function readNoteDraft(storage: Pick<Storage, "getItem"> | null, key: string): NoteDraft {
  try {
    const value: unknown = JSON.parse(storage?.getItem(key) ?? "null");
    if (!isRecord(value)) {
      return NO_DRAFT;
    }
    const open = value["open"];
    const at = isRecord(open) ? readNumber(open["at"]) : null;
    return { text: readText(value["text"]), open: isRecord(open) && at !== null ? { at, was: readText(open["was"]), text: readText(open["text"]) } : null };
  } catch {
    return NO_DRAFT;
  }
}

/** writeNoteDraft keeps a draft for this tab. An open note without a change is none. */
export function writeNoteDraft(storage: Pick<Storage, "setItem" | "removeItem"> | null, key: string, draft: NoteDraft): void {
  try {
    if (draft.text.length === 0 && (draft.open === null || draft.open.text === draft.open.was)) {
      storage?.removeItem(key);
    } else {
      storage?.setItem(key, JSON.stringify(draft));
    }
  } catch {
    // Storage is closed in some private windows.
  }
}

/** followNotes keeps an open note at its place in new notes. When it is gone, its text goes into the box. */
export function followNotes(draft: NoteDraft, notes: readonly string[]): NoteDraft {
  if (draft.open === null) {
    return draft;
  }
  const at = placeOfNote(notes, draft.open.at, draft.open.was);
  if (at >= 0) {
    return at === draft.open.at ? draft : { ...draft, open: { ...draft.open, at } };
  }
  const kept = draft.open.text === draft.open.was ? "" : draft.open.text;
  return { text: [draft.text, kept].filter((text) => text.trim().length > 0).join("\n\n"), open: null };
}

export function fileUseText(use: FileUse, pdf = false): string {
  const how = { whole: "read whole", search: "searched", ask: "shown when asked", none: "the model sees no pictures" }[use];
  return pdf ? `text of the PDF, ${how}` : how;
}

/** tokensLine says what the text and the files add to every message. */
export function tokensLine(tokens: number): string {
  if (tokens <= 0) {
    return "Text, code, pictures and PDF";
  }
  const step = tokens >= 1000 ? 100 : 10;
  return `About ${Math.max(step, Math.round(tokens / step) * step).toLocaleString("en-US")} tokens go with each message`;
}

/** refusedText says why one file did not get in. */
export function refusedText(name: string, message: string): string {
  return /\.(docx?|xlsx?|pptx?|od[tsp]|rtf|pages|numbers|key)$/i.test(name) ? `${name} cannot be read yet. Save it as PDF first.` : `${name}: ${message}`;
}

/** newName is the name of a project that got a rule or a file before a name. */
export function newName(folder: string, taken: readonly string[]): string {
  const base = folder.length > 0 ? basename(folder) : "New project";
  const names = new Set(taken.map((name) => name.toLowerCase()));
  for (let number = 1; ; number += 1) {
    const name = number === 1 ? base : `${base} ${number}`;
    if (!names.has(name.toLowerCase())) {
      return name;
    }
  }
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** usedText is "Today", "Yesterday" or "Dec 23"; with the year when it is another one. */
export function usedText(session: SessionSummary, now: number): string {
  const at = typeof session.updated_at === "string" ? Date.parse(session.updated_at) : Number.NaN;
  if (!Number.isFinite(at)) {
    return "";
  }
  const day = new Date(now);
  day.setHours(0, 0, 0, 0);
  if (at >= day.getTime()) {
    return "Today";
  }
  day.setDate(day.getDate() - 1);
  if (at >= day.getTime()) {
    return "Yesterday";
  }
  const date = new Date(at);
  const text = `${MONTHS[date.getMonth()]} ${date.getDate()}`;
  return date.getFullYear() === new Date(now).getFullYear() ? text : `${text}, ${date.getFullYear()}`;
}

// ---- moving a session ------------------------------------------------------------

export interface MoveChoice {
  /** null: out of its project. */
  readonly to: number | null;
  readonly name: string;
  readonly note: string;
}

/**
 * moveChoices are the places a session can go to. A chat can stand by itself. A
 * coding session cannot: out of a project it goes back to the one of its folder.
 */
export function moveChoices(session: SessionSummary, projects: readonly SharedProject[]): readonly MoveChoice[] {
  const chat = session.kind === "chat";
  const current = projects.find((project) => project.id === session.project_id);
  const home = projects.find((project) => project.id === session.project_home);
  const choices: MoveChoice[] = projects
    .filter((project) => project !== current && project !== home)
    .map((project) => ({ to: project.id, name: `Move to ${project.name}`, note: knowsText(project) }));
  if (current !== undefined && (chat || session.project_home !== undefined)) {
    choices.push({
      to: null,
      name: `Take out of ${current.name}`,
      note: chat ? "It stays as a chat by itself" : `It goes back to ${home?.name ?? "the project of its folder"}`,
    });
  }
  return choices;
}

// ---- what a turn read ------------------------------------------------------------

export interface SharedSource {
  readonly name: string;
  /** The file was removed since. */
  readonly gone: boolean;
}

/** The shared files of one turn. */
export interface TurnShared {
  readonly project: number;
  readonly name: string;
  /** The project was deleted since. */
  readonly gone: boolean;
  readonly read: readonly SharedSource[];
  /** The host that was not allowed to read them, or "". */
  readonly refused: string;
}

const FOUND_FIRST = ["search", "ask", "whole"];

/** readTurnShared reads the record of a turn: what the model asked for stands before what always goes along. */
export function readTurnShared(value: unknown): TurnShared | null {
  const project = isRecord(value) ? readNumber(value["project"]) : null;
  if (project === null || !isRecord(value)) {
    return null;
  }
  const read = readArray(value["read"])
    .filter(isRecord)
    .filter((file) => readText(file["name"]).length > 0)
    .map((file) => ({ name: readText(file["name"]), gone: file["gone"] === true, rank: FOUND_FIRST.indexOf(readText(file["how"])) }))
    .sort((a, b) => a.rank - b.rank)
    .map(({ name, gone }) => ({ name, gone }));
  const refused = readTrimmed(value["refused"]);
  return read.length === 0 && refused.length === 0 ? null : { project, name: readTrimmed(value["name"]), gone: value["gone"] === true, read, refused };
}

// ---- the page after a reload -------------------------------------------------------

/** Which project page is open. id null: the page of a new one, for a folder or not. */
export interface OpenProject {
  readonly id: number | null;
  readonly folder: string;
}

export const OPEN_PROJECT_KEY = "konsolai.web.project";

export function readOpenProject(storage: Pick<Storage, "getItem"> | null): OpenProject | null {
  try {
    const value: unknown = JSON.parse(storage?.getItem(OPEN_PROJECT_KEY) ?? "null");
    if (!isRecord(value)) {
      return null;
    }
    return { id: readNumber(value["id"]), folder: readTrimmed(value["folder"]) };
  } catch {
    return null;
  }
}

export function writeOpenProject(storage: Pick<Storage, "setItem" | "removeItem"> | null, open: OpenProject | null): void {
  try {
    if (open === null) {
      storage?.removeItem(OPEN_PROJECT_KEY);
    } else {
      storage?.setItem(OPEN_PROJECT_KEY, JSON.stringify(open));
    }
  } catch {
    // Storage is closed in some private windows.
  }
}

// ---- the other tabs of this browser ----------------------------------------

const CHANNEL = "konsolai.projects";

/** tellTabs tells the other open tabs that a project, or the project of a session, changed. */
export function tellTabs(): void {
  if (typeof BroadcastChannel === "undefined") {
    return;
  }
  const channel = new BroadcastChannel(CHANNEL);
  channel.postMessage("changed");
  channel.close();
}

/** hearTabs calls changed for a change in another tab, until the returned function is called. */
export function hearTabs(changed: () => void): () => void {
  if (typeof BroadcastChannel === "undefined") {
    return () => undefined;
  }
  const channel = new BroadcastChannel(CHANNEL);
  channel.onmessage = changed;
  return () => {
    channel.close();
  };
}
