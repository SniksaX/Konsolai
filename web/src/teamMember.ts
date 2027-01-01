// The conversation with one worker of a team: what the lead gave it, what the user wrote
// to it, what it did and what it answered, over all runs of the conversation.

import { readAgentRuns } from "./agents.ts";
import type { LiveAgent } from "./agents.ts";
import { isRecord, readArray, readNumber, readText, readTrimmed } from "./read.ts";
import type { BoardMember, TeamRun } from "./teamBoard.ts";
import type { Message } from "./types.ts";

export type MemberPart =
  | { readonly by: "you"; readonly key: string; readonly text: string }
  /** more is what came with the task: the agreement, and notes of others. */
  | { readonly by: "lead"; readonly key: string; readonly text: string; readonly more: string }
  /** steps is null when it only answered. */
  | { readonly by: "member"; readonly key: string; readonly steps: LiveAgent | null; readonly answer: string; readonly running: boolean }
  /** The report of the lead, in a run that began with a message to this worker. */
  | { readonly by: "report"; readonly key: string; readonly text: string };

/** These begin a message of the user in the talk of a worker, see worker.go. */
const WROTE = "The user wrote to you: ";
const NOW = ", who reads it now";

/** What Konsolai puts below words about an element of a page, see internal/design. */
const ABOUT = "\n\n<picked_element ";

/** toMember is a message to a worker as the conversation of the team has it. */
export function toMember(title: string, text: string): string {
  return `To ${title}: ${text}`;
}

/** saidText is how the user reads a message to a worker. That it was read at once is for the lead. */
export function saidText(text: string): string {
  const head = text.slice(0, text.indexOf(": ") + 2);
  return head.startsWith("To ") && head.endsWith(`${NOW}: `) ? `${head.slice(0, -NOW.length - 2)}: ${text.slice(head.length)}` : text;
}

/** wordsFor is the text of a message to this worker, or null. reads: the worker got it itself. */
export function wordsFor(title: string, text: string): { readonly text: string; readonly reads: boolean } | null {
  for (const [head, reads] of [[`To ${title}${NOW}: `, true], [`To ${title}: `, false]] as const) {
    if (text.startsWith(head)) {
      return { text: text.slice(head.length).trim(), reads };
    }
  }
  return null;
}

/** What was typed to a member and not sent, while another view hides its box. */
const typed = new Map<string, string>();

export function typedTo(id: string): string {
  return typed.get(id) ?? "";
}

export function keepTyped(id: string, text: string): void {
  if (text.length > 0) {
    typed.set(id, text);
  } else {
    typed.delete(id);
  }
}

interface Task {
  readonly id: string;
  readonly text: string;
  readonly more: string;
}

const TASK = /(?:^|\n\n)Your task (\S+): /;
/** What Konsolai puts below the words of the lead. */
const MORE = /\n\n?(?=The agreement of the team, version \d+:|The notes of \S+ for \S+\. )/;

function taskIn(text: string): Task | null {
  const found = TASK.exec(text);
  if (found === null) {
    return null;
  }
  const [goal = "", ...more] = text.slice(found.index + found[0].length).split(MORE);
  return { id: found[1] ?? "", text: goal.trim(), more: [text.slice(0, found.index).trim(), ...more.map((part) => part.trim())].filter((part) => part.length > 0).join("\n\n") };
}

/** These calls end the work of a worker. */
const END: readonly string[] = ["finish", "cannot_do"];

function callName(call: unknown): string {
  return isRecord(call) && isRecord(call["function"]) ? readText(call["function"]["name"]) : "";
}

/** answerOf is the report of a worker: its call of finish, or its last words. */
function answerOf(messages: readonly Record<string, unknown>[]): string {
  for (const message of [...messages].reverse()) {
    if (message["role"] !== "assistant") {
      continue;
    }
    for (const call of readArray(message["tool_calls"])) {
      const fn = isRecord(call) && isRecord(call["function"]) ? call["function"] : null;
      if (fn === null || !isRecord(call) || !END.includes(callName(call))) {
        continue;
      }
      try {
        const args: unknown = JSON.parse(readText(fn["arguments"]));
        const said = isRecord(args) ? readTrimmed(args["summary"]) || readTrimmed(args["reason"]) : "";
        if (said.length > 0) {
          return said;
        }
      } catch {
        // A very long call comes cut. Its result has the text too.
      }
      return readTrimmed(messages.find((one) => one["role"] === "tool" && one["tool_call_id"] === call["id"])?.["content"]);
    }
    return readArray(message["tool_calls"]).length === 0 ? readTrimmed(message["content"]) : "";
  }
  return "";
}

