// The facts of the last question of a turn and of a command question: strict
// readers for what the server sends, and the words that the card in the chat
// and the Changes page share. The terminal says the same (internal/ui/questions.go).

import { withoutColors } from "./answerView.ts";
import { reveal } from "./format.ts";
import { isRecord } from "./read.ts";
import type {
  Access,
  CommandPlace,
  Decision,
  Question,
  Review,
  ReviewCheck,
  ReviewCommand,
  ReviewFile,
  ReviewFolder,
  ReviewInstall,
  ReviewItem,
  ReviewParts,
  ReviewStay,
} from "./types.ts";

// ---- readers ---------------------------------------------------------------

function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function count(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? Math.max(0, Math.trunc(value)) : 0;
}

function texts(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string" && item.length > 0) : [];
}

function list<T>(value: unknown, read: (item: Record<string, unknown>) => T | null): T[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.flatMap((item) => {
    const one = isRecord(item) ? read(item) : null;
    return one === null ? [] : [one];
  });
}

/** Keeps only what says something, like the server, so that a card can ask for undefined. */
function filled<T extends object>(value: T): T {
  return Object.fromEntries(
    Object.entries(value).filter(([, item]) => item !== undefined && item !== "" && item !== false && !(Array.isArray(item) && item.length === 0)),
  ) as T;
}

const FILE_KINDS: ReadonlySet<string> = new Set(["changed", "new", "deleted", "link", "packages"]);

function readFile(item: Record<string, unknown>): ReviewFile | null {
  const path = text(item["path"]);
  const kind = text(item["kind"]);
  if (path.length === 0) {
    return null;
  }
  return {
    path,
    kind: (FILE_KINDS.has(kind) ? kind : "changed") as ReviewFile["kind"],
    added: count(item["added"]),
    removed: count(item["removed"]),
    ...filled({
      files: count(item["files"]) || undefined,
      deleted: count(item["deleted"]) || undefined,
      test: item["test"] === true,
      approved: item["approved"] === true,
      runs_later: item["runs_later"] === true,
      why: text(item["why"]),
      scripts: text(item["scripts"]),
      hidden: text(item["hidden"]),
    }),
  };
}

function readItem(item: Record<string, unknown>): ReviewItem | null {
  const path = text(item["path"]);
  return path.length === 0
    ? null
    : {
        path,
        ...filled({
          text: text(item["text"]),
          added: count(item["added"]) || undefined,
          removed: count(item["removed"]) || undefined,
          approved: item["approved"] === true,
        }),
      };
}

function readParts(item: Record<string, unknown>): ReviewParts | null {
  const [why, what] = [text(item["why"]), text(item["what"])];
  const names = texts(item["names"]);
  return why.length + what.length === 0 ? null : { why, what, ...(names.length > 0 ? { names } : {}) };
}

function readFolder(item: Record<string, unknown>): ReviewFolder | null {
  const path = text(item["path"]);
  return path.length === 0
    ? null
    : {
        path,
        packages: count(item["packages"]),
        files: count(item["files"]),
        programs: count(item["programs"]),
        old: count(item["old"]),
        replaced: count(item["replaced"]),
        deleted: count(item["deleted"]),
      };
}

function readInstall(item: Record<string, unknown>): ReviewInstall {
  return {
    command: text(item["command"]),
    packages: count(item["packages"]),
    files: count(item["files"]),
    programs: count(item["programs"]),
    replaced: count(item["replaced"]),
    deleted: count(item["deleted"]),
    folders: list(item["folders"], readFolder),
    lock: list(item["lock"], readItem),
  };
}

function readStay(item: Record<string, unknown>): ReviewStay {
  return { path: text(item["path"]), why: text(item["why"]), text: text(item["text"]), command: text(item["command"]) };
}

/** readPlace accepts only the three places the server names. */
export function readPlace(value: unknown): CommandPlace | null {
  return value === "sealed" || value === "network" || value === "host" ? value : null;
}

function readCommand(item: Record<string, unknown>): ReviewCommand | null {
  const command = text(item["command"]);
  const place = readPlace(item["place"]);
  if (command.length === 0) {
    return null;
  }
  const exit = item["exit"];
  return {
    command,
    // A place nobody knows must not read like a safe one.
    place: place ?? "host",
    exit: typeof exit === "number" && Number.isFinite(exit) ? Math.trunc(exit) : 0,
    ...filled({
      no_exit: item["no_exit"] === true || typeof exit !== "number",
      note: text(item["note"]),
      partly: item["partly"] === true,
    }),
  };
}

