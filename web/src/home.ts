// How a turn works, and what the home page offers to try first.

export type AgentFlow = "auto" | "try_first" | "plan_first";

/** readFlow reads the config value `agent.flow`; null means that nobody knows it. */
export function readFlow(value: unknown): AgentFlow | null {
  return value === "auto" || value === "try_first" || value === "plan_first" ? value : null;
}

export interface Starter {
  readonly title: string;
  readonly note: string;
  /** Goes into the box; the user reads it and sends it. */
  readonly text: string;
}

export const STARTERS: readonly Starter[] = [
  {
    title: "Fix a failing test",
    note: "Runs it, fixes it, runs it again",
    text: "Run the tests. If one fails, find out why, fix the code and run them again.",
  },
  {
    title: "Add tests to a file",
    note: "Installs what it needs, asks first",
    text: "Write tests for the file I name. Add a test runner if the project has none.",
  },
  {
    title: "Explain this project",
    note: "Reads only, changes nothing",
    text: "Explain this project: what it does, how it is built, and where to start reading.",
  },
];
