// What a command changes on the computer, in one plain sentence. It is only a help to
// read: the card still shows the command and all facts.

import type { Access } from "./types.ts";

/** Any of these can join a second command or hide one: then no sentence may sound sure. */
const MORE_THAN_ONE = /[;&|<>`$(){}\n\r\\"'*?~#]|[^\x20-\x7e]/;
const PROGRAM = "This installs or removes a program on your computer.";
const DATABASE = "This can change a database.";
const SERVICE = "This starts, stops or changes a service of your computer.";
const CONTAINER = "This can start, change or remove containers on your computer.";
const DELETES = "This deletes files on your computer.";
const ANY = "This runs on your computer and can change anything that you can change.";

const SYSTEM_INSTALLERS = new Set(["apt", "apt-get", "dnf", "yum", "pacman", "zypper", "apk", "brew", "snap", "flatpak", "winget", "choco", "scoop"]);
const DATABASES = new Set(["psql", "mysql", "mariadb", "sqlite3", "mongosh", "redis-cli", "createdb", "dropdb", "pg_restore", "sqlcmd"]);
const BY_NAME: Readonly<Record<string, string>> = { systemctl: SERVICE, service: SERVICE, launchctl: SERVICE, docker: CONTAINER, podman: CONTAINER, rm: DELETES, rmdir: DELETES };

/** knownEffect is the sentence for one plain command, or null when nothing sure can be said. */
function knownEffect(command: string): string | null {
  if (MORE_THAN_ONE.test(command)) {
    return null;
  }
  const words = command.trim().split(/ +/);
  const all = words[0] === "sudo" ? words.slice(1) : words;
  const name = all[0] ?? "";
  const rest = all.slice(1);
  if (SYSTEM_INSTALLERS.has(name)) {
    return PROGRAM;
  }
  if (["npm", "pnpm", "yarn", "bun"].includes(name) && (rest.includes("-g") || rest.includes("--global") || (name === "yarn" && rest[0] === "global"))) {
    return PROGRAM;
  }
  if ((name === "pipx" || name === "cargo" || name === "go" || name === "gem") && rest[0] === "install") {
    return PROGRAM;
  }
  return DATABASES.has(name) ? DATABASE : (Object.hasOwn(BY_NAME, name) ? (BY_NAME[name] ?? null) : null);
}

/**
 * effectOf says what a command changes on the computer, or "". A command that only gets
 * the network stays in its sandbox: nothing that it installs or deletes reaches the
 * computer, but a database that listens there does. A command with an effect needs a long press.
 */
export function effectOf(access: Pick<Access, "command" | "host" | "no_sandbox">): string {
  const known = knownEffect(access.command);
  if (access.host === true || access.no_sandbox === true) {
    return known ?? ANY;
  }
  return known === DATABASE ? known : "";
}
