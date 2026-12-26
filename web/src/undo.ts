// Undo of a turn: the strict reader of POST /api/sessions/{id}/undo, the steps
// of its dialog, and what became of the last turn's changes.

import type { FileChangeView } from "./diff.ts";
import type { ReviewedQuestion } from "./live.ts";
import { isRecord, readNumber, readText } from "./read.ts";
import { storedFlow } from "./turnEnd.ts";
import type { KeptData, SessionDetail } from "./types.ts";

// ---- the answer of the server ----------------------------------------------

/** What an undo did. A path is in one list only. */
export interface UndoAnswer {
  /** False when no file is as before the turn now. */
  readonly undone: boolean;
  /** The turn has no change to undo. */
  readonly nothing: boolean;
  /** These changed since. When it is not empty, nothing was written: ask first. */
  readonly changed: readonly { readonly path: string; readonly folder: boolean }[];
  readonly restored: readonly string[];
  /** files is above 0 for a folder. */
  readonly removed: readonly { readonly path: string; readonly files: number }[];
  readonly already: readonly string[];
  readonly skipped: readonly { readonly path: string; readonly reason: string }[];
  /** What an undo never takes back, in the words of the server. */
  readonly notCovered: string;
}

export interface UndoRequest {
  /** The user message that starts the turn; without it the last turn. */
  readonly seq?: number;
  /** The files to undo although they changed since. Without it the server asks first. */
  readonly restore_changed?: readonly string[];
}

function every<T>(value: unknown, read: (item: unknown) => T | null): T[] | null {
  if (!Array.isArray(value)) {
    return null;
  }
  const items = value.map(read);
  return items.some((item) => item === null) ? null : (items as T[]);
}

function withPath<T>(more: (item: Record<string, unknown>, path: string) => T): (value: unknown) => T | null {
  return (value) => (isRecord(value) && readText(value["path"]).length > 0 ? more(value, readText(value["path"])) : null);
}

const path = (value: unknown): string | null => (typeof value === "string" && value.length > 0 ? value : null);

/** readUndoAnswer is null for anything it does not know: a part left out could hide a skipped file. */
export function readUndoAnswer(value: unknown): UndoAnswer | null {
  if (!isRecord(value) || typeof value["undone"] !== "boolean") {
    return null;
  }
  const changed = every(value["changed"], withPath((item, name) => ({ path: name, folder: item["folder"] === true })));
  const restored = every(value["restored"], path);
  const removed = every(value["removed"], withPath((item, name) => ({ path: name, files: Math.max(0, Math.trunc(readNumber(item["files"]) ?? 0)) })));
  const already = every(value["already"], path);
  const skipped = every(value["skipped"], withPath((item, name) => ({ path: name, reason: readText(item["reason"]) })));
  if (changed === null || restored === null || removed === null || already === null || skipped === null) {
    return null;
  }
  return { undone: value["undone"], nothing: value["nothing"] === true, changed, restored, removed, already, skipped, notCovered: readText(value["not_covered"]) };
}

/** undoErrorText says why an undo failed, and only what is known about the files. */
export function undoErrorText(error: unknown): string {
  const known = isRecord(error) ? error : {};
  const status = readNumber(known["status"]) ?? 0;
  const message = readText(known["message"]).trim().replace(/\.$/, "");
  if (status === 409) {
    return "A turn is running in this session, so nothing was undone. Stop it or wait for its end, then try again.";
  }
  if (status === 405 || status === 501) {
    return "This server cannot undo from the page. Nothing was undone.";
  }
  if (status >= 400 && status < 500) {
    return `Nothing was undone: ${message.length > 0 ? message : "the server refused it"}.`;
  }
  if (status >= 500 && message.length > 0) {
    return `The undo failed: ${message}. Look at the files before you try again.`;
  }
  return "No usable answer came back, so it is not known what was undone. Look at the files before you try again.";
}

// ---- the steps of the dialog -----------------------------------------------

export interface UndoState {
  readonly step: "ask" | "changed" | "done";
  readonly busy: boolean;
  readonly error: string;
  /** The answer that the step is about: the changed files, or the result. */
  readonly answer: UndoAnswer | null;
  /** The changed files that the user wants to overwrite. */
  readonly picked: readonly string[];
}

export type UndoAction =
  | { readonly type: "send" }
  | { readonly type: "answer"; readonly answer: UndoAnswer }
  | { readonly type: "fail"; readonly error: string }
  | { readonly type: "pick"; readonly path: string };

