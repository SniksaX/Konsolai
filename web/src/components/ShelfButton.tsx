// The small button at the right of the bar, and its list (shelf.ts). A click opens
// the thing beside the chat; closing it there takes nothing away.
import { FileCode, FileText, LayoutTemplate, PanelRight } from "lucide-react";
import * as React from "react";
import { createPortal } from "react-dom";

import type { Shelf, ShelfThing } from "../shelf";
import { openMenu } from "./ContextMenu";
import { MenuList } from "./Menu";
import { copyOut } from "./Toast";

const LABEL = "Pages and files of this conversation";

export function ShelfButton({ shelf, onOpen }: { readonly shelf: Shelf; readonly onOpen: (thing: ShelfThing) => void }): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const button = React.useRef<HTMLButtonElement | null>(null);
  const close = (): void => {
    button.current?.focus();
    setOpen(false);
  };
  const row = (thing: ShelfThing, made: boolean): React.ReactElement => {
    const Icon = thing.kind === "page" ? LayoutTemplate : made ? FileText : FileCode;
    return (
      <button
        key={thing.kind === "page" ? `page ${thing.member}` : `${thing.file.project ?? ""} ${thing.file.path}`}
        type="button"
        role="menuitem"
        tabIndex={-1}
        className="menu__item menu__item--plain"
        onClick={() => {
          close();
          onOpen(thing);
        }}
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
      <button ref={button} type="button" className="icon-button" aria-haspopup="menu" aria-expanded={open} aria-label={LABEL} title={LABEL} onClick={() => setOpen(true)}>
        <PanelRight size={17} strokeWidth={1.7} aria-hidden="true" />
      </button>
      {open
        ? createPortal(
            <MenuList label={LABEL} plain value={null} choices={[]} onPick={() => undefined} onClose={close} place={() => button.current?.getBoundingClientRect() ?? null} align="right">
              {shelf.made.length + shelf.opened.length === 0 ? <p className="menu__title menu__title--none">Nothing here yet. Pages and documents that are made here, and files that you open, stand in this list.</p> : null}
              {shelf.made.length > 0 ? <p className="menu__title">Made here</p> : null}
              {shelf.made.map((thing) => row(thing, true))}
              {shelf.opened.length > 0 ? <p className="menu__title">Opened by you</p> : null}
              {shelf.opened.map((thing) => row(thing, false))}
            </MenuList>,
            document.body,
          )
        : null}
    </>
  );
}
