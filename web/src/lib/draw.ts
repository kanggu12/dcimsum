// The arithmetic of drawing a plan: rows of racks from one drag, names that follow on, snapping
// to what already stands there, distances, resizing, lining up. Pure functions in millimetres, on
// boxes (the floor a thing covers once turned), so that each can be tested without a browser.
import { millimetres } from "./dims";
import { bounds, clamp, overlaps, snap, turned, within, type Box, type Ground, type Pos, type Size } from "./floor";

export type Point = { x: number; y: number };
// Rotation is a quarter turn; the front of a rack faces down the plan at 0, left at 90, up at
// 180 and right at 270 (floor.ts).
export type Rotation = 0 | 90 | 180 | 270;

// posOfBox is the stored place of a thing of the given size that covers box b when turned.
export function posOfBox(b: Box, s: Size, rotation: number): Pos {
  const cx = b.x + b.w / 2;
  const cy = b.y + b.d / 2;
  return { x: cx - s.w / 2, y: cy - s.d / 2, rotation };
}

// coverOf is the size of the floor a thing covers once turned, and sizeOf the way back.
export const coverOf = (s: Size, rotation: number): Size => (turned(rotation) ? { w: s.d, d: s.w } : s);
export const sizeOf = coverOf;

// Names

// rowLabel is the row a rack's name says it stands in: what comes before its number, without the
// mark between them ("A" of A01, "R1" of R1-07); none for a name that does not end in a number,
// nor for more than a row's name may hold (50): a whole address before the number is no row.
export function rowLabel(name: string): string {
  const row = /^(.*?)[\s._-]*\d+$/.exec(name)?.[1] ?? "";
  return row.length > 50 ? "" : row;
}

// A number in a name may be longer than a double counts exactly (an asset tag of 17 digits), so
// it is counted whole. A name is cut to the 100 letters the server takes, in front of its number.
const counted = (digits: string, n: number) => String(BigInt(digits) + BigInt(n)).padStart(digits.length, "0");
const fitted = (front: string, end: string) => front.slice(0, Math.max(0, 100 - end.length)) + end;

// follow is the name n steps after one: the number at its end counts up and keeps its width.
// A name without a number gets one from its second on.
export function follow(name: string, n: number): string {
  const m = /^(.*?)(\d+)$/.exec(name);
  if (m) return fitted(m[1]!, counted(m[2]!, n));
  return n === 0 ? name : fitted(name, `${/[\s._-]$/.test(name) || !name ? "" : "-"}${n + 1}`);
}

// nameRun is n names from the first one on that nobody has yet: taken ones are stepped over.
// The set holds names in lower case, as the server counts A01 and a01 as one.
export function nameRun(first: string, n: number, taken: ReadonlySet<string>): string[] {
  const out: string[] = [];
  for (let i = 0; out.length < n && i < n + taken.size + 1; i++) {
    const name = follow(first, i);
    if (!taken.has(name.toLowerCase())) out.push(name);
  }
  return out;
}

// nextLetters is the letters after some, as columns are counted: A to B, Z to AA, in the case
// they were written in.
function nextLetters(s: string): string {
  const up = s.toUpperCase();
  let i = up.length - 1;
  let out = "";
  for (; i >= 0; i--) {
    if (up[i] !== "Z") {
      out = String.fromCharCode(up.charCodeAt(i) + 1) + out;
      break;
    }
    out = "A" + out;
  }
  out = i < 0 ? "A" + out : up.slice(0, i) + out;
  return s === s.toLowerCase() ? out.toLowerCase() : out;
}

