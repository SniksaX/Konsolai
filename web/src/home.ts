// How a turn works, what kind of session Home starts, and what it offers to try first.

import type { SessionKind } from "./types.ts";

export type AgentFlow = "auto" | "try_first" | "plan_first";

/** readFlow reads the config value `agent.flow`; null means that nobody knows it. */
export function readFlow(value: unknown): AgentFlow | null {
  return value === "auto" || value === "try_first" || value === "plan_first" ? value : null;
}

/** The switch above the box on Home. */
export const HOME_KINDS: readonly { readonly kind: SessionKind; readonly name: string }[] = [
  { kind: "code", name: "Code" },
  { kind: "chat", name: "Chat" },
];

/** The localStorage key of the last choice of that switch. */
export const HOME_KIND_KEY = "konsolai.homeKind";

/** readHomeKind is that choice; Code when there is none or storage fails. */
export function readHomeKind(storage: Pick<Storage, "getItem"> | null | undefined): SessionKind {
  try {
    return storage?.getItem(HOME_KIND_KEY) === "chat" ? "chat" : "code";
  } catch {
    return "code";
  }
}

export function writeHomeKind(storage: Pick<Storage, "setItem"> | null | undefined, kind: SessionKind): void {
  try {
    storage?.setItem(HOME_KIND_KEY, kind);
  } catch {
    // A private window or a full quota: the choice counts for this visit.
  }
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
