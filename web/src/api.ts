// Typed client for docs/web-api.md (v1). Every request is same-origin and
// carries the key of this page (key.ts).

import type { Picked } from "./pick.ts";
import type {
  ActiveTurn,
  AnswerRequest,
  ApiErrorBody,
  ApiErrorCode,
  Bootstrap,
  ClearSessionsRequest,
  CommandRunRequest,
  FsListQuery,
  FsMkdirRequest,
  RegenerateRequest,
  SessionsQuery,
  SessionsResponse,
  SessionDetail,
  SessionPatch,
  SessionQuery,
  StatusResponse,
  StreamEventType,
  StreamFrame,
  TrajectoryResponse,
  TurnCreated,
  TurnRequest,
} from "./types";
import { createDeduper, decideActiveReconnect, decideReconnect, isTerminalType, reconnectDelayMs } from "./stream";
import type { ActiveProbe, StreamEnd } from "./stream";
import { logUnknownFrameType, readActiveTurn } from "./live";
import { apiFetch } from "./key";
import { released } from "./pointerHold";
import { mentionsURL } from "./mention";
import type { Picture } from "./pictures";
import { readUndoAnswer } from "./undo";
import type { UndoAnswer, UndoRequest } from "./undo";
import { tellTabs } from "./shared";
import type { TeamCard } from "./teams";
import { readUsage } from "./usage";
import type { UsageAnswer, UsageRange } from "./usage";
import { agentMessageURL, agentRenameURL, agentResumeURL, agentStopURL } from "./agents";

export class ApiError extends Error {
  readonly code: ApiErrorCode;
  readonly status: number;
  readonly method: string;
  readonly path: string;
  /** The provider that the server asks about, with the code ask_remote. */
  readonly host: string;

  constructor(code: ApiErrorCode, message: string, status: number, method = "", path = "", host = "") {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
    this.method = method;
    this.path = path;
    this.host = host;
  }
}

/**
 * networkError wraps a request that never reached the server (the browser's
 * bare "Failed to fetch"): it names the request and the likely cause, so the
 * page can say what failed and offer Retry (0.7.1 A11).
 */
export function networkError(method: string, path: string, cause: unknown): ApiError {
  const detail = cause instanceof Error && cause.name === "AbortError" ? "the request was cancelled" : "the connection failed";
  return new ApiError(
    "network",
    `Could not reach the Konsolai server (${method} ${path}): ${detail}. Is konsolai web still running?`,
    0,
    method,
    path,
  );
}

/** describeApiError is the one-line text of a failed request for the page. */
export function describeApiError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === "network" || error.code === "pick_changed") {
      return error.message;
    }
    const where = error.method.length > 0 && error.path.length > 0 ? `${error.method} ${error.path}` : "";
    const status = error.status > 0 ? ` (${error.status})` : "";
    return where.length > 0 ? `${where}${status}: ${error.message}` : error.message;
  }
  return error instanceof Error && error.message.length > 0 ? error.message : String(error);
}

/**
 * F3: the settings/approval/regenerate routes are server-version dependent:
 * a 404/405/501 means the endpoint is not advertised, not a user-facing error.
 */
export function isUnsupportedEndpoint(error: unknown): boolean {
  return (
    error instanceof ApiError && (error.status === 404 || error.status === 405 || error.status === 501)
  );
}

/**
 * F2: a 400/404/405/409/501 from PATCH /api/sessions/{id} with approval_mode
 * can simply mean an older server that only supports titles; the page keeps
 * the optimistic selector and stays silent.
 */
export function isApprovalWriteUnsupported(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    (error.status === 400 || error.status === 404 || error.status === 405 || error.status === 409 || error.status === 501)
  );
}

/**
 * F9: the server reports a question that is no longer pending either as 404 or
 * as a 400 whose message names the expired question/turn.
 */
export function isExpiredQuestionError(error: unknown): boolean {
  if (!(error instanceof ApiError)) {
    return false;
  }
  if (error.status === 404) {
    return true;
  }
  if (error.status !== 400 && error.status !== 409) {
    return false;
  }
  const message = error.message.toLowerCase();
  return message.includes("question is not pending") || message.includes("turn is not active");
}

/** Only what changes. */
export interface ProjectChange {
  readonly name?: string;
  readonly folder?: string;
  readonly rules?: string;
}

export interface StreamTarget {
  readonly session?: string;
  readonly turn?: string;
  /** Resume after this SSE id (sent as the Last-Event-ID request header). */
  readonly lastEventId?: string;
}

/** Why an event stream stopped for good. */
export type StreamCloseReason = "terminal" | "idle" | "gave-up";

export interface StreamHandlers {
  readonly onEvent: (frame: StreamFrame) => void;
  readonly onError: (error: Error) => void;
  readonly onOpen?: () => void;
  /** The server answered 204: it has no active turn for this target. */
  readonly onIdle?: () => void;
  /** Called once when the stream ends for good. */
  readonly onClosed?: (reason: StreamCloseReason) => void;
  readonly onReconnect?: (attempt: number) => void;
  /**
   * When set, the stream asks the server whether the turn is still running
   * after every non-terminal end and keeps reconnecting for as long as the
   * answer is "active". Without it the legacy bounded policy applies.
   */
  readonly probeActive?: () => Promise<ActiveProbe> | ActiveProbe;
}

/** A team that is not saved yet. project_id 0 is "No project". */
export interface NewTeam {
  readonly project_id: number;
  readonly general: boolean;
  readonly to_general: boolean;
  readonly card: TeamCard;
}

export interface TeamChange {
  readonly updated_at: string;
  readonly card?: TeamCard;
  readonly to_general?: boolean;
  /** 0 is "No project". Only for a team without a conversation. */
  readonly project_id?: number;
}

