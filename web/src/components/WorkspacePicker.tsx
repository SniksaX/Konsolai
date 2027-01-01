import * as React from "react";
import type { FsEntry, FsListResponse } from "../types";
import {
  cleanPickerPath,
  fsWorkspaceRefusalText,
  listingKeys,
  mkdirErrorText,
  pickerCrumbs,
  pickerKeyReducer,
  pickerPanes,
  pickerSlideDirection,
  readFsListing,
  readFsWorkspace,
  validateFolderName,
} from "../workspace";
import type { PickerSlide } from "../workspace";
import { cx } from "../format";
import { Dialog } from "./Dialog";
import { IconChevron, IconFolder, IconRefresh } from "../icons";
import "../styles/picker.css";

/** What the folder is for. */
const FOR = {
  session: "A new session starts in the folder that you open here.",
  team: "The team works in the folder that you open here.",
  project: "The project gets the folder that you open here.",
} as const;

export interface WorkspacePickerProps {
  /** Who asks for the folder; a new session when it is missing. */
  readonly asks?: keyof typeof FOR;
  /** Absolute directory the picker starts in (the dialog lists HOME by default). */
  readonly initialPath?: string;
  /** Test seam: pre-rendered list used before the first client load. */
  readonly initialHome?: string;
  readonly initialEntries?: readonly FsEntry[];
  /** Legacy N-column seed: only its last path seeds the initial selection. */
  readonly initialColumns?: readonly string[];
  /** Test seam: pre-rendered parent folder so SSR can assert both panes. */
  readonly initialParentEntries?: readonly FsEntry[];
  /** Test seam: an already-shown server refusal keeps the dialog open. */
  readonly initialRefusal?: string | null;
  readonly fsList: (query?: { readonly path?: string; readonly hidden?: boolean }) => Promise<unknown>;
  readonly fsMkdir: (request: { readonly path: string; readonly name: string }) => Promise<unknown>;
  /** WEB-24 F3: server-side safe-to-open check; absent on older servers. */
  readonly fsWorkspace?: (path: string) => Promise<unknown>;
  readonly onCancel: () => void;
  readonly onOpen: (path: string) => void;
}

const EMPTY_ENTRIES: readonly FsEntry[] = [];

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
 * WorkspacePicker is the "Choose a folder" dialog. It shows exactly
 * two panes: the left lists the folder containing the selection (highlighted)
 * and the right lists the selected folder's subfolders. Selecting a folder
 * anywhere slides the panes one step and re-centres the breadcrumb; the root,
 * Home and every segment are clickable crumbs. Keyboard: arrows move/descend/
 * ascend, Enter opens the selected folder as the workspace. A server refusal
 * (WEB-24 F3 /api/fs/workspace) keeps the dialog open with its plain reason.
 */
