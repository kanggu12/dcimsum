// The plan in three dimensions, to look at: the floor with its tiles, the racks standing on it
// as graphite cabinets as tall as their units, lit as the plan lights them, and the room's
// walls, columns and units around them. Each face is one flat colour. Dragging turns it,
// Shift-dragging moves it, the wheel or two fingers zoom; a rack is picked by clicking it, as on
// the drawing. Nothing is edited here.
//
// It is drawn on one canvas, the geometry in lib/scene.ts, so it needs no library and no WebGL.
// Made of elements with CSS 3D transforms, a hall of 320 racks was 900 surfaces for the browser
// to put together on every frame: 70 ms a frame without a graphics card, as on the jump hosts
// and remote desktops a server room is often looked at from, and half a second for a step of a
// zoom.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { footprint, wheelZoom, type Pos } from "../../lib/floor";
import { backToFront, inside, lens, type Block, type Point3 } from "../../lib/scene";
import { textWidth } from "../../lib/text";
import type { Item } from "../../lib/draft";
import { nameOf, rowsOf, wordPx } from "./Drawing";
import { GAUGE, levels, OFF_HALF, type Look } from "./paint";

// Cam is where the plan is seen from: turned about the vertical by yaw, tipped from looking
// straight down by pitch (degrees), zoomed, and moved by pan (pixels).
export type Cam = { yaw: number; pitch: number; zoom: number; panX: number; panY: number };
export const camHome: Cam = { yaw: -28, pitch: 56, zoom: 1, panX: 0, panY: 0 };

// How tall the things of a room stand, in millimetres: a rack by its units (44.45 mm each, with
// its plinth and top), the rest by what they usually are.
const rackHeight = (u: number) => Math.round((u || 42) * 44.45 + 140);
const objectHeight: Record<string, number> = { wall: 2600, column: 2800, cooling: 2000, ups: 1900, other: 1200, panel: 2000, fan: 1500, sensor: 300, ramp: 200 };
// A cable tray hangs over the racks: from how high to how high.
const TRAY = [2500, 2600] as const;

// Walls and columns are the building, see-through so that they hide no rack behind them, and
// clicks go through them too.
const seeThrough = (i: Item) => i.obj?.kind === "wall" || i.obj?.kind === "column";
// What lies flat on the floor and does not stand: an aisle, a door's opening, a word, a
// perforated tile, an arrow.
const flat = (i: Item) => !!i.obj && ["zone", "door", "label", "tile", "arrow"].includes(i.obj.kind);

// every is the smallest of 1, 2, 5, 10... tiles that keeps the floor's lines min pixels apart.
function every(tilePx: number, min: number): number {
  for (const k of [1, 2, 5, 10, 20, 50, 100]) if (k * tilePx >= min) return k;
  return 200;
}

// A solid of the room as it is drawn: its item, its box on the floor, and which of the box's
// sides is the front (a rack's front faces +y unturned, and turns clockwise with it).
type Side = "y1" | "x0" | "y0" | "x1";
type Solid = Block & { item: Item; front: Side };
const fronts: Record<number, Side> = { 0: "y1", 90: "x0", 180: "y0", 270: "x1" };

// The corners of one side of a box, from its foot on the left as one faces it, to its top; only
// the part between the shares lo and hi of its height.
function wall(b: Block, side: Side, lo = 0, hi = 1): Point3[] {
  const z0 = b.h * lo;
  const z1 = b.h * hi;
  const [ax, ay, bx, by] =
    side === "y1" ? [b.x0, b.y1, b.x1, b.y1] : side === "x1" ? [b.x1, b.y1, b.x1, b.y0] : side === "y0" ? [b.x1, b.y0, b.x0, b.y0] : [b.x0, b.y0, b.x0, b.y1];
  return [
    [ax, ay, z0],
    [bx, by, z0],
    [bx, by, z1],
    [ax, ay, z1],
  ];
}

// The strip of a box's top along its front edge, deep millimetres wide.
function strip(b: Block, side: Side, deep: number): Point3[] {
  const x0 = side === "x1" ? Math.max(b.x0, b.x1 - deep) : b.x0;
  const x1 = side === "x0" ? Math.min(b.x1, b.x0 + deep) : b.x1;
  const y0 = side === "y1" ? Math.max(b.y0, b.y1 - deep) : b.y0;
  const y1 = side === "y0" ? Math.min(b.y1, b.y0 + deep) : b.y1;
  return [
    [x0, y0, b.h],
    [x1, y0, b.h],
    [x1, y1, b.h],
    [x0, y1, b.h],
  ];
}

