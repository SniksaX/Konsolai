// WEB-27 P5: the real Konsolai mark (banner font '>' glyph) shared by the
// React logo, the tab badges and the Go favicon.

import test from "node:test";
import assert from "node:assert/strict";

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

test("P5 the mark is the banner font's 5x7 '>' prompt glyph", () => {
  assert.equal(BRAND_MARK_ID, "konsolai-prompt");
  assert.deepEqual(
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
  assert.equal(BRAND_MARK_VIEWBOX, "0 0 10 14");
  assert.equal(BRAND_MARK_WIDTH, 10);
  assert.equal(BRAND_MARK_HEIGHT, 14);
  assert.equal((brandMarkRects().match(/<rect/g) ?? []).length, 7);
  // The same identifier goes into every renderer.
  const group = brandMarkGroup("currentColor");
  assert.match(group, /id="konsolai-prompt"/);
  assert.match(group, /data-mark="konsolai-prompt"/);
  assert.match(group, /fill="currentColor"/);
});

test("P5 tab badges reuse the same mark with the state colour", () => {
  for (const color of ["#f59e0b", "#ef4444", "#22c55e"]) {
    const href = brandMarkDataUri(color);
    assert.match(href, /^data:image\/svg\+xml,/);
    const decoded = decodeURIComponent(href);
    assert.match(decoded, /id="konsolai-prompt"/);
    assert.match(decoded, new RegExp(`fill="${color}"`));
    assert.equal((decoded.match(/<rect/g) ?? []).length >= 8, true);
  }
});
