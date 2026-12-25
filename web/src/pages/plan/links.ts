// What a rack is cabled to: the cables of its devices, gathered by the rack at their other end, as
// what one asks of the plan before moving or switching off a rack is which others go with it.
import type { S } from "../../api/client";

export type Link = { rack: number; name: string; room: number; roomName: string; count: number; kinds: [string, number][]; planned: boolean };

export type Links = {
  // The other racks, the one with the most cables first.
  racks: Link[];
  // Cables that stay inside the rack, cables to devices that stand in none, and cables whose other
  // end is not on record.
  inside: number;
  loose: number;
  open: number;
};

export function linksOf(rack: number, cables: S["Cable"][]): Links {
  const by = new Map<number, Link>();
  let inside = 0;
  let loose = 0;
  let open = 0;
  for (const c of cables) {
    const [mine, far] = c.a.rack_id === rack ? [c.a, c.b] : [c.b, c.a];
    if (mine?.rack_id !== rack) continue;
    if (!far) open++;
    else if (far.rack_id === rack) inside++;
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
  return { racks, inside, loose, open };
}

// notesApart are the notes that can stand beside each other, w wide and h high, the earlier of two
// in one place: on a phone the numbers of a rack's lines lay over one another. The panel has all.
export function notesApart<N extends { note: Point }>(all: N[], w: number, h: number): N[] {
  const put: N[] = [];
  for (const n of all) if (!put.some((p) => Math.abs(p.note.x - n.note.x) < w && Math.abs(p.note.y - n.note.y) < h)) put.push(n);
  return put;
}

type Point = { x: number; y: number };
type Stood = { box: { x: number; y: number; w: number; d: number }; rotation: number };

// The way out of a rack's front, by its turn; its rear is the other way.
const out: Record<number, Point> = { 0: { x: 0, y: 1 }, 90: { x: -1, y: 0 }, 180: { x: 0, y: -1 }, 270: { x: 1, y: 0 } };

// sides are the middles of a rack's front and rear edges, each with the way out of it.
function sides({ box, rotation }: Stood): { at: Point; way: Point }[] {
  const n = out[rotation] ?? out[0]!;
  return [1, -1].map((k) => ({
    at: { x: box.x + box.w / 2 + (k * n.x * box.w) / 2, y: box.y + box.d / 2 + (k * n.y * box.d) / 2 },
    way: { x: k * n.x, y: k * n.y },
  }));
}

// linkPath is how the cables from one rack to another are drawn: between the sides of the two
// that are nearest, the fronts where it is the same, so that the names in their middles stay to
// be read. Between racks of one row it bows out into the aisle. note is where their number goes:
// nearer the far end, as the lines of one rack all start together. off is how far the ends stand before the sides, so
// that a mark at an end is on no word of the rack.
export function linkPath(a: Stood, b: Stood, off = 0): { d: string; from: Point; to: Point; note: Point } {
  let best: { p: { at: Point; way: Point }; q: { at: Point; way: Point }; far: number } | null = null;
  for (const p of sides(a))
    for (const q of sides(b)) {
      const far = Math.hypot(p.at.x - q.at.x, p.at.y - q.at.y);
      // A hair nearer is no nearer: what comes first, the fronts, stays.
      if (!best || far < best.far - 0.5) best = { p, q, far };
    }
  const { far } = best!;
  const before = (e: { at: Point; way: Point }) => ({ at: { x: e.at.x + e.way.x * off, y: e.at.y + e.way.y * off }, way: e.way });
  const [p, q] = [before(best!.p), before(best!.q)];
  const way = { x: (p.way.x + q.way.x) / 2, y: (p.way.y + q.way.y) / 2 };
  const bow = Math.min(60, Math.max(16, far * 0.4));
  const c = { x: (p.at.x + q.at.x) / 2 + way.x * bow, y: (p.at.y + q.at.y) / 2 + way.y * bow };
  const at = (k: number) => {
    const l = 1 - k;
    return { x: l * l * p.at.x + 2 * l * k * c.x + k * k * q.at.x, y: l * l * p.at.y + 2 * l * k * c.y + k * k * q.at.y };
  };
  return { d: `M${p.at.x} ${p.at.y}Q${c.x} ${c.y} ${q.at.x} ${q.at.y}`, from: p.at, to: q.at, note: at(0.7) };
}
