// The plan as drawn: the room as a sheet of paper with its floor tiles, rulers that name the
// tiles as a raised floor is marked (letters across, numbers down), the floor objects, and the
// racks seen from above with their front edge thick. Everything is computed in screen pixels from
// the view's scale, so lines stay one pixel thin at any zoom and the names stay upright and
// readable; moving the view only shifts what is drawn.
import { memo, useMemo, type ReactNode } from "react";
import { Sky } from "../../components/Sky";
import { useT, type Locale } from "../../i18n";
import { isLocked, type Item, type TextSize } from "../../lib/draft";
import { gapsIn } from "../../lib/draw";
import { bounds, besideOf, clearAlong, footprint, gridLines, overlaps, type Box, type Pos, type Size, type View } from "../../lib/floor";
import { nameOfTile, spanOf, tilesOf, type Axis, type Frame } from "../../lib/frame";
import { textWidth } from "../../lib/text";
import { Dims } from "./Dims";
import type { Look, Slat } from "./paint";
import type { Under } from "./Picture";
import { unitDot, unitLine, type Unit } from "./plant";
import { RackNames, RackTop, RackWords, READABLE, ReservedHatch, shapeOf, slatAt, type Band } from "./RackTop";
import { CUT, Cut, thickOf, Walls, type Door } from "./Walls";

type Words = ReturnType<typeof useT>["t"];

// nameOf is what an item is called: a rack's name, an object's label or else its kind.
export function nameOf(i: Item, t: (k: string) => string): string {
  return i.rack ? i.rack.name : i.obj!.label || t(`plan.obj.${i.obj!.kind}`);
}

// The drawing's own style rules: hover and selection on SVG shapes, kept here with the shapes.
const css = `
.pl-item { cursor: default; }
.pl-edit .pl-item { cursor: grab; }
.pl-edit .pl-locked { cursor: default; }
.pl-draw, .pl-draw .pl-item { cursor: crosshair; }
.pl-lay, .pl-lay .pl-item { cursor: move; }
.pl-body { stroke: var(--ink-3); stroke-width: 1; transition: stroke 120ms; }
.pl-rack .pl-body { stroke: var(--line-2); }
.pl-wall { stroke: var(--face-line); }
.pl-rack { transition: opacity 150ms; }
.pl-item:hover .pl-body { stroke: var(--page-accent); }
.pl-draw .pl-item:hover:not(.pl-sel) .pl-body { stroke: var(--ink-3); }
.pl-sel .pl-body, .pl-sel:hover .pl-body { stroke: var(--page-accent); stroke-width: 3; }
.pl-note { cursor: text; }
.pl-note:hover rect:last-of-type { fill: var(--page-accent) !important; }
.pl-hit { fill: transparent; stroke: transparent; stroke-width: 10; }
/* A drawing on white paper lit the dark plan up, and the lines of one without any paper were black
   on black: dark and light change places there, and the colours stay what they are. A photo does not. */
[data-theme="dark"] .pl-drawn { filter: invert(1) hue-rotate(180deg); }
`;

// A line's screen position, on the half pixel so a one-pixel line is sharp.
const crisp = (v: number) => Math.round(v) + 0.5;

// every is the smallest of 1, 2, 5, 10... tiles that keeps marks at least min pixels apart.
function every(tilePx: number, min: number): number {
  for (const k of [1, 2, 5, 10, 20, 50, 100, 200, 500]) if (k * tilePx >= min) return k;
  return 1000;
}

// HALO is an edge of the floor round the words that stand on it, drawn under the letters.
const HALO = { paintOrder: "stroke", stroke: "var(--floor)", strokeWidth: 3, strokeLinejoin: "round" } as const;

// nameAtFoot is whether a battery unit has its name under its modules: one that is not turned and
// is deep enough for both.
const nameAtFoot = (i: Item, rotation: number, w: number, h: number) => i.obj?.kind === "ups" && rotation === 0 && w >= 44 && h >= 44;

// lined is the kinds of things with lines or holes all over them, which a name would lie on.
const lined = new Set(["cooling", "ups", "tray", "ramp", "tile"]);

// How big words written on the floor are, and the name in the corner of an area, in pixels of the
// screen: the same at every zoom, as all the plan's words are.
export const wordPx: Record<TextSize, number> = { small: 11, normal: 13, large: 18, huge: 26 };
export const zonePx: Record<TextSize, number> = { small: 11, normal: 12, large: 16, huge: 22 };
// FOOT_TWO is how much of a battery unit's depth its name and its device's reading take under
// its modules, in pixels.
const FOOT_TWO = 32;
// UNIT_PX is the size of the line under the name of a unit that says what its device reads.
const UNIT_PX = 11;

// FAR is how far the eye is from the drawing while it moves, in pixels.
const FAR = 1000;

export function Drawing({
  name,
  frame,
  view: live,
  base,
  width,
  height,
  items,
  moved,
  looks,
  slats,
  urgent,
  kept,
  spot,
  selected,
  clashes,
  picture,
  laying,
  editing,
  drawing,
  marquee,
  under,
  marks,
  over,
  units,
  dims,
  alone,
  edge,
  surface,
  handlers,
}: {
  // name is the room's, and frame its floor as it is looked at: everything here is in it.
  name: string;
  frame: Frame;
  view: View;
  // base is the view it is drawn for while the view is on its way to another: the browser then
  // shifts and sizes what is drawn, as one picture, and it is drawn anew once the view has come to
  // rest. Drawn at every step of a wheel, a hall took a tenth of a second each on a slow machine.
  base: View | null;
  width: number;
  height: number;
  items: Item[];
  // moved is where the things under the hand are, by their keys.
  moved: Moved;
  looks: Map<number, Look>;
  // slats are the devices of each rack as they stand in it; spot is the entry of the legend that
  // is pointed at: the racks it does not count step back.
  slats: Map<number, { front: Slat[] }>;
  // urgent are the devices whose edge breathes.
  urgent?: number[];
  // kept are the units of each rack that are reserved.
  kept?: Map<number, Band[]>;
  spot: string | null;
  selected: Set<string>;
  clashes: ReadonlyMap<string, readonly string[]>;
  // picture is the one under the plan, and laying whether its tool is in hand.
  picture: Under | null;
  laying: boolean;
  editing: boolean;
  // drawing is whether a tool is in hand: the pointer then draws wherever it is.
  drawing: boolean;
  marquee: { x: number; y: number; w: number; h: number } | null;
  // under is drawn over the plan and beneath the marks: the cables of the rack picked. marks is
  // what editing draws (Marks.tsx).
  under?: ReactNode;
  marks?: ReactNode;
  // over is what lies on the picture and is none: a field for a length that is typed.
  over?: ReactNode;
  // units are the UPSes, cooling units and sensors that room objects stand for, by the objects' ids: what
  // each says is written under its name.
  units?: ReadonlyMap<number, Unit>;
  // dims is whether the lengths are written beside the walls, and alone whether there is room for one
  // line of them only.
  dims: boolean;
  alone: boolean;
  // edge is how much of the drawing's right and foot is under something else: the tiles' names
  // keep to what is left when the room's own edges are out of sight.
  edge: { right: number; foot: number };
  surface: React.Ref<HTMLDivElement>;
  handlers: React.HTMLAttributes<HTMLDivElement>;
}) {
  const { t } = useT();
  const view = base ?? live;
  // Close by, the machines in the racks on the screen, and in those a little way out of it, have
  // their names: those of a whole hall were thousands of words that no one sees. As words of one
  // string, so that the sheet is drawn again only when another rack comes in.
  const names = useMemo(
    () =>
      items
        .filter((i) => {
          if (!i.rack || (view.s * i.size.d * 0.8) / (i.rack.height_u || 42) < READABLE) return false;
          const b = footprint(moved?.[i.key] ?? i.pos, i.size);
          const [x, y] = [b.x * view.s + view.tx, b.y * view.s + view.ty];
          const [mx, my] = [width / 4, height / 4];
          return x < width + mx && y < height + my && x + b.w * view.s > -mx && y + b.d * view.s > -my;
        })
        .map((i) => i.id)
        .join(),
    [items, moved, view, width, height],
  );
  const close = useMemo(() => new Set(names ? names.split(",").map(Number) : []), [names]);
  const k = live.s / view.s;
  // Where a device is seen now, to be lit there as it is read: on the front of its rack.
  const standing = useMemo(() => new Map([...slats].flatMap(([rack, s]) => s.front.map((d) => [d.id, { rack, slat: d }] as const))), [slats]);
  const cellOf = (id: number) => {
    const d = standing.get(id);
    const i = d && items.find((x) => x.rack && x.id === d.rack);
    if (!i) return null;
    const pos = moved?.[i.key] ?? i.pos;
    const look = looks.get(i.id);
    const { cx, cy, shape } = laid(i, pos, look, live.s);
    const { x, y, w, h } = slatAt(shape, look, d.slat);
    const a = (pos.rotation * Math.PI) / 180;
    const [dx, dy] = [x + w / 2 - cx, y + h / 2 - cy];
    return { x: live.tx + cx + dx * Math.cos(a) - dy * Math.sin(a) - w / 2, y: live.ty + cy + dx * Math.sin(a) + dy * Math.cos(a) - h / 2, w, h, turn: pos.rotation };
  };
  return (
    // What takes the presses is as large as the view whatever is done with the picture on it.
    <div ref={surface} className="relative touch-none select-none" style={{ width, height }} {...handlers}>
      {/* On its way the picture is moved about before an eye, nearer to be larger: scaled, a browser
          lays every word of it out again at each step, which was most of what a zoom took. */}
      <div style={base ? { width, height, perspective: FAR, perspectiveOrigin: "0 0" } : undefined}>
        <div style={base ? { width, height, transformOrigin: "0 0", willChange: "transform", transform: `translate3d(${live.tx / k - view.tx}px, ${live.ty / k - view.ty}px, ${FAR * (1 - 1 / k)}px)` } : undefined}>
          <svg
            width={width}
            height={height}
            className={`block ${editing ? "pl-edit" : ""} ${laying ? "pl-lay" : drawing ? "pl-draw" : ""}`}
            // On the way what was out of the window comes into it, so nothing is cut at its edges.
            style={base ? { overflow: "visible" } : undefined}
            role="img"
            aria-label={t("plan.drawing", { name })}
          >
            <style>{css + (spot ? `.pl-rack:not([data-entry="${spot}"]) { opacity: 0.16; }` : "")}</style>
            {/* In whole pixels, as the one-pixel lines of the sheet stand on the half pixel. */}
            <g transform={`translate(${Math.round(view.tx)} ${Math.round(view.ty)})`}>
              <Sheet frame={frame} s={view.s} items={items} moved={moved} looks={looks} slats={slats} kept={kept} close={close} selected={selected} clashes={clashes} picture={picture} laying={laying} editing={editing} units={units} dims={dims} alone={alone} />
            </g>
            {marquee && (
              <rect x={marquee.x} y={marquee.y} width={marquee.w} height={marquee.h} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1, pointerEvents: "none" }} />
            )}
            {under}
            {marks}
          </svg>
        </div>
      </div>
      {over}
      <Sky find={cellOf} urgent={urgent} />
      {/* Beside the picture and not in it: they stay at the edges while it moves. */}
      <svg width={width} height={height} className="pointer-events-none absolute inset-0" aria-hidden="true">
        <EdgeNames frame={frame} view={live} right={width - edge.right} foot={height - edge.foot} />
      </svg>
    </div>
  );
}

