// A few words at the lower edge that say that something is done. They go by themselves.
import * as React from "react";
import { createPortal } from "react-dom";

import { copyText } from "../clipboard";
import { Glyph } from "../glyphs";
import "../styles/menu.css";

interface Words {
  readonly text: string;
  readonly number: number;
  readonly undo: (() => void) | null;
}

const SHOWN_MS = 2600;
/** Longer, so that one can read it and reach the button. */
const UNDO_MS = 7000;
let show: ((text: string, undo: (() => void) | null) => void) | null = null;

/** toast says what is done, with an Undo when it can be taken back. Without a page nothing happens. */
export function toast(text: string, undo: (() => void) | null = null): void {
  show?.(text, undo);
}

/** copyOut copies a text from a menu, which has no button that could say it. */
export function copyOut(text: string): void {
  void copyText(text).then((done) => toast(done ? "Copied" : "Could not copy it"));
}

export function ToastHost(): React.ReactElement {
  const [words, setWords] = React.useState<Words | null>(null);
  React.useEffect(() => {
    const own = (text: string, undo: (() => void) | null): void => setWords((previous) => ({ text, undo, number: (previous?.number ?? 0) + 1 }));
    show = own;
    return () => {
      show = show === own ? null : show;
    };
  }, []);
  React.useEffect(() => {
    if (words === null) {
      return undefined;
    }
    const timer = window.setTimeout(() => setWords(null), words.undo === null ? SHOWN_MS : UNDO_MS);
    return () => window.clearTimeout(timer);
  }, [words?.number]);
  return createPortal(
    <div className="toast-place" role="status">
      {words !== null ? (
        <p key={words.number} className="toast">
          <Glyph name="ok" size={12} /> {words.text}
          {words.undo !== null ? (
            <button
              type="button"
              className="toast__undo"
              onClick={() => {
                words.undo?.();
                setWords(null);
              }}
            >
              Undo
            </button>
          ) : null}
        </p>
      ) : null}
    </div>,
    document.body,
  );
}
