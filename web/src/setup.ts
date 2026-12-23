// First-run setup: the wire readers and the pure state of the setup screen.
// The screen itself is components/SetupScreen.tsx.

import { readArray, readBool, readNumber, readRecord, readTrimmed } from "./read.ts";

/** One well-known local model server from GET /api/setup/servers. */
export interface SetupServer {
  readonly id: string;
  readonly name: string;
  readonly port: number;
  readonly endpoint: string;
  readonly startCommand: string;
  readonly found: boolean;
  readonly models: readonly string[];
}

export interface SetupChoice {
  readonly server: string;
  readonly model: string;
}

export type SetupTest =
  | { readonly phase: "idle" }
  | { readonly phase: "running" }
  | { readonly phase: "ok"; readonly latencyMs: number | null }
  | { readonly phase: "failed"; readonly message: string };

export type SetupDetection =
  | { readonly phase: "looking" }
  | { readonly phase: "done"; readonly servers: readonly SetupServer[] }
  | { readonly phase: "failed"; readonly message: string };

export interface SetupState {
  readonly detection: SetupDetection;
  readonly choice: SetupChoice | null;
  readonly test: SetupTest;
  readonly saving: boolean;
  readonly saveError: string | null;
}

export type SetupAction =
  | { readonly type: "look" }
  | { readonly type: "found"; readonly servers: readonly SetupServer[] }
  | { readonly type: "lookFailed"; readonly message: string }
  | { readonly type: "choose"; readonly choice: SetupChoice }
  | { readonly type: "test" }
  | { readonly type: "tested"; readonly choice: SetupChoice; readonly result: SetupTest }
  | { readonly type: "save" }
  | { readonly type: "saveFailed"; readonly message: string };

export const INITIAL_SETUP: SetupState = {
  detection: { phase: "looking" },
  choice: null,
  test: { phase: "idle" },
  saving: false,
  saveError: null,
};

function sameChoice(a: SetupChoice | null, b: SetupChoice): boolean {
  return a !== null && a.server === b.server && a.model === b.model;
}

export function setupReducer(state: SetupState, action: SetupAction): SetupState {
  switch (action.type) {
    case "look":
      return INITIAL_SETUP;
    case "found":
      return { ...state, detection: { phase: "done", servers: action.servers } };
    case "lookFailed":
      return { ...state, detection: { phase: "failed", message: action.message } };
    case "choose":
      return sameChoice(state.choice, action.choice)
        ? state
        : { ...state, choice: action.choice, test: { phase: "idle" }, saveError: null };
    case "test":
      return { ...state, test: { phase: "running" }, saveError: null };
    case "tested":
      // The reply of a model the user has left says nothing about the new one.
      return sameChoice(state.choice, action.choice) ? { ...state, test: action.result } : state;
    case "save":
      return { ...state, saving: true, saveError: null };
    case "saveFailed":
      return { ...state, saving: false, saveError: action.message };
  }
}

/** canSaveChoice: a detected model is saved only after it answered. */
export function canSaveChoice(state: SetupState): boolean {
  return state.choice !== null && state.test.phase === "ok" && !state.saving;
}

export function foundServers(detection: SetupDetection): readonly SetupServer[] {
  return detection.phase === "done" ? detection.servers.filter((server) => server.found) : [];
}

/** readSetupServers normalizes GET /api/setup/servers; malformed rows are dropped. */
export function readSetupServers(value: unknown): readonly SetupServer[] {
  const out: SetupServer[] = [];
  for (const raw of readArray(readRecord(value)?.["servers"])) {
    const record = readRecord(raw);
    const id = readTrimmed(record?.["id"]);
    const endpoint = readTrimmed(record?.["endpoint"]);
    if (record === null || id.length === 0 || endpoint.length === 0) {
      continue;
    }
    out.push({
      id,
      name: readTrimmed(record["name"]) || id,
      port: readNumber(record["port"]) ?? 0,
      endpoint,
      startCommand: readTrimmed(record["start_command"]),
      found: readBool(record["found"]) === true,
      models: readArray(record["models"]).filter((model): model is string => typeof model === "string" && model.length > 0),
    });
  }
  return out;
}

/** readSetupTest normalizes POST /api/setup/test; anything unclear is a failure. */
export function readSetupTest(value: unknown): SetupTest {
  const record = readRecord(value);
  if (record !== null && readBool(record["ok"]) === true) {
    return { phase: "ok", latencyMs: readNumber(record["latency_ms"]) };
  }
  return { phase: "failed", message: readTrimmed(record?.["message"]) || "The model did not answer." };
}

/** The sessionStorage key of this tab's Skip. */
export const SETUP_SKIPPED_KEY = "konsolai.web.setupSkipped";

export function readSetupSkipped(storage: Pick<Storage, "getItem"> | null | undefined): boolean {
  try {
    return storage?.getItem(SETUP_SKIPPED_KEY) === "1";
  } catch {
    return false;
  }
}

export function writeSetupSkipped(storage: Pick<Storage, "setItem"> | null | undefined): void {
  try {
    storage?.setItem(SETUP_SKIPPED_KEY, "1");
  } catch {
    // A private window: the screen comes back after a reload.
  }
}