// EdgeNames are the names of the tiles along the foot and the right of the view, once the ruler at
// the top or the left of the room has gone out of it: zoomed in on one row, one still reads which
// tile of the floor a rack stands on.
function EdgeNames({ frame, view: v, right, foot }: { frame: Frame; view: View; right: number; foot: number }) {
  const { tile, x, y } = frame;
  const { w: W, d: D } = frame.room;
  const names = (a: Axis, from: number, min: number, put: (name: string, at: number) => ReactNode) => ticksOf(a, tile, v.s, min).map((i) => put(nameOfTile(a, i), from + midOf(a, tile, i) * v.s));
  // Over the floor only, and not where the two would cross.
  const [x0, x1] = [Math.max(0, v.tx), Math.min(right - 26, v.tx + W * v.s)];
  const [y0, y1] = [Math.max(0, v.ty), Math.min(foot - 20, v.ty + D * v.s)];
  const text = { fill: "var(--ink-2)", fontSize: 11 } as const;
  return (
    <g className="mono" style={{ pointerEvents: "none" }}>
      {v.ty < 18 && v.ty + D * v.s > foot && x1 > x0 && (
        <g data-edge="foot">
          <rect x={x0} y={foot - 20} width={x1 - x0} height={20} style={{ fill: "color-mix(in oklab, var(--floor) 88%, transparent)" }} />
          {names(x, v.tx, wideOf(x, tile), (name, at) => at > x0 + 6 && at < x1 - 6 && <text key={name} x={at} y={foot - 6} textAnchor="middle" style={text}>{name}</text>)}
        </g>
      )}
      {v.tx < 24 && v.tx + W * v.s > right && y1 > y0 && (
        <g data-edge="right">
          <rect x={right - 26} y={y0} width={26} height={y1 - y0} style={{ fill: "color-mix(in oklab, var(--floor) 88%, transparent)" }} />
          {names(y, v.ty, 16, (name, at) => at > y0 + 6 && at < y1 - 6 && <text key={name} x={right - 13} y={at + 3.5} textAnchor="middle" style={text}>{name}</text>)}
        </g>
      )}
    </g>
  );
}

// ticksOf is the tiles of a side whose names there is room for, min pixels apart, midOf where the
// middle of one is, and wideOf the room a name needs that stands along the top: two letters or three
// digits need more than one number.
function ticksOf(a: Axis, tile: number, s: number, min: number): number[] {
  const step = every(tile * s, min);
  const out: number[] = [];
  for (let i = 0; i < tilesOf(a, tile); i += step) out.push(i);
  // The last one may be a part of a tile, whose name would lie on the one before it.
  const [last, before] = [out.at(-1), out.at(-2)];
  if (last !== undefined && before !== undefined && Math.abs(midOf(a, tile, last) - midOf(a, tile, before)) * s < min) out.pop();
  return out;
}
// ruled is where the joints between the tiles of a side are on the screen, as many as stand apart.
function ruled(a: Axis, tile: number, s: number): number[] {
  const step = every(tile * s, 6);
  const out: number[] = [];
  for (let i = 0; i <= tilesOf(a, tile); i += step) out.push(crisp(Math.min(i * tile, a.long) * s));
  return a.back ? out.map((v) => crisp(a.long * s - v)) : out;
}
const midOf = (a: Axis, tile: number, i: number) => {
  const [lo, hi] = spanOf(a, tile, i);
  return (lo + hi) / 2;
};
const wideOf = (a: Axis, tile: number) => (tilesOf(a, tile) > (a.letters ? 26 : 99) ? 24 : 16);

// laid is a rack as it is drawn at a scale, in its own frame: its size on the screen before its
// turn, round the middle of its place.
function laid(i: Item, p: Pos, look: Look | undefined, s: number) {
  const b = footprint(p, i.size);
  const [cx, cy] = [(b.x + b.w / 2) * s, (b.y + b.d / 2) * s];
  const [w, h] = [i.size.w * s, i.size.d * s];
  return { cx, cy, shape: shapeOf(cx - w / 2, cy - h / 2, w, h, i.rack!.name, look?.note, p.rotation % 180 !== 0) };
}

// notesShown is whether any rack of the plan has its number drawn at this scale: the legend then
// says what the number is.
export function notesShown(items: Item[], looks: Map<number, Look>, s: number): boolean {
  return items.some((i) => {
    return !!i.rack && !!looks.get(i.id)?.note && laid(i, i.pos, looks.get(i.id), s).shape.note !== null;
  });
}

// rowName is the row a rack belongs to: the one it says, or what its name starts with before the
// number ("A" of A01).
export const rowName = (i: Item) => i.rack?.row_label || i.rack?.name.match(/^(.*?)[\s._-]*\d+$/)?.[1] || "";

