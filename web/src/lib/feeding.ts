// The way power comes to the racks, drawn on the floor of a room: a panel for each side at the left wall, a line from it
// down the aisle, along the back of every row, and a drop into each rack. It is a picture of how a room is fed, and says
// nothing of where the cables run. Pure, with a test.
import { footprint, type Box } from "./floor";

type Rack = { x_mm: number; y_mm: number; rotation?: number; width_mm: number; depth_mm: number };

// Feed is one side: its panel, its lines as a path in millimetres, and the ends of them at the racks.
export type Feed = { panel: Box; d: string; ends: { x: number; y: number }[] };

// How far behind a row the lines of the sides run, and from one another; and the size of a panel.
const BEHIND = 200;
const APART = 200;
const PANEL = { w: 260, d: 620 };

// feedingOf is the feeds of so many sides. Racks that stand sideways are left out: a row of them has its back to an aisle
// that runs the other way.
export function feedingOf(racks: readonly Rack[], sides: number, room: { w: number; d: number }): Feed[] {
  const rows = new Map<string, { back: number; away: number; from: number; to: number; at: number[] }>();
  for (const r of racks) {
    const turn = r.rotation ?? 0;
    if (turn % 180) continue;
    const b = footprint({ x: r.x_mm, y: r.y_mm, rotation: turn }, { w: r.width_mm, d: r.depth_mm });
    // The front is at the foot of a rack that is not turned.
    const back = turn ? b.y + b.d : b.y;
    const key = `${turn} ${back}`;
    const row = rows.get(key) ?? { back, away: turn ? 1 : -1, from: b.x, to: b.x + b.w, at: [] };
    row.from = Math.min(row.from, b.x);
    row.to = Math.max(row.to, b.x + b.w);
    row.at.push(b.x + b.w / 2);
    rows.set(key, row);
  }
  if (!rows.size || sides < 1) return [];
  const list = [...rows.values()].sort((a, b) => a.back - b.back);
  // The aisle at the left end of the rows, or the wall itself where they stand against it.
  const left = Math.max(0, Math.min(...list.map((r) => r.from)));
  const wide = Math.min(PANEL.w, left / 3);
  const deep = Math.min(PANEL.d, room.d / (sides * 2));
  // The panels one under the other, about the middle of the wall.
  const top = room.d / 2 - (sides * deep + (sides - 1) * (deep / 2)) / 2;
  return Array.from({ length: sides }, (_, n) => {
    const panel = { x: 0, y: top + n * deep * 1.5, w: wide, d: deep };
    // From the panel nearest to the racks to the other: the lines of the sides do not lie on one another.
    const trunk = wide + ((left - wide) * (n + 1)) / (sides + 1);
    const line = (r: (typeof list)[number]) => {
      const y = r.back + r.away * (BEHIND + n * APART);
      // Where a row stands at a wall its lines lie along it, inside the room.
      return Math.max(60 + n * 60, Math.min(room.d - 60 - n * 60, y));
    };
    const mid = panel.y + deep / 2;
    const at = list.map(line);
    let d = `M${panel.x + wide} ${mid}H${trunk}M${trunk} ${Math.min(mid, ...at)}V${Math.max(mid, ...at)}`;
    const ends: Feed["ends"] = [];
    list.forEach((r, i) => {
      // The drops of the sides stand beside one another in a rack.
      const off = ((n + 1) / (sides + 1) - 0.5) * 360;
      const drops = [...r.at].sort((a, b) => a - b).map((x) => x + off);
      d += `M${trunk} ${at[i]}H${drops.at(-1)}`;
      const into = r.back - r.away * 160;
      for (const x of drops) {
        d += `M${x} ${at[i]}V${into}`;
        ends.push({ x, y: into });
      }
    });
    return { panel, d, ends };
  });
}
