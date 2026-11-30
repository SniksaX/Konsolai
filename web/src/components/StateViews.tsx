import * as React from "react";
import { IconRefresh, IconWarning } from "../icons";

export function LoadingApp(): React.ReactElement {
  return (
    <div className="boot" role="status" aria-label="Loading Konsolai web">
      <div className="boot__sidebar">
        <div className="skeleton skeleton--title" />
        <div className="skeleton skeleton--block" />
        <div className="skeleton skeleton--line" />
        <div className="skeleton skeleton--line skeleton--short" />
        <div className="skeleton skeleton--line" />
      </div>
      <div className="boot__main">
        <div className="skeleton skeleton--title" />
        <div className="skeleton skeleton--block" />
        <div className="skeleton skeleton--line" />
      </div>
    </div>
  );
}

export function BootError({
  message,
  onRetry,
}: {
  readonly message: string;
  readonly onRetry: () => void;
}): React.ReactElement {
  return (
    <div className="boot boot--error" role="alert">
      <div className="boot__panel">
        <span className="boot__mark" aria-hidden="true">
          <IconWarning size={26} />
        </span>
        <h1>Konsolai web is unavailable</h1>
        <p>{message}</p>
        <p className="muted">Start it with `konsolai web` and open the printed link again.</p>
        <button type="button" className="button button--primary" onClick={onRetry}>
          <IconRefresh /> Retry
        </button>
      </div>
    </div>
  );
}
