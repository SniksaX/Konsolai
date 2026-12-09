// WEB-25 G3: the Trajectory page model — tolerant readers for the WEB-24
// extended event fields, composed filters, turn/step labels, timeline zoom and
// the detail-panel rows. A value that exists is shown; a field that cannot
// exist for the row type (a tool's first token, a user message's tokens, a
// non-shell tool's exit code) is hidden; "not recorded" is kept for a value
// that should exist but is missing. Nothing here invents a value.

import type {
  Lane,
  TrajectoryEvent,
  TrajectoryResponse,
  TrajectoryTiming,
  TrajectoryTokens,
  TrajectoryRateLimit,
  TrajectoryToolCall,
} from "./types.ts";
import { formatMs, formatTimestamp, laneLabel } from "./format.ts";

export const NOT_RECORDED = "not recorded";

/** OLDER_SESSIONS replaces the timing and token rows of a pre-0014/0016 row. */
export const OLDER_SESSIONS = "Not available for older sessions";

export const TRAJECTORY_LANES: readonly Lane[] = ["input", "model", "tools"];

const EVENT_KINDS: ReadonlySet<string> = new Set(["USER", "ASSISTANT", "TOOL", "CONTEXT"]);
const EVENT_LANES: ReadonlySet<string> = new Set(["input", "model", "tools"]);

function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function numberOrNull(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

/** readTrajectoryTokens accepts the historical number or the WEB-24 object. */
export function readTrajectoryTokens(value: unknown): TrajectoryTokens | null {
  if (typeof value === "number" && Number.isFinite(value)) {
    return { prompt: null, completion: Math.max(0, Math.trunc(value)), reasoning: null };
  }
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    return null;
  }
  const record = value as Record<string, unknown>;
  const prompt = numberOrNull(record["prompt"]);
  const completion = numberOrNull(record["completion"]);
  const reasoning = numberOrNull(record["reasoning"]);
  const cached = numberOrNull(record["cached"]);
  if (prompt === null && completion === null && reasoning === null) {
    return null;
  }
  return { prompt, completion, reasoning, ...(cached !== null ? { cached } : {}) };
}

/** readTrajectoryTiming reads one timing block; null when absent. */
export function readTrajectoryTiming(value: unknown): TrajectoryTiming | null {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    return null;
  }
  const record = value as Record<string, unknown>;
  const startedAt = text(record["started_at"]).trim();
  const timing: TrajectoryTiming = {
    started_at: startedAt.length > 0 ? startedAt : null,
    duration_ms: numberOrNull(record["duration_ms"]),
    first_token_ms: numberOrNull(record["first_token_ms"]),
    generation_ms: numberOrNull(record["generation_ms"]),
    throughput_tps: numberOrNull(record["throughput_tps"]),
  };
  if (
    timing.started_at === null &&
    timing.duration_ms === null &&
    timing.first_token_ms === null &&
    timing.generation_ms === null &&
    timing.throughput_tps === null
  ) {
    return null;
  }
  const wait = numberOrNull(record["rate_limit_wait_ms"]);
  return wait !== null ? { ...timing, rate_limit_wait_ms: wait } : timing;
}

/**
 * readTrajectoryRateLimits reads the v0.8.1 [{attempt, retry_after_s,
 * waited_ms}] 429 waits of a model call; anything else gives an empty list.
 */
export function readTrajectoryRateLimits(value: unknown): readonly TrajectoryRateLimit[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const spans: TrajectoryRateLimit[] = [];
  for (const raw of value) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) {
      continue;
    }
    const record = raw as Record<string, unknown>;
    const attempt = numberOrNull(record["attempt"]);
    if (attempt === null) {
      continue;
    }
    spans.push({
      attempt: Math.trunc(attempt),
      retry_after_s: numberOrNull(record["retry_after_s"]) ?? 0,
      waited_ms: numberOrNull(record["waited_ms"]) ?? 0,
    });
  }
  return spans;
}

/** rateLimitSpanText is the one line of one 429 wait inside a call step. */
export function rateLimitSpanText(span: TrajectoryRateLimit): string {
  const after = span.retry_after_s > 0 ? `Retry-After ${span.retry_after_s} s` : "no Retry-After";
  return `429 · attempt ${span.attempt} · ${after} · waited ${formatMs(span.waited_ms)}`;
}

