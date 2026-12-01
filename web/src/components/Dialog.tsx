import * as React from "react";
import { dialogKeyAction, FOCUSABLE_SELECTOR, tabIndex } from "../focus";
import { IconClose } from "../icons";

export interface DialogProps {
  readonly title: string;
  readonly description?: string;
  readonly children?: React.ReactNode;
  readonly footer?: React.ReactNode;
  readonly onClose: () => void;
}

/**
 * Dialog is the accessible modal used by the history confirmations. It renders
 * a labelled role=dialog with aria-modal, closes on Esc and on the Close
 * button, traps Tab inside, and restores focus to the opener on unmount.
 */
export function Dialog({ title, description, children, footer, onClose }: DialogProps): React.ReactElement {
  const container = React.useRef<HTMLDivElement | null>(null);
  const returnFocus = React.useRef<{ focus?: () => void } | null>(null);
  React.useEffect(() => {
    returnFocus.current = (typeof document !== "undefined" ? document.activeElement : null) as { focus?: () => void } | null;
    const node = container.current;
    const first = node?.querySelector<HTMLElement>(FOCUSABLE_SELECTOR);
    first?.focus?.();
    const onKeyDown = (event: KeyboardEvent): void => {
      const action = dialogKeyAction(event.key);
      if (action === "close") {
        event.preventDefault();
        event.stopPropagation();
        onClose();
        return;
      }
      if (action !== "tab") {
        return;
      }
      const elements = Array.from(node?.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR) ?? []);
      if (elements.length === 0) {
        event.preventDefault();
        return;
      }
      const active = (typeof document !== "undefined" ? document.activeElement : null) as HTMLElement | null;
      const current = active === null ? -1 : elements.indexOf(active);
      const target = tabIndex(current < 0 ? 0 : current, elements.length, event.shiftKey);
      event.preventDefault();
      elements[target]?.focus?.();
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.removeEventListener("keydown", onKeyDown, true);
      returnFocus.current?.focus?.();
    };
  }, [onClose]);
  return (
    <div
      className="overlay"
      role="presentation"
      onClick={onClose}
    >
      <div
        className="modal dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="dialog-title"
        aria-describedby={description !== undefined && description.length > 0 ? "dialog-description" : undefined}
        ref={container}
        onClick={(event: React.MouseEvent<HTMLDivElement>) => {
          event.stopPropagation();
        }}
      >
        <header className="modal__header">
          <h2 id="dialog-title">{title}</h2>
          <button type="button" className="icon-button" onClick={onClose} aria-label="Close dialog">
            <IconClose />
          </button>
        </header>
        {description !== undefined && description.length > 0 ? (
          <p id="dialog-description" className="dialog__description">
            {description}
          </p>
        ) : null}
        <div className="dialog__body">{children}</div>
        {footer !== undefined ? <footer className="dialog__footer">{footer}</footer> : null}
      </div>
    </div>
  );
}
