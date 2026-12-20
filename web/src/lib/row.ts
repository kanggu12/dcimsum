// The row a rack stands in, in the order its racks stand on the plan: what the rack's page draws
// side by side. Pure functions with a test.
import { rowLabel } from "./draw";
import { footprint, turned, type Box } from "./floor";
import { inOrder } from "./text";

// Standing is what the plan says of a rack's place.
export type Standing = { id: number; name: string; row_label?: string; x_mm: number; y_mm: number; width_mm: number; depth_mm: number; rotation?: number };

// Placed is a rack with its middle along the row and across it.
type Placed<R> = { r: R; along: number; across: number };

// rowOf is the racks beside this one, itself among them: from left to right on the plan, or from
// the top down for a row that runs down it. racks are those of its room.
//
// Racks that say they are of its row are its row wherever they stand, the lines one after the
// other where there are several. Without such a word it is the racks in one line with it whose
// names begin as its own does ("A" of A01): in a hall where every name begins alike (R01 to R40)
// the line tells the rows apart, and in a line of two rows the names do.
export function rowOf<R extends Standing>(racks: readonly R[], id: number): R[] {
  const rack = racks.find((r) => r.id === id);
  if (!rack) return [];
  const boxOf = (r: R): Box => footprint({ x: r.x_mm, y: r.y_mm, rotation: r.rotation ?? 0 }, { w: r.width_mm, d: r.depth_mm });
  // Racks stand side by side along their width: across the plan unless they are turned.
  const placed = (list: R[], down: boolean): Placed<R>[] =>
    list.map((r) => {
      const b = boxOf(r);
      const [x, y] = [b.x + b.w / 2, b.y + b.d / 2];
      return down ? { r, along: y, across: x } : { r, along: x, across: y };
    });
  const sorted = (list: Placed<R>[]) => list.sort((a, b) => a.along - b.along || a.across - b.across || inOrder(a.r.name, b.r.name)).map((p) => p.r);
  const down = turned(rack.rotation ?? 0);
  const lineOf = (list: R[], down: boolean) => {
    const all = placed(list, down);
    const mine = all.find((p) => p.r.id === id)!;
    return all.filter((p) => Math.abs(p.across - mine.across) < rack.depth_mm / 2);
  };

  const label = rack.row_label?.trim().toLowerCase();
  if (label) {
    const mates = racks.filter((r) => r.row_label?.trim().toLowerCase() === label);
    // The way most of them stand: one that was turned does not turn the row.
    const most = mates.filter((r) => turned(r.rotation ?? 0)).length * 2 > mates.length;
    const lines: Placed<R>[][] = [];
    for (const p of placed(mates, most).sort((a, b) => a.across - b.across)) {
      const last = lines.at(-1);
      if (last && p.across - last.at(-1)!.across < rack.depth_mm / 2) last.push(p);
      else lines.push([p]);
    }
    return lines.flatMap(sorted);
  }
  const front = rowLabel(rack.name).toLowerCase();
  const mates = racks.filter((r) => !r.row_label?.trim() && (!front || rowLabel(r.name).toLowerCase() === front));
  // A plan drawn without turning the racks of a row that runs down it: the line is found there.
  const [side, other] = [lineOf(mates, down), lineOf(mates, !down)];
  return sorted(side.length === 1 && other.length > 1 ? other : side);
}
