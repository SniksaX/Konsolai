// P4 settings redesign: pure helpers for the settings surface. Everything here
// is presentation-only over the existing R9/R11 contract readers in config.ts:
// no new routes, no config keys and no secret values. The helpers are exported
// so the node tests can pin the behaviour without a browser.

import type {
  AboutResponse,
  ConfigKey,
  ConfigModel,
  ConfigModelsResponse,
  ConfigResponse,
  ConfigSection,
  ConfigValue,
  ThemeInfo,
} from "./types.ts";
import { isRecord, readArray, readNumber, readText, readTrimmed } from "./read.ts";

/** SettingsSection is the top-level navigation of the settings page. */
export type SettingsSection = "config" | "models" | "secrets" | "servers" | "profiles" | "appearance" | "notifications" | "about";

/** One editable control value: the JSON shape the control edits. */
export type FieldDraft = string | boolean | readonly string[];

export interface SourceBadge {
  readonly label: string;
  readonly tone: "muted" | "warn" | "ok";
  readonly readOnly: boolean;
  readonly note: string;
}

/** CONFIG_SECTION_LABELS gives the friendly label of a config section name. */
export const CONFIG_SECTION_LABELS: Readonly<Record<string, string>> = {
  models: "Models",
  llm: "LLM",
  agent: "Agent",
  ui: "UI",
  tools: "Tools",
  memory: "Memory",
  rag: "RAG",
  mcp: "MCP",
  context: "Context",
  database: "Database",
  safety: "Safety",
  router: "Router",
  privacy: "Privacy",
  language: "Language",
  store: "Store",
  stats: "Stats",
  docs: "Docs",
  fast: "Fast",
  secrets: "Secrets",
};

/** configSectionLabel returns the nav label for one config section name. */
export function configSectionLabel(name: string): string {
  const trimmed = readTrimmed(name);
  if (trimmed.length === 0) {
    return "Other";
  }
  const known = CONFIG_SECTION_LABELS[trimmed.toLowerCase()];
  if (known !== undefined) {
    return known;
  }
  return trimmed.charAt(0).toUpperCase() + trimmed.slice(1);
}

/** The name of the optional key for web searches with Exa (config.SearchKeyName). */
export const EXA_KEY = "exa_search";

/** keyNote is what the page adds to the description of a config key, or "". */
export function keyNote(key: string): string {
  return key === "tools.web.search" ? `Exa needs no key. When its free limit is too small for you, add one under API keys as ${EXA_KEY}.` : "";
}

/** readRemoteHosts reads the hosts that need no question; null when the server does not have them. */
export function readRemoteHosts(value: unknown): readonly string[] | null {
  return isRecord(value) && Array.isArray(value["hosts"]) ? value["hosts"].filter((host): host is string => typeof host === "string" && host.length > 0) : null;
}

/** defaultDisplay renders one default value as a compact single line. */
export function defaultDisplay(value: unknown): string {
  if (value === undefined || value === null) {
    return "not set";
  }
  if (Array.isArray(value)) {
    const items = value.filter((entry): entry is string => typeof entry === "string");
    return items.length === 0 ? "[]" : JSON.stringify(items);
  }
  if (typeof value === "boolean") {
    return value ? "on" : "off";
  }
  if (typeof value === "number") {
    return String(value);
  }
  if (typeof value === "string") {
    return value.length === 0 ? '""' : value;
  }
  return String(value);
}

/** fieldDraftFromKey returns the control value of one key's effective value. */
export function fieldDraftFromKey(key: ConfigKey): FieldDraft {
  const value = key.value;
  switch (key.type) {
    case "switch":
      return value === true;
    case "list":
      return Array.isArray(value) ? value.filter((entry): entry is string => typeof entry === "string") : [];
    case "number":
      return typeof value === "number" && Number.isFinite(value) ? String(value) : "";
    default:
      return typeof value === "string" ? value : typeof value === "number" ? String(value) : "";
  }
}

/** draftFromDefault returns the control value of one key's default. */
export function draftFromDefault(key: ConfigKey): FieldDraft {
  return fieldDraftFromKey({ ...key, value: key.default });
}

function listsEqual(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) {
    return false;
  }
  return a.every((entry, index) => entry === b[index]);
}

