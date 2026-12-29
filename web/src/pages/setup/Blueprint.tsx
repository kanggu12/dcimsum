// A room as its plan draws it, at the size of the pane it stands in: the hatched walls, the tiles, the racks with their names
// where there is room for them, and the lengths along the foot and up the right (plan/Walls.tsx, plan/Dims.tsx). feeds draws how
// power comes to the racks over it. It is a picture, not a control.
import { useMemo } from "react";
import type { S } from "../../api/client";
import type { Item } from "../../lib/draft";
import { feedingOf } from "../../lib/feeding";
import { footprint } from "../../lib/floor";
import { frameOf } from "../../lib/frame";
import { useSize } from "../../lib/size";
import { textWidth } from "../../lib/text";
import { Dims } from "../plan/Dims";
import { Cut, thickOf, Walls } from "../plan/Walls";

// What is kept round the room: for the walls and a little air, and at the foot and the right for the two lines of lengths.
const AIR = 26;
const LINES = 78;
// From this width there is room for both lines, and for one under it.
const ROOMY = 420;

export const sideInk = ["var(--wire-power)", "var(--wire-copper)", "var(--data-2)", "var(--data-4)"];

type Drawn = Pick<S["Rack"], "name" | "x_mm" | "y_mm" | "width_mm" | "depth_mm"> & { rotation?: number };

export function Blueprint({ room, racks, feeds = [], className = "" }: { room: { width_mm: number; depth_mm: number; tile_mm: number }; racks: readonly Drawn[]; feeds?: readonly string[]; className?: string }) {
  const [box, size] = useSize<HTMLDivElement>();
  const [W, D] = [room.width_mm, room.depth_mm];
  const alone = size.w < ROOMY;
  const lines = alone ? 44 : LINES;
  const s = Math.max(0, Math.min((size.w - AIR - lines) / W, (size.h - AIR - lines) / D));
  const frame = useMemo(() => frameOf(W, D, room.tile_mm, 0), [W, D, room.tile_mm]);
  const items = useMemo(
    () => racks.map((r, i): Item => ({ key: `r${i}`, entity: "rack", id: i + 1, version: 0, pos: { x: r.x_mm, y: r.y_mm, rotation: r.rotation ?? 0 }, size: { w: r.width_mm, d: r.depth_mm }, rack: r as S["Rack"] })),
    [racks],
  );
  const power = useMemo(() => feedingOf(racks, feeds.length, { w: W, d: D }), [racks, feeds.length, W, D]);
  // Every second or third tile in a large hall: as many as can still be told apart.
  const step = room.tile_mm * Math.max(1, Math.ceil(9 / Math.max(0.001, room.tile_mm * s)));
  const joints = useMemo(() => {
    let d = "";
    for (let x = step; x < W - 1; x += step) for (let y = step; y < D - 1; y += step) d += `M${Math.round(x * s) - 1.5} ${Math.round(y * s) + 0.5}h4M${Math.round(x * s) + 0.5} ${Math.round(y * s) - 1.5}v4`;
    return d;
  }, [W, D, step, s]);
  const thick = thickOf(s);
  // In the middle of the pane, the walls and the lengths counted with it: the outer line of those stands 16 px short of what is
  // kept for them.
  const x = Math.round((size.w - W * s - (lines - 16) + thick) / 2);
  const y = Math.round((size.h - D * s - (lines - 16) + thick) / 2);
  return (
    <div ref={box} className={`relative ${className}`} aria-hidden="true">
      {s > 0 && (
        // By itself: in a Safari that was just started, the first hatching drawn over the glass of a card had a piece of it left on
        // the floor of the room.
        <svg width={size.w} height={size.h} className="absolute inset-0 isolate block">
          <defs>
            <Cut />
          </defs>
          <g transform={`translate(${x} ${y})`}>
            <rect width={Math.round(W * s)} height={Math.round(D * s)} style={{ fill: "var(--floor)" }} />
            <path d={joints} style={{ fill: "none", stroke: "color-mix(in oklab, var(--ink) 22%, var(--floor))" }} />
            <Walls frame={frame} s={s} doors={[]} />
            {items.map((i) => {
              const b = footprint(i.pos, i.size);
              const [l, t, w, h] = [Math.round(b.x * s), Math.round(b.y * s), Math.max(1, Math.round((b.x + b.w) * s) - Math.round(b.x * s)), Math.max(1, Math.round((b.y + b.d) * s) - Math.round(b.y * s))];
              const front = { 0: `M${l + 1} ${t + h - 1.25}h${w - 2}`, 180: `M${l + 1} ${t + 1.25}h${w - 2}`, 90: `M${l + 1.25} ${t + 1}v${h - 2}`, 270: `M${l + w - 1.25} ${t + 1}v${h - 2}` }[i.pos.rotation % 360];
              const name = i.rack!.name;
              return (
                <g key={i.key} className="cabinet">
                  <rect x={l + 0.5} y={t + 0.5} width={w - 1} height={h - 1} style={{ fill: "var(--panel)", stroke: "var(--line-2)" }} />
                  {/* The front, which the aisle in front of it is cooled for. */}
                  {w > 6 && front && <path d={front} style={{ stroke: "var(--accent)", strokeWidth: 2.5 }} />}
                  {w >= textWidth(name, 6.8) + 4 && h >= 16 && (
                    <text x={l + w / 2} y={t + h / 2 + 4} textAnchor="middle" className="mono" style={{ fill: "var(--ink-2)", fontSize: 11 }}>
                      {name}
                    </text>
                  )}
                </g>
              );
            })}
            {power.map((f, n) => (
              <g key={feeds[n]} data-feed={feeds[n]} style={{ color: sideInk[n] }}>
                {/* Drawn from its panel on, once: another number of sides or of racks begins it again. */}
                <path key={`${feeds.length} ${racks.length}`} className="feed-line" pathLength={1} d={f.d.replace(/[\d.]+/g, (v) => String(Math.round(Number(v) * s) + 0.5))} style={{ fill: "none", stroke: "currentColor", strokeWidth: 1.5 }} />
                {f.ends.map((e) => (
                  <circle key={`${e.x} ${e.y}`} cx={e.x * s} cy={e.y * s} r={Math.min(2.5, 90 * s)} style={{ fill: "currentColor" }} />
                ))}
                <Panel x={f.panel.x * s} y={f.panel.y * s} w={Math.max(f.panel.w * s, 5)} h={f.panel.d * s} name={feeds[n]!} />
              </g>
            ))}
            <Dims frame={frame} s={s} rows={items} posOf={(i) => i.pos} picked={null} alone={alone} />
          </g>
        </svg>
      )}
    </div>
  );
}

// Panel is a cabinet of breakers at the wall, with the side it feeds written on it where it is wide enough.
function Panel({ x, y, w, h, name }: { x: number; y: number; w: number; h: number; name: string }) {
  return (
    <>
      <rect x={x + 0.5} y={y} width={w} height={h} style={{ fill: "var(--panel)", stroke: "currentColor", strokeWidth: 1.5 }} />
      {w >= textWidth(name, 6.8) + 4 && h >= 14 && (
        <text x={x + w / 2 + 0.5} y={y + h / 2 + 4} textAnchor="middle" className="mono" style={{ fill: "currentColor", fontSize: 11, fontWeight: 600 }}>
          {name}
        </text>
      )}
    </>
  );
}