// nextRow is the first name of the row after the one a name stands in: the letters or the number
// just before its own number count up, and the count starts again ("A12" to "B01", "R1-12" to
// "R2-01"). A row someone has begun is stepped over. Letters are a row when they are counted as
// rows are, A to Z and then AA, or BB to CC: those of "Rack-01" are a word, and RACL is no row
// after it. Empty when the name says no row.
export function nextRow(name: string, taken: ReadonlySet<string>): string {
  const m = /^(.*?)([\s._-]*)(\d+)$/.exec(name);
  const row = m && /^(.*?)([A-Za-z]+|\d+)$/.exec(m[1]!);
  if (!m || !row) return "";
  let part = row[2]!;
  const twice = (s: string) => /^([b-y])\1$/i.test(s);
  if (!/^(\d+|[a-z]|a[a-z])$/i.test(part) && !twice(part)) return "";
  const begun = (prefix: string) => [...taken].some((t) => t.startsWith(prefix.toLowerCase()) && /^\d+$/.test(t.slice(prefix.length)));
  for (let i = 0; i < 1000; i++) {
    part = /\d/.test(part) ? counted(part, 1) : twice(part) ? nextLetters(part[0]!).repeat(2) : nextLetters(part);
    const prefix = row[1]! + part + m[2]!;
    if (!begun(prefix)) return prefix + "1".padStart(m[3]!.length, "0");
  }
  return "";
}

// copyNames names the copies of some racks, in their order. Names nobody has here stay as they
// are: racks cut from one room and put down in another are the same racks. Otherwise a copied row
// becomes the next row with the numbers it had; one rack, or a mixture, takes the next free name
// after each.
export function copyNames(names: string[], taken: ReadonlySet<string>): string[] {
  if (!names.some((n) => taken.has(n.toLowerCase()))) return names;
  const rows = new Set(names.map(rowLabel));
  const first = names[0];
  if (first !== undefined && names.length > 1 && rows.size === 1 && !rows.has("")) {
    const start = nextRow(first, taken);
    if (start) {
      const prefix = start.replace(/\d+$/, "");
      return names.map((n) => prefix + /\d+$/.exec(n)![0]);
    }
  }
  const used = new Set(taken);
  return names.map((n) => {
    const [next = `${n}-2`] = nameRun(n, 1, used);
    used.add(next.toLowerCase());
    return next;
  });
}

// Rows of racks

// Row is how racks are laid out by one drag: their size, the way their fronts face, the space
// between two in a row and the aisle between two rows.
// pair is whether every second row is turned to face the one before it.
export type RowOptions = { size: Size; rotation: Rotation; gap: number; aisle: number; pair?: boolean };
export type Placed = { box: Box; rotation: Rotation; row: number; n: number };

// layRows is the racks a drag from one point to another draws. Dragged along, they stand side by
// side from where the drag began, as many as it is long. Dragged across as well, they make rows
// with an aisle between, every second one turned to face the one before it, as cold aisles are
// set out, unless the options say otherwise. The way of the drag decides which way a single row runs; the fronts stay on the side
// the options say, as far as that row allows.
export function layRows(from: Point, to: Point, o: RowOptions, room: Box): Placed[] {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  const pitch = o.size.w + o.gap;
  // The run of a row: along x when the fronts face up or down. A drag clearly the other way
  // turns the row, so that one can be drawn down the plan without choosing it first.
  let rotation = o.rotation;
  const alongX = () => !turned(rotation);
  const [run, off] = alongX() ? [dx, dy] : [dy, dx];
  if (Math.abs(run) < pitch * 0.75 && Math.abs(off) > pitch * 1.25) rotation = ((rotation + 90) % 360) as Rotation;
  const across = alongX();
  const cover = coverOf(o.size, rotation);
  const step = across ? cover.w + o.gap : cover.d + o.gap;
  const depth = (across ? cover.d : cover.w) + o.aisle;
  const along = across ? dx : dy;
  const over = across ? dy : dx;
  // One more rack for each whole rack the drag goes past the middle of the first.
  const many = 1 + Math.round(Math.abs(along) / step);
  // A second row only once the drag is well into it: a hand does not draw a straight line.
  const rows = 1 + Math.floor((Math.abs(over) + depth * 0.35) / depth);
  const way = along < 0 ? -1 : 1;
  const down = over < 0 ? -1 : 1;
  const first: Box = { x: from.x - cover.w / 2, y: from.y - cover.d / 2, ...cover };
  const out: Placed[] = [];
  for (let r = 0; r < rows; r++) {
    for (let i = 0; i < many; i++) {
      const a = i * step * way;
      const b = r * depth * down;
      const box = { ...first, x: first.x + (across ? a : b), y: first.y + (across ? b : a) };
      // What would stand outside the room is not drawn: a row ends at the wall.
      if (!within(shrink(box), room)) continue;
      out.push({ box, rotation: r % 2 && o.pair !== false ? (((rotation + 180) % 360) as Rotation) : rotation, row: r, n: i });
    }
  }
  return out;
}

