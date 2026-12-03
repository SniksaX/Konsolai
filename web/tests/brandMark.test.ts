// WEB-29 T4: one shared crisp 64x64 mark geometry — rounded plate x2 y2 w60
// h60 rx14, K cells 8x8 at (12 + x*8, 4 + y*8), so each cell is exactly 2px at
// 16px and 8px at 64px. The React mark, the tab badges and the Go favicon use
// the same cells and identifier.
//
// The node test parses internal/banner/banner.go so the page mark can never
// drift from the terminal wordmark.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  BRAND_MARK_CELLS,
  BRAND_MARK_CELL_SIZE,
  BRAND_MARK_HEIGHT,
  BRAND_MARK_ID,
  BRAND_MARK_ORIGIN_X,
  BRAND_MARK_ORIGIN_Y,
  BRAND_MARK_VIEWBOX,
  BRAND_MARK_WIDTH,
  brandMarkDataUri,
  brandMarkGroup,
  brandMarkRects,
} from "../src/brandMark.ts";

const here = dirname(fileURLToPath(import.meta.url));
const bannerSource = readFileSync(join(here, "..", "..", "internal", "banner", "banner.go"), "utf8");

/** bannerKRows parses the 'K' glyph rows out of the real banner font table. */
function bannerKRows(): string[] {
  const match = /'K':\s*\{([^}]*)\}/.exec(bannerSource);
  assert.ok(match, "internal/banner/banner.go has no 'K' glyph");
  const rows = [...(match[1] as string).matchAll(/"([01]{5})"/g)].map((row) => row[1] as string);
  assert.equal(rows.length, 7, `the banner K glyph has ${rows.length} rows, want 7`);
  return rows;
}

/** cellsFromRows maps the 5x7 rows to cell coordinates. */
function cellsFromRows(rows: readonly string[]): Array<{ x: number; y: number }> {
  const cells: Array<{ x: number; y: number }> = [];
  rows.forEach((row, y) => {
    for (let x = 0; x < row.length; x += 1) {
      if (row[x] === "1") {
        cells.push({ x, y });
      }
    }
  });
  return cells;
}

test("T4: the page mark is the banner font's K on the 64x64 plate geometry", () => {
  const rows = bannerKRows();
  assert.deepEqual(rows, ["10001", "10010", "10100", "11000", "10100", "10010", "10001"]);
  assert.equal(BRAND_MARK_ID, "konsolai-k");
  assert.equal(BRAND_MARK_VIEWBOX, "0 0 64 64");
  assert.equal(BRAND_MARK_WIDTH, 64);
  assert.equal(BRAND_MARK_HEIGHT, 64);
  assert.equal(BRAND_MARK_CELL_SIZE, 8);
  assert.equal(BRAND_MARK_ORIGIN_X, 12);
  assert.equal(BRAND_MARK_ORIGIN_Y, 4);
  assert.deepEqual(BRAND_MARK_CELLS, cellsFromRows(rows));
  // The old '>' prompt geometry must be gone (it was a 7-cell diagonal).
  assert.notDeepEqual(
    BRAND_MARK_CELLS,
    [
      { x: 0, y: 0 },
      { x: 1, y: 1 },
      { x: 2, y: 2 },
      { x: 3, y: 3 },
      { x: 2, y: 4 },
      { x: 1, y: 5 },
      { x: 0, y: 6 },
    ],
  );
});

