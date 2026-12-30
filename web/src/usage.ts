// The Consumption page: what the model calls used, by day, project, model and
// session. Everything here is pure. The page adds up the rows of
// GET /api/usage and nothing else, so all its numbers agree.

import { isRecord, readNumber, readTrimmed } from "./read.ts";

export type UsageRange = 7 | 30;
export type UsageMeasure = "cost" | "tokens";
export type UsageGroupBy = "project" | "model" | "session";

/** One row: one day, one session, one model. */
export interface UsageRow {
  readonly day: string;
  readonly session_id: string;
  readonly title: string;
  /** The team that worked in the session, or "". */
  readonly team: string;
  readonly project: string;
  readonly model: string;
  readonly turns: number;
  readonly input_tokens: number;
  readonly cached_tokens: number;
  readonly output_tokens: number;
  /** USD, or null when the model has no price. */
  readonly cost: number | null;
  /** The part of the input that was shared files of a project, and its part of the cost. */
  readonly shared_tokens: number;
  readonly shared_cost: number | null;
  readonly local: boolean;
}

/** The answer of the server: its rows, and the first and last day it looked at. */
export interface UsageAnswer {
  readonly from: string;
  readonly to: string;
  readonly rows: readonly UsageRow[];
}

const DAY_MS = 86_400_000;
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** dayTime is the UTC time of a "2026-01-31", or null when that is no day. */
function dayTime(day: string): number | null {
  const time = /^\d{4}-\d{2}-\d{2}$/.test(day) ? Date.parse(`${day}T00:00:00Z`) : Number.NaN;
  return !Number.isNaN(time) && new Date(time).toISOString().startsWith(day) ? time : null;
}

/** daysBetween lists every day from the first to the last one. */
export function daysBetween(from: string, to: string): readonly string[] {
  const first = dayTime(from);
  const last = dayTime(to);
  const days: string[] = [];
  if (first !== null && last !== null) {
    for (let time = first; time <= last; time += DAY_MS) {
      days.push(new Date(time).toISOString().slice(0, 10));
    }
  }
  return days;
}

/** dayName is "Dec 25". */
export function dayName(day: string): string {
  const time = dayTime(day);
  if (time === null) {
    return day;
  }
  const date = new Date(time);
  return `${MONTHS[date.getUTCMonth()]} ${date.getUTCDate()}`;
}

/** browserTimeZone is the time zone in which the page counts its days. */
export function browserTimeZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
}

function wrong(what: string): Error {
  return new Error(`The answer of the server could not be read: ${what}.`);
}

/**
 * readUsage reads the answer strictly. A row that was left out in silence would
 * make every sum on the page wrong, so one bad row is an error.
 */
export function readUsage(value: unknown): UsageAnswer {
  if (!isRecord(value) || !Array.isArray(value["rows"])) {
    throw wrong("it has no rows");
  }
  const from = readTrimmed(value["from"]);
  const to = readTrimmed(value["to"]);
  const days = value["days"];
  const known = new Set(days === 7 || days === 30 ? daysBetween(from, to).slice(0, days + 1) : []);
  if (known.size === 0 || known.size !== days) {
    throw wrong("its days are not clear");
  }
  const rows = value["rows"].map((raw: unknown, index: number): UsageRow => {
    const row = isRecord(raw) ? raw : {};
    const count = (name: string): number => {
      const read = readNumber(row[name]);
      if (read === null || !Number.isInteger(read) || read < 0) {
        throw wrong(`row ${index + 1} has no ${name}`);
      }
      return read;
    };
    const text = (name: string): string => {
      const read = row[name];
      if (typeof read !== "string") {
        throw wrong(`row ${index + 1} has no ${name}`);
      }
      return read.trim();
    };
    const day = text("day");
    if (!known.has(day)) {
      throw wrong(`row ${index + 1} has a day outside the range`);
    }
    const session = text("session_id");
    if (session.length === 0) {
      throw wrong(`row ${index + 1} has no session_id`);
    }
    if (typeof row["local"] !== "boolean") {
      throw wrong(`row ${index + 1} has no local`);
    }
    const cost = readNumber(row["cost"]);
    if (row["cost"] !== null && (cost === null || cost < 0)) {
      throw wrong(`row ${index + 1} has no cost`);
    }
    const sharedCost = readNumber(row["shared_cost"]);
    return {
      day,
      session_id: session,
      title: text("title"),
      // Only a conversation of a team has one.
      team: row["team"] === undefined ? "" : text("team"),
      project: text("project"),
      model: text("model"),
      turns: count("turns"),
      input_tokens: count("input_tokens"),
      cached_tokens: count("cached_tokens"),
      output_tokens: count("output_tokens"),
      // A model on this machine costs nothing, with or without a price.
      cost: row["local"] ? 0 : cost,
      // An older server counts none.
      shared_tokens: row["shared_tokens"] === undefined ? 0 : count("shared_tokens"),
      shared_cost: row["local"] ? 0 : sharedCost,
      local: row["local"],
    };
  });
  return { from, to, rows };
}

