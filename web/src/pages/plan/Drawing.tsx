// The plan as drawn: the room as a sheet of paper with its floor tiles, rulers that name the
// tiles as a raised floor is marked (letters across, numbers down), the floor objects, and the
// racks seen from above with their front edge thick. Everything is computed in screen pixels from
// the view's scale, so lines stay one pixel thin at any zoom and the names stay upright and
// readable; moving the view only shifts what is drawn.
import { Fragment, memo, type ReactNode } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { isLocked, type Item, type TextSize } from "../../lib/draft";
import { gapsIn } from "../../lib/draw";
import { bounds, clearAlong, footprint, gridLines, overlaps, tileName, type Box, type Pos, type View } from "../../lib/floor";
import { textWidth } from "../../lib/text";
import type { Look, Slat } from "./paint";
import type { Under } from "./Picture";
import { unitDot, unitLine, type Unit } from "./plant";
import { RackNames, RackTop, RackWords, READABLE, shapeOf } from "./RackTop";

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
.pl-rack { transition: opacity 150ms; }
.pl-item:hover .pl-body { stroke: var(--page-accent); }
.pl-draw .pl-item:hover:not(.pl-sel) .pl-body { stroke: var(--ink-3); }
.pl-sel .pl-body, .pl-sel:hover .pl-body { stroke: var(--page-accent); stroke-width: 3; }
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
export const zonePx: Record<TextSize, number> = { small: 10.5, normal: 11.5, large: 16, huge: 22 };
// FOOT_TWO is how much of a battery unit's depth its name and its device's reading take under
// its modules, in pixels.
const FOOT_TWO = 32;
// UNIT_PX is the size of the line under the name of a unit that says what its device reads.
const UNIT_PX = 10.5;

export function Drawing({
  room,
  view,
  width,
  height,
  items,
  posOf,
  looks,
  slats,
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
  units,
  edge,
  svgRef,
  handlers,
}: {
  room: S["Room"];
  view: View;
  width: number;
  height: number;
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  // slats are the devices of each rack as they stand in it; spot is the entry of the legend that
  // is pointed at: the racks it does not count step back.
  slats: Map<number, { front: Slat[] }>;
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
  // units are the UPSes and cooling units that room objects stand for, by the objects' ids: what
  // each says is written under its name.
  units?: ReadonlyMap<number, Unit>;
  // edge is how much of the drawing's right and foot is under something else: the tiles' names
  // keep to what is left when the room's own edges are out of sight.
  edge: { right: number; foot: number };
  svgRef: React.Ref<SVGSVGElement>;
  handlers: React.SVGProps<SVGSVGElement>;
}) {
  const { t } = useT();
  // Close by, the machines in the racks on the screen have their names: those of a whole hall were
  // thousands of words that no one sees. As words of one string, so that the sheet is drawn again
  // only when another rack comes in.
  const close = items
    .filter((i) => {
      if (!i.rack || (view.s * i.size.d * 0.8) / (i.rack.height_u || 42) < READABLE) return false;
      const b = footprint(posOf(i), i.size);
      const [x, y] = [b.x * view.s + view.tx, b.y * view.s + view.ty];
      return x < width && y < height && x + b.w * view.s > 0 && y + b.d * view.s > 0;
    })
    .map((i) => i.id)
    .join();
  return (
    <svg
      ref={svgRef}
      width={width}
      height={height}
      className={`block touch-none select-none ${editing ? "pl-edit" : ""} ${laying ? "pl-lay" : drawing ? "pl-draw" : ""}`}
      role="img"
      aria-label={t("plan.drawing", { name: room.name })}
      {...handlers}
    >
      <style>{css + (spot ? `.pl-rack:not([data-entry="${spot}"]) { opacity: 0.16; }` : "")}</style>
      {/* In whole pixels, as the one-pixel lines of the sheet stand on the half pixel. */}
      <g transform={`translate(${Math.round(view.tx)} ${Math.round(view.ty)})`}>
        <Sheet room={room} s={view.s} items={items} posOf={posOf} looks={looks} slats={slats} close={close} selected={selected} clashes={clashes} picture={picture} laying={laying} editing={editing} units={units} />
      </g>
      {marquee && (
        <rect x={marquee.x} y={marquee.y} width={marquee.w} height={marquee.h} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1, pointerEvents: "none" }} />
      )}
      {under}
      {marks}
      <EdgeNames room={room} view={view} right={width - edge.right} foot={height - edge.foot} />
    </svg>
  );
}

