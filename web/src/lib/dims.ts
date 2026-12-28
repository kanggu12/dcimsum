// The lengths written along the sides of a plan, as a draughtsman writes them: a line from wall to
// wall, cut where the rows of racks begin and end, with the length of each part on it. So one reads
// off the drawing how wide an aisle is and how far a row stands from the wall. The server draws the
// same on the plan it exports (internal/plandraw/dims.go), and both are held to the same cases.
// Pure functions, with a test.
import type { Box } from "./floor";

// Run is a part of a side of the room, in millimetres from its corner: full where racks stand, and
// free floor where none does.
export type Run = { from: number; to: number; full: boolean };

// TOUCH is how far apart two racks may stand and still be one row, in millimetres: a finger, which
// is how racks are set out, and less than anyone walks through.
const TOUCH = 50;

// withInRow is the racks of a room with the cooling units that stand in a row among them, side by side
// with one and no deeper than it: the floor such a unit takes is the row's. One at a wall is not.
export function withInRow(racks: readonly Box[], cooling: readonly Box[]): Box[] {
  const row = [...racks];
  const beside = (at: number, long: number, of: number, its: number) => Math.max(at - of - its, of - at - long) <= TOUCH;
  const within = (at: number, long: number, of: number, its: number) => at >= of - TOUCH && at + long <= of + its + TOUCH;
  const joins = (u: Box) => row.some((r) => (beside(u.x, u.w, r.x, r.w) && within(u.y, u.d, r.y, r.d)) || (beside(u.y, u.d, r.y, r.d) && within(u.x, u.w, r.x, r.w)));
  // Again for as long as one joins: two units may stand next to one another.
  for (let left = [...cooling]; ; ) {
    const now = left.filter(joins);
    if (!now.length) return row;
    row.push(...now);
    left = left.filter((u) => !now.includes(u));
  }
}

// chainOf cuts a side of the room, long as it is, where the boxes seen from it begin and end. It is
// empty where the only part is the whole side, which has a line of its own.
export function chainOf(boxes: readonly Box[], long: number, axis: "x" | "y"): Run[] {
  // What of each box lies along the side. One that sticks out of the room is cut at its wall.
  const spans = boxes
    .map((b) => (axis === "x" ? [b.x, b.x + b.w] : [b.y, b.y + b.d]).map((v) => Math.max(0, Math.min(long, v))) as [number, number])
    .filter(([lo, hi]) => hi - lo >= 1)
    .sort((a, b) => a[0] - b[0]);
  // Racks that touch, or stand one behind the other, are one part.
  const full: [number, number][] = [];
  for (const [lo, hi] of spans) {
    const last = full.at(-1);
    if (last && lo <= last[1] + TOUCH) last[1] = Math.max(last[1], hi);
    else full.push([lo, hi]);
  }
  const out: Run[] = [];
  let at = 0;
  for (const [lo, hi] of full) {
    // A millimetre between a rack and the wall is where someone's hand let go of it.
    if (lo - at >= 1) out.push({ from: at, to: lo, full: false });
    else if (out.length) out.at(-1)!.to = lo;
    out.push({ from: lo - at >= 1 ? lo : at, to: hi, full: true });
    at = hi;
  }
  if (long - at >= 1) out.push({ from: at, to: long, full: false });
  else if (out.length) out.at(-1)!.to = long;
  return out.length > 1 ? out : [];
}

// millimetres is a length as a drawing has it: whole millimetres without the unit, with a comma at
// the thousands, in every language.
export const millimetres = (mm: number): string => String(Math.round(mm)).replace(/\B(?=(\d{3})+$)/g, ",");

// Letter is the number of a part: its middle and its width on the screen, and the side of the line it
// stands on; none where there is no room for it at either.
export type Letter = Run & { text: string; at: number; wide: number; side: "over" | "under" | "" };

// APART is what numbers beside one another keep between them, in pixels.
const APART = 5;
// CLEAR is what one keeps from the line at the end of a side.
const CLEAR = 4;

// lettered places the numbers of a chain drawn at s pixels a millimetre, in letters of a width: over
// the line where the part is long enough, or else on its other side where no other number is. The
// free floor comes first: the racks of a room are mostly alike, and its aisles are what is asked for.
export function lettered(chain: readonly Run[], s: number, letter: number): Letter[] {
  const out: Letter[] = chain.map((r) => {
    const text = millimetres(r.to - r.from);
    return { ...r, text, at: ((r.from + r.to) / 2) * s, wide: text.length * letter, side: (r.to - r.from) * s >= text.length * letter + APART ? "over" : "" };
  });
  const under: Letter[] = [];
  const end = (chain.at(-1)?.to ?? 0) * s;
  for (const l of [...out].sort((a, b) => Number(a.full) - Number(b.full) || a.from - b.from)) {
    if (l.side) continue;
    // Beside a wall it keeps clear of the line that the whole length ends on there.
    const room = l.wide / 2 + CLEAR;
    if (end >= 2 * room) l.at = Math.min(Math.max(l.at, room), end - room);
    if (under.some((u) => Math.abs(u.at - l.at) < (u.wide + l.wide) / 2 + APART)) continue;
    l.side = "under";
    under.push(l);
  }
  return out;
}

// readable is whether a chain says enough to be drawn: at least half of its parts have their number.
// The others, and a whole hall seen from far, are left to a closer look.
export const readable = (letters: readonly Letter[]): boolean => letters.length > 0 && letters.filter((l) => l.side).length * 2 >= letters.length;
