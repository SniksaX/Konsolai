// The one number of changed files on the page: it stands on the Changes tab.

import type { LiveFileChange } from "./live.ts";
import type { Review, SessionDetail } from "./types.ts";

/** A package manager writes these; the question shows them with the packages. */
const LOCK_FILES: ReadonlySet<string> = new Set(["package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"]);

/** ofPackages: a folder kept as one change, a file inside a package folder, or a lock file. */
export function ofPackages(path: string, fileCount = 0): boolean {
  const parts = path.split("/");
  return fileCount > 0 || parts.includes("node_modules") || LOCK_FILES.has(parts[parts.length - 1] ?? "");
}

function countable(change: { readonly path: string; readonly file_count?: number }): boolean {
  return !ofPackages(change.path, change.file_count ?? 0);
}

function seqOf(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

/**
 * changedFileCount counts the files of the question while it waits, and else the
 * files of the last turn that changed any: of the running one when it has changed
 * a file. Packages and their lock files do not count.
 */
export function changedFileCount(session: SessionDetail | null, waiting?: Review, live: readonly LiveFileChange[] = []): number {
  if (waiting !== undefined) {
    return (waiting.files ?? []).filter((file) => file.kind !== "packages" && !ofPackages(file.path)).length;
  }
  const now = new Set(live.map((change) => ({ path: change.path, file_count: change.fileCount ?? 0 })).filter(countable).map((change) => change.path));
  if (now.size > 0) {
    return now.size;
  }
  const changes = (Array.isArray(session?.file_changes) ? session.file_changes : []).filter(
    (change) => typeof change?.path === "string" && countable(change),
  );
  const last = Math.max(...changes.map((change) => seqOf(change.seq) ?? Number.NEGATIVE_INFINITY));
  const starts = [
    ...(Array.isArray(session?.messages) ? session.messages : []).filter((message) => message?.role === "user").map((message) => seqOf(message.seq)),
    ...(Array.isArray(session?.turns) ? session.turns : []).map((turn) => seqOf(turn?.user_seq)),
  ].filter((seq): seq is number => seq !== null && seq < last);
  const from = starts.length > 0 ? Math.max(...starts) : Number.NEGATIVE_INFINITY;
  // A change without a seq comes from an old server: nobody knows its turn.
  return new Set(changes.filter((change) => (seqOf(change.seq) ?? from) >= from).map((change) => change.path)).size;
}