// shrink takes half a millimetre off each side, so that a thing exactly against a wall is inside.
const shrink = (b: Box): Box => ({ x: b.x + 0.5, y: b.y + 0.5, w: b.w - 1, d: b.d - 1 });

// Snapping

// Guide is a line along which two things are in line, to be drawn while one of them is held:
// down the plan at x, or across it at y, from one end to the other.
export type Guide = { axis: "x" | "y"; at: number; from: number; to: number };
export type Snapped = { dx: number; dy: number; guides: Guide[] };

// snapBox moves a box to the nearest edge of something near, or else to the grid. An edge counts
// within the reach given; both flush (its left to the other's right) and in line (left to left).
export function snapBox(b: Box, others: Box[], room: Ground, grid: number, reach: number): Snapped {
  const near = [...others, room];
  const pull = (axis: "x" | "y") => {
    const lo = axis === "x" ? b.x : b.y;
    const hi = axis === "x" ? b.x + b.w : b.y + b.d;
    let best: { d: number; at: number } | null = null;
    for (const o of near) {
      const edges = axis === "x" ? [o.x, o.x + o.w] : [o.y, o.y + o.d];
      for (const at of edges) {
        for (const mine of [lo, hi]) {
          const d = at - mine;
          if (Math.abs(d) <= reach && (!best || Math.abs(d) < Math.abs(best.d))) best = { d, at };
        }
      }
    }
    return best ?? { d: snap(lo, grid, axis === "x" ? room.gx : room.gy) - lo, at: null };
  };
  const px = pull("x");
  const py = pull("y");
  const moved = { ...b, x: b.x + px.d, y: b.y + py.d };
  return { dx: px.d, dy: py.d, guides: guidesOf(moved, others) };
}

// snapAt moves a single coordinate to the nearest edge on its axis within reach, or to the grid.
export function snapAt(v: number, axis: "x" | "y", others: Box[], room: Ground, grid: number, reach: number): number {
  let best = Infinity;
  for (const o of [...others, room]) {
    for (const at of axis === "x" ? [o.x, o.x + o.w] : [o.y, o.y + o.d]) {
      if (Math.abs(at - v) <= reach && Math.abs(at - v) < Math.abs(best)) best = at - v;
    }
  }
  return Number.isFinite(best) ? v + best : snap(v, grid, axis === "x" ? room.gx : room.gy);
}

// guidesOf is the lines on which a box's edges are in line with those of others: one for each
// edge that is, as long as the things it joins.
export function guidesOf(b: Box, others: Box[]): Guide[] {
  const out: Guide[] = [];
  const eq = (a: number, c: number) => Math.abs(a - c) < 0.6;
  const add = (axis: "x" | "y", at: number) => {
    let from = axis === "x" ? b.y : b.x;
    let to = axis === "x" ? b.y + b.d : b.x + b.w;
    let met = false;
    for (const o of others) {
      const hit = axis === "x" ? eq(o.x, at) || eq(o.x + o.w, at) : eq(o.y, at) || eq(o.y + o.d, at);
      if (!hit) continue;
      const lo = axis === "x" ? o.y : o.x;
      const hi = axis === "x" ? o.y + o.d : o.x + o.w;
      // One that only touches it needs no line to show that they are in line.
      if (lo <= to + 0.6 && from <= hi + 0.6) continue;
      met = true;
      from = Math.min(from, lo);
      to = Math.max(to, hi);
    }
    if (met) out.push({ axis, at, from, to });
  };
  add("x", b.x);
  add("x", b.x + b.w);
  add("y", b.y);
  add("y", b.y + b.d);
  return out;
}

// Distances

// Gap is the free floor between a box and what is next to it on one side, or the wall.
// wall is whether nothing stands between it and the wall of the room.
export type Gap = { side: "left" | "right" | "top" | "bottom"; mm: number; wall: boolean; from: Point; to: Point };