// rowsOf is the rows of racks with their place on the floor: by the row each rack says it is in,
// or else by what its name starts with before the number ("A" of A01). The box is of the
// racks that stand in line, across or down: one carried out of the row stretched it, and the
// row's name followed that one into the aisle.
export function rowsOf(items: Item[], posOf: (i: Item) => Pos): { name: string; box: Box; across: boolean }[] {
  const rows = new Map<string, Box[]>();
  for (const i of items) {
    if (!i.rack) continue;
    const name = rowName(i);
    if (name) rows.set(name, [...(rows.get(name) ?? []), footprint(posOf(i), i.size)]);
  }
  const median = (v: number[]) => v.sort((a, b) => a - b)[v.length >> 1]!;
  return [...rows].map(([name, boxes]) => {
    const x = median(boxes.map((b) => b.x + b.w / 2));
    const y = median(boxes.map((b) => b.y + b.d / 2));
    const acrossLine = boxes.filter((b) => Math.abs(b.y + b.d / 2 - y) < b.d / 2);
    const downLine = boxes.filter((b) => Math.abs(b.x + b.w / 2 - x) < b.w / 2);
    const all = bounds(boxes)!;
    const across = acrossLine.length === downLine.length ? all.w >= all.d : acrossLine.length > downLine.length;
    return { name, across, box: bounds(across ? acrossLine : downLine) ?? all };
  });
}

// levelOf is how high a thing is drawn over the paper. Zones first, then perforated tiles, which
// are the floor, the rest of what stands on it, the racks, and over them the trays and sensors.
export const levelOf = (i: Item) => (!i.obj ? 3 : i.obj.kind === "zone" ? 0 : i.obj.kind === "tile" ? 1 : i.obj.kind === "tray" || i.obj.kind === "sensor" ? 4 : 2);

// What is drawn of one thing hangs on what it is, where it is and how large the plan is drawn: every
// step of a drag and every change of what is picked asks for all of the plan again, and only the
// things that are different are drawn. The things of a plan are made anew whenever one of them
// changes (lib/draft.ts), so they are told apart by what they hold.
type OfOne = { item: Item; pos: Pos };
function unchanged<P extends OfOne>(a: P, b: P): boolean {
  const [p, q] = [a.item, b.item];
  if (p !== q && (p.key !== q.key || p.rack !== q.rack || p.obj !== q.obj || p.size.w !== q.size.w || p.size.d !== q.size.d)) return false;
  if (a.pos !== b.pos && (a.pos.x !== b.pos.x || a.pos.y !== b.pos.y || a.pos.rotation !== b.pos.rotation)) return false;
  return (Object.keys(b) as (keyof P)[]).every((k) => k === "item" || k === "pos" || Object.is(a[k], b[k]));
}

// Where a thing covers the floor, on the screen, with the room's corner at the origin.
const seenBox = (p: Pos, size: Size, s: number): Box => {
  const b = footprint(p, size);
  return { x: b.x * s, y: b.y * s, w: b.w * s, d: b.d * s };
};

// where is the place of each of some things: where it is stored, or where the hand has it. A list
// that nothing of is held is given the same answer through a whole drag, so that it is not drawn
// again for it.
const still = (i: Item) => i.pos;
const where = (list: Item[], moved: Moved) => (moved && list.some((i) => moved[i.key]) ? (i: Item) => moved[i.key] ?? i.pos : still);
export type Moved = Readonly<Record<string, Pos>> | null;

// Sheet is everything of the room at one scale, its corner at the origin, in parts that are each
// drawn again only when something in them changes: the paper, what stands on it, what is picked and
// may be under the hand, and the names.
function Sheet({
  frame,
  s,
  items,
  moved,
  looks,
  slats,
  kept,
  close,
  selected,
  clashes,
  picture,
  laying,
  editing,
  units,
  dims,
  alone,
}: {
  frame: Frame;
  s: number;
  items: Item[];
  moved: Moved;
  looks: Map<number, Look>;
  slats: Map<number, { front: Slat[] }>;
  kept?: Map<number, Band[]>;
  // close is the racks near enough for the names of their machines.
  close: ReadonlySet<number>;
  selected: Set<string>;
  clashes: ReadonlyMap<string, readonly string[]>;
  picture: Under | null;
  laying: boolean;
  editing: boolean;
  units?: ReadonlyMap<number, Unit>;
  dims: boolean;
  alone: boolean;
}) {
  // What is picked goes over the rest, so a rack being moved is not hidden under the one it
  // passes; a zone stays under all of it, the picked ones over the others. A wall goes under the
  // doors in it.
  const { areas, held, rest, up, racks, rows, doors } = useMemo(() => {
    const order = (i: Item) => levelOf(i) - (i.obj?.kind === "wall" ? 0.5 : 0);
    const sorted = [...items].sort((a, b) => order(a) - order(b));
    const zone = (i: Item) => i.obj?.kind === "zone";
    return {
      areas: sorted.filter((i) => zone(i) && !selected.has(i.key)),
      held: sorted.filter((i) => zone(i) && selected.has(i.key)),
      rest: sorted.filter((i) => !zone(i) && !selected.has(i.key)),
      up: sorted.filter((i) => !zone(i) && selected.has(i.key)),
      racks: items.filter((i) => i.rack),
      // What a row is made of (lib/dims.ts).
      rows: items.filter((i) => i.rack || i.obj?.kind === "cooling"),
      doors: items.filter((i) => i.obj?.kind === "door"),
    };
  }, [items, selected]);
  const doorsAt = where(doors, moved);
  const swings = useMemo<Door[]>(() => doors.map((i) => ({ box: footprint(doorsAt(i), i.size), rotation: doorsAt(i).rotation })), [doors, doorsAt]);
  // Where the racks stand on the screen, for the name of a tray that hangs over them.
  const standing = useMemo(() => racks.map((i) => seenBox(i.pos, i.size, s)), [racks, s]);
  const all = { s, looks, slats, kept, units, doors: swings, editing };
  const names = { s, floor: frame.room, looks, slats, units, close, standing };
  const shades = frame.tile * s >= 14;
  // The floor under what is picked, for the rulers.
  const picked = selected.size ? bounds([...held, ...up].map((i) => footprint(moved?.[i.key] ?? i.pos, i.size))) : null;
  return (
    <>
      <Cut />
      <Paper frame={frame} s={s} doors={swings} picture={picture} laying={laying} editing={editing} />
      <Ground list={rest} posOf={where(rest, moved)} s={s} looks={looks} shades={shades} />
      <Ground list={up} posOf={where(up, moved)} s={s} looks={looks} shades={shades} />
      <Rulers frame={frame} s={s} x={picked?.x} y={picked?.y} w={picked?.w} d={picked?.d} />
      {dims && <Dims frame={frame} s={s} rows={rows} posOf={where(rows, moved)} picked={picked} alone={alone} />}
      {/* What is not picked, its names over it, then what is, its names over that: a rack carried
          across another hides that one's name with it. */}
      {!!kept?.size && <ReservedHatch />}
      <g>
        <Shapes list={areas} posOf={still} up={false} {...all} />
        <Shapes list={held} posOf={where(held, moved)} up {...all} />
        <Shapes list={rest} posOf={where(rest, moved)} up={false} {...all} />
        <g style={{ pointerEvents: "none" }}>
          <Names list={areas} posOf={still} {...names} />
          <Names list={held} posOf={where(held, moved)} {...names} />
          <Names list={rest} posOf={where(rest, moved)} {...names} />
        </g>
      </g>
      <g>
        <Shapes list={up} posOf={where(up, moved)} up {...all} />
        <Shared items={items} moved={moved} clashes={clashes} s={s} />
        <g style={{ pointerEvents: "none" }}>
          <Names list={up} posOf={where(up, moved)} {...names} />
        </g>
      </g>
      <RowNames racks={racks} posOf={where(racks, moved)} s={s} />
    </>
  );
}

