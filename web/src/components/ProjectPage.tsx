// The page of one project: its name, folder, sessions, rules and files. It has
// no Save button. A new project is made with the first thing that is saved.
import * as React from "react";

import "../styles/projects.css";
import { ApiError, describeApiError } from "../api";
import type { WebClient } from "../api";
import { cx } from "../format";
import { IconClose, IconSidebar } from "../icons";
import { sessionTitle } from "../sessionRows";
import type { NowRow } from "../sessionRows";
import { hasMasked, knowsText, moveChoices, newName, readProjectDetail, readSharedProject, refusedText, tokensLine, usedText, fileUseText } from "../shared";
import type { OpenProject, ProjectDetail, SharedFile, SharedProject } from "../shared";
import type { SessionKind, SessionSummary } from "../types";
import { useEscape } from "../useEscape";
import { basename, readSessions } from "../workspace";
import { Dialog } from "./Dialog";
import { MenuButton } from "./Menu";
import { SideIcon } from "./SideSwitch";

export type ProjectsClient = Required<Pick<WebClient, "getProject" | "createProject" | "changeProject" | "deleteProject" | "addProjectFile" | "removeProjectFile" | "removeProjectHost">>;

export interface ProjectPageProps {
  readonly client: ProjectsClient;
  /** What was opened. A new project gets its number while the page is open. */
  readonly open: OpenProject;
  readonly projects: readonly SharedProject[];
  /** The sessions that wait or run now. */
  readonly live: ReadonlyMap<string, NowRow>;
  /** Another number: something changed outside of this page, so it reads again. */
  readonly stamp: number;
  readonly sidebarOpen: boolean;
  readonly onOpenSidebar: () => void;
  readonly onCreated: (id: number) => void;
  /** Opens another project: the one that a chosen folder already has. */
  readonly onOpenProject: (open: OpenProject) => void;
  readonly onChanged: () => void;
  readonly onDeleted: (project: SharedProject) => void;
  readonly onOpenSession: (id: string) => void;
  readonly onStart: (kind: SessionKind, project: SharedProject) => void;
  readonly onPickFolder: (pick: (path: string) => void) => void;
  readonly onMove: (session: SessionSummary, to: number | null) => void;
  readonly onClose: () => void;
  /** Test seam: what the server said. */
  readonly initial?: ProjectDetail;
}

type Field = "name" | "rules";
type Place = Field | "folder" | "files" | "hosts" | "page";
type Phase = "loading" | "ready" | "gone" | "failed";

/** A pause in the typing that is long enough to save. */
const PAUSE_MS = 600;
const NO_NOTES: Readonly<Record<Place, readonly string[]>> = { name: [], rules: [], folder: [], files: [], hosts: [], page: [] };

function reason(error: unknown): string {
  // The server says these in whole sentences.
  return error instanceof ApiError && error.status >= 400 && error.status < 500 ? error.message : describeApiError(error);
}

const missing = (error: unknown): boolean => error instanceof ApiError && error.status === 404;

