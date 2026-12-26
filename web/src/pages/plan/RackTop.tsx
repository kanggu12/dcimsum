// A rack on the plan. It is drawn as if laid on its back, its foot at its front edge: its name on
// a plate along the front, and behind it its devices as slats where they stand, in the colours the
// plan is painted in. A room is then read as the wall of racks on the front page is: which machine
// of which rack, and not only that one of them is unwell. Far off there is no room for slats, and
// the whole rack takes one colour; close by the slats are wide enough for the machines' names.
import { memo } from "react";
import { textWidth } from "../../lib/text";
import { levels, OFF_HALF, type Look, type Slat } from "./paint";

// DARK is the ink on a plate that is lit: black on red and on yellow alike.
const DARK = "#141414";

// The smallest rack, in pixels, that has its devices drawn in it: a unit is then about a pixel.
const ROOMY = { w: 14, h: 44 };

// A unit's height in pixels from which the names of the machines are written on them.
export const READABLE = 8.5;

// Shape is a rack in its own frame, before it is turned, its front edge at the bottom: the plate
// with the name and the bay with the devices. sideways is for one turned a quarter, whose plate
// has to be as wide as the name is long.
export type Shape = { x: number; y: number; w: number; h: number; plate: number; bay: { x: number; y: number; w: number; h: number } | null; named: boolean; note: string | null; under: boolean };

const NAME = 6.8;
const NOTE = 7;

// shapeOf lays a rack out in w by h pixels.
export function shapeOf(x: number, y: number, w: number, h: number, name: string, note: string | undefined, sideways: boolean): Shape {
  const long = textWidth(name, NAME);
  // What the name runs along, and how much of the other way it may take.
  const named = sideways ? h * 0.55 >= long + 4 && w >= 14 : w >= long + 3 && h >= 22;
  const shorts = note ? [note, note.replace(" kW", "").replace(" °C", "°")] : [];
  let plate = Math.max(2.5, Math.min(5, h * 0.12));
  let says: string | null = null;
  let under = false;
  if (named) {
    if (sideways) {
      says = w >= 30 ? (shorts.find((n) => textWidth(n, NOTE) <= h * 0.55) ?? null) : null;
      under = says !== null;
      plate = Math.max(long, says ? textWidth(says, NOTE) : 0) + 8;
    } else {
      says = shorts.find((n) => long + textWidth(n, NOTE) + 14 <= w) ?? null;
      if (says === null && h >= 62) {
        says = shorts.find((n) => textWidth(n, NOTE) + 8 <= w) ?? null;
        under = says !== null;
      }
      plate = under ? 29 : 17;
    }
  }
  const edge = Math.max(1.5, Math.min(5, w * 0.06));
  const bay = w >= ROOMY.w && h - plate >= ROOMY.h * 0.6 && h >= ROOMY.h ? { x: x + edge, y: y + edge, w: w - 2 * edge, h: h - plate - edge - 1 } : null;
  return { x, y, w, h, plate, bay, named, note: says, under };
}

// washOf is the one colour of a rack that is too small for its devices: that of what is wrong in
// it, or of its measure.
function washOf(look: Look | undefined): string {
  if (!look) return "var(--face)";
  if (look.ring && look.mark) return look.mark;
  if (look.gauge != null && look.tint) return look.heat ? look.tint : `color-mix(in oklab, ${look.tint} ${Math.round(20 + 75 * look.gauge)}%, var(--bay))`;
  if (look.mark && !look.dashes) return `color-mix(in oklab, ${look.mark} 62%, var(--bay))`;
  return "var(--face)";
}

// slatPaths puts the slats of one colour in one path: a hall has thousands of them. gap is the
// floor between two units, as a share of one.
function slatPaths(slats: Slat[], bay: { x: number; y: number; w: number; h: number }, units: number): { key: string; css: string; behind: boolean; d: string }[] {
  const u = bay.h / units;
  const gap = u >= 5 ? 1 : Math.max(0.3, u * 0.22);
  const of = new Map<string, { css: string; behind: boolean; d: string }>();
  const n = (v: number) => Math.round(v * 100) / 100;
  for (const s of slats) {
    const key = `${s.behind}${s.css}`;
    const at = of.get(key) ?? { css: s.css, behind: s.behind, d: "" };
    const top = bay.y + bay.h * (1 - s.hi) + gap / 2;
    const tall = Math.max(0.5, bay.h * (s.hi - s.lo) - gap);
    const side = s.w < 1 ? 0.5 : 0;
    at.d += `M${n(bay.x + bay.w * s.x + side)} ${n(top)}h${n(bay.w * s.w - 2 * side)}v${n(tall)}h${n(-(bay.w * s.w - 2 * side))}z`;
    of.set(key, at);
  }
  return [...of].map(([key, v]) => ({ key, ...v }));
}

