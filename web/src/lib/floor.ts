// Geometry of a room's plan, in millimetres. Pure functions, so the editor's arithmetic can be
// tested without a browser.
//
// A rack or floor object is stored as the corner with the smallest x and y before it is turned,
// its size, and a turn of 0, 90, 180 or 270 degrees about its middle. Turns go clockwise as seen
// on the plan (y grows down the screen, as in SVG). At 0 the front of a rack faces +y, towards
// the bottom of the plan: a reader of the plan stands in front of it. At 90 it faces -x.

export type Pos = { x: number; y: number; rotation: number };
export type Size = { w: number; d: number };
// Box is an upright rectangle on the floor: what an item covers once it is turned.
export type Box = { x: number; y: number; w: number; d: number };

// turned is whether a turn swaps an item's width and depth on the floor.
export const turned = (rotation: number) => rotation === 90 || rotation === 270;

// footprint is the box an item covers. Turns are quarter turns, so the box stays upright and
// keeps the item's middle.
export function footprint(p: Pos, s: Size): Box {
  const w = turned(p.rotation) ? s.d : s.w;
  const d = turned(p.rotation) ? s.w : s.d;
  return { x: p.x + s.w / 2 - w / 2, y: p.y + s.d / 2 - d / 2, w, d };
}

// atCorner is the stored position that puts the corner of an item's footprint at (x, y).
export function atCorner(p: Pos, s: Size, x: number, y: number): Pos {
  const f = footprint(p, s);
  return { x: p.x + (x - f.x), y: p.y + (y - f.y), rotation: p.rotation };
}

// snap rounds v to the nearest step, counted from where the grid begins.
export function snap(v: number, step: number, from = 0): number {
  return from + Math.round((v - from) / step) * step;
}

// Ground is a room as a box, with where the grid of its floor begins when that is not its corner: on
// a plan that is looked at turned (lib/frame.ts).
export type Ground = Box & { gx?: number; gy?: number };

// overlaps is whether two boxes share some floor; boxes that only touch do not.
export function overlaps(a: Box, b: Box): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.d && b.y < a.y + a.d;
}

// within is whether box a lies wholly inside box b.
export function within(a: Box, b: Box): boolean {
  return a.x >= b.x && a.y >= b.y && a.x + a.w <= b.x + b.w && a.y + a.d <= b.y + b.d;
}

// sticksOut is whether some of a box lies outside another by more than the rounding of a turn: a
// thing 605 mm wide turned about its middle lies half a millimetre past the wall it stands at.
export function sticksOut(a: Box, b: Box): boolean {
  return !within({ x: a.x + 1, y: a.y + 1, w: a.w - 2, d: a.d - 2 }, b);
}

// leftOut is the names of what stood in a room and would stand past its walls once the room has
// another size, in the order given. What stands outside already is not this change's doing.
export function leftOut(things: { name: string; box: Box }[], was: Size, now: Size): string[] {
  const floor = (s: Size): Box => ({ x: 0, y: 0, w: s.w, d: s.d });
  return things.filter((i) => sticksOut(i.box, floor(now)) && !sticksOut(i.box, floor(was))).map((i) => i.name);
}

// bounds is the smallest box around all the boxes; null when there are none.
export function bounds(boxes: Box[]): Box | null {
  if (boxes.length === 0) return null;
  let x0 = Infinity,
    y0 = Infinity,
    x1 = -Infinity,
    y1 = -Infinity;
  for (const b of boxes) {
    x0 = Math.min(x0, b.x);
    y0 = Math.min(y0, b.y);
    x1 = Math.max(x1, b.x + b.w);
    y1 = Math.max(y1, b.y + b.d);
  }
  return { x: x0, y: y0, w: x1 - x0, d: y1 - y0 };
}

// turnGroup turns items a quarter clockwise together, about the middle of their bounds: a row
// of racks turned with R stays a row. Each item's middle moves round the group's middle and
// the item turns with it. One item turns in place.
export function turnGroup(items: { pos: Pos; size: Size }[]): Pos[] {
  const b = bounds(items.map((i) => footprint(i.pos, i.size)));
  if (!b) return [];
  const gx = b.x + b.w / 2;
  const gy = b.y + b.d / 2;
  return items.map(({ pos, size }) => {
    const cx = pos.x + size.w / 2;
    const cy = pos.y + size.d / 2;
    // A clockwise quarter turn with y down takes (dx, dy) to (-dy, dx).
    const nx = gx - (cy - gy);
    const ny = gy + (cx - gx);
    return { x: nx - size.w / 2, y: ny - size.d / 2, rotation: (pos.rotation + 90) % 360 };
  });
}