// Paper is the floor between its walls, with the picture under the plan and the joints of the tiles.
const Paper = memo(function Paper({ frame, s, doors, picture, laying, editing }: { frame: Frame; s: number; doors: Door[]; picture: Under | null; laying: boolean; editing: boolean }) {
  const X = (mm: number) => mm * s;
  const Y = X;
  const { w: W, d: D } = frame.room;
  const tile = frame.tile;

  // The joints of the floor's tiles: racks are set out on them. A line every metre as well did not
  // fall on the tiles' lines (600 mm and 1000 mm do not nest) and cut the floor into cells of
  // three widths. Zoomed out, they are every 2, 5, 10 tiles, still on tile edges. The plan that is
  // drawn on has them as lines; to look at, the corners where four tiles meet are enough, and the
  // racks stand out of them.
  const tilePx = tile * s;
  const lineStep = tile * every(tilePx, editing ? 6 : 14);
  // Counted from where the room begins as it is stored, whichever way it is seen.
  const lines = (a: Axis) => gridLines(a.long, lineStep).slice(1, -1).map((v) => (a.back ? a.long - v : v));
  const [gx, gy] = [lines(frame.x), lines(frame.y)];
  const joints = editing
    ? gx.map((x) => `M${crisp(X(x))} 0V${Y(D)}`).join("") + gy.map((y) => `M0 ${crisp(Y(y))}H${X(W)}`).join("")
    : gx.flatMap((x) => gy.map((y) => `M${crisp(X(x)) - 3} ${crisp(Y(y))}h6m-3 -3v6`)).join("");
  return (
    <>
      <clipPath id="pl-floor">
        <rect x={0} y={0} width={W * s} height={D * s} />
      </clipPath>
      {/* The walls, with their openings, and the floor between them. */}
      <Walls frame={frame} s={s} doors={doors} />
      <rect data-paper="" x={X(0)} y={Y(0)} width={W * s} height={D * s} style={{ fill: "var(--floor)" }} />
      {picture && (
        // Cut at the walls, but while it is being laid: what of it lies outside is seen then.
        <svg x={0} y={0} width={W * s} height={D * s} style={{ overflow: laying ? "visible" : "hidden", pointerEvents: "none" }}>
          <g transform={frame.turn ? turnedBy(frame, s) : undefined}>
            <image
              className={picture.drawn ? "pl-drawn" : ""}
              data-picture=""
              href={picture.url}
              x={X(picture.x)}
              y={Y(picture.y)}
              width={X(picture.width)}
              height={Y(picture.depth)}
              preserveAspectRatio="none"
              style={{ opacity: picture.opacity / 100 }}
            />
            {laying && <rect x={X(picture.x)} y={Y(picture.y)} width={X(picture.width)} height={Y(picture.depth)} style={{ fill: "none", stroke: "var(--page-accent)", strokeWidth: 1.5, strokeDasharray: "6 4" }} />}
          </g>
        </svg>
      )}
      <path d={joints} style={{ fill: "none", stroke: editing ? "var(--line)" : "var(--line-2)", pointerEvents: "none" }} />
    </>
  );
});

// turnedBy is what turns something drawn as it is stored, the picture under the plan, with the room.
function turnedBy(f: Frame, s: number): string {
  const [o, x, y] = [f.seePoint({ x: 0, y: 0 }), f.seePoint({ x: 1, y: 0 }), f.seePoint({ x: 0, y: 1 })];
  return `matrix(${x.x - o.x} ${x.y - o.y} ${y.x - o.x} ${y.y - o.y} ${o.x * s} ${o.y * s})`;
}

// Ground is what the racks do to the floor: the air in front of them, where each takes it in, in the
// colour of its degrees, fainter in three steps as it gets further off (cold aisles are seen by it,
// and where one is warm), and what they keep the light off, a step down and to the right.
const Ground = memo(function Ground({ list, posOf, s, looks, shades }: { list: Item[]; posOf: (i: Item) => Pos; s: number; looks: Map<number, Look>; shades: boolean }) {
  const racks = list.filter((i) => i.rack);
  const bands = racks.flatMap((i) => {
    const look = looks.get(i.id);
    if (!look?.heat || !look.tint) return [];
    const { cx, cy, shape } = laid(i, posOf(i), look, s);
    const deep = 300 * s;
    const turn = posOf(i).rotation;
    return [0.46, 0.27, 0.12].map((a, k) => (
      <rect key={`${i.key}.${k}`} x={shape.x} y={shape.y + shape.h + deep * k} width={shape.w} height={deep} transform={turn ? `rotate(${turn} ${cx} ${cy})` : undefined} style={{ fill: look.tint, opacity: a }} />
    ));
  });
  const under = shades ? racks.filter((i) => !looks.get(i.id)?.dashed).map((i) => seenBox(posOf(i), i.size, s)) : [];
  return (
    <>
      {bands.length > 0 && (
        <g className="cabinet" style={{ pointerEvents: "none" }} clipPath="url(#pl-floor)">
          {bands}
        </g>
      )}
      {under.length > 0 && <path d={under.map((b) => `M${b.x + 2} ${b.y + 3}h${b.w}v${b.d}h${-b.w}z`).join("")} style={{ fill: "var(--shade)", pointerEvents: "none" }} />}
    </>
  );
});

// Rulers are the tiles' names along the top and the left edge, outside the paper, at their middles:
// columns by letters, rows by numbers, as the tiles of a raised floor are marked, so that "rack at
// C4" on the plan is the tile in the room. x, y, w and d are the floor under what is picked: the
// tiles it stands on are marked on both.
const Rulers = memo(function Rulers({ frame, s, x, y, w = 0, d = 0 }: { frame: Frame; s: number; x?: number; y?: number; w?: number; d?: number }) {
  const { w: W, d: D } = frame.room;
  const { tile, x: across, y: down } = frame;
  const thick = thickOf(s);
  const under = x !== undefined && y !== undefined ? { x, y, w, d } : null;
  const over = under && overlaps(under, { x: 0, y: 0, w: W, d: D }) ? { x: Math.max(0, under.x), y: Math.max(0, under.y), w: Math.min(W, under.x + under.w) - Math.max(0, under.x), d: Math.min(D, under.y + under.d) - Math.max(0, under.y) } : null;
  const inside = (a: Axis, i: number, from: number | undefined, long = 0) => {
    const [lo, hi] = spanOf(a, tile, i);
    return from !== undefined && hi > from + 1 && lo < from + long - 1;
  };
  const marked = { fill: "var(--ink)", fontWeight: 600 };
  return (
    <g className="mono" style={{ fill: "var(--ink-3)", fontSize: 11 }}>
      {over && (
        <>
          <rect x={over.x * s} y={-thick} width={over.w * s} height={thick} style={{ fill: "var(--page-accent)" }} />
          <rect x={-thick} y={over.y * s} width={thick} height={over.d * s} style={{ fill: "var(--page-accent)" }} />
        </>
      )}
      {/* A stroke at each joint of the tiles between their names, as on a ruler. */}
      <path d={ruled(across, tile, s).map((v) => `M${v} ${-thick}v-4`).join("") + ruled(down, tile, s).map((v) => `M${-thick} ${v}h-4`).join("")} style={{ fill: "none", stroke: "var(--dim)" }} />
      {ticksOf(across, tile, s, wideOf(across, tile)).map((i) => (
        <text key={`rx${i}`} x={midOf(across, tile, i) * s} y={-thick - 7} textAnchor="middle" style={inside(across, i, over?.x, over?.w) ? marked : undefined}>
          {nameOfTile(across, i)}
        </text>
      ))}
      {ticksOf(down, tile, s, 16).map((i) => (
        <text key={`ry${i}`} x={-thick - 6} y={midOf(down, tile, i) * s + 3.5} textAnchor="end" style={inside(down, i, over?.y, over?.d) ? marked : undefined}>
          {nameOfTile(down, i)}
        </text>
      ))}
    </g>
  );
});

// RowNames: zoomed out, the racks are too small for their names, and each row of them is named at its
// end instead, so that a big room is not a field of boxes without a word.
const RowNames = memo(function RowNames({ racks, posOf, s }: { racks: Item[]; posOf: (i: Item) => Pos; s: number }) {
  const named = racks.filter((i) => laid(i, posOf(i), undefined, s).shape.named).length;
  if (named * 2 >= racks.length) return null;
  return rowsOf(racks, posOf).map(({ name, box, across }) => (
    // At the left end of a row that runs across, at the head of one that runs down.
    <text
      key={`row-${name}`}
      x={across ? box.x * s - 6 : (box.x + box.w / 2) * s}
      y={across ? (box.y + box.d / 2) * s + 4 : box.y * s - 6}
      textAnchor={across ? "end" : "middle"}
      style={{ fill: "var(--ink-2)", fontSize: 12, fontWeight: 600, pointerEvents: "none", ...HALO }}
    >
      {name}
    </text>
  ));
});