test("T4: every mark cell is 8x8 at the plate offsets and well inside the plate", () => {
  assert.equal(BRAND_MARK_CELLS.length, 14, "the K glyph has 14 cells");
  const rects = [
    ...brandMarkRects().matchAll(/<rect x="(\d+)" y="(\d+)" width="(\d+)" height="(\d+)" shape-rendering="crispEdges"\/>/g),
  ];
  assert.equal(rects.length, BRAND_MARK_CELLS.length);
  for (const [index, rect] of rects.entries()) {
    const cell = BRAND_MARK_CELLS[index] as { x: number; y: number };
    const x = Number(rect[1]);
    const y = Number(rect[2]);
    assert.equal(Number(rect[3]), 8, `cell ${index} is not 8 wide`);
    assert.equal(Number(rect[4]), 8, `cell ${index} is not 8 tall`);
    assert.equal(x, 12 + cell.x * 8, `cell ${index} x offset`);
    assert.equal(y, 4 + cell.y * 8, `cell ${index} y offset`);
    // The plate is x=2..62, y=2..62; every cell (and the 1px ring) must fit.
    assert.ok(x >= 2 && x + 8 <= 62, `cell ${index} overflows the plate width`);
    assert.ok(y >= 2 && y + 8 <= 62, `cell ${index} overflows the plate height`);
  }
  const group = brandMarkGroup("currentColor");
  assert.match(group, /id="konsolai-k"/);
  assert.match(group, /data-mark="konsolai-k"/);
  assert.match(group, /fill="currentColor"/);
});

test("T4: the tab badge uses the same plate, ring and 8x8 K cells", () => {
  for (const color of ["palette-question", "palette-error", "palette-working"]) {
    const href = brandMarkDataUri(color, "palette-ink");
    assert.match(href, /^data:image\/svg\+xml,/);
    const decoded = decodeURIComponent(href);
    assert.match(decoded, /id="konsolai-k"/);
    assert.match(decoded, /data-mark="konsolai-k"/);
    assert.match(decoded, /viewBox="0 0 64 64"/);
    // One rounded plate: x2 y2 w60 h60 rx14.
    assert.match(decoded, /<rect x="2" y="2" width="60" height="60" rx="14"/);
    // The plate gradient is 140deg from the plate colour to the plate end.
    assert.match(decoded, /<linearGradient[^>]*rotate\(140 /);
    assert.match(decoded, new RegExp(`stop-color="${color}"`));
    assert.match(decoded, /fill="palette-ink"|<stop offset="1" stop-color="palette-ink"/);
    // 1px inner ring of the ink at 18%.
    assert.match(decoded, /stroke="palette-ink"[^>]*stroke-opacity="0\.18"|stroke-opacity="0\.18"[^>]*stroke="palette-ink"/);
    const cells = [...decoded.matchAll(/<rect x="(\d+)" y="(\d+)" width="8" height="8" shape-rendering="crispEdges"\/>/g)];
    assert.equal(cells.length, 14, "the tab badge does not carry the 14 K cells");
    for (const [index, cell] of cells.entries()) {
      const source = BRAND_MARK_CELLS[index] as { x: number; y: number };
      assert.equal(Number(cell[1]), 12 + source.x * 8);
      assert.equal(Number(cell[2]), 4 + source.y * 8);
    }
  }
});

test("T4: brandMarkDataUri accepts a gradient end colour and keeps the palette colours", () => {
  const decoded = decodeURIComponent(brandMarkDataUri("plate-start", "plate-ink", "plate-end"));
  assert.match(decoded, /<stop offset="0" stop-color="plate-start"/);
  assert.match(decoded, /<stop offset="1" stop-color="plate-end"/);
  assert.match(decoded, /fill="plate-ink"/);
  // Solid default: no third argument means the plate is one colour, not amber.
  const solid = decodeURIComponent(brandMarkDataUri("solid-plate", "solid-ink"));
  assert.match(solid, /<stop offset="0" stop-color="solid-plate"/);
  assert.match(solid, /<stop offset="1" stop-color="solid-plate"/);
});

test("T4: changing the palette colours changes the badge without changing the mark", () => {
  const first = decodeURIComponent(brandMarkDataUri("warn-one", "ink-one"));
  const second = decodeURIComponent(brandMarkDataUri("warn-two", "ink-two"));
  assert.notEqual(first, second);
  assert.match(first, /warn-one/);
  assert.match(second, /warn-two/);
  assert.match(first, /data-mark="konsolai-k"/);
  assert.match(second, /data-mark="konsolai-k"/);
  assert.equal((first.match(/<rect/g) ?? []).length, (second.match(/<rect/g) ?? []).length);
});