export interface WebClient {
  bootstrap(): Promise<Bootstrap>;
  /** Optional because an older adapter may not expose GET /api/status yet. */
  status?(): Promise<StatusResponse>;
  /** Optional because an older server may not expose the active-turn API. */
  activeTurn?(): Promise<ActiveTurn | null>;
  /** v0.8 R8: the running-turn list; raw so the page can accept both shapes. */
  activeTurns?(): Promise<unknown>;
  /** Optional: cancel whatever turn is active, when this tab does not know its id. */
  cancelActiveTurn?(): Promise<void>;
  /** Optional WEB-18 commands API; absent on an older server (501 there too). */
  commands?(): Promise<unknown>;
  runCommand?(request: CommandRunRequest): Promise<unknown>;
  /** v0.8 R2: regenerate contract. */
  regenerateInfo?(sessionId: string): Promise<unknown>;
  regenerate?(sessionId: string, request: RegenerateRequest): Promise<TurnCreated>;
  /** Takes the file changes of a turn back; the answer names what changed since. */
  undoTurn?(sessionId: string, request?: UndoRequest): Promise<UndoAnswer>;
  /** Opens the question about the work of the last "Keep nothing" again, as a turn. */
  bringBack?(sessionId: string): Promise<TurnCreated>;
  /** The apps that Konsolai runs for the user. */
  apps?(): Promise<unknown>;
  /** Stops an app, or forgets one that ended. */
  stopApp?(id: string): Promise<void>;
  appOutput?(id: string): Promise<unknown>;
  /** Gives a running app its address in the page. */
  showApp?(id: string): Promise<unknown>;
  /** Finds the line of an element of a shown app. */
  pickElement?(id: string, clues: Readonly<Record<string, unknown>>): Promise<unknown>;
  /** Asks to start the app that the last turn built, as a turn; with again, the app with that id that ended; with dev, the dev version of that app. */
  startApp?(sessionId: string, other?: { readonly again?: string; readonly dev?: string }): Promise<TurnCreated>;
  /** v0.8 R3: partial session update (title and/or approval mode). */
  patchSession?(id: string, patch: SessionPatch): Promise<unknown>;
  /** v0.8 R5: workspace picker routes. */
  workspaces?(): Promise<unknown>;
  /** WEB-24 F3: check a folder is safe to open as a workspace. */
  fsWorkspace?(path: string): Promise<unknown>;
  /** "@" in the composer: one folder level of the workspace under a prefix. */
  fileMentions?(project: string, query: string): Promise<unknown>;
  /** Registers a folder picked in Open folder as a project; answers its id. */
  openWorkspace?(path: string): Promise<unknown>;
  /** WEB-24 F4: project display preferences (label/hidden/order/parent). */
  getProjectPrefs?(): Promise<unknown>;
  putProjectPref?(update: { readonly path: string; readonly label?: string; readonly hidden?: boolean; readonly parent?: string | null }): Promise<unknown>;
  setProjectOrder?(paths: readonly string[]): Promise<unknown>;
  /** v0.8 R9/R11: settings, secrets, profiles, models, about. */
  getConfig?(): Promise<unknown>;
  setConfig?(input: { readonly key: string; readonly value: unknown }): Promise<unknown>;
  getSecrets?(): Promise<unknown>;
  setSecret?(input: { readonly name: string; readonly value: string }): Promise<void>;
  deleteSecret?(name: string): Promise<void>;
  getProfiles?(): Promise<unknown>;
  setProfile?(input: { readonly name: string }): Promise<unknown>;
  getModels?(): Promise<unknown>;
  /** setup: the first-run save; it creates the config file and goes live. */
  addModel?(input: { readonly name: string; readonly model: string; readonly endpoint: string; readonly setup?: true }): Promise<unknown>;
  /** First-run setup: the local model servers that answer. */
  setupServers?(): Promise<unknown>;
  /** First-run setup: ask one detected model for a short reply. */
  testSetupModel?(input: { readonly server: string; readonly model: string }): Promise<unknown>;
  updateModel?(name: string, patch: Readonly<Record<string, unknown>>): Promise<unknown>;
  /** withKey: its stored key goes too. The answer says why a key stays, or is "". */
  deleteModel?(name: string, withKey?: boolean): Promise<string>;
  probeModel?(name: string): Promise<unknown>;
  getAbout?(): Promise<unknown>;
  /** The hosts that need no question, see "Always for this host". */
  getRemoteHosts?(): Promise<unknown>;
  takeBackRemoteHost?(host: string): Promise<unknown>;
  /** The Consumption page: one row for each day, session and model. */
  getUsage?(days: UsageRange, tz: string): Promise<UsageAnswer>;
  fsList?(query?: FsListQuery): Promise<unknown>;
  fsMkdir?(request: FsMkdirRequest): Promise<unknown>;
  /** Optional WEB-18 history API. */
  deleteSession?(id: string): Promise<void>;
  renameSession?(id: string, title: string): Promise<unknown>;
  clearHistoryMetadata?(): Promise<unknown>;
  clearSessions?(request: ClearSessionsRequest): Promise<unknown>;
  sessions(query?: SessionsQuery): Promise<SessionsResponse>;
  /** R2: an optional older-messages page (before=next_cursor). */
  session(id: string, query?: SessionQuery): Promise<SessionDetail>;
  trajectory(id: string): Promise<TrajectoryResponse>;
  createTurn(request: TurnRequest, pictures?: readonly Picture[]): Promise<TurnCreated>;
  /** Projects: 501 without a database. */
  listProjects?(): Promise<unknown>;
  getProject?(id: number): Promise<unknown>;
  createProject?(project: ProjectChange & { readonly name: string }): Promise<unknown>;
  /** last: the page goes away, so the request has to outlive it. */
  changeProject?(id: number, change: ProjectChange): Promise<unknown>;
  /** The notes of a project. at counts from 0 and was is the text that the page saw there. The answer is the project. */
  addProjectNote?(id: number, text: string): Promise<unknown>;
  changeProjectNote?(id: number, at: number, was: string, text: string): Promise<unknown>;
  removeProjectNote?(id: number, at: number, was: string): Promise<unknown>;
  deleteProject?(id: number): Promise<void>;
  addProjectFile?(id: number, file: File): Promise<unknown>;
  removeProjectFile?(id: number, file: number): Promise<void>;
  /** Takes back that a provider may read the files. The answer is the project. */
  removeProjectHost?(id: number, host: string): Promise<unknown>;
  /** The teams of all projects with their conversations. */
  teams?(): Promise<unknown>;
  createTeam?(team: NewTeam): Promise<unknown>;
  /** updated_at is what the page saw: 409 when the card changed since. last: the page goes away. */
  changeTeam?(id: number, change: TeamChange, last?: boolean): Promise<unknown>;
  /** Its conversations go with it. */
  deleteTeam?(id: number): Promise<unknown>;
  /** The card only, to a project or, with null, to "No project". */
  copyTeam?(id: number, project: number | null): Promise<unknown>;
  /** A card from the words of the user. It saves and starts nothing. */
  suggestTeam?(project: number, text: string, remoteOk: string): Promise<unknown>;
  /** The runs of a conversation of a team. */
  teamRuns?(sessionId: string): Promise<unknown>;
  /** What one member said and did in a turn, or with 0 in the whole conversation. */
  teamTalk?(sessionId: string, worker: string, turn: number): Promise<unknown>;
  tellLead?(sessionId: string, text: string, fromGeneral?: string): Promise<void>;
  /** The questions of the teams that this general lead follows. */
  teamAsks?(sessionId: string): Promise<unknown>;
  /** The answer is the message as it stands in the conversation of the team. */
  tellWorker?(sessionId: string, worker: string, text: string, pick?: Picked): Promise<string>;
  /** What a picture of the page of a designer shows. */
  teamPageParts?(sessionId: string, hash: string): Promise<unknown>;
  stopWorker?(sessionId: string, worker: string): Promise<void>;
  mcpServers?(): Promise<unknown>;
  changeServer?(name: string, strangers: boolean): Promise<unknown>;
  /** null takes the session out of its project. */
  moveToProject?(sessionId: string, project: number | null): Promise<void>;
  cancelTurn(turnId: string): Promise<void>;
  /** v0.8: stop one read-only scout of a running turn. */
  cancelAgent?(turnId: string, agentId: string): Promise<void>;
  /** v0.9.0: rename one agent of a running turn; resolves to the stored name. */
  renameAgent?(turnId: string, agentId: string, name: string): Promise<string>;
  /** group 3e: send a follow-up message to one agent; streamed like a turn. */
  sendAgentMessage?(turnId: string, agentId: string, text: string): Promise<TurnCreated>;
  /** Group 3f: resume a finished/reloaded agent from its stored transcript. */
  resumeAgentMessage?(sessionId: string, agentId: string, text: string): Promise<TurnCreated>;
  answer(turnId: string, request: AnswerRequest): Promise<void>;
  openEvents(target: StreamTarget, handlers: StreamHandlers): () => void;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

const TEAM_ERRORS: readonly unknown[] = ["changed", "card", "team", "teams", "off", "no_sandbox", "idle", "refused", "ask_remote"];

function isErrorCode(value: unknown): value is ApiErrorCode {
  return (
    value === "unauthorized" ||
    value === "forbidden" ||
    value === "busy" ||
    value === "not_found" ||
    value === "bad_request" ||
    value === "conflict" ||
    value === "no_vision" ||
    value === "pick_changed" ||
    value === "no_database" ||
    TEAM_ERRORS.includes(value) ||
    value === "internal"
  );
}

function isApiErrorBody(value: unknown): value is ApiErrorBody {
  if (!isRecord(value) || !isRecord(value["error"])) {
    return false;
  }
  const error = value["error"];
  return isErrorCode(error["code"]) && typeof error["message"] === "string";
}

async function errorFrom(response: Response, method = "", path = ""): Promise<ApiError> {
  let code: ApiErrorCode = "internal";
  let host = "";
  let message = response.statusText.length > 0 ? response.statusText : `request failed (${response.status})`;
  try {
    const body: unknown = await response.json();
    if (isApiErrorBody(body)) {
      code = body.error.code;
      message = body.error.message;
      const named = (body.error as { readonly host?: unknown }).host;
      host = typeof named === "string" ? named : "";
    }
  } catch {
    // A non-JSON error body keeps the status line text.
  }
  return new ApiError(code, message, response.status, method, path, host);
}

export const STREAM_EVENT_TYPES: readonly StreamEventType[] = [
  "turn_started",
  "turn_flow",
  "busy",
  "text_delta",
  "answer_ended",
  "tool_started",
  "tool_finished",
  "tool_rejected",
  "plan_shown",
  "confirm_required",
  "diff_stat",
  "file_changed",
  "stats_ready",
  "notice",
  "turn_ended",
  "model_status",
  "tool_output",
  "model_call",
  "agent_started",
  "agent_ended",
  "reasoning_delta",
  "model_retry",
  "plan_progress",
  "team_run",
  "agent_now",
  "question",
  "question_ended",
  "context_reset",
  "stream_closed",
];

function isStreamEventType(value: string): value is StreamEventType {
  return (STREAM_EVENT_TYPES as readonly string[]).includes(value);
}

function parseFrame(eventName: string, id: string, raw: string): StreamFrame | null {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed) || parsed["version"] !== 1) {
      return null;
    }
    const declared = parsed["type"];
    const type = isStreamEventType(eventName)
      ? eventName
      : typeof declared === "string" && isStreamEventType(declared)
        ? declared
        : null;
    if (type === null) {
      if (typeof declared === "string" && declared.length > 0) {
        logUnknownFrameType(declared);
      }
      return null;
    }
    return {
      id: id.length > 0 ? id : null,
      type,
      data: parsed["data"],
    } as unknown as StreamFrame;
  } catch {
    return null;
  }
}