// Band is units of a rack that are reserved, as shares of its height; behind is on its rear alone.
export type Band = { lo: number; hi: number; behind: boolean };

// ReservedHatch is what they are filled with, once for the plan: as the units of the rack's own drawing are.
export const ReservedHatch = () => (
  <defs>
    <pattern id="pl-reserved" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="5" height="5" style={{ fill: "color-mix(in oklab, var(--room) 14%, transparent)" }} />
      <rect width="1.8" height="5" style={{ fill: "color-mix(in oklab, var(--room) 62%, transparent)" }} />
    </pattern>
  </defs>
);

// RackTop is the rack but for its words, in its own frame. The caller turns it.
export const RackTop = memo(function RackTop({ shape, look, slats, units, kept }: { shape: Shape; look: Look | undefined; slats: Slat[] | undefined; units: number; kept?: Band[] }) {
  const { x, y, w, h, plate, bay } = shape;
  const quiet = { pointerEvents: "none" } as const;
  const lit = !!look?.ring && !!look.mark;
  const foot = y + h;
  // A rack that is not there yet is its outline alone.
  if (look?.dashed)
    return (
      <>
        <rect className="pl-body" x={x + 0.5} y={y + 0.5} width={w - 1} height={h - 1} style={{ fill: "color-mix(in oklab, var(--page-ink) 8%, transparent)", stroke: "color-mix(in oklab, var(--page-ink) 70%, transparent)", strokeDasharray: "4 3" }} />
        {/* What is reserved in it is counted under the plan, and is seen in it. */}
        {kept?.map((k) => {
          const high = h - 6 - (shape.named ? plate : 0);
          return high > 4 && <rect key={k.lo} data-kept="" x={x + 3} y={y + 3 + high * (1 - k.hi)} width={Math.max(1, w - 6)} height={Math.max(1, high * (k.hi - k.lo))} style={{ ...quiet, fill: "url(#pl-reserved)", opacity: k.behind ? 0.45 : 1 }} />;
        })}
        {shape.named && <path d={`M${x + 1} ${foot - plate}h${w - 2}`} style={{ ...quiet, stroke: "color-mix(in oklab, var(--page-ink) 70%, transparent)", strokeDasharray: "4 3" }} />}
      </>
    );
  const u = bay ? bay.h / units : 0;
  const gauge = look?.gauge != null && look.tint && !look.heat && look.key !== "part" && look.key !== "full" ? look : null;
  return (
    <>
      <rect className="pl-body" x={x + 0.5} y={y + 0.5} width={Math.max(1, w - 1)} height={Math.max(1, h - 1)} style={{ fill: bay ? "var(--panel)" : washOf(look) }} />
      {bay && (
        <g style={quiet}>
          <rect x={bay.x} y={bay.y} width={bay.w} height={bay.h} style={{ fill: "var(--bay)" }} />
          {/* The free units, where they can be told apart. */}
          {u >= 3 && (
            <path d={Array.from({ length: units - 1 }, (_, i) => `M${bay.x} ${Math.round(bay.y + u * (i + 1)) + 0.5}h${bay.w}`).join("")} style={{ stroke: "var(--line-soft)", strokeWidth: 1 }} />
          )}
          {/* Under the devices: one that somebody put there all the same covers it. */}
          {kept?.map((k) => (
            <rect key={k.lo} data-kept="" x={bay.x} y={bay.y + bay.h * (1 - k.hi)} width={bay.w} height={Math.max(1, bay.h * (k.hi - k.lo))} style={{ fill: "url(#pl-reserved)", opacity: k.behind ? 0.45 : 1 }} />
          ))}
          {slats && slatPaths(slats, gauge ? { ...bay, x: bay.x + gaugeWidth(bay.w) + 1.5, w: bay.w - gaugeWidth(bay.w) - 1.5 } : bay, units).map((p) => <path key={p.key} d={p.d} // Under the machines' names a slat is a shade of its colour, and not see-through: the lines
            // of the units ran through the letters of one that takes two.
            style={u >= READABLE ? { fill: `color-mix(in oklab, ${p.css} ${p.behind ? 14 : 34}%, var(--face))` } : { fill: p.css, opacity: p.behind ? 0.42 : 1 }} />)}
          {gauge && <Gauge look={gauge} x={bay.x} y={bay.y} w={gaugeWidth(bay.w)} h={bay.h} />}
        </g>
      )}
      {shape.named && !lit && bay === null && (
        // The name's ground on a rack that is one colour.
        <rect x={x + 1} y={foot - plate} width={w - 2} height={plate - 1} style={{ ...quiet, fill: "var(--panel)" }} />
      )}
      {lit && (bay || shape.named) && <rect x={x + 1} y={foot - plate} width={Math.max(0, w - 2)} height={plate - 1} style={{ ...quiet, fill: look!.mark }} />}
      {/* The front edge: the light of a rack with nothing wrong in it, in two halves where some of
          it is off, dashed where nothing is known; without any the front is a plain line. */}
      {!lit && (
        <g style={quiet}>
          <path d={`M${x + 1} ${foot - 1.75}h${Math.max(0, w - 2)}`} strokeDasharray={look?.dashes ? "4 3" : undefined} style={{ stroke: look?.mark ?? "var(--line-2)", strokeWidth: 2.5 }} />
          {look?.half && <path d={`M${x + w / 2} ${foot - 1.75}h${w / 2 - 1}`} style={{ stroke: OFF_HALF, strokeWidth: 2.5 }} />}
        </g>
      )}
    </>
  );
});

