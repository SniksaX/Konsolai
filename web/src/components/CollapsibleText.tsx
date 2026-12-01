import * as React from "react";
import { collapsedPreview, needsClientCollapse } from "../collapse";
import { cx } from "../format";
import { IconChevron } from "../icons";

export interface CollapsibleTextProps {
  readonly text: string;
  /** R2 already capped this text; show the marker and never collapse again. */
  readonly serverTruncated?: boolean;
  readonly label?: string;
  readonly className?: string;
}

/**
 * CollapsibleText shows long preformatted output collapsed with a "Show more"
 * button. Text the server already capped is shown in full with an honest note,
 * because the marker is the end of the stored data.
 */
export function CollapsibleText({
  text,
  serverTruncated = false,
  label = "output",
  className,
}: CollapsibleTextProps): React.ReactElement {
  const safeText = typeof text === "string" ? text : "";
  const [open, setOpen] = React.useState(false);
  const collapsible = needsClientCollapse(safeText, serverTruncated);
  const shown = collapsible && !open ? collapsedPreview(safeText).text : safeText;
  return (
    <div className={cx("collapsible", className)}>
      <pre className={cx("collapsible__body", collapsible && !open && "collapsible__body--cut")}>{shown}</pre>
      {collapsible ? (
        <button
          type="button"
          className="button button--ghost button--small collapsible__toggle"
          aria-expanded={open}
          onClick={() => {
            setOpen((value) => !value);
          }}
        >
          <IconChevron className={cx("chevron", open && "chevron--open")} />
          {open ? "Show less" : `Show more ${label}`}
        </button>
      ) : null}
      {serverTruncated ? (
        <p className="muted collapsible__truncated">The server capped this {label}; the marker above is the end of the stored text.</p>
      ) : null}
    </div>
  );
}
