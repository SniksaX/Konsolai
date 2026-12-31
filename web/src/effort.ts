// v0.9.0 effort presets: how hard a turn works. The composer sends one with
// each turn; the server maps it (low, medium = the behaviour before presets,
// max).

export type EffortPreset = "low" | "medium" | "max";

export const EFFORT_PRESETS: readonly EffortPreset[] = ["low", "medium", "max"];

export const DEFAULT_EFFORT: EffortPreset = "medium";

/** readEffort reads a stored or selected value; anything else is medium. */
export function readEffort(value: unknown): EffortPreset {
  return value === "low" || value === "max" || value === "medium" ? value : DEFAULT_EFFORT;
}

/** The sessionStorage key of the effort that this tab chose. */
export const EFFORT_KEY = "konsolai.web.effort";

/** readTabEffort is the effort that this tab chose before a reload. */
export function readTabEffort(storage: Pick<Storage, "getItem"> | null | undefined): EffortPreset {
  try {
    return readEffort(storage?.getItem(EFFORT_KEY));
  } catch {
    return DEFAULT_EFFORT;
  }
}

export function writeTabEffort(storage: Pick<Storage, "setItem"> | null | undefined, preset: EffortPreset): void {
  try {
    storage?.setItem(EFFORT_KEY, preset);
  } catch {
    // A private window: a reload starts at medium again.
  }
}

/** effortLabel is the name of a preset. */
export function effortLabel(preset: EffortPreset): string {
  return preset === "low" ? "Low" : preset === "max" ? "Max" : "Medium";
}

/** effortNote is what a preset means, in one short line. */
export function effortNote(preset: EffortPreset): string {
  switch (preset) {
    case "low":
      return "No thinking, fewer steps.";
    case "max":
      return "Thinks longer, twice the steps.";
    default:
      return "The normal way.";
  }
}
