// Small, dependency-free formatters shared by the chat and trajectory views.

import type { Decision, Lane, SessionStatus } from "./types";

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

/**
 * formatSentAt is the small time under a message: only the time today, with the
 * day before it when it is older, in the language and time zone of the browser.
 */
export function formatSentAt(value: string | null | undefined, now = new Date(), locale?: string, timeZone?: string): string {
  const at = new Date(typeof value === "string" && value.length > 0 ? value : NaN);
  if (Number.isNaN(at.getTime())) {
    return "";
  }
  const zone = timeZone === undefined ? {} : { timeZone };
  const day = (date: Date): string => date.toLocaleDateString("en-CA", { ...zone, year: "numeric", month: "2-digit", day: "2-digit" });
  const time = at.toLocaleTimeString(locale, { ...zone, hour: "2-digit", minute: "2-digit" });
  return day(at) === day(now) ? time : `${at.toLocaleDateString(locale, { ...zone, day: "numeric", month: "short" })}, ${time}`;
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

/** shortModel is the last part of a model name that is a path, such as /data/models/small. */
export function shortModel(name: string): string {
  return name.split("/").filter((part) => part.length > 0).at(-1) ?? name;
}

/** modelFullName is the whole name behind modelDisplayName. */
export function modelFullName(model: { readonly model?: string; readonly served?: string } | null | undefined): string {
  return [model?.model, model?.served].map((name) => (typeof name === "string" ? name.trim() : "")).find((name) => name.length > 0) ?? "";
}

/**
 * modelDisplayName is the most specific label a model row has: the configured
 * model id, else what its server offers, else its name in the settings, else its
 * label, else a readable placeholder. It never renders an empty label, so a
 * model with no id cannot show as a bare status.
 */
export function modelDisplayName(
  model: { readonly model?: string; readonly served?: string; readonly entry?: string; readonly name?: string } | null | undefined,
): string {
  const id = shortModel(modelFullName(model));
  if (id.length > 0) {
    return id;
  }
  const entry = typeof model?.entry === "string" ? model.entry.trim() : "";
  if (entry.length > 0) {
    return entry;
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
  if (decision === "always") {
    return "Always for this host";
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
  if (decision === "approve" || decision === "approve_all" || decision === "yes" || decision === "always" || decision === "keep_some") {
    return "ok";
  }
  if (decision === "reject" || decision === "no") {
    return "warn";
  }
  return "muted";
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
