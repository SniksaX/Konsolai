import * as React from "react";
import { collapsedPreview, needsClientCollapse } from "../collapse";
import type { CollapsePolicy } from "../collapse";
import { cx } from "../format";
import { IconChevron } from "../icons";
import { CopyButton } from "./CodeBlock";

export interface CollapsibleTextProps {
  readonly text: string;
  /** R2 already capped this text; show the marker and never collapse again. */
  readonly serverTruncated?: boolean;
  readonly label?: string;
  readonly className?: string;
  /** v0.8.3: an extra class on the <pre> (work-row__detail, inspector__body, ...). */
  readonly bodyClassName?: string;
  /** v0.8.3: the collapse limits; the defaults are 14 lines or 1400 characters. */
  readonly maxLines?: number;
  readonly maxChars?: number;
  /** v0.8.3: start opened (an error opens itself). */
  readonly defaultOpen?: boolean;
  /** v0.8.3: a Copy button over the whole text. */
  readonly copy?: boolean;
}

/**
 * CollapsibleText is the one collapsible text block of the web transcript:
 * work rows, the Trajectory inspector, MCP results and question previews. Long
 * text starts cut with a "Show more" button; opened, it sits in a max-height
 * scroll box. Text the server already capped is shown in full with an honest
 * note, because the marker is the end of the stored data.
 */
export function CollapsibleText({
  text,
  serverTruncated = false,
  label = "output",
  className,
  bodyClassName,
  maxLines,
  maxChars,
  defaultOpen = false,
  copy = false,
}: CollapsibleTextProps): React.ReactElement {
  const safeText = typeof text === "string" ? text : "";
  const [open, setOpen] = React.useState(defaultOpen);
  const policy: CollapsePolicy = {
    ...(maxLines !== undefined ? { maxLines } : {}),
    ...(maxChars !== undefined ? { maxChars } : {}),
  };
  const collapsible = needsClientCollapse(safeText, serverTruncated, policy);
  const cut = collapsible && !open;
  const shown = cut ? collapsedPreview(safeText, policy).text : safeText;
  return (
    <div className={cx("collapsible", className)}>
      {copy && safeText.length > 0 ? (
        <div className="collapsible__tools">
          <CopyButton text={safeText} label={`Copy ${label}`} />
        </div>
      ) : null}
      <pre className={cx("collapsible__body", bodyClassName, cut && "collapsible__body--cut", collapsible && open && "collapsible__body--scroll")}>{shown}</pre>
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
        <p className="muted collapsible__truncated">The server capped this output; the marker above is the end of the stored text.</p>
      ) : null}
    </div>
  );
}
