// What the home page says: the recent sessions in the order of who needs the
// user, the promise of the flow under the box, and the three starters.

import { formatAge } from "./format.ts";
import { waitingText } from "./review.ts";
import { needsAnswer } from "./turns.ts";
import type { RunningTurnView } from "./turns.ts";
import type { ProjectGroup, SessionSummary } from "./types.ts";

export type AgentFlow = "try_first" | "plan_first";

/** readFlow reads the config value `agent.flow`; null means that nobody knows it. */
export function readFlow(value: unknown): AgentFlow | null {
  return value === "try_first" || value === "plan_first" ? value : null;
}

export interface FlowLine {
  readonly text: string;
  readonly tone: "muted" | "warn";
}

/**
 * flowLine is the line under the box. sandboxText is the badge text of the
 * server, empty while the sandbox works. A missing sandbox is said even when the
 * flow is unknown, because it is true for both flows.
 */
export function flowLine(flow: AgentFlow | null, sandboxText: string): FlowLine | null {
  const sandbox = sandboxText.trim();
  if (sandbox.length > 0) {
    return {
      text: /container/i.test(sandbox)
        ? "No sandbox inside this container: the container is the only wall"
        : "No sandbox: commands run on your machine",
      tone: "warn",
    };
  }
  switch (flow) {
    case "try_first":
      return { text: "It tries in a sealed copy. You keep what already works.", tone: "muted" };
    case "plan_first":
      return { text: "You approve the plan. Linux keeps every command inside it.", tone: "muted" };
    case null:
      return null;
  }
}

export interface Starter {
  readonly title: string;
  readonly note: string;
  /** Goes into the box; the user reads it and sends it. */
  readonly text: string;
}

export const STARTERS: readonly Starter[] = [
  {
    title: "Fix a failing test",
    note: "Runs it, fixes it, runs it again",
    text: "Run the tests. If one fails, find out why, fix the code and run them again.",
  },
  {
    title: "Add tests to a file",
    note: "Installs what it needs, asks first",
    text: "Write tests for the file I name. Add a test runner if the project has none.",
  },
  {
    title: "Explain this project",
    note: "Reads only, changes nothing",
    text: "Explain this project: what it does, how it is built, and where to start reading.",
  },
];

export interface RecentSession {
  readonly id: string;
  readonly title: string;
  readonly state: "waiting" | "running" | "failed" | "rest";
  /** What the session waits for, does, or why it failed; empty for the rest. */
  readonly text: string;
  /** "31m ago"; empty when it is not known. */
  readonly age: string;
  readonly action: string;
}

const STATE_ORDER: Readonly<Record<RecentSession["state"], number>> = { waiting: 0, running: 1, failed: 2, rest: 3 };

const ACTIONS: Readonly<Record<RecentSession["state"], string>> = {
  waiting: "Review",
  running: "Watch",
  failed: "Open",
  rest: "Open",
};

function oneLine(value: unknown): string {
  return typeof value === "string" ? value.replace(/\s+/g, " ").trim() : "";
}

function ageOf(session: SessionSummary, now: number): number | null {
  if (typeof session.age_ms === "number" && Number.isFinite(session.age_ms) && session.age_ms >= 0) {
    return session.age_ms;
  }
  const at = typeof session.updated_at === "string" ? Date.parse(session.updated_at) : Number.NaN;
  return Number.isFinite(at) ? Math.max(0, now - at) : null;
}

function phaseWords(phase: string): string {
  switch (phase) {
    case "waiting_first_token":
      return "Waiting for the first token";
    case "thinking":
      return "Thinking";
    case "streaming":
      return "Writing the answer";
    default:
      return "Running";
  }
}

function runningText(view: RunningTurnView): string {
  if (view.stopping) {
    return "Stopping…";
  }
  const tool = view.tools.map((item) => oneLine(item.summary) || oneLine(item.tool)).find((name) => name.length > 0);
  return tool !== undefined ? `Running ${tool}` : phaseWords(view.phase);
}

function stateOf(view: RunningTurnView | undefined, session: SessionSummary | null): Pick<RecentSession, "state" | "text"> {
  if (view !== undefined) {
    if (!view.waitingForAnswer || view.stopping) {
      return { state: "running", text: runningText(view) };
    }
    const question = view.pendingQuestion;
    const asks = question !== null && needsAnswer(question) ? oneLine(waitingText(question)) : "";
    return { state: "waiting", text: asks || "Waits for your answer" };
  }
  if (session?.status === "failed") {
    return { state: "failed", text: oneLine(session.last_reason) || "Failed" };
  }
  return { state: "rest", text: "" };
}

/**
 * recentSessions lists at most `most` sessions: those that wait for the user,
 * then running, then failed, then the rest; the newest first in each group.
 * A turn whose session is not in the list yet still shows: its question must
 * not get lost.
 */
export function recentSessions(
  projects: readonly ProjectGroup[],
  views: readonly RunningTurnView[],
  now: number = Date.now(),
  most = 5,
): RecentSession[] {
  const turns = new Map<string, RunningTurnView>();
  for (const view of views) {
    const known = turns.get(view.sessionId);
    if (view.sessionId.length > 0 && (known === undefined || (view.waitingForAnswer && !known.waitingForAnswer))) {
      turns.set(view.sessionId, view);
    }
  }
  const sessions = new Map<string, SessionSummary | null>();
  for (const project of projects) {
    for (const session of Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : []) {
      if (!sessions.has(session.id)) {
        sessions.set(session.id, session);
      }
    }
  }
  for (const id of turns.keys()) {
    if (!sessions.has(id)) {
      sessions.set(id, null);
    }
  }
  return [...sessions]
    .map(([id, session]) => ({ id, session, ageMs: session === null ? null : ageOf(session, now), ...stateOf(turns.get(id), session) }))
    .sort((a, b) => STATE_ORDER[a.state] - STATE_ORDER[b.state] || (a.ageMs ?? Number.MAX_VALUE) - (b.ageMs ?? Number.MAX_VALUE))
    .slice(0, Math.max(0, most))
    .map(({ id, session, ageMs, state, text }) => ({
      id,
      title: oneLine(session?.title) || "Untitled session",
      state,
      text,
      age: ageMs === null ? "" : formatAge(ageMs),
      action: ACTIONS[state],
    }));
}
