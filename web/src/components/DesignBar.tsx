// The tools over the page of a worker: how wide the screen is, pointing or moving, and the zoom.
import { Hand, Minus, Monitor, MousePointer2, Plus, Smartphone } from "lucide-react";
import * as React from "react";

import { cx } from "../format";
import { nextZoom } from "../memberPage";

export type DesignTool = "point" | "move";

export interface DesignBarProps {
  readonly size: string;
  readonly onSize: (size: string) => void;
  readonly tool: DesignTool;
  readonly onTool: (tool: DesignTool) => void;
  /** What is shown now: 1 is the real size. */
  readonly zoom: number;
  /** The page fills the width by itself. */
  readonly fits: boolean;
  /** null: fit it again. */
  readonly onZoom: (zoom: number | null) => void;
  readonly disabled: boolean;
}

export function DesignBar({ size, onSize, tool, onTool, zoom, fits, onZoom, disabled }: DesignBarProps): React.ReactElement {
  const choice = (label: string, on: boolean, Icon: typeof Hand, pick: () => void): React.ReactElement => (
    <button type="button" className={cx("design-bar__tool", on && "design-bar__tool--on")} aria-pressed={on} aria-label={label} title={label} onClick={pick}>
      <Icon size={16} strokeWidth={1.7} aria-hidden="true" />
    </button>
  );
  return (
    <div className="design-bar" role="toolbar" aria-label="Tools for the page">
      <span className="design-bar__group" role="group" aria-label="Screen">
        {choice("Desktop", size === "desktop", Monitor, () => onSize("desktop"))}
        {choice("Phone", size === "phone", Smartphone, () => onSize("phone"))}
      </span>
      <span className="design-bar__group" role="group" aria-label="Pointer">
        {choice("Point at a part (V)", tool === "point", MousePointer2, () => onTool("point"))}
        {choice("Move the page (H, or hold Space)", tool === "move", Hand, () => onTool("move"))}
      </span>
      <span className="design-bar__group" role="group" aria-label="Zoom">
        <button type="button" className="design-bar__tool" aria-label="Smaller (-)" title="Smaller (-)" disabled={disabled} onClick={() => onZoom(nextZoom(zoom, -1))}>
          <Minus size={15} strokeWidth={1.7} aria-hidden="true" />
        </button>
        <button type="button" className="design-bar__zoom" aria-label={`${Math.round(zoom * 100)} percent. Fit the page`} title="Fit the page (0)" aria-pressed={fits} disabled={disabled} onClick={() => onZoom(null)}>
          {Math.round(zoom * 100)}%
        </button>
        <button type="button" className="design-bar__tool" aria-label="Larger (+)" title="Larger (+)" disabled={disabled} onClick={() => onZoom(nextZoom(zoom, 1))}>
          <Plus size={15} strokeWidth={1.7} aria-hidden="true" />
        </button>
      </span>
    </div>
  );
}