/**
 * isFieldDirty reports whether a control draft differs from the effective
 * value. A number draft is compared numerically (an invalid or empty draft is
 * dirty), a list element-wise, a switch by boolean, text by exact string.
 */
export function isFieldDirty(key: ConfigKey, draft: unknown): boolean {
  if (key.type === "switch") {
    const want = key.value === true;
    return typeof draft === "boolean" ? draft !== want : draft !== String(want);
  }
  if (key.type === "list") {
    const current = Array.isArray(key.value) ? key.value.filter((entry): entry is string => typeof entry === "string") : [];
    const next = Array.isArray(draft) ? draft.filter((entry): entry is string => typeof entry === "string") : [];
    return !listsEqual(current, next);
  }
  if (key.type === "number") {
    const current = typeof key.value === "number" && Number.isFinite(key.value) ? key.value : null;
    const next = parseNumberDraft(draft);
    return next === null || next !== current;
  }
  const current = typeof key.value === "string" ? key.value : key.value === undefined || key.value === null ? "" : String(key.value);
  const next = typeof draft === "string" ? draft : draft === undefined || draft === null ? "" : String(draft);
  return next !== current;
}

/** parseNumberDraft parses a number control draft; invalid text is null. */
export function parseNumberDraft(draft: unknown): number | null {
  if (typeof draft === "number") {
    return Number.isFinite(draft) ? draft : null;
  }
  const text = typeof draft === "string" ? draft.trim() : "";
  if (text.length === 0) {
    return null;
  }
  const value = Number(text);
  return Number.isFinite(value) ? value : null;
}

/** numberDraftProblem validates a number against the key's limits. */
export function numberDraftProblem(key: ConfigKey, draft: unknown): string | null {
  const value = parseNumberDraft(draft);
  if (value === null) {
    return "Enter a number";
  }
  const min = key.limits?.min;
  const max = key.limits?.max;
  if (min !== undefined && value < min) {
    return `Must be at least ${min}`;
  }
  if (max !== undefined && value > max) {
    return `Must be at most ${max}`;
  }
  return null;
}

/** fieldPayload converts a control draft to the POST /api/config value. */
export function fieldPayload(key: ConfigKey, draft: unknown): ConfigValue | undefined {
  switch (key.type) {
    case "switch":
      return typeof draft === "boolean" ? draft : draft === "true";
    case "number": {
      const value = parseNumberDraft(draft);
      return value === null ? undefined : value;
    }
    case "list":
      return Array.isArray(draft) ? draft.filter((entry): entry is string => typeof entry === "string") : [];
    default:
      return typeof draft === "string" ? draft : String(draft ?? "");
  }
}

/** parseListInput splits one-per-line (or comma) list text into clean items. */
export function parseListInput(text: string): readonly string[] {
  const items: string[] = [];
  for (const part of text.split(/[\n,]/)) {
    const item = part.trim();
    if (item.length > 0 && !items.includes(item)) {
      items.push(item);
    }
  }
  return items;
}

/** serializeListInput renders list items one per line for a textarea. */
export function serializeListInput(items: readonly string[]): string {
  return items.join("\n");
}

/** addListItem appends one trimmed item unless it is empty or a duplicate. */
export function addListItem(items: readonly string[], raw: string): readonly string[] {
  const item = readTrimmed(raw);
  if (item.length === 0 || items.includes(item)) {
    return items;
  }
  return [...items, item];
}

/** removeListItem removes the item at index (out-of-range is a no-op). */
export function removeListItem(items: readonly string[], index: number): readonly string[] {
  if (index < 0 || index >= items.length) {
    return items;
  }
  return [...items.slice(0, index), ...items.slice(index + 1)];
}

/** searchableText is the lower-case haystack of one key (name + description). */
export function searchableText(key: ConfigKey): string {
  return `${key.key} ${readText(key.description)}`.toLowerCase();
}