// snapGroup moves a group so that its lead item's footprint corner sits on the grid, and the
// others keep their places relative to it. Snapping each item on its own would pull a row of
// racks of odd sizes apart.
export function snapGroup(lead: { pos: Pos; size: Size }, step: number): { dx: number; dy: number } {
  const f = footprint(lead.pos, lead.size);
  return { dx: snap(f.x, step) - f.x, dy: snap(f.y, step) - f.y };
}

// View is how the plan is shown: s pixels per millimetre, and where the room's origin is on the
// screen.
export type View = { s: number; tx: number; ty: number };

export const MIN_SCALE = 0.004;
export const MAX_SCALE = 0.6;

// fit is the view that shows the whole box in a viewport of w by h pixels, with a margin.
export function fit(box: Box, w: number, h: number, margin = 48): View {
  const s = clamp(Math.min((w - 2 * margin) / Math.max(box.w, 1), (h - 2 * margin) / Math.max(box.d, 1)), MIN_SCALE, MAX_SCALE);
  return { s, tx: (w - box.w * s) / 2 - box.x * s, ty: (h - box.d * s) / 2 - box.y * s };
}

// zoomAt scales the view by f, keeping the floor point under the screen point (px, py) still.
export function zoomAt(v: View, f: number, px: number, py: number): View {
  const s = clamp(v.s * f, MIN_SCALE, MAX_SCALE);
  const k = s / v.s;
  return { s, tx: px - (px - v.tx) * k, ty: py - (py - v.ty) * k };
}

// toFloor turns a screen point into millimetres on the floor.
export function toFloor(v: View, px: number, py: number): { x: number; y: number } {
  return { x: (px - v.tx) / v.s, y: (py - v.ty) / v.s };
}

export function clamp(v: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, v));
}

// freeSpot finds where a new item of the given size can stand: the grid point nearest to
// (x, y) whose footprint is inside the room and clear of everything in the way. Of two as near,
// the one below or to the right, as one reads on. Null when the room is full.
export function freeSpot(size: Size, x: number, y: number, room: Ground, taken: Box[], step: number): Pos | null {
  const ox = snap(x - size.w / 2, step, room.gx);
  const oy = snap(y - size.d / 2, step, room.gy);
  const fits = (px: number, py: number) => {
    const b = { x: px, y: py, w: size.w, d: size.d };
    return within(b, room) && !taken.some((t) => overlaps(b, t));
  };
  const rings = Math.ceil(Math.max(room.w, room.d) / step) + 1;
  let best: Pos | null = null;
  let least = Infinity;
  // In growing squares. The corner of one is farther than the middle of a side of the next, so it
  // goes on until a whole square is farther than what was found.
  for (let r = 0; r <= rings && r < least; r++) {
    for (let n = 0; n <= 2 * r; n++) {
      // From the middles of the sides outwards.
      const i = n % 2 ? (n + 1) / 2 : -n / 2;
      for (const [dx, dy] of [
        [i, r],
        [r, i],
        [i, -r],
        [-r, i],
      ] as const) {
        const far = Math.hypot(dx, dy);
        if (far >= least || !fits(ox + dx * step, oy + dy * step)) continue;
        least = far;
        best = { x: ox + dx * step, y: oy + dy * step, rotation: 0 };
      }
    }
  }
  return best;
}

// rowSpot finds where the next row of racks can stand, its corner wanted at (x, y): in line with the
// one before it, so that the racks of the rows stand in columns, as near as there is room in front
// of it or behind it; and only where a whole line has none, the nearest free floor. along is
// whether the row runs along x.
export function rowSpot(size: Size, x: number, y: number, along: boolean, room: Ground, taken: Box[], step: number): Pos | null {
  const free = (b: Box) => within(b, room) && !taken.some((t) => overlaps(b, t));
  const far = (along ? room.d : room.w) + (along ? size.d : size.w);
  for (let off = 0; off <= far; off += step) {
    for (const by of off ? [off, -off] : [0]) {
      const b = { x: along ? x : x + by, y: along ? y + by : y, w: size.w, d: size.d };
      if (free(b)) return { x: b.x, y: b.y, rotation: 0 };
    }
  }
  return freeSpot(size, x + size.w / 2, y + size.d / 2, room, taken, step);
}

