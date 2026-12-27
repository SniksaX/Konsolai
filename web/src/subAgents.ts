// Sub-agents: extra agents that only read the code. When a turn may use them.

export type SubAgentsMode = "auto" | "on" | "off";

export const SUB_AGENTS_MODES: readonly { readonly mode: SubAgentsMode; readonly name: string }[] = [
  { mode: "auto", name: "Auto" },
  { mode: "on", name: "Offer always" },
  { mode: "off", name: "Off" },
];

/** readSubAgents reads the config value `agents.mode`; null means that the server does not say it. */
export function readSubAgents(value: unknown): SubAgentsMode | null {
  return value === "auto" || value === "on" || value === "off" ? value : null;
}

/** subAgentsWhy gives the reason of the server the name that the setting has here: it says "On". */
export function subAgentsWhy(why: string): string {
  return why === "On" ? "Offer always" : why;
}

/** subAgentsNote is what the choice means, in one short line. */
export function subAgentsNote(mode: SubAgentsMode, lowEffort: boolean): string {
  if (lowEffort && mode !== "off") {
    return "None with low effort.";
  }
  switch (mode) {
    case "on":
      return "In every project, when a job has several parts.";
    case "off":
      return "One agent does all the work.";
    default:
      return "Only in a big project, when a job has several parts.";
  }
}