// Shared is the floor that two things stand on at once, hatched in red over both: an outline
// alone looked like that of a rack with a failed device.
const Shared = memo(function Shared({ items, moved, clashes, s }: { items: Item[]; moved: Moved; clashes: ReadonlyMap<string, readonly string[]>; s: number }) {
  if (!clashes.size) return null;
  const boxOf = new Map(items.filter((i) => clashes.has(i.key)).map((i) => [i.key, footprint(moved?.[i.key] ?? i.pos, i.size)]));
  // One shape for all of it, each piece of floor once: twenty racks lined up on one spot share
  // it two hundred times over.
  const floor = new Set<string>();
  for (const [key, others] of clashes) {
    const A = boxOf.get(key);
    for (const other of others) {
      const B = boxOf.get(other);
      if (key > other || !A || !B) continue;
      const [x, y] = [Math.max(A.x, B.x), Math.max(A.y, B.y)];
      const [w, h] = [Math.min(A.x + A.w, B.x + B.w) - x, Math.min(A.y + A.d, B.y + B.d) - y];
      // A sliver of a few millimetres is still to be seen.
      floor.add(`M${x * s} ${y * s}h${Math.max(2, w * s)}v${Math.max(2, h * s)}h${-Math.max(2, w * s)}z`);
    }
  }
  return (
    <g data-overlaps="" style={{ pointerEvents: "none" }}>
      <defs>
        <pattern id="pl-overlap" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="6" height="6" style={{ fill: "color-mix(in oklab, var(--bad-dot) 22%, transparent)" }} />
          <rect width="2" height="6" style={{ fill: "var(--bad-dot)" }} />
        </pattern>
      </defs>
      <path data-shared={floor.size} d={[...floor].join("")} style={{ fill: "url(#pl-overlap)", stroke: "var(--bad-dot)" }} />
    </g>
  );
});

// Shapes are the things of a list, and Names what is written on them.
type OfAll = { list: Item[]; posOf: (i: Item) => Pos; s: number; looks: Map<number, Look>; slats: Map<number, { front: Slat[] }>; kept?: Map<number, Band[]>; units?: ReadonlyMap<number, Unit> };
const Shapes = memo(function Shapes({ list, posOf, s, looks, slats, kept, units, up, doors, editing }: OfAll & { up: boolean; doors: Door[]; editing: boolean }) {
  return list.map((i) => {
    if (i.rack) return <RackShape key={i.key} item={i} pos={posOf(i)} s={s} up={up} look={looks.get(i.id)} slats={slats.get(i.id)?.front} kept={kept?.get(i.id)} />;
    // Only a wall is open where a door is.
    return <ThingShape key={i.key} item={i} pos={posOf(i)} s={s} up={up} editing={editing} unit={units?.get(i.id)} doors={i.obj!.kind === "wall" ? doors : undefined} />;
  });
});
const Names = memo(function Names({ list, posOf, s, floor, looks, slats, units, close, standing }: OfAll & { floor: Box; close: ReadonlySet<number>; standing: Box[] }) {
  return list.map((i) => {
    if (i.rack) return <RackName key={i.key} item={i} pos={posOf(i)} s={s} look={looks.get(i.id)} slats={close.has(i.id) ? slats.get(i.id)?.front : undefined} />;
    return <ThingName key={i.key} item={i} pos={posOf(i)} s={s} floor={floor} unit={units?.get(i.id)} standing={i.obj!.kind === "tray" || i.obj!.kind === "sensor" ? standing : undefined} />;
  });
});

// batteryReading is where a battery unit whose name would stand under its modules has its
// device's reading: under the name there ("foot") where the unit is deep enough to leave its
// modules in sight, or else in the middle with the name ("middle"), its modules given up for
// the two lines. Nothing where the line does not fit across it.
function batteryReading(t: Words, locale: Locale, i: Item, rotation: number, u: Unit | undefined, w: number, h: number): { at: "foot" | "middle"; words: string } | null {
  if (!u || !nameAtFoot(i, rotation, w, h)) return null;
  const line = unitLine(t, locale, u);
  const fits = (words: string) => words !== "" && textWidth(words, 6.8) * (UNIT_PX / 12) + (line.level === "ok" ? 0 : 10) + 8 <= w;
  const words = fits(line.text) ? line.text : fits(line.short) ? line.short : "";
  if (!words) return null;
  return { at: h >= FOOT_TWO + 19 ? "foot" : "middle", words };
}

// RackShape is a rack on the floor. A cabinet: graphite in either theme, as racks are drawn
// everywhere (app.css).
const RackShape = memo(function RackShape({ item: i, pos: p, s, up, look, slats, kept }: OfOne & { s: number; up: boolean; look?: Look; slats?: Slat[]; kept?: Band[] }) {
  const { cx, cy, shape } = laid(i, p, look, s);
  return (
    <g data-key={i.key} data-entry={look?.key} aria-label={i.rack!.name} className={`cabinet pl-rack ${classOf(i, up)}`} transform={p.rotation ? `rotate(${p.rotation} ${cx} ${cy})` : undefined}>
      <RackTop shape={shape} look={look} slats={slats} kept={kept} units={i.rack!.height_u || 42} />
    </g>
  );
}, unchanged);
const classOf = (i: Item, up: boolean) => `pl-item ${up ? "pl-sel" : ""} ${isLocked(i) ? "pl-locked" : ""}`;

// ThingShape is a floor object, as large as it is before its turn.
const ThingShape = memo(function ThingShape({ item: i, pos: p, s, up, editing, unit, doors }: OfOne & { s: number; up: boolean; editing: boolean; unit?: Unit; doors?: Door[] }) {
  const { t, locale } = useT();
  const [rx, ry, rw, rh] = [p.x * s, p.y * s, i.size.w * s, i.size.d * s];
  const turn = p.rotation ? `rotate(${p.rotation} ${rx + rw / 2} ${ry + rh / 2})` : undefined;
  const thing = <FloorObject item={i} cls={classOf(i, up)} rx={rx} ry={ry} rw={rw} rh={rh} turn={turn} sideways={p.rotation % 180 !== 0} editing={editing} reads={batteryReading(t, locale, i, p.rotation, unit, rw, rh)?.at} says={unit && unitLine(t, locale, unit)} />;
  const gaps = doors ? gapsIn(footprint(p, i.size), doors) : [];
  if (!gaps.length) return thing;
  return (
    <>
      {thing}
      {/* Open where a door is. A press there still takes the wall. */}
      {gaps.map((g, k) => {
        const level = g.w >= g.d || p.rotation % 180 === 0;
        const [x, y, w, h] = [g.x * s, g.y * s, g.w * s, g.d * s];
        return (
          <g key={k} style={{ pointerEvents: "none" }}>
            <rect data-gap="" x={x - (level ? 0 : 1)} y={y - (level ? 1 : 0)} width={w + (level ? 0 : 2)} height={h + (level ? 2 : 0)} style={{ fill: "var(--floor)" }} />
            {/* The ends of the wall at either side of it. */}
            <path d={level ? `M${x} ${y}v${h}M${x + w} ${y}v${h}` : `M${x} ${y}h${w}M${x} ${y + h}h${w}`} style={{ stroke: "var(--face-line)" }} />
          </g>
        );
      })}
    </>
  );
}, unchanged);

// RackName is a rack's name on its plate, upright whatever its turn, where it fits; and with slats
// the names of its machines, for one seen from close by.
const RackName = memo(function RackName({ item: i, pos, s, look, slats }: OfOne & { s: number; look?: Look; slats?: Slat[] }) {
  const { cx, cy, shape } = laid(i, pos, look, s);
  const turn = pos.rotation;
  return (
    <g data-entry={look?.key} className="cabinet pl-rack">
      {slats && (
        <g transform={turn ? `rotate(${turn} ${cx} ${cy})` : undefined}>
          <RackNames shape={shape} slats={slats} flip={turn === 180 || turn === 90} gauged={look?.gauge != null && !look.heat && look.key !== "part" && look.key !== "full"} />
        </g>
      )}
      <RackWords name={i.rack!.name} shape={shape} look={look} cx={cx} cy={cy} turn={turn} plain={!look?.mark && look?.gauge == null} />
    </g>
  );
}, unchanged);

