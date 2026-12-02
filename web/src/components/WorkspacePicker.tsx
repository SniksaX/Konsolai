import * as React from "react";
import type { FsEntry } from "../types";
import {
  breadcrumbFor,
  columnsAfterSelect,
  fsWorkspaceRefusalText,
  mkdirErrorText,
  readFsListing,
  readFsWorkspace,
  validateFolderName,
} from "../workspace";
import { cx } from "../format";
import { Dialog } from "./Dialog";
import { IconChevron, IconFolder, IconRefresh } from "../icons";

export interface WorkspacePickerProps {
  /** Absolute directory the picker starts in (the dialog lists HOME by default). */
  readonly initialPath?: string;
  /** Test seam: pre-rendered listing so SSR can assert every state. */
  readonly initialHome?: string;
  readonly initialEntries?: readonly FsEntry[];
  readonly initialColumns?: readonly string[];
  readonly fsList: (query?: { readonly path?: string; readonly hidden?: boolean }) => Promise<unknown>;
  readonly fsMkdir: (request: { readonly path: string; readonly name: string }) => Promise<unknown>;
  /** WEB-24 F3: server-side safe-to-open check; absent on older servers. */
  readonly fsWorkspace?: (path: string) => Promise<unknown>;
  readonly onCancel: () => void;
  readonly onOpen: (path: string) => void;
}

function fsErrorText(error: unknown): string {
  if (typeof error === "object" && error !== null && "status" in error) {
    const status = Number((error as { status: unknown }).status);
    const message = String((error as { message?: unknown }).message ?? "");
    if (status === 403) {
      return message.length > 0 ? message : "That folder is blocked by the server's read denylist.";
    }
    if (status === 400) {
      return message.length > 0 ? message : "That folder cannot be listed.";
    }
    if (status === 404) {
      return "That folder no longer exists.";
    }
  }
  return error instanceof Error && error.message.length > 0 ? error.message : "The folder could not be listed.";
}

/**
 * WorkspacePicker is the R5 "Select workspace directory" dialog: breadcrumb,
 * Miller columns (a folder selected on the left slides its subfolders in on the
 * right), hidden-files toggle, inline new-folder form and Cancel/Open.
 */