/** rateLimitTotalMs is the summed wait of a call's 429 spans. */
export function rateLimitTotalMs(spans: readonly TrajectoryRateLimit[]): number {
  return spans.reduce((sum, span) => sum + span.waited_ms, 0);
}

/** readTrajectoryToolCalls reads the WEB-24 [{id,name,arguments}] blocks. */
export function readTrajectoryToolCalls(value: unknown): readonly TrajectoryToolCall[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const calls: TrajectoryToolCall[] = [];
  for (const raw of value) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) {
      continue;
    }
    const record = raw as Record<string, unknown>;
    const id = text(record["id"]).trim();
    const name = text(record["name"]).trim();
    if (id.length === 0 && name.length === 0) {
      continue;
    }
    calls.push({ id, name: name.length > 0 ? name : "tool", arguments: text(record["arguments"]) });
  }
  return calls;
}

/** readTrajectoryEvent normalizes one stored/live event; malformed → null. */
export function readTrajectoryEvent(value: unknown, index: number): TrajectoryEvent | null {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    return null;
  }
  const record = value as Record<string, unknown>;
  const summary = text(record["summary"]);
  const detail = text(record["detail"]);
  if (summary.length === 0 && detail.length === 0) {
    // WEB-29 T1: a tool-call-only provider message has no text content but is
    // still one ASSISTANT event; keep it when the wire carries recorded call
    // evidence (timing, tokens, tool calls or a start time).
    const calls = Array.isArray(record["tool_calls"]) ? record["tool_calls"].length : 0;
    const hasCallEvidence =
      record["timing"] !== null && record["timing"] !== undefined ||
      record["tokens"] !== null && record["tokens"] !== undefined ||
      record["start"] !== null && record["start"] !== undefined ||
      calls > 0;
    if (!hasCallEvidence) {
      return null;
    }
  }
  const rawKind = text(record["kind"]);
  const rawLane = text(record["lane"]);
  const turn = numberOrNull(record["turn"]);
  const step = numberOrNull(record["step"]);
  const event: TrajectoryEvent = {
    id: text(record["id"]).trim().length > 0 ? text(record["id"]).trim() : `event-${index}`,
    kind: (EVENT_KINDS.has(rawKind) ? rawKind : "CONTEXT") as TrajectoryEvent["kind"],
    lane: (EVENT_LANES.has(rawLane) ? rawLane : "model") as Lane,
    summary: summary.length > 0 ? summary : "(no summary recorded)",
    detail: detail.length > 0 ? detail : null,
    start: text(record["start"]).trim().length > 0 ? text(record["start"]).trim() : null,
    duration_ms: numberOrNull(record["duration_ms"]),
    tokens: readTrajectoryTokens(record["tokens"]),
    result: text(record["result"]).trim().length > 0 ? text(record["result"]) : null,
    turn,
    step,
    schema: text(record["schema"]).trim().length > 0 ? text(record["schema"]).trim() : null,
    result_preview: text(record["result_preview"]).trim().length > 0 ? text(record["result_preview"]) : null,
    ...(text(record["description"]).trim().length > 0 ? { description: text(record["description"]).trim() } : {}),
    timing: readTrajectoryTiming(record["timing"]),
    reasoning: text(record["reasoning"]).trim().length > 0 ? text(record["reasoning"]) : null,
    tool_calls: readTrajectoryToolCalls(record["tool_calls"]),
    ...(AGENT_ID.test(text(record["agent"]).trim()) ? { agent: text(record["agent"]).trim() } : {}),
  };
  const exitCode = numberOrNull(record["exit_code"]);
  const decision = text(record["decision"]).trim();
  const rateLimits = readTrajectoryRateLimits(record["rate_limits"]);
  return {
    ...event,
    ...(exitCode !== null ? { exit_code: Math.trunc(exitCode) } : {}),
    ...(decision.length > 0 ? { decision } : {}),
    ...(record["legacy"] === true ? { legacy: true } : {}),
    ...(rateLimits.length > 0 ? { rate_limits: rateLimits } : {}),
  };
}