// gapTo is how far a thing has to move for the free floor at one of its sides to be so long.
export function gapTo(g: Gap, mm: number): Point {
  const by = g.side === "left" || g.side === "top" ? mm - g.mm : g.mm - mm;
  return g.side === "left" || g.side === "right" ? { x: by, y: 0 } : { x: 0, y: by };
}

// holdIn is how far a box has to move to lie inside the room: nothing for one that does. One
// longer than the room is wide stands at its left and top wall.
export function holdIn(b: Box, room: Box): Point {
  const one = (lo: number, len: number, from: number, all: number) => Math.max(from, Math.min(lo, from + all - len)) - lo;
  return { x: one(b.x, b.w, room.x, room.w), y: one(b.y, b.d, room.y, room.d) };
}
// keptIn is the box where the walls hold it.
export function keptIn(b: Box, room: Box): Box {
  const by = holdIn(b, room);
  return { ...b, x: b.x + by.x, y: b.y + by.y };
}

// inWall is a door in the wall it is held at: turned so that its opening is in the wall, and up
// against it, as far along it as it is held. It is null for one held out on the floor, farther than
// a door's depth from every wall, where it stands as it is turned. In a corner, with two walls as
// near, the way it is turned already counts. drawn are the walls drawn inside the room: one of them
// takes the door as the room's own do, on the side it is held at.
export function inWall(b: Box, s: Size, rotation: number, room: Box, drawn: Box[] = []): { box: Box; rotation: Rotation } | null {
  const c = { x: b.x + b.w / 2, y: b.y + b.d / 2 };
  let inner: { box: Box; rotation: Rotation; far: number } | null = null;
  for (const w of drawn) {
    const level = w.w >= w.d;
    const [along, from, long] = level ? [c.x, w.x, w.w] : [c.y, w.y, w.d];
    // A wall shorter than the door holds none, and one the door is held past the end of is not meant.
    if (long < s.w || along < from || along > from + long) continue;
    const [at, lo, hi] = level ? [c.y, w.y, w.y + w.d] : [c.x, w.x, w.x + w.w];
    const far = Math.max(lo - at, at - hi, 0);
    if (far > s.d || (inner && inner.far <= far)) continue;
    // The side before the wall and the one after it, each with the turn that opens into the wall.
    // Held on the wall itself the door keeps the side it has, or else takes the nearer.
    const turns: [Rotation, Rotation] = level ? [0, 180] : [270, 90];
    let second = at > hi || (at >= lo && (turns.includes(rotation as Rotation) ? rotation === turns[1] : at > (lo + hi) / 2));
    // Where the room ends right behind the wall, the door goes to the other side.
    const [start, end] = level ? [room.y, room.y + room.d] : [room.x, room.x + room.w];
    if (second ? hi + s.d > end : lo - s.d < start) second = !second;
    if (second ? hi + s.d > end : lo - s.d < start) continue;
    const place = Math.max(from, Math.min(along - s.w / 2, from + long - s.w));
    const off = second ? hi : lo - s.d;
    inner = { far, rotation: turns[second ? 1 : 0], box: level ? { x: place, y: off, w: s.w, d: s.d } : { x: off, y: place, w: s.d, d: s.w } };
  }
  const walls: [Rotation, number][] = [
    [0, room.y + room.d - c.y],
    [90, c.x - room.x],
    [180, c.y - room.y],
    [270, room.x + room.w - c.x],
  ];
  const near = walls.reduce((a, w) => (w[1] < a[1] - 1 || (Math.abs(w[1] - a[1]) <= 1 && w[0] === rotation) ? w : a));
  if (inner && inner.far <= near[1]) return { box: inner.box, rotation: inner.rotation };
  if (near[1] > s.d) return null;
  const turn = near[0];
  const cover = coverOf(s, turn);
  const box = keptIn({ x: c.x - cover.w / 2, y: c.y - cover.d / 2, w: cover.w, d: cover.d }, room);
  if (turn === 0) box.y = room.y + room.d - cover.d;
  if (turn === 90) box.x = room.x;
  if (turn === 180) box.y = room.y;
  if (turn === 270) box.x = room.x + room.w - cover.w;
  return { box, rotation: turn };
}

