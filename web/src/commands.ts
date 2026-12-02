// Commands palette and command-result model for the WEB-18 commands API.
// Everything here is pure: the server JSON is unknown, so the readers accept
// the documented envelope, the documented data-only list, and reasonable older
// shapes, and always return a renderable model instead of throwing.

import type { CommandClass, CommandInfo } from "./types.ts";
import { filterSlashCommands } from "./slashCommands.ts";
import {
  readAlignment,
  readArray,
  readBool,
  readLevel,
  readNumber,
  readRecord,
  readStyleName,
  readText,
  readTrimmed,
} from "./read.ts";

/** normalizeCommandClass maps the wire class onto the three page behaviours. */
export function normalizeCommandClass(value: unknown): CommandClass {
  const text = readTrimmed(value).toLowerCase().replace(/[-\s]+/g, "_");
  if (text === "data") {
    return "data";
  }
  if (text === "interactive") {
    return "interactive";
  }
  if (text === "terminal_only" || text === "terminalonly" || text === "terminal" || text === "repl" || text === "repl_only") {
    return "terminal_only";
  }
  return "unknown";
}

/**
 * readCommandInfo normalizes one listed command. A data-only server list (the
 * documented v1 shape) has class "data"; a richer list may also carry
 * `runnable`. A command with an unknown class is listed but not runnable.
 */
export function readCommandInfo(value: unknown): CommandInfo | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const name = readTrimmed(record["name"]).replace(/^\//, "");
  if (name.length === 0) {
    return null;
  }
  const description = readTrimmed(record["description"]) || readTrimmed(record["summary"]);
  const usage = readTrimmed(record["args_usage"]) || readTrimmed(record["usage"]);
  const rawClass = record["class"] ?? record["kind"] ?? record["type"];
  const explicitRunnable = readBool(record["runnable"]);
  const commandClass =
    rawClass === undefined || rawClass === null
      ? explicitRunnable === false
        ? "terminal_only"
        : "data"
      : normalizeCommandClass(rawClass);
  const runnable = explicitRunnable !== null ? explicitRunnable : commandClass === "data";
  return { name, description, usage, class: commandClass, runnable };
}

/** readCommandList accepts {commands: [...]}, a bare array, or garbage. */
export function readCommandList(value: unknown): readonly CommandInfo[] {
  const record = readRecord(value);
  const source = record !== null ? record["commands"] : value;
  const commands: CommandInfo[] = [];
  const seen = new Set<string>();
  for (const item of readArray(source)) {
    const command = readCommandInfo(item);
    if (command === null || seen.has(command.name)) {
      continue;
    }
    seen.add(command.name);
    commands.push(command);
  }
  return commands;
}