/** readTrajectoryResponse normalizes {"events":[...], "total_count":N}. */
export function readTrajectoryResponse(value: unknown): TrajectoryResponse {
  const record = value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
  const raw = record !== null && Array.isArray(record["events"]) ? record["events"] : Array.isArray(value) ? value : [];
  const events: TrajectoryEvent[] = [];
  raw.forEach((entry, index) => {
    const event = readTrajectoryEvent(entry, index);
    if (event !== null && !events.some((existing) => existing.id === event.id)) {
      events.push(event);
    }
  });
  // WEB-29 T1: the server states the real count. When it exceeds what the page
  // holds, the header must not claim the short list is everything.
  const totalRaw = record?.["total_count"];
  if (typeof totalRaw === "number" && Number.isFinite(totalRaw) && totalRaw >= events.length) {
    return { events, total_count: Math.trunc(totalRaw) };
  }
  return { events };
}

/** turnStepLabel is the "Turn N · Step M" line on every event. */
export function turnStepLabel(event: TrajectoryEvent): string {
  const turn = typeof event.turn === "number" && Number.isFinite(event.turn) && event.turn >= 0 ? Math.trunc(event.turn) : null;
  const step = typeof event.step === "number" && Number.isFinite(event.step) && event.step >= 0 ? Math.trunc(event.step) : null;
  const turnText = turn === null ? NOT_RECORDED : String(turn);
  const stepText = step === null ? NOT_RECORDED : String(step);
  return `Turn ${turnText} · Step ${stepText}`;
}

/** callKind classifies an event for the Calls filter. */
export function callKind(event: TrajectoryEvent): "model" | "tool" | "other" {
  if (event.lane === "model") {
    return "model";
  }
  if (event.lane === "tools" || event.kind === "TOOL") {
    return "tool";
  }
  return "other";
}

/** hasSubcalls marks events carrying tool-call/subagent blocks. */
export function hasSubcalls(event: TrajectoryEvent): boolean {
  const calls = event.tool_calls ?? [];
  return calls.length > 0 || event.lane === "tools";
}

export interface TrajectoryFilters {
  /** 0 = all durations; otherwise events at or above this duration. */
  readonly minDurationMs: number;
  /** null = all turns. */
  readonly turn: number | null;
  readonly calls: "all" | "model" | "tool";
  /** Show only events with tool-call blocks/subcalls. */
  readonly subcallsOnly: boolean;
  readonly search: string;
  /** v0.9.0: "all" (or absent), "lead", or one agent id. */
  readonly agent?: string;
}

export const DEFAULT_TRAJECTORY_FILTERS: TrajectoryFilters = {
  minDurationMs: 0,
  turn: null,
  calls: "all",
  subcallsOnly: false,
  search: "",
};

function durationOf(event: TrajectoryEvent): number | null {
  return event.timing?.duration_ms ?? event.duration_ms;
}

/** searchHaystack includes payload arguments and result previews. */
export function searchHaystack(event: TrajectoryEvent): string {
  const calls = event.tool_calls ?? [];
  return [
    event.summary,
    event.detail ?? "",
    event.schema ?? "",
    event.result_preview ?? "",
    event.result ?? "",
    event.reasoning ?? "",
    ...calls.map((call) => `${call.name} ${call.arguments}`),
  ]
    .join(" ")
    .toLowerCase();
}

/** filterEvents composes every filter; an empty search matches all. */
export function filterEvents(events: readonly TrajectoryEvent[], filters: TrajectoryFilters): readonly TrajectoryEvent[] {
  const search = filters.search.trim().toLowerCase();
  return events.filter((event) => {
    if (filters.minDurationMs > 0) {
      const duration = durationOf(event);
      if (duration === null || duration < filters.minDurationMs) {
        return false;
      }
    }
    if (filters.turn !== null) {
      if (event.turn !== filters.turn) {
        return false;
      }
    }
    if (filters.calls !== "all") {
      const kind = callKind(event);
      if (filters.calls === "model" && kind !== "model") {
        return false;
      }
      if (filters.calls === "tool" && kind !== "tool") {
        return false;
      }
    }
    if (filters.agent !== undefined && filters.agent !== "all") {
      const owner = event.agent ?? "";
      if (filters.agent === "lead" ? owner !== "" : owner !== filters.agent) {
        return false;
      }
    }
    if (filters.subcallsOnly && !hasSubcalls(event)) {
      return false;
    }
    if (search.length > 0 && !searchHaystack(event).includes(search)) {
      return false;
    }
    return true;
  });
}