// ThingName is what is written on a floor object, upright whatever its turn, where it fits. standing
// is where the racks are, for the name of what hangs over them.
const ThingName = memo(function ThingName({ item: i, pos, s, floor, unit: kept, standing }: OfOne & { s: number; floor: Box; unit?: Unit; standing?: Box[] }) {
  const { t, locale } = useT();
  const { x: bx, y: by, w: bw, d: bh } = seenBox(pos, i.size, s);
  const o = i.obj!;
  // Walls, columns and doors are plain by their shape; the rest say what they are.
  const text = o.label || (["label", "wall", "column", "door", "tile", "tray", "ramp", "sensor", "arrow"].includes(o.kind) ? "" : t(`plan.obj.${o.kind}`));
  if (!text) return null;
  const big = o.kind === "label";
  const px = big ? wordPx[o.text_size ?? "normal"] : o.kind === "zone" ? zonePx[o.text_size ?? "normal"] : 12;
  const long = (textWidth(text, 6.8) * px) / 12;
  if (o.kind === "door") {
    // Inside the swing of the leaf, off the hinge: in the middle of its box the name lay on
    // the arc. The hinge is the corner at the front left before the turn.
    const r = Math.min(i.size.w, i.size.d) * s;
    if (long > r * 0.82 || r < 28) return null;
    const a = (pos.rotation * Math.PI) / 180;
    const at = (x: number, y: number) => [x * Math.cos(a) - y * Math.sin(a), x * Math.sin(a) + y * Math.cos(a)] as const;
    // From the middle of the door to its hinge, and from there across the swing.
    const [hx, hy] = at((-i.size.w * s) / 2, (i.size.d * s) / 2);
    const [dx, dy] = at(1, -1);
    return (
      <text x={bx + bw / 2 + hx + Math.sign(dx) * r * 0.42} y={by + bh / 2 + hy + Math.sign(dy) * r * 0.3 + 4} textAnchor="middle" style={{ fill: "var(--ink-2)", fontSize: 12 }}>
        {text}
      </text>
    );
  }
  if (o.kind === "sensor")
  {
    // Too small for its name, which stands beside it once the racks' own are to be read, with what the probe it
    // stands for says under it. The light of what is wrong is drawn however small it is.
    const said = kept ? unitLine(t, locale, kept) : null;
    const light = said ? unitDot[said.level] : null;
    const [cx, cy] = [bx + bw / 2, by + bh / 2];
    const near = s * 600 >= 24;
    if (!near && !light) return null;
    const wide = Math.max(textWidth(text, 6.8) * (11 / 12), textWidth(said?.short ?? "", 6.8) * (UNIT_PX / 12));
    const at = besideOf({ x: bx, y: by, w: bw, d: bh }, wide, said?.short ? 26 : 13, standing ?? [], { x: 0, y: 0, w: floor.w * s, d: floor.d * s });
    // Beside it they begin at it, and to its left they end there; under and over it they are about its middle.
    const [tx, anchor] = at.x >= bx + bw ? [at.x, "start" as const] : at.x + at.w <= bx ? [at.x + at.w, "end" as const] : [cx, "middle" as const];
    return (
      <g data-probe={said?.level}>
        {light && <circle data-lit={said!.level} cx={cx} cy={cy} r={Math.max(3, Math.min(bw, bh) * 0.24)} style={{ fill: light, stroke: "var(--panel)", strokeWidth: 1.5, paintOrder: "stroke" }} />}
        {near && (
          <text x={tx} y={at.y + 11} textAnchor={anchor} style={{ fill: "var(--ink-2)", fontSize: 11, ...HALO }}>
            {text}
          </text>
        )}
        {near && said?.short && (
          <text x={tx} y={at.y + 24} textAnchor={anchor} className="tabular-nums" style={{ fill: "var(--ink)", fontSize: UNIT_PX, ...HALO }}>
            {said.short}
          </text>
        )}
      </g>
    );
  }
  if (o.kind === "fan" || o.kind === "arrow")
    // Under them: over the blades or the shaft the words were not to be read.
    return s * 600 < 24 ? null : (
      <text x={bx + bw / 2} y={by + bh + 12} textAnchor="middle" style={{ fill: "var(--ink-2)", fontSize: 11, ...HALO }}>
        {text}
      </text>
    );
  // A tall narrow unit has its words running up it, as its louvres do.
  const upright = !big && o.kind !== "zone" && bw < long + 8 && bh >= long + 12 && bw >= 16;
  // The light of a UPS or a cooling unit that stands for a device is drawn whatever room its
  // words have: only the words give way. Dropped with them, a leak or a UPS on its battery looked
  // like any quiet unit on the page people glance at.
  const level = kept ? unitLine(t, locale, kept).level : undefined;
  const lit = level ? unitDot[level] : null;
  // The light alone, in the middle of the box, with a ring of the box's ground over louvres and fans.
  const alone = (x: number, y: number) => (
    <circle data-lit={level} cx={x} cy={y} r={3.5} style={{ fill: lit!, stroke: "var(--block)", strokeWidth: 2, paintOrder: "stroke" }} />
  );
  if (!big && !upright && (bw < long + 8 || bh < 14)) return lit ? alone(bx + bw / 2, by + bh / 2) : null;
  // A zone's name sits in its corner, out of the way of the racks inside it.
  if (o.kind === "zone")
    return (
      <text x={bx + 6} y={by + 4 + Math.round(px * 0.87)} style={{ fill: "var(--ink-3)", fontSize: px }}>
        {text}
      </text>
    );
  const off = o.kind === "tray" ? clearAlong({ x: bx, y: by, w: bw, d: bh }, long, px, standing ?? [], { x: 0, y: 0, w: floor.w * s, d: floor.d * s }) : 0;
  if (off === null) return null;
  const battery = batteryReading(t, locale, i, pos.rotation, kept, bw, bh);
  const atFoot = battery?.at === "foot" ? battery.words : "";
  if (atFoot) {
    const line = unitLine(t, locale, kept!);
    const dot = unitDot[line.level];
    const wide = textWidth(atFoot, 6.8) * (UNIT_PX / 12);
    const fx = bx + bw / 2;
    // Under the modules: the name, then the reading at the very foot.
    return (
      <g data-unit={line.level}>
        <text x={fx} y={by + bh - FOOT_TWO + Math.round(px * 0.95)} textAnchor="middle" style={{ fill: "var(--ink-2)", fontSize: px }}>
          {text}
        </text>
        {dot && <circle cx={fx - wide / 2 - 2} cy={by + bh - 7 - UNIT_PX * 0.32} r={3} style={{ fill: dot }} />}
        <text x={fx + (dot ? 5 : 0)} y={by + bh - 7} textAnchor="middle" className="tabular-nums" style={{ fill: "var(--ink)", fontSize: UNIT_PX }}>
          {atFoot}
        </text>
      </g>
    );
  }
  const low = nameAtFoot(i, pos.rotation, bw, bh) && !upright && battery?.at !== "middle";
  const cx = bx + bw / 2 + (bw >= bh ? off : 0);
  const cy = low ? by + bh - 13 : by + bh / 2 + (bw >= bh ? 0 : off);
  // A UPS or a cooling unit that stands for a device has what it says under its name, in full
  // or as the reading alone, where either fits across the box and two lines fit along it.
  const unit = kept && !low ? unitLine(t, locale, kept) : null;
  const [across, along] = upright ? [bw, bh] : [bh, bw];
  const reading = unit ? readingIn(unit, across, along, px) : "";
  if (reading) {
    const wide = textWidth(reading, 6.8) * (UNIT_PX / 12);
    const dot = unitDot[unit!.level];
    // The plate under them, which ends inside the box: as wide as it, it took the lines of its sides away.
    const under = Math.min(Math.max(long, wide + (dot ? 10 : 0)) + 8, along - 2);
    // The two lines stand about the middle: the name above, the reading under it.
    const [ny, ry] = [cy - Math.round(UNIT_PX * 0.55), cy + Math.round(px * 0.95)];
    return (
      <g transform={upright ? `rotate(-90 ${cx} ${cy})` : undefined} data-unit={unit!.level}>
        {lined.has(o.kind) && <rect x={cx - under / 2} y={ny - px * 0.72} width={under} height={ry - ny + px * 1.3} style={{ fill: "var(--block)" }} />}
        <text x={cx} y={ny + Math.round(px * 0.34)} textAnchor="middle" style={{ fill: "var(--ink-2)", fontSize: px }}>
          {text}
        </text>
        {dot && <circle cx={cx - wide / 2 - 2} cy={ry - UNIT_PX * 0.32} r={3} style={{ fill: dot }} />}
        <text x={cx + (dot ? 5 : 0)} y={ry} textAnchor="middle" className="tabular-nums" style={{ fill: "var(--ink)", fontSize: UNIT_PX }}>
          {reading}
        </text>
      </g>
    );
  }
  // With a light, it stands before the name where both fit along the box, and alone where only
  // the name would.
  if (lit && long + 18 > along) return alone(bx + bw / 2, by + bh / 2);
  const dotted = lit ? 10 : 0;
  return (
    <g transform={upright ? `rotate(-90 ${cx} ${cy})` : undefined} data-lit={lit ? level : undefined}>
      {/* Over louvres, rungs or holes the name lies on a plate of the thing's own ground: an edge
          round the letters left the lines in sight between them, striking the name through. */}
      {lined.has(o.kind) && !low && (
        <rect
          x={cx - Math.min(long + dotted + 8, along - 2) / 2}
          y={cy - px * 0.72}
          width={Math.min(long + dotted + 8, along - 2)}
          height={px * 1.44}
          style={{ fill: o.kind === "tray" ? "var(--panel)" : "var(--block)" }}
        />
      )}
      {lit && <circle cx={cx - long / 2 - 2} cy={cy} r={3} style={{ fill: lit }} />}
      <text x={cx + dotted / 2} y={cy + Math.round(px * 0.34)} textAnchor="middle" style={{ fill: o.kind === "wall" || o.kind === "column" ? "var(--panel)" : "var(--ink-2)", fontSize: px, fontWeight: big ? 600 : 400, ...(o.kind === "panel" ? { ...HALO, stroke: "var(--block)" } : {}) }}>
        {text}
      </text>
    </g>
  );
}, unchanged);