/** lookupCommand matches a typed name without its leading slash. */
export function lookupCommand(commands: readonly CommandInfo[], name: string): CommandInfo | null {
  const needle = readTrimmed(name).replace(/^\//, "").toLowerCase();
  if (needle.length === 0) {
    return null;
  }
  for (const command of commands) {
    if (command.name.toLowerCase() === needle) {
      return command;
    }
  }
  return null;
}

/**
 * filterCommands matches the composer text while it is still a command name:
 * "/" lists everything, "/sta" matches "status". Text with a space or a
 * non-slash prefix yields an empty palette.
 */
export function filterCommands(commands: readonly CommandInfo[], text: string): readonly CommandInfo[] {
  const value = text.trimStart();
  if (!value.startsWith("/") || value.includes(" ") || value.includes("\n") || value.includes("\t")) {
    return [];
  }
  const needle = value.slice(1).toLowerCase();
  return commands.filter((command) => command.name.toLowerCase().startsWith(needle));
}

/**
 * splitArguments splits the text after a command name into argv cells with
 * single/double quotes and backslash escapes, so quoted paths survive.
 */
export function splitArguments(text: string): readonly string[] {
  const args: string[] = [];
  let current = "";
  let quote: "" | '"' | "'" = "";
  let escaped = false;
  for (const char of text) {
    if (escaped) {
      current += char;
      escaped = false;
      continue;
    }
    if (char === "\\" && quote !== "'") {
      escaped = true;
      continue;
    }
    if (quote.length > 0) {
      if (char === quote) {
        quote = "";
      } else {
        current += char;
      }
      continue;
    }
    if (char === '"' || char === "'") {
      quote = char;
      continue;
    }
    if (char === " " || char === "\t" || char === "\n") {
      if (current.length > 0) {
        args.push(current);
        current = "";
      }
      continue;
    }
    current += char;
  }
  if (escaped) {
    current += "\\";
  }
  if (current.length > 0) {
    args.push(current);
  }
  return args;
}

/**
 * parseSlashInput splits "/name arg1 arg2" into the command name and argv.
 * It returns null for anything that is not a slash invocation.
 */
export function parseSlashInput(value: string): { readonly name: string; readonly args: readonly string[] } | null {
  const trimmed = value.trim();
  if (!trimmed.startsWith("/")) {
    return null;
  }
  const withoutSlash = trimmed.slice(1);
  const separator = withoutSlash.search(/[\s]/);
  const rawName = separator < 0 ? withoutSlash : withoutSlash.slice(0, separator);
  const name = rawName.trim();
  if (name.length === 0) {
    return null;
  }
  const rest = separator < 0 ? "" : withoutSlash.slice(separator + 1);
  return { name, args: splitArguments(rest) };
}

/** commandRunLabel is the one-line invocation shown on a result card. */
export function commandRunLabel(name: string, args: readonly string[]): string {
  const command = readTrimmed(name).replace(/^\//, "") || "command";
  const rendered = args.map((arg) => (arg.length === 0 || /[\s"']/.test(arg) ? JSON.stringify(arg) : arg));
  return `/${command}${rendered.length > 0 ? ` ${rendered.join(" ")}` : ""}`;
}

// ---------------------------------------------------------------------------
// internal/result model. The server marshals each item as
// {"version":1,"type":"text","data":{...}}; readResultItem also accepts the
// data fields inline so a hand-written or older payload still renders.
// ---------------------------------------------------------------------------

export interface ResultText {
  readonly type: "text";
  readonly text: string;
  readonly markdown: boolean;
}

export interface ResultRuns {
  readonly type: "runs";
  readonly runs: readonly { readonly text: string; readonly style: string }[];
}

export interface ResultHeading {
  readonly type: "heading";
  readonly text: string;
}

export interface ResultColumn {
  readonly header: string;
  readonly align: "" | "left" | "right";
  readonly style: string;
}

export interface ResultCell {
  readonly text: string;
  readonly style: string;
}

export interface ResultTable {
  readonly type: "table";
  readonly columns: readonly ResultColumn[];
  readonly rows: readonly (readonly ResultCell[])[];
  readonly noPad: boolean;
}

export interface ResultKeyValues {
  readonly type: "key_values";
  readonly rows: readonly { readonly key: string; readonly value: string; readonly style: string }[];
}

export interface ResultList {
  readonly type: "list";
  readonly items: readonly string[];
  readonly ordered: boolean;
}

export interface ResultDiff {
  readonly type: "diff";
  readonly files: readonly { readonly path: string; readonly diff: string }[];
}

export interface ResultCheck {
  readonly level: string;
  readonly label: string;
  readonly detail: string;
  readonly fix: string;
}

export interface ResultStatus {
  readonly type: "status";
  readonly checks: readonly ResultCheck[];
}

export interface ResultNotice {
  readonly type: "notice";
  readonly level: string;
  readonly text: string;
}

export interface ResultProgress {
  readonly type: "progress";
  readonly label: string;
  readonly current: number;
  readonly total: number | null;
}

export interface ResultError {
  readonly type: "error";
  readonly text: string;
}

export interface ResultUnknown {
  readonly type: "unknown";
  readonly name: string;
}

export type ResultItem =
  | ResultText
  | ResultRuns
  | ResultHeading
  | ResultTable
  | ResultKeyValues
  | ResultList
  | ResultDiff
  | ResultStatus
  | ResultNotice
  | ResultProgress
  | ResultError
  | ResultUnknown;

export interface ResultSideEffect {
  readonly kind: string;
  readonly path: string;
  readonly detail: string;
}

export interface CommandResult {
  readonly items: readonly ResultItem[];
  readonly exitCode: number | null;
  readonly sideEffects: readonly ResultSideEffect[];
}

function resultData(record: Record<string, unknown>): Record<string, unknown> | null {
  const nested = readRecord(record["data"]);
  return nested !== null ? nested : record;
}

/**
 * readResultItem normalizes one item envelope. An unknown item type is kept as
 * a generic model so a newer server renders a readable line instead of a blank
 * card; malformed known items return null and are skipped.
 */
export function readResultItem(value: unknown): ResultItem | null {
  const record = readRecord(value);
  if (record === null) {
    return null;
  }
  const version = readNumber(record["version"]);
  if (version !== null && version !== 1) {
    return null;
  }
  const rawType = readTrimmed(record["type"]).toLowerCase();
  if (rawType.length === 0) {
    return null;
  }
  const data = resultData(record);
  if (data === null) {
    return null;
  }
  switch (rawType) {
    case "text": {
      const text = readText(data["text"]);
      return text.length > 0 ? { type: "text", text, markdown: readBool(data["markdown"]) === true } : null;
    }
    case "runs": {
      const runs = readArray(data["runs"])
        .map((run) => {
          const item = readRecord(run);
          return item === null ? null : { text: readText(item["text"]), style: readStyleName(item["style"]) };
        })
        .filter((run): run is { text: string; style: string } => run !== null && run.text.length > 0);
      return runs.length > 0 ? { type: "runs", runs } : null;
    }
    case "heading": {
      const text = readTrimmed(data["text"]);
      return text.length > 0 ? { type: "heading", text } : null;
    }
    case "table": {
      const columns = readArray(data["columns"]).map((column) => {
        const item = readRecord(column);
        return {
          header: item !== null ? readText(item["header"]) : "",
          align: item !== null ? readAlignment(item["align"]) : "",
          style: item !== null ? readStyleName(item["style"]) : "",
        };
      });
      const rows = readArray(data["rows"]).map((row) =>
        readArray(row).map((cell) => {
          const item = readRecord(cell);
          return { text: item !== null ? readText(item["text"]) : "", style: item !== null ? readStyleName(item["style"]) : "" };
        }),
      );
      return { type: "table", columns, rows, noPad: readBool(data["no_pad"]) === true };
    }
    case "key_values": {
      const rows = readArray(data["rows"])
        .map((row) => {
          const item = readRecord(row);
          return item === null
            ? null
            : { key: readText(item["key"]), value: readText(item["value"]), style: readStyleName(item["style"]) };
        })
        .filter((row): row is { key: string; value: string; style: string } => row !== null && (row.key.length > 0 || row.value.length > 0));
      return rows.length > 0 ? { type: "key_values", rows } : null;
    }
    case "list": {
      const items = readArray(data["items"]).filter((entry): entry is string => typeof entry === "string" && entry.length > 0);
      return items.length > 0 ? { type: "list", items, ordered: readBool(data["ordered"]) === true } : null;
    }
    case "diff": {
      const files = readArray(data["files"])
        .map((file) => {
          const item = readRecord(file);
          return item === null ? null : { path: readText(item["path"]), diff: readText(item["diff"]) };
        })
        .filter((file): file is { path: string; diff: string } => file !== null && file.path.length > 0);
      return files.length > 0 ? { type: "diff", files } : null;
    }
    case "status": {
      const checks = readArray(data["checks"])
        .map((check) => {
          const item = readRecord(check);
          return item === null
            ? null
            : {
                level: readLevel(item["level"]),
                label: readText(item["label"]),
                detail: readText(item["detail"]),
                fix: readText(item["fix"]),
              };
        })
        .filter((check): check is ResultCheck => check !== null && check.label.length > 0);
      return checks.length > 0 ? { type: "status", checks } : null;
    }
    case "notice": {
      const text = readText(data["text"]);
      return text.length > 0 ? { type: "notice", level: readLevel(data["level"]), text } : null;
    }
    case "progress": {
      const label = readText(data["label"]);
      const current = readNumber(data["current"]);
      const total = readNumber(data["total"]);
      return {
        type: "progress",
        label,
        current: current === null ? 0 : Math.max(0, Math.trunc(current)),
        total: total === null || total <= 0 ? null : Math.trunc(total),
      };
    }
    case "error": {
      const text = readText(data["text"]);
      return text.length > 0 ? { type: "error", text } : null;
    }
    default:
      return { type: "unknown", name: rawType };
  }
}

/**
 * readCommandResult accepts the documented {"result": <result.Result JSON>}
 * wrapper, a bare result object, or a bare items array.
 */
export function readCommandResult(value: unknown): CommandResult {
  let inner: unknown = value;
  const wrapper = readRecord(value);
  if (wrapper !== null && wrapper["result"] !== undefined) {
    inner = wrapper["result"];
  }
  const record = readRecord(inner);
  const itemsSource = record !== null ? record["items"] : Array.isArray(inner) ? inner : [];
  // H's run response carries exit_code both inside the result and at the top
  // level; the top level is authoritative when present.
  const topLevelExit = wrapper !== null ? readNumber(wrapper["exit_code"]) : null;
  const items: ResultItem[] = [];
  for (const raw of readArray(itemsSource)) {
    const item = readResultItem(raw);
    if (item !== null) {
      items.push(item);
    }
  }
  const sideEffects: ResultSideEffect[] = [];
  if (record !== null) {
    for (const raw of readArray(record["side_effects"])) {
      const sideEffect = readRecord(raw);
      if (sideEffect !== null) {
        sideEffects.push({
          kind: readText(sideEffect["kind"]),
          path: readText(sideEffect["path"]),
          detail: readText(sideEffect["detail"]),
        });
      }
    }
  }
  const resultExit = record !== null ? readNumber(record["exit_code"]) : null;
  return { items, exitCode: topLevelExit !== null ? topLevelExit : resultExit, sideEffects };
}

/** A command execution the page shows in its result cards. */
export interface CommandRun {
  readonly id: string;
  readonly name: string;
  readonly args: readonly string[];
  readonly state: "running" | "ok" | "failed";
  readonly result: CommandResult | null;
  readonly error: string | null;
}

/** One row of the composer's slash palette. */
export interface PaletteEntry {
  readonly name: string;
  readonly description: string;
  readonly usage: string;
  readonly runnable: boolean;
  readonly terminalOnly: boolean;
  /** The server command, or null for the display-only fallback list. */
  readonly command: CommandInfo | null;
}

/**
 * paletteEntries builds the slash palette for the current composer text. With
 * the commands API present it lists the server registry (interactive and
 * terminal-only commands are visible but disabled); without it the static
 * slash list stays display-only and the text is sent as a model prompt.
 */
export function paletteEntries(
  commands: readonly CommandInfo[] | undefined,
  text: string,
  hidden: boolean,
): readonly PaletteEntry[] {
  if (hidden) {
    return [];
  }
  const serverCommands: CommandInfo[] = [];
  for (const raw of Array.isArray(commands) ? commands : []) {
    const command = readCommandInfo(raw);
    if (command !== null) {
      serverCommands.push(command);
    }
  }
  if (serverCommands.length > 0) {
    return filterCommands(serverCommands, text).map((command) => {
      const terminalOnly = !command.runnable || command.class === "interactive" || command.class === "terminal_only";
      return {
        name: `/${command.name}`,
        description: command.description,
        usage: command.usage,
        runnable: command.runnable,
        terminalOnly,
        command,
      };
    });
  }
  return filterSlashCommands(text).map((item) => ({
    name: item.command,
    description: item.description,
    usage: "",
    runnable: true,
    terminalOnly: false,
    command: null,
  }));
}

export function beginCommandRun(id: string, name: string, args: readonly string[]): CommandRun {
  return { id, name, args, state: "running", result: null, error: null };
}

export function finishCommandRun(run: CommandRun, result: CommandResult): CommandRun {
  return { ...run, state: "ok", result, error: null };
}

export function failCommandRun(run: CommandRun, error: string): CommandRun {
  return { ...run, state: "failed", error };
}

/**
 * readClearSummary normalizes the clear-history response counts. Track H's
 * exact field names are still pending, so the documented count names and a
 * couple of plausible aliases are accepted; unknown shapes give null counts.
 */
/** F12: the progress bar width uses a fixed class bucket (no inline style). */
export type ProgressBucket = "0" | "25" | "50" | "75" | "100";

export function progressBucket(percent: number | null, current: number): ProgressBucket {
  const raw =
    percent !== null && Number.isFinite(percent) ? Math.max(0, Math.min(100, percent)) : current > 0 ? 100 : 0;
  if (raw >= 100) {
    return "100";
  }
  if (raw >= 75) {
    return "75";
  }
  if (raw >= 50) {
    return "50";
  }
  if (raw >= 25) {
    return "25";
  }
  return "0";
}

export function readClearSummary(value: unknown): { readonly sessions: number | null; readonly facts: number | null } {
  const record = readRecord(value);
  if (record === null) {
    return { sessions: null, facts: null };
  }
  const counts = readRecord(record["counts"]) ?? record;
  const deleted = readRecord(record["deleted"]);
  const pick = (names: readonly string[]): number | null => {
    for (const holder of [counts, record, deleted ?? {}]) {
      for (const name of names) {
        const parsed = readNumber(holder[name]);
        if (parsed !== null) {
          return Math.max(0, Math.trunc(parsed));
        }
      }
    }
    return null;
  };
  const userFacts = pick(["user_facts"]);
  const projectFacts = pick(["project_facts"]);
  const facts =
    userFacts !== null || projectFacts !== null
      ? (userFacts ?? 0) + (projectFacts ?? 0)
      : pick(["facts", "deleted_facts", "facts_deleted", "removed_facts"]);
  return {
    sessions: pick(["sessions", "deleted_sessions", "sessions_deleted", "removed_sessions"]),
    facts,
  };
}
