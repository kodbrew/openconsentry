// openconsentry-mark.mjs: the OpenConsentry mark as brand.config.mjs hooks (two-colour format).
//
// Two links of a chain: a closed O (ink, the body) and an open C (seal, the accent), both circles of radius `r`,
// centres `d` apart on one horizontal line, drawn as strokes `w` wide. The C opens `open` degrees either side of
// the horizontal and ends round. Where the strokes cross they weave: the O passes over the C at the top, the C over
// the O at the bottom. The strand underneath stops with a straight (butt) end `gap` degrees either side of the
// crossing, clear of the stroke on top, so the gaps are real gaps, not outlines in the ground colour: the mark
// works on any ground and in one colour. The ink is centred on the 32-unit grid.
//
// Every stroke is written as a filled outline (outer arc, end, inner arc, end), so the files carry plain filled
// paths that cutters, engravers and every renderer accept. The numbers reproduce the drawing used by the panel
// (web/src/components/logo.tsx) and the former brand/*.svg files.
const n = (v) => +v.toFixed(3);
const RAD = Math.PI / 180;
const pt = (c, rad, deg) => [c[0] + rad * Math.cos(deg * RAD), c[1] + rad * Math.sin(deg * RAD)];

/** Clearance between the butt end at `deg` on stroke c1 and the edge of stroke c2, measured on c1's centre line. */
export function endClear(c1, c2, g, deg) {
  const p = pt(c1, g.r, deg);
  return Math.abs(Math.hypot(p[0] - c2[0], p[1] - c2[1]) - g.r) - g.w / 2;
}

/** Filled outline of an arc stroke from angle a to angle b (deg, increasing = clockwise on screen). caps: 'butt' | 'round' per end. */
function arcStroke(c, g, a, b, capA, capB, k) {
  const ro = g.r + g.w / 2, ri = g.r - g.w / 2, h = g.w / 2, span = b - a, large = span > 180 ? 1 : 0;
  const P = (rad, deg) => pt(c, rad, deg).map((v) => n(v * k));
  const R = (v) => n(v * k);
  const [oa, ob, ia, ib] = [P(ro, a), P(ro, b), P(ri, a), P(ri, b)];
  // outer arc a → b (sweep 1), end at b, inner arc b → a (sweep 0), end at a.
  // A round end is a half circle of radius w/2 that bulges past the end (away from the stroke).
  const endB = capB === 'round' ? `A${R(h)} ${R(h)} 0 0 1 ${ib[0]} ${ib[1]}` : `L${ib[0]} ${ib[1]}`;
  const endA = capA === 'round' ? `A${R(h)} ${R(h)} 0 0 1 ${oa[0]} ${oa[1]}` : 'Z';
  return `M${oa[0]} ${oa[1]}A${R(ro)} ${R(ro)} 0 ${large} 1 ${ob[0]} ${ob[1]}${endB}A${R(ri)} ${R(ri)} 0 ${large} 0 ${ia[0]} ${ia[1]}${endA}${capA === 'round' ? 'Z' : ''}`;
}

/**
 * The linked O and C. `k` scales the 32-unit drawing onto the hook's grid (1 for the mark, 0.5 for the small mark,
 * whose grid is 16). Returns the two-colour hook object plus the resolved angles (for the guide and tests).
 */
export function links(g, k = 1) {
  const cy = 16, ox = (32 - g.d - g.r * Math.cos(g.open * RAD) + g.r) / 2; // ink centred on the 32 grid
  const O = [ox, cy], C = [ox + g.d, cy];
  const cross = Math.acos(g.d / 2 / g.r) / RAD; // lower crossing, seen from the O centre (y down: positive = below)
  // The O is cut at the lower crossing (the C passes over it there); the C at the upper crossing, which by point
  // symmetry sits at the same angles + 180° seen from the C centre.
  const oStart = cross + g.gap, oEnd = cross - g.gap; // the O runs oStart → oEnd + 360
  const cGapA = oEnd + 180, cGapB = oStart + 180;
  const o = arcStroke(O, g, oStart, oEnd + 360, 'butt', 'butt', k);
  const cLow = arcStroke(C, g, g.open, cGapA, 'round', 'butt', k); // round end at the lower lip of the opening
  const cTop = arcStroke(C, g, cGapB, 360 - g.open, 'butt', 'round', k); // round end at the upper lip
  const x1 = ox - g.r - g.w / 2, x2 = C[0] + g.r * Math.cos(g.open * RAD) + g.w / 2, y1 = cy - g.r - g.w / 2;
  const probes = [90, 135, 180, 290].map((deg) => pt(C, g.r, deg).map((v) => n(v * k)));
  const circ = (c) => `M${n((c[0] - g.r) * k)} ${n(c[1] * k)}A${n(g.r * k)} ${n(g.r * k)} 0 1 1 ${n((c[0] + g.r) * k)} ${n(c[1] * k)}A${n(g.r * k)} ${n(g.r * k)} 0 1 1 ${n((c[0] - g.r) * k)} ${n(c[1] * k)}Z`;
  return {
    body: [o],
    accent: [cLow, cTop],
    bbox: { x: n(x1 * k), y: n(y1 * k), w: n((x2 - x1) * k), h: n((g.r * 2 + g.w) * k) },
    probes,
    parts: { o: circ(O), c: circ(C) },
    angles: { ox, cross: n(cross), oGap: [n(oEnd), n(oStart)], cGap: [n(cGapA), n(cGapB)] },
    clear: n(endClear(O, C, g, oStart) * k),
  };
}

/** Standard drawing: radius 8, centres 11 apart, stroke 3.8, opening ±45°, weave gaps ±23.68° around each crossing. */
export const LINKS = { r: 8, d: 11, w: 3.8, open: 45, gap: 23.68 };
/** Small drawing (below 32 px, 16 px grid = the 32 drawing at half scale): heavier stroke, wider gaps. */
export const LINKS_SMALL = { r: 8.2, d: 11.6, w: 4.4, open: 48, gap: 27.97 };