const AGENT_ID = /^a[0-9]{1,4}$/;

/** One choice of the Trajectory agent filter (v0.9.0). */
export interface AgentFilterOption {
  readonly value: string;
  readonly label: string;
}

/**
 * agentFilterOptions is the agent filter: All, Lead, then each agent seen in
 * the events, labelled with its name when the page knows it. Empty when no
 * event carries an agent, so the filter stays hidden.
 */
export function agentFilterOptions(events: readonly TrajectoryEvent[], names: Readonly<Record<string, string>> = {}): readonly AgentFilterOption[] {
  const ids: string[] = [];
  for (const event of events) {
    if (event.agent !== undefined && !ids.includes(event.agent)) {
      ids.push(event.agent);
    }
  }
  if (ids.length === 0) {
    return [];
  }
  ids.sort((a, b) => Number(a.slice(1)) - Number(b.slice(1)));
  return [
    { value: "all", label: "All" },
    { value: "lead", label: "Lead" },
    ...ids.map((id) => ({ value: id, label: names[id] !== undefined && names[id] !== "" ? `${names[id]} (${id})` : id })),
  ];
}

/** turnOptions lists the recorded turns for the Turns filter. */
export function turnOptions(events: readonly TrajectoryEvent[]): readonly number[] {
  const turns = new Set<number>();
  for (const event of events) {
    if (typeof event.turn === "number" && Number.isFinite(event.turn) && event.turn > 0) {
      turns.add(Math.trunc(event.turn));
    }
  }
  return [...turns].sort((a, b) => a - b);
}

/** payloadText is the tool payload (call arguments), never invented. */
export function payloadText(event: TrajectoryEvent): string {
  const calls = event.tool_calls ?? [];
  for (const call of calls) {
    if (call.arguments.length > 0) {
      return call.arguments;
    }
  }
  if (event.detail !== null && event.detail.length > 0) {
    return event.detail;
  }
  return NOT_RECORDED;
}

/** resultText prefers the capped result preview, then the stored result. */
export function resultText(event: TrajectoryEvent): string {
  const preview = event.result_preview ?? null;
  if (preview !== null && preview.length > 0) {
    return preview;
  }
  if (event.result !== null && event.result.length > 0) {
    return event.result;
  }
  return NOT_RECORDED;
}

/** previewText is the model preview: summary + tool-call blocks. */
export function previewText(event: TrajectoryEvent): string {
  const parts: string[] = [event.summary];
  for (const call of event.tool_calls ?? []) {
    parts.push(`${call.name}(${call.arguments})`);
  }
  if (event.detail !== null && event.detail.length > 0) {
    parts.push(event.detail);
  }
  return parts.join("\n\n");
}

export interface DetailRow {
  readonly label: string;
  readonly value: string;
  /** True when the value is the honest placeholder. */
  readonly missing: boolean;
}

function row(label: string, value: string | number | null | undefined, format?: (value: string | number) => string): DetailRow {
  if (value === null || value === undefined || (typeof value === "string" && value.trim().length === 0)) {
    return { label, value: NOT_RECORDED, missing: true };
  }
  return { label, value: format !== undefined ? format(value) : String(value), missing: false };
}

function timeRow(label: string, ms: number | null | undefined): DetailRow {
  return row(label, typeof ms === "number" ? ms : null, (value) => formatMs(Number(value)));
}

/**
 * RowClass is what a row can hold. A tool row has a start, a duration and
 * maybe an exit code but no tokens or first token; a model row with a
 * recorded provider call has timing and tokens; a model row without a call
 * (the stored finish summary) has neither; an input row (user or context
 * message) has only its time and text. A refused tool row never ran: it has
 * its decision but no start, duration or exit code. A live model-lane row
 * that is not a provider call (turn start, streaming answer, plan, question)
 * has a start and a running duration but no tokens.
 */
export type RowClass = "tool" | "refused" | "model" | "model_no_call" | "live_step" | "input";