export function WorkspacePicker({
  initialPath = "",
  initialHome,
  initialEntries,
  initialColumns,
  fsList,
  fsMkdir,
  fsWorkspace,
  onCancel,
  onOpen,
}: WorkspacePickerProps): React.ReactElement {
  const loadedFirst = initialEntries !== undefined;
  const [home, setHome] = React.useState<string>(initialHome ?? "");
  const [columns, setColumns] = React.useState<readonly string[]>(
    initialColumns ?? (initialPath.length > 0 ? [initialPath] : []),
  );
  const [entries, setEntries] = React.useState<Readonly<Record<string, readonly FsEntry[]>>>(() => {
    if (initialEntries === undefined) {
      return {};
    }
    const first = initialColumns?.[initialColumns.length - 1] ?? initialPath;
    return first.length > 0 ? { [first]: initialEntries } : {};
  });
  const [hidden, setHidden] = React.useState(false);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [newName, setNewName] = React.useState("");
  const [creating, setCreating] = React.useState(false);
  const [mkdirError, setMkdirError] = React.useState<string | null>(null);
  const [opening, setOpening] = React.useState(false);
  const current = columns[columns.length - 1] ?? home;

  const load = React.useCallback(
    async (path: string, withHidden: boolean): Promise<void> => {
      setLoading(true);
      setError(null);
      try {
        const raw = await fsList(path.length > 0 ? { path, hidden: withHidden } : { hidden: withHidden });
        const listing = readFsListing(raw);
        if (listing === null) {
          setError("The listing could not be read.");
          return;
        }
        if (home.length === 0 && path.length === 0) {
          setHome(listing.path);
        }
        setEntries((previous) => ({ ...previous, [listing.path]: listing.entries }));
        setColumns((previous) => (previous.length === 0 ? [listing.path] : previous));
      } catch (loadError) {
        setError(fsErrorText(loadError));
      } finally {
        setLoading(false);
      }
    },
    [fsList, home.length],
  );

  React.useEffect(() => {
    if (loadedFirst) {
      return;
    }
    void load(initialPath, false);
  }, [load, initialPath, loadedFirst]);

  const selectColumn = async (path: string): Promise<void> => {
    const next = columnsAfterSelect(columns, path);
    setColumns(next);
    const target = next[next.length - 1] ?? path;
    if (entries[target] === undefined) {
      await load(target, hidden);
    }
  };

  const toggleHidden = (): void => {
    const next = !hidden;
    setHidden(next);
    for (const path of columns) {
      void load(path, next);
    }
  };

  const createFolder = async (): Promise<void> => {
    const validation = validateFolderName(newName.trim());
    if (validation !== null) {
      setMkdirError(validation);
      return;
    }
    if (current.length === 0) {
      setMkdirError("Select a parent folder first.");
      return;
    }
    setCreating(true);
    setMkdirError(null);
    try {
      const created = await fsMkdir({ path: current, name: newName.trim() });
      const createdPath =
        typeof created === "object" && created !== null && typeof (created as { path?: unknown }).path === "string"
          ? ((created as { path: string }).path)
          : "";
      setNewName("");
      await load(current, hidden);
      if (createdPath.length > 0) {
        await selectColumn(createdPath);
      }
    } catch (createError) {
      const status = typeof createError === "object" && createError !== null ? Number((createError as { status?: unknown }).status ?? 0) : 0;
      const message = createError instanceof Error ? createError.message : "";
      setMkdirError(mkdirErrorText(status, message));
    } finally {
      setCreating(false);
    }
  };

  const openCurrent = async (): Promise<void> => {
    setError(null);
    if (fsWorkspace === undefined) {
      onOpen(current);
      return;
    }
    setOpening(true);
    try {
      const raw = await fsWorkspace(current);
      const checked = readFsWorkspace(raw);
      if (checked !== null && checked.allowed === false) {
        setError("This folder cannot be opened as a workspace.");
        return;
      }
      onOpen(checked !== null && checked.path.length > 0 ? checked.path : current);
    } catch (openError) {
      // WEB-24 F3: keep the dialog open and show the server's plain reason.
      setError(fsWorkspaceRefusalText(openError));
    } finally {
      setOpening(false);
    }
  };

  const crumbs = breadcrumbFor(current.length > 0 ? current : home, home);
  return (
    <Dialog
      title="Select workspace directory"
      description="A new session starts in the directory you open here."
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="button button--ghost" onClick={onCancel}>
            Cancel
          </button>
          <button
            type="button"
            className="button button--primary"
            aria-busy={opening}
            onClick={() => {
              void openCurrent();
            }}
            disabled={current.length === 0 || opening}
          >
            {opening ? "Checking…" : "Open"}
          </button>
        </>
      }
    >
      <nav className="ws-breadcrumb" aria-label="Folder breadcrumb">
        {crumbs.map((crumb, index) => (
          <React.Fragment key={crumb.path}>
            {index > 0 ? <IconChevron className="chevron" /> : null}
            <button
              type="button"
              className={cx("ws-breadcrumb__crumb", index === crumbs.length - 1 && "ws-breadcrumb__crumb--current")}
              onClick={() => {
                void selectColumn(crumb.path);
              }}
              aria-current={index === crumbs.length - 1 ? "location" : undefined}
            >
              {crumb.label}
            </button>
          </React.Fragment>
        ))}
      </nav>

      <div className="ws-toolbar">
        <label className="ws-toggle">
          <input type="checkbox" checked={hidden} onChange={toggleHidden} />
          Show hidden files
        </label>
        <button type="button" className="button button--ghost button--small" onClick={() => void load(current, hidden)}>
          <IconRefresh /> Refresh
        </button>
      </div>

      {error !== null ? (
        <p className="error-line" role="alert">
          {error}
        </p>
      ) : null}
      {loading ? (
        <p className="muted" role="status">
          Loading folders…
        </p>
      ) : null}

      <div className="ws-miller" role="list" aria-label="Folders">
        {columns.map((path, columnIndex) => (
          <div key={path} className="ws-column" role="listitem">
            {(entries[path] ?? []).length === 0 ? (
              <p className="muted ws-column__empty">No subfolders.</p>
            ) : (
              (entries[path] ?? []).map((entry) => {
                const selected = columns[columnIndex + 1] === entry.path || current === entry.path;
                return (
                  <button
                    key={entry.path}
                    type="button"
                    className={cx("ws-entry", current === entry.path && "ws-entry--current", selected && "ws-entry--selected")}
                    onClick={() => {
                      void selectColumn(entry.path);
                    }}
                    aria-current={current === entry.path ? "true" : undefined}
                  >
                    <IconFolder />
                    <span className="ws-entry__name">{entry.name}</span>
                    <IconChevron className="chevron" />
                  </button>
                );
              })
            )}
          </div>
        ))}
      </div>

      <form
        className="ws-new"
        onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
          event.preventDefault();
          void createFolder();
        }}
      >
        <label className="field" htmlFor="ws-new-name">
          <span>New folder</span>
          <input
            id="ws-new-name"
            type="text"
            value={newName}
            maxLength={64}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setNewName(event.target.value);
              setMkdirError(null);
            }}
            placeholder="new-folder"
            disabled={creating}
          />
        </label>
        <button type="submit" className="button button--ghost button--small" disabled={creating} aria-busy={creating}>
          {creating ? "Creating…" : "Create folder"}
        </button>
      </form>
      {mkdirError !== null ? (
        <p className="error-line" role="alert">
          {mkdirError}
        </p>
      ) : null}
    </Dialog>
  );
}