// gapsIn are the openings of doors in a wall that is drawn inside the room: as wide as each door
// whose front edge lies on the wall, and as thick as the wall.
export function gapsIn(wall: Box, doors: { box: Box; rotation: number }[]): Box[] {
  const level = wall.w >= wall.d;
  return doors.flatMap(({ box: b, rotation }) => {
    if ((rotation % 180 === 0) !== level) return [];
    const front = rotation === 0 ? b.y + b.d : rotation === 180 ? b.y : rotation === 90 ? b.x : b.x + b.w;
    const [lo, hi] = level ? [wall.y, wall.y + wall.d] : [wall.x, wall.x + wall.w];
    // As near as for the room's own walls.
    if (front < lo - 60 || front > hi + 60) return [];
    const from = level ? Math.max(b.x, wall.x) : Math.max(b.y, wall.y);
    const to = level ? Math.min(b.x + b.w, wall.x + wall.w) : Math.min(b.y + b.d, wall.y + wall.d);
    if (to - from < 1) return [];
    return [level ? { x: from, y: wall.y, w: to - from, d: wall.d } : { x: wall.x, y: from, w: wall.w, d: to - from }];
  });
}

// besideGaps is what is left of a wall between its openings.
export function besideGaps(wall: Box, gaps: Box[]): Box[] {
  const level = wall.w >= wall.d;
  const [start, end] = level ? [wall.x, wall.x + wall.w] : [wall.y, wall.y + wall.d];
  const out: Box[] = [];
  let at = start;
  const put = (to: number) => to - at > 0.5 && out.push(level ? { ...wall, x: at, w: to - at } : { ...wall, y: at, d: to - at });
  for (const g of [...gaps].sort((a, b) => (level ? a.x - b.x : a.y - b.y))) {
    const [from, to] = level ? [g.x, g.x + g.w] : [g.y, g.y + g.d];
    put(from);
    at = Math.max(at, to);
  }
  put(end);
  return out;
}

// wallSpot is the free place in a wall for a door nearest a point: along each wall both ways from
// where the point is, a step at a time.
export function wallSpot(s: Size, near: Point, room: Ground, taken: Box[], step: number): Box | null {
  const free = (b: Box) => !taken.some((o) => overlaps(b, o));
  let best: { box: Box; far: number } | null = null;
  for (const turn of [0, 90, 180, 270] as const) {
    const cover = coverOf(s, turn);
    const along = turned(turn);
    for (let i = 0; i * step <= (along ? room.d : room.w); i++) {
      const spots = [i * step, -i * step].map((by) =>
        keptIn({ x: turn === 90 ? room.x : turn === 270 ? room.x + room.w - cover.w : snap(near.x - cover.w / 2, step, room.gx) + by, y: turn === 180 ? room.y : turn === 0 ? room.y + room.d - cover.d : snap(near.y - cover.d / 2, step, room.gy) + by, w: cover.w, d: cover.d }, room),
      );
      const box = spots.find(free);
      if (!box) continue;
      const far = Math.hypot(box.x + cover.w / 2 - near.x, box.y + cover.d / 2 - near.y);
      if (!best || far < best.far) best = { box, far };
      break;
    }
  }
  return best?.box ?? null;
}