/** What some rows add up to. */
export interface UsageSum {
  readonly turns: number;
  readonly input: number;
  readonly cached: number;
  readonly output: number;
  readonly tokens: number;
  /** What the rows with a price cost; null when there are rows and none has a price. */
  readonly cost: number | null;
  /** How many models have no price, so the cost leaves them out. */
  readonly unpriced: number;
  /** The part of the input that was shared files, and its part of the cost. */
  readonly shared: number;
  readonly sharedCost: number | null;
}

export function sumRows(rows: readonly UsageRow[]): UsageSum {
  const add = (pick: (row: UsageRow) => number): number => rows.reduce((total, row) => total + pick(row), 0);
  const input = add((row) => row.input_tokens);
  const output = add((row) => row.output_tokens);
  const unpriced = rows.filter((row) => row.cost === null);
  return {
    turns: add((row) => row.turns),
    input,
    cached: add((row) => row.cached_tokens),
    output,
    tokens: input + output,
    cost: rows.length > 0 && unpriced.length === rows.length ? null : add((row) => row.cost ?? 0),
    unpriced: new Set(unpriced.map((row) => row.model)).size,
    shared: add((row) => row.shared_tokens),
    sharedCost: rows.some((row) => row.shared_tokens > 0 && row.shared_cost !== null) ? add((row) => row.shared_cost ?? 0) : null,
  };
}

export interface UsageDay {
  readonly day: string;
  readonly used: boolean;
  readonly sum: UsageSum;
}

/** usageDays has one entry for each day of the range, also for the empty ones. */
export function usageDays(usage: UsageAnswer): readonly UsageDay[] {
  return daysBetween(usage.from, usage.to).map((day) => {
    const rows = usage.rows.filter((row) => row.day === day);
    return { day, used: rows.length > 0, sum: sumRows(rows) };
  });
}

export interface UsageGroup {
  readonly key: string;
  readonly name: string;
  /** The project of a session, or that a model runs on this machine. */
  readonly note: string;
  readonly sum: UsageSum;
}

/** groupRows makes the rows of the table, the most expensive first. */
export function groupRows(rows: readonly UsageRow[], by: UsageGroupBy): readonly UsageGroup[] {
  const groups = new Map<string, UsageRow[]>();
  for (const row of rows) {
    const key = by === "session" ? row.session_id : row[by];
    const group = groups.get(key);
    if (group === undefined) {
      groups.set(key, [row]);
    } else {
      group.push(row);
    }
  }
  return [...groups]
    .map(([key, group]): UsageGroup => {
      const first = group[0] as UsageRow;
      const sum = sumRows(group);
      if (by === "session") {
        return { key, name: first.title || "Untitled session", note: [first.team, first.project].filter((part) => part.length > 0).join(", "), sum };
      }
      if (by === "model") {
        return { key, name: key || "Unknown model", note: group.every((row) => row.local) ? "this machine" : "", sum };
      }
      return { key, name: key || "No project", note: "", sum };
    })
    .sort((a, b) => (b.sum.cost ?? -1) - (a.sum.cost ?? -1) || b.sum.tokens - a.sum.tokens || a.name.localeCompare(b.name));
}

