// The room's walls as a plan cut through them shows them: their two faces as lines, and hatched
// between, as what is cut is on a building's drawings. Where a door stands in one it is open, and
// ends in a line at either side of it.
import { memo } from "react";
import type { Box } from "../../lib/floor";
import type { Frame } from "../../lib/frame";

// thickOf is how thick the room's walls are drawn: as a partition, and to be seen at any zoom.
export const thickOf = (s: number) => Math.round(Math.max(4, Math.min(14, 130 * s)));

// Door is a door as the walls need it: the floor it swings over, and the way it is turned.
export type Door = { box: Box; rotation: number };

// Cut is the hatching, for the walls round the room and those within it. It is laid out in the pixels
// of the sheet, so that it runs on from one wall into the next.
export const CUT = "url(#pl-cut)";
export function Cut() {
  return (
    <pattern id="pl-cut" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="5" height="5" style={{ fill: "var(--wall-in)" }} />
      <rect width="1.4" height="5" style={{ fill: "var(--hatch)" }} />
    </pattern>
  );
}

export const Walls = memo(function Walls({ frame, s, doors }: { frame: Frame; s: number; doors: Door[] }) {
  const { w: W, d: D } = frame.room;
  const thick = thickOf(s);
  const [w, d] = [Math.round(W * s), Math.round(D * s)];
  // The openings where a door stands in the wall: its front edge on the edge of the floor.
  const openings = doors.flatMap(({ box: b, rotation }) => {
    const near = (v: number) => Math.abs(v) < 60;
    if (rotation === 0 && near(b.y + b.d - D)) return [{ x: b.x * s, y: d, w: b.w * s, h: thick, across: true }];
    if (rotation === 180 && near(b.y)) return [{ x: b.x * s, y: -thick, w: b.w * s, h: thick, across: true }];
    if (rotation === 90 && near(b.x)) return [{ x: -thick, y: b.y * s, w: thick, h: b.d * s, across: false }];
    if (rotation === 270 && near(b.x + b.w - W)) return [{ x: w, y: b.y * s, w: thick, h: b.d * s, across: false }];
    return [];
  });
  return (
    <>
      <path data-walls="" fillRule="evenodd" d={`M${-thick} ${-thick}h${w + 2 * thick}v${d + 2 * thick}h${-(w + 2 * thick)}zM0 0h${w}v${d}h${-w}z`} style={{ fill: CUT }} />
      <rect x={-thick + 0.5} y={-thick + 0.5} width={w + 2 * thick - 1} height={d + 2 * thick - 1} style={{ fill: "none", stroke: "var(--face-line)" }} />
      <rect x={-0.5} y={-0.5} width={w + 1} height={d + 1} style={{ fill: "none", stroke: "var(--face-line)" }} />
      {openings.map((o, k) => {
        const [x, y, r, f] = [Math.round(o.x) + 0.5, Math.round(o.y) + 0.5, Math.round(o.x + o.w) - 0.5, Math.round(o.y + o.h) - 0.5];
        return (
          <g key={k} data-opening="">
            <rect x={o.across ? x : x - 1} y={o.across ? y - 1 : y} width={o.across ? r - x : r - x + 2} height={o.across ? f - y + 2 : f - y} style={{ fill: "var(--floor)" }} />
            {/* The ends of the wall at either side, and its two faces thinner across the opening: the sill. */}
            <path d={o.across ? `M${x} ${y - 1}V${f + 1}M${r} ${y - 1}V${f + 1}` : `M${x - 1} ${y}H${r + 1}M${x - 1} ${f}H${r + 1}`} style={{ stroke: "var(--face-line)" }} />
            <path d={o.across ? `M${x} ${y - 1}H${r}M${x} ${f}H${r}` : `M${x - 1} ${y}V${f}M${r} ${y}V${f}`} style={{ stroke: "var(--dim)" }} />
          </g>
        );
      })}
    </>
  );
});