function readCheck(value: unknown): ReviewCheck | null {
  if (!isRecord(value) || text(value["command"]).length === 0) {
    return null;
  }
  const result = text(value["result"]);
  const exit = value["exit"];
  return {
    command: text(value["command"]),
    again: value["again"] === true,
    result: result === "passed" || result === "failed" ? result : "unclear",
    text: text(value["text"]),
    exit: typeof exit === "number" && Number.isFinite(exit) ? Math.trunc(exit) : 0,
    ...(result === "passed" && value["failed_before"] === true ? { failed_before: true } : {}),
    ...filled({
      folder: text(value["folder"]),
      why: text(value["why"]),
      millis: count(value["millis"]) || undefined,
      output: text(value["output"]),
      notes: texts(value["notes"]),
    }),
  };
}

export function readReview(value: unknown): Review | null {
  if (!isRecord(value)) {
    return null;
  }
  const check = readCheck(value["check"]);
  return {
    added: count(value["added"]),
    removed: count(value["removed"]),
    packages: count(value["packages"]),
    ...(check !== null ? { check } : {}),
    ...filled({
      stopped: text(value["stopped"]),
      problem: text(value["problem"]),
      not_tested: text(value["not_tested"]),
      files: list(value["files"], readFile),
      installs: list(value["installs"], readInstall),
      parts: list(value["parts"], readParts),
      locks: list(value["locks"], readItem),
      stays: list(value["stays"], readStay),
      left_out: list(value["left_out"], readItem),
      links: text(value["links"]),
      refused: list(value["refused"], readItem),
      refused_parts: list(value["refused_parts"], readParts),
      conflicts: texts(value["conflicts"]),
      commands: list(value["commands"], readCommand),
      size: texts(value["size"]),
    }),
  };
}

/** A command question without its command cannot be drawn from facts: the text stays. */
export function readAccess(value: unknown): Access | null {
  if (!isRecord(value) || text(value["command"]).length === 0) {
    return null;
  }
  return {
    command: text(value["command"]),
    ...filled({
      folder: text(value["folder"]),
      network: value["network"] === true,
      host: value["host"] === true,
      no_sandbox: value["no_sandbox"] === true,
      install_scripts: value["install_scripts"] === true,
      why: text(value["why"]),
      notes: texts(value["notes"]),
      lent: list(value["lent"], readFile),
      unseen: texts(value["unseen"]),
      downloads: texts(value["downloads"]),
    }),
  };
}

// ---- words -----------------------------------------------------------------

export function countOf(n: number, one: string, many: string): string {
  return `${n} ${n === 1 ? one : many}`;
}

function sentence(value: string): string {
  return value.length === 0 ? value : value[0]!.toUpperCase() + value.slice(1);
}

/** shortTime is the time of a step, such as "0.7 s" or "1 min 5 s". */
export function shortTime(millis: number): string {
  if (millis < 59_950) {
    return `${(Math.max(0, millis) / 1000).toFixed(1)} s`;
  }
  const seconds = Math.round(millis / 1000);
  return `${Math.floor(seconds / 60)} min ${seconds % 60} s`;
}

/** The most names of one kind that a card lists, as the terminal does. */
const MAX_NAMES = 30;
const MAX_COMMANDS = 12;

function upTo(lines: readonly string[], most: number): string[] {
  return lines.length <= most ? [...lines] : [...lines.slice(0, most), `and ${lines.length - most} more`];
}

/** fileWords says what kind of change a file is, and what to know about it. */
export function fileWords(file: ReviewFile): string {
  const words: string[] = [file.kind];
  const [approved, hidden, why, files] = [file.approved === true, file.hidden ?? "", file.why ?? "", file.files ?? 0];
  if (file.test === true) {
    words.push("test file");
  }
  if (files > 0 && hidden.length === 0) {
    words[0] = `${file.kind} folder`;
    words.push("not shown");
  } else if (hidden.length > 0) {
    words.push(approved ? hidden : `not shown: ${hidden}`);
  }
  if (approved && hidden.length === 0) {
    words.push("you approved it");
  } else if (!approved && why.length > 0) {
    words.push(why, "it needs a yes of its own");
  }
  if (file.runs_later === true && why.length === 0 && files === 0) {
    words.push("runs or steers something later");
  }
  if ((file.deleted ?? 0) > 0) {
    words.push(`${file.deleted} deleted`);
  }
  return words.join(", ");
}

