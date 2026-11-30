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
  StreamEventType,
  StreamFrame,
  TrajectoryResponse,
  TurnCreated,
  TurnRequest,
} from "./types";

export class ApiError extends Error {
  readonly code: ApiErrorCode;
  readonly status: number;

  constructor(code: ApiErrorCode, message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
  }
}

export interface StreamTarget {
  readonly session?: string;
  readonly turn?: string;
}

export interface StreamHandlers {
  readonly onEvent: (frame: StreamFrame) => void;
  readonly onError: (error: Error) => void;
  readonly onOpen?: () => void;
}

export interface WebClient {
  bootstrap(): Promise<Bootstrap>;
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

async function errorFrom(response: Response): Promise<ApiError> {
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
  return new ApiError(code, message, response.status);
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

function parseFrame(type: StreamEventType, id: string, raw: string): StreamFrame | null {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed)) {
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

export class ApiClient implements WebClient {
  async bootstrap(): Promise<Bootstrap> {
    return this.request<Bootstrap>("/api/bootstrap");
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
    const source = new EventSource(url.toString());
    for (const type of STREAM_EVENT_TYPES) {
      source.addEventListener(type, (event: Event) => {
        if (!(event instanceof MessageEvent)) {
          return;
        }
        const raw: unknown = event.data;
        if (typeof raw !== "string") {
          return;
        }
        const frame = parseFrame(type, event.lastEventId, raw);
        if (frame !== null) {
          handlers.onEvent(frame);
        }
      });
    }
    source.onopen = () => {
      handlers.onOpen?.();
    };
    source.onerror = () => {
      handlers.onError(new Error("event stream disconnected"));
    };
    return () => {
      source.close();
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
      throw await errorFrom(response);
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
      throw await errorFrom(response);
    }
  }
}