export function WorkspacePicker({
  asks = "session",
  initialPath = "",
  initialHome,
  initialEntries,
  initialColumns,
  initialParentEntries,
  initialRefusal = null,
  fsList,
  fsMkdir,
  fsWorkspace,
  onCancel,
  onOpen,
}: WorkspacePickerProps): React.ReactElement {
  const loadedFirst = initialEntries !== undefined;
  const initialSelected = React.useMemo((): string => {
    const fromPath = initialPath.trim();
    if (fromPath.length > 0) {
      return fromPath;
    }
    const last = initialColumns?.[initialColumns.length - 1];
    return (last ?? "").trim();
  }, [initialPath, initialColumns]);
  const seedPanes = React.useMemo((): { readonly left: string; readonly right: string } => {
    const seeded = initialSelected.length > 0 ? initialSelected : (initialHome ?? "");
    return pickerPanes(seeded);
  }, [initialSelected, initialHome]);

  const [home, setHome] = React.useState<string>(initialHome ?? "");
  const [selected, setSelected] = React.useState<string>(initialSelected);
  const [active, setActive] = React.useState<string>("");
  const [entries, setEntries] = React.useState<Readonly<Record<string, readonly FsEntry[]>>>(() => {
    const seeded: Record<string, readonly FsEntry[]> = {};
    if (initialEntries !== undefined) {
      seeded[seedPanes.right] = initialEntries;
    }
    if (initialParentEntries !== undefined) {
      seeded[seedPanes.left] = initialParentEntries;
    }
    return seeded;
  });
  const [truncated, setTruncated] = React.useState<Readonly<Record<string, boolean>>>({});
  const [hidden, setHidden] = React.useState(false);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(initialRefusal);
  const [newName, setNewName] = React.useState("");
  const [creating, setCreating] = React.useState(false);
  const [mkdirError, setMkdirError] = React.useState<string | null>(null);
  const [opening, setOpening] = React.useState(false);
  const [slide, setSlide] = React.useState<PickerSlide>("none");

  const current = selected.length > 0 ? cleanPickerPath(selected) : home.length > 0 ? cleanPickerPath(home) : "";
  const panes = pickerPanes(current.length > 0 ? current : "/");
  const rightEntries = entries[panes.right] ?? EMPTY_ENTRIES;
  const leftEntries = entries[panes.left] ?? EMPTY_ENTRIES;
  const rootSelected = panes.right === "/" && panes.left === "/";

  const currentRef = React.useRef(current);
  currentRef.current = current;
  const hiddenRef = React.useRef(hidden);
  hiddenRef.current = hidden;
  const slideTimer = React.useRef<number | null>(null);
  React.useEffect(() => {
    return () => {
      if (slideTimer.current !== null) {
        window.clearTimeout(slideTimer.current);
      }
    };
  }, []);

  const flashSlide = (direction: PickerSlide): void => {
    if (direction === "none") {
      return;
    }
    setSlide(direction);
    if (slideTimer.current !== null) {
      window.clearTimeout(slideTimer.current);
    }
    slideTimer.current = window.setTimeout(() => setSlide("none"), 240);
  };

  const loadPath = React.useCallback(
    async (requestedPath: string, withHidden: boolean): Promise<FsListResponse | null> => {
      try {
        const raw = await fsList({ path: requestedPath, hidden: withHidden });
        const listing = readFsListing(raw);
        if (listing === null) {
          setError("The listing could not be read.");
          return null;
        }
        // Q16: the pane reads the requested path (possibly a symlink name or a
        // trailing-slash form) while the server echoes the resolved path; store
        // the listing under both keys so the pane always finds it.
        const keys = listingKeys(requestedPath, listing.path);
        const truncatedFlag = listing.truncated === true;
        setEntries((previous) => ({
          ...previous,
          [keys.requestedKey]: listing.entries,
          [keys.resolvedKey]: listing.entries,
        }));
        setTruncated((previous) => ({
          ...previous,
          [keys.requestedKey]: truncatedFlag,
          [keys.resolvedKey]: truncatedFlag,
        }));
        return listing;
      } catch (loadError) {
        setError(fsErrorText(loadError));
        return null;
      }
    },
    [fsList],
  );

  const loadPanes = React.useCallback(
    async (path: string, withHidden: boolean): Promise<void> => {
      const target = pickerPanes(path);
      setLoading(true);
      setError(null);
      try {
        await Promise.all([
          loadPath(target.right, withHidden),
          target.left === target.right ? Promise.resolve(null) : loadPath(target.left, withHidden),
        ]);
      } finally {
        setLoading(false);
      }
    },
    [loadPath],
  );

  // First load: HOME by default, or the requested initial folder. The parent
  // pane is loaded too so the left pane is never empty on a fresh open.
  React.useEffect(() => {
    if (loadedFirst) {
      return;
    }
    let cancelled = false;
    void (async (): Promise<void> => {
      setLoading(true);
      setError(null);
      try {
        const raw = await fsList(initialPath.length > 0 ? { path: initialPath } : { hidden: false });
        const listing = readFsListing(raw);
        if (listing === null) {
          if (!cancelled) {
            setError("The listing could not be read.");
          }
          return;
        }
        if (cancelled) {
          return;
        }
        const loadedPath = cleanPickerPath(listing.path);
        if (home.length === 0 && initialPath.length === 0) {
          setHome(loadedPath);
        }
        setSelected(loadedPath);
        const keys =
          initialPath.length > 0
            ? listingKeys(initialPath, listing.path)
            : { requestedKey: loadedPath, resolvedKey: loadedPath };
        const truncatedFlag = listing.truncated === true;
        setEntries((previous) => ({
          ...previous,
          [keys.requestedKey]: listing.entries,
          [keys.resolvedKey]: listing.entries,
        }));
        setTruncated((previous) => ({
          ...previous,
          [keys.requestedKey]: truncatedFlag,
          [keys.resolvedKey]: truncatedFlag,
        }));
        const parent = pickerPanes(loadedPath).left;
        if (parent !== loadedPath) {
          await loadPath(parent, false);
        }
      } catch (loadError) {
        if (!cancelled) {
          setError(fsErrorText(loadError));
        }
      } finally {
        if (!cancelled) {
          setLoading(false);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
    // The initial load runs once per mount, exactly like the old picker.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const applySelection = React.useCallback(
    (path: string, explicitDirection?: PickerSlide): void => {
      const target = cleanPickerPath(path);
      const from = currentRef.current.length > 0 ? currentRef.current : "/";
      const direction = explicitDirection ?? pickerSlideDirection(from, target);
      flashSlide(direction);
      setSelected(target);
      setActive("");
      void loadPanes(target, hiddenRef.current);
    },
    [loadPanes],
  );

  const selectFolder = (path: string): void => {
    applySelection(path);
  };

  const toggleHidden = (): void => {
    const next = !hidden;
    setHidden(next);
    hiddenRef.current = next;
    void loadPanes(current, next);
  };

  const refresh = (): void => {
    void loadPanes(current, hiddenRef.current);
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
          ? (created as { path: string }).path
          : "";
      setNewName("");
      if (createdPath.length > 0) {
        applySelection(createdPath, "left");
      } else {
        void loadPanes(current, hiddenRef.current);
      }
    } catch (createError) {
      const status =
        typeof createError === "object" && createError !== null
          ? Number((createError as { status?: unknown }).status ?? 0)
          : 0;
      const message = createError instanceof Error ? createError.message : "";
      setMkdirError(mkdirErrorText(status, message));
    } finally {
      setCreating(false);
    }
  };

  const openPath = async (path: string): Promise<void> => {
    const target = cleanPickerPath(path);
    if (target.length === 0) {
      return;
    }
    setError(null);
    if (fsWorkspace === undefined) {
      onOpen(target);
      return;
    }
    setOpening(true);
    try {
      const raw = await fsWorkspace(target);
      const checked = readFsWorkspace(raw);
      if (checked !== null && checked.allowed === false) {
        setError("This folder cannot be opened as a workspace.");
        return;
      }
      onOpen(checked !== null && checked.path.length > 0 ? cleanPickerPath(checked.path) : target);
    } catch (openError) {
      // WEB-24 F3: keep the dialog open and show the server's plain reason.
      setError(fsWorkspaceRefusalText(openError));
    } finally {
      setOpening(false);
    }
  };

  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    const target = event.target as HTMLElement | null;
    if (target !== null && (target.tagName === "INPUT" || target.tagName === "TEXTAREA")) {
      return;
    }
    const result = pickerKeyReducer({ selected: panes.right, active }, event.key, rightEntries);
    if (result.focus.active !== active) {
      setActive(result.focus.active);
    }
    if (result.action === "none") {
      return;
    }
    event.preventDefault();
    if (result.action === "open") {
      void openPath(result.focus.selected);
      return;
    }
    applySelection(result.focus.selected, result.action === "slide-left" ? "left" : "right");
  };

  const renderEntries = (list: readonly FsEntry[], side: "left" | "right"): React.ReactNode => {
    if (list.length === 0) {
      return <p className="muted ws-pane__empty">{side === "right" ? "No subfolders" : "No folders."}</p>;
    }
    return list.map((entry) => {
      const selectedEntry = entry.path === panes.right;
      const activeEntry = side === "right" && entry.path === active;
      return (
        <button
          key={entry.path}
          type="button"
          className={cx("ws-entry", selectedEntry && "ws-entry--selected", activeEntry && "ws-entry--active")}
          data-side={side}
          data-path={entry.path}
          aria-label={entry.name}
          aria-current={selectedEntry ? "true" : undefined}
          onClick={() => {
            selectFolder(entry.path);
          }}
        >
          <IconFolder />
          <span className="ws-entry__name">{entry.name}</span>
          {side === "left" ? <IconChevron className="chevron" /> : null}
        </button>
      );
    });
  };

  const crumbs = pickerCrumbs(current.length > 0 ? current : home, home);
  const anyTruncated = truncated[panes.left] === true || truncated[panes.right] === true;
  return (
    <Dialog
      title="Choose a folder"
      description={FOR[asks]}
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
              void openPath(current);
            }}
            disabled={current.length === 0 || opening}
          >
            {opening ? "Checking…" : "Open"}
          </button>
        </>
      }
    >
      <div className="ws-picker ws-picker--fit" data-selected={panes.right}>
        <nav className="ws-breadcrumb" aria-label="Folder breadcrumb">
          {crumbs.map((crumb, index) => (
            <React.Fragment key={`${crumb.path}-${index}`}>
              {index > 0 ? <IconChevron className="chevron" /> : null}
              <button
                type="button"
                className={cx("ws-breadcrumb__crumb", index === crumbs.length - 1 && "ws-breadcrumb__crumb--current")}
                data-crumb-path={crumb.path}
                onClick={() => {
                  selectFolder(crumb.path);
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
          <button type="button" className="button button--ghost button--small" onClick={refresh}>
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

        <div
          className={cx(
            "ws-miller",
            "ws-miller--two",
            slide === "left" && "ws-miller--slide-left",
            slide === "right" && "ws-miller--slide-right",
          )}
          role="group"
          aria-label="Folders"
          onKeyDown={onKeyDown}
        >
          <section
            className="ws-column ws-pane ws-pane--left"
            data-pane="left"
            aria-label={`Folders in ${panes.left}`}
          >
            <header className={cx("ws-pane__head", rootSelected && "ws-pane__head--current")}>
              <IconFolder />
              <span className="ws-pane__path">{panes.left}</span>
            </header>
            <div className="ws-pane__list" role="list">
              {rootSelected ? (
                <button
                  type="button"
                  className="ws-entry ws-entry--selected"
                  data-side="left"
                  data-path="/"
                  aria-label="/"
                  aria-current="true"
                  onClick={() => {
                    selectFolder("/");
                  }}
                >
                  <IconFolder />
                  <span className="ws-entry__name">/</span>
                </button>
              ) : (
                renderEntries(leftEntries, "left")
              )}
            </div>
          </section>
          <section
            className="ws-column ws-pane ws-pane--right"
            data-pane="right"
            aria-label={`Subfolders in ${panes.right}`}
          >
            <header className="ws-pane__head">
              <IconFolder />
              <span className="ws-pane__path">{panes.right}</span>
            </header>
            <div className="ws-pane__list" role="list">
              {renderEntries(rightEntries, "right")}
            </div>
          </section>
        </div>

        {anyTruncated ? <p className="ws-picker__note">Showing the first 1000 folders.</p> : null}

        <form
          className="ws-new"
          data-mkdir-parent={current}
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
      </div>
    </Dialog>
  );
}