/** One line of a card: a name, words, and at the right lines or a number of files. */
export interface FactRow {
  readonly name: string;
  readonly text: string;
  readonly added: number;
  readonly removed: number;
  readonly files: number;
  /** More about this row, one line each. */
  readonly below: readonly string[];
  /** The name is a file of the question, so a click can open its diff. */
  readonly file: boolean;
}

function row(name: string, words: string, more: Partial<FactRow> = {}): FactRow {
  return { name, text: words, added: 0, removed: 0, files: 0, below: [], file: false, ...more };
}

export function fileRow(file: ReviewFile): FactRow {
  return row(file.path, fileWords(file), { added: file.added, removed: file.removed, files: file.files ?? 0, file: (file.files ?? 0) === 0 });
}

function lockText(item: ReviewItem): string {
  return [item.text ?? "", item.approved === true ? "you approved it" : ""].filter((part) => part.length > 0).join(", ");
}

function lockRow(item: ReviewItem): FactRow {
  return row(item.path, lockText(item), { added: item.added ?? 0, removed: item.removed ?? 0 });
}

/** installRows says what each install brought: its folders, the command, and always the lock file. */
export function installRows(installs: readonly ReviewInstall[]): FactRow[] {
  return installs.flatMap((install) => {
    const rows = (install.folders ?? []).map((folder) => {
      const old: string[] = [];
      if ((folder.old ?? 0) > 0) {
        const what = [
          (folder.replaced ?? 0) > 0 ? `${countOf(folder.replaced ?? 0, "file", "files")} replaced` : "",
          (folder.deleted ?? 0) > 0 ? `${folder.deleted} deleted` : "",
        ].filter((part) => part.length > 0);
        old.push(
          `${countOf(folder.old ?? 0, "package was", "packages were")} there before${what.length > 0 ? `: ${what.join(", ")}` : ""}`,
        );
      }
      return row(
        folder.path,
        [countOf(folder.packages, "package", "packages"), folder.programs > 0 ? countOf(folder.programs, "program", "programs") : ""]
          .filter((part) => part.length > 0)
          .join(", "),
        { files: folder.files, below: old },
      );
    });
    const locks = (install.lock ?? []).map(lockRow);
    if (rows.length === 0 && locks.length === 0) {
      // Nobody may have to guess what an install left.
      rows.push(row("installed", countOf(install.packages, "package", "packages"), { files: install.files }));
    }
    const all = [...rows, ...locks];
    const from = rows.length > 0 ? rows.length - 1 : 0;
    const by = all[from] as FactRow;
    all[from] = { ...by, below: [...by.below, `${install.command}, which you approved`] };
    return all;
  });
}

export function partLines(parts: readonly ReviewParts[] | undefined): string[] {
  return (parts ?? []).map((part) => {
    const names = part.names ?? [];
    if (names.length === 1) {
      return `${names[0]}, ${part.what} (${part.why})`;
    }
    return `${part.what} (${part.why})${names.length > 0 ? `: ${upTo(names, MAX_NAMES).join(", ")}` : ""}`;
  });
}

export function itemLines(items: readonly ReviewItem[]): string[] {
  return upTo(
    items.map((item) => `${item.path} (${item.text ?? ""})`),
    MAX_NAMES,
  );
}

const TOOL_CACHE = "tool cache";

function cachesText(caches: readonly ReviewItem[]): string {
  const folders = new Map<string, string[]>();
  for (const cache of caches) {
    const path = cache.path.replace(/\/+$/, "");
    const cut = path.lastIndexOf("/") + 1;
    folders.set(path.slice(0, cut), [...(folders.get(path.slice(0, cut)) ?? []), path.slice(cut)]);
  }
  return [...folders]
    .map(([folder, names]) => {
      const where = folder.length > 0 ? ` in ${folder.replace(/\/+$/, "")}` : "";
      return `${countOf(names.length, "tool cache", "tool caches")}${where} (${names.join(", ")})`;
    })
    .join(", ");
}

