// logo-black.mjs — logo as a flat single-colour glyph for light themes:
// one #000000 silhouette of the tome block with the cover T and the page
// lines knocked out, so the background shows through the cuts. Pairs with
// logo-white.mjs for dark themes (theme-dependent icon slots, masks,
// status-bar-style rows).
// Regenerate the SVG:  node logo-black.mjs
import { writeFileSync } from 'node:fs';

const COLOR = '#000000';

// T with rounded outer corners and sharp inner corners, inside box (x, y, w, h)
// -- same geometry as logo's cover T.
function tPath(x, y, w, h, bar, stem, r) {
  const sx = x + (w - stem) / 2, ex = sx + stem, by = y + bar, ey = y + h;
  return `M${x + r} ${y}H${x + w - r}A${r} ${r} 0 0 1 ${x + w} ${y + r}V${by - r}A${r} ${r} 0 0 1 ${x + w - r} ${by}H${ex}V${ey - r}A${r} ${r} 0 0 1 ${ex - r} ${ey}H${sx + r}A${r} ${r} 0 0 1 ${sx} ${ey - r}V${by}H${x + r}A${r} ${r} 0 0 1 ${x} ${by - r}V${y + r}A${r} ${r} 0 0 1 ${x + r} ${y}Z`;
}

const f1 = (n) => Math.round(n * 100) / 100;

// Outer silhouette of logo: front face 38x40 at (10,14) extruded 8px
// up-right at 45 degrees, sharp corners.
const silhouette = 'M10 14L18 6H56V46L48 54H10Z';

// Cover T as a hole (24x26, bar 8, stem 9, centred on the front face).
const tHole = tPath(17, 21, 24, 26, 8, 9, 1.5);

// Page lines as holes: centred on logo's four page strokes (y = 20.13 /
// 29.38 / 38.63 / 47.88 at x = 47), inset to run from just inside the cover
// edge (x 48.9) to just inside the outer edge (x 55.1), 1.6 wide
// (perpendicular). Staying inside the silhouette keeps evenodd clean.
const HALF = 0.8 / Math.SQRT2; // half slot width per axis
let pageSlots = '';
for (const y of [20.13, 29.38, 38.63, 47.88]) {
  const ax = 48.9, ay = y - 1.9, bx = 55.1, by = y - 8.1;
  pageSlots += `M${f1(ax + HALF)} ${f1(ay + HALF)}L${f1(bx + HALF)} ${f1(by + HALF)}` +
    `L${f1(bx - HALF)} ${f1(by - HALF)}L${f1(ax - HALF)} ${f1(ay - HALF)}Z`;
}

const svg =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">' +
  `<path fill="${COLOR}" fill-rule="evenodd" d="${silhouette}${tHole}${pageSlots}"/>` +
  '</svg>';

writeFileSync(new URL('./logo-black.svg', import.meta.url), svg);