/** partsOfTalk splits one talk at what others said. */
function partsOfTalk(row: Record<string, unknown>, id: string, running: boolean): { readonly parts: readonly MemberPart[]; readonly tasks: ReadonlyMap<string, string> } {
  const parts: MemberPart[] = [];
  const tasks = new Map<string, string>();
  let own: Record<string, unknown>[] = [];
  let last = "";
  const flush = (open: boolean): void => {
    if (own.length === 0 && !open) {
      return;
    }
    const ids = new Set(own.flatMap((message) => readArray(message["tool_calls"]).map((call) => (isRecord(call) ? call["id"] : null))));
    // The reader knows sub-agents by their number; a worker has a name.
    const steps = readAgentRuns([{ ...row, agent: "a1", status: open ? "running" : "done", duration_ms: null, steps: readArray(row["steps"]).filter((step) => isRecord(step) && ids.has(step["call_id"])), transcript: own }])[0] ?? null;
    const does = own.some((message) => readArray(message["tool_calls"]).some((call) => !END.includes(callName(call))));
    parts.push({ by: "member", key: `${id}-${parts.length}`, steps: does || open ? steps : null, answer: open ? "" : answerOf(own), running: open });
    own = [];
  };
  for (const message of readArray(row["transcript"]).filter(isRecord)) {
    if (message["role"] !== "user") {
      own.push(message);
      continue;
    }
    flush(false);
    const [head = "", ...wrote] = readText(message["content"]).split(WROTE);
    const task = taskIn(head);
    if (task !== null && task.id !== last) {
      last = task.id;
      const key = `${id}-${parts.length}`;
      tasks.set(key, task.id);
      parts.push({ by: "lead", key, text: task.text, more: task.more });
    } else if (head.trim().length > 0) {
      parts.push({ by: "lead", key: `${id}-${parts.length}`, text: "", more: task?.more ?? head.trim() });
    }
    for (const text of wrote) {
      parts.push({ by: "you", key: `${id}-${parts.length}`, text: (text.split(ABOUT)[0] ?? "").trim() });
    }
  }
  flush(running);
  return { parts, tasks };
}

export interface MemberTalk {
  readonly member: BoardMember;
  /** The rows of GET /api/sessions/{id}/team/talk. */
  readonly talks: readonly unknown[];
  readonly runs: readonly TeamRun[];
  readonly messages: readonly Pick<Message, "seq" | "role" | "content" | "created_at">[];
  /** Messages that this page sent and the history does not have yet. */
  readonly said: readonly string[];
}

/** memberParts is the whole conversation with one worker, the oldest first. */
export function memberParts({ member, talks, runs, messages, said }: MemberTalk): readonly MemberPart[] {
  const rows = talks.filter(isRecord);
  const newest = runs.at(-1);
  // A message of the user stands before the first thing that the lead or the worker did after it.
  const placed: { readonly at: number; readonly parts: MemberPart[] }[] = [];
  const got: string[] = [];
  rows.forEach((row, index) => {
    const turn = readNumber(row["turn"]) ?? 0;
    // The run of the stream has no number until the list of the runs is loaded again.
    const run = runs.find((one) => one.turn === turn) ?? (newest?.live === true && newest.turn === 0 ? newest : undefined);
    const running = index === rows.length - 1 && member.state === "working" && run !== undefined && run === newest && run.live;
    const { parts, tasks } = partsOfTalk(row, `t${turn}`, running);
    // A run that was paused and went on began with the turn before.
    let at = Math.min(run?.startedAt ?? Number.POSITIVE_INFINITY, run?.board.began ?? Number.POSITIVE_INFINITY, Date.parse(readText(row["started_at"])) || Number.POSITIVE_INFINITY);
    let group: MemberPart[] = [];
    placed.push({ at, parts: group });
    for (const part of parts) {
      const began = run?.board.tasks.find((task) => task.id === tasks.get(part.key))?.spans[0]?.from;
      if (began !== undefined && began >= at) {
        at = began;
        group = [];
        placed.push({ at, parts: group });
      }
      group.push(part);
      if (part.by === "you") {
        got.push(part.text);
      }
    }
  });
  const words = messages.flatMap((message) => {
    const word = message.role === "user" ? wordsFor(member.title, message.content.trim()) : null;
    return word === null ? [] : [{ ...word, seq: message.seq, at: Date.parse(message.created_at ?? "") }];
  });
  for (const word of words) {
    const known = word.reads ? got.indexOf(word.text) : -1;
    if (known >= 0) {
      got.splice(known, 1);
      continue;
    }
    const next = placed.findIndex((one) => one.at >= word.at);
    placed.splice(next < 0 ? placed.length : next, 0, { at: Number.isNaN(word.at) ? Number.POSITIVE_INFINITY : word.at, parts: [{ by: "you", key: `m${word.seq}`, text: word.text }] });
  }
  for (const run of runs) {
    const mine = words.some((word) => word.seq === run.userSeq);
    if (mine && run.report.length > 0) {
      const at = run.endedAt ?? Number.POSITIVE_INFINITY;
      const next = placed.findIndex((one) => one.at > at);
      placed.splice(next < 0 ? placed.length : next, 0, { at, parts: [{ by: "report", key: `r${run.turn}`, text: run.report }] });
    }
  }
  const out = placed.flatMap((one) => one.parts);
  const open = messages.filter((message) => message.role === "user").map((message) => message.content.trim());
  said.forEach((text, index) => {
    const word = wordsFor(member.title, text.trim());
    const known = open.indexOf(text.trim());
    if (known >= 0) {
      open.splice(known, 1);
    } else if (word !== null && !(word.reads && got.includes(word.text))) {
      out.push({ by: "you", key: `s${index}`, text: word.text });
    }
  });
  return out;
}
