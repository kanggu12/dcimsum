// The plan as drawn: the room as a sheet of paper with its floor tiles, rulers that name the
// tiles as a raised floor is marked (letters across, numbers down), the floor objects, and the
// racks seen from above with their front edge thick. Everything is computed in screen pixels from the view,
// so lines stay one pixel thin at any zoom and the names stay upright and readable.
import type { ReactNode } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { footprint, gridLines, tileName, type Box, type Pos, type Size, type View } from "../../lib/floor";
import { FULL, GAUGE, type Look } from "./paint";

export type Item = {
  key: string;
  entity: "rack" | "room_object";
  id: number;
  version: number;
  // pos is where the server has it; the drawing is given where the plan has it now.
  pos: Pos;
  size: Size;
  rack?: S["Rack"];
  obj?: S["RoomObject"];
};

// nameOf is what an item is called: a rack's name, an object's label or else its kind.
export function nameOf(i: Item, t: (k: string) => string): string {
  return i.rack ? i.rack.name : i.obj!.label || t(`plan.obj.${i.obj!.kind}`);
}

// The drawing's own style rules: hover and selection on SVG shapes, kept here with the shapes.
const css = `
.pl-item { cursor: default; }
.pl-edit .pl-item { cursor: grab; }
.pl-body { stroke: var(--ink-3); stroke-width: 1; transition: stroke 120ms; }
.pl-item:hover .pl-body { stroke: var(--page-accent); }
.pl-sel .pl-body, .pl-sel:hover .pl-body { stroke: var(--page-accent); stroke-width: 3; }
.pl-clash .pl-body { stroke: var(--bad-dot); stroke-width: 1.5; }
.pl-sel.pl-clash .pl-body { stroke: var(--page-accent); }
.pl-hit { fill: transparent; stroke: transparent; stroke-width: 10; }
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
  editing,
  marquee,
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
  clashes: Set<string>;
  editing: boolean;
  marquee: { x: number; y: number; w: number; h: number } | null;
  svgRef: React.Ref<SVGSVGElement>;
  handlers: React.SVGProps<SVGSVGElement>;
}) {
  const { t } = useT();
  const { s, tx, ty } = view;
  const X = (mm: number) => tx + mm * s;
  const Y = (mm: number) => ty + mm * s;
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

  // Zones first, then the other objects, then the racks; what is picked goes over the rest, so a
  // rack being moved is not hidden under the one it passes. Labels go above them all.
  const order = (i: Item) => (i.obj?.kind === "zone" ? 0 : (i.obj ? 1 : 2) + (selected.has(i.key) ? 2 : 0));
  const sorted = [...items].sort((a, b) => order(a) - order(b));

  return (
    <svg
      ref={svgRef}
      width={width}
      height={height}
      className={`block touch-none select-none ${editing ? "pl-edit" : ""}`}
      role="img"
      aria-label={t("plan.drawing", { name: room.name })}
      {...handlers}
    >
      <style>{css}</style>
      {/* The paper, with a hairline edge and a one-pixel ground below it. */}
      <rect x={X(0)} y={Y(0) + 1} width={W * s} height={D * s} style={{ fill: "var(--line)" }} />
      <rect x={X(0)} y={Y(0)} width={W * s} height={D * s} style={{ fill: "var(--panel)" }} />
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

      {sorted.map((i) => {
        const p = posOf(i);
        const rx = X(p.x);
        const ry = Y(p.y);
        const rw = i.size.w * s;
        const rh = i.size.d * s;
        const cx = rx + rw / 2;
        const cy = ry + rh / 2;
        const turn = p.rotation ? `rotate(${p.rotation} ${cx} ${cy})` : undefined;
        const cls = `pl-item ${selected.has(i.key) ? "pl-sel" : ""} ${clashes.has(i.key) ? "pl-clash" : ""}`;
        if (i.rack) {
          const look = looks.get(i.id);
          const thick = Math.min(3, Math.max(1.5, Math.min(rw, rh) / 10));
          return (
            // A cabinet: graphite in either theme, as racks are drawn everywhere (app.css).
            <g key={i.key} data-key={i.key} className={`cabinet ${cls}`} transform={turn}>
              <title>{i.rack.name}</title>
              <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--panel)", strokeDasharray: look?.dashed ? "4 3" : undefined }} />
              {look?.gauge != null && look.gauge > 0 && rh > 6 && (
                // The units used, as a level rising from the front edge: celadon, and golden
                // yellow for the part past 90 %.
                <>
                  <rect x={rx + 1} y={ry + rh - 1 - (rh - 2) * Math.min(look.gauge, FULL)} width={Math.max(0, rw - 2)} height={(rh - 2) * Math.min(look.gauge, FULL)} style={{ fill: GAUGE, pointerEvents: "none" }} />
                  {look.gauge > FULL && (
                    <rect x={rx + 1} y={ry + rh - 1 - (rh - 2) * look.gauge} width={Math.max(0, rw - 2)} height={(rh - 2) * (look.gauge - FULL)} style={{ fill: "var(--warn-dot)", pointerEvents: "none" }} />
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
                return <line x1={rx + 0.5} y1={ry + rh - w / 2} x2={rx + rw - 0.5} y2={ry + rh - w / 2} style={{ stroke: look?.mark ?? "var(--ink)", strokeWidth: w, pointerEvents: "none" }} />;
              })()}
            </g>
          );
        }
        return <FloorObject key={i.key} item={i} cls={cls} rx={rx} ry={ry} rw={rw} rh={rh} turn={turn} editing={editing} />;
      })}

      {/* Names, upright whatever the turn, where they fit. */}
      <g style={{ pointerEvents: "none" }}>
        {sorted.map((i) => {
          const b = footprint(posOf(i), i.size);
          const bx = X(b.x);
          const by = Y(b.y);
          const bw = b.w * s;
          const bh = b.d * s;
          if (i.rack) {
            const look = looks.get(i.id);
            const name = i.rack.name;
            if (bw < name.length * 6.8 + 6 || bh < 16) return null;
            const note = look?.note && bh >= 34 ? look.note : null;
            const cy = by + bh / 2 + (note ? -5 : 0);
            return (
              <g key={`n${i.key}`} className="cabinet">
                {/* A graphite halo round the letters, so a name reads over the gauge's celadon. */}
                <text className="mono" x={bx + bw / 2} y={cy + 4} textAnchor="middle" style={{ fill: "var(--ink)", fontSize: 11, fontWeight: 500, ...HALO }}>
                  {name}
                </text>
                {note && (
                  <text
                    className="mono"
                    x={bx + bw / 2}
                    y={cy + 17}
                    textAnchor="middle"
                    // In the ink of the name: the rack's fill already says how bad it is, and a
                    // red or amber on that fill was too faint to read.
                    style={{ fill: look?.noteTone ? "var(--ink)" : "var(--ink-2)", fontSize: 10.5, fontWeight: look?.noteTone ? 600 : 400, ...HALO }}
                  >
                    {note}
                  </text>
                )}
              </g>
            );
          }
          const o = i.obj!;
          // Walls, columns and doors are plain by their shape; the rest say what they are.
          const text = o.label || (["label", "wall", "column", "door"].includes(o.kind) ? "" : t(`plan.obj.${o.kind}`));
          if (!text) return null;
          const big = o.kind === "label";
          if (!big && (bw < text.length * 6.5 + 8 || bh < 14)) return null;
          // A zone's name sits in its corner, out of the way of the racks inside it.
          if (o.kind === "zone")
            return (
              <text key={`n${i.key}`} x={bx + 6} y={by + 14} style={{ fill: "var(--ink-3)", fontSize: 11.5 }}>
                {text}
              </text>
            );
          return (
            <text
              key={`n${i.key}`}
              x={bx + bw / 2}
              y={by + bh / 2 + 4}
              textAnchor="middle"
              style={{ fill: o.kind === "wall" || o.kind === "column" ? "var(--panel)" : "var(--ink-2)", fontSize: big ? 13 : 11.5, fontWeight: big ? 600 : 400 }}
            >
              {text}
            </text>
          );
        })}
      </g>

      {marquee && (
        <rect x={marquee.x} y={marquee.y} width={marquee.w} height={marquee.h} style={{ fill: "var(--accent-soft)", stroke: "var(--accent)", strokeWidth: 1, pointerEvents: "none" }} />
      )}
    </svg>
  );
}

// FloorObject draws one thing on the floor that is not a rack, each kind by its silhouette, all
// in the grey of the paper: colour is kept for what the racks mean.
function FloorObject({ item, cls, rx, ry, rw, rh, turn, editing }: { item: Item; cls: string; rx: number; ry: number; rw: number; rh: number; turn?: string; editing: boolean }) {
  const o = item.obj!;
  const name = o.label || o.kind;
  const inner: ReactNode[] = [];
  switch (o.kind) {
    case "zone":
      // An aisle or area: a dashed outline over a faint wash. Only its edge takes a click, so a
      // drag inside it can still box-select the racks in it.
      return (
        <g data-key={item.key} className={cls} transform={turn}>
          <title>{name}</title>
          <rect x={rx} y={ry} width={rw} height={rh} style={{ fill: "color-mix(in oklab, var(--ink-3) 7%, transparent)", stroke: "none", pointerEvents: "none" }} />
          <rect className="pl-hit" x={rx} y={ry} width={rw} height={rh} style={{ fill: "none" }} />
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "none", strokeDasharray: "6 4", pointerEvents: "none" }} />
        </g>
      );
    case "wall":
      return (
        <g data-key={item.key} className={cls} transform={turn}>
          <title>{name}</title>
          <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--ink-2)" }} />
        </g>
      );
    case "column":
      inner.push(
        <line key="a" x1={rx} y1={ry} x2={rx + rw} y2={ry + rh} style={{ stroke: "var(--panel)", strokeWidth: 1 }} />,
        <line key="b" x1={rx + rw} y1={ry} x2={rx} y2={ry + rh} style={{ stroke: "var(--panel)", strokeWidth: 1 }} />,
      );
      return (
        <g data-key={item.key} className={cls} transform={turn}>
          <title>{name}</title>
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
        <g data-key={item.key} className={cls} transform={turn}>
          <title>{name}</title>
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
        <g data-key={item.key} className={cls} transform={turn}>
          <title>{name}</title>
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
    <g data-key={item.key} className={cls} transform={turn}>
      <title>{name}</title>
      <rect className="pl-body" x={rx} y={ry} width={rw} height={rh} style={{ fill: "var(--panel-2)" }} />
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
