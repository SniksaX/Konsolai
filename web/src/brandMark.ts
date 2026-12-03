// WEB-29 T4: one shared crisp mark geometry, good at 16/32/64 px.
//
// The plate is the rounded 60x60 rect at (2,2) with rx 14; the K is the first
// letter of the terminal KONSOLAI wordmark (internal/banner/banner.go
// font['K'] rows 10001/10010/10100/11000/10100/10010/10001) drawn as 8x8 cells
// at (12 + x*8, 4 + y*8). At 16px every cell is exactly 2px, at 64px exactly
// 8px. The React mark, the tab badge data URI and the Go favicon all carry the
// same id, cells and offsets.
//
// The idle plate is a 140deg gradient from the palette accent to the palette
// brand end, the K uses the palette brand foreground, and a 1px inner ring of
// that foreground at 18% outlines the plate.

/** Stable identifier shared by the React mark, the tab badges and the Go favicon. */
export const BRAND_MARK_ID = "konsolai-k";

/** The shared 64x64 geometry constant. */
export const BRAND_MARK_VIEWBOX = "0 0 64 64";
export const BRAND_MARK_WIDTH = 64;
export const BRAND_MARK_HEIGHT = 64;

/** Cell geometry: 5x7 K cells, 8px each, starting at (12,4). */
export const BRAND_MARK_CELL_SIZE = 8;
export const BRAND_MARK_ORIGIN_X = 12;
export const BRAND_MARK_ORIGIN_Y = 4;

/** The plate gradient identity (one gradient per icon document). */
export const BRAND_GRADIENT_ID = "konsolai-k-gradient";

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

/** brandMarkCellXY maps one 5x7 cell to its 64x64 plate offset. */
export function brandMarkCellXY(cell: { readonly x: number; readonly y: number }): { readonly x: number; readonly y: number } {
  return {
    x: BRAND_MARK_ORIGIN_X + cell.x * BRAND_MARK_CELL_SIZE,
    y: BRAND_MARK_ORIGIN_Y + cell.y * BRAND_MARK_CELL_SIZE,
  };
}

/** brandMarkRects is the shared rect geometry (8x8 crisp cells on the plate). */
export function brandMarkRects(): string {
  return BRAND_MARK_CELLS.map((cell) => {
    const { x, y } = brandMarkCellXY(cell);
    return `<rect x="${x}" y="${y}" width="${BRAND_MARK_CELL_SIZE}" height="${BRAND_MARK_CELL_SIZE}" shape-rendering="crispEdges"/>`;
  }).join("");
}

/** brandMarkGroup is the mark group with the stable id and a fill colour. */
export function brandMarkGroup(fill: string): string {
  return `<g id="${BRAND_MARK_ID}" data-mark="${BRAND_MARK_ID}" fill="${fill}">${brandMarkRects()}</g>`;
}

/** brandMarkPlate is the rounded plate plus its gradient and 1px inner ring. */
export function brandMarkPlate(plate: string, ink: string, plateEnd: string): string {
  return (
    `<defs><linearGradient id="${BRAND_GRADIENT_ID}" x1="0" y1="0" x2="0" y2="1" gradientTransform="rotate(140 0.5 0.5)">` +
    `<stop offset="0" stop-color="${plate}"/>` +
    `<stop offset="1" stop-color="${plateEnd}"/>` +
    `</linearGradient></defs>` +
    `<rect x="2" y="2" width="60" height="60" rx="14" fill="url(#${BRAND_GRADIENT_ID})"/>` +
    `<rect x="3" y="3" width="58" height="58" rx="12" fill="none" stroke="${ink}" stroke-width="1" stroke-opacity="0.18"/>`
  );
}

/**
 * brandMarkDataUri renders one complete icon: the shared plate (optionally a
 * gradient to plateEnd), the inner ring and the K. Colours come from the caller
 * (the page resolves the palette CSS variables); nothing is hard-coded here.
 */
export function brandMarkDataUri(plate: string, ink: string, plateEnd?: string): string {
  const end = typeof plateEnd === "string" && plateEnd.trim().length > 0 ? plateEnd : plate;
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${BRAND_MARK_VIEWBOX}">` +
    brandMarkPlate(plate, ink, end) +
    brandMarkGroup(ink) +
    `</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