/** searchConfigSections filters every key by name/description across sections. */
export function searchConfigSections(
  config: ConfigResponse | null,
  query: string,
): readonly { readonly section: string; readonly label: string; readonly keys: readonly ConfigKey[] }[] {
  const clean = readTrimmed(query).toLowerCase();
  if (clean.length === 0 || config === null) {
    return [];
  }
  const out: { section: string; label: string; keys: ConfigKey[] }[] = [];
  for (const section of config.sections) {
    const keys = section.keys.filter((key) => searchableText(key).includes(clean));
    if (keys.length > 0) {
      out.push({ section: section.name, label: configSectionLabel(section.name), keys });
    }
  }
  return out;
}

/** matchCount returns how many keys a search matches. */
export function matchCount(matches: readonly { readonly keys: readonly ConfigKey[] }[]): number {
  return matches.reduce((total, match) => total + match.keys.length, 0);
}

/** sourceBadge labels where an effective value came from. */
export function sourceBadge(key: ConfigKey): SourceBadge {
  const source = readTrimmed(key.source);
  switch (source) {
    case "environment":
      return { label: "env", tone: "warn", readOnly: true, note: readText(key.note) || "read-only: set by the environment" };
    case "flag":
      return { label: "flag", tone: "warn", readOnly: true, note: readText(key.note) || "read-only: set by a command-line flag" };
    case "profile":
      return { label: "profile", tone: "muted", readOnly: key.editable === false, note: "" };
    case "file":
      return { label: "file", tone: "muted", readOnly: key.editable === false, note: "" };
    default:
      return { label: "default", tone: "muted", readOnly: key.editable === false, note: "" };
  }
}

/** isReadOnly reports whether a row must not be edited (and why). */
export function isReadOnly(key: ConfigKey): boolean {
  return key.editable === false || sourceBadge(key).readOnly;
}

/** readOnlyReason returns the short visible reason of a read-only row. */
export function readOnlyReason(key: ConfigKey): string {
  const badge = sourceBadge(key);
  if (badge.readOnly) {
    return badge.note.length > 0 ? badge.note : "read-only";
  }
  return "";
}

/** restartBadge is true when a change of this key needs a restart. */
export function restartBadge(key: ConfigKey): boolean {
  return key.restart_needed === true;
}

/** configuredModelName returns the configured name verbatim, never capitalised. */
export function configuredModelName(name: string): string {
  return readText(name).trim();
}

/** modelRolesSummary renders one model's role list. */
export function modelRolesSummary(model: { readonly roles?: readonly string[] } | null | undefined): string {
  const roles = (model?.roles ?? []).filter((role): role is string => typeof role === "string" && role.length > 0);
  return roles.length === 0 ? "no role" : roles.join(" · ");
}

/** roleSelection returns the single role a card edits (main wins, then fast). */
export function roleSelection(roles: readonly string[] | undefined): "" | "main" | "fast" {
  const list = roles ?? [];
  if (list.includes("main")) {
    return "main";
  }
  if (list.includes("fast")) {
    return "fast";
  }
  return "";
}

export interface ProbeChip {
  readonly status: string;
  readonly latency: string | null;
  readonly tone: "ok" | "warn" | "bad" | "muted";
}

/** probeChip normalizes the stored "status · N ms" probe label. */
export function probeChip(label: string | null | undefined): ProbeChip | null {
  const text = readTrimmed(label ?? "");
  if (text.length === 0) {
    return null;
  }
  const parts = text.split("·").map((part) => part.trim());
  const status = parts[0] ?? "";
  const latencyPart = parts.length > 1 ? parts[1] : undefined;
  const latency = typeof latencyPart === "string" && latencyPart.length > 0 ? latencyPart : null;
  let tone: ProbeChip["tone"] = "muted";
  if (status === "online") {
    tone = "ok";
  } else if (status === "degraded" || status === "checking") {
    tone = "warn";
  } else if (status === "offline") {
    tone = "bad";
  }
  return { status, latency, tone };
}

/** themeSwatchStyle maps a palette's exported colors to inline CSS properties. */
export function themeSwatchStyle(theme: ThemeInfo): Readonly<Record<string, string>> {
  const colors = theme.colors;
  const pick = (name: string, fallback: string): string => {
    const value = colors[name];
    return typeof value === "string" && value.length > 0 ? value : fallback;
  };
  return {
    "--sx-swatch-bg": pick("background", pick("panel", "")),
    "--sx-swatch-panel": pick("panel", pick("background", "")),
    "--sx-swatch-border": pick("border", pick("subtle", "")),
    "--sx-swatch-text": pick("foreground", pick("heading", "")),
    "--sx-swatch-accent": pick("accent", pick("success", "")),
    "--sx-swatch-muted": pick("muted", ""),
  };
}