export const UNDO_START: UndoState = { step: "ask", busy: false, error: "", answer: null, picked: [] };

export function undoReducer(state: UndoState, action: UndoAction): UndoState {
  switch (action.type) {
    case "send":
      return { ...state, busy: true, error: "" };
    case "answer": {
      const asks = asksFirst(action.answer);
      return { step: asks ? "changed" : "done", busy: false, error: "", answer: action.answer, picked: [] };
    }
    case "fail":
      return { ...state, busy: false, error: action.error };
    case "pick":
      if (state.step !== "changed" || state.busy) {
        return state;
      }
      return {
        ...state,
        picked: state.picked.includes(action.path) ? state.picked.filter((name) => name !== action.path) : [...state.picked, action.path],
      };
  }
}

/** asksFirst: files changed since, and nothing was written. */
export function asksFirst(answer: UndoAnswer): boolean {
  return !answer.undone && answer.changed.length > 0;
}

/** undoAgreed is what the next call names: nothing in the first one, so that the server asks. */
export function undoAgreed(state: UndoState): readonly string[] | undefined {
  return state.step === "changed" ? state.picked : undefined;
}

// ---- the last turn ---------------------------------------------------------

/** lastTurnSeq is the user message of the last turn, which also names it for an undo. */
export function lastTurnSeq(session: SessionDetail | null): number | null {
  const turn = Array.isArray(session?.turns) ? session.turns.at(-1) : undefined;
  if (typeof turn?.user_seq === "number") {
    return turn.user_seq;
  }
  const messages = Array.isArray(session?.messages) ? session.messages : [];
  const seq = messages.filter((message) => message?.role === "user").at(-1)?.seq;
  return typeof seq === "number" ? seq : null;
}

/** changedTurnSeq is the user message of the last turn that changed files. */
export function changedTurnSeq(session: SessionDetail | null, changes: readonly FileChangeView[]): number | null {
  const last = Math.max(...changes.map((change) => change.seq ?? Number.NEGATIVE_INFINITY));
  const starts = [
    ...(Array.isArray(session?.turns) ? session.turns : []).map((turn) => turn?.user_seq),
    ...(Array.isArray(session?.messages) ? session.messages : []).filter((message) => message?.role === "user").map((message) => message.seq),
  ].filter((seq): seq is number => typeof seq === "number" && seq < last);
  return starts.length > 0 ? Math.max(...starts) : null;
}

/** ofLastTurn picks the stored changes after the user message of the last turn. */
export function ofLastTurn(changes: readonly FileChangeView[], from: number | null): readonly FileChangeView[] {
  return from === null ? [] : changes.filter((change) => change.seq !== null && change.seq > from);
}

/** How the server's message about an undo of the last turn begins (internal/web/undo.go). */
const UNDONE = "Changes of this turn: undone. ";

function saysUndone(session: SessionDetail | null, from: number | null): boolean {
  const messages = Array.isArray(session?.messages) ? session.messages : [];
  return messages.some(
    (message) =>
      message?.role === "system" && from !== null && typeof message.seq === "number" && message.seq > from && readText(message.content).startsWith(UNDONE),
  );
}

/**
 * lastTurn says whether the changes of the last turn are in the project. The
 * answer given in this page counts more than the stored session, which can be
 * older. While a turn runs, the stored turns are about earlier ones.
 */
export function lastTurn(input: {
  readonly session: SessionDetail | null;
  readonly changes: readonly FileChangeView[];
  readonly reviewed?: ReviewedQuestion | null;
  readonly kept?: KeptData | null;
  readonly turnActive?: boolean;
}): "kept" | "gone" | null {
  const { session, changes, reviewed = null, kept = null, turnActive = false } = input;
  const decision = reviewed?.decision ?? null;
  if (decision === "reject") {
    return "gone";
  }
  const from = turnActive ? null : lastTurnSeq(session);
  const flow = turnActive || !Array.isArray(session?.turns) ? undefined : storedFlow(session.turns.at(-1));
  const rows = ofLastTurn(changes, from).length;
  if (rows === 0 && (flow?.undone === true || saysUndone(session, from))) {
    return "gone";
  }
  if (rows > 0) {
    return "kept";
  }
  if (kept === null && (flow?.outcome === "dropped" || flow?.outcome === "stopped")) {
    return "gone";
  }
  if (kept !== null || decision === "approve" || decision === "keep_some" || flow?.outcome === "kept") {
    return "kept";
  }
  return null;
}
