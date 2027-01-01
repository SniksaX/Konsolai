// The facts of the last question of a turn and of a command question: strict
// readers for what the server sends, and the words that the card in the chat
// and the Changes page share. Each fact of the terminal (internal/ui/questions.go)
// is on the card or on the Changes page.

import { withoutColors } from "./answerView.ts";
import { diffWords, parseUnifiedDiff, plainName, splitDiffs } from "./diff.ts";
import { isRecord } from "./read.ts";
import type {
  Access,
  CommandPlace,
  Decision,
  Question,
  Review,
  ReviewCheck,
  ReviewCommand,
  ReviewExtra,
  ReviewFile,
  ReviewFolder,
  ReviewInstall,
  ReviewItem,
  ReviewLook,
  ReviewParts,
  ReviewStay,
  ReviewView,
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
      matters: text(item["matters"]),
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

/** One that cannot be read keeps its place, because the answer counts them. */
function readExtra(item: Record<string, unknown>): ReviewExtra {
  const names = texts(item["names"]);
  return {
    folder: text(item["folder"]) || "a folder",
    files: Math.max(count(item["files"]), names.length),
    command: text(item["command"]),
    names,
    ...filled({
      tests: item["tests"] === true,
      no_diff: count(item["no_diff"]) || undefined,
      left: count(item["left"]) || undefined,
      network: item["network"] === true,
      ignored: item["ignored"] === true,
    }),
  };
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

/** readMatters reads the files of a question with groups that come first. */
export function readMatters(value: unknown): readonly ReviewFile[] {
  return list(value, readFile) ?? [];
}

function readView(item: Record<string, unknown>): ReviewView | null {
  const name = text(item["name"]);
  const hash = text(item["hash"]);
  return name.length === 0
    ? null
    : {
        name,
        width: count(item["width"]),
        ...(/^[0-9a-f]+$/.test(hash) ? { hash, picture_width: count(item["picture_width"]), picture_height: count(item["picture_height"]) } : {}),
      };
}

/** Without a reason and without a screen it says nothing. */
function readLook(value: unknown): ReviewLook | null {
  if (!isRecord(value)) {
    return null;
  }
  const look: ReviewLook = filled({
    why: text(value["why"]),
    output: text(value["output"]),
    page: text(value["page"]),
    found: texts(value["found"]),
    notes: texts(value["notes"]),
    views: list(value["views"], readView),
    millis: count(value["millis"]) || undefined,
  });
  return look.why === undefined && look.views === undefined ? null : look;
}

export function readReview(value: unknown): Review | null {
  if (!isRecord(value)) {
    return null;
  }
  const check = readCheck(value["check"]);
  const look = readLook(value["look"]);
  return {
    added: count(value["added"]),
    removed: count(value["removed"]),
    packages: count(value["packages"]),
    ...(check !== null ? { check } : {}),
    ...(look !== null ? { look } : {}),
    ...filled({
      stopped: text(value["stopped"]),
      same_again: value["same_again"] === true,
      not_whole: text(value["not_whole"]),
      by_user: value["by_user"] === true,
      part: text(value["part"]),
      problem: text(value["problem"]),
      not_tested: text(value["not_tested"]),
      files: list(value["files"], readFile),
      extras: list(value["extras"], readExtra),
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

/** fileWords says what kind of change a file is, and what to know about it. Its matters stand before these words. */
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
    words.push(...(why.length > 0 ? [why] : []), "you approved it");
  } else if (!approved && why.length > 0) {
    words.push(why, "it needs a yes of its own");
  }
  if (file.runs_later === true && why.length === 0 && files === 0 && !(file.matters ?? "").startsWith("can run code later")) {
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
  /** Why to look at it first, or "". It has the color of a warning. */
  readonly matters: string;
  readonly text: string;
  readonly added: number;
  readonly removed: number;
  readonly files: number;
  readonly kind: ReviewFile["kind"];
  /** It says more than that it changed, so it never disappears in a group. */
  readonly own: boolean;
}

function row(name: string, words: string, more: Partial<FactRow> = {}): FactRow {
  return { name, matters: "", text: words, added: 0, removed: 0, files: 0, kind: "changed", own: false, ...more };
}

function fileRow(file: ReviewFile): FactRow {
  const matters = file.matters ?? "";
  const own = file.runs_later === true || matters.length > 0 || (file.why ?? "").length > 0 || (file.hidden ?? "").length > 0 || (file.files ?? 0) > 0;
  return row(file.path, fileWords(file), { matters, added: file.added, removed: file.removed, files: file.files ?? 0, kind: file.kind, own });
}

/** One extra: a line of the question with its own yes, and its files on the Changes page. */
export interface ExtraFacts {
  /** The answer keep_some names it with this number. */
  readonly number: number;
  readonly tests: boolean;
  readonly name: string;
  readonly text: string;
  /** Such as "client/dist/index.html". */
  readonly paths: readonly string[];
  readonly more: number;
}

/** The words of sandbox.Extra.About. */
export function extraFacts(extras: readonly ReviewExtra[] | undefined): readonly ExtraFacts[] {
  return (extras ?? []).map((item, index) => ({
    number: index + 1,
    tests: item.tests === true,
    name: item.folder,
    text: words(
      countOf(item.files, "file", "files"),
      item.command.length > 0 ? `made by ${item.command}${item.network === true ? " with network" : ""}` : "",
      item.ignored === true ? "git ignores it" : "",
      (item.no_diff ?? 0) === 0 ? "" : item.files === 1 ? "no diff can show it" : `no diff can show ${item.no_diff} of them`,
      (item.left ?? 0) > 0 ? `${item.left} more cannot be copied` : "",
    ),
    paths: item.names,
    more: item.files - item.names.length,
  }));
}

/** fileRows are the files of a question. A diff that no fact names gets a row too, so nothing is lost. */
export function fileRows(question: Pick<Question, "review" | "matters" | "diff">): readonly FactRow[] {
  const rows = (question.review?.files ?? question.matters ?? []).map(fileRow);
  // The files of an extra have one line for all of them.
  const extras = extraFacts(question.review?.extras).flatMap((item) => item.paths);
  const names = new Set([...rows.map((item) => item.name), ...extras].map(plainName));
  const others = splitDiffs(question.diff ?? "").filter((entry) => !names.has(entry.path));
  return [
    ...rows,
    ...others.map((entry) => {
      const { added, removed } = parseUnifiedDiff(entry.diff);
      return row(entry.path, diffWords(entry.diff), { added, removed, own: true });
    }),
  ];
}

/** One group of a question with groups: its words, its file with a diff if it has one, and its lines of the detail. */
export interface KeepGroup {
  readonly text: string;
  readonly row: FactRow | null;
  readonly lines: string;
}

export interface KeepGroups {
  readonly groups: readonly KeepGroup[];
  /** Files with a diff that belong to no single group. */
  readonly first: readonly FactRow[];
  /** What of the detail belongs to no group. */
  readonly rest: string;
}

/**
 * keepGroups puts what a question says about each group next to it, so that
 * each file stands there once. In the detail a group begins with its number, as
 * in "2. dist/", and its lines are indented.
 */
export function keepGroups(question: Pick<Question, "options" | "matters" | "diff" | "detail">): KeepGroups {
  const options = question.options ?? [];
  const rows = fileRows({ matters: question.matters ?? [], diff: question.diff ?? "" });
  const rowOf = options.map((text) => rows.find((item) => text.startsWith(`${item.name} · `)) ?? null);
  const lines: string[][] = options.map(() => []);
  const rest: string[] = [];
  let into = rest;
  for (const line of question.detail.split("\n")) {
    if (!line.startsWith(" ")) {
      const [, number = "0", name = ""] = /^(\d+)\. (.+)$/.exec(line) ?? [];
      into = lines[Number(number) - 1] ?? rest;
      if (into !== rest && options[Number(number) - 1]?.startsWith(name) === true) {
        continue; // the group itself says its name
      }
    }
    into.push(into === rest ? line : line.trim());
  }
  return {
    groups: options.map((text, index) => ({ text, row: rowOf[index] ?? null, lines: (lines[index] ?? []).join("\n") })),
    first: rows.filter((item) => !rowOf.includes(item)),
    rest: rest.join("\n").trimEnd(),
  };
}

/** The files of one top folder, folded into one row. */
export interface FileGroup {
  readonly name: string;
  readonly text: string;
  readonly added: number;
  readonly removed: number;
  readonly rows: readonly FactRow[];
}

/** More files than this get one row for each top folder. */
const MAX_ROWS = 12;

/** The folder that all the paths share, such as "client/src". */
function sharedFolder(paths: readonly string[]): string {
  let shared = (paths[0] ?? "").split("/").slice(0, -1);
  for (const path of paths) {
    const parts = path.split("/").slice(0, -1);
    const end = shared.findIndex((part, index) => part !== parts[index]);
    shared = end < 0 ? shared : shared.slice(0, end);
  }
  return shared.join("/");
}

function groupText(rows: readonly FactRow[]): string {
  const kinds = new Map<string, number>();
  for (const item of rows) {
    kinds.set(item.kind, (kinds.get(item.kind) ?? 0) + 1);
  }
  if (kinds.size === 1) {
    return `${rows.length} ${rows[0]!.kind} files`;
  }
  return `${rows.length} files, ${[...kinds].map(([kind, n]) => `${n} ${kind}`).join(", ")}`;
}

/** groupFiles folds many files by folder. A file that runs code later or that says more stays a row of its own. */
export function groupFiles(rows: readonly FactRow[]): readonly (FactRow | FileGroup)[] {
  if (rows.length <= MAX_ROWS) {
    return rows;
  }
  const top = (item: FactRow): string | null => {
    const path = plainName(item.name);
    return item.own || !path.includes("/") ? null : path.slice(0, path.indexOf("/"));
  };
  const folders = new Map<string, FactRow[]>();
  for (const item of rows) {
    const folder = top(item);
    if (folder !== null) {
      folders.set(folder, [...(folders.get(folder) ?? []), item]);
    }
  }
  return rows.flatMap((item): readonly (FactRow | FileGroup)[] => {
    const all = folders.get(top(item) ?? "") ?? [];
    if (top(item) === null || all.length < 2) {
      return [item];
    }
    if (all[0] !== item) {
      return [];
    }
    return [
      {
        name: sharedFolder(all.map((one) => plainName(one.name))),
        text: groupText(all),
        added: all.reduce((sum, one) => sum + one.added, 0),
        removed: all.reduce((sum, one) => sum + one.removed, 0),
        rows: all,
      },
    ];
  });
}

// ---- packages

const SCRIPTS = /, (\d+) with an install script\b/;

/** scriptsOf counts the packages with an install script in what the core says about a lock file. */
function scriptsOf(items: readonly ReviewItem[]): number {
  return items.reduce((sum, item) => sum + Number(SCRIPTS.exec(item.text ?? "")?.[1] ?? 0), 0);
}

function scriptsText(n: number, one = "", many = ""): string {
  return n === 0 ? "" : n === 1 ? `1 ${one}runs code when it is installed` : `${n} ${many}run code when they are installed`;
}

function words(...parts: readonly string[]): string {
  return parts.filter((part) => part.length > 0).join(", ");
}

function folderOf(path: string): string {
  const name = plainName(path).replace(/\/+$/, "");
  return name.slice(0, name.lastIndexOf("/") + 1);
}

/** homeOf finds the folder of packages that a lock file stands beside, or -1. */
function homeOf(lock: ReviewItem, folders: readonly ReviewFolder[]): number {
  return folders.findIndex((folder) => folderOf(folder.path) === folderOf(lock.path));
}

/** packageRows is one row for each folder of packages, and for a lock file that stands beside none. */
export function packageRows(review: Review): readonly FactRow[] {
  const installs = (review.installs ?? []).flatMap((install) => {
    const [folders, locks] = [install.folders ?? [], install.lock ?? []];
    const rows = folders.map((folder, index) => {
      const scripts = scriptsOf(locks.filter((lock) => homeOf(lock, folders) === index));
      return row(folder.path, words(countOf(folder.packages, "package", "packages"), scriptsText(scripts)));
    });
    const alone = locks.filter((lock) => homeOf(lock, folders) < 0).map((lock) => lockRow(lock, "lock file"));
    // Nobody may have to guess what an install left.
    const nothing = folders.length + locks.length === 0 ? [row("installed", countOf(install.packages, "package", "packages"))] : [];
    return [...rows, ...alone, ...nothing];
  });
  const parts = (review.parts ?? []).map((part) => part.what);
  return [
    ...installs,
    ...(review.locks ?? []).map((lock) => lockRow(lock, "lock file, left by a command with network")),
    ...(parts.length > 0 ? [row("other parts of packages", words(...parts, "you approved them"))] : []),
  ];
}

function lockRow(lock: ReviewItem, what: string): FactRow {
  return row(lock.path, words(what, scriptsText(scriptsOf([lock]), "package ", "packages ")), { added: lock.added ?? 0, removed: lock.removed ?? 0 });
}

/** A lock file on the Changes page, with what it lists. */
export interface LockFact {
  readonly name: string;
  readonly text: string;
  readonly added: number;
  readonly removed: number;
}

function lockFact(item: ReviewItem): LockFact {
  // How many run code has a sentence of its own.
  const text = words((item.text ?? "").replace(SCRIPTS, ""), item.approved === true ? "you approved it" : "");
  return { name: item.path, text, added: item.added ?? 0, removed: item.removed ?? 0 };
}

/** What one folder of packages got, for the Changes page. */
export interface PackageFacts {
  readonly name: string;
  /** The number at the right side of its name in the list of files. */
  readonly size: string;
  readonly command: string;
  readonly lines: readonly string[];
  /** Says how many packages run code when they are installed, or is "". */
  readonly runs: string;
  readonly locks: readonly LockFact[];
}

export function packageFacts(installs: readonly ReviewInstall[]): readonly PackageFacts[] {
  return installs.flatMap((install) => {
    const locks = install.lock ?? [];
    const folders = install.folders ?? [];
    const all: readonly ReviewFolder[] = folders.length > 0 ? folders : [{ ...install, path: "" }];
    return all.map((folder, index): PackageFacts => {
      const mine = locks.filter((lock) => Math.max(0, homeOf(lock, folders)) === index);
      const packages = countOf(folder.packages, "package", "packages");
      const old = words(
        (folder.replaced ?? 0) > 0 ? `${countOf(folder.replaced ?? 0, "file", "files")} replaced` : "",
        (folder.deleted ?? 0) > 0 ? `${folder.deleted} deleted` : "",
      );
      const before = (folder.old ?? 0) > 0 ? `${countOf(folder.old ?? 0, "package was", "packages were")} there before` : "";
      const what = [countOf(folder.files, "file", "files"), ...(folder.programs > 0 ? [countOf(folder.programs, "program", "programs")] : [])];
      const runs = scriptsText(scriptsOf(mine), "package ", "packages ");
      return {
        name: folder.path.length > 0 ? folder.path : "installed",
        size: packages,
        command: install.command,
        lines: [`${packages} with ${what.join(" and ")}.`, before.length + old.length > 0 ? `${[before, old].filter((part) => part.length > 0).join(": ")}.` : ""].filter(
          (line) => line.length > 0,
        ),
        runs: runs.length > 0 ? `${runs}.` : "",
        locks: mine.map(lockFact),
      };
    });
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

/** leftOutText is one short line; the facts beside it have every path. */
function leftOutText(caches: readonly ReviewItem[], links: readonly ReviewItem[]): string {
  const names = caches.map((cache) => cache.path.replace(/\/+$/, "").split("/").at(-1) ?? "");
  const parts = [
    ...(names.length > 2 ? [`${names.length} tool caches`] : names),
    ...(links.length > 0 ? [countOf(links.length, "link", "links")] : []),
  ];
  return parts.length === 0 ? "" : `Left out: ${parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}` : parts[0]}`;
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
  /** Stands at the right side: the exit code, or that the check failed before. */
  readonly side: string;
  readonly lines: readonly string[];
  /** The last lines of what it printed, as they are. */
  readonly output: string;
  readonly notes: readonly string[];
  /** Only on the Changes page: on what it ran, and how long. */
  readonly run: string;
}

/** checkFacts: after a stop by the user the check did not run on the work, and the title says why. */
export function checkFacts(check: ReviewCheck, byUser = false): CheckFacts {
  const odd = /[#"'\n]/.test(check.command) || check.command.includes(": ") || check.command.length > 120;
  const folder = (check.folder ?? "").length > 0 ? ` in ${check.folder}` : "";
  const how = check.text.split(" in the sandbox")[0] ?? "";
  const plain = check.result === "passed" || how === "FAILED";
  const waits = byUser && !check.again;
  const said = waits
    ? "did not run on this work yet"
    : !check.again
      ? `was not run again: ${check.why ?? ""}`
      : plain
        ? how.toLowerCase()
        : `ran on exactly these files: ${how.replace(/;$/, "")}`;
  const time = (check.millis ?? 0) > 0 ? shortTime(check.millis ?? 0) : "";
  return {
    tone: waits ? "warn" : check.result === "failed" ? "bad" : check.result === "passed" && check.again ? "ok" : "warn",
    name: odd ? "" : check.command,
    head: `${odd ? "The check" : ""}${folder} ${said}`.trim(),
    command: odd ? check.command : "",
    side: !check.again ? "" : check.failed_before === true ? "failed earlier in this turn" : check.exit !== 0 ? `exit ${check.exit}` : "",
    lines: !check.again && check.text.length > 0 ? [`${waits ? "Its last result, on earlier work" : "Result"}: ${check.text}`] : [],
    output: withoutColors(check.output ?? "").replace(/\n+$/, ""),
    notes: check.notes ?? [],
    run: check.again ? `It ran again on exactly these files${time.length > 0 ? `, ${time}` : ""}.` : "",
  };
}

/** What a look at the page of the changes saw. */
export interface LookFacts {
  readonly tone: "warn" | "plain";
  readonly head: string;
  /** The last lines of an app that did not start. */
  readonly output: string;
  readonly found: readonly string[];
  readonly notes: readonly string[];
  readonly pictures: readonly { readonly hash: string; readonly name: string; readonly width: number; readonly height: number }[];
}

/** lookFacts has no good result: a look proves nothing. */
export function lookFacts(look: ReviewLook): LookFacts {
  const views = look.views ?? [];
  const found = look.found ?? [];
  const seen = look.why === undefined;
  const on = views.map((view) => `${view.name} (${view.width} wide)`).join(" and ");
  return {
    tone: !seen || found.length > 0 ? "warn" : "plain",
    head: seen ? `Looked at the page ${look.page ?? "/"} in a browser, on ${on}, ${shortTime(look.millis ?? 0)}` : `Nobody looked at the page: ${look.why}`,
    output: withoutColors(look.output ?? "").replace(/\n+$/, ""),
    found,
    notes: look.notes ?? [],
    pictures: views.flatMap((view) =>
      view.hash === undefined ? [] : [{ hash: view.hash, name: `The page on ${view.name}`, width: view.picture_width ?? 0, height: view.picture_height ?? 0 }],
    ),
  };
}

/** One command that ran without these changes or some of them. */
export interface CommandFact {
  readonly command: string;
  readonly exit: string;
  readonly place: string;
  readonly note: string;
}

export interface CommandFacts {
  readonly list: readonly CommandFact[];
  readonly more: number;
}

/**
 * partlyFacts names the commands that can look like a check of these changes and
 * are none. Every other command is a step in the chat, and next to a check that
 * passed on exactly these files these say nothing about the yes.
 */
export function partlyFacts(review: Review): CommandFacts | null {
  const partly = (review.commands ?? []).filter((command) => command.partly === true);
  if (partly.length === 0 || (review.check?.result === "passed" && review.check.again)) {
    return null;
  }
  return {
    list: partly.slice(0, MAX_COMMANDS).map((command) => ({
      command: command.command,
      exit: command.no_exit === true ? "exit ?" : `exit ${command.exit}`,
      place: command.place === "network" ? "network" : command.place === "host" ? "outside the sandbox" : "",
      note: (command.note ?? "").replace(/\s+/g, " ").trim(),
    })),
    more: Math.max(0, partly.length - MAX_COMMANDS),
  };
}

/** A headline with lines below it, such as what is not kept in any case. */
export interface FactList {
  readonly title: string;
  readonly tone: Tone | null;
  readonly lines: readonly string[];
}

/** Everything the last question says. The card in the chat shows the first part, the Changes page all of it. */
export interface ReviewFacts {
  readonly alerts: readonly string[];
  readonly check: CheckFacts | null;
  readonly notTested: string;
  /** Says of a turn that stopped early that nobody checked the whole. */
  readonly notWhole: string;
  readonly look: LookFacts | null;
  /** What is kept only when the user selects it. */
  readonly extras: readonly ExtraFacts[];
  readonly packages: readonly FactRow[];
  /** What stops or limits the yes: conflicts, and what is never kept. */
  readonly lists: readonly FactList[];
  readonly stays: { readonly texts: readonly string[]; readonly command: string } | null;
  // From here on only on the Changes page.
  readonly installs: readonly PackageFacts[];
  readonly links: string;
  readonly more: readonly FactList[];
  readonly locks: readonly LockFact[];
  readonly partly: CommandFacts | null;
  readonly caches: string;
  readonly leftOut: string;
}

export function reviewFacts(review: Review, canKeep: boolean): ReviewFacts {
  const stopped = review.stopped ?? "";
  const conflicts = review.conflicts ?? [];
  const alerts: string[] = [];
  if ((review.problem ?? "").length > 0) {
    alerts.push(`Nothing was copied: ${review.problem}`);
  }
  if ((stopped.length > 0 || review.by_user === true) && (conflicts.length > 0 || !canKeep)) {
    alerts.push(review.by_user === true ? "You stopped it." : `Stopped: ${stopped}.`);
  }
  const caches = (review.left_out ?? []).filter((item) => item.text === TOOL_CACHE);
  const links = (review.left_out ?? []).filter((item) => item.text !== TOOL_CACHE);
  const stays = review.stays ?? [];
  const filledLists = (lists: readonly FactList[]): readonly FactList[] => lists.filter((entry) => entry.lines.length > 0);
  return {
    alerts,
    check: review.check === undefined ? null : checkFacts(review.check, review.by_user === true),
    notTested: review.check === undefined ? (review.not_tested ?? "").trim() || (canKeep ? "Not tested." : "") : "",
    notWhole: review.not_whole ?? "",
    look: review.look === undefined ? null : lookFacts(review.look),
    extras: extraFacts(review.extras),
    packages: packageRows(review),
    lists: filledLists([
      { title: "These also changed in your project:", tone: "bad", lines: conflicts.every((name) => (review.problem ?? "").includes(name)) ? [] : conflicts },
      { title: "Not kept in any case:", tone: null, lines: [...partLines(review.refused_parts), ...itemLines(review.refused ?? [])] },
    ]),
    stays:
      stays.length === 0
        ? null
        : { texts: stays.map((stay) => stay.text), command: [...new Set(stays.map((stay) => stay.command))].join(" && ") },
    installs: packageFacts(review.installs ?? []),
    links: review.links === undefined ? "" : `Among them: ${review.links}.`,
    more: filledLists([
      { title: "Other parts of the installed packages, not shown, you approved them:", tone: null, lines: partLines(review.parts) },
      { title: "Links to other packages in node_modules that are left out:", tone: null, lines: itemLines(links) },
    ]),
    locks: (review.locks ?? []).map(lockFact),
    partly: partlyFacts(review),
    caches: caches.length === 0 ? "" : cachesText(caches),
    leftOut: leftOutText(caches, links),
  };
}

/** What "Put both together" says to the model. The sealed copy gets the project's version first. */
const BOTH = "Keep both: what is in the project now, and your changes.";

/** One answer of a card. Only one of them is the main button. */
export interface AnswerButton {
  readonly decision: Decision;
  readonly label: string;
  readonly main: boolean;
  /** What the answer says besides, such as the numbers of the selected extras. A change with a text goes out at once. */
  readonly text?: string;
}

export interface ReviewHead {
  readonly title: string;
  readonly tone: Tone;
  readonly buttons: readonly AnswerButton[];
}

/**
 * reviewHead picks the title, the edge and the buttons of the last question.
 * Keeping is never the main button after a failed check or a stopped turn, and
 * going on is not after a turn that went on and stopped the same way. Only an
 * answer that the core offers gets a button. Keep nothing always works. selected
 * are the numbers of the extras that the user wants too, as in "1,3".
 */
export function reviewHead(question: Question, selected = ""): ReviewHead {
  const review = question.review;
  const offers = (decision: Decision): boolean => question.choices.some((choice) => choice.decision === decision);
  const canKeep = offers("approve");
  const failed = review?.check?.result === "failed";
  const stopped = review?.stopped ?? "";
  const byUser = review?.by_user === true;
  const part = review?.part ?? "";
  let title = question.title.length > 0 ? question.title : "Keep these changes?";
  let tone: Tone = "ask";
  if (review !== undefined) {
    title = "Keep these changes?";
    if ((review.conflicts ?? []).length > 0) {
      [tone, title] = ["bad", `Your project changed too, so nothing is copied yet. ${offers("continue") ? "Go on" : "Put both together"}?`];
    } else if (!canKeep) {
      [tone, title] = offers("keep_some")
        ? ["ask", "Only build output or what tests left is there. Keep any of it?"]
        : ["warn", "No file is left to keep. Change something, or drop the changes?"];
    } else if (byUser) {
      [tone, title] = ["warn", "You stopped it. What about the work so far?"];
    } else if (stopped.length > 0) {
      [tone, title] = ["bad", `Stopped: ${stopped}. Keep the changes so far?`];
    } else if (part.length > 0) {
      title = `${part} Keep it now?`;
    } else if (failed) {
      [tone, title] = ["bad", "The check failed. Keep the changes so far?"];
    } else if (review.check?.result !== "passed") {
      tone = "warn";
    }
  }
  const anyway = failed || byUser || stopped.length > 0;
  const some = offers("keep_some") && selected.length > 0;
  const keep: Decision = some ? "keep_some" : "approve";
  const main: Decision = (canKeep || some) && !anyway ? keep : offers("continue") && review?.same_again !== true ? "continue" : "change";
  const keepAll = anyway ? "Keep anyway" : "Keep all";
  // After a stop "Go on" does the same.
  const both = main === "change" && (review?.conflicts ?? []).length > 0 && offers("change");
  const order: readonly (readonly [Decision, string, string?])[] = [
    ["reject", "Keep nothing"],
    ["change", "Change something"],
    ...(both ? [["change", "Put both together", BOTH] as const] : []),
    [keep, !some ? keepAll : canKeep ? `${keepAll}, also what is selected` : "Keep what is selected"],
    ["continue", part.length > 0 ? "Decide later" : "Go on"],
  ];
  const buttons = order
    .filter(([decision]) => (decision === "reject" && part.length === 0) || offers(decision))
    .map(([decision, label, text]) => ({ decision, label, main: decision === main && (!both || text !== undefined), ...(decision === "keep_some" ? { text: selected } : text !== undefined ? { text } : {}) }));
  return { title, tone, buttons: [...buttons.filter((button) => !button.main), ...buttons.filter((button) => button.main)] };
}

/** Everything a command question says, in the order of the card. */
export interface AccessFacts {
  readonly title: string;
  readonly tone: Tone;
  readonly command: string;
  readonly facts: readonly string[];
  readonly lists: readonly FactList[];
  readonly warnings: readonly string[];
  readonly notes: readonly string[];
}

/** The marks of notes that are no warning (internal/interaction/review.go). */
const INSTALL_WAITS = "The last question of this turn covers what it installs, in one line.";
const NO_ENV_FILES = "It cannot read ";

export function accessFacts(access: Access): AccessFacts {
  const facts: string[] = (access.folder ?? "").length > 0 ? [`It runs in ${access.folder}.`] : [];
  let title = "Run this command outside the sandbox?";
  let tone: Tone = "bad";
  if (access.no_sandbox === true) {
    title = "Run this command without a sandbox?";
    facts.push(`No sandbox on this machine: ${access.why ?? ""}.`);
  } else if (access.network === true && access.host !== true) {
    [title, tone] = ["Allow the network for one command?", "warn"];
    facts.push("It can reach the whole network and this machine, and it can send project files out.");
  } else if ((access.why ?? "").length > 0) {
    facts.push(`${sentence(access.why ?? "")}.`);
  }
  if (access.host === true) {
    facts.push("It has your full access to files and network.");
  }
  if (access.install_scripts === true) {
    facts.push("The packages may run code while they install.");
  }
  const notes = access.notes ?? [];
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
    facts,
    lists: lists.filter((entry) => entry.lines.length > 0),
    // The last question itself shows what was installed.
    warnings: notes.filter((note) => note !== INSTALL_WAITS && !note.startsWith(NO_ENV_FILES)),
    notes: notes.filter((note) => note.startsWith(NO_ENV_FILES)),
  };
}

/** What a yes for all never answers, in the words of the terminal. */
export const STILL_ASKS =
  "Konsolai still asks about the network, commands outside the sandbox, files that run code later, files outside the plan or the project, running a file that was just written, a remote model, private MCP results, starting an app and what to keep at the end.";

/**
 * WEB-32c: the local-service hint reuses the remote_confirm backend kind. It is
 * told apart by its three choices alone: a remote host can have a name that looks
 * local, and then the card has to say what leaves this machine.
 */
export function isLocalServiceQuestion(question: Pick<Question, "kind" | "choices">): boolean {
  return (
    question.kind === "remote_confirm" &&
    (question.choices ?? []).some((choice) => /continue without this check|start it and retry/i.test(typeof choice?.label === "string" ? choice.label : ""))
  );
}

/** A search asks with the kind of a remote model, but only its words leave this machine. */
export function isWebSearchQuestion(question: Pick<Question, "kind" | "title">): boolean {
  return question.kind === "remote_confirm" && /^(?:.{1,60} asks: )?Search the web with /u.test(question.title);
}

const WAITS: Readonly<Record<string, string>> = {
  keep_files: "Waits for your yes",
  plan_approval: "Asks about the plan",
  show_plan: "Asks about the plan",
  start_app: "Asks to start the app",
  clarify: "Asks what you mean",
  confirm_action: "Asks about a step",
  outside_plan: "Asks about a step",
  run_confirm: "Asks to run a command",
  run_written_file: "Asks to run a file",
  sensitive_write: "Asks about a file",
  remote_confirm: "Asks about a remote model",
  mcp_private: "Asks about private results",
  set_confirm: "Asks about a setting",
  index_confirm: "Asks to index the project",
  undo_confirm: "Asks about an undo",
  check_running: "Runs the check again",
};

/** waitingText says in a few words what a session waits for. */
export function waitingText(question: Question): string {
  if (question.kind === "host_command") {
    const access = question.access;
    if (access === undefined) {
      return "Waits for your yes";
    }
    return access.network === true && access.host !== true && access.no_sandbox !== true ? "Asks for the network" : "Asks for your machine";
  }
  if (isWebSearchQuestion(question)) {
    return "Asks to search the web";
  }
  if (question.shared !== undefined) {
    return "Asks about your files";
  }
  return isLocalServiceQuestion(question) ? "Asks about a service" : (WAITS[question.kind] ?? "Waits for your answer");
}
