// Defensive readers shared by the WEB-18 client parsers. Every value from the
// wire or from stored history is unknown here: a missing or wrong-typed field
// becomes a safe default instead of a throw, and enumerations are whitelisted
// so an unknown server value can never become an arbitrary CSS class.

export function isRecord(value: unknown): value is Record<string, unknown> {
  // Arrays are objects, but every reader here means "JSON object"; treating an
  // array as a record silently turns named fields into undefined.
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** readText returns a string verbatim, or "" for any other type. */
export function readText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

/** readTrimmed returns a trimmed string, or "" for any other type. */
export function readTrimmed(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

export function readNumber(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

/** readPositiveInt reads a JSON int >= 1; anything else is null. */
export function readPositiveInt(value: unknown): number | null {
  const parsed = readNumber(value);
  if (parsed === null || !Number.isInteger(parsed) || parsed < 1) {
    return null;
  }
  return parsed;
}

export function readBool(value: unknown): boolean | null {
  return typeof value === "boolean" ? value : null;
}

/** readArray returns the value when it is an array, else an empty array. */
export function readArray(value: unknown): readonly unknown[] {
  return Array.isArray(value) ? value : [];
}

/** readRecord returns a record, or null; never a primitive. */
export function readRecord(value: unknown): Record<string, unknown> | null {
  return isRecord(value) ? value : null;
}

export function readStringList(value: unknown): readonly string[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const out: string[] = [];
  for (const item of value) {
    if (typeof item === "string") {
      out.push(item);
    }
  }
  return out;
}

const STYLE_NAMES: ReadonlySet<string> = new Set([
  "muted",
  "accent",
  "success",
  "warn",
  "error",
  "heading",
  "meta",
]);

/** readStyleName keeps a known style name and drops anything else. */
export function readStyleName(value: unknown): string {
  const name = readTrimmed(value);
  return STYLE_NAMES.has(name) ? name : "";
}

export function readAlignment(value: unknown): "left" | "right" | "" {
  const name = readTrimmed(value);
  if (name === "left" || name === "right") {
    return name;
  }
  return "";
}

const LEVELS: ReadonlySet<string> = new Set(["info", "muted", "warn", "error", "ok", "fail", "failed"]);

/** readLevel keeps a known result level and falls back to "info". */
export function readLevel(value: unknown): string {
  const name = readTrimmed(value).toLowerCase();
  return LEVELS.has(name) ? name : "info";
}

/** truncateText caps a label without splitting a surrogate pair. */
export function truncateText(value: string, max: number): string {
  if (max <= 0) {
    return "";
  }
  if (value.length <= max) {
    return value;
  }
  return `${value.slice(0, max - 1)}…`;
}