type Tag = { key: string; x: number; y: number; name: string; note?: string; tone?: string; picked: boolean; rack: boolean; row?: boolean };

// Colours are the app's, named as in its CSS. A canvas knows no variables, so each is read once
// through an element that wears it: one among the page's colours, one among a cabinet's
// graphite. They are read again when the theme changes.
function usePalette() {
  const page = useRef<HTMLSpanElement>(null);
  const cabinet = useRef<HTMLSpanElement>(null);
  const read = useRef(new Map<string, string>());
  const get = useCallback((css: string, rack = false) => {
    const id = (rack ? "r " : "p ") + css;
    let v = read.current.get(id);
    if (v === undefined) {
      const el = (rack ? cabinet : page).current;
      if (!el) return css;
      el.style.color = css;
      v = getComputedStyle(el).color;
      read.current.set(id, v);
    }
    return v;
  }, []);
  const probes = (
    <span hidden aria-hidden="true">
      <span ref={page} />
      <span className="cabinet">
        <span ref={cabinet} />
      </span>
    </span>
  );
  return { get, forget: useCallback(() => read.current.clear(), []), probes };
}

// calm is whether the person asked for less motion.
const calm = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;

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
  onHover,
  onOpen,
  onMenu,
  onNotes,
}: {
  room: S["Room"];
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  selected: Set<string>;
  clashes: ReadonlyMap<string, readonly string[]>;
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
  // onHover says what the pointer is on now.
  onHover: (key: string | null) => void;
  // onOpen is a second press on the same thing.
  onOpen: (key: string) => void;
  // onMenu is a press of the right button that moved nothing, at a point of the window.
  onMenu: (x: number, y: number, key: string | null) => void;
  // onNotes says whether any rack's number is over the view, once it has come to rest.
  onNotes: (shown: boolean) => void;
}) {
  const { t } = useT();
  const frame = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const palette = usePalette();
  // A press: where it was, whether it has moved (a drag) and what it was on (a click picks that).
  const drag = useRef<{ x: number; y: number; moved: boolean; pan: boolean; id: number; key: string | null } | null>(null);
  // The thing of the press before, as the first of two opens the panel and the room glides aside:
  // the second one is of the same thing, whatever lies under the pointer by then.
  const twice = useRef<{ key: string | null; t: number; x: number; y: number }>({ key: null, t: 0, x: 0, y: 0 });
  // Fingers on the view: two of them pinch to zoom.
  const touches = useRef(new Map<number, { x: number; y: number }>());
  const pinch = useRef<number | null>(null);

  const solids = useMemo<Solid[]>(() => {
    const out: Solid[] = [];
    for (const i of items) {
      if (flat(i) || i.obj?.kind === "tray") continue;
      const p = posOf(i);
      const f = footprint(p, i.size);
      const h = i.rack ? rackHeight(i.rack.height_u) : (objectHeight[i.obj!.kind] ?? 1200);
      out.push({ item: i, x0: f.x, y0: f.y, x1: f.x + f.w, y1: f.y + f.d, h, front: fronts[p.rotation] ?? "y1" });
    }
    return out;
  }, [items, posOf]);

  // What moves by itself: the racks rise from the floor once, when the view opens (rise, from 0
  // to 1), and the room glides to its new place when the frame widens or narrows, as the side
  // panel closes or opens beside it (wide is the width it is drawn for on the way).
  const rise = useRef(calm() ? 1 : 0);
  const wide = useRef(width);
  // What the pointer is on, brightened; and the shapes of the last drawing, to find it by.
  const hover = useRef<string | null>(null);
  const shapes = useRef<{ key: string; polys: number[][] }[]>([]);

  // drawnAt is what is drawn at a point of the frame: the last drawn of what covers it.
  const drawnAt = (x: number, y: number): string | null => {
    for (let n = shapes.current.length - 1; n >= 0; n--) {
      const s = shapes.current[n]!;
      if (s.polys.some((p) => inside(p, x, y))) return s.key;
    }
    return null;
  };

  // lensNow is the lens for the view as it is now. The room's diagonal fills most of the view
  // whichever way it is turned; its middle is a little below the frame's, as the racks rise above
  // the floor.
  const lensNow = () => {
    const tall = Math.max(120, height - top - bottom);
    const w = wide.current;
    const k = ((Math.min(w, tall * 1.5) * 0.8) / Math.hypot(room.width_mm, room.depth_mm)) * cam.zoom;
    return {
      k,
      to: lens({
        W: room.width_mm,
        D: room.depth_mm,
        k,
        yaw: cam.yaw,
        pitch: cam.pitch,
        cx: w / 2 + cam.panX,
        cy: top + tall / 2 + cam.panY + tall * 0.06,
        ox: w / 2,
        oy: height / 2,
        eye: Math.max(w, height) * 2.4,
      }),
    };
  };

  // draw draws the view as it is now.
  const draw = () => {
    const el = canvas.current;
    const c = el?.getContext("2d");
    if (!el || !c || !width || !height) return;
    const col = palette.get;
    // As sharp as the screen, up to twice: a phone's three times as many pixels cost more than
    // they show.
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const pw = Math.round(width * dpr);
    const ph = Math.round(height * dpr);
    if (el.width !== pw || el.height !== ph) {
      el.width = pw;
      el.height = ph;
    }
    c.setTransform(dpr, 0, 0, dpr, 0, 0);
    c.clearRect(0, 0, width, height);
    c.lineJoin = "round";
    const { k, to } = lensNow();
    const W = room.width_mm;
    const D = room.depth_mm;

    const trace = (p: number[], close = true) => {
      c.moveTo(p[0]!, p[1]!);
      for (let i = 2; i < p.length; i += 2) c.lineTo(p[i]!, p[i + 1]!);
      if (close) c.closePath();
    };
    const fill = (p: number[] | null, colour: string) => {
      if (!p) return;
      c.fillStyle = colour;
      c.beginPath();
      trace(p);
      c.fill();
    };
    // light is a rack's light on a long flat piece of it, whose first two corners are one of its
    // long sides: whole, in two halves or in dashes, as on the drawing.
    const light = (p: Point3[], look: Look, colour: string) => {
      const at = (a: Point3, b: Point3, share: number): Point3 => [a[0] + (b[0] - a[0]) * share, a[1] + (b[1] - a[1]) * share, a[2] + (b[2] - a[2]) * share];
      const part = (from: number, to_: number) => to.poly([at(p[0]!, p[1]!, from), at(p[0]!, p[1]!, to_), at(p[3]!, p[2]!, to_), at(p[3]!, p[2]!, from)]);
      if (look.dashes) for (const n of [0, 2, 4]) fill(part(n / 5, (n + 1) / 5), colour);
      else fill(part(0, look.half ? 0.5 : 1), colour);
      if (look.half) fill(part(0.5, 1), col(OFF_HALF, true));
    };
    const stroke = (p: number[] | null, colour: string, w = 1, dash?: number[]) => {
      if (!p) return;
      c.strokeStyle = colour;
      c.lineWidth = w;
      if (dash) c.setLineDash(dash);
      c.beginPath();
      trace(p);
      c.stroke();
      if (dash) c.setLineDash([]);
    };
    const onFloor = (x0: number, y0: number, x1: number, y1: number): Point3[] => [
      [x0, y0, 0],
      [x1, y0, 0],
      [x1, y1, 0],
      [x0, y1, 0],
    ];

    // The floor: the room's slab with its tiles' lines.
    const slab = to.poly(onFloor(0, 0, W, D));
    fill(slab, col("var(--panel)"));
    const tile = room.tile_mm || 600;
    const step = tile * every(tile * k, 8);
    c.strokeStyle = col("var(--line)");
    c.lineWidth = 1;
    c.beginPath();
    for (let x = step; x < W; x += step) {
      const l = to.line([x, 0, 0], [x, D, 0]);
      if (l) trace(l, false);
    }
    for (let y = step; y < D; y += step) {
      const l = to.line([0, y, 0], [W, y, 0]);
      if (l) trace(l, false);
    }
    c.stroke();
    stroke(slab, col("var(--line-2)"));

    // Flat on the floor: a zone's dashed outline, a door's opening, a label's words. A zone's
    // name is not here, where the racks in front hid all but its first letter: it is a tag over
    // the view, as the racks' names are.
    const yaw = ((cam.yaw % 360) + 360) % 360;
    for (const i of items) {
      if (!flat(i)) continue;
      const f = footprint(posOf(i), i.size);
      const kind = i.obj!.kind;
      const p = to.poly(onFloor(f.x, f.y, f.x + f.w, f.y + f.d));
      if (!p) continue;
      if (kind === "arrow") {
        // As on the drawing: a shaft and a head, along the way it points.
        const along = i.size.w;
        const half = i.size.d / 2;
        const head = Math.min(along / 2, half * 1.6);
        const turn = (posOf(i).rotation * Math.PI) / 180;
        const [cos, sin] = [Math.round(Math.cos(turn)), Math.round(Math.sin(turn))];
        const at = (u: number, v: number): Point3 => [f.x + f.w / 2 + u * cos - v * sin, f.y + f.d / 2 + u * sin + v * cos, 0];
        const [l, n] = [along / 2, half * 0.35];
        fill(to.poly([at(-l, -n), at(l - head, -n), at(l - head, -half), at(l, 0), at(l - head, half), at(l - head, n), at(-l, n)]), col("var(--ink-3)"));
        continue;
      }
      if (kind === "tile") fill(p, col("var(--block)"));
      if (kind === "zone") fill(p, col("color-mix(in oklab, var(--ink-3) 7%, transparent)"));
      if (kind !== "label") stroke(p, col("var(--ink-3)"), 1, kind === "zone" ? [4, 3] : undefined);
      if (kind === "zone") continue;
      // Words lie on the floor, upright from where the view stands: turned half round when it
      // looks from the far side. The floor's lean at their middle is close enough to the
      // perspective's over so short a line.
      const text = kind === "label" ? i.obj!.label : nameOf(i, t);
      const x = f.x + f.w / 2;
      const y = f.y + f.d / 2;
      const ax = to.line([x, y, 0], [x + 100, y, 0]);
      const ay = to.line([x, y, 0], [x, y + 100, 0]);
      if (!text || !ax || !ay) continue;
      const s = (yaw > 90 && yaw < 270 ? -1 : 1) / (100 * k);
      c.save();
      c.transform((ax[2]! - ax[0]!) * s, (ax[3]! - ax[1]!) * s, (ay[2]! - ay[0]!) * s, (ay[3]! - ay[1]!) * s, ax[0]!, ax[1]!);
      c.font = `${kind === "label" ? `600 ${wordPx[i.obj!.text_size ?? "normal"]}px` : "400 11px"} ${getComputedStyle(frame.current!).fontFamily}`;
      c.textAlign = "center";
      c.textBaseline = "middle";
      c.fillStyle = col("var(--ink-2)");
      c.fillText(text, 0, 0);
      c.restore();
    }

    // What stands, the far ones first, each with the sides that face the eye.
    const edge = "rgb(0 0 0 / 0.55)";
    const found: typeof shapes.current = [];
    for (const n of backToFront(solids, to.at)) {
      const whole = solids[n]!;
      const s: Solid = rise.current < 1 ? { ...whole, h: Math.max(1, whole.h * rise.current) } : whole;
      const i = s.item;
      const sides = (["y0", "x0", "x1", "y1"] as const).filter((f) => (f === "y1" ? to.at.y > s.y1 : f === "y0" ? to.at.y < s.y0 : f === "x1" ? to.at.x > s.x1 : to.at.x < s.x0));
      const roof = to.at.z > s.h ? to.poly(strip(s, s.front, Infinity)) : null;
      const faces = sides.map((f) => [f, to.poly(wall(s, f))] as const);
      // Nothing of it in the frame: zoomed in, most of a hall is not.
      const all = [roof, ...faces.map((f) => f[1])].filter((p): p is number[] => !!p);
      if (!all.some((p) => seen(p, width, height))) continue;
      const picked = selected.has(i.key);
      const lit = hover.current === i.key;

      if (i.rack) {
        const look = looks.get(i.id);
        const clash = clashes.has(i.key);
        const mark = look?.mark ? col(look.mark, true) : null;
        const bad = col("var(--bad-dot)", true);
        for (const [f, p] of faces) {
          if (f !== s.front) {
            fill(p, f === opposite[s.front] ? "#151515" : "#1b1b1b");
            stroke(p, clash ? bad : edge);
            continue;
          }
          // The front: a seam every two units, as the plates of a filled rack, under the light as
          // a band across its head. Painted by a measure, its level from the floor up, ice blue
          // and golden yellow past 90 %, as on the drawing.
          fill(p, col("var(--face)", true));
          if (look?.gauge) {
            const { base, over } = levels(look);
            fill(to.poly(wall(s, f, 0, base)), col(GAUGE, true));
            if (over > 0) fill(to.poly(wall(s, f, base, Math.min(1, base + over))), col("var(--warn-dot)", true));
          }
          // Seams closer than three pixels are only a grey, and the most of the work.
          const seam = 44.45 * 2;
          if (seam * k * rise.current >= 3) {
            c.strokeStyle = "rgb(0 0 0 / 0.35)";
            c.lineWidth = 1;
            c.beginPath();
            for (let z = seam; z < s.h; z += seam) {
              const [a, b] = wall(s, f, z / s.h, 1);
              const l = to.line(a!, b!);
              if (l) trace(l, false);
            }
            c.stroke();
          }
          if (mark) light(wall(s, f, Math.max(0, 1 - 4 / (s.h * k)), 1), look!, mark);
          stroke(p, clash ? bad : edge);
        }
        if (roof) {
          // The top: graphite, with the rack's light as a strip along its front edge, as on the
          // drawing; the top is the face always in sight. Trouble outlines it, 2 px.
          fill(roof, col("var(--panel)", true));
          if (lit) fill(roof, "rgb(255 255 255 / 0.09)");
          // Its long side first: along x for a front to the north or south.
          const top = strip(s, s.front, 3 / k);
          if (mark) light(s.front === "y0" || s.front === "y1" ? top : [top[1]!, top[2]!, top[3]!, top[0]!], look!, mark);
          const ring = !!look?.ring && !!mark && !clash;
          stroke(roof, look?.dashed ? col("var(--ink-3)", true) : clash ? bad : ring ? mark : edge, ring ? 2 : 1, look?.dashed ? [4, 3] : undefined);
        }
      } else {
        const ghost = seeThrough(i);
        const mix = (share: number) => (ghost ? `color-mix(in oklab, var(--ink) ${share}%, transparent)` : `color-mix(in oklab, var(--ink) ${share}%, var(--panel))`);
        for (const [f, p] of faces) {
          const end = f === "x0" || f === "x1";
          fill(p, col(ghost ? mix(end ? 18 : 12) : mix(end ? 14 : 9)));
          stroke(p, col(ghost ? mix(30) : "var(--line-2)"));
        }
        fill(roof, col(ghost ? mix(30) : "var(--block)"));
        if (lit && roof) fill(roof, col("var(--hover)"));
        stroke(roof, col(ghost ? mix(30) : "var(--line-2)"));
      }
      if (picked) stroke(roof, col("var(--page-accent)"), 2);
      if (!seeThrough(i)) found.push({ key: i.key, polys: all });
    }

    // The cable trays last: they hang over all of it, and what is under them shows through.
    if (rise.current >= 1) {
      for (const i of items) {
        if (i.obj?.kind !== "tray") continue;
        const f = footprint(posOf(i), i.size);
        const b: Block = { x0: f.x, y0: f.y, x1: f.x + f.w, y1: f.y + f.d, h: TRAY[1] };
        const thin = "color-mix(in oklab, var(--ink) 45%, transparent)";
        for (const side of ["x0", "y0", "x1", "y1"] as const) {
          const p = to.poly(wall(b, side, TRAY[0] / TRAY[1], 1));
          fill(p, col("color-mix(in oklab, var(--ink) 16%, transparent)"));
          stroke(p, col(thin));
        }
        // The rungs, a hand apart and never closer than 5 pixels.
        const long = f.w >= f.d;
        const gap = Math.max(300, 5 / k);
        c.strokeStyle = col(thin);
        c.lineWidth = 1;
        c.beginPath();
        for (let v = gap; v < (long ? f.w : f.d); v += gap) {
          const l = long ? to.line([f.x + v, f.y, TRAY[0]], [f.x + v, f.y + f.d, TRAY[0]]) : to.line([f.x, f.y + v, TRAY[0]], [f.x + f.w, f.y + v, TRAY[0]]);
          if (l) trace(l, false);
        }
        c.stroke();
      }
    }
    shapes.current = found;
  };
  // The newest draw, for what calls it later: a frame of a movement, a change of theme.
  const latest = useRef(draw);
  latest.current = draw;
  // Drawn with every change of what it shows, before the browser paints.
  useLayoutEffect(() => latest.current());

  // A movement: each frame of it draws the view on the way.
  const [gliding, setGliding] = useState(false);
  const run = useCallback((ms: number, at: (p: number) => void, done?: () => void) => {
    const t0 = performance.now();
    let id = requestAnimationFrame(function next(now) {
      const p = Math.min(1, Math.max(0, (now - t0) / ms));
      at(1 - (1 - p) ** 4);
      latest.current();
      if (p < 1) id = requestAnimationFrame(next);
      else done?.();
    });
    return () => cancelAnimationFrame(id);
  }, []);
  useEffect(() => (rise.current < 1 ? run(450, (e) => (rise.current = e)) : undefined), [run]);
  useLayoutEffect(() => {
    const from = wide.current;
    if (from === width) return;
    if (calm() || !from) {
      wide.current = width;
      latest.current();
      return;
    }
    setGliding(true);
    const stop = run(420, (e) => (wide.current = from + (width - from) * e), () => setGliding(false));
    return stop;
  }, [width, run]);

  // A change of theme is a change of every colour; the words wait for their font.
  const forget = palette.forget;
  useEffect(() => {
    const again = () => {
      forget();
      latest.current();
    };
    const mo = new MutationObserver(again);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    let on = true;
    document.fonts?.ready.then(() => on && again());
    return () => {
      on = false;
      mo.disconnect();
    };
  }, [forget]);

  // The wheel zooms the view, not the page: a listener that may prevent the page's scroll.
  useEffect(() => {
    const el = frame.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      setCam((c) => ({ ...c, zoom: Math.min(maxZoom, Math.max(0.3, c.zoom * wheelZoom(e))) }));
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [setCam, maxZoom]);

  // The racks' names: laid flat on a top, the perspective squeezed them to 5 or 6 px, so they
  // stand upright over the view instead, each at the middle of its rack's top as drawn. Which
  // ones there is room for changes with every step of a turn, so they are hidden while the view
  // turns, moves, zooms or glides, and come back where the racks have gone. A change of what
  // stands in the room (the live updates) keeps them: only the view's own movement hides them.
  const [still, setStill] = useState(false);
  const [tags, setTags] = useState<Tag[]>([]);
  const settle = useRef(0);
  useEffect(() => () => window.clearTimeout(settle.current), []);
  // Still is when nothing has moved the view for a moment (a wheel or a key gives no end); the
  // first time, once the racks have risen.
  const first = useRef(true);
  useLayoutEffect(() => {
    setStill(false);
    window.clearTimeout(settle.current);
    settle.current = window.setTimeout(() => setStill(true), first.current ? 480 : gliding ? 460 : 160);
    first.current = false;
  }, [cam, width, height, gliding]);
  useLayoutEffect(() => {
    if (!still) return;
    const { to } = lensNow();
    // The size of a tag on the screen: its name in letters of one width, and the number beside it.
    const sizeOf = (g: Tag) => ({ w: textWidth(g.name, g.rack ? 7 : 6.2) + (g.note ? textWidth(g.note, 6.2) + 5 : 0) + 12, h: 18 });
    // Racks and the units standing in the room (a unit with no label is named by its kind).
    const racks: Tag[] = [];
    const units: Tag[] = [];
    for (const s of solids) {
      const i = s.item;
      if (seeThrough(i)) continue;
      const p = to.poly(strip(s, s.front, Infinity));
      if (!p) continue;
      const r = bounds(p);
      // A top seen smaller than a few pixels is too far off for a name to belong to it.
      if (r.x1 - r.x0 < 10 || r.y1 - r.y0 < 4) continue;
      const look = i.rack ? looks.get(i.id) : undefined;
      const g: Tag = { key: i.key, x: (r.x0 + r.x1) / 2, y: (r.y0 + r.y1) / 2, name: nameOf(i, t), note: look?.note, tone: look?.noteTone, picked: selected.has(i.key), rack: !!i.rack };
      const { w, h } = sizeOf(g);
      // On the top only where that has room round the name: a top covered by it hid the rack's
      // light. Else under the top's near edge, on the side that faces the view the most.
      if (i.rack && (r.x1 - r.x0 < w + 14 || r.y1 - r.y0 < h + 14)) {
        const sides = (["y0", "x0", "x1", "y1"] as const)
          .filter((f) => (f === "y1" ? to.at.y > s.y1 : f === "y0" ? to.at.y < s.y0 : f === "x1" ? to.at.x > s.x1 : to.at.x < s.x0))
          .map((f) => to.poly(wall(s, f)))
          .filter((f): f is number[] => !!f)
          .map(bounds)
          .sort((a, b) => b.x1 - b.x0 - (a.x1 - a.x0));
        const face = sides[0];
        // Not where the row in front hides that side: there the name would read as that row's.
        if (face && face.y1 - face.y0 > h + 6) {
          const [x, y] = [(face.x0 + face.x1) / 2, (r.y1 + face.y0) / 2 + h / 2 + 4];
          if (drawnAt(x, y + h / 2) === i.key) [g.x, g.y] = [x, y];
        }
      }
      // Out of the frame, or under the toolbar or the legend, it is not there to be named.
      if (g.x + w / 2 < 0 || g.x - w / 2 > width || g.y + h / 2 < top || g.y - h / 2 > height - bottom) continue;
      (i.rack ? racks : units).push(g);
    }
    const kept: Tag[] = [];
    const taken: { l: number; r: number; t: number; b: number }[] = [];
    // put keeps a tag if nothing is where it would stand.
    const put = (g: Tag) => {
      const { w, h } = sizeOf(g);
      const a = { l: g.x - w / 2, r: g.x + w / 2, t: g.y - h / 2, b: g.y + h / 2 };
      if (taken.some((o) => a.l < o.r + 2 && a.r > o.l - 2 && a.t < o.b + 2 && a.b > o.t - 2)) return false;
      taken.push(a);
      kept.push(g);
      return true;
    };
    // What is picked keeps its name whatever is near it; then the nearer (lower on the screen).
    racks.sort((a, b) => +b.picked - +a.picked || b.y - a.y);
    const fit = racks.filter(put).length;
    if (fit < racks.length * 0.8) {
      // No room for the racks' names: every second one named said less than none. Each row is
      // named at its near end instead, and what is picked keeps its own.
      kept.length = 0;
      taken.length = 0;
      racks.filter((g) => g.picked).forEach(put);
      for (const row of rowsOf(items, posOf)) {
        const b = row.box;
        const h = Math.max(...solids.filter((s) => s.item.rack && s.x0 >= b.x && s.x1 <= b.x + b.w && s.y0 >= b.y && s.y1 <= b.y + b.d).map((s) => s.h), 0);
        const ends: Point3[] =
          row.across
            ? [
                [b.x - 350, b.y + b.d / 2, h],
                [b.x + b.w + 350, b.y + b.d / 2, h],
              ]
            : [
                [b.x + b.w / 2, b.y - 350, h],
                [b.x + b.w / 2, b.y + b.d + 350, h],
              ];
        const on = ends.map((e) => to.line(e, [e[0] + 1, e[1], e[2]])).filter((l): l is number[] => !!l);
        on.sort((a, b) => b[1]! - a[1]!);
        if (on[0]) put({ key: `row:${row.name}`, x: on[0][0]!, y: on[0][1]!, name: row.name, picked: false, rack: false, row: true });
      }
    }
    units.sort((a, b) => b.y - a.y).forEach(put);
    // Then the zones' names, on a spot of each zone's floor that is in sight, the nearest to its
    // middle: at the middle itself an aisle's name stood on the row in front and read as that
    // row's. One with no floor in sight has no name.
    for (const i of items) {
      if (i.obj?.kind !== "zone" || !i.obj.label) continue;
      const f = footprint(posOf(i), i.size);
      for (const share of [0.5, 0.4, 0.6, 0.3, 0.7, 0.2, 0.8, 0.1, 0.9]) {
        const x = f.w >= f.d ? f.x + f.w * share : f.x + f.w / 2;
        const y = f.w >= f.d ? f.y + f.d / 2 : f.y + f.d * share;
        const l = to.line([x, y, 0], [x + 1, y, 0]);
        if (!l) continue;
        const [sx, sy] = [l[0]!, l[1]!];
        if (drawnAt(sx, sy) || sx < 0 || sx > width || sy < top || sy > height - bottom) continue;
        if (put({ key: i.key, x: sx, y: sy, name: i.obj.label, picked: false, rack: false })) break;
      }
    }
    setTags(kept);
    // lensNow reads the view, whose every change makes still false first, and the room's size,
    // which another person may change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [still, solids, items, posOf, looks, selected, top, bottom, t, room.width_mm, room.depth_mm]);

  const noted = tags.some((g) => !!g.note);
  useEffect(() => {
    if (still) onNotes(noted);
  }, [still, noted, onNotes]);

  // at is what is drawn at a point of the page.
  const at = (e: { clientX: number; clientY: number }): string | null => {
    const r = frame.current!.getBoundingClientRect();
    return drawnAt(e.clientX - r.left, e.clientY - r.top);
  };
  const point = (key: string | null) => {
    if (hover.current === key) return;
    hover.current = key;
    const i = key ? items.find((i) => i.key === key) : undefined;
    frame.current!.style.cursor = key ? "pointer" : "grab";
    frame.current!.dataset.over = i ? nameOf(i, t) : "";
    onHover(key);
    latest.current();
  };

  const end = (e: React.PointerEvent) => {
    const g = drag.current;
    drag.current = null;
    if (!g || g.id !== e.pointerId) return;
    // A click: the rack it was on, or nothing.
    if (g.moved) return;
    if (e.button === 2) return onMenu(e.clientX, e.clientY, g.key);
    const was = twice.current;
    const again = was.key && e.timeStamp - was.t < 500 && Math.hypot(e.clientX - was.x, e.clientY - was.y) < 6;
    twice.current = { key: again ? null : g.key, t: e.timeStamp, x: e.clientX, y: e.clientY };
    if (again) return onOpen(was.key!);
    onPick(g.key);
  };

  return (
    <div
      ref={frame}
      data-drawing
      role="img"
      aria-label={t("plan.view.3d_label", { name: room.name })}
      className="absolute inset-0 touch-none overflow-hidden select-none"
      style={{ cursor: "grab" }}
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
        drag.current = { x: e.clientX, y: e.clientY, moved: false, pan: e.shiftKey || e.button === 2, id: e.pointerId, key: at(e) };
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
        if (!g) return point(e.pointerType === "touch" ? null : at(e));
        if (g.id !== e.pointerId) return;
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
      onPointerLeave={() => !drag.current && point(null)}
      onContextMenu={(e) => e.preventDefault()}
    >
      {palette.probes}
      <canvas ref={canvas} className="block size-full" />
      {still && (
        <div className="pointer-events-none absolute inset-0 [animation:fade-in_160ms]" aria-hidden="true">
          {tags.map((g) => (
            <span
              key={g.key}
              data-key={g.key}
              className={`absolute flex -translate-x-1/2 -translate-y-1/2 items-baseline gap-1 rounded-xs px-1.5 py-px leading-4 ${g.picked ? "bg-[var(--primary)] text-[var(--on-primary)]" : g.rack ? "lid bg-[var(--panel)]" : `bg-[var(--panel-2)] ${g.row ? "font-semibold text-ink" : "text-ink-2"}`}`}
              style={{ left: g.x, top: g.y }}
            >
              {/* A rack's name is an identifier, in mono; a unit's is words. */}
              <span className={`whitespace-nowrap ${g.rack ? "mono text-[11px] font-medium" : "text-[11px]"}`}>{g.name}</span>
              {/* What the paint counts (failed devices, kW, °C, the share used), as on the drawing. */}
              {g.note && <span className={`text-[10.5px] whitespace-nowrap ${g.picked ? "" : g.tone === "bad" ? "font-semibold text-bad" : g.tone === "warn" ? "font-semibold text-warn" : "text-ink-2"}`}>{g.note}</span>}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

const opposite: Record<Side, Side> = { y1: "y0", y0: "y1", x0: "x1", x1: "x0" };

// bounds is the upright box around a polygon.
function bounds(p: number[]) {
  let x0 = Infinity;
  let y0 = Infinity;
  let x1 = -Infinity;
  let y1 = -Infinity;
  for (let i = 0; i < p.length; i += 2) {
    x0 = Math.min(x0, p[i]!);
    x1 = Math.max(x1, p[i]!);
    y0 = Math.min(y0, p[i + 1]!);
    y1 = Math.max(y1, p[i + 1]!);
  }
  return { x0, y0, x1, y1 };
}

// seen is whether any of a polygon may be in the frame.
function seen(p: number[], w: number, h: number): boolean {
  const b = bounds(p);
  return b.x1 > 0 && b.x0 < w && b.y1 > 0 && b.y0 < h;
}