// gapsOf measures from a box to the nearest thing on each side. Nothing is given for a side where
// it touches or lies over something, nor for one that is outside the room.
export function gapsOf(b: Box, others: Box[], room: Box): Gap[] {
  const out: Gap[] = [];
  const side = (name: Gap["side"]) => {
    const lies = name === "left" || name === "right";
    const back = name === "left" || name === "top";
    const edge = name === "left" ? b.x : name === "right" ? b.x + b.w : name === "top" ? b.y : b.y + b.d;
    let far = name === "left" ? room.x : name === "right" ? room.x + room.w : name === "top" ? room.y : room.y + room.d;
    let met: Box | null = null;
    for (const o of others) {
      // Only what stands in the way, not what passes beside it.
      if (lies ? o.y + o.d <= b.y + 0.5 || o.y >= b.y + b.d - 0.5 : o.x + o.w <= b.x + 0.5 || o.x >= b.x + b.w - 0.5) continue;
      const at = name === "left" ? o.x + o.w : name === "right" ? o.x : name === "top" ? o.y + o.d : o.y;
      if (overlaps(shrink(b), o)) continue;
      if (back ? at <= edge + 0.5 && at > far : at >= edge - 0.5 && at < far) {
        far = at;
        met = o;
      }
    }
    const mm = back ? edge - far : far - edge;
    if (mm < 1) return;
    // The line stands in the middle of what the two share, or of the box itself against a wall.
    const lo = lies ? Math.max(b.y, met?.y ?? b.y) : Math.max(b.x, met?.x ?? b.x);
    const hi = lies ? Math.min(b.y + b.d, met ? met.y + met.d : b.y + b.d) : Math.min(b.x + b.w, met ? met.x + met.w : b.x + b.w);
    const mid = (lo + hi) / 2;
    out.push({ side: name, mm: Math.round(mm), wall: !met, from: lies ? { x: edge, y: mid } : { x: mid, y: edge }, to: lies ? { x: far, y: mid } : { x: mid, y: far } });
  };
  side("left");
  side("right");
  side("top");
  side("bottom");
  return out;
}

// lengthText is a length on the plan with its unit: in millimetres, as the lengths beside the walls and
// the fields of the panel have it, so that one can be typed as it is read.
export const lengthText = (mm: number): string => `${millimetres(Math.abs(mm))} mm`;

// scaleText is what the bar of the scale is long, always a round length: metres from one metre on.
export const scaleText = (mm: number): string => (mm >= 1000 ? `${mm / 1000} m` : `${mm} mm`);

// scaleBar is the length a scale bar shows at s pixels a millimetre, a round one of 1, 2 or 5, and
// how long it is drawn: as long as it can be within most pixels.
export function scaleBar(s: number, most = 110): { mm: number; px: number } {
  const ten = 10 ** Math.floor(Math.log10(most / s));
  const mm = [5, 2, 1].map((k) => k * ten).find((v) => v * s <= most) ?? ten;
  return { mm, px: mm * s };
}

// Walls and areas

// wallBox is a wall of a thickness drawn from one point to another: straight, along the longer
// way of the drag, its middle on the line that was drawn and the whole of it inside the room.
export function wallBox(from: Point, to: Point, thick: number, room: Box): Box {
  const across = Math.abs(to.x - from.x) >= Math.abs(to.y - from.y);
  const lo = across ? Math.min(from.x, to.x) : Math.min(from.y, to.y);
  const hi = across ? Math.max(from.x, to.x) : Math.max(from.y, to.y);
  const len = Math.max(hi - lo, thick);
  const t = Math.min(thick, across ? room.d : room.w);
  return across
    ? { x: lo, y: clamp(from.y - t / 2, room.y, room.y + room.d - t), w: len, d: t }
    : { x: clamp(from.x - t / 2, room.x, room.x + room.w - t), y: lo, w: t, d: len };
}

// spanBox is the box between two points, at least min on each side.
export function spanBox(a: Point, b: Point, min: number): Box {
  return { x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), w: Math.max(min, Math.abs(a.x - b.x)), d: Math.max(min, Math.abs(a.y - b.y)) };
}

// Resizing

// Handle is a corner or side of a box, by the points of the compass.
export const handles = ["nw", "n", "ne", "e", "se", "s", "sw", "w"] as const;
export type Handle = (typeof handles)[number];

// handleAt is where a handle of a box is.
export function handleAt(b: Box, h: Handle): Point {
  return {
    x: h.includes("w") ? b.x : h.includes("e") ? b.x + b.w : b.x + b.w / 2,
    y: h.includes("n") ? b.y : h.includes("s") ? b.y + b.d : b.y + b.d / 2,
  };
}

