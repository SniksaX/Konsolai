import * as React from "react";
import { BRAND_MARK_CELLS, BRAND_MARK_ID, BRAND_MARK_VIEWBOX } from "./brandMark";

export interface BrandMarkProps {
  readonly size?: number;
  readonly className?: string;
  /** Accessible name; when absent the mark is decorative. */
  readonly title?: string;
}

/**
 * BrandMark is the real Konsolai mark: the K of the terminal KONSOLAI wordmark
 * (banner font), rendered inline with currentColor as 2x2 cells on a 10x14
 * grid.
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
          <rect key={`${cell.x}-${cell.y}`} x={cell.x * 2} y={cell.y * 2} width="2" height="2" />
        ))}
      </g>
    </svg>
  );
}

/**
 * BootBrand is the OLD boot wrapper: WEB-28 Q15 moved the mark inside
 * LoadingApp/BootError (top of the boot layout), so the sibling wrapper above
 * the 100dvh grid no longer renders anything. Kept for the merge window until
 * Track A removes the App-level caller; it will be deleted afterwards.
 */
export function BootBrand(_props: { readonly label?: string } = {}): React.ReactElement | null {
  return null;
}
