// The plan in three dimensions, to look at: the floor with its tiles, the racks standing on it
// as graphite cabinets as tall as their units, lit as the plan lights them, and the room's
// walls, columns and units around them. Each face is one flat colour. Dragging turns it,
// Shift-dragging or two fingers move it, the wheel or fingers drawn apart zoom at where they are; a
// rack is picked by clicking it, as on the drawing. Nothing is edited here.
//
// With a graphics card it is lit (hall.ts): light from one side, shadows, the racks' frames and
// machines as solid things. Without one it is drawn here on a canvas, the geometry in lib/scene.ts,
// which needs no WebGL and is quick everywhere. Which thing is under the pointer, the names and
// the outline of what is picked come from that geometry either way. Made of elements with CSS 3D transforms, a hall of 320 racks was 900 surfaces for the browser
// to put together on every frame: 70 ms a frame without a graphics card, as on the jump hosts
// and remote desktops a server room is often looked at from, and half a second for a step of a
// zoom.
import { useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { besideGaps, gapsIn } from "../../lib/draw";
import { withInRow } from "../../lib/dims";
import { aimed, byPad, clamp, footprint, nearer, PINCH, share, SOFT, wheelZoom, type Pos } from "../../lib/floor";
import { backToFront, inside, lens, type Block, type Lens, type Point3 } from "../../lib/scene";
import { textWidth } from "../../lib/text";
import type { Item } from "../../lib/draft";
import { recall } from "../../lib/keep";
import { calm } from "../../lib/motion";
import { DIMS3D, drawLengths } from "./dims3d";
import { nameOf, rowsOf, wordPx } from "./Drawing";
import { floorPicture } from "./floorPicture";
import type { Hall, HallSlat, RGBA } from "./hall";
import { OFF_HALF, type Look, type Slat } from "./paint";
import { unitLine, type Unit } from "./plant";

// Cam is where the plan is seen from: turned about the vertical by yaw, tipped from looking
// straight down by pitch (degrees), zoomed, and moved by pan (pixels).
export type Cam = { yaw: number; pitch: number; zoom: number; panX: number; panY: number };
// Hand is what the view is told to do from outside: to zoom about its middle, to turn, and to show all of the room again.
// see is a view moved so that a thing of the room is in the middle of it, or of what foot leaves free of it, for who leads the
// view by themselves.
export type Hand = { zoom: (by: number) => void; turn: (yaw: number, pitch: number) => void; home: () => void; see: (key: string, c: Cam, foot?: number) => Cam };
// Where is where the top of a thing of the room is drawn in the frame, or null where it is not.
export type Where = (key: string) => { x: number; y: number } | null;
export const camHome: Cam = { yaw: -30, pitch: 47, zoom: 1, panX: 0, panY: 0 };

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

type Tag = { key: string; x: number; y: number; name: string; note?: string; tone?: string; plate?: string; picked: boolean; rack: boolean; row?: boolean };

// timesOf is how many times as large the name of something is drawn: that of a rack no larger than its place in the row.
const timesOf = (letters: number, g: Tag) => (g.rack ? Math.min(letters, 1.4) : letters);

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

export function Plan3D({
  room,
  items,
  posOf,
  looks,
  slats,
  spot,
  selected,
  clashes,
  width,
  height,
  left,
  top,
  bottom,
  maxZoom,
  cam,
  setCam,
  hand,
  onPick,
  onHover,
  onOpen,
  onMenu,
  onNotes,
  plant,
  sought,
  letters = 1,
  dims = false,
  named = true,
  shownAt = 1,
  onDrawn,
}: {
  // named is whether the names of the things stand over the view once it is still.
  named?: boolean;
  // shownAt is how many times as large the page shows it as it is laid out, as the screen on the wall does.
  shownAt?: number;
  // onDrawn is told after each drawing where things are in it, for what somebody else has stand over them.
  onDrawn?: (where: Where) => void;
  // letters is how many times as large the names in it are as on a page.
  letters?: number;
  // dims is whether the lengths are written on the ground beside the two walls nearest to the eye.
  dims?: boolean;
  room: S["Room"];
  items: Item[];
  posOf: (i: Item) => Pos;
  looks: Map<number, Look>;
  // slats are the devices of each rack on its two faces, to be drawn where they stand.
  slats?: Map<number, { front: Slat[]; rear: Slat[] }>;
  // spot is the entry of the legend that is pointed at: the racks it does not count step back.
  spot: string | null;
  selected: Set<string>;
  clashes: ReadonlyMap<string, readonly string[]>;
  width: number;
  height: number;
  // left is what a legend at the left of the view takes of it.
  left: number;
  // What the toolbar above and the legend, strip or a phone's panel below take of the frame: the
  // room is shown in what is left between them.
  top: number;
  bottom: number;
  // How far in the view may zoom (as a share of the fitted room).
  maxZoom: number;
  cam: Cam;
  setCam: (f: (c: Cam) => Cam) => void;
  // hand is given what the keys and the buttons beside the view do to it.
  hand: RefObject<Hand | null>;
  // onPick is a press on a thing, or on nothing; with more it is one with Shift or Ctrl, that picks it
  // along with the others.
  onPick: (key: string | null, more: boolean) => void;
  // onHover says what the pointer is on now.
  onHover: (key: string | null) => void;
  // onOpen is a second press on the same thing.
  onOpen: (key: string) => void;
  // onMenu is a press of the right button that moved nothing, at a point of the window.
  onMenu: (x: number, y: number, key: string | null) => void;
  // onNotes says whether any rack's number is over the view, once it has come to rest.
  onNotes: (shown: boolean) => void;
  // plant is the UPSes and cooling units that room objects stand for, by the objects' ids: what
  // each says stands beside its name.
  plant?: ReadonlyMap<number, Unit>;
  // sought is a rack that was asked for by name, n counting up each time: the view goes there, near
  // enough to read the names round it.
  sought?: { key: string; n: number } | null;
}) {
  const { t, locale } = useT();
  const frame = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  // The hall with light on it, on a canvas of its own under the other, where there is a graphics
  // card for it. Its code comes only when a room is looked at this way.
  const lit = useRef<HTMLCanvasElement>(null);
  const hall = useRef<Hall | null>(null);
  // Whether what it shows has changed since it was built, and which way the words on its floor
  // are turned.
  const stale = useRef(true);
  const flipped = useRef(false);
  const palette = usePalette();
  // A press: where it was, whether it has moved (a drag) and what it was on (a click picks that).
  const drag = useRef<{ x: number; y: number; moved: boolean; pan: boolean; id: number; key: string | null } | null>(null);
  // The thing of the press before, as the first of two opens the panel and the room glides aside:
  // the second one is of the same thing, whatever lies under the pointer by then.
  const twice = useRef<{ key: string | null; t: number; x: number; y: number }>({ key: null, t: 0, x: 0, y: 0 });
  // Fingers on the view: two of them hold the point of the room that was between them, move it with
  // them and zoom by how far they are apart.
  const touches = useRef(new Map<number, { x: number; y: number }>());
  const pinch = useRef<{ far: number; zoom: number; on: Point3 | null } | null>(null);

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
  const shapes = useRef<{ key: string; polys: number[][] }[] | null>([]);

  // drawnAt is what is drawn at a point of the frame: the last drawn of what covers it.
  const drawnAt = (x: number, y: number): string | null => {
    // The lit hall does not need them to be drawn, so they are worked out when they are asked for.
    const to = shapes.current ? null : lensNow().to;
    const all = (shapes.current ??= backToFront(solids, to!.at).flatMap((n) => {
      const s = solids[n]!;
      return seeThrough(s.item) ? [] : [{ key: s.item.key, polys: sidesOf(s, to!) }];
    }));
    for (let n = all.length - 1; n >= 0; n--) {
      const s = all[n]!;
      if (s.polys.some((p) => inside(p, x, y))) return s.key;
    }
    return null;
  };

  // lensNow is the lens for the view as it is now. The room's diagonal fills most of the view
  // whichever way it is turned; its middle is a little below the frame's, as the racks rise above
  // the floor.
  const lensNow = (cam_ = cam, w = wide.current) => {
    const tall = Math.max(120, height - top - bottom);
    const [W, D] = [room.width_mm, room.depth_mm];
    const eye = Math.max(w, height) * 2.4;
    // How big the room is drawn, and where: as it fills what is free when it is first seen. The
    // same then for every turn of it, or it would grow and shrink while it is turned.
    const home = (k: number) => {
      const l = lens({ W, D, k, yaw: camHome.yaw, pitch: camHome.pitch, cx: 0, cy: 0, ox: 0, oy: 0, eye });
      // The lengths lie at the left and the foot of it then. Their room is kept also without them, or
      // the view would jump as they are switched.
      const out = letters === 1 ? DIMS3D / k : 0;
      return bounds([
        ...[0, 2100].flatMap((z) => l.poly([[0, 0, z], [W, 0, z], [W, D, z], [0, D, z]]) ?? []),
        ...(l.poly([[-out, 0, 0], [W, 0, 0], [W, D + out, 0], [-out, D, 0]]) ?? []),
      ]);
    };
    const fill = (b: ReturnType<typeof bounds>) => Math.min((w - left - 56) / (b.x1 - b.x0), (tall - 20) / (b.y1 - b.y0));
    // Twice, as what is nearer grows more than the rest.
    let k1 = 100 / Math.hypot(W, D);
    for (let n = 0; n < 2; n++) k1 *= fill(home(k1));
    const b = home(k1);
    const k = k1 * cam_.zoom;
    const of = {
      W,
      D,
      k,
      yaw: cam_.yaw,
      pitch: cam_.pitch,
      cx: left + (w - left) / 2 + cam_.panX - ((b.x0 + b.x1) / 2) * cam_.zoom,
      cy: top + tall / 2 + cam_.panY - ((b.y0 + b.y1) / 2) * cam_.zoom,
      ox: w / 2,
      oy: height / 2,
      eye,
    };
    return { k, of, to: lens(of) };
  };

  // onto is the view moved so that a point of the room is drawn at a point of the frame. Moving it
  // changes nothing about how much larger what is there is drawn, so once is enough.
  const onto = (c: Cam, on: Point3, x: number, y: number, w = wide.current): Cam => {
    const at = lensNow(c, w).to.spot(on);
    return at ? { ...c, panX: c.panX + (x - at.x) / at.by, panY: c.panY + (y - at.y) / at.by } : c;
  };
  // pointAt is the point of the room that is drawn at a point of the frame: on the top of what
  // stands there, or on the floor.
  const pointAt = (x: number, y: number): Point3 | null => {
    const key = drawnAt(x, y);
    return lensNow().to.under(x, y, (key && solids.find((s) => s.item.key === key)?.h) || 0);
  };

  // rgba is a colour as four numbers, which the graphics card is given: the browser is asked for
  // it, as the app's colours are written in more ways than one would want to read here.
  const asked = useRef(new Map<string, RGBA>());
  const rgba = (css: string, rack = false): RGBA => {
    const id = palette.get(css, rack);
    let v = asked.current.get(id);
    if (!v) {
      const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true })!;
      c.fillStyle = id;
      c.fillRect(0, 0, 1, 1);
      const d = c.getImageData(0, 0, 1, 1).data;
      v = [d[0]!, d[1]!, d[2]!, d[3]! / 255];
      asked.current.set(id, v);
    }
    return v;
  };

  // What is written on the floor, if anything: words are turned to whoever reads them.
  const worded = (i: Item) => (i.obj?.kind === "label" || i.obj?.label ? nameOf(i, t) : "");
  const floorNow = () => floorPicture({ room, items, posOf, looks, flipped: flipped.current, colour: palette.get, font: getComputedStyle(frame.current!).fontFamily, word: worded });

  // build gives the lit hall what stands in the room and what is on its floor.
  const build = (h: Hall) => {
    const [W, D] = [room.width_mm, room.depth_mm];
    const doors = items.filter((i) => i.obj?.kind === "door").map((i) => ({ box: footprint(posOf(i), i.size), rotation: posOf(i).rotation }));
    const slat = (d: Slat): HallSlat => ({ lo: d.lo, hi: d.hi, x: d.x, w: d.w, behind: d.behind, colour: rgba(d.css, true) });
    h.build({
      W,
      D,
      dark: document.documentElement.dataset.theme === "dark",
      floor: rgba("var(--floor)"),
      mass: rgba("var(--mass)"),
      plan: floorNow(),
      racks: solids
        .filter((s) => s.item.rack)
        .map((s) => {
          const look = looks.get(s.item.id);
          const on = slats?.get(s.item.id);
          return {
            x0: s.x0,
            y0: s.y0,
            x1: s.x1,
            y1: s.y1,
            h: s.h,
            front: s.front,
            light: look?.mark ? rgba(look.mark, true) : null,
            dashes: !!look?.dashes,
            half: look?.half ? rgba(OFF_HALF, true) : null,
            ring: !!look?.ring,
            ghost: !!look?.dashed,
            slats: { front: (on?.front ?? []).map(slat), rear: (on?.rear ?? []).map(slat) },
          };
        }),
      things: solids
        .filter((s) => s.item.obj)
        .flatMap((s) => {
          const all = { x: s.x0, y: s.y0, w: s.x1 - s.x0, d: s.y1 - s.y0 };
          // A wall inside the room is open where a door is in it, as the room's own are.
          const parts = s.item.obj!.kind === "wall" ? besideGaps(all, gapsIn(all, doors)) : [all];
          return parts.map((p) => ({ kind: s.item.obj!.kind, x0: p.x, y0: p.y, z0: 0, x1: p.x + p.w, y1: p.y + p.d, z1: s.h, front: s.front, clear: seeThrough(s.item) }));
        }),
      trays: items
        .filter((i) => i.obj?.kind === "tray")
        .map((i) => {
          const f = footprint(posOf(i), i.size);
          return { x0: f.x, y0: f.y, x1: f.x + f.w, y1: f.y + f.d, z0: TRAY[0], z1: TRAY[1] };
        }),
      openings: items
        .filter((i) => i.obj?.kind === "door")
        .map((i) => {
          const f = footprint(posOf(i), i.size);
          return doorIn({ x0: f.x, y0: f.y, x1: f.x + f.w, y1: f.y + f.d }, fronts[posOf(i).rotation] ?? "y1", W, D);
        })
        .filter((o) => o !== null),
    });
  };

  // What the hall is shaded for now.
  const shaded = useRef<string | null>(null);

  // glow draws the view with its light, and over it the outlines of what is picked, pointed at or
  // in another's way.
  const glow = (h: Hall) => {
    const { of, to } = lensNow();
    const yaw = ((cam.yaw % 360) + 360) % 360;
    const flip = yaw > 90 && yaw < 270;
    const turned = flip !== flipped.current;
    flipped.current = flip;
    if (stale.current) {
      build(h);
      stale.current = false;
      shaded.current = null;
    } else if (turned && items.some((i) => worded(i))) h.lay(floorNow());
    // The racks that a pointed line of the legend does not mean: only their colours change. Built
    // again for each line passed, a hall of a hundred racks held the pointer up.
    if (shaded.current !== spot) {
      h.shade(solids.filter((s) => s.item.rack).map((s) => spot !== null && looks.get(s.item.id)?.key !== spot));
      shaded.current = spot;
    }
    const dpr = Math.min(2, (window.devicePixelRatio || 1) * shownAt);
    h.draw({ ...of, width, height, dpr, rise: rise.current });
    shapes.current = null;
    const el = canvas.current!;
    const c = el.getContext("2d")!;
    const [pw, ph] = [Math.round(width * dpr), Math.round(height * dpr)];
    if (el.width !== pw || el.height !== ph) [el.width, el.height] = [pw, ph];
    c.setTransform(dpr, 0, 0, dpr, 0, 0);
    c.clearRect(0, 0, width, height);
    c.lineJoin = "round";
    for (const s of solids) {
      const key = s.item.key;
      const [picked, over, clash] = [selected.has(key), hover.current === key, clashes.has(key)];
      if (!picked && !over && !clash) continue;
      // On a rack, dark in either theme, the ice is the light one.
      c.strokeStyle = clash ? palette.get("var(--bad-dot)", true) : s.item.rack ? palette.get("var(--accent)", true) : palette.get("var(--page-accent)");
      c.lineWidth = picked ? 2.5 : 1.5;
      c.beginPath();
      for (const p of sidesOf(s, to)) {
        c.moveTo(p[0]!, p[1]!);
        for (let i = 2; i < p.length; i += 2) c.lineTo(p[i]!, p[i + 1]!);
        c.closePath();
      }
      c.stroke();
    }
    lengths(c, of.k, to);
  };

  // lengths writes how long the room is and where its racks stand, once they stand.
  const lengths = (c: CanvasRenderingContext2D, k: number, to: Lens) => {
    if (!dims || rise.current < 1) return;
    const at = (of: (i: Item) => boolean) => solids.filter((s) => of(s.item)).map((s) => ({ x: s.x0, y: s.y0, w: s.x1 - s.x0, d: s.y1 - s.y0 }));
    const boxes = withInRow(at((i) => !!i.rack), at((i) => i.obj?.kind === "cooling"));
    drawLengths(c, { W: room.width_mm, D: room.depth_mm }, { k, to, boxes, font: `11px ${getComputedStyle(frame.current!).getPropertyValue("--font-mono")}`, colour: palette.get });
  };

  // draw draws the view as it is now.
  const draw = () => {
    if (!width || !height) return;
    if (hall.current) return glow(hall.current);
    const el = canvas.current;
    const c = el?.getContext("2d");
    if (!el || !c || !width || !height) return;
    const col = palette.get;
    // As sharp as the screen, up to twice: a phone's three times as many pixels cost more than
    // they show.
    const dpr = Math.min(2, (window.devicePixelRatio || 1) * shownAt);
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

    // plates draws the devices of a rack on one of its faces, those of one colour as one shape, and
    // says whether it did: where a unit is hardly half a pixel there is nothing to tell apart.
    const plates = (s: Solid, f: Side, list: Slat[] | undefined, strength: number): boolean => {
      const u = 44.45 * k * rise.current;
      if (u < 0.6 || !list) return false;
      // A hairline between two devices, and the rails at the sides.
      const gap = Math.min(0.35, 1 / u) * (44.45 / s.h);
      const RAIL = 0.07;
      const full = c.globalAlpha;
      const of = new Map<string, number[][]>();
      for (const d of list) {
        const [a, b, e, g] = wall(s, f, d.lo, Math.max(d.lo + gap, d.hi - gap));
        const x0 = RAIL + d.x * (1 - 2 * RAIL);
        const x1 = RAIL + (d.x + d.w) * (1 - 2 * RAIL) - (d.w < 1 ? 0.015 : 0);
        const at = (p: Point3, q: Point3, share: number): Point3 => [p[0] + (q[0] - p[0]) * share, p[1] + (q[1] - p[1]) * share, p[2]];
        const poly = to.poly([at(a!, b!, x0), at(a!, b!, x1), at(g!, e!, x1), at(g!, e!, x0)]);
        if (!poly) continue;
        const key = `${d.behind ? "b" : "f"}${d.css}`;
        of.set(key, [...(of.get(key) ?? []), poly]);
      }
      for (const [key, polys] of of) {
        c.globalAlpha = full * strength * (key[0] === "b" ? 0.45 : 1);
        c.fillStyle = col(key.slice(1), true);
        c.beginPath();
        for (const p of polys) trace(p);
        c.fill();
      }
      c.globalAlpha = full;
      return true;
    };

    // What stands, the far ones first, each with the sides that face the eye.
    const edge = "rgb(0 0 0 / 0.55)";
    const found: { key: string; polys: number[][] }[] = [];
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
      c.globalAlpha = spot !== null && i.rack && looks.get(i.id)?.key !== spot ? 0.22 : 1;

      if (i.rack) {
        const look = looks.get(i.id);
        const clash = clashes.has(i.key);
        const mark = look?.mark ? col(look.mark, true) : null;
        const bad = col("var(--bad-dot)", true);
        for (const [f, p] of faces) {
          if (f !== s.front) {
            fill(p, f === opposite[s.front] ? "#151515" : "#1b1b1b");
            // From behind: the devices there, quieter, as it is their back one sees.
            if (f === opposite[s.front]) plates(s, f, slats?.get(i.id)?.rear, 0.75);
            stroke(p, clash ? bad : edge);
            continue;
          }
          // The front, under the light as a band across its head: the devices where they stand, each
          // in its colour, as on the wall of the front page.
          fill(p, col("var(--bay)", true));
          if (plates(s, f, slats?.get(i.id)?.front, 1)) {
            if (mark) light(wall(s, f, Math.max(0, 1 - 4 / (s.h * k)), 1), look!, mark);
            stroke(p, clash ? bad : edge);
            continue;
          }
          // Too far off for that, or before the devices have come: a seam every two units, as the
          // plates of a filled rack.
          fill(p, col("var(--face)", true));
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
      if (picked) stroke(roof, i.rack ? col("var(--accent)", true) : col("var(--page-accent)"), 2);
      if (!seeThrough(i)) found.push({ key: i.key, polys: all });
    }
    c.globalAlpha = 1;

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
    lengths(c, k, to);
    shapes.current = found;
  };
  // The newest draw, for what calls it later: a frame of a movement, a change of theme.
  const latest = useRef(draw);
  latest.current = draw;
  // Drawn with every change of what it shows, before the browser paints.
  useLayoutEffect(() => {
    stale.current = true;
  }, [room, items, posOf, looks, slats, solids]);
  useLayoutEffect(() => latest.current());

  useEffect(() => {
    let gone = false;
    void import("./hall")
      .then(({ openHall }) => {
        if (gone || !lit.current) return;
        // Without a graphics card only when it was asked for, as the tests do.
        hall.current = openHall(lit.current, recall("hall") === "lit");
        stale.current = true;
        if (hall.current) frame.current!.dataset.lit = "";
        latest.current();
      })
      // A page that stayed open over an update no longer finds the code: the plain drawing stays.
      .catch(() => {});
    return () => {
      gone = true;
      hall.current?.dispose();
      hall.current = null;
    };
  }, []);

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
      asked.current.clear();
      stale.current = true;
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

  // The wheel zooms the view, not the page: a listener that may prevent the page's scroll. What is
  // under the pointer stays there, for as long as the pointer does. Two fingers on a trackpad move
  // the view, as they move the drawing.
  const pad = useRef(false);
  const aim = useRef<{ x: number; y: number; on: Point3 | null; t: number } | null>(null);
  const wheel = useRef((_: WheelEvent) => {});
  wheel.current = (e) => {
    e.preventDefault();
    pad.current = byPad(e as WheelEvent & { wheelDeltaY?: number }, pad.current);
    if (pad.current && !e.ctrlKey) {
      land();
      return setCam((c) => ({ ...c, panX: c.panX - e.deltaX, panY: c.panY - e.deltaY }));
    }
    const r = frame.current!.getBoundingClientRect();
    const [x, y] = [e.clientX - r.left, e.clientY - r.top];
    const was = aim.current;
    const on = was && was.x === x && was.y === y && e.timeStamp - was.t < 400 ? was.on : pointAt(x, y);
    aim.current = { x, y, on, t: e.timeStamp };
    chase({ zoom: wheelZoom(e), about: on ? { on, x, y } : null, soft: e.ctrlKey ? PINCH : SOFT });
  };
  useEffect(() => {
    const el = frame.current;
    if (!el) return;
    const on = (e: WheelEvent) => wheel.current(e);
    el.addEventListener("wheel", on, { passive: false });
    return () => el.removeEventListener("wheel", on);
  }, []);

  // The view goes by itself to a rack that was asked for, and to one that is picked where it is not
  // to be seen: out of the frame, or where the side panel comes up over it.
  const camNow = useRef(cam);
  camNow.current = cam;
  const flight = useRef(0);
  const goal = useRef<Cam | null>(null);
  // land ends such a flight where it is: a hand on the view has the last word.
  const land = () => {
    cancelAnimationFrame(flight.current);
    goal.current = null;
    after.current = null;
  };
  // What the view is after: a size, with the point of the room that stays where it is, and how it is turned. It gets there
  // by a share of what is left in every frame, as the drawing does (lib/floor.ts).
  const after = useRef<{ zoom?: number; yaw?: number; pitch?: number; about?: { on: Point3; x: number; y: number } | null; soft: number } | null>(null);
  const arrive = useRef(() => {});
  // chase asks for more of it: by how much bigger, about what (null: as it is, left out: the middle), and turned by how much.
  const chase = (more: { zoom?: number; about?: { on: Point3; x: number; y: number } | null; yaw?: number; pitch?: number; soft?: number }) => {
    const [c, was] = [camNow.current, after.current];
    const next = { ...was, soft: more.soft ?? SOFT };
    if (more.zoom) [next.zoom, next.about] = [aimed(c.zoom, was?.zoom, more.zoom, 0.3, maxZoom), more.about];
    if (more.yaw || more.pitch) [next.yaw, next.pitch] = [(was?.yaw ?? c.yaw) + (more.yaw ?? 0), clamp((was?.pitch ?? c.pitch) + (more.pitch ?? 0), 0, 72)];
    // One frame of it, ms after the last; without one there is nothing in between.
    const go = (ms?: number) => {
      const [at, to] = [camNow.current, after.current!];
      let now = { ...at };
      const part = ms === undefined ? 1 : share(ms, to.soft);
      const turn = (a: number, b: number | undefined) => (b === undefined ? a : Math.abs(b - a) < 0.05 ? b : a + (b - a) * part);
      [now.yaw, now.pitch] = [turn(at.yaw, to.yaw), turn(at.pitch, to.pitch)];
      if (to.zoom !== undefined) {
        now.zoom = ms === undefined ? to.zoom : nearer(at.zoom, to.zoom, ms, to.soft);
        // About the middle what it was moved by grows with the rest.
        if (to.about === undefined) [now.panX, now.panY] = [(at.panX * now.zoom) / at.zoom, (at.panY * now.zoom) / at.zoom];
        else if (to.about) now = onto(now, to.about.on, to.about.x, to.about.y);
      }
      camNow.current = now;
      setCam(() => now);
      return now.zoom === (to.zoom ?? now.zoom) && now.yaw === (to.yaw ?? now.yaw) && now.pitch === (to.pitch ?? now.pitch);
    };
    after.current = next;
    arrive.current = () => void go();
    if (calm()) {
      go();
      return land();
    }
    if (was) return;
    cancelAnimationFrame(flight.current);
    goal.current = null;
    let last = performance.now();
    const step = (now: number) => {
      if (!after.current) return;
      const there = go(Math.max(1, now - last));
      last = now;
      if (there) after.current = null;
      else flight.current = requestAnimationFrame(step);
    };
    flight.current = requestAnimationFrame(step);
  };
  // middle is a view moved so that a thing is in the middle of what is free of the frame.
  const middle = (key: string, c: Cam, foot = 0): Cam => {
    const s = solids.find((x) => x.item.key === key);
    return s ? onto({ ...c, panX: 0, panY: 0 }, [(s.x0 + s.x1) / 2, (s.y0 + s.y1) / 2, s.h / 2], (left + width) / 2, (top + height - bottom - foot) / 2, width) : c;
  };
  useImperativeHandle(hand, () => ({ zoom: (by) => chase({ zoom: by }), see: middle, turn: (yaw, pitch) => chase({ yaw, pitch }), home: () => fly({ ...camHome, yaw: camHome.yaw + 360 * Math.round((camNow.current.yaw - camHome.yaw) / 360) }, camHome) }));
  // The view that a flight ends in; one that is left in the middle of it is there when it is opened again.
  const ends = useRef<Cam>(cam);
  const setLast = useRef(setCam);
  setLast.current = setCam;
  useEffect(
    () => () => {
      cancelAnimationFrame(flight.current);
      if (goal.current) setLast.current(() => ends.current);
      if (after.current) arrive.current();
    },
    [],
  );
  const fly = (to: Cam, end = to) => {
    land();
    if (calm()) return setCam(() => end);
    [goal.current, ends.current] = [to, end];
    const from = camNow.current;
    const t0 = performance.now();
    const step = (now: number) => {
      const p = Math.min(1, Math.max(0, (now - t0) / 420));
      const e = 1 - (1 - p) ** 4;
      const at = (k: keyof Cam) => from[k] + (to[k] - from[k]) * e;
      setCam(() => (p < 1 ? { yaw: at("yaw"), pitch: at("pitch"), zoom: at("zoom"), panX: at("panX"), panY: at("panY") } : end));
      if (p < 1) flight.current = requestAnimationFrame(step);
      else goal.current = null;
    };
    flight.current = requestAnimationFrame(step);
  };
  // sight is the view that shows a rack, or null where it is seen as it is. near also brings it close
  // enough to read the names round it.
  const sight = (key: string, near: boolean): Cam | null => {
    const s = solids.find((x) => x.item.key === key);
    if (!s) return null;
    const c = goal.current ?? camNow.current;
    const { k, to } = lensNow(c, width);
    const p = to.poly(strip(s, s.front, Infinity));
    const b = p && bounds(p);
    const foot = height - bottom;
    const small = near && (!b || b.x1 - b.x0 < 34);
    if (!small && b && b.x0 > left + 8 && b.x1 < width - 8 && b.y0 > top + 8 && b.y1 < foot - 8) return null;
    // As near as the drawing is when it is opened at a rack: some nine metres across.
    const close = Math.min((width - left) / 9000, (foot - top) / 7000) / (k / c.zoom);
    const zoom = small ? Math.min(maxZoom, Math.max(c.zoom, close)) : c.zoom;
    return onto({ ...c, zoom, panX: 0, panY: 0 }, [(s.x0 + s.x1) / 2, (s.y0 + s.y1) / 2, s.h], (left + width) / 2, (top + foot) / 2, width);
  };
  const one = selected.size === 1 ? [...selected][0]! : null;
  // What was asked for before the view opened has been gone to. Opened on a rack that is picked, the
  // view goes there too, unless it stands where a hand has left it.
  const reached = useRef(sought?.n ?? 0);
  const opening = useRef(cam === camHome);
  const nearing = useRef(false);
  useEffect(() => {
    const opened = opening.current;
    opening.current = false;
    if (!one) return;
    // And until it is there also while the panel opens beside it.
    const near = opened || (!!sought && sought.key === one && sought.n !== reached.current) || (nearing.current && goal.current !== null);
    if (sought?.key === one) reached.current = sought.n;
    nearing.current = near;
    const to = sight(one, near);
    if (to) fly(to);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- by what is picked and the room there is for it, not by where the view is moved
  }, [one, sought, width, height, top, bottom, left]);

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
    const sizeOf = (g: Tag) => ({ w: timesOf(letters, g) * (textWidth(g.name, g.rack ? 6.7 : 6.2) + (g.note ? textWidth(g.note, 6.2) + 5 : 0) + (g.rack ? 8 : 12)), h: timesOf(letters, g) * (g.rack ? 16 : 18) });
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
      // A UPS or a cooling unit that stands for a device has the short reading of it beside its
      // name, in the colour of a warning or worse, as a rack has its number.
      const unit = i.obj && plant?.get(i.obj.id);
      const reading = unit ? unitLine(t, locale, unit) : undefined;
      const note = look?.note ?? (reading?.short || undefined);
      const tone = look?.noteTone ?? (reading?.level === "critical" ? "bad" : reading?.level === "warning" ? "warn" : undefined);
      const g: Tag = { key: i.key, x: (r.x0 + r.x1) / 2, y: (r.y0 + r.y1) / 2, name: nameOf(i, t), note, tone, plate: look?.ring && look.mark ? look.mark : undefined, picked: selected.has(i.key), rack: !!i.rack };
      const { w, h } = sizeOf(g);
      // Out of the frame, or under the toolbar or the legend, it is not there to be named.
      if (g.x - w / 2 < left - 12 && g.y > top) continue;
      if (g.x + w / 2 < 0 || g.x - w / 2 > width || g.y + h / 2 < top || g.y - h / 2 > height - bottom) continue;
      (i.rack ? racks : units).push(g);
    }
    const kept: Tag[] = [];
    const taken: { l: number; r: number; t: number; b: number }[] = [];
    // put keeps a tag if nothing is where it would stand.
    const put = (g: Tag) => {
      const { w, h } = sizeOf(g);
      const a = { l: g.x - w / 2, r: g.x + w / 2, t: g.y - h / 2, b: g.y + h / 2 };
      if (taken.some((o) => a.l < o.r + 1 && a.r > o.l - 1 && a.t < o.b + 1 && a.b > o.t - 1)) return false;
      taken.push(a);
      kept.push(g);
      return true;
    };
    // What is picked keeps its name whatever is near it; then the nearer (lower on the screen).
    racks.sort((a, b) => +b.picked - +a.picked || b.y - a.y);
    const all = (share: number) => {
      kept.length = 0;
      taken.length = 0;
      return racks.filter(put).length >= racks.length * share;
    };
    // With their numbers where there is room for every one, or else by their names alone.
    if (!all(1) && (racks.forEach((g) => (g.note = undefined)), !all(0.8))) {
      // No room for the racks' names: every second one named said less than none. Each row is
      // named at its near end instead, and what is picked keeps its own.
      kept.length = 0;
      taken.length = 0;
      racks.filter((g) => g.picked).forEach(put);
      // On a screen on the wall nobody points at a rack to have its name: those with something wrong have theirs, as far as they
      // go in, and the rows after them.
      if (letters > 1) racks.filter((g) => g.plate).forEach(put);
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
        const [near, far] = ends.sort((a, b) => (to.spot(b)?.y ?? Infinity) - (to.spot(a)?.y ?? Infinity)) as [Point3, Point3];
        // Zoomed in, that end is out of the frame and nothing on it had a name: it stands then at the
        // end of what is seen of the row.
        const steps = Math.max(1, Math.round(Math.hypot(far[0] - near[0], far[1] - near[1]) / 300));
        for (let n = 0; n <= steps; n++) {
          const at = to.spot([near[0] + ((far[0] - near[0]) * n) / steps, near[1] + ((far[1] - near[1]) * n) / steps, h]);
          const g: Tag = { key: `row:${row.name}`, x: at?.x ?? 0, y: at?.y ?? 0, name: row.name, picked: false, rack: false, row: true };
          const { w, h: tall } = sizeOf(g);
          if (at && g.x - w / 2 >= left + 4 && g.x + w / 2 <= width - 4 && g.y - tall / 2 >= top && g.y + tall / 2 <= height - bottom && put(g)) break;
        }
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
  }, [still, solids, items, posOf, looks, selected, left, top, bottom, t, locale, plant, room.width_mm, room.depth_mm, letters]);

  // What stands over the view by somebody else's hand goes along with every drawing of it.
  useLayoutEffect(() => {
    if (!onDrawn || !width || !height) return;
    const { to } = lensNow();
    onDrawn((key) => {
      const s = solids.find((x) => x.item.key === key);
      const p = s && to.spot([(s.x0 + s.x1) / 2, (s.y0 + s.y1) / 2, s.h]);
      return p ? { x: p.x, y: p.y } : null;
    });
  });

  // Only a rack's number is what the legend's line about numbers speaks of.
  const noted = tags.some((g) => g.rack && !!g.note);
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

  // between is the middle of the two fingers in the frame, and how far they are apart.
  const between = () => {
    const [a, b] = [...touches.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
    const r = frame.current!.getBoundingClientRect();
    return { far: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2 - r.left, y: (a.y + b.y) / 2 - r.top };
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
    const more = e.shiftKey || e.ctrlKey || e.metaKey;
    if (again && !more) return onOpen(was.key!);
    onPick(g.key, more);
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
        land();
        touches.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (touches.current.size === 2) {
          // A second finger: the turn stops, and the two take hold of the room.
          const { far, x, y } = between();
          pinch.current = { far, zoom: cam.zoom, on: pointAt(x, y) };
          drag.current = null;
          return;
        }
        drag.current = { x: e.clientX, y: e.clientY, moved: false, pan: e.shiftKey || e.button === 2, id: e.pointerId, key: at(e) };
        (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        if (touches.current.has(e.pointerId)) touches.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
        const held = pinch.current;
        if (held && touches.current.size === 2) {
          const { far, x, y } = between();
          const zoom = clamp((held.zoom * far) / Math.max(1, held.far), 0.3, maxZoom);
          setCam((c) => (held.on ? onto({ ...c, zoom }, held.on, x, y) : { ...c, zoom }));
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
      <canvas ref={lit} className="absolute inset-0 size-full" />
      <canvas ref={canvas} data-plain="" className="absolute inset-0 size-full" />
      {still && named && (
        <div className="pointer-events-none absolute inset-0 [animation:fade-in_160ms]" aria-hidden="true">
          {tags.map((g) => (
            <span
              key={g.key}
              data-key={g.key}
              // A rack's is the plate it has on the drawing: filled with its trouble, or dark.
              // The one picked is the lightest of them in either theme, as they all stand on black.
              // The others hide what is under them as well: on a wash of the page's grey the name of a
              // row was dark on the black of its racks in light.
              className={`absolute flex -translate-x-1/2 -translate-y-1/2 items-baseline gap-1 rounded-xs leading-4 ${
                g.rack ? "cabinet px-1" : "px-1.5 py-px"
              } ${g.picked && !g.rack ? "bg-[var(--primary)] text-[var(--on-primary)]" : g.rack ? "bg-[var(--bay)] text-ink" : `bg-[var(--block)] ${g.row ? "font-semibold text-ink" : "text-ink-2"}`}`}
              style={{ left: g.x, top: g.y, ...(letters === 1 ? {} : { transform: `translate(-50%, -50%) scale(${timesOf(letters, g)})`, translate: "none" }), ...(g.rack && (g.picked || g.plate) ? { background: g.picked ? "#f2f2f2" : g.plate, color: "#0b0b0c" } : {}) }}
            >
              {/* A rack's name is an identifier, in mono; a unit's is words. */}
              <span className={`whitespace-nowrap ${g.rack ? "mono text-[11px] font-medium" : "text-[11px]"}`}>{g.name}</span>
              {/* What the paint counts (failed devices, kW, °C, the share used), as on the drawing. */}
              {g.note && <span className={`text-[11px] whitespace-nowrap ${g.picked || g.plate ? "font-semibold" : g.tone === "bad" ? "font-semibold text-bad" : g.tone === "warn" ? "font-semibold text-warn" : "text-ink-2"}`}>{g.note}</span>}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

// sidesOf is what is seen of a box: its top and the sides that face the eye, as drawn.
function sidesOf(s: Solid, to: Lens): number[][] {
  const sides = (["y0", "x0", "x1", "y1"] as const).filter((f) => (f === "y1" ? to.at.y > s.y1 : f === "y0" ? to.at.y < s.y0 : f === "x1" ? to.at.x > s.x1 : to.at.x < s.x0));
  return [to.at.z > s.h ? to.poly(strip(s, s.front, Infinity)) : null, ...sides.map((f) => to.poly(wall(s, f)))].filter((p) => p !== null);
}

// doorIn is the opening a door makes in the wall it stands in, or null for one that is not in one
// of the room's own walls.
function doorIn(b: { x0: number; y0: number; x1: number; y1: number }, front: Side, W: number, D: number) {
  const on = front === "y1" ? b.y1 - D : front === "y0" ? b.y0 : front === "x0" ? b.x0 : b.x1 - W;
  if (Math.abs(on) > 60) return null;
  if (front === "y1") return { ...b, y0: D, y1: D + 130 };
  if (front === "y0") return { ...b, y0: -130, y1: 0 };
  if (front === "x0") return { ...b, x0: -130, x1: 0 };
  return { ...b, x0: W, x1: W + 130 };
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