// slatAt is where a device is drawn in its rack, in the rack's own frame: on its slat, or all of the rack where that is
// one colour.
export function slatAt({ bay, x, y, w, h }: Shape, look: Look | undefined, s: Slat): { x: number; y: number; w: number; h: number } {
  if (!bay) return { x, y, w, h };
  const left = look?.gauge != null && look.tint && !look.heat && look.key !== "part" && look.key !== "full" ? gaugeWidth(bay.w) + 1.5 : 0;
  return { x: bay.x + left + (bay.w - left) * s.x, y: bay.y + bay.h * (1 - s.hi), w: (bay.w - left) * s.w, h: Math.max(1, bay.h * (s.hi - s.lo)) };
}

const gaugeWidth = (w: number) => Math.max(2.5, Math.min(14, w * 0.14));

// Gauge is the level of a rack's measure against what it may be, at the side of its devices.
function Gauge({ look, x, y, w, h }: { look: Look; x: number; y: number; w: number; h: number }) {
  const { base, over } = levels(look);
  return (
    <g data-gauge={Math.round(100 * Math.min(1, look.gauge ?? 0))}>
      <rect x={x} y={y} width={w} height={h} style={{ fill: "var(--track)" }} />
      <rect x={x} y={y + h * (1 - base)} width={w} height={h * base} style={{ fill: look.tint }} />
      {over > 0 && <rect x={x} y={y + h * (1 - base - over)} width={w} height={h * over} style={{ fill: "var(--warn-dot)" }} />}
    </g>
  );
}

// RackWords are a rack's name and its number, upright whatever its turn, on its plate. cx and cy
// are the middle of the rack, half its size on the screen, and turn the way its front faces.
export function RackWords({ name, shape, look, cx, cy, turn, plain }: { name: string; shape: Shape; look: Look | undefined; cx: number; cy: number; turn: number; plain?: boolean }) {
  if (!shape.named) return null;
  const { w, h, plate, note, under } = shape;
  const lit = !!look?.ring && !!look.mark && !look.dashed;
  // The middle of the plate: it lies along the front, which is down, left, up or right.
  const off = h / 2 - plate / 2 - (lit ? 0.5 : 1);
  const a = (turn * Math.PI) / 180;
  const px = cx - Math.sin(a) * off;
  const py = cy + Math.cos(a) * off;
  const ink = look?.dashed ? "var(--page-ink)" : lit ? DARK : plain ? "var(--ink-2)" : "var(--ink)";
  const style = (size: number, weight: number) => ({ fill: ink, fontSize: size, fontWeight: weight });
  const long = textWidth(name, NAME);
  if (note && !under) {
    // Side by side, the name at the left of the plate and the number at its right.
    const half = w / 2 - 5;
    return (
      <>
        <text className="mono" x={px - half} y={py + 4} style={style(11, lit ? 650 : 550)}>{name}</text>
        <text className="mono" x={px + half} y={py + 4} textAnchor="end" style={style(11, lit ? 650 : 400)}>{note}</text>
      </>
    );
  }
  const snug = w < long + 8 && turn % 180 === 0;
  return (
    <>
      <text className="mono" x={px} y={py + 4 - (under ? 6 : 0)} textAnchor="middle" style={style(snug ? 10 : 11, lit ? 650 : 550)}>{name}</text>
      {note && <text className="mono" x={px} y={py + 10} textAnchor="middle" style={style(11, lit ? 650 : 400)}>{note}</text>}
    </>
  );
}

