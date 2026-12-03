import * as React from "react";
import { IconClose } from "../icons";
import { createDialogController } from "./dialogController.ts";
import type { DialogContainer, DialogFocusTarget } from "./dialogController.ts";

export interface DialogProps {
  readonly title: string;
  readonly description?: string;
  readonly children?: React.ReactNode;
  readonly footer?: React.ReactNode;
  readonly onClose: () => void;
}

/**
 * Dialog is the accessible modal used by the history confirmations and the
 * folder picker. It renders a labelled role=dialog with aria-modal, closes on
 * Esc and on the Close button, traps Tab inside, and restores focus to the
 * opener on unmount.
 *
 * WEB-28 Q8: the focus side effects are mounted once and read the close
 * callback through a ref, so a page re-render (with a fresh inline onClose) can
 * never restore/steal focus again — typing in the New folder field keeps its
 * caret. createDialogController owns the behaviour; this component only wires
 * the DOM seams and the window keydown listener.
 */
export function Dialog({ title, description, children, footer, onClose }: DialogProps): React.ReactElement {
  const container = React.useRef<HTMLDivElement | null>(null);
  const onCloseRef = React.useRef(onClose);
  onCloseRef.current = onClose;
  React.useEffect(() => {
    const controller = createDialogController({
      getContainer: (): DialogContainer | null => container.current as unknown as DialogContainer | null,
      getActive: (): DialogFocusTarget | null =>
        typeof document !== "undefined" ? (document.activeElement as unknown as DialogFocusTarget | null) : null,
      getOnClose: (): (() => void) => onCloseRef.current,
    });
    controller.mount();
    const onKeyDown = (event: KeyboardEvent): void => {
      controller.onKeyDown(event);
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.removeEventListener("keydown", onKeyDown, true);
      controller.unmount();
    };
    // Mount once per dialog: the close callback is read through onCloseRef.
  }, []);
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