/** hasModelCall tells a model row backed by a provider call from one without. */
function hasModelCall(event: TrajectoryEvent): boolean {
  if (event.id.startsWith("live-model-call-")) {
    return true;
  }
  return readTrajectoryTiming(event.timing) !== null || readTrajectoryTokens(event.tokens) !== null;
}

/** rowClass classifies one event for the show/hide rules. */
export function rowClass(event: TrajectoryEvent): RowClass {
  const kind = callKind(event);
  if (kind === "tool") {
    return typeof event.decision === "string" && event.decision.length > 0 ? "refused" : "tool";
  }
  if (kind === "model") {
    if (hasModelCall(event)) {
      return "model";
    }
    return event.id.startsWith("live-") ? "live_step" : "model_no_call";
  }
  return "input";
}

/** isOlderSession tells a row whose timing was never recorded (old session). */
export function isOlderSession(event: TrajectoryEvent): boolean {
  return event.legacy === true;
}

/** olderSessionRow is the one neutral row an old-session row shows instead of timing and tokens. */
export function olderSessionRow(event: TrajectoryEvent): DetailRow | null {
  return isOlderSession(event) ? { label: "Timing", value: OLDER_SESSIONS, missing: true } : null;
}

/** hasDuration tells whether the row type can have a duration at all. */
export function hasDuration(event: TrajectoryEvent): boolean {
  if (isOlderSession(event)) {
    return false;
  }
  const kind = rowClass(event);
  return kind === "tool" || kind === "model" || kind === "live_step";
}

/**
 * timingRows builds the Timing rows a row type can have. A tool keeps Started
 * and Total duration; a model call adds first token and generation time only
 * when the call streamed, and throughput only when it could be computed. A
 * missing Started or Total duration is "not recorded" (it should exist).
 */
export function timingRows(event: TrajectoryEvent): readonly DetailRow[] {
  const kind = rowClass(event);
  if ((kind !== "tool" && kind !== "model") || isOlderSession(event)) {
    return [];
  }
  const timing = event.timing;
  const rows: DetailRow[] = [
    row("Started", timing?.started_at ?? event.start, (value) => formatTimestamp(String(value))),
    timeRow("Total duration", timing?.duration_ms ?? event.duration_ms),
  ];
  if (kind === "tool") {
    return rows;
  }
  if (typeof timing?.first_token_ms === "number") {
    rows.push(timeRow("Time to first token", timing.first_token_ms));
  }
  if (typeof timing?.generation_ms === "number") {
    rows.push(timeRow("Generation time", timing.generation_ms));
  }
  if (typeof timing?.throughput_tps === "number") {
    rows.push(row("Throughput", timing.throughput_tps, (value) => `${Number(value).toFixed(Number(value) < 10 ? 1 : 0)} tok/s`));
  }
  // v0.8.1: the 429 wait is shown apart from the model time above.
  const spans = event.rate_limits ?? [];
  const wait = typeof timing?.rate_limit_wait_ms === "number" ? timing.rate_limit_wait_ms : spans.length > 0 ? rateLimitTotalMs(spans) : null;
  if (wait !== null) {
    rows.push(timeRow("Rate limit wait", wait));
  }
  return rows;
}

/**
 * tokenRows builds the token rows of a model call. Prompt and completion
 * should exist ("not recorded" when the provider sent no usage); reasoning
 * tokens are shown only when the provider reported them. Other rows spend no
 * tokens and get none.
 */
export function tokenRows(event: TrajectoryEvent): readonly DetailRow[] {
  if (rowClass(event) !== "model" || isOlderSession(event)) {
    return [];
  }
  const tokens = readTrajectoryTokens(event.tokens);
  const rows: DetailRow[] = [row("Prompt tokens", tokens?.prompt ?? null), row("Completion tokens", tokens?.completion ?? null)];
  if (tokens !== null && tokens.reasoning !== null) {
    rows.push(row("Reasoning tokens", tokens.reasoning));
  }
  const hit = cacheHitText(tokens);
  if (hit !== null) {
    rows.push({ label: "Cache hit", value: hit, missing: false });
  }
  return rows;
}

/**
 * cacheHitText is a call's cache hit rate, "75% (900 of 1,200 cached)"; null
 * when the provider did not report cached tokens or the prompt is unknown.
 */
