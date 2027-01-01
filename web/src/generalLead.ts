// What a general lead has in front of it: the teams below it, the conversations that
// it follows, and the questions of their leads. Without markup.

import type { GlyphName } from "./glyphs.tsx";
import { readActiveTurn } from "./live.ts";
import { isRecord, readArray, readTrimmed } from "./read.ts";
import { readBoard } from "./teamBoard.ts";
import type { Board, SentTeam, TeamRun } from "./teamBoard.ts";
import { conversationState, dollars, isLive } from "./teams.ts";
import type { Team, TeamConversation, Tone } from "./teams.ts";
import type { Question } from "./types.ts";

/** The open question of a team. Only the user answers it. */
export interface TeamAsk {
  readonly team: string;
  readonly sessionId: string;
  readonly turnId: string;
  readonly question: Question;
  readonly board: Board | null;
}

export function readAsks(value: unknown): readonly TeamAsk[] {
  return readArray(isRecord(value) ? value["asks"] : null).flatMap((row): readonly TeamAsk[] => {
    const turnId = isRecord(row) ? readTrimmed(row["turn_id"]) : "";
    // The same reader as for a question in its own conversation.
    const question = isRecord(row) ? (readActiveTurn({ turn_id: turnId, pending_question: row["question"] })?.pending_question ?? null) : null;
    return isRecord(row) && question !== null ? [{ team: readTrimmed(row["team"]), sessionId: readTrimmed(row["session_id"]), turnId, question, board: readBoard(row["board"]) }] : [];
  });
}

/** newsOf are the teams that ended a run, when this message comes from Konsolai; null for one of the user. */
export function newsOf(message: string): readonly string[] | null {
  const names = /^> <team_news>(.*) ended a run\.<\/team_news>$/.exec(message.trim())?.[1];
  if (names === undefined) {
    return null;
  }
  try {
    const value: unknown = JSON.parse(`[${names}]`);
    return Array.isArray(value) ? value.filter((name): name is string => typeof name === "string") : [];
  } catch {
    return [];
  }
}

/** newsText is "App and Texts are over". */
export function newsText(names: readonly string[]): string {
  const last = names.at(-1);
  if (last === undefined) {
    return "A team is over";
  }
  return names.length === 1 ? `${last} is over` : `${names.slice(0, -1).join(", ")} and ${last} are over`;
}

export interface FollowedTeam {
  readonly team: string;
  readonly sessionId: string;
  readonly mark: GlyphName;
  readonly tone: Tone;
  readonly text: string;
  readonly spent: number | null;
}

/** followed says how the conversations stand that the user began from here. One that was deleted stands nowhere. */
export function followed(sent: readonly SentTeam[], teams: readonly Team[]): readonly FollowedTeam[] {
  return sent.flatMap((one): readonly FollowedTeam[] => {
    const team = teams.find((other) => other.sessions.some((session) => session.id === one.sessionId));
    const session = team?.sessions.find((other) => other.id === one.sessionId);
    if (team === undefined || session === undefined) {
      return [];
    }
    const state = conversationState(session, false);
    return [{ team: team.name, sessionId: one.sessionId, mark: state.mark, tone: state.tone, text: state.label, spent: session.line?.spent ?? null }];
  });
}

/** sentFrom are the conversations of this answer. One that the user wrote to again stands only below the newest. */
export function sentFrom(board: Board, runs: readonly TeamRun[]): readonly SentTeam[] {
  const at = runs.findIndex((run) => run.board === board);
  const later = new Set(at < 0 ? [] : runs.slice(at + 1).flatMap((run) => (run.board.sent ?? []).map((one) => one.sessionId)));
  return (board.sent ?? []).filter((one) => !later.has(one.sessionId));
}

/** alsoAtWork are the teams below the general lead that work or wait for the user and were not written to from here. */
export function alsoAtWork(teams: readonly Team[], place: number | null, known: readonly SentTeam[]): readonly SentTeam[] {
  return teams
    .filter((team) => !team.general && team.toGeneral && team.projectId === place)
    .flatMap((team) => team.sessions.filter((session) => isLive(session) && !known.some((one) => one.sessionId === session.id)).map((session) => ({ team: team.name, teamId: team.id, sessionId: session.id })));
}

/** One team on the Work page of a general lead. */
export interface UnderLead {
  readonly team: Team;
  /** The conversation that counts now: one that needs the user, one at work, or the last one. */
  readonly session: TeamConversation | null;
}

const weight = (session: TeamConversation): number => (session.needs !== null ? 2 : session.line?.state === "works" || session.line?.state === "queued" ? 1 : 0);

/** underLead are the teams that report to the general lead, those that need the user or work first. */
export function underLead(teams: readonly Team[]): readonly UnderLead[] {
  return teams
    .filter((team) => !team.general && team.toGeneral)
    .map((team) => ({ team, session: [...team.sessions].sort((a, b) => weight(b) - weight(a) || b.updatedAt.localeCompare(a.updatedAt))[0] ?? null }))
    .sort((a, b) => (b.session === null ? -1 : weight(b.session)) - (a.session === null ? -1 : weight(a.session)) || a.team.name.localeCompare(b.team.name));
}

/** leadTitle is "1 team needs you, 2 work". */
export function leadTitle(rows: readonly UnderLead[]): string {
  const needs = rows.filter((row) => row.session !== null && weight(row.session) === 2).length;
  const works = rows.filter((row) => row.session !== null && weight(row.session) === 1).length;
  const parts = [...(needs > 0 ? [`${needs} ${needs === 1 ? "team needs" : "teams need"} you`] : []), ...(works > 0 ? [needs > 0 ? `${works} ${works === 1 ? "works" : "work"}` : `${works} ${works === 1 ? "team works" : "teams work"}`] : [])];
  return parts.length === 0 ? "No team works now" : parts.join(", ");
}

/** leadCost is what the last runs of its teams cost together. */
export function leadCost(rows: readonly UnderLead[]): string {
  const spent = rows.reduce((sum, row) => sum + (row.session?.line?.spent ?? 0), 0);
  return `${rows.length} ${rows.length === 1 ? "team" : "teams"}, ${dollars(spent)} in their last runs`;
}
