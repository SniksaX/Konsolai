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

/** effortLabel is the composer option text. */
export function effortLabel(preset: EffortPreset): string {
  return preset === "low" ? "Low" : preset === "max" ? "Max" : "Medium";
}

/** effortTooltip explains a preset in one line. */
export function effortTooltip(preset: EffortPreset): string {
  switch (preset) {
    case "low":
      return "Low effort: main model, no thinking, fewer steps, no scouts";
    case "max":
      return "Max effort: thinking on, twice the steps, larger scout budget";
    default:
      return "Medium effort: the default behaviour";
  }
}