/** aboutPaths lists the About rows with their copy target. */
export function aboutPaths(about: AboutResponse | null): readonly { readonly label: string; readonly value: string }[] {
  return [
    { label: "Config", value: about?.config_path ?? "" },
    { label: "State", value: about?.state_path ?? "" },
    { label: "Secrets", value: about?.secrets_path ?? "" },
  ];
}

/** aboutPathDisplay keeps "not available" visible for an absent path. */
export function aboutPathDisplay(value: string): string {
  return readTrimmed(value).length > 0 ? value : "not available";
}

/** aboutDatabaseLabel renders the database_url_set flag. */
export function aboutDatabaseLabel(about: AboutResponse | null): string {
  return about?.database_url_set === true ? "configured" : "not configured";
}

/** ABOUT_WARNING is the plain capability warning on the About card. */
export const ABOUT_WARNING =
  "This page is as powerful as editing config.yaml: it can change MCP programs, endpoints, safety limits and the database. Only the holder of this local token can use it.";

/** validProviderName reports whether a key name can be submitted. */
export function validProviderName(name: string): boolean {
  const trimmed = readTrimmed(name);
  return trimmed.length > 0 && trimmed.length <= 120 && !trimmed.includes("=");
}

/** configSectionOptions lists the Configuration sub-navigation with key counts. */
export function configSectionOptions(
  config: ConfigResponse | null,
): readonly { readonly name: string; readonly label: string; readonly count: number }[] {
  if (config === null) {
    return [];
  }
  return config.sections.map((section: ConfigSection) => ({
    name: section.name,
    label: configSectionLabel(section.name),
    count: section.keys.length,
  }));
}

/** activeConfigSection picks the shown Configuration section. */
export function activeConfigSection(
  config: ConfigResponse | null,
  wanted: string | null | undefined,
): ConfigSection | null {
  const sections = config?.sections ?? [];
  if (sections.length === 0) {
    return null;
  }
  const clean = readTrimmed(wanted ?? "");
  if (clean.length > 0) {
    const found = sections.find((section) => section.name === clean);
    if (found !== undefined) {
      return found;
    }
  }
  return sections[0] ?? null;
}

/** clampDraft keeps a controlled draft map readable for the component. */
export function normalizeDrafts(value: unknown): Readonly<Record<string, FieldDraft>> {
  if (!isRecord(value)) {
    return {};
  }
  const out: Record<string, FieldDraft> = {};
  for (const [key, raw] of Object.entries(value)) {
    if (typeof raw === "string" || typeof raw === "boolean") {
      out[key] = raw;
    } else if (Array.isArray(raw)) {
      out[key] = raw.filter((entry): entry is string => typeof entry === "string");
    }
  }
  return out;
}

/** readErrorMessage keeps a server error string bounded for an inline row. */
export function readErrorMessage(value: unknown): string {
  const text = readText(value).trim();
  return text.length > 400 ? `${text.slice(0, 399)}…` : text;
}

/** The editable fields of one model card. The prices are the text of their fields. */
export interface ModelFieldDraft {
  readonly model: string;
  readonly endpoint: string;
  readonly price_in: string;
  readonly price_cached: string;
  readonly price_out: string;
  /** USD in a day, "" when there is no limit. */
  readonly day_limit: string;
  /** undefined: not set. */
  readonly vision: boolean | undefined;
  /** The context window in tokens, "" when it is not set. */
  readonly context: string;
}

/** modelFieldDraft builds the editable model draft of one card. */
export function modelFieldDraft(model: Partial<ConfigModel> | null | undefined): ModelFieldDraft {
  const price = (value: number | undefined): string => (value === undefined ? "" : String(value));
  return {
    model: readTrimmed(model?.model ?? ""),
    endpoint: readTrimmed(model?.endpoint ?? ""),
    price_in: price(model?.price_in),
    price_cached: price(model?.price_cached),
    price_out: price(model?.price_out),
    day_limit: price(model?.day_limit === 0 ? undefined : model?.day_limit),
    vision: model?.vision,
    context: model?.context === undefined || model.context === 0 ? "" : String(model.context),
  };
}