function streamDelay(ms: number): Promise<void> {
  return new Promise((resolve) => {
    window.setTimeout(resolve, ms);
  });
}

// readEventStream parses one text/event-stream body. It returns the last SSE id
// seen so a reconnect can send it as Last-Event-ID, and emits whole frames at
// each blank line (comments are the 20 s keepalives). The callback returns true
// to stop reading at once (a terminal frame ended the turn).
async function readEventStream(body: ReadableStream<Uint8Array>, onFrame: (frame: StreamFrame) => boolean): Promise<string> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let lastId = "";
  let currentId = "";
  let currentEvent = "";
  let data: string[] = [];
  let stopped = false;
  const dispatch = (): boolean => {
    let stop = false;
    if (currentId.length > 0) {
      lastId = currentId;
    }
    if (currentEvent.length > 0 && data.length > 0) {
      const frame = parseFrame(currentEvent, currentId, data.join("\n"));
      if (frame !== null) {
        stop = onFrame(frame);
      }
    }
    currentId = "";
    currentEvent = "";
    data = [];
    return stop;
  };
  try {
    outer: for (;;) {
      const { done, value } = await reader.read();
      if (done) {
        break;
      }
      buffer += decoder.decode(value, { stream: true });
      for (;;) {
        const newline = buffer.indexOf("\n");
        if (newline < 0) {
          break;
        }
        let line = buffer.slice(0, newline);
        buffer = buffer.slice(newline + 1);
        if (line.endsWith("\r")) {
          line = line.slice(0, -1);
        }
        if (line === "") {
          if (dispatch()) {
            stopped = true;
            break outer;
          }
          continue;
        }
        if (line.startsWith(":")) {
          continue;
        }
        const colon = line.indexOf(":");
        const field = colon < 0 ? line : line.slice(0, colon);
        let fieldValue = colon < 0 ? "" : line.slice(colon + 1);
        if (fieldValue.startsWith(" ")) {
          fieldValue = fieldValue.slice(1);
        }
        if (field === "id") {
          currentId = fieldValue;
        } else if (field === "event") {
          currentEvent = fieldValue;
        } else if (field === "data") {
          data.push(fieldValue);
        }
      }
    }
    if (!stopped) {
      buffer += decoder.decode();
      if (buffer.length > 0 && buffer.endsWith("\n")) {
        dispatch();
      }
    }
  } finally {
    reader.releaseLock();
  }
  return lastId;
}