// nextRack is the rack the arrows go to from one: the nearest in that direction, one more or less
// straight ahead before one off to the side. With none picked yet, the first of the room, at its
// top left; null at the edge.
export function nextRack(racks: { key: string; box: Box }[], from: string | undefined, [dx, dy]: [number, number]): string | null {
  const at = racks.find((r) => r.key === from);
  const mid = (b: Box) => ({ x: b.x + b.w / 2, y: b.y + b.d / 2 });
  let best: string | null = null;
  let least = Infinity;
  for (const r of racks) {
    const m = mid(r.box);
    let far: number;
    if (!at) far = m.y * 1000 + m.x;
    else {
      const a = mid(at.box);
      const ahead = (m.x - a.x) * dx + (m.y - a.y) * dy;
      if (r === at || ahead < 1) continue;
      far = ahead + 3 * Math.abs((m.x - a.x) * dy + (m.y - a.y) * dx);
    }
    if (far < least) {
      least = far;
      best = r.key;
    }
  }
  return best;
}

// frontEdge is the segment of a footprint on the front side of a rack turned by rotation.
export function frontEdge(b: Box, rotation: number): [number, number, number, number] {
  switch (rotation) {
    case 90:
      return [b.x, b.y, b.x, b.y + b.d];
    case 180:
      return [b.x, b.y, b.x + b.w, b.y];
    case 270:
      return [b.x + b.w, b.y, b.x + b.w, b.y + b.d];
    default:
      return [b.x, b.y + b.d, b.x + b.w, b.y + b.d];
  }
}

// gridLines are the positions of lines every step across a length, from 0 up to and with the
// end, for drawing the tiles and the metre lines.
export function gridLines(length: number, step: number): number[] {
  const out: number[] = [];
  for (let v = 0; v <= length + 0.5; v += step) out.push(v);
  return out;
}

// wheelZoom is how much a step of the wheel zooms, a tenth or so for a notch: with Shift three times as fast, to cross a
// hall, and with Alt a quarter, to settle on a rack. A pinch on a trackpad arrives as a wheel with ctrl; its steps are
// small, so they count more, up to a fifth for one: a notch of a mouse with Ctrl held was three times the size at once.
// With Shift some systems turn the wheel sideways.
export function wheelZoom(e: { deltaX: number; deltaY: number; ctrlKey: boolean; shiftKey: boolean; altKey: boolean }): number {
  const by = e.deltaY || (e.shiftKey ? e.deltaX : 0);
  const step = e.ctrlKey ? clamp(by * 0.01, -0.2, 0.2) : clamp(by * 0.0011, -0.35, 0.35);
  return Math.exp(-step * (e.shiftKey ? 3 : e.altKey ? 0.25 : 1));
}

// A zoom goes to its end by a share of what is left in every frame, so that notches that come while it is on its way make
// it go on and not begin again. SOFT is how long it takes for two thirds of the way, in ms, and PINCH the same for fingers,
// which it stays close to.
export const SOFT = 85;
export const PINCH = 30;
// How far it may be behind: a wheel that spins freely was still zooming when the hand had long left it.
const BEHIND = 3;

// aimed is the size that a zoom goes to, from the one it is at and the one it was going to already.
export const aimed = (at: number, goal: number | undefined, by: number, least: number, most: number) => clamp(clamp((goal ?? at) * by, at / BEHIND, at * BEHIND), least, most);

// share is how much of what is left a frame of ms goes; one that came late does not leap over all of it.
export const share = (ms: number, soft: number) => 1 - Math.exp(-Math.min(ms, 160) / soft);

// nearer is the size a frame of ms later, and the goal itself once nobody sees the difference.
export function nearer(at: number, goal: number, ms: number, soft: number): number {
  const next = at * (goal / at) ** share(ms, soft);
  return Math.abs(Math.log(goal / next)) < 0.0008 ? goal : next;
}

// byPad is whether a turn of the wheel is two fingers on a trackpad, which move the plan as they
// move anything else, and not the wheel of a mouse, which zooms it. The browser does not say. What
// only fingers do is to go sideways, and what they did once is kept in was: straight up or down
// they look like a wheel. A notch of a wheel is a whole 120 in the count browsers had before
// pixels, and a few lines high; on a Mac the fingers' is three times their pixels, which are whole.
export function byPad(e: { deltaX: number; deltaY: number; wheelDeltaY?: number; shiftKey: boolean }, was: boolean): boolean {
  const count = e.wheelDeltaY ?? 0;
  const fingers = e.deltaY !== 0 && Number.isInteger(e.deltaY) && count === -3 * e.deltaY;
  const notch = e.deltaX === 0 && count !== 0 && count % 120 === 0 && Math.abs(e.deltaY) >= 40;
  // 40 pixels and 120 are both.
  if (fingers !== notch) return fingers;
  // With Shift some systems turn the wheel of a mouse sideways.
  if (e.deltaX !== 0 && !e.shiftKey) return true;
  return was;
}

