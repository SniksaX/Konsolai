import * as React from "react";
import { BrandMark } from "../brand";
import { IconRefresh, IconWarning } from "../icons";

/**
 * WEB-28 Q15: the boot brand mark is rendered INSIDE the boot layout instead of
 * a sibling wrapper above the 100dvh grid. The shared `.brand-mark` plate and
 * the K wordmark mark are the same pixels as the sidebar logo and the tab
 * badge; the `data-mark="konsolai-k"` identifier is the shared contract.
 */
function BootBrandMark(): React.ReactElement {
  return (
    <div className="boot__brand">
      <span className="brand-mark" aria-hidden="true">
        <BrandMark size={30} />
      </span>
    </div>
  );
}

export function LoadingApp(): React.ReactElement {
  return (
    <div className="boot" role="status" aria-label="Loading Konsolai web">
      <div className="boot__sidebar">
        <BootBrandMark />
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
        <BootBrandMark />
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
