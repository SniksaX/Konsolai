// What a worker of a team does between two steps, from the event agent_now.

import { formatTokens } from "./format.ts";
import { isRecord, readNumber, readText, readTrimmed } from "./read.ts";

export interface MemberNow {
  readonly phase: "waits" | "thinks" | "writes";
  /** How much of this phase came so far. */
  readonly tokens: number;
  /** The end of what it thinks in this call. */
  readonly text: string;
}

export type MembersNow = Readonly<Record<string, MemberNow>>;

const PHASES: Readonly<Record<string, MemberNow["phase"]>> = { waiting_first_token: "waits", thinking: "thinks", streaming: "writes" };

/** withMemberNow puts the newest state of one worker in place of the one before. */
export function withMemberNow(all: MembersNow, data: unknown): MembersNow {
  const name = isRecord(data) ? readTrimmed(data["agent"]) : "";
  if (!isRecord(data) || name.length === 0) {
    return all;
  }
  const phase = PHASES[readText(data["phase"])];
  const others = Object.fromEntries(Object.entries(all).filter(([one]) => one !== name));
  return phase === undefined ? others : { ...others, [name]: { phase, tokens: Math.max(0, readNumber(data["tokens"]) ?? 0), text: readText(data["text"]).trim() } };
}

/** nowLine says in one line what the worker does. */
export function nowLine(now: MemberNow): string {
  const size = now.tokens > 0 ? `, ${formatTokens(now.tokens)} tokens so far` : "";
  switch (now.phase) {
    case "waits":
      return "Waits for the model";
    case "thinks":
      return `Thinks${size}`;
    case "writes":
      return `Writes its next step${size}`;
  }
}