export class ApiClient implements WebClient {
  async bootstrap(): Promise<Bootstrap> {
    return this.request<Bootstrap>("/api/bootstrap");
  }

  async status(): Promise<StatusResponse> {
    return this.request<StatusResponse>("/api/status");
  }

  async activeTurn(): Promise<ActiveTurn | null> {
    const response = await apiFetch("/api/turns/active", {
      headers: { Accept: "application/json" },
    });
    if (response.status === 204) {
      return null;
    }
    if (!response.ok) {
      throw await errorFrom(response, "GET", "/api/turns/active");
    }
    let body: unknown;
    try {
      body = await response.json();
    } catch {
      return null;
    }
    return readActiveTurn(body);
  }

  async activeTurns(): Promise<unknown> {
    // F5: an idle server answers 204 with an empty body; the page treats that
    // as the documented idle list instead of throwing on empty JSON.
    const path = "/api/turns/active";
    const response = await apiFetch(path, { headers: { Accept: "application/json" } });
    if (!response.ok) {
      throw await errorFrom(response, "GET", path);
    }
    let text = "";
    try {
      text = await response.text();
    } catch {
      return { turns: [] };
    }
    if (text.trim().length === 0) {
      return { turns: [] };
    }
    try {
      return JSON.parse(text) as unknown;
    } catch {
      return { turns: [] };
    }
  }

