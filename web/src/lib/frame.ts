// The plan as it is looked at: as it is stored, or turned by quarters, so that a deep room lies across
// a wide window and its racks are drawn twice as large. Everything that is drawn, pointed at and
// dragged is in the frame that is seen, whose top left corner is (0, 0) as the stored one's is; what
// is stored is turned back on its way to the drawing's draft. Pure functions, with a test.
import { tileName, type Box, type Pos, type Size } from "./floor";

export type Quarter = 0 | 1 | 2 | 3;
type Point = { x: number; y: number };

// Axis is one side of the room as it is seen: how long it is, whether its tiles have letters (the
// stored plan's columns) or numbers (its rows), and whether they count back from its far end.
export type Axis = { long: number; letters: boolean; back: boolean };

export type Frame = {
  // How many quarters it is turned, clockwise.
  turn: Quarter;
  // The room as it is seen, with where the grid of the floor begins in it: turned about, a last
  // column that is no whole tile is the first one.
  room: Box & { gx: number; gy: number };
  tile: number;
  x: Axis;
  y: Axis;
  // see turns what is stored into what is seen, and store turns it back.
  see: (p: Pos, s: Size) => Pos;
  store: (p: Pos, s: Size) => Pos;
  seePoint: (p: Point) => Point;
  storePoint: (p: Point) => Point;
  // away is a way across the floor as it is stored, of one that is seen.
  away: (p: Point) => Point;
};

// quarter turns a point of a room of w by d clockwise with it, and gives where it is then.
function quarter(turn: Quarter, w: number, d: number, { x, y }: Point): Point {
  if (turn === 1) return { x: d - y, y: x };
  if (turn === 2) return { x: w - x, y: d - y };
  if (turn === 3) return { x: y, y: w - x };
  return { x, y };
}

// turned moves a thing with the floor under it. It is stored by its corner before its own turn, and
// turns about its middle.
function turned(turn: Quarter, w: number, d: number, p: Pos, s: Size): Pos {
  if (!turn) return p;
  const c = quarter(turn, w, d, { x: p.x + s.w / 2, y: p.y + s.d / 2 });
  return { x: c.x - s.w / 2, y: c.y - s.d / 2, rotation: (p.rotation + 90 * turn) % 360 };
}

export function frameOf(w: number, d: number, tile: number, turn: Quarter): Frame {
  const back = ((4 - turn) % 4) as Quarter;
  const [seenW, seenD] = turn % 2 ? [d, w] : [w, d];
  const columns = { long: w, letters: true };
  const rows = { long: d, letters: false };
  const x: Axis = turn % 2 ? { ...rows, back: turn === 1 } : { ...columns, back: turn === 2 };
  const y: Axis = turn % 2 ? { ...columns, back: turn === 3 } : { ...rows, back: turn === 2 };
  const storePoint = (p: Point) => quarter(back, seenW, seenD, p);
  const from = storePoint({ x: 0, y: 0 });
  return {
    turn,
    room: { x: 0, y: 0, w: seenW, d: seenD, gx: x.back ? x.long % tile : 0, gy: y.back ? y.long % tile : 0 },
    tile,
    x,
    y,
    see: (p, s) => turned(turn, w, d, p, s),
    store: (p, s) => turned(back, seenW, seenD, p, s),
    seePoint: (p) => quarter(turn, w, d, p),
    storePoint,
    away: (p) => {
      const to = storePoint(p);
      return { x: to.x - from.x, y: to.y - from.y };
    },
  };
}

// tilesOf is how many tiles lie along a side, the last one cut where the room ends in it.
export const tilesOf = (a: Axis, tile: number): number => Math.ceil(a.long / tile - 1e-6);

// spanOf is where the tile of a number is along a side, from one edge to the other, and nameOfTile what
// it is called: A, B and on for the columns, 1, 2 and on for the rows, whichever way they are seen.
export function spanOf(a: Axis, tile: number, i: number): [number, number] {
  const [lo, hi] = [i * tile, Math.min((i + 1) * tile, a.long)];
  return a.back ? [a.long - hi, a.long - lo] : [lo, hi];
}
export const nameOfTile = (a: Axis, i: number): string => (a.letters ? tileName(i) : String(i + 1));
