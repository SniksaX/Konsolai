// WEB-27 P5: the REAL Konsolai mark. It is the pixel ">" prompt glyph used by
// the terminal banner (internal/banner/banner.go font['>'] rows
// 10000/01000/00100/00010/00100/01000/10000) and by the left glyph of
// docs/assets/konsolai-header.svg. One 5x7 cell grid, no invented shape.

/** Stable identifier shared by the React mark, the tab badges and the Go favicon. */
export const BRAND_MARK_ID = "konsolai-prompt";

/** The mark's aspect: 5 columns x 7 rows of 2px cells. */
export const BRAND_MARK_VIEWBOX = "0 0 10 14";
export const BRAND_MARK_WIDTH = 10;
export const BRAND_MARK_HEIGHT = 14;

/** Cells of the banner font's '>' glyph, in the 5x7 grid (col,row). */
export const BRAND_MARK_CELLS: readonly { readonly x: number; readonly y: number }[] = [
  { x: 0, y: 0 },
  { x: 1, y: 1 },
  { x: 2, y: 2 },
  { x: 3, y: 3 },
  { x: 2, y: 4 },
  { x: 1, y: 5 },
  { x: 0, y: 6 },
];

/** brandMarkRects is the shared rect geometry (2x2 cells at x*2,y*2). */
export function brandMarkRects(): string {
  return BRAND_MARK_CELLS.map((cell) => `<rect x="${cell.x * 2}" y="${cell.y * 2}" width="2" height="2"/>`).join("");
}

/** brandMarkGroup is the mark group with the stable id and a fill colour. */
export function brandMarkGroup(fill: string): string {
  return `<g id="${BRAND_MARK_ID}" data-mark="${BRAND_MARK_ID}" fill="${fill}">${brandMarkRects()}</g>`;
}

/**
 * brandMarkDataUri renders the tab badge: a 64x64 rounded plate in the state
 * colour carrying the SAME pixel prompt mark in the palette-provided ink,
 * encoded for a data: URI. Both colours come from the caller (the page reads
 * the palette's CSS variables); no colour is hard-coded here.
 */
export function brandMarkDataUri(color: string, ink: string): string {
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` +
    `<rect x="2" y="2" width="60" height="60" rx="14" fill="${color}"/>` +
    `<g transform="translate(14 11) scale(3)">${brandMarkGroup(ink)}</g>` +
    `</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
