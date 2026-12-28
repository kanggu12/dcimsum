// The lengths of the room beside its walls, as a drawing has them: along the foot and up the right,
// where the names of the tiles are not. The line further out is the whole room; the one next to the
// wall is cut where the rows of racks begin and end, so that the aisles between them are read off it.
// With something picked, that one says where it stands instead: from the wall to it, how large it is,
// and on to the other wall.
import { memo, useState } from "react";
import type { Item } from "../../lib/draft";
import { chainOf, lettered, readable, withInRow, type Letter, type Run } from "../../lib/dims";
import { footprint, type Box, type Pos } from "../../lib/floor";
import type { Frame } from "../../lib/frame";
import { thickOf } from "./Walls";

// How far from the wall the lines run, in pixels: two of them, or the only one there is room for.
const NEAR = 24;
const STEP = 26;
const ALONE = 18;
// The numbers: 11 px letters of one width, as the names of the tiles.
const LETTER = 6.6;

// Side is one of the two sides with lengths on it, u along the wall and v away from it. The numbers up
// the right are read from the right, their heads to the room.
type Side = "foot" | "right";
const point = (side: Side, u: number, v: number) => (side === "foot" ? `${u} ${v}` : `${v} ${u}`);
const crisp = (v: number) => Math.round(v) + 0.5;

function Line({ side, v, runs, s, picked = false, onPoint }: { side: Side; v: number; runs: Letter[]; s: number; picked?: boolean; onPoint?: (r: Run | null) => void }) {
  const cuts = [runs[0]!.from, ...runs.map((r) => r.to)].map((mm) => crisp(mm * s));
  const at = v + 0.5;
  // The line itself, and out to it from the wall a thin one at each cut.
  const thin = `M${point(side, cuts[0]!, at)}L${point(side, cuts.at(-1)!, at)}` + cuts.map((u) => `M${point(side, u, 5)}L${point(side, u, v + 5)}`).join("");
  // Where they meet, a short stroke aslant, as builders' drawings end a length; it leans the same way to
  // whoever reads the number.
  const lean = side === "foot" ? -1 : 1;
  const ends = cuts.map((u) => `M${point(side, u - 3.5, at - 3.5 * lean)}L${point(side, u + 3.5, at + 3.5 * lean)}`).join("");
  return (
    <g data-dim={picked ? "picked" : runs.length > 1 ? "rows" : "whole"}>
      <path d={thin} style={{ fill: "none", stroke: "var(--dim)" }} />
      {/* The part that is the thing picked is drawn heavier, in the colour of what is picked. */}
      {picked && runs.filter((r) => r.full).map((r) => <path key={r.from} d={`M${point(side, crisp(r.from * s), at)}L${point(side, crisp(r.to * s), at)}`} style={{ stroke: "var(--page-accent)", strokeWidth: 3 }} />)}
      <path d={ends} style={{ fill: "none", stroke: "var(--ink-2)", strokeWidth: 1.5 }} />
      {runs.map((r) => {
        if (!r.side) return null;
        const y = r.side === "over" ? v - 4 : v + 13;
        return (
          <text
            key={r.from}
            data-mm={Math.round(r.to - r.from)}
            textAnchor="middle"
            {...(side === "foot" ? { x: r.at, y } : { transform: `translate(${y} ${r.at}) rotate(-90)` })}
            style={picked && r.full ? { fill: "var(--ink)", fontWeight: 600 } : undefined}
          >
            {r.text}
          </text>
        );
      })}
      {/* What the pointer finds: a part of the line with the room its number has. */}
      {onPoint &&
        runs.map((r) => {
          const [u, long, deep] = [r.from * s, (r.to - r.from) * s, v + 8];
          return (
            <rect
              key={r.from}
              data-part=""
              {...(side === "foot" ? { x: u, y: 0, width: long, height: deep } : { x: 0, y: u, width: deep, height: long })}
              style={{ fill: "transparent", pointerEvents: "all" }}
              onPointerEnter={(e) => e.pointerType !== "touch" && onPoint(r)}
              onPointerLeave={() => onPoint(null)}
            />
          );
        })}
    </g>
  );
}

// rows are the racks of the room and its cooling units, picked the floor under what is picked, and alone whether there is room
// for one line only, on a phone.
export const Dims = memo(function Dims({ frame, s, rows, posOf, picked, alone }: { frame: Frame; s: number; rows: Item[]; posOf: (i: Item) => Pos; picked: Box | null; alone: boolean }) {
  const { w: W, d: D } = frame.room;
  const thick = thickOf(s);
  const at = (list: Item[]) => list.map((i) => footprint(posOf(i), i.size));
  const boxes = picked ? [picked] : withInRow(at(rows.filter((i) => i.rack)), at(rows.filter((i) => !i.rack)));
  // The part of a line that is pointed at lies over the floor as far as it goes: which aisle it is, is seen.
  const [over, setOver] = useState<{ side: Side; from: number; to: number } | null>(null);
  const one = (side: Side, long: number, axis: "x" | "y") => {
    const letters = (runs: Run[]) => lettered(runs, s, LETTER);
    const parts = letters(chainOf(boxes, long, axis));
    // What is picked is told however few of its numbers go on; the rows only once they can be read.
    const near = (picked ? parts.some((l) => l.side) : !alone && readable(parts)) ? parts : null;
    const whole = letters([{ from: 0, to: long, full: false }]);
    return (
      <>
        {near && <Line side={side} v={alone ? ALONE : NEAR} runs={near} s={s} picked={!!picked} onPoint={(r) => setOver(r && { side, from: r.from, to: r.to })} />}
        {!(alone && near) && <Line side={side} v={near ? NEAR + STEP : alone ? ALONE : NEAR} runs={whole} s={s} />}
      </>
    );
  };
  return (
    <g data-dims="" className="mono" style={{ fill: "var(--ink-2)", fontSize: 11, pointerEvents: "none" }}>
      {over && (
        <g data-band="">
          <rect {...(over.side === "foot" ? { x: over.from * s, y: 0, width: (over.to - over.from) * s, height: D * s } : { x: 0, y: over.from * s, width: W * s, height: (over.to - over.from) * s })} style={{ fill: "color-mix(in oklab, var(--page-accent) 12%, transparent)" }} />
          <path
            d={[over.from, over.to].map((mm) => (over.side === "foot" ? `M${crisp(mm * s)} 0V${D * s}` : `M0 ${crisp(mm * s)}H${W * s}`)).join("")}
            style={{ fill: "none", stroke: "var(--page-accent)", strokeDasharray: "4 3", opacity: 0.6 }}
          />
        </g>
      )}
      <g data-side="foot" transform={`translate(0 ${Math.round(D * s) + thick})`}>
        {one("foot", W, "x")}
      </g>
      <g data-side="right" transform={`translate(${Math.round(W * s) + thick} 0)`}>
        {one("right", D, "y")}
      </g>
    </g>
  );
});
