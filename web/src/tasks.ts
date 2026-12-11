// v0.10.0 group 4: the agent task board.
//
// The session detail carries additive `agent_tasks` rows (status pending,
// running, done, failed, blocked or cancelled; owner agent; depends_on task
// keys; tokens). This module is the pure reader/view model the Agents popover
// and the Trajectory Spawn rows use: it tolerates a missing, partial or old
// server field (no tasks -> no board) and never invents a status.

import { isRecord, readArray, readNumber, readTrimmed } from "./read.ts";
import type { AgentTask, AgentTaskStatus, SessionDetail } from "./types.ts";
import type { LiveAgent } from "./agents.ts";
import { previewText } from "./markdown.ts";

const TASK_STATUSES: ReadonlySet<string> = new Set(["pending", "running", "done", "failed", "blocked", "cancelled"]);

function readStatus(value: unknown): AgentTaskStatus {
  const text = readTrimmed(value).toLowerCase();
  return TASK_STATUSES.has(text) ? (text as AgentTaskStatus) : "pending";
}

function readStrings(value: unknown): readonly string[] {
  const out: string[] = [];
  for (const item of readArray(value)) {
    const text = readTrimmed(item);
    if (text.length > 0) {
      out.push(text);
    }
  }
  return out;
}

function readTokens(raw: Record<string, unknown>): number {
  const direct = readNumber(raw["tokens"]);
  if (direct !== null && direct >= 0) {
    return Math.trunc(direct);
  }
  const prompt = readNumber(raw["tokens_in"]) ?? readNumber(raw["prompt_tokens"]) ?? 0;
  const completion = readNumber(raw["tokens_out"]) ?? readNumber(raw["completion_tokens"]) ?? 0;
  return Math.max(0, Math.trunc(prompt + completion));
}

/**
 * readAgentTasks reads the session detail's additive `agent_tasks` rows. A
 * missing/empty field, or rows without a usable id/key, are skipped; the order
 * is the server's (turn and creation order).
 */
export function readAgentTasks(value: unknown): readonly AgentTask[] {
  const out: AgentTask[] = [];
  let fallback = 0;
  for (const raw of readArray(value)) {
    if (!isRecord(raw)) {
      continue;
    }
    fallback += 1;
    const id = readNumber(raw["id"]);
    const key = readTrimmed(raw["key"]) || readTrimmed(raw["task_key"]) || readTrimmed(raw["task_id"]);
    const title = readTrimmed(raw["title"]);
    if ((id === null || id < 0) && key === "" && title === "") {
      continue;
    }
    const runID = readNumber(raw["agent_run_id"]);
    out.push({
      id: id !== null && id >= 0 ? Math.trunc(id) : fallback,
      key: key.length > 0 ? key : String(id !== null && id >= 0 ? Math.trunc(id) : fallback),
      turn: Math.max(0, Math.trunc(readNumber(raw["turn"]) ?? readNumber(raw["turn_id"]) ?? 0)),
      title: previewText(title, 160),
      brief: previewText(raw["brief"], 400),
      owner: readTrimmed(raw["owner"]),
      effort: readTrimmed(raw["effort"]),
      targets: readStrings(raw["targets"]),
      dependsOn: readStrings(raw["depends_on"]).length > 0 ? readStrings(raw["depends_on"]) : readStrings(raw["dependsOn"]),
      acceptance: previewText(raw["acceptance"], 400),
      status: readStatus(raw["status"]),
      agentRunID: runID !== null && runID >= 0 ? Math.trunc(runID) : null,
      tokens: readTokens(raw),
    });
  }
  return out;
}

/** AgentTaskRow is one task-board row, pre-resolved for display. */
export interface AgentTaskRow {
  readonly id: number;
  readonly key: string;
  readonly turn: number;
  readonly title: string;
  readonly owner: string;
  /** The owner's readable agent name (the id when the agent is unknown). */
  readonly ownerName: string;
  readonly ownerAgentId: string;
  readonly status: AgentTaskStatus;
  readonly statusLabel: string;
  /** "after t1, t2" when the task has dependencies; "" otherwise. */
  readonly dependsLabel: string;
  readonly dependsOn: readonly string[];
  readonly tokens: number;
  readonly effort: string;
}