export function cacheHitText(tokens: TrajectoryTokens | null): string | null {
  if (tokens === null || typeof tokens.cached !== "number" || tokens.prompt === null || tokens.prompt <= 0) {
    return null;
  }
  const rate = Math.round((Math.min(tokens.cached, tokens.prompt) / tokens.prompt) * 100);
  return `${rate}% (${tokens.cached.toLocaleString("en-US")} of ${tokens.prompt.toLocaleString("en-US")} cached)`;
}

/** exitCodeRow is the exit status of a process tool; absent for other rows. */
export function exitCodeRow(event: TrajectoryEvent): DetailRow | null {
  if (rowClass(event) !== "tool" || typeof event.exit_code !== "number") {
    return null;
  }
  return { label: "Exit code", value: String(event.exit_code), missing: false };
}

/** decisionRow is the decision of a refused tool row; absent for other rows. */
export function decisionRow(event: TrajectoryEvent): DetailRow | null {
  if (rowClass(event) !== "refused" || typeof event.decision !== "string") {
    return null;
  }
  return { label: "Decision", value: event.decision, missing: false };
}

/** hasStart tells whether the row type has a start time (a refused row never ran). */
export function hasStart(event: TrajectoryEvent): boolean {
  if (isOlderSession(event) && event.start === null) {
    return false;
  }
  return rowClass(event) !== "refused";
}

/**
 * listResultText is the result line of a list row: a tool always has one
 * ("not recorded" when its output is missing); a model or input row shows its
 * text only when there is some.
 */
export function listResultText(event: TrajectoryEvent): string | null {
  const value = resultText(event);
  const kind = rowClass(event);
  if (kind === "tool" || kind === "refused") {
    return value;
  }
  return value === NOT_RECORDED ? null : value;
}

/** hasReasoning tells whether a model row carries provider reasoning. */
export function hasReasoning(event: TrajectoryEvent): boolean {
  return rowClass(event) === "model" && typeof event.reasoning === "string" && event.reasoning.length > 0;
}

/** schemaText is the tool schema name or "not recorded". */
export function schemaText(event: TrajectoryEvent): string {
  const schema = event.schema ?? null;
  return schema !== null && schema.length > 0 ? schema : NOT_RECORDED;
}

/** reasoningText is the provider reasoning/thinking or "not recorded". */
export function reasoningText(event: TrajectoryEvent): string {
  const reasoning = event.reasoning ?? null;
  return reasoning !== null && reasoning.length > 0 ? reasoning : NOT_RECORDED;
}

export type DetailTab = "summary" | "preview" | "payload" | "result" | "schema" | "timing" | "raw";

/** detailTabsFor is the per-event-class tab set; a tab with nothing to show is absent. */
export function detailTabsFor(event: TrajectoryEvent | null): readonly { readonly id: DetailTab; readonly label: string }[] {
  if (event === null) {
    return [];
  }
  const kind = rowClass(event);
  if (kind === "tool" || kind === "refused") {
    const tabs: { readonly id: DetailTab; readonly label: string }[] = [
      { id: "summary", label: "Summary" },
      { id: "payload", label: "Payload" },
      { id: "result", label: "Result" },
      { id: "schema", label: "Schema" },
    ];
    if (timingRows(event).length > 0) {
      tabs.push({ id: "timing", label: "Timing" });
    }
    return tabs;
  }
  if (kind === "model") {
    return [
      { id: "summary", label: "Summary" },
      { id: "preview", label: "Preview" },
      { id: "raw", label: "Raw" },
    ];
  }
  if (kind === "model_no_call" || kind === "live_step") {
    return [
      { id: "summary", label: "Summary" },
      { id: "preview", label: "Preview" },
    ];
  }
  const tabs: { readonly id: DetailTab; readonly label: string }[] = [
    { id: "summary", label: "Summary" },
    { id: "payload", label: "Payload" },
  ];
  if (listResultText(event) !== null) {
    tabs.push({ id: "result", label: "Result" });
  }
  return tabs;
}

export interface TimelineBar {
  readonly event: TrajectoryEvent;
  /** 0..1 position and width inside the zoom window. */
  readonly left: number;
  readonly width: number;
}