/** nothingPriced: there are models that need a price, and none of them has one. */
export function nothingPriced(rows: readonly UsageRow[]): boolean {
  const remote = rows.filter((row) => !row.local);
  return remote.length > 0 && remote.every((row) => row.cost === null);
}

/** firstMeasure is what the bars show before the user picks: the cost, when there is one. */
export function firstMeasure(rows: readonly UsageRow[]): UsageMeasure {
  return (sumRows(rows).cost ?? 0) > 0 ? "cost" : "tokens";
}

/** pickDay: a click on a day shows only that day; a second click, or an empty day, shows all. */
export function pickDay(current: string | null, clicked: UsageDay): string | null {
  return clicked.day === current || !clicked.used ? null : clicked.day;
}

export interface UsageTick {
  readonly value: number;
  readonly label: string;
}

/**
 * axisTicks are the lines behind the bars, from 0 up to the first clean step
 * (1, 2 or 5 and zeros) at or over the highest bar: at most four steps.
 */
export function axisTicks(highest: number, measure: UsageMeasure): readonly UsageTick[] {
  let step = 0;
  let decimals = 2;
  if (highest > 0) {
    const rough = measure === "tokens" ? Math.max(highest / 4, 1) : highest / 4;
    const power = Math.floor(Math.log10(rough) + 1e-9);
    const digit = [1, 2, 5].find((clean) => clean * 10 ** power >= rough * (1 - 1e-9));
    const exponent = digit === undefined ? power + 1 : power;
    step = (digit ?? 1) * 10 ** exponent;
    decimals = Math.max(2, -exponent);
  }
  const steps = step > 0 ? Math.ceil(highest / step - 1e-9) : 0;
  return Array.from({ length: steps + 1 }, (_, index) => {
    // Through the text and back: 3 * 0.05 is not exactly 0.15.
    const value = Number((index * step).toFixed(decimals));
    return { value, label: measure === "cost" ? `$${value.toFixed(decimals)}` : wholeTokens(value) };
  });
}

function wholeTokens(value: number): string {
  const [size, unit] = value >= 1e9 ? [1e9, "B"] : value >= 1e6 ? [1e6, "M"] : value >= 1000 ? [1000, "K"] : [1, ""];
  return `${value / size}${unit}`;
}

/** tokensText is "28.1M", "682K" or "940". */
export function tokensText(tokens: number): string {
  if (tokens < 1000) {
    return String(tokens);
  }
  if (tokens < 999_500) {
    return `${Math.round(tokens / 1000)}K`;
  }
  return tokens < 999_950_000 ? `${(tokens / 1e6).toFixed(1)}M` : `${(tokens / 1e9).toFixed(1)}B`;
}

/** costText is "$1.13". A cost that would round to nothing says that it is not nothing. */
export function costText(cost: number | null): string {
  if (cost === null) {
    return "no price";
  }
  return cost > 0 && cost < 0.005 ? "<$0.01" : `$${cost.toFixed(2)}`;
}

/** cachedText is the share of the tokens that came from the cache. */
export function cachedText(sum: UsageSum): string {
  return `${sum.input > 0 ? Math.round((sum.cached / sum.input) * 100) : 0}%`;
}

/** sharedText is what the shared files of projects took, such as "120K tokens, $0.02", or "" for nothing. */
export function sharedText(sum: UsageSum): string {
  if (sum.shared === 0) {
    return "";
  }
  return `${tokensText(sum.shared)} tokens${sum.sharedCost === null ? "" : `, ${costText(sum.sharedCost)}`}`;
}

/** unpricedText says what a cost leaves out, or "" when it is complete. */
export function unpricedText(sum: UsageSum): string {
  if (sum.cost === null || sum.unpriced === 0) {
    return "";
  }
  return sum.unpriced === 1 ? "without 1 model that has no price" : `without ${sum.unpriced} models that have no price`;
}

/** dayText is the cost and the tokens of one day, for its tip and its name. */
export function dayText(day: UsageDay): string {
  return `${costText(day.sum.cost)}, ${tokensText(day.sum.tokens)} tokens`;
}
