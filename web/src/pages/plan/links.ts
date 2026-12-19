// What a rack is cabled to: the cables of its devices, gathered by the rack at their other end, as
// what one asks of the plan before moving or switching off a rack is which others go with it.
import type { S } from "../../api/client";

export type Link = { rack: number; name: string; room: number; roomName: string; count: number; kinds: [string, number][]; planned: boolean };

export type Links = {
  // The other racks, the one with the most cables first.
  racks: Link[];
  // Cables that stay inside the rack, and cables to devices that stand in none.
  inside: number;
  loose: number;
};

export function linksOf(rack: number, cables: S["Cable"][]): Links {
  const by = new Map<number, Link>();
  let inside = 0;
  let loose = 0;
  for (const c of cables) {
    const [mine, far] = c.a.rack_id === rack ? [c.a, c.b] : [c.b, c.a];
    if (mine.rack_id !== rack) continue;
    if (far.rack_id === rack) inside++;
    else if (!far.rack_id) loose++;
    else {
      const l = by.get(far.rack_id) ?? { rack: far.rack_id, name: far.rack_name ?? "", room: far.room_id ?? 0, roomName: far.room_name ?? "", count: 0, kinds: [], planned: true };
      const kind = c.kind ?? "other";
      const of = l.kinds.find(([k]) => k === kind);
      if (of) of[1]++;
      else l.kinds.push([kind, 1]);
      // Dashed on the plan, as a rack that is not real yet, when none of them is laid.
      by.set(far.rack_id, { ...l, count: l.count + 1, planned: l.planned && c.status === "planned" });
    }
  }
  const racks = [...by.values()].sort((a, b) => b.count - a.count || a.name.localeCompare(b.name, "en", { numeric: true }));
  for (const l of racks) l.kinds.sort((a, b) => b[1] - a[1]);
  return { racks, inside, loose };
}

// linkPath is how a bundle of cables is drawn between the middles of two racks: a bow, so that the
// lines to several racks of one row do not lie on each other.
export function linkPath(a: { x: number; y: number }, b: { x: number; y: number }): { d: string; mid: { x: number; y: number } } {
  const [dx, dy] = [b.x - a.x, b.y - a.y];
  // Always to the same side as seen from left to right, whichever rack is the one picked.
  const flip = dx < 0 || (dx === 0 && dy < 0) ? -1 : 1;
  const bow = 0.18 * flip;
  const c = { x: (a.x + b.x) / 2 + dy * bow, y: (a.y + b.y) / 2 - dx * bow };
  return { d: `M${a.x} ${a.y}Q${c.x} ${c.y} ${b.x} ${b.y}`, mid: { x: (a.x + b.x) / 4 + c.x / 2, y: (a.y + b.y) / 4 + c.y / 2 } };
}