// RackNames are the machines' names and readings on their slats, for a rack seen from close by.
// They are written in the rack's own frame and turned half round where that would stand them on
// their heads.
export const RackNames = memo(function RackNames({ shape, slats, flip, gauged }: { shape: Shape; slats: Slat[]; flip: boolean; gauged: boolean }) {
  const { bay } = shape;
  if (!bay) return null;
  const left = gauged ? gaugeWidth(bay.w) + 1.5 : 0;
  return (
    <g style={{ pointerEvents: "none" }}>
      {slats.map((s) => {
        const x = bay.x + left + (bay.w - left) * s.x;
        const w = (bay.w - left) * s.w;
        const top = bay.y + bay.h * (1 - s.hi);
        const h = bay.h * (s.hi - s.lo);
        // As tall as one unit at the most, so that a big machine does not shout.
        const size = Math.min(12, Math.max(7, (bay.h * (s.hi - s.lo) - 1.5) * 0.82));
        const ends = s.says && w > textWidth(s.name, size * 0.62) + textWidth(s.says, size * 0.62) + 24;
        const room = w - 12 - (ends ? textWidth(s.says!, size * 0.62) + 8 : 0);
        const name = textWidth(s.name, size * 0.62) <= room ? s.name : s.name.slice(0, Math.max(0, Math.floor(room / (size * 0.62)) - 1));
        const cy = top + h / 2;
        return (
          <g key={s.id} transform={flip ? `rotate(180 ${x + w / 2} ${cy})` : undefined}>
            <rect x={flip ? x + w - 3.5 : x + 1} y={top + 1} width={2.5} height={Math.max(1, h - 2)} style={{ fill: s.css }} />
            <text className="mono" x={x + 8} y={cy + size * 0.35} style={{ fill: s.behind ? "var(--ink-3)" : "var(--ink)", fontSize: size }}>
              {name}
            </text>
            {ends && (
              <text className="mono" x={x + w - 5} y={cy + size * 0.35} textAnchor="end" style={{ fill: "var(--ink-2)", fontSize: size }}>
                {s.says}
              </text>
            )}
          </g>
        );
      })}
    </g>
  );
});

// Swatch is a rack of the legend: as those it counts, small.
export function Swatch({ row }: { row: Pick<Look, "mark" | "half" | "dashes" | "ring" | "dashed" | "gauge" | "tint"> }) {
  const lit = row.ring && row.mark;
  const level = row.gauge != null ? Math.max(0.12, row.gauge) : 0;
  return (
    <svg width={13} height={18} aria-hidden="true" className="cabinet flex-none">
      <rect x={0.5} y={0.5} width={12} height={17} style={{ fill: row.dashed ? "none" : "var(--panel)", stroke: row.dashed ? "var(--off-dot)" : "var(--line-2)", strokeDasharray: row.dashed ? "2.5 2" : undefined }} />
      {!row.dashed && <rect x={2} y={2} width={9} height={9.5} style={{ fill: "var(--bay)" }} />}
      {row.gauge != null && <rect x={2} y={2 + 9.5 * (1 - level)} width={9} height={9.5 * level} style={{ fill: row.tint }} />}
      {lit && <rect x={1} y={12.5} width={11} height={4.5} style={{ fill: row.mark }} />}
      {!lit && row.mark && <path d="M1 15.75h11" strokeDasharray={row.dashes ? "3 1" : undefined} style={{ stroke: row.mark, strokeWidth: 2.5 }} />}
      {row.half && <path d="M6.5 15.75H12" style={{ stroke: OFF_HALF, strokeWidth: 2.5 }} />}
    </svg>
  );
}
