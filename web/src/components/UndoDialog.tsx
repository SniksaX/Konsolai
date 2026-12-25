import * as React from "react";
import { UNDO_START, asksFirst, undoAgreed, undoErrorText, undoReducer } from "../undo";
import type { UndoAnswer, UndoState } from "../undo";
import { countOf } from "../review";
import { Glyph } from "../glyphs";
import { Dialog } from "./Dialog";
import "../styles/changes.css";

export interface UndoDialogProps {
  /** The folder name of the project, or "". */
  readonly projectName: string;
  /** Calls the server; without a list it asks about files that changed since. */
  readonly onUndo: (restoreChanged?: readonly string[]) => Promise<UndoAnswer>;
  readonly onClose: () => void;
  /** The undo is over. The dialog stays open to show the result until onClose. */
  readonly onDone: (answer: UndoAnswer) => void;
  /** What an undo does not take back, when the page knows it before the answer. */
  readonly notCovered?: string;
  readonly initial?: UndoState;
}

export function sentence(text: string): string {
  const trimmed = text.trim();
  return trimmed.length === 0 ? "" : `${trimmed[0]!.toUpperCase()}${trimmed.slice(1)}${/[.!?]$/.test(trimmed) ? "" : "."}`;
}

interface PathLine {
  readonly path: string;
  readonly more: string;
}

function Paths({ title, paths }: { readonly title: string; readonly paths: readonly PathLine[] }): React.ReactElement | null {
  return paths.length === 0 ? null : (
    <section className="undo-list">
      <h3>{title}</h3>
      <ul>
        {paths.map((entry) => (
          <li key={entry.path}>
            <code>{entry.path}</code>
            {entry.more.length > 0 ? <span>{entry.more}</span> : null}
          </li>
        ))}
      </ul>
    </section>
  );
}

function resultTitle(answer: UndoAnswer): string {
  if (answer.nothing) {
    return "Nothing to undo";
  }
  return !answer.undone ? "Nothing was undone" : answer.skipped.length > 0 ? "Partly undone" : "Undone";
}

function resultText(answer: UndoAnswer, project: string): string {
  if (answer.nothing) {
    return "The last turn has no file change that can be taken back.";
  }
  if (answer.skipped.length > 0) {
    const left = `${countOf(answer.skipped.length, "path was", "paths were")} left alone.`;
    return answer.undone ? `${left} The other changes are taken back.` : left;
  }
  return answer.undone ? `Every file that the last turn changed in ${project} is as it was before.` : "No file was changed.";
}

function Result({ answer, project }: { readonly answer: UndoAnswer; readonly project: string }): React.ReactElement {
  const plain = (path: string): PathLine => ({ path, more: "" });
  return (
    <>
      <p className="undo-lead">
        <Glyph name={answer.skipped.length > 0 ? "warn" : answer.undone ? "ok" : "dot"} />
        <span>{resultText(answer, project)}</span>
      </p>
      <Paths title="Left alone" paths={answer.skipped.map((item) => ({ path: item.path, more: item.reason }))} />
      <Paths title="Back to the version before" paths={answer.restored.map(plain)} />
      <Paths title="Removed" paths={answer.removed.map((item) => ({ path: item.path, more: item.files > 0 ? `folder with ${countOf(item.files, "file", "files")}` : "" }))} />
      <Paths title="Needed no undo" paths={answer.already.map(plain)} />
    </>
  );
}

/**
 * UndoDialog takes the file changes of the last turn back. It asks first, then
 * asks again about files that changed since, and at the end says what became of
 * each path.
 */
export function UndoDialog({ projectName, onUndo, onClose, onDone, notCovered = "", initial = UNDO_START }: UndoDialogProps): React.ReactElement {
  const [state, setState] = React.useState<UndoState>(initial);
  const { step, busy, error, answer, picked } = state;
  const project = projectName.trim().length > 0 ? projectName.trim() : "your project";
  const covered = sentence(answer !== null && answer.notCovered.length > 0 ? answer.notCovered : notCovered);

  const run = (): void => {
    if (busy) {
      return;
    }
    const agreed = undoAgreed(state);
    setState((previous) => undoReducer(previous, { type: "send" }));
    onUndo(agreed).then(
      (got) => {
        setState((previous) => undoReducer(previous, { type: "answer", answer: got }));
        // A dialog that was closed meanwhile still has to tell the page.
        if (!asksFirst(got)) {
          onDone(got);
        }
      },
      (failure: unknown) => {
        setState((previous) => undoReducer(previous, { type: "fail", error: undoErrorText(failure) }));
      },
    );
  };

  // The button that was pressed goes away with its step, and the focus goes to the new text.
  const body = React.useRef<HTMLDivElement>(null);
  const shown = React.useRef(step);
  React.useEffect(() => {
    if (shown.current !== step) {
      shown.current = step;
      body.current?.focus();
    }
  }, [step]);

  const title = step === "ask" ? "Undo all of it?" : step === "changed" ? "Some files changed since" : answer !== null ? resultTitle(answer) : "Undo";
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        step === "done" ? (
          <button type="button" className="button button--primary" onClick={onClose}>
            Close
          </button>
        ) : (
          <>
            <button type="button" className="button button--ghost" onClick={onClose}>
              {busy ? "Close" : "Cancel"}
            </button>
            <button type="button" className="button button--primary" disabled={busy} aria-busy={busy} onClick={run}>
              {busy ? "Undoing…" : step === "ask" ? "Undo all of it" : picked.length > 0 ? "Undo these too" : "Undo the rest"}
            </button>
          </>
        )
      }
    >
      <div className="undo" ref={body} tabIndex={-1} role="group" aria-label={title}>
        {step === "ask" ? (
          <>
            <p>
              This takes back what the last turn changed in {project}. Changed and deleted files go back to the version before, and new
              files and folders are removed, with the packages in them.
            </p>
            <p className="undo-note">If something changed since, nothing is written before you are asked about it.</p>
          </>
        ) : null}
        {step === "changed" && answer !== null ? (
          <>
            <p>Nothing is undone yet. Something else changed these after the turn. Check those that the undo may overwrite; the others are left alone.</p>
            <ul className="undo-changed">
              {answer.changed.map((item) => (
                <li key={item.path}>
                  <label>
                    <input
                      type="checkbox"
                      checked={picked.includes(item.path)}
                      disabled={busy}
                      onChange={() => {
                        setState((previous) => undoReducer(previous, { type: "pick", path: item.path }));
                      }}
                    />
                    <span>
                      <code>{item.path}</code>
                      <span>{item.folder ? "The folder and everything in it is deleted." : "Your later changes to this file are lost."}</span>
                    </span>
                  </label>
                </li>
              ))}
            </ul>
          </>
        ) : null}
        {step === "done" && answer !== null ? <Result answer={answer} project={project} /> : null}
        {error.length > 0 ? (
          <p className="error-line" role="alert">
            {error}
          </p>
        ) : null}
        {covered.length > 0 ? <p className="undo-note">{covered}</p> : null}
      </div>
    </Dialog>
  );
}
