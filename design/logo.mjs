// logo.mjs — "tome block" (sharp corners): an oblique block with page
// lines striped across its right edge and a white T on the cover -- a
// book standing in for a version. Direct refinement of block3d.
// Emits the normal and dark-mode palettes, each in a padded and a tight
// (small-icon) framing. Regenerate the SVGs:  node logo.mjs
import { writeFileSync } from 'node:fs';

const TILE = '#3451b2', WHITE = '#ffffff', DIM = '#a8b8f0', MID = '#6f8ae0', DEEP = '#22398f';

// Dark-mode palette: same geometry, lifted blues so the side face and page
// lines stay readable on near-black backgrounds.
const DARK_FRONT = '#4263d6', DARK_MID = '#8fa7f2', DARK_DEEP = '#2c4ab5', DARK_DIM = '#c7d4ff';

const f1 = (n) => Math.round(n * 100) / 100;

// Oblique block: front face at (x0, y0, w, h) with corner radius r,
// extruded d pixels up-right at 45 degrees; `pages` stripes the side face.
function block({ x0, y0, w, h, r = 0, d = 8, front, top, side, pages = 0, pageColor = DIM, pageW = 1.6, firstPageColor = null, id = 'b' }) {
  const x1 = x0 + w, y1 = y0 + h, k = r * (1 - Math.SQRT1_2);
  const rr = (ax, ay, bx, by, sweep) => r ? `A${f1(r)} ${f1(r)} 0 0 ${sweep} ${f1(bx)} ${f1(by)}` : `L${f1(bx)} ${f1(by)}`;
  const frontPath = `M${f1(x0 + r)} ${f1(y0)}H${f1(x1 - r)}${rr(0, 0, x1, y0 + r, 1)}V${f1(y1 - r)}${rr(0, 0, x1 - r, y1, 1)}H${f1(x0 + r)}${rr(0, 0, x0, y1 - r, 1)}V${f1(y0 + r)}${rr(0, 0, x0 + r, y0, 1)}Z`;
  // top face: swept region of the front face's top boundary
  const topPath = `M${f1(x0 + k)} ${f1(y0 + k)}${rr(0, 0, x0 + r, y0, 1)}H${f1(x1 - r)}${rr(0, 0, x1 - k, y0 + k, 1)}` +
    `L${f1(x1 - k + d)} ${f1(y0 + k - d)}${rr(0, 0, x1 - r + d, y0 - d, 0)}H${f1(x0 + r + d)}${rr(0, 0, x0 + k + d, y0 + k - d, 0)}Z`;
  // side face: swept region of the front face's right boundary
  const sidePath = `M${f1(x1 - k)} ${f1(y0 + k)}${rr(0, 0, x1, y0 + r, 1)}V${f1(y1 - r)}${rr(0, 0, x1 - k, y1 - k, 1)}` +
    `L${f1(x1 - k + d)} ${f1(y1 - k - d)}${rr(0, 0, x1 + d, y1 - r - d, 0)}V${f1(y0 + r - d)}${rr(0, 0, x1 - k + d, y0 + k - d, 0)}Z`;
  let lines = '';
  if (pages) {
    const a = y0 + r + 1.5, b = y1 - r - 1.5, step = (b - a) / pages;
    for (let i = 0; i < pages; i++) {
      const y = a + step * (i + 0.5), c = firstPageColor && i === 0 ? firstPageColor : pageColor;
      lines += `<path d="M${f1(x1 - 1)} ${f1(y)}L${f1(x1 + d + 1)} ${f1(y - d)}" stroke="${c}" stroke-width="${pageW}"/>`;
    }
    lines = `<clipPath id="clip-${id}"><path d="${sidePath}"/></clipPath><g clip-path="url(#clip-${id})">${lines}</g>`;
  }
  return `<path d="${sidePath}" fill="${side}"/><path d="${topPath}" fill="${top}"/>${lines}<path d="${frontPath}" fill="${front}"/>`;
}

// T with rounded outer corners and sharp inner corners, inside box (x, y, w, h)
function T(x, y, w, h, fill, bar, stem, r = 1.5) {
  const sx = x + (w - stem) / 2, ex = sx + stem, by = y + bar, ey = y + h;
  return `<path fill="${fill}" d="M${x + r} ${y}H${x + w - r}A${r} ${r} 0 0 1 ${x + w} ${y + r}V${by - r}A${r} ${r} 0 0 1 ${x + w - r} ${by}H${ex}V${ey - r}A${r} ${r} 0 0 1 ${ex - r} ${ey}H${sx + r}A${r} ${r} 0 0 1 ${sx} ${ey - r}V${by}H${x + r}A${r} ${r} 0 0 1 ${x} ${by - r}V${y + r}A${r} ${r} 0 0 1 ${x + r} ${y}Z"/>`;
}

// White T (24x26, bar 8, stem 9) centred on the block's front face
const tFront = (x0, y0, w, h, fill = WHITE) =>
  T(x0 + (w - 24) / 2, y0 + (h - 26) / 2, 24, 26, fill, 8, 9, 1.5);

const body =
  block({ id: 'bA', x0: 10, y0: 14, w: 38, h: 40, r: 0, d: 8, front: TILE, top: MID, side: DEEP, pages: 4, pageColor: DIM }) +
  tFront(10, 14, 38, 40);

const darkBody =
  block({ id: 'bAdark', x0: 10, y0: 14, w: 38, h: 40, r: 0, d: 8, front: DARK_FRONT, top: DARK_MID, side: DARK_DEEP, pages: 4, pageColor: DARK_DIM }) +
  tFront(10, 14, 38, 40);

const svg = (source, viewBox) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${viewBox}">${source}</svg>`;

writeFileSync(new URL('./logo/padded-light.svg', import.meta.url), svg(body, '0 0 64 64'));
writeFileSync(new URL('./logo/padded-dark.svg', import.meta.url), svg(darkBody, '0 0 64 64'));

// Tight variant: cropped to the mark's bounds (10..56 x 6..54) plus a
// 2-unit safety margin. Use it wherever the logo sits in a small
// fixed-size slot (favicons, window icons, toolbars).
writeFileSync(new URL('./logo/tight-light.svg', import.meta.url), svg(body, '7 4 52 52'));
writeFileSync(new URL('./logo/tight-dark.svg', import.meta.url), svg(darkBody, '7 4 52 52'));