/** The smallest window that the server takes, and what Konsolai works with when nobody knows it. */
const MIN_CONTEXT = 4096;
const GUESSED_CONTEXT = 32768;

const tokens = (size: number): string => size.toLocaleString("en-US");

/** contextOf reads the field of the context window: "" is 0, not set. */
function contextOf(text: string): number | null {
  const clean = text.replace(/[,\s]/g, "");
  return clean.length === 0 ? 0 : /^\d+$/.test(clean) && Number(clean) >= MIN_CONTEXT ? Number(clean) : null;
}

/** contextProblem checks the field of the context window. */
export function contextProblem(text: string): string | null {
  return contextOf(text) !== null ? null : `The context window is a number of tokens from ${tokens(MIN_CONTEXT)}`;
}

/**
 * contextNote says which window counts while the field is empty. reported is what
 * the server said to the last test: 0 when it does not say it, null before one.
 */
export function contextNote(model: Partial<ConfigModel>, reported: number | null): { readonly text: string; readonly guess: boolean } {
  if (reported !== null && reported > 0) {
    return { text: `Not set: the server says ${tokens(reported)} tokens.`, guess: false };
  }
  const provider = model.provider_context ?? 0;
  if (provider > 0) {
    return { text: `Not set: ${tokens(provider)} tokens, as this provider has, unless its server says something else.`, guess: false };
  }
  return {
    text:
      reported === 0
        ? `Not set, and the server does not say it: Konsolai works with ${tokens(GUESSED_CONTEXT)} tokens, and long work can stop there.`
        : `Not set. If the server does not say it, Konsolai works with ${tokens(GUESSED_CONTEXT)} tokens, and long work can stop there.`,
    guess: true,
  };
}

/** priceProblem checks one price field: empty, or a number that is not below 0. */
export function priceProblem(text: string): string | null {
  const value = parseNumberDraft(text);
  return text.trim().length === 0 || (value !== null && value >= 0) ? null : "A price is a number, 0 or more";
}

/** dayLimitProblem checks the daily limit. It counts money, so it needs a price. */
export function dayLimitProblem(draft: ModelFieldDraft): string | null {
  const limit = parseNumberDraft(draft.day_limit);
  if (draft.day_limit.trim().length > 0 && (limit === null || limit < 0)) {
    return "The daily limit is a number of USD, 0 or more";
  }
  const priced = [draft.price_in, draft.price_out].some((text) => (parseNumberDraft(text) ?? 0) > 0);
  return limit !== null && limit > 0 && !priced ? "A daily limit needs the prices of the model" : null;
}

/**
 * modelFromDraft puts the fields of a card into its model. An empty price_in or
 * price_out is 0, no price. An empty price_cached is not set, and 0 is a price.
 */
export function modelFromDraft(model: ConfigModel, draft: ModelFieldDraft): ConfigModel {
  const price = (text: string, saved: number | undefined, empty: number | undefined): number | undefined =>
    priceProblem(text) !== null ? saved : (parseNumberDraft(text) ?? empty);
  return {
    ...model,
    model: draft.model,
    endpoint: draft.endpoint,
    price_in: price(draft.price_in, model.price_in, model.price_in === undefined ? undefined : 0),
    price_cached: price(draft.price_cached, model.price_cached, undefined),
    price_out: price(draft.price_out, model.price_out, model.price_out === undefined ? undefined : 0),
    day_limit: dayLimitProblem(draft) !== null ? model.day_limit : (parseNumberDraft(draft.day_limit) ?? (model.day_limit === undefined ? undefined : 0)),
    vision: draft.vision,
    context: model.context === undefined && draft.context.trim().length === 0 ? undefined : (contextOf(draft.context) ?? model.context),
  };
}

/** addModelProblem validates the "Add a model" form. */
export function addModelProblem(input: {
  readonly name: string;
  readonly model: string;
  readonly endpoint: string;
}): string | null {
  if (!validProviderName(input.name)) {
    return "Name is required";
  }
  if (readTrimmed(input.model).length === 0) {
    return "Model id is required";
  }
  if (readTrimmed(input.endpoint).length === 0) {
    return "Endpoint is required";
  }
  return null;
}

