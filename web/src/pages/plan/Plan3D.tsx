// The plan in three dimensions, to look at: the floor with its tiles, the racks standing on it
// as graphite cabinets as tall as their units, their tops painted as the plan paints them, and
// the room's walls, columns and units around them. Drawn with CSS 3D transforms, each face one
// flat colour, so it needs no library and no WebGL. Dragging turns it, Shift-dragging moves it,
// the wheel or two fingers zoom; a rack is picked by clicking it, as on the drawing. Nothing is
// edited here.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import type { Pos } from "../../lib/floor";
import { nameOf, type Item } from "./Drawing";
import { FULL, GAUGE, type Look } from "./paint";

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

// Which of a box's four sides face the view, for a box turned by rot in a view turned by yaw: the
// view always looks down, so the top is always seen, and of the sides only the two (or one) that
// face it. The others are left out, which saves the browser two of every five planes to sort.
type Sides = { front: boolean; back: boolean; left: boolean; right: boolean };
function facing(yaw: number, rot: number): Sides {
  // The direction the view looks from, in the box's own turn (the floor and the box are turned
  // clockwise on the screen by yaw and rot): 0 is from its front, +x from its right side.
  const a = (((yaw + rot) % 360) + 360) % 360 * (Math.PI / 180);
  const fx = Math.sin(a);
  const fy = Math.cos(a);
  // A side is drawn unless it faces clearly away: within 21 degrees of edge-on it stays, as the
  // view is worked out to the nearest 15 degrees (7.5 off at most) and a box near the side of the
  // frame is seen up to 12 degrees askew through the perspective. No sliver of a side goes missing.
  const near = 0.36;
  return { front: fy > -near, back: fy < near, left: fx < near, right: fx > -near };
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
  sides,
  ghost,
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
  sides: Sides;
  // A see-through solid (a wall, a column) lets clicks through to what is behind it.
  ghost?: boolean;
}) {
  const face: CSSProperties = { position: "absolute", border: `1px solid ${edge}`, backfaceVisibility: "visible" };
  return (
    <div
      data-key={dataKey}
      title={title}
      className={`p3-box ${className}`}
      style={{ position: "absolute", left: x, top: y, width: w, height: d, transformStyle: "preserve-3d", transform: rot ? `rotateZ(${rot}deg)` : undefined, pointerEvents: ghost ? "none" : undefined }}
    >
      {/* The solid rises from the floor once, when the view opens. */}
      <div className="p3-rise" style={{ position: "absolute", inset: 0, transformStyle: "preserve-3d" }}>
        {sides.back && <div style={{ ...face, left: 0, top: 0, width: w, height: h, background: back, transformOrigin: "top", transform: "rotateX(90deg)" }} />}
        {sides.left && <div style={{ ...face, left: 0, top: 0, width: h, height: d, background: side, transformOrigin: "left", transform: "rotateY(-90deg)" }} />}
        {sides.right && <div style={{ ...face, left: w, top: 0, width: h, height: d, background: side, transformOrigin: "left", transform: "rotateY(-90deg)" }} />}
        {sides.front && <div style={{ ...face, left: 0, top: d, width: w, height: h, background: front, transformOrigin: "top", transform: "rotateX(90deg)", ...frontStyle }} />}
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
.p3-pick { cursor: pointer; }
.p3-pick:hover .p3-top { filter: brightness(1.18); }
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
  top,
  bottom,
  maxZoom,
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
  // What the toolbar above and the legend, strip or a phone's panel below take of the frame: the
  // room is shown in what is left between them.
  top: number;
  bottom: number;
  // How far in the view may zoom (as a share of the fitted room).
  maxZoom: number;
  cam: Cam;
  setCam: (f: (c: Cam) => Cam) => void;
  onPick: (key: string | null) => void;
}) {
  const { t } = useT();
  const frame = useRef<HTMLDivElement>(null);
  // A press: where it was, whether it has moved (a drag) and what it was on (a click picks that;
  // the pointer is captured, so what the release is on is the frame).
  const drag = useRef<{ x: number; y: number; moved: boolean; pan: boolean; id: number; key: string | null } | null>(null);
  // Fingers on the view: two of them pinch to zoom.
  const touches = useRef(new Map<number, { x: number; y: number }>());
  const pinch = useRef<number | null>(null);
  // For a moment after the frame's width changes, the floor glides to its new middle.
  const [gliding, setGliding] = useState(false);
  const lastWidth = useRef(width);
  useEffect(() => {
    if (lastWidth.current === width) return;
    lastWidth.current = width;
    setGliding(true);
    const t = window.setTimeout(() => setGliding(false), 450);
    return () => window.clearTimeout(t);
  }, [width]);

  const W = room.width_mm;
  const D = room.depth_mm;
  const tile = room.tile_mm || 600;
  // Pixels per millimetre: the room's diagonal fills most of the view whichever way it is turned.
  // The room is built at the zoom rounded to a quarter of a doubling and scaled the rest of the
  // way, so a turn of the wheel scales one element instead of rebuilding every rack; the most
  // it is scaled is 9%, which leaves the words sharp.
  const room_h = Math.max(120, height - top - bottom);
  const k0 = (Math.min(width, room_h * 1.5) * 0.8) / Math.hypot(W, D);
  const zq = Math.pow(2, Math.round(Math.log2(cam.zoom) * 4) / 4);
  const k = k0 * zq;
  const rest = cam.zoom / zq;
  const step = tile * every(tile * k, 8) * k;

  // The wheel zooms the view, not the page: a listener that may prevent the page's scroll.
  useEffect(() => {
    const el = frame.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      // A pinch on a trackpad arrives as a wheel with ctrl; its steps are small, so they count more.
      setCam((c) => ({ ...c, zoom: Math.min(maxZoom, Math.max(0.3, c.zoom * Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0015)))) }));
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [setCam, maxZoom]);

  // Turning the view redraws the room only when it passes a quarter turn (a step of 15 degrees is
  // finer than any side's turn toward or away from it needs): between those, only the floor's
  // transform changes, so a drag over a room of hundreds of racks does not rebuild them.
  const yawStep = Math.round(cam.yaw / 15) * 15;
  // Looking down less than 40 degrees, the perspective turns the sides near the frame's edges
  // too far for the rule above: every side is drawn.
  const cull = cam.pitch >= 40;
  const scene = useMemo(() => {
    const sidesOf = (rot: number): Sides => (cull ? facing(yawStep, rot) : { front: true, back: true, left: true, right: true });
    // A name reads upright from where the view stands, whichever way its rack or unit is turned: it
    // is turned back by the item's own turn, and half round when the view looks from the far side.
    const yaw = ((yawStep % 360) + 360) % 360;
    const back = yaw > 90 && yaw < 270 ? 180 : 0;
    const upright = (rot: number) => `rotate(${back - rot}deg)`;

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
        solids.push(
          <Box
            key={i.key}
            dataKey={i.key}
            title={name}
            sides={sidesOf(p.rotation)}
            className="p3-rack p3-pick cabinet"
            x={x}
            y={y}
            w={w}
            d={d}
            h={h}
            rot={p.rotation}
            // The top: graphite, with the rack's light as a strip along its front edge, as on the
            // drawing; the top is the face always in sight.
            top={look?.mark ? `linear-gradient(to top, ${look.mark} 0 3px, transparent 3px), var(--panel)` : "var(--panel)"}
            // The front: a seam every two units, as the plates of a filled rack, under the light
            // as a band across its head. Painted by units used, the used share of it from the
            // floor up, celadon and golden yellow past 90 %, as on the drawing.
            front="var(--face)"
            frontStyle={{
              backgroundImage: [
                ...(look?.mark ? [`linear-gradient(to bottom, ${look.mark} 0 4px, transparent 4px)`] : []),
                `repeating-linear-gradient(to bottom, transparent 0 ${Math.max(2, 44.45 * k * 2) - 1}px, rgb(0 0 0 / 0.35) 0 ${Math.max(2, 44.45 * k * 2)}px)`,
                ...(look?.gauge
                  ? [
                      `linear-gradient(to top, ${GAUGE} 0 ${Math.min(look.gauge, FULL) * 100}%, var(--warn-dot) ${Math.min(look.gauge, FULL) * 100}% ${look.gauge * 100}%, transparent ${look.gauge * 100}%)`,
                    ]
                  : []),
              ].join(", "),
            }}
            back="#151515"
            side="#1b1b1b"
            edge={clash ? "var(--bad-dot)" : "rgb(0 0 0 / 0.55)"}
            topStyle={{
              outline: picked ? "2px solid var(--page-accent)" : undefined,
              outlineOffset: picked ? -2 : undefined,
              borderStyle: look?.dashed ? "dashed" : "solid",
              // Trouble outlines the top in its colour, 2 px.
              borderWidth: look?.ring && look.mark && !clash ? 2 : undefined,
              borderColor: look?.dashed ? "var(--ink-3)" : clash ? "var(--bad-dot)" : look?.ring && look.mark ? look.mark : "rgb(0 0 0 / 0.55)",
            }}
          />,
        );
        continue;
      }
      const o = i.obj!;
      const label = nameOf(i, t);
      if (o.kind === "zone" || o.kind === "door" || o.kind === "label") {
        // Flat on the floor: a zone's dashed outline, a door's opening, a label's words.
        // A zone's name is not drawn on the floor, where the racks in front hid all but its first
        // letter: it is a tag over the view, as the racks' names are (below).
        flats.push(
          <div
            key={i.key}
            data-zone={o.kind === "zone" && o.label ? o.label : undefined}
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
            {o.kind !== "zone" && (
              <span className={`px-1.5 py-0.5 text-ink-2 ${o.kind === "label" ? "text-[13px] font-semibold" : "text-[11px]"}`} style={{ transform: upright(p.rotation) }}>
                {o.kind === "label" ? o.label : label}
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
          dataKey={plain ? undefined : i.key}
          title={plain ? undefined : label}
          className={plain ? "" : "p3-pick"}
          ghost={plain}
          sides={sidesOf(p.rotation)}
          x={x}
          y={y}
          w={w}
          d={d}
          h={h}
          rot={p.rotation}
          // Walls and columns are the building, see-through so that they hide no rack behind them;
          // the units standing in the room are solid.
          top={plain ? "color-mix(in oklab, var(--ink) 30%, transparent)" : "var(--panel-2)"}
          front={plain ? "color-mix(in oklab, var(--ink) 12%, transparent)" : "color-mix(in oklab, var(--ink) 9%, var(--panel))"}
          back={plain ? "color-mix(in oklab, var(--ink) 12%, transparent)" : "color-mix(in oklab, var(--ink) 9%, var(--panel))"}
          side={plain ? "color-mix(in oklab, var(--ink) 18%, transparent)" : "color-mix(in oklab, var(--ink) 14%, var(--panel))"}
          edge={plain ? "color-mix(in oklab, var(--ink) 30%, transparent)" : "var(--line-2)"}
          topStyle={selected.has(i.key) ? { outline: "2px solid var(--page-accent)", outlineOffset: -2 } : undefined}
        />,
      );
    }
    return (
      <>
        {flats}
        {solids}
      </>
    );
  }, [items, posOf, looks, selected, clashes, k, yawStep, cull, t]);

  // The racks' names: laid flat on a top, the perspective squeezed them to 5 or 6 px, so they
  // stand upright over the view instead, each at the middle of its rack's top as drawn. Where
  // the tops are is read from the page once the view is still: while it turns, moves, zooms or
  // glides, the names are hidden, and they come back where the racks have gone.
  const [still, setStill] = useState(false);
  const [tags, setTags] = useState<{ key: string; x: number; y: number; name: string; note?: string; tone?: string; picked: boolean; rack: boolean }[]>([]);
  const settle = useRef(0);
  useEffect(() => () => window.clearTimeout(settle.current), []);
  // Any change of the view or of what is in it hides the names until it is still again (a
  // wheel or a key gives no end: still is when nothing has moved it for a moment); the first
  // time, until the racks have risen.
  const first = useRef(true);
  useLayoutEffect(() => {
    setStill(false);
    window.clearTimeout(settle.current);
    settle.current = window.setTimeout(() => setStill(true), first.current ? 480 : gliding ? 460 : 160);
    first.current = false;
  }, [cam, scene, width, height, gliding]);
  useLayoutEffect(() => {
    if (!still || !frame.current) return;
    const at = frame.current.getBoundingClientRect();
    const byKey = new Map(items.map((i) => [i.key, i]));
    const found: typeof tags = [];
    // Racks and the units standing in the room (a unit with no label is named by its kind).
    for (const face of frame.current.querySelectorAll<HTMLElement>(".p3-pick .p3-top")) {
      const key = face.closest<HTMLElement>(".p3-pick")?.dataset.key;
      const i = key ? byKey.get(key) : undefined;
      if (!i) continue;
      const r = face.getBoundingClientRect();
      // A top seen smaller than a few pixels is too far off for a name to belong to it.
      if (r.width < 10 || r.height < 4) continue;
      const look = i.rack ? looks.get(i.id) : undefined;
      const name = i.rack ? i.rack.name : nameOf(i, t);
      found.push({ key: i.key, x: r.left + r.width / 2 - at.left, y: r.top + r.height / 2 - at.top, name, note: look?.note, tone: look?.noteTone, picked: selected.has(i.key), rack: !!i.rack });
    }
    // Where two names would overlap, the nearer rack's (lower on the screen) keeps its own.
    found.sort((a, b) => b.y - a.y);
    const kept: typeof tags = [];
    const box = (g: (typeof tags)[number]) => {
      const w = g.name.length * (g.rack ? 7 : 6.2) + 10;
      const h = g.note ? 30 : 18;
      return { l: g.x - w / 2, r: g.x + w / 2, t: g.y - h / 2, b: g.y + h / 2 };
    };
    for (const g of found) {
      const a = box(g);
      if (a.r < 0 || a.l > at.width || a.b < top || a.t > at.height - bottom) continue;
      if (kept.some((k) => {
        const b = box(k);
        return a.l < b.r + 2 && b.l < a.r + 2 && a.t < b.b + 2 && b.t < a.b + 2;
      })) continue;
      kept.push(g);
    }
    // Then the zones' names, at the middle of each zone (an aisle's floor between its rows), where
    // no rack's name already is.
    for (const z of frame.current.querySelectorAll<HTMLElement>("[data-zone]")) {
      const r = z.getBoundingClientRect();
      const g = { key: `zone-${z.dataset.zone}-${Math.round(r.left)}`, x: r.left + r.width / 2 - at.left, y: r.top + r.height / 2 - at.top, name: z.dataset.zone!, picked: false, rack: false };
      const a = box(g);
      if (a.r < 0 || a.l > at.width || a.b < top || a.t > at.height - bottom) continue;
      if (kept.some((k) => {
        const b = box(k);
        return a.l < b.r + 2 && b.l < a.r + 2 && a.t < b.b + 2 && b.t < a.b + 2;
      })) continue;
      kept.push(g);
    }
    setTags(kept);
  }, [still, items, looks, selected, top, bottom, t]);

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
        touches.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (touches.current.size === 2) {
          // A second finger: the turn stops and the pinch begins.
          const [a, b] = [...touches.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
          pinch.current = Math.hypot(a.x - b.x, a.y - b.y);
          drag.current = null;
          return;
        }
        const hit = (e.target as HTMLElement).closest?.(".p3-pick") as HTMLElement | null;
        drag.current = { x: e.clientX, y: e.clientY, moved: false, pan: e.shiftKey || e.button === 2, id: e.pointerId, key: hit?.dataset.key ?? null };
        (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        if (touches.current.has(e.pointerId)) touches.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (pinch.current && touches.current.size === 2) {
          const [a, b] = [...touches.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
          const dist = Math.hypot(a.x - b.x, a.y - b.y);
          const f = dist / pinch.current;
          pinch.current = dist;
          setCam((c) => ({ ...c, zoom: Math.min(maxZoom, Math.max(0.3, c.zoom * f)) }));
          return;
        }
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
      onPointerUp={(e) => {
        touches.current.delete(e.pointerId);
        if (touches.current.size < 2) pinch.current = null;
        end(e);
      }}
      onPointerCancel={(e) => {
        touches.current.delete(e.pointerId);
        pinch.current = null;
        drag.current = null;
      }}
      onContextMenu={(e) => e.preventDefault()}
    >
      <style>{css}</style>
      {/* The floor: the room's slab with its tiles, turned and tipped about its middle. When the
          frame narrows or widens (the side panel opens or closes) it glides to its new middle;
          a drag moves it at once. The
          view's middle is a little below the frame's, as the racks rise above the floor. */}
      <div
        style={{
          position: "absolute",
          left: width / 2 + cam.panX - (W * k) / 2,
          transition: gliding ? "left 420ms var(--glide)" : undefined,
          top: top + room_h / 2 + cam.panY - (D * k) / 2 + room_h * 0.06,
          width: W * k,
          height: D * k,
          transformStyle: "preserve-3d",
          transform: `rotateX(${cam.pitch}deg) rotateZ(${cam.yaw}deg)${rest !== 1 ? ` scale3d(${rest}, ${rest}, ${rest})` : ""}`,
          background: "var(--panel)",
          backgroundImage: `linear-gradient(to right, var(--line) 1px, transparent 1px), linear-gradient(to bottom, var(--line) 1px, transparent 1px)`,
          backgroundSize: `${step}px ${step}px`,
          outline: "1px solid var(--line-2)",
        }}
      >
        {scene}
      </div>
      {still && (
        <div className="pointer-events-none absolute inset-0 [animation:fade-in_160ms]" aria-hidden="true">
          {tags.map((g) => (
            <span
              key={g.key}
              className={`absolute flex -translate-x-1/2 -translate-y-1/2 flex-col items-center rounded-xs px-1.5 py-px leading-4 ${g.picked ? "bg-[var(--primary)] text-[var(--on-primary)]" : g.rack ? "lid bg-[var(--panel)]" : "bg-[var(--panel-2)] text-ink-2"}`}
              style={{ left: g.x, top: g.y }}
            >
              {/* A rack's name is an identifier, in mono; a unit's is words. */}
              <span className={`whitespace-nowrap ${g.rack ? "mono text-[11px] font-medium" : "text-[11px]"}`}>{g.name}</span>
              {/* What the paint counts (failed devices, kW, °C, the share used), as on the drawing. */}
              {g.note && <span className={`text-[10px] whitespace-nowrap ${g.picked ? "" : g.tone === "bad" ? "text-bad" : g.tone === "warn" ? "text-warn" : "text-ink-2"}`}>{g.note}</span>}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