// EdgeNames are the names of the tiles along the foot and the right of the view, once the ruler at
// the top or the left of the room has gone out of it: zoomed in on one row, one still reads which
// tile of the floor a rack stands on.
function EdgeNames({ room, view: v, right, foot }: { room: S["Room"]; view: View; right: number; foot: number }) {
  const tile = room.tile_mm || 600;
  const px = tile * v.s;
  const [W, D] = [room.width_mm, room.depth_mm];
  const names = (count: number, from: number, long: number, min: number, put: (i: number, at: number) => ReactNode) => {
    const step = every(px, min);
    const out: ReactNode[] = [];
    for (let i = 0; i < count; i += step) {
      const at = from + ((i * tile + Math.min((i + 1) * tile, long)) / 2) * v.s;
      out.push(put(i, at));
    }
    return out;
  };
  const cols = Math.ceil(W / tile - 1e-6);
  const rows = Math.ceil(D / tile - 1e-6);
  // Over the floor only, and not where the two would cross.
  const [x0, x1] = [Math.max(0, v.tx), Math.min(right - 26, v.tx + W * v.s)];
  const [y0, y1] = [Math.max(0, v.ty), Math.min(foot - 20, v.ty + D * v.s)];
  const text = { fill: "var(--ink-2)", fontSize: 10.5 } as const;
  return (
    <g className="mono" style={{ pointerEvents: "none" }}>
      {v.ty < 18 && v.ty + D * v.s > foot && x1 > x0 && (
        <g data-edge="foot">
          <rect x={x0} y={foot - 20} width={x1 - x0} height={20} style={{ fill: "color-mix(in oklab, var(--floor) 88%, transparent)" }} />
          {names(cols, v.tx, W, cols > 26 ? 24 : 16, (i, at) => at > x0 + 6 && at < x1 - 6 && <text key={i} x={at} y={foot - 6} textAnchor="middle" style={text}>{tileName(i)}</text>)}
        </g>
      )}
      {v.tx < 24 && v.tx + W * v.s > right && y1 > y0 && (
        <g data-edge="right">
          <rect x={right - 26} y={y0} width={26} height={y1 - y0} style={{ fill: "color-mix(in oklab, var(--floor) 88%, transparent)" }} />
          {names(rows, v.ty, D, 16, (i, at) => at > y0 + 6 && at < y1 - 6 && <text key={i} x={right - 13} y={at + 3.5} textAnchor="middle" style={text}>{i + 1}</text>)}
        </g>
      )}
    </g>
  );
}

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
export function notesShown(items: Item[], posOf: (i: Item) => Pos, looks: Map<number, Look>, s: number): boolean {
  return items.some((i) => {
    return !!i.rack && !!looks.get(i.id)?.note && laid(i, posOf(i), looks.get(i.id), s).shape.note !== null;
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

// Sheet is everything of the room at one scale, its corner at the origin. It is kept apart from
// the view's place and drawn again only when something in it changes: drawn with the place, a
// step of a drag computed every rack of a big hall anew.
const Sheet = memo(function Sheet({
  room,
  s,
  items,
  posOf,
  looks,
  slats,
  close,
  selected,
  clashes,
  picture,
  laying,
  editing,
  units,
}: {
  room: S["Room"];
  s: number;
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  slats: Map<number, { front: Slat[] }>;
  // close is the ids of the racks near enough for the names of their machines.
  close: string;
  selected: Set<string>;
  clashes: ReadonlyMap<string, readonly string[]>;
  picture: Under | null;
  laying: boolean;
  editing: boolean;
  units?: ReadonlyMap<number, Unit>;
}) {
  const { t, locale } = useT();
  const X = (mm: number) => mm * s;
  const Y = X;
  const W = room.width_mm;
  const D = room.depth_mm;
  const tile = room.tile_mm || 600;

  // The joints of the floor's tiles: racks are set out on them. A line every metre as well did not
  // fall on the tiles' lines (600 mm and 1000 mm do not nest) and cut the floor into cells of
  // three widths. Zoomed out, they are every 2, 5, 10 tiles, still on tile edges. The plan that is
  // drawn on has them as lines; to look at, the corners where four tiles meet are enough, and the
  // racks stand out of them.
  const tilePx = tile * s;
  const lineStep = tile * every(tilePx, editing ? 6 : 14);
  const [gx, gy] = [gridLines(W, lineStep).slice(1, -1), gridLines(D, lineStep).slice(1, -1)];
  const joints = editing
    ? gx.map((x) => `M${crisp(X(x))} 0V${Y(D)}`).join("") + gy.map((y) => `M0 ${crisp(Y(y))}H${X(W)}`).join("")
    : gx.flatMap((x) => gy.map((y) => `M${crisp(X(x)) - 3} ${crisp(Y(y))}h6m-3 -3v6`)).join("");

  // The walls round the room, outside its floor: as thick as a partition, and to be seen at any
  // zoom.
  const thick = Math.round(Math.max(4, Math.min(14, 130 * s)));
  const [WW, DD] = [Math.round(W * s), Math.round(D * s)];
  // The openings in them where a door stands in the wall: its front edge on the edge of the floor.
  const openings = items.flatMap((i) => {
    if (i.obj?.kind !== "door") return [];
    const p = posOf(i);
    const b = footprint(p, i.size);
    const near = (v: number) => Math.abs(v) < 60;
    if (p.rotation === 0 && near(b.y + b.d - D)) return [{ x: X(b.x), y: DD, w: b.w * s, d: thick }];
    if (p.rotation === 180 && near(b.y)) return [{ x: X(b.x), y: -thick, w: b.w * s, d: thick }];
    if (p.rotation === 90 && near(b.x)) return [{ x: -thick, y: Y(b.y), w: thick, d: b.d * s }];
    if (p.rotation === 270 && near(b.x + b.w - W)) return [{ x: WW, y: Y(b.y), w: thick, d: b.d * s }];
    return [];
  });

  // The rulers name the tiles, at their middles: columns by letters, rows by numbers, as the
  // tiles of a raised floor are marked, so that "rack at C4" on the plan is the tile in the room.
  // Two letters need more room than one number.
  const cols = Math.ceil(W / tile - 1e-6);
  const rows = Math.ceil(D / tile - 1e-6);
  const colEvery = every(tilePx, cols > 26 ? 24 : 16);
  const rowEvery = every(tilePx, 16);
  const ticksX: number[] = [];
  for (let i = 0; i < cols; i += colEvery) ticksX.push(i);
  const ticksY: number[] = [];
  for (let i = 0; i < rows; i += rowEvery) ticksY.push(i);
  // The floor that is under what is picked, within the room.
  const under = bounds(items.filter((i) => selected.has(i.key)).map((i) => footprint(posOf(i), i.size)));
  const over = under && overlaps(under, { x: 0, y: 0, w: W, d: D }) ? { x: Math.max(0, under.x), y: Math.max(0, under.y), w: Math.min(W, under.x + under.w) - Math.max(0, under.x), d: Math.min(D, under.y + under.d) - Math.max(0, under.y) } : null;
  const inside = (i: number, from: number | undefined, long = 0) => from !== undefined && (i + 1) * tile > from + 1 && i * tile < from + long - 1;
  const mid = (i: number, length: number) => (i * tile + Math.min((i + 1) * tile, length)) / 2;

  // What is picked goes over the rest, so a rack being moved is not hidden under the one it
  // passes; a zone stays under all of it. Labels go above them all.
  const nearby = new Set(close.split(",").map(Number));
  // A wall goes under the doors in it.
  const order = (i: Item) => (i.obj?.kind === "zone" ? 0 : levelOf(i) + (selected.has(i.key) ? 5 : 0) - (i.obj?.kind === "wall" ? 0.5 : 0));
  const doors = items.filter((i) => i.obj?.kind === "door").map((i) => ({ box: footprint(posOf(i), i.size), rotation: posOf(i).rotation }));
  const sorted = [...items].sort((a, b) => order(a) - order(b));

  // Zoomed out, the racks are too small for their names: each row of them is named at its end
  // instead, so that a big room is not a field of boxes without a word.
  const racks = items.filter((i) => i.rack);
  // Where a thing is on the screen.
  const boxOf = (i: Item): Box => {
    const b = footprint(posOf(i), i.size);
    return { x: X(b.x), y: Y(b.y), w: b.w * s, d: b.d * s };
  };
  const named = racks.filter((i) => laid(i, posOf(i), undefined, s).shape.named).length;
  const rowNames = named * 2 < racks.length ? rowsOf(racks, posOf) : [];

  return (
    <>
      {/* The walls, with their openings, and the floor between them. */}
      <path
        data-walls=""
        fillRule="evenodd"
        d={`M${-thick} ${-thick}h${WW + 2 * thick}v${DD + 2 * thick}h${-(WW + 2 * thick)}zM0 0h${WW}v${DD}h${-WW}z`}
        style={{ fill: "var(--mass)" }}
      />
      {openings.map((o, k) => (
        <rect key={k} x={o.x} y={o.y} width={o.w} height={o.d} style={{ fill: "var(--floor)" }} />
      ))}
      <rect data-paper="" x={X(0)} y={Y(0)} width={W * s} height={D * s} style={{ fill: "var(--floor)" }} />
      {picture && (
        // Cut at the walls, but while it is being laid: what of it lies outside is seen then.
        <svg x={0} y={0} width={W * s} height={D * s} style={{ overflow: laying ? "visible" : "hidden", pointerEvents: "none" }}>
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
        </svg>
      )}
      <path d={joints} style={{ fill: "none", stroke: editing ? "var(--line)" : "var(--line-2)", pointerEvents: "none" }} />
      {thermal()}
      {/* What the racks keep the light off: a step down and to the right, the same all over. */}
      {tilePx >= 14 && (
        <path d={racks.filter((i) => !looks.get(i.id)?.dashed).map((i) => boxOf(i)).map((b) => `M${b.x + 2} ${b.y + 3}h${b.w}v${b.d}h${-b.w}z`).join("")} style={{ fill: "var(--shade)", pointerEvents: "none" }} />
      )}

      {/* Rulers: the tiles' names along the top and the left edge, outside the paper. */}
      <g className="mono" style={{ fill: "var(--ink-3)", fontSize: 10.5 }}>
        {/* The tiles that what is picked stands on, marked on both. */}
        {over && (
          <>
            <rect x={X(over.x)} y={-thick} width={over.w * s} height={thick} style={{ fill: "var(--page-accent)" }} />
            <rect x={-thick} y={Y(over.y)} width={thick} height={over.d * s} style={{ fill: "var(--page-accent)" }} />
          </>
        )}
        {ticksX.map((i) => (
          <text key={`rx${i}`} x={X(mid(i, W))} y={Y(0) - thick - 7} textAnchor="middle" style={inside(i, over?.x, over?.w) ? { fill: "var(--ink)", fontWeight: 600 } : undefined}>
            {tileName(i)}
          </text>
        ))}
        {ticksY.map((i) => (
          <text key={`ry${i}`} x={X(0) - thick - 6} y={Y(mid(i, D)) + 3.5} textAnchor="end" style={inside(i, over?.y, over?.d) ? { fill: "var(--ink)", fontWeight: 600 } : undefined}>
            {i + 1}
          </text>
        ))}
      </g>

      {/* What is not picked, its names over it, then what is, its names over that: a rack carried
          across another hides that one's name with it. */}
      {[false, true].map((up) => {
        // A picked area stays under the racks in it.
        const layer = sorted.filter((i) => (selected.has(i.key) && i.obj?.kind !== "zone") === up);
        return (
          <g key={String(up)}>
            {layer.map(shape)}
            {up && shared()}
            <g style={{ pointerEvents: "none" }}>{layer.map(label)}</g>
          </g>
        );
      })}
      {rowNames.map(({ name, box, across }) => {
        // At the left end of a row that runs across, at the head of one that runs down.
        return (
          <text
            key={`row-${name}`}
            x={across ? X(box.x) - 6 : X(box.x + box.w / 2)}
            y={across ? Y(box.y + box.d / 2) + 4 : Y(box.y) - 6}
            textAnchor={across ? "end" : "middle"}
            style={{ fill: "var(--ink-2)", fontSize: 11.5, fontWeight: 600, pointerEvents: "none", ...HALO }}
          >
            {name}
          </text>
        );
      })}
    </>
  );

  // thermal is the air in front of the racks, where each takes it in: the floor there in the colour
  // of its degrees, fainter in three steps as it gets further off. Cold aisles are seen by it, and
  // where one is warm.
  function thermal() {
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
    if (!bands.length) return null;
    return (
      <g className="cabinet" style={{ pointerEvents: "none" }} clipPath="url(#pl-floor)">
        <clipPath id="pl-floor">
          <rect x={0} y={0} width={W * s} height={D * s} />
        </clipPath>
        {bands}
      </g>
    );
  }

  // shared is the floor that two things stand on at once, hatched in red over both: an outline
  // alone looked like that of a rack with a failed device.
  function shared() {
    if (!clashes.size) return null;
    const boxOf = new Map(items.filter((i) => clashes.has(i.key)).map((i) => [i.key, footprint(posOf(i), i.size)]));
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
        floor.add(`M${X(x)} ${Y(y)}h${Math.max(2, X(w))}v${Math.max(2, Y(h))}h${-Math.max(2, X(w))}z`);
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
  }

  // shape is one thing on the floor.
  // batteryReading is where a battery unit whose name would stand under its modules has its
  // device's reading: under the name there ("foot") where the unit is deep enough to leave its
  // modules in sight, or else in the middle with the name ("middle"), its modules given up for
  // the two lines. Nothing where the line does not fit across it.
  function batteryReading(i: Item, w: number, h: number): { at: "foot" | "middle"; words: string } | null {
    const u = i.obj && units?.get(i.obj.id);
    if (!u || !nameAtFoot(i, posOf(i).rotation, w, h)) return null;
    const line = unitLine(t, locale, u);
    const fits = (words: string) => words !== "" && textWidth(words, 6.5) * (UNIT_PX / 11.5) + (line.level === "ok" ? 0 : 10) + 8 <= w;
    const words = fits(line.text) ? line.text : fits(line.short) ? line.short : "";
    if (!words) return null;
    return { at: h >= FOOT_TWO + 19 ? "foot" : "middle", words };
  }

  function shape(i: Item) {
    const p = posOf(i);
    const rx = X(p.x);
    const ry = Y(p.y);
    const rw = i.size.w * s;
    const rh = i.size.d * s;
    const cx = rx + rw / 2;
    const cy = ry + rh / 2;
    const turn = p.rotation ? `rotate(${p.rotation} ${cx} ${cy})` : undefined;
    const cls = `pl-item ${selected.has(i.key) ? "pl-sel" : ""} ${isLocked(i) ? "pl-locked" : ""}`;
    if (i.rack) {
      const look = looks.get(i.id);
      return (
        // A cabinet: graphite in either theme, as racks are drawn everywhere (app.css).
        <g key={i.key} data-key={i.key} data-entry={look?.key} aria-label={i.rack.name} className={`cabinet pl-rack ${cls}`} transform={turn}>
          <RackTop shape={laid(i, p, look, s).shape} look={look} slats={slats.get(i.id)?.front} units={i.rack.height_u || 42} />
        </g>
      );
    }
    const thing = <FloorObject key={i.key} item={i} cls={cls} rx={rx} ry={ry} rw={rw} rh={rh} turn={turn} sideways={p.rotation % 180 !== 0} editing={editing} reads={batteryReading(i, rw, rh)?.at} />;
    const gaps = i.obj?.kind === "wall" ? gapsIn(footprint(p, i.size), doors) : [];
    if (!gaps.length) return thing;
    return (
      <Fragment key={i.key}>
        {thing}
        {/* Open where a door is. A press there still takes the wall. */}
        {gaps.map((g, k) => {
          const level = g.w >= g.d || p.rotation % 180 === 0;
          return <rect key={k} data-gap="" x={X(g.x) - (level ? 0 : 1)} y={Y(g.y) - (level ? 1 : 0)} width={g.w * s + (level ? 0 : 2)} height={g.d * s + (level ? 2 : 0)} style={{ fill: "var(--floor)", pointerEvents: "none" }} />;
        })}
      </Fragment>
    );
  }

  // label is its name, upright whatever the turn, where it fits.
  function label(i: Item) {
    const b = footprint(posOf(i), i.size);
    const bx = X(b.x);
    const by = Y(b.y);
    const bw = b.w * s;
    const bh = b.d * s;
    if (i.rack) {
      const look = looks.get(i.id);
      const { cx, cy, shape } = laid(i, posOf(i), look, s);
      const turn = posOf(i).rotation;
      const mine = slats.get(i.id)?.front;
      const near = !!mine && nearby.has(i.id);
      return (
        <g key={`n${i.key}`} data-entry={look?.key} className="cabinet pl-rack">
          {near && (
            <g transform={turn ? `rotate(${turn} ${cx} ${cy})` : undefined}>
              <RackNames shape={shape} slats={mine} flip={turn === 180 || turn === 90} gauged={look?.gauge != null && !look.heat && look.key !== "part" && look.key !== "full"} />
            </g>
          )}
          <RackWords name={i.rack.name} shape={shape} look={look} cx={cx} cy={cy} turn={turn} plain={!look?.mark && look?.gauge == null} />
        </g>
      );
    }
    const o = i.obj!;
    // Walls, columns and doors are plain by their shape; the rest say what they are.
    const text = o.label || (["label", "wall", "column", "door", "tile", "tray", "ramp", "sensor", "arrow"].includes(o.kind) ? "" : t(`plan.obj.${o.kind}`));
    if (!text) return null;
    const big = o.kind === "label";
    const px = big ? wordPx[o.text_size ?? "normal"] : o.kind === "zone" ? zonePx[o.text_size ?? "normal"] : 11.5;
    const long = (textWidth(text, 6.5) * px) / 11.5;
    if (o.kind === "door") {
      // Inside the swing of the leaf, off the hinge: in the middle of its box the name lay on
      // the arc. The hinge is the corner at the front left before the turn.
      const r = Math.min(i.size.w, i.size.d) * s;
      if (long > r * 0.82 || r < 28) return null;
      const a = (posOf(i).rotation * Math.PI) / 180;
      const at = (x: number, y: number) => [x * Math.cos(a) - y * Math.sin(a), x * Math.sin(a) + y * Math.cos(a)] as const;
      // From the middle of the door to its hinge, and from there across the swing.
      const [hx, hy] = at((-i.size.w * s) / 2, (i.size.d * s) / 2);
      const [dx, dy] = at(1, -1);
      return (
        <text key={`n${i.key}`} x={bx + bw / 2 + hx + Math.sign(dx) * r * 0.42} y={by + bh / 2 + hy + Math.sign(dy) * r * 0.3 + 4} textAnchor="middle" style={{ fill: "var(--ink-2)", fontSize: 11.5 }}>
          {text}
        </text>
      );
    }
    if (o.kind === "sensor")
      // Too small for its name, which stands beside it once the racks' own are to be read.
      return s * 600 < 24 ? null : (
        <text key={`n${i.key}`} x={bx + bw + 4} y={by + bh / 2 + 4} style={{ fill: "var(--ink-2)", fontSize: 11, ...HALO }}>
          {text}
        </text>
      );
    if (o.kind === "fan" || o.kind === "arrow")
      // Under them: over the blades or the shaft the words were not to be read.
      return s * 600 < 24 ? null : (
        <text key={`n${i.key}`} x={bx + bw / 2} y={by + bh + 12} textAnchor="middle" style={{ fill: "var(--ink-2)", fontSize: 11, ...HALO }}>
          {text}
        </text>
      );
    // A tall narrow unit has its words running up it, as its louvres do.
    const upright = !big && o.kind !== "zone" && bw < long + 8 && bh >= long + 12 && bw >= 16;
    // The light of a UPS or a cooling unit that stands for a device is drawn whatever room its
    // words have: only the words give way. Dropped with them, a leak or a UPS on its battery looked
    // like any quiet unit on the page people glance at.
    const kept = units?.get(o.id);
    const level = kept ? unitLine(t, locale, kept).level : undefined;
    const lit = level ? unitDot[level] : null;
    // The light alone, in the middle of the box, with a ring of the box's ground over louvres and fans.
    const alone = (x: number, y: number) => (
      <circle key={`n${i.key}`} data-lit={level} cx={x} cy={y} r={3.5} style={{ fill: lit!, stroke: "var(--block)", strokeWidth: 2, paintOrder: "stroke" }} />
    );
    if (!big && !upright && (bw < long + 8 || bh < 14)) return lit ? alone(bx + bw / 2, by + bh / 2) : null;
    // A zone's name sits in its corner, out of the way of the racks inside it.
    if (o.kind === "zone")
      return (
        <text key={`n${i.key}`} x={bx + 6} y={by + 4 + Math.round(px * 0.87)} style={{ fill: "var(--ink-3)", fontSize: px }}>
          {text}
        </text>
      );
    const off = o.kind === "tray" ? clearAlong({ x: bx, y: by, w: bw, d: bh }, long, px, racks.map(boxOf), { x: X(0), y: Y(0), w: room.width_mm * s, d: room.depth_mm * s }) : 0;
    if (off === null) return null;
    const battery = batteryReading(i, bw, bh);
    const atFoot = battery?.at === "foot" ? battery.words : "";
    if (atFoot) {
      const line = unitLine(t, locale, units!.get(o.id)!);
      const dot = unitDot[line.level];
      const wide = textWidth(atFoot, 6.5) * (UNIT_PX / 11.5);
      const fx = bx + bw / 2;
      // Under the modules: the name, then the reading at the very foot.
      return (
        <g key={`n${i.key}`} data-unit={line.level}>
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
    const low = nameAtFoot(i, posOf(i).rotation, bw, bh) && !upright && battery?.at !== "middle";
    const cx = bx + bw / 2 + (bw >= bh ? off : 0);
    const cy = low ? by + bh - 13 : by + bh / 2 + (bw >= bh ? 0 : off);
    // A UPS or a cooling unit that stands for a device has what it says under its name, in full
    // or as the reading alone, where either fits across the box and two lines fit along it.
    const unit = units?.get(o.id) && !low ? unitLine(t, locale, units.get(o.id)!) : null;
    const [across, along] = upright ? [bw, bh] : [bh, bw];
    const fits = (words: string) => words !== "" && textWidth(words, 6.5) * (UNIT_PX / 11.5) + (unit!.level === "ok" ? 0 : 10) + 8 <= along;
    const reading = unit && across >= px + UNIT_PX + 14 ? (fits(unit.text) ? unit.text : fits(unit.short) ? unit.short : "") : "";
    if (reading) {
      const wide = textWidth(reading, 6.5) * (UNIT_PX / 11.5);
      const dot = unitDot[unit!.level];
      // The two lines stand about the middle: the name above, the reading under it.
      const [ny, ry] = [cy - Math.round(UNIT_PX * 0.55), cy + Math.round(px * 0.95)];
      return (
        <g key={`n${i.key}`} transform={upright ? `rotate(-90 ${cx} ${cy})` : undefined} data-unit={unit!.level}>
          {lined.has(o.kind) && <rect x={cx - Math.max(long, wide + (dot ? 10 : 0)) / 2 - 4} y={ny - px * 0.72} width={Math.max(long, wide + (dot ? 10 : 0)) + 8} height={ry - ny + px * 1.3} style={{ fill: "var(--block)" }} />}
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
      <g key={`n${i.key}`} transform={upright ? `rotate(-90 ${cx} ${cy})` : undefined} data-lit={lit ? level : undefined}>
        {/* Over louvres, rungs or holes the name lies on a plate of the thing's own ground: an edge
            round the letters left the lines in sight between them, striking the name through. */}
        {lined.has(o.kind) && !low && (
          <rect
            x={cx - (long + dotted) / 2 - 4}
            y={cy - px * 0.72}
            width={long + dotted + 8}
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
  }
});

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
// the height of its plate or, running the same way as the unit, its length.
function alongOf(text: string, w: number, h: number): number {
  const long = textWidth(text, 6.5);
  const upright = w < long + 8 && h >= long + 12 && w >= 16;
  if (!upright && (w < long + 8 || h < 14)) return 0;
  return upright || w > h ? long + 10 : 20;
}

// FloorObject draws one thing on the floor that is not a rack, each kind by its silhouette, all
// in the grey of the paper: colour is kept for what the racks mean.
function FloorObject({ item, cls, rx, ry, rw, rh, turn, sideways, editing, reads }: { item: Item; cls: string; rx: number; ry: number; rw: number; rh: number; turn?: string; sideways: boolean; editing: boolean; reads?: "foot" | "middle" }) {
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
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--mass)" }} />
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
      const { at, r } = fansOf(far, near, sideways ? alongOf(name, rh, rw) : alongOf(name, rw, rh));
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
          <path
            className="pl-body"
            d={`M ${rx} ${ry + rh} L ${rx} ${ry + rh - r} A ${r} ${r} 0 0 1 ${rx + r} ${ry + rh}`}
            style={{ fill: "none", pointerEvents: "none" }}
          />
          <line x1={rx} y1={ry + rh} x2={rx + rw} y2={ry + rh} style={{ stroke: "var(--ink-2)", strokeWidth: 2, pointerEvents: "none" }} />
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
  room: S["Room"];
  // trouble is the colour of a rack with something wrong in it.
  boxes: { key: string; box: Box; rack: boolean; selected: boolean; trouble?: string }[];
  view: View;
  width: number;
  height: number;
  onJump: (x: number, y: number) => void;
}) {
  const { t } = useT();
  const W = room.width_mm;
  const D = room.depth_mm;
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
      {boxes.map((b) => (
        <rect
          key={b.key}
          x={b.box.x}
          y={b.box.y}
          width={b.box.w}
          height={b.box.d}
          style={{ fill: b.selected ? "var(--accent)" : (b.trouble ?? (b.rack ? "var(--ink-3)" : "var(--line-2)")) }}
        />
      ))}
      <rect x={vx} y={vy} width={vw} height={vh} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1.5 / k }} />
    </svg>
  );
}
