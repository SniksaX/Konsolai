// The menu of a right click. Each row, message and file says what can be done with it;
// the same list stands behind its three dots.
import * as React from "react";
import { createPortal } from "react-dom";

import { MenuList } from "./Menu";
import type { MenuThing } from "./Menu";

export interface MenuAsk {
  /** What the menu is of, read out. */
  readonly label: string;
  readonly things: readonly MenuThing[];
  readonly onPick: (value: string) => void;
}

interface Shown extends MenuAsk {
  readonly x: number;
  readonly y: number;
  readonly number: number;
  readonly back: HTMLElement | null;
}

let show: ((ask: MenuAsk, x: number, y: number) => void) | null = null;

/**
 * leavesToBrowser is true where the menu of the browser knows more: in a field it
 * pastes and corrects, on marked text it copies, and a link or a picture has its own.
 * With Shift it always comes.
 */
export function leavesToBrowser(event: { readonly shiftKey: boolean; readonly target: EventTarget | null }, marked: Selection | null): boolean {
  const target = event.target instanceof Element ? event.target : null;
  if (event.shiftKey || target === null || target.closest("input, textarea, select, [contenteditable], a[href], img.picture-image") !== null) {
    return true;
  }
  return marked !== null && !marked.isCollapsed && marked.toString().trim().length > 0 && marked.containsNode(target, true);
}

/** openMenu shows the menu of a right click. The inner element wins over the one around it. */
export function openMenu(event: React.MouseEvent<HTMLElement>, ask: MenuAsk): void {
  if (show === null || event.defaultPrevented || ask.things.length === 0 || leavesToBrowser(event, window.getSelection())) {
    return;
  }
  event.preventDefault();
  // From the keyboard there is no pointer.
  const box = event.currentTarget.getBoundingClientRect();
  const none = event.clientX === 0 && event.clientY === 0;
  show(ask, none ? box.left + 16 : event.clientX, none ? box.top + box.height / 2 : event.clientY);
}

export function ContextMenuHost(): React.ReactElement | null {
  const [shown, setShown] = React.useState<Shown | null>(null);
  React.useEffect(() => {
    const own = (ask: MenuAsk, x: number, y: number): void =>
      setShown((previous) => ({ ...ask, x, y, number: (previous?.number ?? 0) + 1, back: document.activeElement instanceof HTMLElement ? document.activeElement : null }));
    show = own;
    return () => {
      show = show === own ? null : show;
    };
  }, []);
  if (shown === null) {
    return null;
  }
  const close = (): void => {
    shown.back?.focus({ preventScroll: true });
    setShown(null);
  };
  return createPortal(
    <MenuList
      key={shown.number}
      label={shown.label}
      plain
      value={null}
      choices={shown.things}
      onPick={shown.onPick}
      onClose={close}
      place={() => ({ left: shown.x, right: shown.x, top: shown.y, bottom: shown.y })}
      align="left"
    />,
    document.body,
  );
}
