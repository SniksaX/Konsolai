// The list of what was made in a conversation and what the user opened (shelf.ts):
// behind a small button, or in place of a tab while none is open. A click opens the
// thing beside the chat.
import { FileCode, FileText, LayoutTemplate } from "lucide-react";
import type { Copy } from "lucide-react";
import * as React from "react";
import { createPortal } from "react-dom";

import type { Shelf, ShelfThing } from "../shelf";
import { openMenu } from "./ContextMenu";
import { MenuList } from "./Menu";
import { copyOut } from "./Toast";

const LABEL = "Pages and files of this conversation";
const NOTHING = "Nothing here yet. Pages and documents that are made here, and files that you open, stand in this list.";

interface RowsProps {
  readonly shelf: Shelf;
  readonly inMenu: boolean;
  readonly onOpen: (thing: ShelfThing) => void;
}

function ShelfRows({ shelf, inMenu, onOpen }: RowsProps): React.ReactElement {
  const row = (thing: ShelfThing, made: boolean): React.ReactElement => {
    const Icon = thing.kind === "page" ? LayoutTemplate : made ? FileText : FileCode;
    return (
      <button
        key={thing.kind === "page" ? `page ${thing.member}` : `${thing.file.project ?? ""} ${thing.file.path}`}
        type="button"
        className="menu__item menu__item--plain"
        {...(inMenu ? { role: "menuitem", tabIndex: -1 } : {})}
        onClick={() => onOpen(thing)}
        onContextMenu={(event: React.MouseEvent<HTMLElement>) => {
          if (thing.kind === "file") {
            openMenu(event, { label: `Menu of ${thing.name}`, things: [{ value: "path", name: "Copy the path" }], onPick: () => copyOut(thing.file.path) });
          }
        }}
      >
        <Icon className="menu__icon" size={15} strokeWidth={1.7} aria-hidden="true" />
        <span className="menu__words">
          <span className="menu__name">{thing.name}</span> {thing.note.length > 0 ? <span className="menu__note">{thing.note}</span> : null}
        </span>
      </button>
    );
  };
  return (
    <>
      {shelf.made.length + shelf.opened.length === 0 ? <p className="menu__title menu__title--none">{NOTHING}</p> : null}
      {shelf.made.length > 0 ? <p className="menu__title">Made here</p> : null}
      {shelf.made.map((thing) => row(thing, true))}
      {shelf.opened.length > 0 ? <p className="menu__title">Opened by you</p> : null}
      {shelf.opened.map((thing) => row(thing, false))}
    </>
  );
}

/** ShelfPanel is the list in place of a tab. */
export function ShelfPanel({ shelf, onOpen }: Pick<RowsProps, "shelf" | "onOpen">): React.ReactElement {
  return (
    <aside className="right-panel side-list" aria-label={LABEL}>
      <ShelfRows shelf={shelf} inMenu={false} onOpen={onOpen} />
    </aside>
  );
}

export function ShelfButton({ shelf, Icon, label = LABEL, onOpen }: Pick<RowsProps, "shelf" | "onOpen"> & { readonly Icon: typeof Copy; readonly label?: string }): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const button = React.useRef<HTMLButtonElement | null>(null);
  const close = (): void => {
    button.current?.focus();
    setOpen(false);
  };
  return (
    <>
      <button ref={button} type="button" className="icon-button" aria-haspopup="menu" aria-expanded={open} aria-label={label} title={label} onClick={() => setOpen(true)}>
        <Icon size={17} strokeWidth={1.7} aria-hidden="true" />
      </button>
      {open
        ? createPortal(
            <MenuList label={LABEL} plain value={null} choices={[]} onPick={() => undefined} onClose={close} place={() => button.current?.getBoundingClientRect() ?? null} align="right">
              <ShelfRows
                shelf={shelf}
                inMenu
                onOpen={(thing) => {
                  close();
                  onOpen(thing);
                }}
              />
            </MenuList>,
            document.body,
          )
        : null}
    </>
  );
}
