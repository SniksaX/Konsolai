// 0.7.1 A13: the drag handle on the inner edge of the sidebar or the Details
// panel. A focusable vertical separator: drag it with the pointer, move it with
// the arrow keys (Shift for bigger steps, Home and End for the limits), and
// double-click it to restore the default width. The width itself lives in the
// page (App) so both handles share one remembered state.
import * as React from "react";

import { PANEL_LIMITS, panelWidthForDrag, panelWidthForKey } from "../layout";
import type { PanelSide } from "../layout";

export interface ResizeHandleProps {
  readonly side: PanelSide;
  readonly width: number;
  /** Width and window room for the clamp (the other panel's width). */
  readonly room?: { readonly windowWidth: number; readonly other: number };
  /** Called while dragging or on a key, with the clamped width. */
  readonly onResize: (width: number) => void;
  /** Called once the width settles (pointer up, key, reset): persist it. */
  readonly onCommit: (width: number) => void;
}

const LABEL: Record<PanelSide, string> = {
  sidebar: "Resize the sessions sidebar",
  panel: "Resize the details panel",
  app: "Resize the app view",
};

export function ResizeHandle({ side, width, room, onResize, onCommit }: ResizeHandleProps): React.ReactElement {
  const drag = React.useRef<{ readonly startX: number; readonly startWidth: number; last: number } | null>(null);
  const limit = PANEL_LIMITS[side];
  return (
    <div
      className={`resize-handle resize-handle--${side}`}
      role="separator"
      aria-orientation="vertical"
      aria-label={LABEL[side]}
      aria-valuenow={width}
      aria-valuemin={limit.min}
      aria-valuemax={limit.max}
      tabIndex={0}
      title="Drag to resize, double-click to reset"
      onPointerDown={(event: React.PointerEvent<HTMLDivElement>) => {
        if (event.button !== 0) {
          return;
        }
        event.preventDefault();
        event.currentTarget.setPointerCapture(event.pointerId);
        drag.current = { startX: event.clientX, startWidth: width, last: width };
      }}
      onPointerMove={(event: React.PointerEvent<HTMLDivElement>) => {
        const current = drag.current;
        if (current === null) {
          return;
        }
        const next = panelWidthForDrag(side, current.startWidth, current.startX, event.clientX, room);
        if (next !== current.last) {
          current.last = next;
          onResize(next);
        }
      }}
      onPointerUp={(event: React.PointerEvent<HTMLDivElement>) => {
        const current = drag.current;
        drag.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
          event.currentTarget.releasePointerCapture(event.pointerId);
        }
        if (current !== null) {
          onCommit(current.last);
        }
      }}
      onPointerCancel={() => {
        const current = drag.current;
        drag.current = null;
        if (current !== null) {
          onCommit(current.last);
        }
      }}
      onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
        const next = panelWidthForKey(side, width, event.key, event.shiftKey, room);
        if (next === null) {
          return;
        }
        event.preventDefault();
        onResize(next);
        onCommit(next);
      }}
      onDoubleClick={() => {
        onResize(limit.initial);
        onCommit(limit.initial);
      }}
    />
  );
}
