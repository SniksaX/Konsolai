import * as React from "react";
import { Dialog } from "./Dialog";

export interface RegenerateDialogProps {
  readonly filesChanged: number;
  readonly busy: boolean;
  /** R2: the two file choices and Cancel (no files were undone yet). */
  readonly onUndoAndRegenerate: () => void;
  readonly onKeepFilesAndRegenerate: () => void;
  readonly onCancel: () => void;
}

/**
 * RegenerateDialog asks what to do with the files the last answer changed
 * before the regenerate turn starts. Cancel only closes the dialog: no file
 * was undone and the page restores the old answer.
 */
export function RegenerateDialog({
  filesChanged,
  busy,
  onUndoAndRegenerate,
  onKeepFilesAndRegenerate,
  onCancel,
}: RegenerateDialogProps): React.ReactElement {
  const files = Number.isFinite(filesChanged) ? Math.max(0, Math.trunc(filesChanged)) : 0;
  return (
    <Dialog
      title="Regenerate the last answer"
      description={`The last answer changed ${files} file${files === 1 ? "" : "s"}.`}
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="button button--ghost" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
          <button type="button" className="button button--ghost" onClick={onKeepFilesAndRegenerate} disabled={busy}>
            Regenerate and keep the files
          </button>
          <button type="button" className="button button--primary" onClick={onUndoAndRegenerate} disabled={busy} aria-busy={busy}>
            {busy ? "Regenerating…" : "Undo them and regenerate"}
          </button>
        </>
      }
    >
      <p className="muted">
        Regenerating asks the model again from your last prompt; no new user message is added. Undo restores the files this
        answer changed before the new turn starts.
      </p>
    </Dialog>
  );
}