/** modelsFromResponse keeps a tolerant list for rendering. */
export function modelsFromResponse(models: ConfigModelsResponse | null): ConfigModelsResponse["models"] {
  return models?.models ?? [];
}

/** countKeysInSections totals the rendered keys of a search result. */
export function totalKeys(config: ConfigResponse | null): number {
  if (config === null) {
    return 0;
  }
  return config.sections.reduce((total, section) => total + section.keys.length, 0);
}

/** readModelProbe reads the per-model probe label map tolerantly. */
export function readModelProbe(value: Readonly<Record<string, string>> | null | undefined): Readonly<Record<string, string>> {
  if (!isRecord(value)) {
    return {};
  }
  const out: Record<string, string> = {};
  for (const [name, label] of Object.entries(value)) {
    if (typeof label === "string" && label.length > 0) {
      out[name] = label;
    }
  }
  return out;
}

/** sectionFromSearchTarget returns the config section of a search result key. */
export function sectionFromSearchTarget(config: ConfigResponse | null, key: string): string {
  const clean = readTrimmed(key);
  for (const section of config?.sections ?? []) {
    if (section.keys.some((configKey) => configKey.key === clean)) {
      return section.name;
    }
  }
  return "";
}

// Re-export the readers the component needs so the presentation file has one
// import for its data helpers (config.ts stays the wire contract owner).
export { readNumber, readArray };

/** The Esc action inside the settings page. */
export type SettingsEscActionKind = "clear-search" | "blur-field" | "close";

/**
 * settingsEscAction decides one Escape press. The search field clears first
 * (never closes), another field only blurs (a dirty draft is never reverted
 * silently), and otherwise the page closes. A non-empty search wins even when
 * focus is elsewhere so the page never closes with a hidden filter active.
 */
export function settingsEscAction(input: {
  readonly targetIsField: boolean;
  readonly searchValue: string;
  readonly fieldDirty?: boolean;
  readonly isSearchField?: boolean;
}): SettingsEscActionKind {
  const searching = readTrimmed(input.searchValue).length > 0;
  if (searching && input.targetIsField && input.isSearchField !== false) {
    return "clear-search";
  }
  if (!input.targetIsField) {
    return "close";
  }
  if (input.isSearchField === false) {
    return "blur-field";
  }
  if (input.isSearchField === true) {
    return "close";
  }
  return "close";
}

/** Q10: the two write-only secret forms, kept in one reducer. */
export interface SecretFormsState {
  readonly revealed: string | null;
  readonly replaceValue: string;
  readonly addName: string;
  readonly addValue: string;
}

export const INITIAL_SECRET_FORMS: SecretFormsState = {
  revealed: null,
  replaceValue: "",
  addName: "",
  addValue: "",
};

export type SecretFormsAction =
  | { readonly type: "reveal"; readonly name: string }
  | { readonly type: "hide" }
  | { readonly type: "replace-value"; readonly value: string }
  | { readonly type: "add-name"; readonly value: string }
  | { readonly type: "add-value"; readonly value: string }
  | { readonly type: "submit-replace" }
  | { readonly type: "submit-add" };

/**
 * secretFormsReducer keeps the Replace form and the Add-key form independent:
 * typing in one never changes (or enables) the other, submitting Add never
 * clears an open Replace, and cancelling Replace resets only its own value.
 */
export function secretFormsReducer(state: SecretFormsState, action: SecretFormsAction): SecretFormsState {
  switch (action.type) {
    case "reveal":
      return { ...state, revealed: action.name, replaceValue: "" };
    case "hide":
      return { ...state, revealed: null, replaceValue: "" };
    case "replace-value":
      return { ...state, replaceValue: action.value };
    case "add-name":
      return { ...state, addName: action.value };
    case "add-value":
      return { ...state, addValue: action.value };
    case "submit-replace":
      return { ...state, revealed: null, replaceValue: "" };
    case "submit-add":
      return { ...state, addName: "", addValue: "" };
    default:
      return state;
  }
}
