import * as React from "react";
import { IconClose } from "../icons";

const SHORTCUTS: readonly { readonly keys: string; readonly action: string }[] = [
  { keys: "⌘/Ctrl K", action: "Focus the session search" },
  { keys: "⌘/Ctrl N", action: "Start a new session" },
  { keys: "Enter", action: "Send the composer text" },
  { keys: "Shift+Enter", action: "Insert a newline" },
  { keys: "↑ / ↓", action: "Move through the slash palette" },
  { keys: "Tab or Enter", action: "Complete the selected slash command" },
  { keys: "Esc", action: "Close this overlay, the sidebar, or stop a turn" },
  { keys: "?", action: "Open this shortcut overlay" },
];

export function ShortcutsOverlay({ onClose }: { readonly onClose: () => void }): React.ReactElement {
  return (
    <div className="overlay" role="presentation" onClick={onClose}>
      <div
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="shortcuts-title"
        onClick={(event: React.MouseEvent<HTMLDivElement>) => {
          event.stopPropagation();
        }}
      >
        <header className="modal__header">
          <h2 id="shortcuts-title">Keyboard shortcuts</h2>
          <button type="button" className="icon-button" onClick={onClose} aria-label="Close shortcuts">
            <IconClose />
          </button>
        </header>
        <dl className="shortcut-grid">
          {SHORTCUTS.map((shortcut) => (
            <div key={shortcut.keys} className="shortcut-row">
              <dt>
                <kbd className="kbd">{shortcut.keys}</kbd>
              </dt>
              <dd>{shortcut.action}</dd>
            </div>
          ))}
        </dl>
        <p className="modal__hint muted">Press ? anywhere outside an input to reopen, Esc to close.</p>
      </div>
    </div>
  );
}