  async regenerateInfo(sessionId: string): Promise<unknown> {
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(sessionId)}/regenerate`);
  }

  async regenerate(sessionId: string, request: RegenerateRequest): Promise<TurnCreated> {
    return this.request<TurnCreated>(`/api/sessions/${encodeURIComponent(sessionId)}/regenerate`, {
      method: "POST",
      body: JSON.stringify({
        undo_files: request.undo_files === true,
        ...(request.model !== undefined && request.model !== "" ? { model: request.model } : {}),
        ...(request.sub_agents !== undefined ? { sub_agents: request.sub_agents } : {}),
      }),
    });
  }

  async bringBack(sessionId: string): Promise<TurnCreated> {
    return this.request<TurnCreated>(`/api/sessions/${encodeURIComponent(sessionId)}/bring-back`, { method: "POST" });
  }

  async apps(): Promise<unknown> {
    return this.request<unknown>("/api/apps");
  }

  async stopApp(id: string): Promise<void> {
    await this.requestEmpty(`/api/apps/${encodeURIComponent(id)}/stop`, { method: "POST" });
  }

  async appOutput(id: string): Promise<unknown> {
    return this.request<unknown>(`/api/apps/${encodeURIComponent(id)}/output`);
  }

  async showApp(id: string): Promise<unknown> {
    return this.request<unknown>(`/api/apps/${encodeURIComponent(id)}/view`, { method: "POST" });
  }

  async pickElement(id: string, clues: Readonly<Record<string, unknown>>): Promise<unknown> {
    return this.request<unknown>(`/api/apps/${encodeURIComponent(id)}/pick`, { method: "POST", body: JSON.stringify(clues) });
  }

  async startApp(sessionId: string, other: { readonly again?: string; readonly dev?: string } = {}): Promise<TurnCreated> {
    const parts = new URLSearchParams(other).toString();
    const query = parts.length === 0 ? "" : `?${parts}`;
    return this.request<TurnCreated>(`/api/sessions/${encodeURIComponent(sessionId)}/start-app${query}`, { method: "POST" });
  }

  async undoTurn(sessionId: string, request: UndoRequest = {}): Promise<UndoAnswer> {
    const path = `/api/sessions/${encodeURIComponent(sessionId)}/undo`;
    const answer = readUndoAnswer(
      await this.request<unknown>(path, {
        method: "POST",
        body: JSON.stringify({
          ...(request.seq !== undefined ? { seq: request.seq } : {}),
          ...(request.restore_changed !== undefined ? { restore_changed: request.restore_changed } : {}),
        }),
      }),
    );
    if (answer === null) {
      throw new ApiError("internal", "the server sent an unknown answer", 0, "POST", path);
    }
    return answer;
  }

  async patchSession(id: string, patch: SessionPatch): Promise<unknown> {
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    });
  }

  async workspaces(): Promise<unknown> {
    return this.request<unknown>("/api/workspaces");
  }

  async fsWorkspace(path: string): Promise<unknown> {
    return this.request<unknown>(`/api/fs/workspace?path=${encodeURIComponent(path)}`);
  }

  async fileMentions(project: string, query: string): Promise<unknown> {
    return this.request<unknown>(mentionsURL(project, query));
  }

  async openWorkspace(path: string): Promise<unknown> {
    return this.request<unknown>("/api/workspaces/open", { method: "POST", body: JSON.stringify({ path }) });
  }

  async getProjectPrefs(): Promise<unknown> {
    return this.request<unknown>("/api/project-prefs");
  }

  async putProjectPref(update: { readonly path: string; readonly label?: string; readonly hidden?: boolean; readonly parent?: string | null }): Promise<unknown> {
    return this.request<unknown>("/api/project-prefs", { method: "PUT", body: JSON.stringify(update) });
  }

  async setProjectOrder(paths: readonly string[]): Promise<unknown> {
    return this.request<unknown>("/api/project-prefs/order", { method: "PUT", body: JSON.stringify({ paths }) });
  }

  async fsList(query?: FsListQuery): Promise<unknown> {
    const params = new URLSearchParams();
    if (query?.path !== undefined && query.path.length > 0) {
      params.set("path", query.path);
    }
    if (query?.hidden === true) {
      params.set("hidden", "1");
    }
    const suffix = params.toString();
    return this.request<unknown>(`/api/fs/list${suffix.length > 0 ? `?${suffix}` : ""}`);
  }

  async fsMkdir(request: FsMkdirRequest): Promise<unknown> {
    return this.request<unknown>("/api/fs/mkdir", {
      method: "POST",
      body: JSON.stringify({ path: request.path, name: request.name }),
    });
  }

  async config(): Promise<unknown> {
    return this.request<unknown>("/api/config");
  }

  async saveConfig(key: string, value: unknown): Promise<unknown> {
    return this.request<unknown>("/api/config", {
      method: "POST",
      body: JSON.stringify({ key, value }),
    });
  }

  async configSecrets(): Promise<unknown> {
    return this.request<unknown>("/api/config/secrets");
  }

  async saveSecret(name: string, value: string): Promise<void> {
    await this.requestEmpty("/api/config/secrets", {
      method: "POST",
      body: JSON.stringify({ name, value }),
    });
  }

  async configProfiles(): Promise<unknown> {
    return this.request<unknown>("/api/config/profiles");
  }

  async switchProfile(name: string): Promise<unknown> {
    return this.request<unknown>("/api/config/profiles", {
      method: "POST",
      body: JSON.stringify({ name }),
    });
  }

  async configModels(): Promise<unknown> {
    return this.request<unknown>("/api/config/models");
  }

  async addConfigModel(input: { readonly name: string; readonly model: string; readonly endpoint: string }): Promise<unknown> {
    return this.request<unknown>("/api/config/models", { method: "POST", body: JSON.stringify(input) });
  }

  async patchConfigModel(name: string, patch: Readonly<Record<string, unknown>>): Promise<unknown> {
    return this.request<unknown>(`/api/config/models/${encodeURIComponent(name)}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    });
  }

  async deleteConfigModel(name: string): Promise<void> {
    await this.requestEmpty(`/api/config/models/${encodeURIComponent(name)}`, { method: "DELETE" });
  }

  async probeModel(name: string): Promise<unknown> {
    return this.request<unknown>(`/api/config/models/${encodeURIComponent(name)}/probe`, { method: "POST" });
  }

  async about(): Promise<unknown> {
    return this.request<unknown>("/api/about");
  }

  // ---- R9/R11: the names the page calls on WebClient --------------------
  // App/SettingsPage call the optional WebClient method names; these thin
  // aliases are the real implementations of that contract (the older names
  // above stay for compatibility with the pre-settings page).
  async getConfig(): Promise<unknown> {
    return this.request<unknown>("/api/config");
  }

  async setConfig(input: { readonly key: string; readonly value: unknown }): Promise<unknown> {
    return this.request<unknown>("/api/config", {
      method: "POST",
      body: JSON.stringify({ key: input.key, value: input.value }),
    });
  }

  async getSecrets(): Promise<unknown> {
    return this.request<unknown>("/api/config/secrets");
  }

  async setSecret(input: { readonly name: string; readonly value: string }): Promise<void> {
    await this.requestEmpty("/api/config/secrets", {
      method: "POST",
      body: JSON.stringify({ name: input.name, value: input.value }),
    });
  }

  async deleteSecret(name: string): Promise<void> {
    await this.requestEmpty(`/api/config/secrets/${encodeURIComponent(name)}`, { method: "DELETE" });
  }

  async getProfiles(): Promise<unknown> {
    return this.request<unknown>("/api/config/profiles");
  }

  async setProfile(input: { readonly name: string }): Promise<unknown> {
    return this.request<unknown>("/api/config/profiles", {
      method: "POST",
      body: JSON.stringify({ name: input.name }),
    });
  }

  async getModels(): Promise<unknown> {
    return this.request<unknown>("/api/config/models");
  }

  async setupServers(): Promise<unknown> {
    return this.request<unknown>("/api/setup/servers");
  }

  async testSetupModel(input: { readonly server: string; readonly model: string }): Promise<unknown> {
    return this.request<unknown>("/api/setup/test", {
      method: "POST",
      body: JSON.stringify({ server: input.server, model: input.model }),
    });
  }

  async addModel(input: { readonly name: string; readonly model: string; readonly endpoint: string; readonly setup?: true }): Promise<unknown> {
    return this.request<unknown>("/api/config/models", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  async updateModel(name: string, patch: Readonly<Record<string, unknown>>): Promise<unknown> {
    return this.request<unknown>(`/api/config/models/${encodeURIComponent(name)}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    });
  }

  async deleteModel(name: string, withKey = false): Promise<string> {
    const response = await this.send(`/api/config/models/${encodeURIComponent(name)}${withKey ? "?key=delete" : ""}`, { method: "DELETE" });
    if (response.status === 204) {
      return "";
    }
    const body: unknown = await response.json();
    return isRecord(body) && typeof body["note"] === "string" ? body["note"] : "";
  }

  async getAbout(): Promise<unknown> {
    return this.request<unknown>("/api/about");
  }

  async getRemoteHosts(): Promise<unknown> {
    return this.request<unknown>("/api/remote-hosts");
  }

  async takeBackRemoteHost(host: string): Promise<unknown> {
    return this.request<unknown>(`/api/remote-hosts/${encodeURIComponent(host)}`, { method: "DELETE" });
  }

  async getUsage(days: UsageRange, tz: string): Promise<UsageAnswer> {
    const params = new URLSearchParams({ days: String(days), tz });
    return readUsage(await this.request<unknown>(`/api/usage?${params.toString()}`));
  }

  async cancelActiveTurn(): Promise<void> {
    await this.requestEmpty("/api/turns/active/cancel", { method: "POST" });
  }

  async sessions(query?: SessionsQuery): Promise<SessionsResponse> {
    const params = new URLSearchParams();
    if (query?.project !== undefined && query.project.length > 0) {
      params.set("project", query.project);
    }
    if (query?.q !== undefined && query.q.length > 0) {
      params.set("q", query.q);
    }
    const suffix = params.toString();
    return this.request<SessionsResponse>(`/api/sessions${suffix.length > 0 ? `?${suffix}` : ""}`);
  }

  async session(id: string, query?: SessionQuery): Promise<SessionDetail> {
    const params = new URLSearchParams();
    if (query?.before !== undefined && query.before.length > 0) {
      params.set("before", query.before);
    }
    if (query?.limit !== undefined) {
      params.set("limit", String(query.limit));
    }
    const suffix = params.toString();
    return this.request<SessionDetail>(`/api/sessions/${encodeURIComponent(id)}${suffix.length > 0 ? `?${suffix}` : ""}`);
  }

  async commands(): Promise<unknown> {
    return this.request<unknown>("/api/commands");
  }

  async runCommand(request: CommandRunRequest): Promise<unknown> {
    return this.request<unknown>("/api/commands/run", {
      method: "POST",
      body: JSON.stringify({ name: request.name, args: request.args }),
    });
  }

  async deleteSession(id: string): Promise<void> {
    await this.requestEmpty(`/api/sessions/${encodeURIComponent(id)}`, { method: "DELETE" });
  }

  async renameSession(id: string, title: string): Promise<unknown> {
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ title }),
    });
  }

  async clearHistoryMetadata(): Promise<unknown> {
    return this.request<unknown>("/api/sessions/clear");
  }

  async clearSessions(request: ClearSessionsRequest): Promise<unknown> {
    return this.request<unknown>("/api/sessions/clear", {
      method: "POST",
      body: JSON.stringify({
        scope: request.scope,
        include_facts: request.include_facts,
        confirm: request.confirm,
      }),
    });
  }

  async trajectory(id: string): Promise<TrajectoryResponse> {
    return this.request<TrajectoryResponse>(`/api/sessions/${encodeURIComponent(id)}/trajectory`);
  }

  async createTurn(request: TurnRequest, pictures: readonly Picture[] = []): Promise<TurnCreated> {
    const json = JSON.stringify(request);
    if (pictures.length === 0) {
      return this.request<TurnCreated>("/api/turns", { method: "POST", body: json });
    }
    const form = new FormData();
    form.append("request", json);
    for (const picture of pictures) {
      form.append("picture", picture.blob, picture.name);
    }
    return this.request<TurnCreated>("/api/turns", { method: "POST", body: form });
  }

  /** told passes the answer on, and tells the other tabs when a project changed. */
  private async told<T>(request: Promise<T>): Promise<T> {
    const answer = await request;
    tellTabs();
    return answer;
  }

  async listProjects(): Promise<unknown> {
    return this.request<unknown>("/api/projects");
  }

  async getProject(id: number): Promise<unknown> {
    return this.request<unknown>(`/api/projects/${id}`);
  }

  async createProject(project: ProjectChange & { readonly name: string }): Promise<unknown> {
    return this.told(this.request<unknown>("/api/projects", { method: "POST", body: JSON.stringify(project) }));
  }

  async changeProject(id: number, change: ProjectChange): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/projects/${id}`, { method: "PATCH", body: JSON.stringify(change) }));
  }

  async addProjectNote(id: number, text: string): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/projects/${id}/notes`, { method: "POST", body: JSON.stringify({ text }) }));
  }

  async changeProjectNote(id: number, at: number, was: string, text: string): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/projects/${id}/notes/${at}`, { method: "PATCH", body: JSON.stringify({ was, text }) }));
  }

  async removeProjectNote(id: number, at: number, was: string): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/projects/${id}/notes/${at}`, { method: "DELETE", body: JSON.stringify({ was }) }));
  }

  async deleteProject(id: number): Promise<void> {
    await this.told(this.requestEmpty(`/api/projects/${id}`, { method: "DELETE" }));
  }

  async addProjectFile(id: number, file: File): Promise<unknown> {
    const form = new FormData();
    form.append("file", file, file.name);
    return this.told(this.request<unknown>(`/api/projects/${id}/files`, { method: "POST", body: form }));
  }

  async removeProjectFile(id: number, file: number): Promise<void> {
    await this.told(this.requestEmpty(`/api/projects/${id}/files/${file}`, { method: "DELETE" }));
  }

  async removeProjectHost(id: number, host: string): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/projects/${id}/hosts/${encodeURIComponent(host)}`, { method: "DELETE" }));
  }

  async moveToProject(sessionId: string, project: number | null): Promise<void> {
    await this.told(this.requestEmpty(`/api/sessions/${encodeURIComponent(sessionId)}/project`, { method: "PUT", body: JSON.stringify({ project }) }));
  }

  async teams(): Promise<unknown> {
    return this.request<unknown>("/api/teams");
  }

  async createTeam(team: NewTeam): Promise<unknown> {
    return this.told(this.request<unknown>("/api/teams", { method: "POST", body: JSON.stringify(team) }));
  }

  async changeTeam(id: number, change: TeamChange, last = false): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/teams/${id}`, { method: "PATCH", body: JSON.stringify(change), keepalive: last }));
  }

  async deleteTeam(id: number): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/teams/${id}`, { method: "DELETE" }));
  }

  async copyTeam(id: number, project: number | null): Promise<unknown> {
    return this.told(this.request<unknown>(`/api/teams/${id}/copy`, { method: "POST", body: JSON.stringify({ project_id: project }) }));
  }

  async suggestTeam(project: number, text: string, remoteOk: string): Promise<unknown> {
    return this.request<unknown>("/api/teams/suggest", { method: "POST", body: JSON.stringify({ project_id: project, text, remote_ok: remoteOk }) });
  }

  async teamRuns(sessionId: string): Promise<unknown> {
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(sessionId)}/team`);
  }

  async teamTalk(sessionId: string, worker: string, turn: number): Promise<unknown> {
    const query = new URLSearchParams({ worker, ...(turn > 0 ? { turn: String(turn) } : {}) });
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(sessionId)}/team/talk?${query.toString()}`);
  }

  async tellLead(sessionId: string, text: string, fromGeneral = ""): Promise<void> {
    await this.requestEmpty(`/api/sessions/${encodeURIComponent(sessionId)}/team/message`, { method: "POST", body: JSON.stringify({ text, ...(fromGeneral.length > 0 ? { from_general: fromGeneral } : {}) }) });
  }

  async teamAsks(sessionId: string): Promise<unknown> {
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(sessionId)}/team/asks`);
  }

  async teamPageParts(sessionId: string, hash: string): Promise<unknown> {
    return this.request<unknown>(`/api/sessions/${encodeURIComponent(sessionId)}/team/pages/${encodeURIComponent(hash)}/parts`);
  }

  async tellWorker(sessionId: string, worker: string, text: string, pick?: Picked): Promise<string> {
    const answer = await this.request<unknown>(`/api/sessions/${encodeURIComponent(sessionId)}/team/message`, { method: "POST", body: JSON.stringify({ text, worker, ...(pick !== undefined ? { pick } : {}) }) });
    return isRecord(answer) ? String(answer["said"] ?? "") : "";
  }

  async stopWorker(sessionId: string, worker: string): Promise<void> {
    await this.requestEmpty(`/api/sessions/${encodeURIComponent(sessionId)}/team/stop`, { method: "POST", body: JSON.stringify({ worker }) });
  }

  async mcpServers(): Promise<unknown> {
    return this.request<unknown>("/api/mcp");
  }

  async changeServer(name: string, strangers: boolean): Promise<unknown> {
    return this.request<unknown>(`/api/mcp/${encodeURIComponent(name)}`, { method: "PATCH", body: JSON.stringify({ strangers }) });
  }

  async cancelTurn(turnId: string): Promise<void> {
    await this.requestEmpty(`/api/turns/${encodeURIComponent(turnId)}/cancel`, { method: "POST" });
  }

  async cancelAgent(turnId: string, agentId: string): Promise<void> {
    await this.requestEmpty(agentStopURL(turnId, agentId), { method: "POST" });
  }

  async renameAgent(turnId: string, agentId: string, name: string): Promise<string> {
    const out = await this.request<{ agent?: unknown; name?: unknown }>(agentRenameURL(turnId, agentId), {
      method: "POST",
      body: JSON.stringify({ name }),
    });
    return typeof out.name === "string" ? out.name : name;
  }

  async sendAgentMessage(turnId: string, agentId: string, text: string): Promise<TurnCreated> {
    // Expected backend contract (group 3e): POST
    // /api/turns/{turn}/agents/{agent}/messages with {"text"} returns the same
    // TurnCreated body as POST /api/turns, and the turn's SSE frames carry the
    // agent id attribution; the page then consumes them through the normal
    // live-event path. No server route exists yet (only cancel/rename do).
    return this.request<TurnCreated>(agentMessageURL(turnId, agentId), {
      method: "POST",
      body: JSON.stringify({ text }),
    });
  }

  async resumeAgentMessage(sessionId: string, agentId: string, text: string): Promise<TurnCreated> {
    // Group 3f contract: POST /api/sessions/{session}/agents/{agent}/messages
    // with {"text"} returns the same TurnCreated body as POST /api/turns and
    // the resumed exchange streams on the session SSE with agent attribution.
    return this.request<TurnCreated>(agentResumeURL(sessionId, agentId), {
      method: "POST",
      body: JSON.stringify({ text }),
    });
  }

  async answer(turnId: string, request: AnswerRequest): Promise<void> {
    await this.requestEmpty(`/api/turns/${encodeURIComponent(turnId)}/answer`, {
      method: "POST",
      body: JSON.stringify(request),
    });
  }

  openEvents(target: StreamTarget, handlers: StreamHandlers): () => void {
    const url = new URL("/events", window.location.origin);
    if (target.session !== undefined) {
      url.searchParams.set("session", target.session);
    }
    if (target.turn !== undefined) {
      url.searchParams.set("turn", target.turn);
    }
    const controller = new AbortController();
    let stopped = false;
    let lastEventId = target.lastEventId ?? "";
    let attempt = 0;
    let unexpectedCount = 0;
    const seen = createDeduper();
    const run = async (): Promise<void> => {
      while (!stopped) {
        let end: StreamEnd = "error";
        let sawFreshFrame = false;
        let terminal = false;
        try {
          const headers: Record<string, string> = { Accept: "text/event-stream" };
          if (lastEventId.length > 0) {
            headers["Last-Event-ID"] = lastEventId;
          }
          const response = await apiFetch(url.pathname + url.search, {
            headers,
            signal: controller.signal,
          });
          if (response.status === 204) {
            // The contract returns 204 for a session with no active turn: idle
            // is not an error and there is nothing to stream yet.
            handlers.onIdle?.();
            return;
          }
          if (!response.ok) {
            const error = await errorFrom(response, "GET", url.pathname + url.search);
            // A missing adapter (404/501) and a refused key (401/403) do
            // not heal by reconnecting; tell the UI and stop.
            if (error.status === 401 || error.status === 403 || error.status === 404 || error.status === 501) {
              handlers.onError(error);
              return;
            }
            throw error;
          }
          if (response.body === null) {
            throw new Error("event stream has no body");
          }
          attempt = 0;
          handlers.onOpen?.();
          lastEventId = await readEventStream(response.body, (frame) => {
            if (!seen(frame.id)) {
              return false;
            }
            sawFreshFrame = true;
            const isTerminal = isTerminalType(frame.type);
            if (isTerminal) {
              terminal = true;
            }
            handlers.onEvent(frame);
            return isTerminal;
          });
          end = terminal ? "terminal" : "unexpected";
        } catch (error) {
          if (stopped) {
            return;
          }
          handlers.onError(error instanceof Error ? error : new Error("event stream failed"));
          end = "error";
        }
        if (stopped) {
          return;
        }
        if (terminal) {
          // A terminal frame ends a turn for good: never replay it in a loop.
          controller.abort();
          handlers.onClosed?.("terminal");
          return;
        }
        if (handlers.probeActive !== undefined) {
          // Active-turn stream: the server, not the retry budget, decides
          // whether the turn is still running. This is what keeps a reloaded
          // or newly opened tab following an orphaned turn to its end.
          let probe: ActiveProbe = "unknown";
          try {
            probe = await handlers.probeActive();
          } catch {
            probe = "unknown";
          }
          if (stopped) {
            return;
          }
          const base = sawFreshFrame ? 0 : unexpectedCount;
          const activeDecision = decideActiveReconnect(end, probe, base);
          unexpectedCount = activeDecision.count;
          if (!activeDecision.reconnect) {
            if (probe === "idle") {
              handlers.onIdle?.();
              handlers.onClosed?.("idle");
            } else {
              handlers.onClosed?.("gave-up");
            }
            return;
          }
          attempt += 1;
          handlers.onReconnect?.(attempt);
          await streamDelay(reconnectDelayMs(attempt));
          continue;
        }
        const decision = decideReconnect(end, unexpectedCount, sawFreshFrame);
        unexpectedCount = decision.count;
        if (!decision.reconnect) {
          // A clean end whose retry budget is spent: stop for good so a
          // finished turn is never replayed in a loop.
          handlers.onClosed?.("gave-up");
          return;
        }
        attempt += 1;
        handlers.onReconnect?.(attempt);
        await streamDelay(reconnectDelayMs(attempt));
      }
    };
    void run();
    return () => {
      stopped = true;
      controller.abort();
    };
  }

  /** send performs one request; a failed connection becomes a network ApiError. */
  private async send(path: string, init?: RequestInit): Promise<Response> {
    const method = init?.method ?? "GET";
    const headers: Record<string, string> = { Accept: "application/json" };
    // The browser writes the type of a form itself, with its boundary.
    if (init?.body !== undefined && !(init.body instanceof FormData)) {
      headers["Content-Type"] = "application/json";
    }
    let response: Response;
    try {
      response = await apiFetch(path, {
        ...init,
        headers: { ...headers, ...init?.headers },
      });
    } catch (error) {
      await released();
      throw networkError(method, path, error);
    }
    if (!response.ok) {
      throw await errorFrom(response, method, path);
    }
    return response;
  }

  private async request<T>(path: string, init?: RequestInit): Promise<T> {
    const response = await this.send(path, init);
    let answer: T;
    try {
      answer = (await response.json()) as T;
    } catch {
      throw new ApiError("internal", "the server sent an unreadable answer", response.status, init?.method ?? "GET", path);
    }
    await released();
    return answer;
  }

  private async requestEmpty(path: string, init?: RequestInit): Promise<void> {
    await this.send(path, init);
  }
}

/**
 * Compile-time contract guard: WebClient's optional settings methods are only
 * checked at the call site, so a name drift between the interface and the real
 * client used to fail silently at runtime. Requiring every WebClient name here
 * turns such drift into a TypeScript error.
 */
type RequiredWebClient = Required<Pick<WebClient, keyof WebClient>>;

export function assertWebClientContract(impl: ApiClient): RequiredWebClient {
  return impl;
}
