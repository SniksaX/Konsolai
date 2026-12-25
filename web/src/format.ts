// Small, dependency-free formatters shared by the chat and trajectory views.

import type { Decision, Lane, ModelStatus, SessionStatus, TurnStats } from "./types";

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export function cx(...names: readonly (string | false | null | undefined)[]): string {
  return names.filter((name): name is string => typeof name === "string" && name.length > 0).join(" ");
}

export function formatAge(ageMs: number | null | undefined): string {
  if (typeof ageMs !== "number" || !Number.isFinite(ageMs) || ageMs < 0) {
    return "unknown";
  }
  if (ageMs < MINUTE) {
    return "now";
  }
  if (ageMs < HOUR) {
    return `${Math.floor(ageMs / MINUTE)}m ago`;
  }
  if (ageMs < DAY) {
    return `${Math.floor(ageMs / HOUR)}h ago`;
  }
  return `${Math.floor(ageMs / DAY)}d ago`;
}

export function formatTimestamp(value: string | null | undefined): string {
  if (typeof value !== "string" || value.length === 0) {
    return "not recorded";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return date.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

export function formatMs(ms: number | null | undefined): string {
  if (typeof ms !== "number" || !Number.isFinite(ms)) {
    return "n/a";
  }
  if (ms < 1000) {
    return `${ms} ms`;
  }
  return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
}

export function formatNs(ns: number | null | undefined): string {
  return formatMs(typeof ns === "number" ? ns / 1_000_000 : null);
}

export function formatTokens(tokens: number | null | undefined): string {
  if (typeof tokens !== "number" || !Number.isFinite(tokens) || tokens <= 0) {
    return "0";
  }
  if (tokens < 1000) {
    return String(tokens);
  }
  return `${(tokens / 1000).toFixed(tokens < 10_000 ? 1 : 0)}k`;
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  return `${(bytes / 1024).toFixed(1)} KiB`;
}

/** formatVersion keeps exactly one leading v: the backend may already stamp it. */
export function formatVersion(app: string | null | undefined): string {
  const trimmed = typeof app === "string" ? app.trim() : "";
  if (trimmed.length === 0) {
    return "dev";
  }
  return trimmed.startsWith("v") ? trimmed : `v${trimmed}`;
}

export function modelStatusLabel(status: ModelStatus): string {
  if (status === "up" || status === "online") {
    return "online";
  }
  return status;
}

/**
 * modelDisplayName is the most specific label a model row has: the configured
 * model id, else its configured name, else a readable placeholder. It never
 * renders an empty label, so a model with no id cannot show as a bare status.
 */
export function modelDisplayName(model: { readonly model?: string; readonly name?: string } | null | undefined): string {
  const id = typeof model?.model === "string" ? model.model.trim() : "";
  if (id.length > 0) {
    return id;
  }
  const name = typeof model?.name === "string" ? model.name.trim() : "";
  if (name.length > 0) {
    return name;
  }
  return "model";
}

/** sessionCountLabel keeps "1 session" singular and "0/2 sessions" plural. */
export function sessionCountLabel(count: number): string {
  const safe = Number.isFinite(count) ? Math.max(0, Math.trunc(count)) : 0;
  return `${safe} session${safe === 1 ? "" : "s"}`;
}

export function statusLabel(status: SessionStatus): string {
  if (status === "active") {
    return "active";
  }
  if (status === "failed") {
    return "failed";
  }
  return "finished";
}

export function laneLabel(lane: Lane): string {
  if (lane === "model") {
    return "Model";
  }
  if (lane === "tools") {
    return "Tools";
  }
  return "Input";
}

export function decisionLabel(decision: Decision): string {
  if (decision === "approve" || decision === "yes") {
    return decision === "yes" ? "Yes" : "Approve";
  }
  if (decision === "approve_all") {
    return "Approve all";
  }
  if (decision === "reject" || decision === "no") {
    return decision === "no" ? "No" : "Reject";
  }
  if (decision === "keep_some") {
    return "Keep some";
  }
  if (decision === "change") {
    return "Change something";
  }
  if (decision === "continue") {
    return "Continue";
  }
  if (decision === "skip") {
    return "Skipped";
  }
  if (decision === "option_4") {
    return "Something else";
  }
  if (decision === "option_1" || decision === "option_2" || decision === "option_3") {
    return `Option ${decision.slice(-1)}`;
  }
  return "Quit";
}

export function decisionTone(decision: Decision): "ok" | "warn" | "bad" | "muted" {
  if (decision === "approve" || decision === "approve_all" || decision === "yes" || decision === "keep_some") {
    return "ok";
  }
  if (decision === "reject" || decision === "no") {
    return "warn";
  }
  return "muted";
}

export function statsSummary(stats: TurnStats): string {
  const steps = typeof stats.steps === "number" && Number.isFinite(stats.steps) ? Math.max(0, Math.trunc(stats.steps)) : 0;
  const parts: string[] = [`${steps} step${steps === 1 ? "" : "s"}`];
  const tokens = (stats.prompt_tokens ?? 0) + (stats.completion_tokens ?? 0);
  if (tokens > 0) {
    parts.push(`${formatTokens(tokens)} tokens`);
  }
  const model = formatNs(stats.model_time_ns ?? 0);
  if (model !== "0 ms") {
    parts.push(`model ${model}`);
  }
  if ((stats.tool_time_ns ?? 0) > 0) {
    parts.push(`tools ${formatNs(stats.tool_time_ns)}`);
  }
  return parts.join(" · ");
}

export function humanKind(kind: string): string {
  if (typeof kind !== "string" || kind.length === 0) {
    return "Unknown";
  }
  return kind
    .toLowerCase()
    .split("_")
    .map((word) => (word.length === 0 ? word : word[0]?.toUpperCase() + word.slice(1)))
    .join(" ");
}

/**
 * reveal makes text of a question safe to show. It hides nothing: a character
 * that a page would not draw is named, in the form the server and the terminal
 * use. Line breaks and tabs stay.
 */
export function reveal(text: string): string {
  return text
    .replace(/\r\n/g, "\n")
    .replace(/[\p{Cc}\p{Cf}]/gu, (char) =>
      char === "\n" || char === "\t" || char === "\u200d" ? char : `<U+${(char.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, "0")}>`,
    );
}
