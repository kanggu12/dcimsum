// The first server room, from a few numbers: rows of racks with aisles between, every second row
// turned to face the one before it, as cold aisles are set out. Pure, like lib/floor.ts.
import type { S } from "../api/client";
import { follow, nextRow, rowLabel } from "./draw";
import { footprint, type Box } from "./floor";

// first is the name of the first rack, which the others count on from.
export type Rows = { rows: number; each: number; height: number; first?: string };
export type Rack = Omit<S["RackInput"], "room_id">;

// What is offered: the size of most cabinets, and aisles two tiles wide, in which a door of a rack
// opens and a server is pulled out.
export const CABINET = { w: 600, d: 1200 };
export const AISLE = 1200;
export const MOST_ROWS = 20;
export const MOST_EACH = 40;

// spread is the floor the rows cover, the aisles between them with it.
const spread = (r: Rows) => ({ w: r.each * CABINET.w, d: r.rows * CABINET.d + Math.max(0, r.rows - 1) * AISLE });

// roomFor is the room the rows stand in with an aisle all round them: what the sizes say until
// somebody who knows their room types its own. A room for no racks is a small hall.
export function roomFor(r: Rows): { w: number; d: number } {
  if (r.rows < 1 || r.each < 1) return { w: 12000, d: 9000 };
  const s = spread(r);
  return { w: s.w + 2 * AISLE, d: s.d + 2 * AISLE };
}

// fits is whether the rows go into a room at all, against its walls if need be.
export function fits(r: Rows, room: { w: number; d: number }): boolean {
  const s = spread(r);
  return r.rows < 1 || r.each < 1 || (s.w <= room.w && s.d <= room.d);
}

// firstRacks is the racks in the middle of the room, on its tiles where there is floor for it:
// A01 and on in the first row, B01 in the next, or as they count on from the name of the first.
export function firstRacks(r: Rows, room: { w: number; d: number; tile: number }): Rack[] {
  if (r.rows < 1 || r.each < 1 || !fits(r, room)) return [];
  const s = spread(r);
  // To the tile before the middle: the aisle in front of the racks begins where a tile does.
  const onTile = (free: number) => Math.floor(free / 2 / room.tile) * room.tile;
  const x0 = onTile(room.w - s.w);
  const y0 = onTile(room.d - s.d);
  const out: Rack[] = [];
  const taken = new Set<string>();
  let first = r.first?.trim() || "A01";
  for (let row = 0; row < r.rows; row++) {
    for (let n = 0; n < r.each; n++) {
      const name = follow(first, n);
      taken.add(name.toLowerCase());
      out.push({
        name,
        row_label: rowLabel(follow(first, 1)),
        x_mm: x0 + n * CABINET.w,
        y_mm: y0 + row * (CABINET.d + AISLE),
        width_mm: CABINET.w,
        depth_mm: CABINET.d,
        height_u: r.height,
        status: "active",
        // The first row faces down the plan, to the second, which faces up to it.
        rotation: row % 2 ? 180 : 0,
      });
    }
    // Each row begins at the number of the first, S-101 after R-101. A name that says no row, as Rack-01 does, counts on
    // where the row before ended. One without a number has it from its second rack on: A, A-2, and then B, B-2.
    const number = /\d+$/.exec(first)?.[0] ?? "";
    const next = nextRow(number ? first : first + "1", taken);
    first = next ? next.replace(/\d+$/, "") + number : follow(first, r.each);
  }
  return out;
}

// boxOf is the floor a rack covers, for a test of what stands where.
export const boxOf = (r: Rack): Box => footprint({ x: r.x_mm, y: r.y_mm, rotation: r.rotation ?? 0 }, { w: r.width_mm ?? 0, d: r.depth_mm ?? 0 });
