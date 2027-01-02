// What a worker of a team does between two steps, from the event agent_now.

import { formatTokens } from "./format.ts";
import { minutes } from "./teams.ts";
import { isRecord, readNumber, readText, readTrimmed } from "./read.ts";

export interface MemberNow {
  readonly phase: "waits" | "thinks" | "writes" | "runs" | "looks";
  /** How much of this phase came so far. */
  readonly tokens: number;
  /** The end of what it thinks in this call, or the command that runs. */
  readonly text: string;
  /** When the command or the look began, or 0. */
  readonly since: number;
}

export type MembersNow = Readonly<Record<string, MemberNow>>;

const PHASES: Readonly<Record<string, MemberNow["phase"]>> = { waiting_first_token: "waits", thinking: "thinks", streaming: "writes", command: "runs", page: "looks" };

/** withMemberNow puts the newest state of one worker in place of the one before. */
export function withMemberNow(all: MembersNow, data: unknown): MembersNow {
  const name = isRecord(data) ? readTrimmed(data["agent"]) : "";
  if (!isRecord(data) || name.length === 0) {
    return all;
  }
  const phase = PHASES[readText(data["phase"])];
  const others = Object.fromEntries(Object.entries(all).filter(([one]) => one !== name));
  return phase === undefined ? others : { ...others, [name]: { phase, tokens: Math.max(0, readNumber(data["tokens"]) ?? 0), text: readText(data["text"]).trim(), since: Math.max(0, readNumber(data["since"]) ?? 0) } };
}

/** A command that runs longer than this is worth a look. */
const LONG_MS = 60_000;

/** longLine says in the card that a command runs for a long time, or "". */
export function longLine(now: MemberNow | undefined, at: number): string {
  return now === undefined || now.phase !== "runs" || now.since === 0 || at - now.since < LONG_MS ? "" : `One command runs for ${minutes(at - now.since)}: ${now.text}`;
}

/** nowLine says in one line what the worker does. */
export function nowLine(now: MemberNow, at: number): string {
  const size = now.tokens > 0 ? `, ${formatTokens(now.tokens)} tokens so far` : "";
  const time = now.since > 0 && at - now.since >= 1000 ? `, for ${minutes(at - now.since)}` : "";
  switch (now.phase) {
    case "waits":
      return "Waits for the model";
    case "thinks":
      return `Thinks${size}`;
    case "writes":
      return `Writes its next step${size}`;
    case "runs":
      return `Runs a command${time}`;
    case "looks":
      return `Looks at its page in the browser${time}`;
  }
}
