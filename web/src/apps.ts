// The apps that Konsolai keeps running on this machine: how the page reads
// them, which one belongs to a session, and the words of the bar above the box.

import { reveal } from "./format.ts";
import { isRecord, readNumber, readText } from "./read.ts";
import type { AppStart, StartApp } from "./types.ts";

/** The tool that starts an app. */
export const START_APP_TOOL = "start_app";

export interface AppInfo {
  readonly id: string;
  readonly sessionId: string;
  /** The absolute folder of its project. */
  readonly project: string;
  readonly command: string;
  /** Empty until its port has answered. */
  readonly url: string;
  readonly state: "starting" | "running" | "ended";
  readonly exitCode: number | null;
  /** Why Konsolai ended the app itself, at the memory limit, or "". */
  readonly reason: string;
}

function readPort(value: unknown): number {
  const port = readNumber(value);
  return port !== null && Number.isInteger(port) && port > 0 && port < 65536 ? port : 0;
}

/** readApps reads GET /api/apps; an entry without an id or a known state is left out. */
export function readApps(value: unknown): readonly AppInfo[] {
  const rows = isRecord(value) && Array.isArray(value["apps"]) ? value["apps"] : [];
  return rows.filter(isRecord).flatMap((row) => {
    const id = readText(row["id"]);
    const state = row["state"];
    if (id.length === 0 || (state !== "starting" && state !== "running" && state !== "ended")) {
      return [];
    }
    return [{
      id,
      sessionId: readText(row["session_id"]),
      project: readText(row["project"]),
      command: reveal(readText(row["command"])),
      url: readText(row["url"]),
      state,
      exitCode: readNumber(row["exit_code"]),
      reason: readText(row["reason"]),
    }];
  });
}

/** readStartApp reads what a start_app question asks about. */
export function readStartApp(value: unknown): StartApp | null {
  if (!isRecord(value) || readText(value["command"]).trim().length === 0) {
    return null;
  }
  return {
    command: reveal(readText(value["command"])),
    folder: reveal(readText(value["folder"])),
    port: readPort(value["port"]),
    replaces: reveal(readText(value["replaces"])),
  };
}

/** readAppStart reads how the app of a turn can be started. */
export function readAppStart(value: unknown): AppStart | null {
  if (!isRecord(value) || readText(value["command"]).trim().length === 0) {
    return null;
  }
  return { command: reveal(readText(value["command"])), port: readPort(value["port"]) };
}

/** Where a session works: its folder, and that folder below the project when it is not its root. */
export interface SessionPlace {
  readonly id: string;
  readonly folder: string;
  readonly below: string;
}

const trimmed = (path: string): string => (path.length > 1 ? path.replace(/\/+$/, "") : path);

/** appOf is the app of the session's project: the one that runs, else the last one that ended. */
export function appOf(apps: readonly AppInfo[], session: SessionPlace | null): AppInfo | null {
  if (session === null) {
    return null;
  }
  const folder = trimmed(session.folder);
  const own = apps.filter((app) => {
    const project = trimmed(app.project);
    return app.sessionId === session.id || (project.length > 0 && (project === folder || (session.below.length > 0 && trimmed(`${project}/${session.below}`) === folder)));
  });
  return own.find(isAlive) ?? own.at(-1) ?? null;
}

/** isAlive: it starts or runs, so its state can change. */
export function isAlive(app: AppInfo | null): boolean {
  return app !== null && app.state !== "ended";
}

/** appAddress is the address as text, and a link only when it is on this machine. */
export function appAddress(url: string): { readonly text: string; readonly href: string | null } | null {
  if (url.length === 0) {
    return null;
  }
  try {
    const { protocol, hostname, host, username, password } = new URL(url);
    const local = (hostname === "localhost" || hostname === "127.0.0.1") && (protocol === "http:" || protocol === "https:");
    return local && username.length === 0 && password.length === 0 ? { text: host, href: url } : { text: reveal(url), href: null };
  } catch {
    return { text: reveal(url), href: null };
  }
}

/** appWords is what the bar says before the address, or in place of it. */
export function appWords(app: AppInfo): string {
  if (app.state === "starting") {
    return "Your app is starting";
  }
  if (app.state === "running") {
    return app.url.length > 0 ? "Your app runs at" : "Your app runs, but its address is not known";
  }
  if (app.reason.length > 0) {
    return `Your app was ${app.reason.charAt(0).toLowerCase()}${app.reason.slice(1)}`;
  }
  return app.exitCode === null ? "Your app ended" : `Your app ended with exit code ${app.exitCode}`;
}

/** readAppOutput reads GET /api/apps/{id}/output. */
export function readAppOutput(value: unknown): { readonly text: string; readonly truncated: boolean } | null {
  return isRecord(value) ? { text: readText(value["output"]), truncated: value["truncated"] === true } : null;
}
