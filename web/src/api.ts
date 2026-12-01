// Typed client for docs/web-api.md (v1). Every request is same-origin and
// carries the HttpOnly session cookie set by the first token exchange.

import type {
  AnswerRequest,
  ApiErrorBody,
  ApiErrorCode,
  Bootstrap,
  SessionsQuery,
  SessionsResponse,
  SessionDetail,
  StatusResponse,
  StreamEventType,
  StreamFrame,
  TrajectoryResponse,
  TurnCreated,
  TurnRequest,
} from "./types";
import { createDeduper, decideReconnect, isTerminalType } from "./stream";
import type { StreamEnd } from "./stream";

export class ApiError extends Error {
  readonly code: ApiErrorCode;
  readonly status: number;
  readonly method: string;
  readonly path: string;

  constructor(code: ApiErrorCode, message: string, status: number, method = "", path = "") {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
    this.method = method;
    this.path = path;
  }
}

export interface StreamTarget {
  readonly session?: string;
  readonly turn?: string;
  /** Resume after this SSE id (sent as the Last-Event-ID request header). */
  readonly lastEventId?: string;
}

export interface StreamHandlers {
  readonly onEvent: (frame: StreamFrame) => void;
  readonly onError: (error: Error) => void;
  readonly onOpen?: () => void;
  readonly onIdle?: () => void;
  /** Called once when the stream ends for good (terminal frame or retries spent). */
  readonly onClosed?: () => void;
  readonly onReconnect?: (attempt: number) => void;
}

export interface WebClient {
  bootstrap(): Promise<Bootstrap>;
  /** Optional because an older adapter may not expose GET /api/status yet. */
  status?(): Promise<StatusResponse>;
  sessions(query?: SessionsQuery): Promise<SessionsResponse>;
  session(id: string): Promise<SessionDetail>;
  trajectory(id: string): Promise<TrajectoryResponse>;
  createTurn(request: TurnRequest): Promise<TurnCreated>;
  cancelTurn(turnId: string): Promise<void>;
  answer(turnId: string, request: AnswerRequest): Promise<void>;
  openEvents(target: StreamTarget, handlers: StreamHandlers): () => void;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function isErrorCode(value: unknown): value is ApiErrorCode {
  return (
    value === "unauthorized" ||
    value === "forbidden" ||
    value === "busy" ||
    value === "not_found" ||
    value === "bad_request" ||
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
  let message = response.statusText.length > 0 ? response.statusText : `request failed (${response.status})`;
  try {
    const body: unknown = await response.json();
    if (isApiErrorBody(body)) {
      code = body.error.code;
      message = body.error.message;
    }
  } catch {
    // A non-JSON error body keeps the status line text.
  }
  return new ApiError(code, message, response.status, method, path);
}

export const STREAM_EVENT_TYPES: readonly StreamEventType[] = [
  "turn_started",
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
  "question",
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

const streamRetryBaseMs = 1000;
const streamRetryMaxMs = 15000;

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

  async session(id: string): Promise<SessionDetail> {
    return this.request<SessionDetail>(`/api/sessions/${encodeURIComponent(id)}`);
  }

  async trajectory(id: string): Promise<TrajectoryResponse> {
    return this.request<TrajectoryResponse>(`/api/sessions/${encodeURIComponent(id)}/trajectory`);
  }

  async createTurn(request: TurnRequest): Promise<TurnCreated> {
    return this.request<TurnCreated>("/api/turns", {
      method: "POST",
      body: JSON.stringify(request),
    });
  }

  async cancelTurn(turnId: string): Promise<void> {
    await this.requestEmpty(`/api/turns/${encodeURIComponent(turnId)}/cancel`, { method: "POST" });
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
          const response = await fetch(url.toString(), {
            credentials: "same-origin",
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
            // A missing adapter (404/501) and a refused cookie (401/403) do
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
        const decision = decideReconnect(end, unexpectedCount, sawFreshFrame);
        unexpectedCount = decision.count;
        if (!decision.reconnect) {
          // A terminal frame, or a clean end whose retry budget is spent: stop
          // for good so a finished turn is never replayed in a loop.
          if (terminal) {
            controller.abort();
          }
          handlers.onClosed?.();
          return;
        }
        attempt += 1;
        handlers.onReconnect?.(attempt);
        const wait = Math.min(streamRetryMaxMs, streamRetryBaseMs * 2 ** Math.min(attempt - 1, 4));
        await streamDelay(wait);
      }
    };
    void run();
    return () => {
      stopped = true;
      controller.abort();
    };
  }

  private async request<T>(path: string, init?: RequestInit): Promise<T> {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (init?.body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    const response = await fetch(path, {
      credentials: "same-origin",
      ...init,
      headers: { ...headers, ...init?.headers },
    });
    if (!response.ok) {
      throw await errorFrom(response, init?.method ?? "GET", path);
    }
    return (await response.json()) as T;
  }

  private async requestEmpty(path: string, init?: RequestInit): Promise<void> {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (init?.body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    const response = await fetch(path, {
      credentials: "same-origin",
      ...init,
      headers: { ...headers, ...init?.headers },
    });
    if (!response.ok) {
      throw await errorFrom(response, init?.method ?? "GET", path);
    }
  }
}
