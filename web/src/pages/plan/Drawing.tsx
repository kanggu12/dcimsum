// The plan as drawn: the room as a sheet of paper with its floor tiles, rulers that name the
// tiles as a raised floor is marked (letters across, numbers down), the floor objects, and the
// racks seen from above with their front edge thick. Everything is computed in screen pixels from
// the view's scale, so lines stay one pixel thin at any zoom and the names stay upright and
// readable; moving the view only shifts what is drawn.
import { memo, type ReactNode } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { isLocked, type Item, type TextSize } from "../../lib/draft";
import { bounds, clearAlong, footprint, gridLines, overlaps, tileName, type Box, type Pos, type View } from "../../lib/floor";
import { textWidth } from "../../lib/text";
import { GAUGE, levels, type Look, OFF_HALF } from "./paint";
import type { Under } from "./Picture";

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

// HALO is a rack name's edge of graphite, drawn under the letters.
const HALO = { paintOrder: "stroke", stroke: "var(--panel)", strokeWidth: 3, strokeLinejoin: "round" } as const;

// lined is the kinds of things with lines or holes all over them, which a name would lie on.
const lined = new Set(["cooling", "tray", "ramp", "tile"]);

// How big words written on the floor are, and the name in the corner of an area, in pixels of the
// screen: the same at every zoom, as all the plan's words are.
export const wordPx: Record<TextSize, number> = { small: 11, normal: 13, large: 18, huge: 26 };
export const zonePx: Record<TextSize, number> = { small: 10.5, normal: 11.5, large: 16, huge: 22 };

export function Drawing({
  room,
  view,
  width,
  height,
  items,
  posOf,
  looks,
  selected,
  clashes,
  picture,
  laying,
  editing,
  drawing,
  marquee,
  under,
  marks,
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
  svgRef: React.Ref<SVGSVGElement>;
  handlers: React.SVGProps<SVGSVGElement>;
}) {
  const { t } = useT();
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
      <style>{css}</style>
      {/* In whole pixels, as the one-pixel lines of the sheet stand on the half pixel. */}
      <g transform={`translate(${Math.round(view.tx)} ${Math.round(view.ty)})`}>
        <Sheet room={room} s={view.s} items={items} posOf={posOf} looks={looks} selected={selected} clashes={clashes} picture={picture} laying={laying} editing={editing} />
      </g>
      {marquee && (
        <rect x={marquee.x} y={marquee.y} width={marquee.w} height={marquee.h} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1, pointerEvents: "none" }} />
      )}
      {under}
      {marks}
    </svg>
  );
}

// nameFits is whether a rack's name can be read on it, drawn w by h pixels: with 2 px at least
// on either side, which a name of three letters has on a small laptop's whole room.
const nameFits = (name: string, w: number, h: number) => w >= textWidth(name, 6.8) + 4 && h >= 16;
// noteOn is the number under the name (failed devices, kW) as it goes on a rack of w by h pixels:
// with its unit, without it, or not at all. Written out whatever the width, the numbers of racks
// side by side ran into each other.
function noteOn(note: string | undefined, w: number, h: number, big = false): string | null {
  if (!note || h < 34) return null;
  return [note, note.replace(" kW", "").replace(" °C", "°")].find((x) => textWidth(x, big ? 7.2 : 6.3) + 10 <= w) ?? null;
}

// notesShown is whether any rack of the plan has its number drawn at this scale: the legend then
// says what the number is.
export function notesShown(items: Item[], posOf: (i: Item) => Pos, looks: Map<number, Look>, s: number): boolean {
  return items.some((i) => {
    if (!i.rack || !looks.get(i.id)?.note) return false;
    const b = footprint(posOf(i), i.size);
    return nameFits(i.rack.name, b.w * s, b.d * s) && !!noteOn(looks.get(i.id)!.note, b.w * s, b.d * s);
  });
}

