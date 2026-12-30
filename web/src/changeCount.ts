// The one number of changed files on the page: it stands on the Changes tab.

import { actionKind } from "./answerView.ts";
import type { LiveFileChange } from "./live.ts";
import type { Review, SessionDetail } from "./types.ts";

/** A package manager writes these; the question shows them with the packages. */
const LOCK_FILES: ReadonlySet<string> = new Set(["package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"]);

/** ofPackages: a folder kept as one change, a file inside a package folder, or a lock file. */
export function ofPackages(path: string, fileCount = 0): boolean {
  const parts = path.split("/");
  return fileCount > 0 || parts.includes("node_modules") || LOCK_FILES.has(parts[parts.length - 1] ?? "");
}

/** The names of safety.BuildFolders. */
const BUILD_FOLDERS: ReadonlySet<string> = new Set(["dist", "build", "out", "target", ".next", ".nuxt", ".svelte-kit", "coverage"]);

/** ofBuild: a new file in a folder of build output. The server stores no word about who made it. */
function ofBuild(path: string): boolean {
  return path.split("/").slice(0, -1).some((part) => BUILD_FOLDERS.has(part));
}

interface Counted {
  readonly path: string;
  readonly file_count?: number;
  readonly existed?: boolean;
}

/** countable: written are the paths that the agent itself wrote, so no build made them. */
function countable(change: Counted, written: ReadonlySet<string>): boolean {
  return !ofPackages(change.path, change.file_count ?? 0) && (change.existed !== false || !ofBuild(change.path) || written.has(change.path));
}

function seqOf(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

/**
 * changedFileCount counts the files of the question while it waits, and else the
 * files of the last turn that changed any: of the running one when it has changed
 * a file. Packages, their lock files and build output do not count.
 */
export function changedFileCount(session: SessionDetail | null, waiting?: Review, live: readonly LiveFileChange[] = []): number {
  if (waiting !== undefined) {
    return (waiting.files ?? []).filter((file) => file.kind !== "packages" && !ofPackages(file.path)).length;
  }
  const written = new Set((Array.isArray(session?.actions) ? session.actions : []).flatMap((action) => (typeof action?.path === "string" && ["edit", "create"].includes(actionKind(action.tool)) ? [action.path] : [])));
  const now = new Set(live.filter((change) => countable({ path: change.path, file_count: change.fileCount ?? 0, existed: change.isNew !== true }, written)).map((change) => change.path));
  if (now.size > 0) {
    return now.size;
  }
  const changes = (Array.isArray(session?.file_changes) ? session.file_changes : []).filter(
    (change) => typeof change?.path === "string" && countable(change, written),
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