// fansOf is where the fans of a cooling unit are along its longer side, and how large: spread over
// all of it, or, where its name stands in the middle and takes long of it, over what is free at
// both ends. Fans under the name were cut through by it.
export function fansOf(far: number, near: number, long: number): { at: number[]; r: number } {
  const free = long > 0 ? (far - long) / 2 : far;
  const n = Math.max(1, Math.min(long > 0 ? 3 : 6, Math.round(free / (near * 0.95))));
  const r = Math.min(near * 0.36, (free / n) * 0.42);
  if (r <= 4) return { at: [], r: 0 };
  const half = Array.from({ length: n }, (_, k) => (free * (k + 0.5)) / n);
  return { at: long > 0 ? [...half, ...half.map((v) => far - v).reverse()] : half, r };
}
// alongOf is how much of the longer side of a unit its name takes: nothing when it is not drawn,
// the height of its plate or, running the same way as the unit, its length. says is the unit's own line under its name,
// which can be the longer one.
export function alongOf(text: string, w: number, h: number, says?: UnitLine): number {
  const long = textWidth(text, 6.8);
  const upright = w < long + 8 && h >= long + 12 && w >= 16;
  if (!upright && (w < long + 8 || h < 14)) return 0;
  const line = says ? readingIn(says, upright ? w : h, upright ? h : w) : "";
  const under = line ? textWidth(line, 6.8) * (UNIT_PX / 12) + (says!.level === "ok" ? 0 : 10) : 0;
  return upright || w > h ? Math.max(long, under) + 10 : line ? 34 : 20;
}

type UnitLine = ReturnType<typeof unitLine>;

// readingIn is what of a unit's own line goes under its name: all of it or the reading alone, where that fits along the box
// and two lines fit across it. All of it has more room at its ends: where it is tight the short one looks better.
function readingIn(line: UnitLine, across: number, along: number, px = 12): string {
  const fits = (words: string, room: number) => words !== "" && textWidth(words, 6.8) * (UNIT_PX / 12) + (line.level === "ok" ? 0 : 10) + room <= along;
  return across >= px + UNIT_PX + 14 ? (fits(line.text, 10) ? line.text : fits(line.short, 5) ? line.short : "") : "";
}