export function ProjectPage(props: ProjectPageProps): React.ReactElement {
  const { client, open, projects, live, stamp, sidebarOpen, onOpenSidebar, initial } = props;
  const latest = React.useRef(props);
  latest.current = props;
  const [phase, setPhase] = React.useState<Phase>(open.id === null || initial !== undefined ? "ready" : "loading");
  const [project, setProject] = React.useState<SharedProject | null>(initial?.project ?? null);
  const [files, setFiles] = React.useState<readonly SharedFile[]>(initial?.files ?? []);
  const [sessions, setSessions] = React.useState<readonly SessionSummary[]>(initial?.sessions ?? []);
  const [tokens, setTokens] = React.useState(initial?.tokens ?? 0);
  const [notes, setNotes] = React.useState(NO_NOTES);
  const [adding, setAdding] = React.useState("");
  const [asksDelete, setAsksDelete] = React.useState(false);
  const [deleting, setDeleting] = React.useState(false);

  const first = { name: initial?.project.name ?? (open.folder.length > 0 ? basename(open.folder) : ""), rules: initial?.project.rules ?? "" };
  const [texts, setTexts] = React.useState(first);
  // What stands in the fields, and what the server has of it.
  const typed = React.useRef(first);
  const saved = React.useRef(first);
  const id = React.useRef(open.id);
  const timers = React.useRef<Partial<Record<Field, number>>>({});
  // One request after the other, so an older answer never overwrites newer text.
  const queue = React.useRef<Promise<void>>(Promise.resolve());

  const note = (place: Place, ...lines: readonly string[]): void => {
    setNotes((previous) => (previous[place].length === 0 && lines.length === 0 ? previous : { ...previous, [place]: lines }));
  };
  const write = (field: Field, text: string): void => {
    typed.current = { ...typed.current, [field]: text };
    setTexts(typed.current);
  };
  const inTurn = (place: Place, work: () => Promise<void>): Promise<void> => {
    queue.current = queue.current.then(work).catch((error: unknown) => {
      if (missing(error)) {
        setPhase("gone");
        latest.current.onChanged();
      } else {
        note(place, reason(error));
      }
    });
    return queue.current;
  };

  const take = (next: SharedProject): void => {
    setProject(next);
    for (const field of ["name", "rules"] as const) {
      const text = typed.current[field];
      const untouched = text === saved.current[field];
      // The server cuts the space at the end; the user may still be typing there.
      const same = text.trim() === next[field].trim();
      saved.current = { ...saved.current, [field]: same ? text : next[field] };
      if (untouched && !same) {
        write(field, next[field]);
      }
    }
  };
  const load = async (): Promise<void> => {
    if (id.current === null) {
      return;
    }
    const detail = readProjectDetail(await client.getProject(id.current), readSessions);
    if (detail === null) {
      throw new Error("The answer of the server could not be read.");
    }
    take(detail.project);
    setFiles(detail.files);
    setSessions(detail.sessions);
    setTokens(detail.tokens);
    setPhase("ready");
  };
  const reload = (): void => {
    queue.current = queue.current.then(load).catch((error: unknown) => {
      if (missing(error)) {
        setPhase("gone");
        return;
      }
      setPhase((previous) => (previous === "loading" ? "failed" : previous));
      note("page", reason(error));
    });
  };

  /** ensure makes the project when there is none yet. A name that nobody typed gives way to a taken one. */
  const ensure = async (folder = open.folder): Promise<number> => {
    if (id.current !== null) {
      return id.current;
    }
    const own = typed.current.name.trim();
    const chosen = own.length > 0 && typed.current.name !== saved.current.name;
    const taken = latest.current.projects.map((one) => one.name);
    for (;;) {
      const name = chosen ? own : newName(folder, taken);
      const before = typed.current.name;
      try {
        const made = readSharedProject(await client.createProject({ name, ...(folder.length > 0 ? { folder } : {}) }));
        if (made === null) {
          throw new Error("The answer of the server could not be read.");
        }
        id.current = made.id;
        // What was typed since stays, and is saved next.
        saved.current = { ...saved.current, name: before };
        take(made);
        latest.current.onCreated(made.id);
        latest.current.onChanged();
        return made.id;
      } catch (error) {
        const again = !chosen && error instanceof ApiError && error.status === 409 && taken.length < 1000 && !taken.includes(name) && /name/.test(error.message);
        if (!again) {
          throw error;
        }
        taken.push(name);
      }
    }
  };

  const save = (field: Field, last = false): void => {
    window.clearTimeout(timers.current[field]);
    void inTurn(field, async () => {
      const text = typed.current[field];
      if (text === saved.current[field] || (field === "name" && text.trim().length === 0)) {
        note(field);
        return;
      }
      const fresh = id.current === null;
      const number = await ensure();
      if (!fresh || field !== "name") {
        const next = readSharedProject(await client.changeProject(number, { [field]: field === "name" ? text.trim() : text }, last));
        saved.current = { ...saved.current, [field]: text };
        if (next !== null) {
          setProject(next);
        }
        latest.current.onChanged();
      }
      note(field);
      if (field === "rules") {
        await load();
      }
    });
  };
  const type = (field: Field, text: string): void => {
    write(field, text);
    window.clearTimeout(timers.current[field]);
    timers.current[field] = window.setTimeout(() => save(field), PAUSE_MS);
  };
  const saveRef = React.useRef(save);
  saveRef.current = save;

  React.useEffect(() => {
    if (initial === undefined) {
      reload();
    }
  }, [stamp]);
  React.useEffect(() => {
    const now = (): void => {
      saveRef.current("name", true);
      saveRef.current("rules", true);
    };
    window.addEventListener("pagehide", now);
    return () => {
      window.removeEventListener("pagehide", now);
      now();
    };
  }, []);
  useEscape(props.onClose, sidebarOpen);

  const chooseFolder = (): void => {
    props.onPickFolder((path) => {
      const other = latest.current.projects.find((one) => one.folder === path);
      if (id.current === null && other !== undefined && typed.current.name === saved.current.name) {
        // Nothing is typed yet, and this folder has its project.
        latest.current.onOpenProject({ id: other.id, folder: path });
        return;
      }
      void inTurn("folder", async () => {
        if (id.current === null) {
          await ensure(path);
        } else {
          const next = readSharedProject(await client.changeProject(id.current, { folder: path }));
          if (next !== null) {
            take(next);
          }
          latest.current.onChanged();
        }
        note("folder");
        await load();
      });
    });
  };
  const add = async (chosen: readonly File[]): Promise<void> => {
    if (chosen.length === 0) {
      return;
    }
    note("files");
    await inTurn("files", async () => {
      const refused: string[] = [];
      try {
        for (const file of chosen) {
          setAdding(file.name);
          const number = await ensure();
          try {
            await client.addProjectFile(number, file);
          } catch (error) {
            if (missing(error) || !(error instanceof ApiError) || error.status === 0 || error.status >= 500) {
              throw error;
            }
            refused.push(refusedText(file.name, error.message));
          }
        }
      } finally {
        setAdding("");
      }
      note("files", ...refused);
      latest.current.onChanged();
      await load();
    });
  };
  const remove = (file: SharedFile): void => {
    void inTurn("files", async () => {
      if (id.current === null) {
        return;
      }
      try {
        await client.removeProjectFile(id.current, file.id);
      } catch (error) {
        // Another tab was faster. A deleted project shows when the page reads again.
        if (!missing(error)) {
          throw error;
        }
      }
      note("files");
      latest.current.onChanged();
      await load();
    });
  };
  const takeBack = (host: string): void => {
    void inTurn("hosts", async () => {
      if (id.current === null) {
        return;
      }
      const next = readSharedProject(await client.removeProjectHost(id.current, host));
      if (next !== null) {
        take(next);
      }
      note("hosts");
      latest.current.onChanged();
    });
  };
  const start = (kind: SessionKind): void => {
    save("name");
    save("rules");
    void inTurn("page", async () => {
      const number = await ensure();
      const next = readProjectDetail(await client.getProject(number), readSessions);
      if (next !== null) {
        latest.current.onStart(kind, next.project);
      }
    });
  };
  const confirmDelete = (): void => {
    if (project === null) {
      return;
    }
    setDeleting(true);
    // Nothing that was typed may bring it back.
    typed.current = saved.current;
    void inTurn("page", async () => {
      try {
        await client.deleteProject(project.id);
        latest.current.onDeleted(project);
      } finally {
        setDeleting(false);
        setAsksDelete(false);
      }
    });
  };

  const bar = sidebarOpen ? null : (
    <div className="project-page__bar">
      <button type="button" className="icon-button topbar__sidebar" aria-label="Open the sidebar" title="Open the sidebar" onClick={onOpenSidebar}>
        <IconSidebar size={18} />
      </button>
    </div>
  );
  if (phase !== "ready") {
    return (
      <div className="project-page">
        {bar}
        <div className="project-page__state" role={phase === "loading" ? "status" : "alert"}>
          <p>{phase === "loading" ? "Loading the project…" : phase === "gone" ? "This project does not exist any more. Its sessions are still there." : `Could not load the project. ${notes.page.join(" ")}`}</p>
          {phase === "failed" ? (
            <button type="button" className="button" onClick={reload}>
              Retry
            </button>
          ) : phase === "gone" ? (
            <button type="button" className="button" onClick={props.onClose}>
              Close
            </button>
          ) : null}
        </div>
      </div>
    );
  }

  const folder = project?.folder ?? open.folder;
  const hosts = project?.hosts ?? [];
  const now = Date.now();
  const said = (place: Place): React.ReactElement | null =>
    notes[place].length === 0 ? null : (
      <div className="project-page__note" role="alert">
        {notes[place].map((line) => (
          <p key={line}>{line}</p>
        ))}
      </div>
    );
  return (
    <div className="project-page">
      {bar}
      <div className="project-page__scroll">
        <div className="project-page__body">
          <div className="project-page__head">
            <div className="project-page__what">
              <h1>
                <label>
                  <span className="sr-only">Name of the project</span>
                  <input
                    className="project-page__name"
                    type="text"
                    placeholder="Name of the project"
                    maxLength={80}
                    autoComplete="off"
                    autoFocus={open.id === null && open.folder.length === 0}
                    value={texts.name}
                    onChange={(event: React.ChangeEvent<HTMLInputElement>) => type("name", event.target.value)}
                    onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
                      if (event.key === "Enter") {
                        event.preventDefault();
                        save("name");
                      }
                    }}
                    onBlur={() => {
                      if (typed.current.name.trim().length === 0 && id.current !== null) {
                        write("name", saved.current.name);
                      }
                      save("name");
                    }}
                  />
                </label>
              </h1>
              {said("name")}
              <div className="project-page__folder">
                {folder.length > 0 ? <span className="project-page__path">{folder}</span> : <span>No folder, so it has only chats.</span>}
                <button type="button" className="button button--ghost" onClick={chooseFolder}>
                  {folder.length > 0 ? "Change" : "Choose a folder"}
                </button>
              </div>
              {said("folder")}
            </div>
            <div className="project-page__start">
              <button type="button" className="button" onClick={() => start("chat")}>
                New chat
              </button>
              {folder.length > 0 ? (
                <button type="button" className="button button--primary" onClick={() => start("code")}>
                  New coding session
                </button>
              ) : null}
            </div>
          </div>
          {said("page")}
          <div className="project-page__parts">
            <section className="project-page__sessions" aria-labelledby="project-sessions">
              <h2 id="project-sessions">Sessions</h2>
              {sessions.length === 0 ? <p className="project-page__none">None yet. Start a chat, or bring one in from its own menu.</p> : null}
              <ul>
                {sessions.map((session) => {
                  const kind: SessionKind = session.kind ?? "code";
                  const row = live.get(session.id);
                  const title = sessionTitle(session);
                  const moves = moveChoices(session, projects);
                  return (
                    <li key={session.id} className="project-page__session">
                      <button type="button" className="project-page__open" onClick={() => props.onOpenSession(session.id)}>
                        <SideIcon side={kind} scale={2} label={kind === "chat" ? "Chat" : "Coding session"} />
                        <span className="project-page__title">{title}</span>
                        <span className={cx("project-page__when", row !== undefined && `project-page__when--${row.kind}`)}>
                          {row === undefined ? usedText(session, now) : row.kind === "running" && !row.stopping ? "Works now" : row.text}
                        </span>
                      </button>
                      {moves.length > 0 ? (
                        <MenuButton
                          dots
                          align="right"
                          label={`Move ${title}`}
                          text=""
                          value={null}
                          choices={moves.map((move) => ({ value: String(move.to ?? ""), name: move.name, note: move.note }))}
                          onPick={(to: string) => props.onMove(session, to.length > 0 ? Number(to) : null)}
                        />
                      ) : null}
                    </li>
                  );
                })}
              </ul>
              {project !== null && project.sessions > sessions.length && sessions.length > 0 ? (
                <p className="project-page__none">
                  The newest {sessions.length} of {project.sessions}. Search finds the others.
                </p>
              ) : null}
            </section>
            <section className="project-page__knows" aria-labelledby="project-knows">
              <h2 id="project-knows">What every session should know</h2>
              <p className="project-page__hint" id="project-hint">Facts and rules both belong here: what the project is, and how to work in it.</p>
              <label>
                <span className="sr-only">What every session should know</span>
                <textarea
                  className="project-page__rules"
                  aria-describedby="project-hint"
                  placeholder="For example: this app is a shop for used books. Always use Bun and TypeScript."
                  value={texts.rules}
                  onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => type("rules", event.target.value)}
                  onBlur={() => save("rules")}
                />
              </label>
              {said("rules")}
              {hasMasked(project) ? (
                <p className="project-page__note" role="status">
                  A value here looks like a secret, so it was saved as [REDACTED]. Sessions do not see it.
                </p>
              ) : null}
              <ul className="project-page__files" aria-label="Files">
                {files.map((file) => (
                  <li key={file.id}>
                    <span className="project-page__file" title={file.name}>
                      {file.name}
                    </span>
                    <span className="project-page__use">{fileUseText(file.use, file.pdf)}</span>
                    <button type="button" className="icon-button" aria-label={`Remove ${file.name}`} onClick={() => remove(file)}>
                      <IconClose size={14} />
                    </button>
                  </li>
                ))}
              </ul>
              <div className="project-page__add">
                <label className="project-page__picker">
                  Add files
                  <input
                    className="sr-only"
                    type="file"
                    multiple
                    onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                      const chosen = [...(event.target.files ?? [])];
                      event.target.value = "";
                      void add(chosen);
                    }}
                  />
                </label>
                <div className={cx("project-page__sum", notes.files.length > 0 && adding.length === 0 && "project-page__sum--warn")} role="status">
                  {adding.length > 0 ? `Adding ${adding}…` : notes.files.length > 0 ? notes.files.map((line) => <p key={line}>{line}</p>) : tokensLine(tokens)}
                </div>
              </div>
              {files.length > 0 || hosts.length > 0 ? (
                <div className="project-page__readers">
                  <h3 id="project-readers">Providers that may read the files</h3>
                  {hosts.length === 0 ? <p>None. Konsolai asks in the chat before the files go to one.</p> : null}
                  <ul aria-labelledby="project-readers">
                    {hosts.map((host) => (
                      <li key={host}>
                        <span className="project-page__file" title={host}>
                          {host}
                        </span>
                        <button type="button" className="button button--ghost" aria-label={`Take back that ${host} may read the files`} onClick={() => takeBack(host)}>
                          Take back
                        </button>
                      </li>
                    ))}
                  </ul>
                  {hosts.length > 0 ? <p>After you take it back, the next message asks again.</p> : null}
                  {said("hosts")}
                </div>
              ) : null}
            </section>
          </div>
          {project !== null ? (
            <button type="button" className="button button--ghost project-page__delete" onClick={() => setAsksDelete(true)}>
              Delete project
            </button>
          ) : null}
        </div>
      </div>
      {asksDelete && project !== null ? (
        <Dialog
          title="Delete project"
          description={`The name and the text of \u201c${project.name}\u201d and its copies of files (${knowsText(project)}) will be deleted.`}
          onClose={() => {
            if (!deleting) {
              setAsksDelete(false);
            }
          }}
          footer={
            <>
              <button type="button" className="button button--ghost" disabled={deleting} onClick={() => setAsksDelete(false)}>
                Cancel
              </button>
              <button type="button" className="button button--danger" disabled={deleting} aria-busy={deleting} onClick={confirmDelete}>
                {deleting ? "Deleting…" : "Delete project"}
              </button>
            </>
          }
        >
          <p className="muted">
            {project.folder.length > 0 ? "Its folder and all its sessions stay. The coding sessions stand under their folder again." : "All its sessions stay."} This cannot be undone.
          </p>
        </Dialog>
      ) : null}
    </div>
  );
}
