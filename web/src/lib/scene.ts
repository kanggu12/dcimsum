// Geometry of a room seen in three dimensions: upright boxes on a floor, looked at from above
// through a perspective. Pure functions, so that what hides what can be tested without a browser.
//
// The floor is in millimetres as in floor.ts (x to the right, y down the plan), z up from it. The
// view turns the floor about its middle (yaw, clockwise as seen on the plan), tips it back
// (pitch, from looking straight down) and scales it.

// A solid's footprint, upright as every footprint is (turns are quarter turns), and its height.
export type Block = { x0: number; y0: number; x1: number; y1: number; h: number };

export type ViewOf = {
  // The room's size, and pixels per millimetre before the perspective.
  W: number;
  D: number;
  k: number;
  yaw: number;
  pitch: number;
  // Where the floor's middle is in the frame, the point of the frame the view looks through, and
  // how far from the frame the eye is, all in pixels.
  cx: number;
  cy: number;
  ox: number;
  oy: number;
  eye: number;
};

export type Point3 = readonly [number, number, number];

export type Lens = {
  // The eye's place in the room, in millimetres: which sides of a box it sees, and which of two
  // boxes is the nearer, follow from it exactly, whatever the perspective.
  at: { x: number; y: number; z: number };
  // The polygon of some corners as drawn, [x, y, x, y, ...], or null when none of it is in front
  // of the eye. What is behind the eye is cut off: zoomed far in, part of a big hall is.
  poly: (corners: Point3[]) => number[] | null;
  // The same for a line.
  line: (a: Point3, b: Point3) => number[] | null;
  // Where one point is drawn, and how much larger things are drawn there than before the
  // perspective; null behind the eye.
  spot: (p: Point3) => { x: number; y: number; by: number } | null;
  // The other way: what point at a height over the floor is drawn at a point of the frame, or null
  // where the view goes over the horizon.
  under: (x: number, y: number, z: number) => Point3 | null;
};

export function lens(v: ViewOf): Lens {
  const a = (v.yaw * Math.PI) / 180;
  const b = (v.pitch * Math.PI) / 180;
  const ca = Math.cos(a);
  const sa = Math.sin(a);
  const cb = Math.cos(b);
  const sb = Math.sin(b);
  const dx = v.cx - v.ox;
  const dy = v.cy - v.oy;
  // A point before the perspective: x and y in the frame from the point looked through, z
  // toward the eye.
  const turn = ([x, y, z]: Point3): [number, number, number] => {
    const X = (x - v.W / 2) * v.k;
    const Y = (y - v.D / 2) * v.k;
    const Z = z * v.k;
    const y1 = X * sa + Y * ca;
    return [X * ca - Y * sa + dx, y1 * cb - Z * sb + dy, y1 * sb + Z * cb];
  };
  // Nothing closer to the eye than this is drawn; at the eye itself the scale has no end.
  const near = v.eye * 0.95;
  const cut = (p: [number, number, number], q: [number, number, number]): [number, number, number] => {
    const s = (near - p[2]) / (q[2] - p[2]);
    return [p[0] + (q[0] - p[0]) * s, p[1] + (q[1] - p[1]) * s, near];
  };
  const put = (out: number[], p: [number, number, number]) => {
    const s = v.eye / (v.eye - p[2]);
    out.push(v.ox + p[0] * s, v.oy + p[1] * s);
  };
  // The eye, turned back into the room.
  const y1 = -dy * cb + v.eye * sb;
  const at = {
    x: (-dx * ca + y1 * sa) / v.k + v.W / 2,
    y: (dx * sa + y1 * ca) / v.k + v.D / 2,
    z: (dy * sb + v.eye * cb) / v.k,
  };
  return {
    at,
    poly(corners) {
      const pts = corners.map(turn);
      const out: number[] = [];
      for (let i = 0; i < pts.length; i++) {
        const p = pts[i]!;
        const q = pts[(i + 1) % pts.length]!;
        if (p[2] <= near) put(out, p);
        if (p[2] <= near !== q[2] <= near) put(out, cut(p, q));
      }
      return out.length >= 6 ? out : null;
    },
    line(from, to) {
      let p = turn(from);
      let q = turn(to);
      if (p[2] > near && q[2] > near) return null;
      if (p[2] > near) p = cut(q, p);
      else if (q[2] > near) q = cut(p, q);
      const out: number[] = [];
      put(out, p);
      put(out, q);
      return out;
    },
    spot(p) {
      const q = turn(p);
      if (q[2] > near) return null;
      const by = v.eye / (v.eye - q[2]);
      return { x: v.ox + q[0] * by, y: v.oy + q[1] * by, by };
    },
    under(x, y, z) {
      // Along the line from the eye through that point of the frame, to where it is as high as z:
      // t is how far along, 0 at the eye and 1 in the frame.
      const [sx, sy] = [x - v.ox, y - v.oy];
      const t = (v.eye * cb + dy * sb - z * v.k) / (sy * sb + v.eye * cb);
      if (!(t > 0) || !Number.isFinite(t)) return null;
      const [px, py, pz] = [sx * t - dx, sy * t - dy, v.eye * (1 - t)];
      const along = py * cb + pz * sb;
      return [(px * ca + along * sa) / v.k + v.W / 2, (along * ca - px * sa) / v.k + v.D / 2, z];
    },
  };
}