export type Tone = "ok" | "bad" | "warn" | "ask";

/** How the check ended and on what it ran. */
export interface CheckFacts {
  readonly tone: Tone;
  /** The command, or "" when it stands on a line of its own because it can look like a result. */
  readonly name: string;
  readonly head: string;
  /** The command that got no place in the first line. */
  readonly command: string;
  readonly exit: string;
  readonly time: string;
  readonly lines: readonly string[];
  /** The last lines of what it printed, as they are. */
  readonly output: string;
  readonly notes: readonly string[];
}

export function checkFacts(check: ReviewCheck): CheckFacts {
  const odd = /[#"'\n]/.test(check.command) || check.command.includes(": ") || check.command.length > 120;
  const folder = (check.folder ?? "").length > 0 ? ` in ${check.folder}` : "";
  const how = check.text.split(" in the sandbox")[0] ?? "";
  const said = check.again
    ? check.result === "passed" || how === "FAILED"
      ? `${how.toLowerCase()} on exactly these files${check.failed_before === true ? "; it failed earlier in this turn" : ""}`
      : `ran on exactly these files: ${how.replace(/;$/, "")}`
    : `was not run again: ${check.why ?? ""}`;
  return {
    tone: check.result === "passed" ? "ok" : check.result === "failed" ? "bad" : "warn",
    name: odd ? "" : check.command,
    head: `${odd ? "The check" : ""}${folder} ${said}`.trim(),
    command: odd ? check.command : "",
    exit: check.again && check.exit !== 0 ? `exit ${check.exit}` : "",
    time: check.again && (check.millis ?? 0) > 0 ? shortTime(check.millis ?? 0) : "",
    lines: !check.again && check.text.length > 0 ? [`Result: ${check.text}`] : [],
    output: withoutColors(check.output ?? "").replace(/\n+$/, ""),
    notes: check.notes ?? [],
  };
}

/** One command the user must know more about than that it passed in the sealed copy. */
export interface CommandFact {
  readonly command: string;
  readonly exit: string;
  readonly tone: Tone;
  readonly place: string;
  readonly note: string;
}

export interface CommandFacts {
  readonly counts: string;
  readonly named: readonly CommandFact[];
  /** Ran without these changes or some of them, so none of them is a check. */
  readonly partly: readonly CommandFact[];
  readonly more: number;
  readonly morePartly: number;
}

function commandFact(command: ReviewCommand): CommandFact {
  return {
    command: command.command,
    exit: command.no_exit === true ? "exit ?" : `exit ${command.exit}`,
    tone: command.no_exit === true ? "warn" : command.exit !== 0 ? "bad" : "ok",
    place: command.place === "network" ? "network" : command.place === "host" ? "outside the sandbox" : "",
    note: (command.note ?? "").replace(/\s+/g, " ").trim(),
  };
}

export function commandFacts(commands: readonly ReviewCommand[] | undefined): CommandFacts | null {
  if (commands === undefined || commands.length === 0) {
    return null;
  }
  const at = (place: CommandPlace): number => commands.filter((command) => command.place === place).length;
  const partly = commands.filter((command) => command.partly === true);
  const named = commands.filter(
    (command) =>
      command.partly !== true && (command.exit !== 0 || command.no_exit === true || (command.note ?? "").length > 0 || command.place !== "sealed"),
  );
  const counts = [
    [at("sealed"), "in the sealed copy"],
    [at("network"), "with network that you allowed"],
    [at("host"), "outside the sandbox"],
  ] as const;
  return {
    counts: counts.flatMap(([n, where]) => (n > 0 ? [`${n} ${where}`] : [])).join(", "),
    named: named.slice(0, MAX_COMMANDS).map(commandFact),
    partly: partly.slice(0, MAX_COMMANDS).map(commandFact),
    more: Math.max(0, named.length - MAX_COMMANDS),
    morePartly: Math.max(0, partly.length - MAX_COMMANDS),
  };
}

/** A headline with lines below it, such as what is not kept in any case. */
export interface FactList {
  readonly title: string;
  readonly tone: Tone | null;
  readonly lines: readonly string[];
}

/** Everything the last question says, in the order of the card. */
export interface ReviewFacts {
  readonly alerts: readonly string[];
  readonly check: CheckFacts | null;
  readonly notTested: string;
  readonly files: readonly FactRow[];
  readonly installed: readonly FactRow[];
  readonly links: string;
  readonly lists: readonly FactList[];
  readonly locks: readonly FactRow[];
  readonly stays: { readonly texts: readonly string[]; readonly command: string } | null;
  readonly commands: CommandFacts | null;
  readonly caches: string;
}

export function reviewFacts(review: Review, canKeep: boolean): ReviewFacts {
  const stopped = review.stopped ?? "";
  const conflicts = review.conflicts ?? [];
  const alerts: string[] = [];
  if ((review.problem ?? "").length > 0) {
    alerts.push(`Nothing was copied: ${review.problem}`);
  }
  if (stopped.length > 0 && (conflicts.length > 0 || !canKeep)) {
    alerts.push(`Stopped: ${stopped}.`);
  }
  const caches = (review.left_out ?? []).filter((item) => item.text === TOOL_CACHE);
  const links = (review.left_out ?? []).filter((item) => item.text !== TOOL_CACHE);
  const stays = review.stays ?? [];
  const lists: FactList[] = [
    { title: "These also changed in your project:", tone: "bad", lines: conflicts },
    { title: "Other parts of the installed packages, not shown, you approved them:", tone: null, lines: partLines(review.parts) },
    { title: "Links to other packages in node_modules that are left out:", tone: null, lines: itemLines(links) },
    { title: "Not kept in any case:", tone: null, lines: [...partLines(review.refused_parts), ...itemLines(review.refused ?? [])] },
  ];
  return {
    alerts,
    check: review.check === undefined ? null : checkFacts(review.check),
    notTested: review.check === undefined ? (review.not_tested ?? "").trim() : "",
    files: (review.files ?? []).map(fileRow),
    installed: installRows(review.installs ?? []),
    links: review.links === undefined ? "" : `Among them: ${review.links}.`,
    lists: lists.filter((entry) => entry.lines.length > 0),
    locks: (review.locks ?? []).map(lockRow),
    stays:
      stays.length === 0
        ? null
        : { texts: stays.map((stay) => stay.text), command: [...new Set(stays.map((stay) => stay.command))].join(" && ") },
    commands: commandFacts(review.commands),
    caches: caches.length === 0 ? "" : cachesText(caches),
  };
}

/** One answer of a card. Only one of them is the main button. */
export interface AnswerButton {
  readonly decision: Decision;
  readonly label: string;
  readonly main: boolean;
}

export interface ReviewHead {
  readonly title: string;
  readonly tone: Tone;
  readonly buttons: readonly AnswerButton[];
}

/**
 * reviewHead picks the title, the edge and the buttons of the last question.
 * Keeping is never the main button after a failed check or a stopped turn, and
 * only an answer that the core offers gets a button. Keep nothing always works.
 */
export function reviewHead(question: Question): ReviewHead {
  const review = question.review;
  const offers = (decision: Decision): boolean => question.choices.some((choice) => choice.decision === decision);
  const canKeep = offers("approve");
  const failed = review?.check?.result === "failed";
  const stopped = review?.stopped ?? "";
  let title = question.title.length > 0 ? question.title : "Keep these changes?";
  let tone: Tone = "ask";
  if (review !== undefined) {
    title = "Keep these changes?";
    if ((review.conflicts ?? []).length > 0) {
      [tone, title] = ["bad", "Your project changed too, so nothing can be copied. Change something, or drop the changes?"];
    } else if (!canKeep) {
      [tone, title] = ["warn", "No file is left to keep. Change something, or drop the changes?"];
    } else if (stopped.length > 0) {
      [tone, title] = ["bad", `Stopped: ${stopped}. Keep the changes so far?`];
    } else if (failed) {
      [tone, title] = ["bad", "The check failed. Keep the changes so far?"];
    } else if (review.check?.result !== "passed") {
      tone = "warn";
    }
  }
  const anyway = failed || stopped.length > 0;
  const main: Decision = canKeep && !anyway ? "approve" : offers("continue") ? "continue" : "change";
  const order: readonly (readonly [Decision, string])[] = [
    ["reject", "Keep nothing"],
    ["change", "Change something"],
    ["approve", anyway ? "Keep anyway" : "Keep all"],
    ["continue", "Go on"],
  ];
  const buttons = order
    .filter(([decision]) => decision === "reject" || offers(decision))
    .map(([decision, label]) => ({ decision, label, main: decision === main }));
  return { title, tone, buttons: [...buttons.filter((button) => !button.main), ...buttons.filter((button) => button.main)] };
}

/** Everything a command question says, in the order of the card. */
export interface AccessFacts {
  readonly title: string;
  readonly tone: Tone;
  readonly command: string;
  readonly folder: string;
  readonly facts: readonly string[];
  readonly lent: readonly FactRow[];
  readonly lists: readonly FactList[];
  readonly warnings: readonly string[];
  readonly notes: readonly string[];
}

/** The marks of notes that are no warning (internal/interaction/review.go). */
const INSTALL_WAITS = "The last question of this turn covers what it installs, in one line.";
const NO_ENV_FILES = "It cannot read ";

export function accessFacts(access: Access): AccessFacts {
  const facts: string[] = [];
  let title = "Run this command outside the sandbox?";
  let tone: Tone = "bad";
  if (access.no_sandbox === true) {
    title = "Run this command without a sandbox?";
    facts.push(`No sandbox on this machine: ${access.why ?? ""}.`);
  } else if (access.network === true && access.host !== true) {
    [title, tone] = ["Allow the network for one command?", "warn"];
    facts.push("It gets the whole network, including this machine, and can send project files out.");
  } else if ((access.why ?? "").length > 0) {
    facts.push(`${sentence(access.why ?? "")}.`);
  }
  if (access.host === true) {
    facts.push("It has your full access to files and network.");
  }
  if (access.install_scripts === true) {
    facts.push("It can run install scripts of the packages.");
  }
  const notes = access.notes ?? [];
  const quiet = (note: string): boolean => note === INSTALL_WAITS || note.startsWith(NO_ENV_FILES);
  const lent = access.lent ?? [];
  const lists: FactList[] = [
    {
      title: "This can run with network:",
      tone: null,
      lines: lent.flatMap((file) => ((file.scripts ?? "").length > 0 ? [`${file.path}: ${file.scripts}`] : [])),
    },
    { title: "It does not see these waiting changes, and cannot overwrite them:", tone: null, lines: access.unseen ?? [] },
    { title: "It does not see these files of earlier downloads, and can replace them:", tone: null, lines: access.downloads ?? [] },
  ];
  return {
    title,
    tone,
    command: access.command,
    folder: access.folder ?? "",
    facts,
    lent: lent.map(fileRow),
    lists: lists.filter((entry) => entry.lines.length > 0),
    warnings: notes.filter((note) => !quiet(note)),
    notes: notes
      .filter(quiet)
      .map((note) => (note === INSTALL_WAITS ? "What it installs waits in the sealed copy. It is part of the question at the end." : note)),
  };
}

/** What a yes for all never answers, in the words of the terminal. */
export const STILL_ASKS =
  "Konsolai still asks about the network, commands outside the sandbox, files that run code later, files outside the plan or the project, running a file that was just written, a remote model, private MCP results and what to keep at the end.";

/** waitingText says in the sidebar what a session waits for. */
export function waitingText(question: Question): string {
  switch (question.kind) {
    case "keep_files": {
      const files = question.review?.files?.length ?? 0;
      const packages = question.review?.packages ?? 0;
      const what = files > 0 ? countOf(files, "file", "files") : packages > 0 ? countOf(packages, "package", "packages") : "";
      return what.length === 0 ? "Changes wait for your yes" : `${what} ${/^1 /.test(what) ? "waits" : "wait"} for your yes`;
    }
    case "host_command": {
      const access = question.access;
      if (access === undefined) {
        return "Asks about a command";
      }
      return access.network === true && access.host !== true && access.no_sandbox !== true
        ? "Asks for the network"
        : "Asks to run a command outside the sandbox";
    }
    case "plan_approval":
      return "Plan ready for you";
    case "clarify":
      return "Asks what you mean";
    default:
      return typeof question.title === "string" && question.title.length > 0 ? reveal(question.title) : "Waits for your answer";
  }
}