// FloorObject draws one thing on the floor that is not a rack, each kind by its silhouette, all
// in the grey of the paper: colour is kept for what the racks mean.
function FloorObject({ item, cls, rx, ry, rw, rh, turn, sideways, editing, reads, says }: { item: Item; cls: string; rx: number; ry: number; rw: number; rh: number; turn?: string; sideways: boolean; editing: boolean; reads?: "foot" | "middle"; says?: UnitLine }) {
  const { t } = useT();
  const o = item.obj!;
  const name = nameOf(item, t);
  const inner: ReactNode[] = [];
  switch (o.kind) {
    case "zone":
      // An aisle or area: a dashed outline over a faint wash. Only its edge takes a click, so a
      // drag inside it can still box-select the racks in it.
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect x={rx} y={ry} width={rw} height={rh} style={{ fill: "color-mix(in oklab, var(--ink-3) 7%, transparent)", stroke: "none", pointerEvents: "none" }} />
          <rect className="pl-hit" x={rx} y={ry} width={rw} height={rh} style={{ fill: "none" }} />
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "none", strokeDasharray: "6 4", pointerEvents: "none" }} />
        </g>
      );
    case "wall":
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect className="pl-body pl-wall" x={rx} y={ry} width={rw} height={rh} style={{ fill: CUT }} />
        </g>
      );
    case "column":
      inner.push(
        <line key="a" x1={rx} y1={ry} x2={rx + rw} y2={ry + rh} style={{ stroke: "var(--panel)", strokeWidth: 1 }} />,
        <line key="b" x1={rx + rw} y1={ry} x2={rx} y2={ry + rh} style={{ stroke: "var(--panel)", strokeWidth: 1 }} />,
      );
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--mass)" }} />
          <g style={{ pointerEvents: "none" }}>{inner}</g>
        </g>
      );
    case "cooling": {
      // Its fans along the longer side, as one looks down on it.
      const long = rh >= rw;
      const [far, near] = long ? [rh, rw] : [rw, rh];
      // As it stands on the screen, on which its name is written level or up whatever way it is turned.
      const { at, r } = fansOf(far, near, sideways ? alongOf(name, rh, rw, says) : alongOf(name, rw, rh, says));
      at.forEach((v, k) => {
        const [x, y] = long ? [rx + rw / 2, ry + v] : [rx + v, ry + rh / 2];
        inner.push(
          <g key={k} style={{ fill: "none", stroke: "var(--ink-3)" }}>
            <circle cx={x} cy={y} r={r} />
            <circle cx={x} cy={y} r={r * 0.24} style={{ fill: "var(--ink-3)", stroke: "none" }} />
            {[0, 72, 144, 216, 288].map((a) => (
              <path key={a} d={`M${x} ${y - r * 0.24}q${r * 0.5} ${-r * 0.2} ${r * 0.28} ${-r * 0.64}`} transform={`rotate(${a} ${x} ${y})`} strokeWidth={0.9} />
            ))}
          </g>,
        );
      });
      break;
    }
    case "tile": {
      // A perforated tile: rows of holes, as many as can be told apart, up to eight a side.
      const along = (px: number) => Math.max(0, Math.min(8, Math.floor((px - 4) / 5)));
      const [nx, ny] = [along(rw), along(rh)];
      for (let a = 1; a <= nx; a++) for (let b = 1; b <= ny; b++) inner.push(<circle key={`${a}.${b}`} cx={rx + (rw * a) / (nx + 1)} cy={ry + (rh * b) / (ny + 1)} r={1} style={{ fill: "var(--ink-3)" }} />);
      break;
    }
    case "tray": {
      // A ladder overhead: two rails and its rungs, with what is under it in sight. It takes no
      // press, so that the racks under it are picked: a small plan had its edges over all of it,
      // and over the middles of a row. What is pressed beside a rack is looked for (zoneAt).
      // Once it is picked it can be taken by any of it.
      const long = rw >= rh;
      const gap = Math.max(6, 300 * (long ? rw / item.size.w : rh / item.size.d));
      const rungs: string[] = [];
      for (let v = gap; v < (long ? rw : rh) - 1; v += gap) rungs.push(long ? `M${crisp(rx + v)} ${ry}v${rh}` : `M${rx} ${crisp(ry + v)}h${rw}`);
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect x={rx} y={ry} width={rw} height={rh} style={{ fill: "color-mix(in oklab, var(--ink-3) 10%, transparent)", stroke: "none", pointerEvents: "none" }} />
          <path d={rungs.join("")} style={{ stroke: "color-mix(in oklab, var(--ink-3) 55%, transparent)", pointerEvents: "none" }} />
          {editing && cls.includes("pl-sel") && <rect className="pl-hit" x={rx} y={ry} width={rw} height={rh} />}
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "none", pointerEvents: "none" }} />
        </g>
      );
    }
    case "panel":
      // A distribution panel: half of its box filled across, as electrical plans draw one.
      inner.push(<path key="h" d={`M${rx} ${ry + rh}V${ry}H${rx + rw}Z`} style={{ fill: "color-mix(in oklab, var(--ink-3) 45%, transparent)" }} />);
      break;
    case "fan": {
      // An air circulator: its ring and four blades.
      const r = Math.min(rw, rh) / 2 - 2;
      const [x, y] = [rx + rw / 2, ry + rh / 2];
      if (r > 3) {
        inner.push(<circle key="r" cx={x} cy={y} r={r} style={{ fill: "none", stroke: "var(--ink-3)" }} />);
        for (let a = 0; a < 4; a++) inner.push(<path key={a} d={`M${x} ${y}q${r * 0.55} ${-r * 0.75} ${r * 0.9} ${-r * 0.1}z`} transform={`rotate(${a * 90} ${x} ${y})`} style={{ fill: "var(--line-2)", stroke: "var(--ink-3)", strokeWidth: 0.8 }} />);
      }
      break;
    }
    case "sensor": {
      // A sensor: a dot in its ring.
      const r = Math.max(3, Math.min(rw, rh) / 2 - 1);
      const [x, y] = [rx + rw / 2, ry + rh / 2];
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <circle className="pl-body" cx={x} cy={y} r={r} style={{ fill: "var(--panel)" }} />
          <circle cx={x} cy={y} r={Math.max(1.5, r * 0.4)} style={{ fill: "var(--ink-2)", pointerEvents: "none" }} />
        </g>
      );
    }
    case "ramp": {
      // A ramp: lines across it, closer together towards its top, the side away from its front.
      const n = Math.max(0, Math.min(9, Math.floor(rh / 6)));
      for (let k = 1; k <= n; k++) {
        const y = ry + rh * (k / (n + 1)) ** 1.5;
        inner.push(<line key={k} x1={rx + 1} y1={crisp(y)} x2={rx + rw - 1} y2={crisp(y)} style={{ stroke: "var(--line-2)" }} />);
      }
      break;
    }
    case "arrow": {
      // An arrow along x before its turn. What takes the press is its whole box.
      const half = rh / 2;
      const head = Math.min(rw / 2, half * 1.6);
      const shaft = Math.max(0.75, half * 0.35);
      const y = ry + half;
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect x={rx} y={ry} width={rw} height={rh} style={{ fill: "transparent" }} />
          <path
            className="pl-body"
            d={`M${rx} ${y - shaft}H${rx + rw - head}V${ry}L${rx + rw} ${y}L${rx + rw - head} ${ry + rh}V${y + shaft}H${rx}Z`}
            style={{ fill: "var(--ink-3)" }}
          />
        </g>
      );
    }
    case "ups":
      // Its battery modules side by side, along the longer side.
      // On a unit deep enough its name stands under them, and else on them. One whose device's
      // reading stands under its name as well gives that line room too, and one too shallow for
      // that has the name and the reading in place of its modules.
      const foot = nameAtFoot(item, turn ? 90 : 0, rw, rh) ? (reads === "foot" ? FOOT_TWO : 18) : 0;
      if (rw > 24 && rh > 24 && reads !== "middle") {
        const long = rw >= rh;
        const [far, near] = long ? [rw, rh] : [rh, rw];
        const n = Math.max(2, Math.min(8, Math.round(far / (near * 0.42))));
        const d = Array.from({ length: n }, (_, k) => {
          const at = 4 + ((far - 8) * k) / n + 2;
          const w = (far - 8) / n - 4;
          return long ? `M${rx + at} ${ry + 5}h${w}v${rh - 10 - foot}h${-w}z` : `M${rx + 5} ${ry + at}h${rw - 10}v${w}h${-(rw - 10)}z`;
        }).join("");
        inner.push(<path key="m" d={d} style={{ fill: "var(--panel)", stroke: "var(--line-2)" }} />);
      }
      break;
    case "door": {
      // The plan symbol of a door: the leaf at the hinge and the arc it sweeps, opening onto
      // the front (bottom) edge.
      const r = Math.min(rw, rh);
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect className="pl-hit" x={rx} y={ry} width={rw} height={rh} style={{ fill: editing ? "color-mix(in oklab, var(--ink-3) 6%, transparent)" : "transparent", stroke: "none" }} />
          <path d={`M${rx} ${ry + rh - r}A${r} ${r} 0 0 1 ${rx + r} ${ry + rh}H${rx}`} style={{ fill: "none", stroke: "var(--dim)", pointerEvents: "none" }} />
          {/* The leaf stands open, as thick as one is, and turns about the foot of it. */}
          <rect className="pl-body pl-wall" x={rx} y={ry + rh - r} width={Math.max(2.5, 45 * (rw / item.size.w))} height={r} style={{ fill: "var(--floor)", pointerEvents: "none" }} />
        </g>
      );
    }
    case "label":
      // Words on the floor; a faint frame while editing, so there is something to take hold of.
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect
            className={editing ? "pl-body" : undefined}
            x={rx}
            y={ry}
            width={rw}
            height={rh}
            style={{ fill: "transparent", stroke: editing ? undefined : "none", strokeDasharray: "3 3" }}
          />
        </g>
      );
  }
  return (
    <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
      <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--block)" }} />
      <g style={{ pointerEvents: "none" }}>{inner}</g>
    </g>
  );
}

// Minimap is the whole room small, with the part on screen outlined; pressing or dragging in it
// moves the view there.
export function Minimap({
  room,
  boxes,
  view,
  width,
  height,
  onJump,
}: {
  room: Box;
  boxes: Mini[];
  view: View;
  width: number;
  height: number;
  onJump: (x: number, y: number) => void;
}) {
  const { t } = useT();
  const W = room.w;
  const D = room.d;
  // At most 184 by 120 pixels, in the room's proportions.
  const k = Math.min(184 / W, 120 / D);
  const mw = W * k;
  const mh = D * k;
  const vx = -view.tx / view.s;
  const vy = -view.ty / view.s;
  const vw = width / view.s;
  const vh = height / view.s;
  const jump = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    onJump(((e.clientX - r.left) / r.width) * W, ((e.clientY - r.top) / r.height) * D);
  };
  return (
    <svg
      width={mw}
      height={mh}
      viewBox={`0 0 ${W} ${D}`}
      className="block cursor-pointer touch-none"
      role="img"
      aria-label={t("plan.minimap")}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        jump(e);
      }}
      onPointerMove={(e) => e.buttons && jump(e)}
    >
      <rect x={0} y={0} width={W} height={D} style={{ fill: "var(--panel)", stroke: "var(--line-2)", strokeWidth: 1 / k }} />
      <Minis boxes={boxes} />
      <rect x={vx} y={vy} width={vw} height={vh} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1.5 / k }} />
    </svg>
  );
}

// Mini is a thing on the minimap; trouble is the colour of a rack with something wrong in it.
export type Mini = { key: string; box: Box; rack: boolean; selected: boolean; trouble?: string };
const Minis = memo(function Minis({ boxes }: { boxes: Mini[] }) {
  return boxes.map((b) => (
    <rect key={b.key} x={b.box.x} y={b.box.y} width={b.box.w} height={b.box.d} style={{ fill: b.selected ? "var(--accent)" : (b.trouble ?? (b.rack ? "var(--ink-3)" : "var(--line-2)")) }} />
  ));
});
