import * as React from "react";
import {
  BRAND_MARK_CELLS,
  BRAND_MARK_HEIGHT,
  BRAND_MARK_ID,
  BRAND_MARK_VIEWBOX,
  BRAND_MARK_WIDTH,
} from "./brandMark";

export interface BrandMarkProps {
  readonly size?: number;
  readonly className?: string;
  /** Accessible name; when absent the mark is decorative. */
  readonly title?: string;
}

/**
 * BrandMark is the real Konsolai pixel prompt ">" mark (banner font + header
 * SVG glyph), rendered inline with currentColor.
 */
export function BrandMark({ size = 22, className, title }: BrandMarkProps): React.ReactElement {
  return (
    <svg
      viewBox={BRAND_MARK_VIEWBOX}
      width={size}
      height={size}
      className={className}
      role={title !== undefined ? "img" : undefined}
      aria-label={title}
      aria-hidden={title === undefined ? true : undefined}
      focusable="false"
    >
      <g id={BRAND_MARK_ID} data-mark={BRAND_MARK_ID} fill="currentColor" className="brand-mark__prompt">
        {BRAND_MARK_CELLS.map((cell) => (
          <rect key={`${cell.x}-${cell.y}`} x={cell.x * 2} y={cell.y * 2} width={(BRAND_MARK_WIDTH / 5) * 2} height={(BRAND_MARK_HEIGHT / 7) * 2} />
        ))}
      </g>
    </svg>
  );
}

/** BootBrand is the mark shown on the boot/loading and boot/error screens. */
export function BootBrand({ label = "Konsolai" }: { readonly label?: string }): React.ReactElement {
  return (
    <div className="brand-screen brand-screen--floating">
      <span className="brand-mark" aria-hidden="true">
        <BrandMark size={30} />
      </span>
      <span className="brand-text">
        <strong>{label}</strong>
        <small>local coding agent</small>
      </span>
    </div>
  );
}