// rowsOf is the rows of racks with their place on the floor: by the row each rack says it is in,
// or else by what its name starts with before the number ("A" of A01). The box is of the
// racks that stand in line, across or down: one carried out of the row stretched it, and the
// row's name followed that one into the aisle.
export function rowsOf(items: Item[], posOf: (i: Item) => Pos): { name: string; box: Box; across: boolean }[] {
  const rows = new Map<string, Box[]>();
  for (const i of items) {
    if (!i.rack) continue;
    const name = i.rack.row_label || i.rack.name.match(/^(.*?)[\s._-]*\d+$/)?.[1] || "";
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
  selected,
  clashes,
  picture,
  laying,
  editing,
}: {
  room: S["Room"];
  s: number;
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  selected: Set<string>;
  clashes: ReadonlyMap<string, readonly string[]>;
  picture: Under | null;
  laying: boolean;
  editing: boolean;
}) {
  const { t } = useT();
  const X = (mm: number) => mm * s;
  const Y = X;
  const W = room.width_mm;
  const D = room.depth_mm;
  const tile = room.tile_mm || 600;

  // One grid, the floor's tiles: racks are set out on them. A line every metre as well did not
  // fall on the tiles' lines (600 mm and 1000 mm do not nest) and cut the floor into cells of
  // three widths. Zoomed out, the lines go every 2, 5, 10 tiles, still on tile edges.
  const tilePx = tile * s;
  const lineStep = tile * every(tilePx, 6);
  const lines: ReactNode[] = [];
  for (const x of gridLines(W, lineStep).slice(1, -1)) {
    lines.push(<line key={`x${x}`} x1={crisp(X(x))} y1={Y(0)} x2={crisp(X(x))} y2={Y(D)} style={{ stroke: "var(--line)" }} />);
  }
  for (const y of gridLines(D, lineStep).slice(1, -1)) {
    lines.push(<line key={`y${y}`} x1={X(0)} y1={crisp(Y(y))} x2={X(W)} y2={crisp(Y(y))} style={{ stroke: "var(--line)" }} />);
  }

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
  const mid = (i: number, length: number) => (i * tile + Math.min((i + 1) * tile, length)) / 2;

  // What is picked goes over the rest, so a rack being moved is not hidden under the one it
  // passes; a zone stays under all of it. Labels go above them all.
  const order = (i: Item) => (i.obj?.kind === "zone" ? 0 : levelOf(i) + (selected.has(i.key) ? 5 : 0));
  const sorted = [...items].sort((a, b) => order(a) - order(b));

  // Zoomed out, the racks are too small for their names: each row of them is named at its end
  // instead, so that a big room is not a field of boxes without a word.
  const racks = items.filter((i) => i.rack);
  // Where a thing is on the screen, and where the cable trays are.
  const boxOf = (i: Item): Box => {
    const b = footprint(posOf(i), i.size);
    return { x: X(b.x), y: Y(b.y), w: b.w * s, d: b.d * s };
  };
  const trays = items.filter((i) => i.obj?.kind === "tray").map(boxOf);
  const named = racks.filter((i) => {
    const b = footprint(posOf(i), i.size);
    return nameFits(i.rack!.name, b.w * s, b.d * s);
  }).length;
  const rowNames = named * 2 < racks.length ? rowsOf(racks, posOf) : [];

  return (
    <>
      {/* The paper, with a hairline edge and a one-pixel ground below it. */}
      <rect x={X(0)} y={Y(0) + 1} width={W * s} height={D * s} style={{ fill: "var(--line)" }} />
      <rect data-paper="" x={X(0)} y={Y(0)} width={W * s} height={D * s} style={{ fill: "var(--panel)" }} />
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
      <g>{lines}</g>
      <rect x={crisp(X(0)) - 0.5} y={crisp(Y(0)) - 0.5} width={Math.round(W * s)} height={Math.round(D * s)} style={{ fill: "none", stroke: "var(--line-2)" }} />

      {/* Rulers: the tiles' names along the top and the left edge, outside the paper. */}
      <g className="mono" style={{ fill: "var(--ink-3)", fontSize: 10.5 }}>
        {ticksX.map((i) => (
          <text key={`rx${i}`} x={X(mid(i, W))} y={Y(0) - 8} textAnchor="middle">
            {tileName(i)}
          </text>
        ))}
        {ticksY.map((i) => (
          <text key={`ry${i}`} x={X(0) - 8} y={Y(mid(i, D)) + 3.5} textAnchor="end">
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
      const thick = Math.min(3, Math.max(1.5, Math.min(rw, rh) / 10));
      return (
        // A cabinet: graphite in either theme, as racks are drawn everywhere (app.css).
        <g key={i.key} data-key={i.key} aria-label={i.rack.name} className={`cabinet ${cls}`} transform={turn}>
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--panel)", strokeDasharray: look?.dashed ? "4 3" : undefined }} />
          {look?.gauge != null && look.gauge > 0 && rh > 6 && (
            // The units used (or the power, or the temperature), as a level rising from the front
            // edge: ice blue, and golden yellow for the part past 90 %.
            <>
              <rect x={rx + 1} y={ry + rh - 1 - (rh - 2) * levels(look).base} width={Math.max(0, rw - 2)} height={(rh - 2) * levels(look).base} style={{ fill: GAUGE, pointerEvents: "none" }} />
              {levels(look).over > 0 && (
                <rect x={rx + 1} y={ry + rh - 1 - (rh - 2) * look.gauge} width={Math.max(0, rw - 2)} height={(rh - 2) * levels(look).over} style={{ fill: "var(--warn-dot)", pointerEvents: "none" }} />
              )}
            </>
          )}
          {look?.mark && look.ring && (
            // Trouble outlines the rack in its colour, inside the edge that hover and the
            // selection take.
            <rect x={rx + 1.25} y={ry + 1.25} width={Math.max(0, rw - 2.5)} height={Math.max(0, rh - 2.5)} style={{ fill: "none", stroke: look.mark, strokeWidth: 1.5, pointerEvents: "none" }} />
          )}
          {rw >= 12 && rh >= 12 && (
            // The cabinet's frame inside its outline: a rack seen from above, not a box.
            <rect x={rx + 2.5} y={ry + 2.5} width={rw - 5} height={Math.max(0, rh - 5 - thick)} style={{ fill: "none", stroke: "color-mix(in oklab, var(--ink) 16%, transparent)", pointerEvents: "none" }} />
          )}
          {/* The front of the rack, in its own frame before the turn: the bottom edge. Its
              light when it has one, a strip at full strength, a little thicker. */}
          {(() => {
            const w = look?.mark ? Math.max(3, thick) : thick;
            const y = ry + rh - w / 2;
            return (
              <>
                <line x1={rx + 0.5} y1={y} x2={rx + rw - 0.5} y2={y} strokeDasharray={look?.dashes ? "4 3" : undefined} style={{ stroke: look?.mark ?? "var(--ink)", strokeWidth: w, pointerEvents: "none" }} />
                {look?.half && <line x1={cx} y1={y} x2={rx + rw - 0.5} y2={y} style={{ stroke: OFF_HALF, strokeWidth: w, pointerEvents: "none" }} />}
              </>
            );
          })()}
        </g>
      );
    }
    return <FloorObject key={i.key} item={i} cls={cls} rx={rx} ry={ry} rw={rw} rh={rh} turn={turn} editing={editing} />;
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
      const name = i.rack.name;
      if (!nameFits(name, bw, bh)) return null;
      // Zoomed in, or on a very wide screen, the name grows a step with its rack.
      const big = bw >= textWidth(name, 8) + 24 && bw >= 60;
      const note = noteOn(look?.note, bw, bh, big);
      // Where it only just fits it is half a step smaller, so that it stays off the rack's frame.
      const snug = bw < textWidth(name, 6.8) + 8;
      const cy = by + bh / 2 + (note ? (big ? -6 : -5) : 0);
      // Under a cable tray the name lies on a plate of graphite: its rails and rungs ran through it.
      const under = trays.some((t) => overlaps(t, { x: bx, y: by, w: bw, d: bh }));
      const long = Math.min(bw - 5, textWidth(name, big ? 8 : 6.8) + 6);
      return (
        <g key={`n${i.key}`} className="cabinet">
          {under && <rect x={bx + bw / 2 - long / 2} y={cy - 7} width={long} height={note ? (big ? 32 : 28) : 15} style={{ fill: "var(--panel)" }} />}
          {/* A graphite halo round the letters, so a name reads over the gauge's blue. */}
          <text className="mono" x={bx + bw / 2} y={cy + 4} textAnchor="middle" style={{ fill: "var(--ink)", fontSize: big ? 13 : snug ? 10 : 11, fontWeight: 500, ...HALO }}>
            {name}
          </text>
          {note && (
            <text
              className="mono"
              x={bx + bw / 2}
              y={cy + (big ? 20 : 17)}
              textAnchor="middle"
              // In the ink of the name: the rack's fill already says how bad it is, and a
              // red or amber on that fill was too faint to read.
              style={{ fill: look?.noteTone || look?.gauge ? "var(--ink)" : "var(--ink-2)", fontSize: big ? 12 : 10.5, fontWeight: look?.noteTone ? 600 : 400, ...HALO }}
            >
              {note}
            </text>
          )}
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
    if (!big && !upright && (bw < long + 8 || bh < 14)) return null;
    // A zone's name sits in its corner, out of the way of the racks inside it.
    if (o.kind === "zone")
      return (
        <text key={`n${i.key}`} x={bx + 6} y={by + 4 + Math.round(px * 0.87)} style={{ fill: "var(--ink-3)", fontSize: px }}>
          {text}
        </text>
      );
    const off = o.kind === "tray" ? clearAlong({ x: bx, y: by, w: bw, d: bh }, long, px, racks.map(boxOf), { x: X(0), y: Y(0), w: room.width_mm * s, d: room.depth_mm * s }) : 0;
    if (off === null) return null;
    const cx = bx + bw / 2 + (bw >= bh ? off : 0);
    const cy = by + bh / 2 + (bw >= bh ? 0 : off);
    return (
      <g key={`n${i.key}`} transform={upright ? `rotate(-90 ${cx} ${cy})` : undefined}>
        {/* Over louvres, rungs or holes the name lies on a plate of the thing's own ground: an edge
            round the letters left the lines in sight between them, striking the name through. */}
        {lined.has(o.kind) && (
          <rect
            x={cx - long / 2 - 4}
            y={cy - px * 0.72}
            width={long + 8}
            height={px * 1.44}
            style={{ fill: o.kind === "tray" ? "var(--panel)" : "var(--block)" }}
          />
        )}
        <text x={cx} y={cy + Math.round(px * 0.34)} textAnchor="middle" style={{ fill: o.kind === "wall" || o.kind === "column" ? "var(--panel)" : "var(--ink-2)", fontSize: px, fontWeight: big ? 600 : 400, ...(o.kind === "panel" ? { ...HALO, stroke: "var(--block)" } : {}) }}>
          {text}
        </text>
      </g>
    );
  }
});

// FloorObject draws one thing on the floor that is not a rack, each kind by its silhouette, all
// in the grey of the paper: colour is kept for what the racks mean.
function FloorObject({ item, cls, rx, ry, rw, rh, turn, editing }: { item: Item; cls: string; rx: number; ry: number; rw: number; rh: number; turn?: string; editing: boolean }) {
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
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--ink-2)" }} />
        </g>
      );
    case "column":
      inner.push(
        <line key="a" x1={rx} y1={ry} x2={rx + rw} y2={ry + rh} style={{ stroke: "var(--panel)", strokeWidth: 1 }} />,
        <line key="b" x1={rx + rw} y1={ry} x2={rx} y2={ry + rh} style={{ stroke: "var(--panel)", strokeWidth: 1 }} />,
      );
      return (
        <g data-key={item.key} aria-label={name} className={cls} transform={turn}>
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--ink-3)" }} />
          <g style={{ pointerEvents: "none" }}>{inner}</g>
        </g>
      );
    case "cooling": {
      // Louvres across the unit, as on the face of a cooling unit.
      const n = Math.max(0, Math.min(8, Math.floor(rh / 7)));
      for (let k = 1; k <= n; k++) {
        const y = ry + (rh * k) / (n + 1);
        inner.push(<line key={k} x1={rx + Math.min(6, rw / 6)} y1={crisp(y)} x2={rx + rw - Math.min(6, rw / 6)} y2={crisp(y)} style={{ stroke: "var(--line-2)" }} />);
      }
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
      // A cabinet: an inner frame.
      if (rw > 10 && rh > 10)
        inner.push(<rect key="f" x={rx + 3} y={ry + 3} width={rw - 6} height={rh - 6} style={{ fill: "none", stroke: "var(--line-2)" }} />);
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
  boxes: { key: string; box: Box; rack: boolean; selected: boolean }[];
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
          style={{ fill: b.selected ? "var(--accent)" : b.rack ? "var(--ink-3)" : "var(--line-2)" }}
        />
      ))}
      <rect x={vx} y={vy} width={vw} height={vh} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1.5 / k }} />
    </svg>
  );
}