// resizeBox drags one handle of a box to a point: the sides it holds move there, the others stay.
// It never turns inside out: at least min stays on each side.
export function resizeBox(b: Box, h: Handle, to: Point, min: number): Box {
  let x0 = b.x;
  let y0 = b.y;
  let x1 = b.x + b.w;
  let y1 = b.y + b.d;
  if (h.includes("w")) x0 = Math.min(to.x, x1 - min);
  if (h.includes("e")) x1 = Math.max(to.x, x0 + min);
  if (h.includes("n")) y0 = Math.min(to.y, y1 - min);
  if (h.includes("s")) y1 = Math.max(to.y, y0 + min);
  return { x: x0, y: y0, w: x1 - x0, d: y1 - y0 };
}

// Lining up

export const alignments = ["left", "center", "right", "top", "middle", "bottom"] as const;
export type Align = (typeof alignments)[number];

// alignBoxes is how far each box moves to stand on one line with the others.
export function alignBoxes(boxes: Box[], how: Align): Point[] {
  const g = bounds(boxes);
  if (!g) return [];
  return boxes.map((b) => {
    switch (how) {
      case "left":
        return { x: g.x - b.x, y: 0 };
      case "center":
        return { x: g.x + g.w / 2 - (b.x + b.w / 2), y: 0 };
      case "right":
        return { x: g.x + g.w - (b.x + b.w), y: 0 };
      case "top":
        return { x: 0, y: g.y - b.y };
      case "middle":
        return { x: 0, y: g.y + g.d / 2 - (b.y + b.d / 2) };
      default:
        return { x: 0, y: g.y + g.d - (b.y + b.d) };
    }
  });
}

// acrossRun is whether things stand more along x than down the plan: the way their row runs.
export function acrossRun(boxes: Box[]): boolean {
  const mid = bounds(boxes.map((b) => ({ x: b.x + b.w / 2, y: b.y + b.d / 2, w: 0, d: 0 })));
  return !mid || mid.w >= mid.d;
}

// spread moves boxes along their run so that the spaces between them are all the same: those at
// the two ends stay. With a space given they close up to it from the first one on.
export function spread(boxes: Box[], gap?: number): Point[] {
  const across = acrossRun(boxes);
  const lo = (b: Box) => (across ? b.x : b.y);
  const len = (b: Box) => (across ? b.w : b.d);
  const order = boxes.map((_, i) => i).sort((a, b) => lo(boxes[a]!) - lo(boxes[b]!));
  const first = boxes[order[0]!];
  const last = boxes[order.at(-1)!];
  if (!first || !last) return [];
  const all = lo(last) + len(last) - lo(first);
  const space = gap ?? (all - boxes.reduce((s, b) => s + len(b), 0)) / Math.max(1, boxes.length - 1);
  const out: Point[] = boxes.map(() => ({ x: 0, y: 0 }));
  let at = lo(first);
  for (const i of order) {
    const d = at - lo(boxes[i]!);
    out[i] = across ? { x: d, y: 0 } : { x: 0, y: d };
    at += len(boxes[i]!) + space;
  }
  return out;
}

// readingOrder is the order in which things are numbered: row by row, each from its start. Things
// whose middles lie within half their depth of each other are one row. Racks stand side by side,
// so which way their rows run is known from how they face; of two short rows far apart the
// places alone say the other way.
export function readingOrder(boxes: Box[], across = acrossRun(boxes)): number[] {
  // The place along the row, and the place across it that says which row.
  const along = (b: Box) => (across ? b.x + b.w / 2 : b.y + b.d / 2);
  const over = (b: Box) => (across ? b.y + b.d / 2 : b.x + b.w / 2);
  const half = (b: Box) => (across ? b.d : b.w) / 2;
  const list = boxes.map((_, i) => i).sort((a, b) => over(boxes[a]!) - over(boxes[b]!));
  const rows: number[][] = [];
  for (const i of list) {
    const row = rows.at(-1);
    const lead = row && boxes[row[0]!]!;
    if (row && lead && over(boxes[i]!) - over(lead) < half(lead)) row.push(i);
    else rows.push([i]);
  }
  return rows.flatMap((r) => r.sort((a, b) => along(boxes[a]!) - along(boxes[b]!)));
}
