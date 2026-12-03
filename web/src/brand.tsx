import * as React from "react";
import { BRAND_GRADIENT_ID, BRAND_MARK_CELLS, BRAND_MARK_ID, BRAND_MARK_VIEWBOX, brandMarkCellXY } from "./brandMark";

export interface BrandMarkProps {
  readonly size?: number;
  readonly className?: string;
  /** Accessible name; when absent the mark is decorative. */
  readonly title?: string;
}

/**
 * BrandMark is the real Konsolai logo, one inline SVG with the shared 64x64
 * plate geometry: a rounded plate with a 140deg accent→brand-end gradient, a
 * 1px inner ring of the brand foreground at 18%, and the K wordmark letter as
 * 8x8 crisp cells. The colours come from the page's theme variables, so the
 * mark follows every palette/appearance.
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
      <defs>
        <linearGradient id={BRAND_GRADIENT_ID} x1="0" y1="0" x2="0" y2="1" gradientTransform="rotate(140 0.5 0.5)">
          <stop offset="0" stopColor="var(--brand-plate, var(--accent))" />
          <stop offset="1" stopColor="var(--brand-plate-end, var(--brand-end))" />
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="14" fill={`url(#${BRAND_GRADIENT_ID})`} />
      <rect x="3" y="3" width="58" height="58" rx="12" fill="none" stroke="var(--brand-fg)" strokeWidth={1} strokeOpacity={0.18} />
      <g id={BRAND_MARK_ID} data-mark={BRAND_MARK_ID} fill="var(--brand-fg)" className="brand-mark__prompt">
        {BRAND_MARK_CELLS.map((cell) => {
          const { x, y } = brandMarkCellXY(cell);
          return <rect key={`${cell.x}-${cell.y}`} x={x} y={y} width={8} height={8} shapeRendering="crispEdges" />;
        })}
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