// nearer tells which of two boxes can hide the other from the eye: 1 when b can hide a, -1 when a
// can hide b, 0 when neither can. Two boxes apart along an axis have a plane between them, and
// the one on the eye's side of it is the one in front; with the eye in the gap, or in front
// along one axis and behind along the other, no line of sight passes through both.
function nearer(a: Block, b: Block, eye: { x: number; y: number }): -1 | 0 | 1 {
  let x: -1 | 0 | 1 | null = null;
  if (b.x0 >= a.x1) x = eye.x >= b.x0 ? 1 : eye.x <= a.x1 ? -1 : 0;
  else if (a.x0 >= b.x1) x = eye.x >= a.x0 ? -1 : eye.x <= b.x1 ? 1 : 0;
  let y: -1 | 0 | 1 | null = null;
  if (b.y0 >= a.y1) y = eye.y >= b.y0 ? 1 : eye.y <= a.y1 ? -1 : 0;
  else if (a.y0 >= b.y1) y = eye.y >= a.y0 ? -1 : eye.y <= b.y1 ? 1 : 0;
  if (x === null) return y ?? 0;
  if (y === null) return x;
  return x === y ? x : 0;
}

// backToFront is the order to draw boxes in so that each covers what it hides: every box after
// all the boxes it can hide. Sorting by distance does not give it (a long wall's middle can be
// farther than a rack it stands in front of), so each box first draws those behind it.
export function backToFront(blocks: Block[], eye: { x: number; y: number }): number[] {
  const n = blocks.length;
  const out: number[] = [];
  const seen = new Uint8Array(n);
  // next[i] is how far box i has looked for boxes behind it. A stack of its own, as a hall's
  // worth of racks, each behind the next, would be as many calls deep.
  const next = new Uint32Array(n);
  for (let root = 0; root < n; root++) {
    if (seen[root]) continue;
    seen[root] = 1;
    const stack = [root];
    while (stack.length) {
      const i = stack[stack.length - 1]!;
      let deeper = false;
      while (next[i]! < n) {
        const j = next[i]!++;
        if (!seen[j] && nearer(blocks[j]!, blocks[i]!, eye) === 1) {
          seen[j] = 1;
          stack.push(j);
          deeper = true;
          break;
        }
      }
      if (deeper) continue;
      stack.pop();
      out.push(i);
    }
  }
  return out;
}

// inside is whether a point is in a polygon ([x, y, x, y, ...]).
export function inside(poly: number[], x: number, y: number): boolean {
  let hit = false;
  for (let i = 0, j = poly.length - 2; i < poly.length; j = i, i += 2) {
    const xi = poly[i]!;
    const yi = poly[i + 1]!;
    const xj = poly[j]!;
    const yj = poly[j + 1]!;
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) hit = !hit;
  }
  return hit;
}
