// logo-mono.mjs — logo as a flat single-colour glyph for theme-dependent
// icon slots (masks, status-bar-style rows, editor toolbars): one solid
// silhouette of the tome block with the cover T and the page lines knocked
// out, so the background shows through the cuts.
// Emits white (dark themes) and black (light themes), each in a padded and
// a tight (small-icon) framing. Regenerate the SVGs:  node logo-mono.mjs
import { writeFileSync } from 'node:fs';

const COLORS = { white: '#ffffff', black: '#000000' };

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

for (const [name, color] of Object.entries(COLORS)) {
  const body = `<path fill="${color}" fill-rule="evenodd" d="${silhouette}${tHole}${pageSlots}"/>`;

  const svg = (viewBox) =>
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${viewBox}">${body}</svg>`;

  writeFileSync(new URL(`./logo-mono/mono-padded-${name}.svg`, import.meta.url), svg('0 0 64 64'));

  // Tight variant for small fixed-size theme slots (editor toolbar, tabs,
  // status rows). Same glyph, cropped to the silhouette bounds plus 2 units.
  writeFileSync(new URL(`./logo-mono/mono-tight-${name}.svg`, import.meta.url), svg('7 4 52 52'));
}
