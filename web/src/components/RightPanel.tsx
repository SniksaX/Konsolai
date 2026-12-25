import * as React from "react";
import "../styles/side.css";
import { FileView } from "./FileView";
import type { FetchFile } from "./FileView";

export interface RightPanelProps {
  readonly sessionId: string;
  readonly path: string;
  readonly lineStart?: number;
  readonly lineEnd?: number;
  readonly filesCapability?: boolean;
  /** Present only when this session changed the file (opens the diff view). */
  readonly onOpenChanges?: (path: string) => void;
  /** Injected fetch; without it the file comes from this server. */
  readonly fetchFile?: FetchFile;
  readonly onClose: () => void;
}

/** RightPanel shows a file that was opened from a link, beside the page. */
export function RightPanel(props: RightPanelProps): React.ReactElement {
  return (
    <aside className="right-panel right-panel--file" id="details-panel" aria-label="File">
      <FileView {...props} />
    </aside>
  );
}
