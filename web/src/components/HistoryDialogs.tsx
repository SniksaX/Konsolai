import * as React from "react";
import type { ClearMetadata, ClearScope } from "../types";
import { Dialog } from "./Dialog";

export interface DeleteSessionDialogProps {
  readonly sessionTitle: string;
  readonly busy: boolean;
  readonly onConfirm: () => void;
  readonly onCancel: () => void;
}

/** DeleteSessionDialog is the destructive confirmation for one session. */
export function DeleteSessionDialog({
  sessionTitle,
  busy,
  onConfirm,
  onCancel,
}: DeleteSessionDialogProps): React.ReactElement {
  const title = sessionTitle.trim().length > 0 ? sessionTitle.trim() : "this session";
  return (
    <Dialog
      title="Delete session"
      description={`“${title}” and its messages, actions, file changes and turn statistics will be deleted. Remembered facts are kept.`}
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="button button--ghost" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
          <button type="button" className="button button--danger" onClick={onConfirm} disabled={busy} aria-busy={busy}>
            {busy ? "Deleting…" : "Delete session"}
          </button>
        </>
      }
    >
      <p className="muted">This cannot be undone.</p>
    </Dialog>
  );
}

export interface ClearHistoryDialogProps {
  readonly metadata: ClearMetadata | null;
  readonly loading: boolean;
  readonly error: string | null;
  readonly scope: ClearScope;
  readonly typed: string;
  readonly includeFacts: boolean;
  readonly busy: boolean;
  readonly onScopeChange: (scope: ClearScope) => void;
  readonly onTypedChange: (value: string) => void;
  readonly onIncludeFactsChange: (value: boolean) => void;
  readonly onConfirm: () => void;
  readonly onCancel: () => void;
}

const SCOPE_LABELS: Record<ClearScope, { readonly title: string; readonly detail: string }> = {
  project: { title: "This project", detail: "Sessions of the project the server runs in, without the conversations of teams." },
  all: { title: "All sessions", detail: "Every session of the configured profile, also the conversations of teams and their open runs." },
};

/**
 * ClearHistoryDialog is the typed-confirmation clear flow: the phrase shown is
 * the server's exact phrase for the chosen scope, and the facts delete is a
 * separate opt-in checkbox. Confirm stays disabled until the phrase matches.
 */
export function ClearHistoryDialog({
  metadata,
  loading,
  error,
  scope,
  typed,
  includeFacts,
  busy,
  onScopeChange,
  onTypedChange,
  onIncludeFactsChange,
  onConfirm,
  onCancel,
}: ClearHistoryDialogProps): React.ReactElement {
  const scopeInfo = metadata?.scopes.find((info) => info.scope === scope);
  const phrase = scopeInfo?.confirm ?? "";
  const matches = phrase.length > 0 && typed.trim() === phrase;
  const factsNote = metadata?.factsNote ?? "";
  return (
    <Dialog
      title="Clear history"
      description="This deletes stored sessions of the configured profile."
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="button button--ghost" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
          <button
            type="button"
            className="button button--danger"
            onClick={onConfirm}
            disabled={busy || loading || error !== null || metadata === null || !matches}
            aria-busy={busy}
          >
            {busy ? "Clearing…" : "Clear history"}
          </button>
        </>
      }
    >
      {loading ? <p className="muted">Loading the clear-history options…</p> : null}
      {error !== null ? (
        <p className="error-line" role="alert">
          {error}
        </p>
      ) : null}
      {metadata !== null ? (
        <>
          <fieldset className="dialog__fieldset">
            <legend>What to clear</legend>
            {metadata.scopes.map((info) => (
              <label key={info.scope} className="dialog__radio">
                <input
                  type="radio"
                  name="clear-scope"
                  value={info.scope}
                  checked={scope === info.scope}
                  onChange={() => {
                    onScopeChange(info.scope);
                  }}
                  disabled={busy}
                />
                <span>
                  <strong>{SCOPE_LABELS[info.scope].title}</strong>
                  <span className="muted"> {SCOPE_LABELS[info.scope].detail}</span>
                </span>
              </label>
            ))}
          </fieldset>
          <label className="dialog__field" htmlFor="clear-confirm">
            <span>
              Type <code className="dialog__phrase">{phrase}</code> to confirm
            </span>
            <input
              id="clear-confirm"
              type="text"
              autoComplete="off"
              value={typed}
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                onTypedChange(event.target.value);
              }}
              aria-describedby="clear-confirm-hint"
              aria-invalid={typed.length > 0 && !matches}
              disabled={busy}
            />
            <span id="clear-confirm-hint" className="muted dialog__hint">
              {typed.length === 0
                ? "The phrase is case-sensitive and is sent to the server verbatim."
                : matches
                  ? "The phrase matches."
                  : "The phrase does not match yet."}
            </span>
          </label>
          <label className="dialog__check" htmlFor="clear-facts">
            <input
              id="clear-facts"
              type="checkbox"
              checked={includeFacts}
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                onIncludeFactsChange(event.target.checked);
              }}
              disabled={busy}
            />
            <span>Also delete remembered facts</span>
          </label>
          {factsNote.length > 0 ? <p className="muted dialog__hint">{factsNote}</p> : null}
        </>
      ) : null}
    </Dialog>
  );
}
