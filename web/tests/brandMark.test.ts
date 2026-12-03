// WEB-28 Q5: the logo is the K of the README/GitHub wordmark — the first letter
// of the terminal banner's KONSOLAI wordmark (internal/banner font['K']). One
// 5x7 cell grid, every cell a 2x2 rect at (x*2, y*2) inside a 10x14 viewBox,
// shared by the React mark, the tab badges and the Go favicon.
//
// The node test parses internal/banner/banner.go so the page mark can never
// drift from the terminal wordmark again.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  BRAND_MARK_CELLS,
  BRAND_MARK_HEIGHT,
  BRAND_MARK_ID,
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

test("Q5: the page mark is the banner font's 'K' wordmark letter", () => {
  const rows = bannerKRows();
  assert.deepEqual(rows, ["10001", "10010", "10100", "11000", "10100", "10010", "10001"]);
  assert.equal(BRAND_MARK_ID, "konsolai-k");
  assert.equal(BRAND_MARK_VIEWBOX, "0 0 10 14");
  assert.equal(BRAND_MARK_WIDTH, 10);
  assert.equal(BRAND_MARK_HEIGHT, 14);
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

test("Q5: every mark rect is 2x2 at (x*2,y*2) inside the 10x14 viewBox", () => {
  assert.equal(BRAND_MARK_CELLS.length, 14, "the K glyph has 14 cells");
  const rects = [...brandMarkRects().matchAll(/<rect x="(\d+)" y="(\d+)" width="(\d+)" height="(\d+)"\/>/g)];
  assert.equal(rects.length, BRAND_MARK_CELLS.length);
  for (const [index, rect] of rects.entries()) {
    const cell = BRAND_MARK_CELLS[index] as { x: number; y: number };
    const x = Number(rect[1]);
    const y = Number(rect[2]);
    assert.equal(Number(rect[3]), 2, `cell ${index} is not 2 wide`);
    assert.equal(Number(rect[4]), 2, `cell ${index} is not 2 tall`);
    assert.equal(x, cell.x * 2, `cell ${index} x is not x*2`);
    assert.equal(y, cell.y * 2, `cell ${index} y is not y*2`);
    assert.ok(x >= 0 && x + 2 <= BRAND_MARK_WIDTH, `cell ${index} overflows the viewBox width`);
    assert.ok(y >= 0 && y + 2 <= BRAND_MARK_HEIGHT, `cell ${index} overflows the viewBox height`);
  }
  const group = brandMarkGroup("currentColor");
  assert.match(group, /id="konsolai-k"/);
  assert.match(group, /data-mark="konsolai-k"/);
  assert.match(group, /fill="currentColor"/);
});

test("Q5: the tab badge is the K mark, 2x2 cells, with the palette state colour", () => {
  for (const color of ["palette-question", "palette-error", "palette-working"]) {
    const href = brandMarkDataUri(color, "palette-ink");
    assert.match(href, /^data:image\/svg\+xml,/);
    const decoded = decodeURIComponent(href);
    assert.match(decoded, /id="konsolai-k"/);
    assert.match(decoded, /data-mark="konsolai-k"/);
    assert.match(decoded, new RegExp(`fill="${color}"`));
    assert.match(decoded, /fill="palette-ink"/);
    assert.match(decoded, /viewBox="0 0 64 64"/);
    const cells = [...decoded.matchAll(/<rect x="(\d+)" y="(\d+)" width="2" height="2"\/>/g)];
    assert.equal(cells.length, 14, "the tab badge does not carry the 14 K cells");
    for (const cell of cells) {
      assert.ok(Number(cell[1]) >= 0 && Number(cell[1]) + 2 <= BRAND_MARK_WIDTH);
      assert.ok(Number(cell[2]) >= 0 && Number(cell[2]) + 2 <= BRAND_MARK_HEIGHT);
    }
    // The badge scales the 10x14 grid into its 64x64 plate.
    assert.match(decoded, /translate\(14 11\) scale\(3\)/);
  }
});

test("Q5: changing the palette colours changes the badge without changing the mark", () => {
  const first = decodeURIComponent(brandMarkDataUri("warn-one", "ink-one"));
  const second = decodeURIComponent(brandMarkDataUri("warn-two", "ink-two"));
  assert.notEqual(first, second);
  assert.match(first, /fill="warn-one"/);
  assert.match(second, /fill="warn-two"/);
  assert.match(first, /data-mark="konsolai-k"/);
  assert.match(second, /data-mark="konsolai-k"/);
  assert.equal((first.match(/<rect/g) ?? []).length, (second.match(/<rect/g) ?? []).length);
});
