// WEB-28 Q5: the REAL Konsolai mark is the K of the README/GitHub wordmark —
// the first letter of the terminal banner's KONSOLAI wordmark
// (internal/banner/banner.go font['K'] rows
// 10001/10010/10100/11000/10100/10010/10001). One 5x7 cell grid, every cell a
// 2x2 rect at (x*2, y*2), inside a 10x14 viewBox. The React mark, the tab
// badges and the Go favicon (which builds its cells from banner.Glyph('K'))
// carry the same grid and the same data-mark identifier.

/** Stable identifier shared by the React mark, the tab badges and the Go favicon. */
export const BRAND_MARK_ID = "konsolai-k";

/** The mark's aspect: 5 columns x 7 rows of 2px cells. */
export const BRAND_MARK_VIEWBOX = "0 0 10 14";
export const BRAND_MARK_WIDTH = 10;
export const BRAND_MARK_HEIGHT = 14;

/**
 * BRAND_MARK_ROWS is the terminal banner font's K glyph, exactly as
 * internal/banner/banner.go declares it ("1" is a painted cell).
 */
export const BRAND_MARK_ROWS: readonly string[] = [
  "10001",
  "10010",
  "10100",
  "11000",
  "10100",
  "10010",
  "10001",
];

/** Cells of the wordmark K, in the 5x7 grid (col,row). */
export const BRAND_MARK_CELLS: readonly { readonly x: number; readonly y: number }[] = BRAND_MARK_ROWS.flatMap(
  (row, y) =>
    [...row].flatMap((cell, x) => (cell === "1" ? [{ x, y }] : [])),
);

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
 * colour carrying the SAME K mark in the palette-provided ink, encoded for a
 * data: URI. Both colours come from the caller (the page reads the palette's
 * CSS variables); no colour is hard-coded here.
 */
export function brandMarkDataUri(color: string, ink: string): string {
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` +
    `<rect x="2" y="2" width="60" height="60" rx="14" fill="${color}"/>` +
    `<g transform="translate(14 11) scale(3)">${brandMarkGroup(ink)}</g>` +
    `</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
