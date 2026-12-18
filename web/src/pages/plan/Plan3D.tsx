// The plan in three dimensions, to look at: the floor with its tiles, the racks standing on it
// as graphite cabinets as tall as their units, their tops painted as the plan paints them, and
// the room's walls, columns and units around them. Drawn with CSS 3D transforms, each face one
// flat colour, so it needs no library and no WebGL. Dragging turns it, Shift-dragging moves it,
// the wheel zooms; a rack is picked by clicking it, as on the drawing. Nothing is edited here.
import { useEffect, useRef, type CSSProperties, type ReactNode } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import type { Pos } from "../../lib/floor";
import { nameOf, type Item } from "./Drawing";
import type { Look } from "./paint";

// Cam is where the plan is seen from: turned about the vertical by yaw, tipped from looking
// straight down by pitch (degrees), zoomed, and moved by pan (pixels).
export type Cam = { yaw: number; pitch: number; zoom: number; panX: number; panY: number };
export const camHome: Cam = { yaw: -28, pitch: 56, zoom: 1, panX: 0, panY: 0 };

// How tall the things of a room stand, in millimetres: a rack by its units (44.45 mm each, with
// its plinth and top), the rest by what they usually are.
const rackHeight = (u: number) => Math.round((u || 42) * 44.45 + 140);
const objectHeight: Record<string, number> = { wall: 2600, column: 2800, cooling: 2000, ups: 1900, other: 1200 };

// every is the smallest of 1, 2, 5, 10... tiles that keeps the floor's lines min pixels apart.
function every(tilePx: number, min: number): number {
  for (const k of [1, 2, 5, 10, 20, 50, 100]) if (k * tilePx >= min) return k;
  return 200;
}

// Box is one solid on the floor: its footprint at (x, y) turned by rot about its middle, h tall,
// with a colour for each face. The front is the footprint's bottom edge, as on the drawing.
function Box({
  x,
  y,
  w,
  d,
  h,
  rot,
  top,
  front,
  back,
  side,
  edge,
  className = "",
  topStyle,
  frontStyle,
  children,
  dataKey,
  title,
}: {
  x: number;
  y: number;
  w: number;
  d: number;
  h: number;
  rot: number;
  top: string;
  front: string;
  back: string;
  side: string;
  edge: string;
  className?: string;
  topStyle?: CSSProperties;
  frontStyle?: CSSProperties;
  children?: ReactNode;
  dataKey?: string;
  title?: string;
}) {
  const face: CSSProperties = { position: "absolute", border: `1px solid ${edge}`, backfaceVisibility: "visible" };
  return (
    <div
      data-key={dataKey}
      title={title}
      className={`p3-box ${className}`}
      style={{ position: "absolute", left: x, top: y, width: w, height: d, transformStyle: "preserve-3d", transform: rot ? `rotateZ(${rot}deg)` : undefined }}
    >
      {/* The solid rises from the floor once, when the view opens. */}
      <div className="p3-rise" style={{ position: "absolute", inset: 0, transformStyle: "preserve-3d" }}>
        <div style={{ ...face, left: 0, top: 0, width: w, height: h, background: back, transformOrigin: "top", transform: "rotateX(90deg)" }} />
        <div style={{ ...face, left: 0, top: 0, width: h, height: d, background: side, transformOrigin: "left", transform: "rotateY(-90deg)" }} />
        <div style={{ ...face, left: w, top: 0, width: h, height: d, background: side, transformOrigin: "left", transform: "rotateY(-90deg)" }} />
        <div style={{ ...face, left: 0, top: d, width: w, height: h, background: front, transformOrigin: "top", transform: "rotateX(90deg)", ...frontStyle }} />
        <div className="p3-top" style={{ ...face, left: 0, top: 0, width: w, height: d, background: top, transform: `translateZ(${h}px)`, display: "grid", placeItems: "center", ...topStyle }}>
          {children}
        </div>
      </div>
    </div>
  );
}

const css = `
.p3-rise { animation: p3-rise 450ms cubic-bezier(.2,.7,.2,1) both; transform-origin: 50% 50% 0; }
@keyframes p3-rise { from { transform: scale3d(1, 1, 0.02); } to { transform: none; } }
.p3-rack { cursor: pointer; }
.p3-rack:hover .p3-top { filter: brightness(1.18); }
`;

