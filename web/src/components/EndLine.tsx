import * as React from "react";
import { cx } from "../format";
import { Glyph } from "../glyphs";
import type { TurnEnd } from "../turnEnd";
import "../styles/steps.css";

export interface EndLineProps {
  readonly end: TurnEnd;
  /** What an undo in this page did not take back. */
  readonly undoNote?: string | undefined;
  readonly onUndo?: (() => void) | undefined;
  readonly onCommit?: (() => void) | undefined;
  /** Asks to start the app that the turn built. */
  readonly onStart?: (() => void) | undefined;
  /** Opens the question about the work that was not kept again. */
  readonly onBringBack?: (() => void) | undefined;
  /** Why the work could not come back, in the words of the server. */
  readonly bringError?: string | undefined;
}

/**
 * EndLine says what became of the files of a turn, with what can be done now.
 * The chat shows it under the answer and Changes in the place of the question.
 */
export function EndLine({ end, undoNote = "", onUndo, onCommit, onStart, onBringBack, bringError = "" }: EndLineProps): React.ReactElement {
  return (
    <div className={cx("turn-end", `turn-end--${end.kind}`)}>
      <Glyph name={end.kind === "kept" ? "ok" : end.kind === "changed" || end.kind === "ready" ? "dot" : "bad"} />
      <p className="turn-end__text" role="status">
        {end.text}
      </p>
      {end.undo && onUndo !== undefined ? (
        <button type="button" className="button button--ghost" onClick={onUndo}>
          Undo
        </button>
      ) : null}
      {end.start !== undefined && onStart !== undefined ? (
        <button type="button" className="button button--ghost" title={end.start.command} onClick={onStart}>
          Start it
        </button>
      ) : null}
      {end.commit && onCommit !== undefined ? (
        <button type="button" className="button" onClick={onCommit}>
          Commit
        </button>
      ) : null}
      {end.bring === true && onBringBack !== undefined ? (
        <button type="button" className="button button--ghost" onClick={onBringBack}>
          Bring it back
        </button>
      ) : null}
      {bringError.length > 0 ? (
        <p className="turn-end__note" role="alert">
          {bringError}
        </p>
      ) : null}
      {undoNote.length > 0 ? <p className="turn-end__note">{undoNote}</p> : null}
    </div>
  );
}
