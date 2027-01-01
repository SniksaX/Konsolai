// The conversation of a team. A message to the lead is stored as a message of
// the user, so one run can be several turns of the history; here it is one again.

import type { WorkRow } from "./answerView.ts";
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
  /** After the card and before the report: what the lead said on the way, and the messages to it. */
  readonly then: readonly TeamWords[];
  /** What the lead did itself, step by step. */
  readonly steps: readonly WorkRow[];
  /** What the lead thought in this run, as far as the page heard it. */
  readonly thinks: string;
}

const NO_STEPS: readonly WorkRow[] = [];

/** stepsOf are the steps of the lead in this run. */
export function stepsOf(parts: readonly TeamTurn[], run: TeamRun): readonly WorkRow[] {
  return parts.find((part) => part.run === run)?.steps ?? NO_STEPS;
}

/** thinksOf is what the lead thought in this run. */
export function thinksOf(parts: readonly TeamTurn[], run: TeamRun): string {
  return parts.find((part) => part.run === run)?.thinks ?? "";
}

/** The board says what the tools of a team did. */
const ownStep = (row: WorkRow): boolean => !/^team_/.test(row.verb) && !/^team_/.test(row.target);

type Message = Pick<StoredMessage, "seq" | "role" | "content" | "tool_calls">;

/** The words that go with this call are the report, which stands only at the end. */
const REPORT = "finish";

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
    const calls = message.role === "assistant" && Array.isArray(message.tool_calls) ? message.tool_calls : [];
    return calls.length > 0 && !calls.some((call) => call.function.name === REPORT) ? [{ by: "lead", text }] : [];
  });
}

const plain = (text: string): string => text.replace(/[\s*_#`>-]+/g, " ").trim();

/** begins says that a text is the report or its beginning, also when one of the two is formatted. */
function begins(text: string, report: string): boolean {
  const [part, whole] = [plain(text), plain(report)];
  return part.length > 0 && whole.startsWith(part);
}

/** partOfRun: the turn before did not end, so this one is a message to its lead. first is the turn that began the run. */
function partOfRun(turn: TurnView, before: TurnView, first: TurnView, runs: readonly TeamRun[]): boolean {
  if (turn.userSeq === null || runs.some((run) => run.userSeq === turn.userSeq)) {
    return false;
  }
  // Sent after the end of that run, it began the next one, which the list does not have yet.
  const ended = runs.find((run) => run.userSeq === first.userSeq)?.endedAt ?? null;
  if (ended !== null && Date.parse(turn.sentAt ?? "") > ended) {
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
    if (group !== undefined && before !== undefined && partOfRun(turn, before, group[0] as TurnView, runs)) {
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
    // The stream has the words of the lead only cut, so they come from the history.
    const known = from === null ? [] : wordsIn(messages, from, groups[index + 1]?.[0]?.userSeq ?? Number.POSITIVE_INFINITY);
    const words = known.filter((word) => word.by === "you" || !(begins(word.text, turn.answerText) || begins(word.text, run?.report ?? "")));
    const first = words[0]?.by === "lead" ? words[0].text : "";
    const then = first.length > 0 ? words.slice(1) : [...words];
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
    return { turn: paused ? { ...turn, failureReason: null } : turn, run, first, then, steps: parts.flatMap((part) => part.work.rows).filter(ownStep), thinks: parts.map((part) => part.work.reasoning.trim()).filter((text) => text.length > 0).join("\n\n") };
  });
}