export function Plan3D({
  room,
  items,
  posOf,
  looks,
  selected,
  clashes,
  width,
  height,
  cam,
  setCam,
  onPick,
}: {
  room: S["Room"];
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  selected: Set<string>;
  clashes: Set<string>;
  width: number;
  height: number;
  cam: Cam;
  setCam: (f: (c: Cam) => Cam) => void;
  onPick: (key: string | null) => void;
}) {
  const { t } = useT();
  const frame = useRef<HTMLDivElement>(null);
  // A press: where it was, whether it has moved (a drag) and what it was on (a click picks that;
  // the pointer is captured, so what the release is on is the frame).
  const drag = useRef<{ x: number; y: number; moved: boolean; pan: boolean; id: number; key: string | null } | null>(null);

  const W = room.width_mm;
  const D = room.depth_mm;
  const tile = room.tile_mm || 600;
  // Pixels per millimetre: the room's diagonal fills most of the view whichever way it is turned.
  const k = (Math.min(width, height * 1.5) * 0.8 * cam.zoom) / Math.hypot(W, D);
  const step = tile * every(tile * k, 8) * k;

  // The wheel zooms the view, not the page: a listener that may prevent the page's scroll.
  useEffect(() => {
    const el = frame.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      setCam((c) => ({ ...c, zoom: Math.min(6, Math.max(0.3, c.zoom * Math.exp(-e.deltaY * 0.0015))) }));
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [setCam]);

  // A name on a top reads upright from where the view stands: turned half round when the room is.
  const yaw = ((cam.yaw % 360) + 360) % 360;
  const flip = yaw > 90 && yaw < 270 ? "rotate(180deg)" : undefined;

  const solids: ReactNode[] = [];
  const flats: ReactNode[] = [];
  for (const i of items) {
    const p = posOf(i);
    const x = p.x * k;
    const y = p.y * k;
    const w = i.size.w * k;
    const d = i.size.d * k;
    if (i.rack) {
      const look = looks.get(i.id);
      const picked = selected.has(i.key);
      const clash = clashes.has(i.key);
      const h = rackHeight(i.rack.height_u) * k;
      const name = i.rack.name;
      const fits = w >= name.length * 6.6 + 6 && d >= 14;
      solids.push(
        <Box
          key={i.key}
          dataKey={i.key}
          title={name}
          className="p3-rack cabinet"
          x={x}
          y={y}
          w={w}
          d={d}
          h={h}
          rot={p.rotation}
          top={look?.fill ?? "var(--panel)"}
          // The front: a seam every unit, as the plates of a filled rack; the rest plain.
          front="var(--face)"
          frontStyle={{ backgroundImage: `repeating-linear-gradient(to bottom, transparent 0 ${Math.max(2, 44.45 * k * 2) - 1}px, rgb(0 0 0 / 0.35) 0 ${Math.max(2, 44.45 * k * 2)}px)` }}
          back="#1d1e21"
          side="#232428"
          edge={clash ? "var(--bad-dot)" : "rgb(0 0 0 / 0.55)"}
          topStyle={{
            outline: picked ? "2px solid var(--ink)" : undefined,
            outlineOffset: picked ? -2 : undefined,
            borderStyle: look?.dashed ? "dashed" : "solid",
            borderColor: look?.dashed ? "var(--ink-3)" : clash ? "var(--bad-dot)" : "rgb(0 0 0 / 0.55)",
          }}
        >
          {fits && (
            <span className="mono pointer-events-none" style={{ color: "var(--ink)", fontSize: 11, fontWeight: 500, transform: flip, whiteSpace: "nowrap" }}>
              {name}
            </span>
          )}
        </Box>,
      );
      continue;
    }
    const o = i.obj!;
    const label = nameOf(i, t);
    if (o.kind === "zone" || o.kind === "door" || o.kind === "label") {
      // Flat on the floor: a zone's dashed outline, a door's opening, a label's words.
      flats.push(
        <div
          key={i.key}
          className="pointer-events-none absolute grid place-items-start"
          style={{
            left: x,
            top: y,
            width: w,
            height: d,
            transform: p.rotation ? `rotateZ(${p.rotation}deg)` : undefined,
            border: o.kind === "label" ? undefined : `1px ${o.kind === "zone" ? "dashed" : "solid"} var(--ink-3)`,
            background: o.kind === "zone" ? "color-mix(in oklab, var(--ink-3) 7%, transparent)" : undefined,
          }}
        >
          {(o.label || o.kind !== "zone") && (
            <span className={`px-1.5 py-0.5 text-ink-2 ${o.kind === "label" ? "text-[13px] font-semibold" : "text-[11px]"}`} style={{ transform: flip }}>
              {o.kind === "zone" || o.kind === "label" ? o.label : label}
            </span>
          )}
        </div>,
      );
      continue;
    }
    const h = (objectHeight[o.kind] ?? 1200) * k;
    const plain = o.kind === "wall" || o.kind === "column";
    solids.push(
      <Box
        key={i.key}
        x={x}
        y={y}
        w={w}
        d={d}
        h={h}
        rot={p.rotation}
        // Walls and columns are the building: a darker grey than the units standing in the room.
        top={plain ? "color-mix(in oklab, var(--ink) 34%, var(--panel))" : "var(--panel-2)"}
        front={plain ? "color-mix(in oklab, var(--ink) 22%, var(--panel))" : "color-mix(in oklab, var(--ink) 9%, var(--panel))"}
        back={plain ? "color-mix(in oklab, var(--ink) 22%, var(--panel))" : "color-mix(in oklab, var(--ink) 9%, var(--panel))"}
        side={plain ? "color-mix(in oklab, var(--ink) 28%, var(--panel))" : "color-mix(in oklab, var(--ink) 14%, var(--panel))"}
        edge="var(--line-2)"
      >
        {!plain && w >= label.length * 6.4 + 8 && d >= 14 && (
          <span className="pointer-events-none text-[11px] whitespace-nowrap text-ink-2" style={{ transform: flip }}>
            {label}
          </span>
        )}
      </Box>,
    );
  }

  const end = (e: React.PointerEvent) => {
    const g = drag.current;
    drag.current = null;
    if (!g || g.id !== e.pointerId) return;
    // A click: the rack it was on, or nothing.
    if (!g.moved) onPick(g.key);
  };

  return (
    <div
      ref={frame}
      data-drawing
      role="img"
      aria-label={t("plan.view.3d_label", { name: room.name })}
      className="absolute inset-0 touch-none overflow-hidden select-none"
      style={{ perspective: Math.max(width, height) * 2.4, cursor: "grab" }}
      onPointerDown={(e) => {
        if (e.button !== 0 && e.button !== 2) return;
        const hit = (e.target as HTMLElement).closest?.(".p3-rack") as HTMLElement | null;
        drag.current = { x: e.clientX, y: e.clientY, moved: false, pan: e.shiftKey || e.button === 2, id: e.pointerId, key: hit?.dataset.key ?? null };
        (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        const g = drag.current;
        if (!g || g.id !== e.pointerId) return;
        const dx = e.clientX - g.x;
        const dy = e.clientY - g.y;
        if (!g.moved && Math.hypot(dx, dy) < 4) return;
        g.moved = true;
        g.x = e.clientX;
        g.y = e.clientY;
        setCam((c) =>
          g.pan ? { ...c, panX: c.panX + dx, panY: c.panY + dy } : { ...c, yaw: c.yaw + dx * 0.35, pitch: Math.min(72, Math.max(0, c.pitch - dy * 0.3)) },
        );
      }}
      onPointerUp={end}
      onPointerCancel={() => (drag.current = null)}
      onContextMenu={(e) => e.preventDefault()}
    >
      <style>{css}</style>
      {/* The floor: the room's slab with its tiles, turned and tipped about its middle. The
          view's middle is a little below the frame's, as the racks rise above the floor. */}
      <div
        style={{
          position: "absolute",
          left: width / 2 + cam.panX - (W * k) / 2,
          top: height / 2 + cam.panY - (D * k) / 2 + height * 0.06,
          width: W * k,
          height: D * k,
          transformStyle: "preserve-3d",
          transform: `rotateX(${cam.pitch}deg) rotateZ(${cam.yaw}deg)`,
          background: "var(--panel)",
          backgroundImage: `linear-gradient(to right, var(--line) 1px, transparent 1px), linear-gradient(to bottom, var(--line) 1px, transparent 1px)`,
          backgroundSize: `${step}px ${step}px`,
          outline: "1px solid var(--line-2)",
        }}
      >
        {flats}
        {solids}
      </div>
    </div>
  );
}