// tileName is a column of floor tiles named as a raised floor marks it: A to Z, then AA, AB and
// on, from 0 for the first column.
export function tileName(i: number): string {
  let n = i + 1;
  let out = "";
  while (n > 0) {
    const r = (n - 1) % 26;
    out = String.fromCharCode(65 + r) + out;
    n = Math.floor((n - 1) / 26);
  }
  return out;
}

// clearAlong is how far from the middle of a run the words on it go, long and high as they are: in
// the middle, or else at the end of it that is clear of the racks, or just past an end, still on
// the floor. A cable tray hangs over a row, and its name in the middle lay on the names of the
// racks under it. Null where there is no such place: the racks' names count for more.
export function clearAlong(run: Box, long: number, high: number, racks: Box[], floor: Box): number | null {
  const across = run.w >= run.d;
  const half = (across ? run.w : run.d) / 2;
  const end = half - long / 2 - 8;
  const past = half + long / 2 + 8;
  const clear = (off: number) => {
    const [w, d] = across ? [long, high] : [high, long];
    const words = { x: run.x + run.w / 2 + (across ? off : 0) - w / 2, y: run.y + run.d / 2 + (across ? 0 : off) - d / 2, w, d };
    const inside = words.x >= floor.x && words.y >= floor.y && words.x + w <= floor.x + floor.w && words.y + d <= floor.y + floor.d;
    return inside && !racks.some((r) => overlaps(words, r));
  };
  return [0, ...(end > 0 ? [end, -end] : []), past, -past].find(clear) ?? null;
}

// doorWord is the middle of a door's name, counted from the middle of the door: on the floor that the leaf swings over, as
// far from the leaf as from the arc. The leaf is as thick as leaf, and the name as long and as high as it is. null is where
// it does not go in between them.
export function doorWord(size: Size, rotation: number, leaf: number, long: number, high: number): { x: number; y: number } | null {
  const r = Math.min(size.w, size.d);
  // The leaf stands beside the name, or with the door turned a quarter it lies over or under it.
  const [beside, under] = turned(rotation) ? [0, leaf] : [leaf, 0];
  const v = Math.max(r * 0.3, under + high * 0.9);
  const end = Math.sqrt(Math.max(0, r * r - (v + high / 2) ** 2));
  if (end - beside < long + high * 0.4) return null;
  // The hinge is the corner at the front left before the turn, and the swing goes up and to the right from it.
  const a = (rotation * Math.PI) / 180;
  const at = (x: number, y: number) => [x * Math.cos(a) - y * Math.sin(a), x * Math.sin(a) + y * Math.cos(a)] as const;
  const [hx, hy] = at(-size.w / 2, size.d / 2);
  const [dx, dy] = at(1, -1);
  return { x: hx + (Math.sign(dx) * (beside + end)) / 2, y: hy + Math.sign(dy) * v };
}

// besideOf is where the words of a small thing go, long and high as they are: to its right, or else to the side of it, under
// it or over it, where there is no rack: with the plan turned, the words of a probe in an aisle lay on the rack beside it.
// Where every side has one they stand where they cover the least of them: in a narrow aisle a letter's width at both ends.
export function besideOf(of: Box, long: number, high: number, racks: Box[], floor: Box): Box {
  const [cx, cy] = [of.x + of.w / 2, of.y + of.d / 2];
  const at = (x: number, y: number): Box => ({ x, y, w: long, d: high });
  const sides = [at(of.x + of.w + 4, cy - high / 2), at(of.x - 4 - long, cy - high / 2), at(cx - long / 2, of.y + of.d + 2), at(cx - long / 2, of.y - 2 - high)];
  const inside = (b: Box) => b.x >= floor.x && b.y >= floor.y && b.x + b.w <= floor.x + floor.w && b.y + b.d <= floor.y + floor.d;
  const shared = (a: number, along: number, b: number, other: number) => Math.max(0, Math.min(a + along, b + other) - Math.max(a, b));
  const covered = (b: Box) => racks.reduce((sum, r) => sum + shared(b.x, b.w, r.x, r.w) * shared(b.y, b.d, r.y, r.d), 0);
  let [best, least] = [sides[0]!, Infinity];
  for (const b of sides) {
    const much = inside(b) ? covered(b) : Infinity;
    if (much < least) [best, least] = [b, much];
  }
  return best;
}

// metres shows millimetres as metres with at most two decimals, for the fields of a room's size.
export const metres = (mm: number) => Math.round(mm / 10) / 100;

// sizeOf reads such a field back, in millimetres. One that says what it said at first is the size that is stored (was): a
// room of 6,004 mm was made one of 6,000 by a change of its name, with a rack at its wall outside.
export const sizeOf = (typed: number | null, was?: number): number => (was !== undefined && typed === metres(was) ? was : Math.round((typed ?? 0) * 1000));
