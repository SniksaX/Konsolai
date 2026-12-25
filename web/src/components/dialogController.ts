// WEB-28 Q8: the focus controller of one modal Dialog.
//
// The page re-renders once a second while a turn runs, and its callers pass
// inline callbacks, so the Dialog must not re-run its focus side effects when
// the onClose prop identity changes: it mounts once, moves focus once, reads the
// latest close callback when the user presses Esc, and restores the opener once
// on unmount.
//
// Everything is driven through small getter seams instead of the DOM types so
// node:test can drive the controller with fake focus targets.

import { dialogKeyAction, FOCUSABLE_SELECTOR, tabIndex } from "../focus.ts";

/** A focusable element: the only DOM capability the controller needs. */
export interface DialogFocusTarget {
  focus?: () => void;
}

/** The modal container: the two DOM queries the focus trap needs. */
export interface DialogContainer {
  querySelector(selector: string): DialogFocusTarget | null;
  querySelectorAll(selector: string): ArrayLike<DialogFocusTarget>;
}

/** One keydown input; a DOM KeyboardEvent satisfies this shape. */
export interface DialogKeyEvent {
  readonly key: string;
  readonly shiftKey?: boolean;
  preventDefault: () => void;
  stopPropagation?: () => void;
}

/** The getter seams: every value is read at the moment it is needed. */
export interface DialogControllerDeps {
  /** The dialog container, or null before/after it exists. */
  readonly getContainer: () => DialogContainer | null;
  /** The element focused right now (document.activeElement in the page). */
  readonly getActive: () => DialogFocusTarget | null;
  /** The latest close callback; read on each close, never captured at mount. */
  readonly getOnClose: () => () => void;
}

export interface DialogController {
  /** Focus the first control and remember the opener. Idempotent. */
  readonly mount: () => void;
  /** Restore the opener's focus. Idempotent. */
  readonly unmount: () => void;
  /** The window keydown handler: Esc closes, Tab wraps inside the dialog. */
  readonly onKeyDown: (event: DialogKeyEvent) => void;
}

/**
 * createDialogController builds the pure controller for one mounted dialog.
 * Mount focuses once (a second mount call, as a re-render would do, is a no-op),
 * unmount restores the opener once, Escape calls the close callback that is
 * current at that moment, and Tab wraps forward/backward through the dialog's
 * focusable controls.
 */
export function createDialogController(deps: DialogControllerDeps): DialogController {
  let mounted = false;
  let opener: DialogFocusTarget | null = null;
  const focus = (target: DialogFocusTarget | null): void => {
    target?.focus?.();
  };
  const focusables = (): readonly DialogFocusTarget[] =>
    // The page returns a NodeList, which has no indexOf.
    Array.from(deps.getContainer()?.querySelectorAll(FOCUSABLE_SELECTOR) ?? []);
  return {
    mount: (): void => {
      if (mounted) {
        return;
      }
      mounted = true;
      opener = deps.getActive();
      focus(deps.getContainer()?.querySelector(FOCUSABLE_SELECTOR) ?? null);
    },
    unmount: (): void => {
      if (!mounted) {
        return;
      }
      mounted = false;
      const previous = opener;
      opener = null;
      focus(previous);
    },
    onKeyDown: (event: DialogKeyEvent): void => {
      const action = dialogKeyAction(event.key);
      if (action === "close") {
        event.preventDefault();
        event.stopPropagation?.();
        deps.getOnClose()();
        return;
      }
      if (action !== "tab") {
        return;
      }
      const elements = focusables();
      if (elements.length === 0) {
        event.preventDefault();
        return;
      }
      event.preventDefault();
      const active = deps.getActive();
      const current = active === null ? -1 : elements.indexOf(active);
      const target = elements[tabIndex(current < 0 ? 0 : current, elements.length, event.shiftKey === true)];
      focus(target ?? null);
    },
  };
}