/** TimelineMode tells the view whether zoom means anything for these events. */
export type TimelineMode = "time" | "sequence";

export interface TimelineWindow {
  readonly start: number;
  readonly end: number;
  readonly bars: readonly TimelineBar[];
  /** WEB-29 T2: sequence means no event recorded a start time. */
  readonly mode: TimelineMode;
}

/** SEQUENCE_BAR_GAP is the 2px gap of a full-width chart, as a fraction. */
const SEQUENCE_BAR_GAP = 0.002;

/** MIN_BAR_WIDTH is the smallest bar the mixed/untimed layouts draw. */
const MIN_BAR_WIDTH = 0.02;

function startMs(event: TrajectoryEvent): number | null {
  const raw = event.start;
  if (raw === null) {
    return null;
  }
  const parsed = new Date(raw).getTime();
  return Number.isNaN(parsed) ? null : parsed;
}

/**
 * timelineWindow computes the horizontal chart window at one zoom level
 * (zoom 1 = whole session, 2 = second half detail, etc.) and each bar's
 * relative left/width. Events without a time are placed by arrival order.
 */
export function timelineWindow(events: readonly TrajectoryEvent[], zoom: 1 | 2 | 4 = 1): TimelineWindow {
  if (events.length === 0) {
    return { start: 0, end: 1, bars: [], mode: "time" };
  }
  const times = events.map((event) => startMs(event));
  const timed = times.filter((value): value is number => value !== null);
  if (timed.length === 0) {
    // WEB-29 T2: no timing recorded anywhere, so lay the bars out by arrival
    // order. Every bar starts at i/n and leaves the documented 2px gap.
    const count = events.length;
    const width = Math.max(0.001, 1 / count - SEQUENCE_BAR_GAP);
    return {
      start: 0,
      end: 1,
      mode: "sequence",
      bars: events.map((event, index) => ({ event, left: index / count, width })),
    };
  }
  const first = Math.min(...timed);
  let last = first;
  times.forEach((value, index) => {
    if (value === null) {
      return;
    }
    const event = events[index];
    if (event === undefined) {
      return;
    }
    last = Math.max(last, value + (durationOf(event) ?? 0));
  });
  const total = Math.max(1, last - first);
  const windowSize = total / zoom;
  const windowStart = zoom === 1 ? first : last - windowSize;
  const clamp = (value: number): number => Math.max(0, Math.min(1, (value - windowStart) / windowSize));
  const bars: TimelineBar[] = [];
  events.forEach((event, index) => {
    const start = times[index] ?? null;
    if (start !== null) {
      const duration = durationOf(event) ?? 0;
      const left = clamp(start);
      const width = Math.max(0.01, Math.min(1 - left, duration / windowSize));
      bars.push({ event, left, width });
      return;
    }
    // WEB-29 T2: a timed-less event sits right after the previous bar instead
    // of being pinned at left 0; never overlap the next timed bar and keep the
    // minimum width visible.
    const previous = bars[bars.length - 1];
    let left = previous === undefined ? Math.max(MIN_BAR_WIDTH, index / Math.max(1, events.length)) : previous.left + previous.width;
    left = Math.min(1 - MIN_BAR_WIDTH, Math.max(MIN_BAR_WIDTH, left));
    bars.push({ event, left, width: MIN_BAR_WIDTH });
  });
  return { start: windowStart, end: windowStart + windowSize, bars, mode: "time" };
}

/** laneRows groups bars by lane for the three-lane chart. */
export function laneRows(bars: readonly TimelineBar[]): readonly { readonly lane: Lane; readonly label: string; readonly bars: readonly TimelineBar[] }[] {
  return TRAJECTORY_LANES.map((lane) => ({
    lane,
    label: laneLabel(lane),
    bars: bars.filter((bar) => bar.event.lane === lane),
  }));
}

/** eventKindLabel is the row/kind tag label. */
export function eventKindLabel(event: TrajectoryEvent): string {
  if (event.kind === "TOOL" || event.lane === "tools") {
    return "TOOL";
  }
  if (event.lane === "model") {
    return event.kind === "CONTEXT" ? "CONTEXT" : "MODEL";
  }
  return event.kind;
}
