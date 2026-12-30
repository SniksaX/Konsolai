// The conversation of a team. A message to the lead is stored as a message of
// the user, so one run can be several turns of the history; here it is one again.

import type { TurnView } from "./conversation.ts";
import type { TeamRun } from "./teamBoard.ts";
import type { Message as StoredMessage } from "./types.ts";

export interface TeamWords {
  readonly by: "lead" | "you";
  readonly text: string;
}

export interface TeamTurn {
  readonly turn: TurnView;
  readonly run: TeamRun | null;
  /** What the lead said first, before the card. */
  readonly first: string;
  /** After the card: the messages to the lead, each with what it said to it. */
  readonly then: readonly TeamWords[];
}

type Message = Pick<StoredMessage, "seq" | "role" | "content" | "tool_calls">;

/** wordsIn are the words of a run in their order: what the lead says goes along with a call of a tool. */
function wordsIn(messages: readonly Message[], from: number, to: number): readonly TeamWords[] {
  return messages.flatMap((message): readonly TeamWords[] => {
    const text = typeof message.content === "string" ? message.content.trim() : "";
    if (typeof message.seq !== "number" || message.seq <= from || message.seq >= to || text.length === 0) {
      return [];
    }
    if (message.role === "user") {
      return [{ by: "you", text }];
    }
    return message.role === "assistant" && Array.isArray(message.tool_calls) && message.tool_calls.length > 0 ? [{ by: "lead", text }] : [];
  });
}

/** partOfRun: the turn before did not end, so this one is a message to its lead. */
function partOfRun(turn: TurnView, before: TurnView, runs: readonly TeamRun[]): boolean {
  if (turn.userSeq === null || runs.some((run) => run.userSeq === turn.userSeq)) {
    return false;
  }
  return !before.live && before.answerHtml === null && before.answerText.trim().length === 0 && before.failureReason === null;
}

function joined(parts: readonly TurnView[]): TurnView {
  const [first, last] = [parts[0] as TurnView, parts[parts.length - 1] as TurnView];
  return {
    ...last,
    key: first.key,
    userSeq: first.userSeq,
    userText: first.userText,
    sentAt: first.sentAt ?? null,
    pictures: first.pictures ?? [],
    picked: first.picked ?? null,
    files: [...new Set(parts.flatMap((part) => part.files))],
    notes: parts.flatMap((part) => part.notes),
    onMachine: parts.some((part) => part.onMachine === true),
  };
}

/**
 * teamTurns makes one turn of each run and finds what was said in it. said are
 * the messages to the lead that this page sent and the history does not have yet.
 */
export function teamTurns(turns: readonly TurnView[], runs: readonly TeamRun[], said: readonly string[], messages: readonly Message[]): readonly TeamTurn[] {
  const groups: TurnView[][] = [];
  for (const turn of turns) {
    const group = groups.at(-1);
    const before = group?.at(-1);
    if (group !== undefined && before !== undefined && partOfRun(turn, before, runs)) {
      group.push(turn);
    } else {
      groups.push([turn]);
    }
  }
  return groups.map((parts, index) => {
    const turn = joined(parts);
    // Just after its end a run can still be listed as working, and without its message.
    const newest = index === groups.length - 1 ? runs.filter((one) => one.live).at(-1) : undefined;
    const run = runs.find((one) => one.userSeq !== null && one.userSeq === turn.userSeq) ?? newest ?? null;
    const from = turn.userSeq ?? run?.userSeq ?? null;
    const known = from === null ? [] : wordsIn(messages, from, groups[index + 1]?.[0]?.userSeq ?? Number.POSITIVE_INFINITY);
    // The stream can be ahead of the history.
    const heard = turn.live ? turn.work.rows.filter((row) => row.narration === true && row.target.trim().length > 0).map((row) => row.target.trim()) : [];
    const words = [...known, ...heard.filter((text) => !known.some((word) => word.by === "lead" && word.text.startsWith(text))).map((text): TeamWords => ({ by: "lead", text }))];
    const first = words[0]?.by === "lead" ? words[0].text : "";
    const rest = first.length > 0 ? words.slice(1) : words;
    // The lead talks to itself between its steps. Only its answer to the user counts, and the newest line.
    const then = rest.filter((word, at) => word.by === "you" || rest[at - 1]?.by === "you" || (turn.running && at === rest.length - 1));
    if (turn.live) {
      const open = known.filter((word) => word.by === "you").map((word) => word.text);
      for (const text of said) {
        const at = open.indexOf(text.trim());
        if (at >= 0) {
          open.splice(at, 1);
        } else {
          then.push({ by: "you", text });
        }
      }
    }
    // A pause is no failure, and the card of the run says why.
    const paused = run?.board.line.state === "paused" && run.board.line.why.length > 0;
    return { turn: paused ? { ...turn, failureReason: null } : turn, run, first, then: then.filter((word) => word.by === "you" || (word.text !== first && word.text !== turn.answerText.trim())) };
  });
}