const STATUS_LABEL: Readonly<Record<AgentTaskStatus, string>> = {
  pending: "pending",
  running: "running",
  done: "done",
  failed: "failed",
  blocked: "blocked",
  cancelled: "cancelled",
};

/** taskAgentId is the owner's agent id when the server put one there. */
function taskAgentId(owner: string, agents: readonly LiveAgent[]): string {
  const text = owner.trim();
  if (text.length === 0) {
    return "";
  }
  if (/^a[0-9]+$/.test(text)) {
    return text;
  }
  for (const agent of agents) {
    if (agent.name === text || agent.id === text) {
      return agent.id;
    }
  }
  return text;
}

/** agentTaskRows resolves the board rows against the session's agents. */
export function agentTaskRows(tasks: readonly AgentTask[], agents: readonly LiveAgent[]): readonly AgentTaskRow[] {
  return tasks.map((task) => {
    const agentId = taskAgentId(task.owner, agents);
    const agent = agents.find((item) => item.id === agentId);
    return {
      id: task.id,
      key: task.key,
      turn: task.turn,
      title: previewText(task.title, 120),
      owner: task.owner,
      ownerName: previewText(agent?.name.length ? agent.name : agentId, 48),
      ownerAgentId: agent === undefined ? "" : agent.id,
      status: task.status,
      statusLabel: STATUS_LABEL[task.status],
      dependsLabel: task.dependsOn.length > 0 ? `after ${task.dependsOn.join(", ")}` : "",
      dependsOn: task.dependsOn,
      tokens: task.tokens,
      effort: task.effort,
    };
  });
}

/** The task board's minimal filter choices (the board stays compact). */
export type TaskFilter = "all" | "pending" | "running" | "done";

export const TASK_FILTERS: readonly TaskFilter[] = ["all", "pending", "running", "done"];

/** filterAgentTaskRows is the minimal task-board filter. */
export function filterAgentTaskRows(rows: readonly AgentTaskRow[], filter: TaskFilter): readonly AgentTaskRow[] {
  switch (filter) {
    case "pending":
      return rows.filter((row) => row.status === "pending");
    case "running":
      return rows.filter((row) => row.status === "running");
    case "done":
      return rows.filter((row) => row.status === "done" || row.status === "failed" || row.status === "blocked" || row.status === "cancelled");
    default:
      return rows;
  }
}

/** taskForAgent finds the task board row an agent run worked: newest owner
 *  match, preferring the run's own turn. Spawn rows use its key and deps. */
export function taskForAgent(
  tasks: readonly AgentTask[],
  agent: Pick<LiveAgent, "id" | "name" | "turn"> & { readonly runID?: number | null; readonly status?: string },
): AgentTask | null {
  if (tasks.length === 0) {
    return null;
  }
  const owner = agent.id;
  let candidates = tasks.filter((task) => task.owner === owner || task.owner === agent.name);
  if (candidates.length === 0) {
    return null;
  }
  // The linked run wins when the server sends its id.
  if (typeof agent.runID === "number" && agent.runID > 0) {
    const linked = candidates.filter((task) => task.agentRunID === agent.runID);
    if (linked.length > 0) {
      return linked[linked.length - 1] ?? null;
    }
  }
  if (agent.turn > 0) {
    const sameTurn = candidates.filter((task) => task.turn === agent.turn);
    if (sameTurn.length > 0) {
      candidates = sameTurn;
    }
  }
  // Prefer the task matching the run's own status (a done run worked a done
  // task; a running run its running task), then the newest row.
  const status = (agent.status ?? "").trim();
  if (status.length > 0) {
    const sameStatus = candidates.filter((task) => task.status === status);
    if (sameStatus.length > 0) {
      return sameStatus[sameStatus.length - 1] ?? null;
    }
  }
  return candidates[candidates.length - 1] ?? null;
}

/** spawnTaskFields is the task id + dependency keys a Spawn row shows. */
export function spawnTaskFields(task: AgentTask | null): { readonly taskId: string; readonly dependsOn: readonly string[] } {
  if (task === null) {
    return { taskId: "", dependsOn: [] };
  }
  return { taskId: task.key, dependsOn: task.dependsOn };
}

/** AgentTasksOf reads the session detail's board; null-safe for old sessions. */
export function agentTasksOf(session: SessionDetail | null): readonly AgentTask[] {
  return session !== null ? readAgentTasks(session.agent_tasks) : [];
}
