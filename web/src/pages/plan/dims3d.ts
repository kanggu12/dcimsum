// The lengths of a room that is looked at in three dimensions: the same lines as on the drawing
// (Dims.tsx), lying on the ground outside the two walls that are nearest to the eye, with their numbers
// flat beside them, so that nothing in the room hides them whichever way it is turned.
import { chainOf, lettered, readable, type Letter } from "../../lib/dims";
import type { Box } from "../../lib/floor";
import type { Lens, Point3 } from "../../lib/scene";

// How far from the floor's edge the lines run, in pixels at the size the room is drawn, and what all of
// it takes there.
const NEAR = 30;
const STEP = 26;
export const DIMS3D = NEAR + STEP + 16;

type Room = { W: number; D: number };
// k is how many pixels a millimetre is, boxes the floor that racks stand on, font that of the numbers,
// and colour what a colour of the page is.
type Of = { k: number; to: Lens; boxes: Box[]; font: string; colour: (css: string) => string };

export function drawLengths(c: CanvasRenderingContext2D, { W, D }: Room, { k, to, boxes, font, colour }: Of) {
  // The walls nearest to the eye: the way out of the room at each, and the corner the side begins at.
  const foot = to.at.y > D / 2 ? 1 : -1;
  const side = to.at.x > W / 2 ? 1 : -1;
  const line = (axis: "x" | "y", runs: Letter[], off: number) => {
    // A point on the ground: u along the wall in millimetres, v away from it in pixels.
    const out = axis === "x" ? foot : side;
    const edge = axis === "x" ? (foot > 0 ? D : 0) : side > 0 ? W : 0;
    const at = (u: number, v: number): Point3 => (axis === "x" ? [u, edge + (out * v) / k, 0] : [edge + (out * v) / k, u, 0]);
    const path = (from: Point3, end: Point3) => {
      const l = to.line(from, end);
      if (!l) return;
      c.moveTo(l[0]!, l[1]!);
      c.lineTo(l[2]!, l[3]!);
    };
    const cuts = [runs[0]!.from, ...runs.map((r) => r.to)];
    c.strokeStyle = colour("var(--dim)");
    c.lineWidth = 1;
    c.beginPath();
    path(at(cuts[0]!, off), at(cuts.at(-1)!, off));
    for (const u of cuts) path(at(u, 8), at(u, off + 5));
    c.stroke();
    c.strokeStyle = colour("var(--ink-2)");
    c.lineWidth = 1.5;
    c.beginPath();
    for (const u of cuts) path(at(u - 3.5 / k, off + 3.5), at(u + 3.5 / k, off - 3.5));
    c.stroke();
    c.font = font;
    c.textAlign = "center";
    c.textBaseline = "middle";
    c.fillStyle = colour("var(--ink-2)");
    for (const r of runs) {
      if (!r.side) continue;
      // The number stands with its foot to the eye, on the ground: its own right and down are two ways
      // across the floor, drawn as the view leans them there.
      const [x, y] = at((r.from + r.to) / 2, off + (r.side === "over" ? -9 : 10));
      const [dx, dy] = axis === "x" ? [out, 0] : [0, -out];
      const p = to.spot([x, y, 0]);
      const q = to.spot([x + (dx * 10) / k, y + (dy * 10) / k, 0]);
      const o = to.spot([x + (-dy * 10) / k, y + (dx * 10) / k, 0]);
      if (!p || !q || !o) continue;
      c.save();
      c.transform((q.x - p.x) / 10, (q.y - p.y) / 10, (o.x - p.x) / 10, (o.y - p.y) / 10, p.x, p.y);
      c.fillText(r.text, 0, 0);
      c.restore();
    }
  };
  for (const [axis, long] of [["x", W], ["y", D]] as const) {
    const near = lettered(chainOf(boxes, long, axis), k, 6.6);
    const rows = readable(near);
    if (rows) line(axis, near, NEAR);
    line(axis, lettered([{ from: 0, to: long, full: false }], k, 6.6), rows ? NEAR + STEP : NEAR);
  }
}
