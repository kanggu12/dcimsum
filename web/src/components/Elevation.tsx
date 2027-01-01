// A rack face drawn as it stands: the unit scale (unit 1 at the bottom), the devices as plates
// as tall and as wide as they are with the front each kind has (lib/front.ts), the far end of
// full-depth devices seen from the other face, and overlaps outlined in red. Big on the rack's page, where a plate is
// dragged or moved with the arrow keys to other units or another bay, and free units are pressed
// or swept over to add a device there; small and still in the plan's side panel; and in between in
// the sheets that give devices a place, where they are drawn as they would stand. On a phone the
// long runs of free units fold. Held against an edge of the window or of a row of racks, a plate
// scrolls it.
import { ChevronsUpDown } from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { isOthers, plateOf, plateRect, standing, type Face, type Mount, type Opening, type Plate, type RackFit } from "../lib/rackfit";
import { condition, type Said } from "../lib/rackview";
import { keptBlocks, spanOf, type Kept } from "../lib/reserve";
import { standOf } from "../lib/front";
import { PowerMark } from "./Bits";
import { Front, Meter } from "./Front";
import { KindIcon } from "./KindIcon";
import { Lamps } from "./Lamps";
import { Sky } from "./Sky";

// Spot is a free place someone chose: its lowest unit, how many units, its face, and its bay when
// it is beside other devices.
export type Spot = { position_u: number; height_u: number; face: Face; bays: number; bay: number };

// Moving is a move under way: where the devices on the move would stand in this rack, what is in
// their way, whether it was sent and the server has yet to answer, and the devices of this rack
// that are on their way to another one.
export type Moving = { at: Map<number, Mount>; bad: Set<number>; sent?: boolean; away?: Set<number> };

// Grip is what the page does with a plate that is held: how many units it has come, the bay under
// the pointer for a device that has one, and where in the window the pointer is, for another rack
// that is there.
export type Grip = {
  move: (d: S["Device"], du: number, bay: number | undefined, x: number) => void;
  // step is a move by the keys, on from where the last one came to: units up, and steps to the
  // reader's right on the face it is done on.
  step: (d: S["Device"], du: number, dx: number, face: Face) => void;
  drop: () => void;
  cancel: () => void;
};

// A finger has to rest this long on a plate to pick it up, and a wobble of this many pixels is
// not yet a move (a finger's is larger than a mouse's).
const HOLD = 350;
const WOBBLE = { touch: 10, mouse: 4 };

// Held this close to an edge, in pixels, a plate scrolls what goes on past it: the row of racks to
// its sides, and the window up and down, under its bar of HEAD pixels. At the edge itself by so
// many pixels a frame.
const EDGE = 48;
const HEAD = 48;
const FASTEST = 14;

// pull is how far to scroll in one frame for a pointer at p between the edges a and b.
const pull = (p: number, a: number, b: number) => (p < a + EDGE ? -1 : p > b - EDGE ? 1 : 0) * Math.ceil(FASTEST * Math.min(1, Math.max(a + EDGE - p, p - b + EDGE) / EDGE));

// Held is the press under way: on a plate, or on a free unit being swept over.
type Held = {
  plate?: Plate;
  spot?: Spot;
  x: number;
  y: number;
  touch: boolean;
  // grab is which unit of the plate the pointer holds, counted down from its top unit.
  grab: number;
  // up is whether it was picked up: at once by a mouse, after a rest by a finger.
  up: boolean;
  moved: boolean;
  timer?: number;
  // at is where the pointer is now, and frame the next step of a scroll it holds at an edge.
  at: { x: number; y: number };
  frame?: number;
};

// bayAt is the bay at x pixels of the window of a device's split, counted from the left of the
// front, in units that are drawn in a box.
export const bayAt = (box: DOMRect, x: number, bays: number, face: Face) => {
  const n = Math.min(bays, Math.max(1, Math.floor(((x - box.left) / Math.max(1, box.width)) * bays) + 1));
  return face === "rear" ? bays + 1 - n : n;
};

// The plate's right end, which holds the power light and the unit's number, and the column a
// measure is written in; and the least room the name has before the front is drawn beside it.
const END = 68;
const SAID = 70;
const NAME = 180;
// How far a name keeps from the front beside it.
const APART = 8;
const RAIL = 12;
// HATCH is the drawing of units that are reserved: hatched, as a reserved address is in its network.
export const HATCH = "repeating-linear-gradient(135deg, color-mix(in oklab, var(--room) 48%, transparent) 0 2px, transparent 2px 6px)";
// hatched is the same in a bar: the part of a measure, in the colour of that, which is still to come.
export const hatched = (hue: string) => `repeating-linear-gradient(135deg, var(--${hue}) 0 2px, color-mix(in oklab, var(--${hue}) 28%, transparent) 2px 5px)`;
export const KEPT_LINE = "color-mix(in oklab, var(--room) 62%, transparent)";

// How wide a strip that stands along the rack is, beside the rail: wide enough for its name, written
// up it, but in the small drawing.
const STAND = { full: 18, compact: 10 };

export function Elevation({
  height,
  fit,
  devices,
  face,
  uh,
  compact = false,
  scale = "left",
  fold = false,
  say,
  strip,
  picked,
  dim,
  hot,
  moving,
  ghosts,
  kept,
  onKept,
  onPick,
  onToggle,
  onAdd,
  addWords,
  grip,
  alive,
}: {
  height: number;
  fit: RackFit;
  devices: Map<number, S["Device"]>;
  face: Face;
  // uh is the height of one unit in pixels.
  uh: number;
  // compact is the small drawing: names only where they fit.
  compact?: boolean;
  scale?: "left" | "right" | "none";
  // fold draws each run of three or more units free on both faces as one row that says so, and
  // opens when pressed: on a phone a rack's first screen was 21 empty units.
  fold?: boolean;
  // say is what the view puts on a plate beside the name, and strip the colour of its edge.
  say?: (d: S["Device"]) => Said;
  strip?: (d: S["Device"]) => string | undefined;
  picked?: Set<number>;
  // dim is the plates that step back, when something was looked for and they are not it.
  dim?: (d: S["Device"]) => boolean;
  // hot is the device pointed at in the list beside.
  hot?: number | null;
  moving?: Moving | null;
  // ghosts are devices drawn where they would stand, for the sheets that give them a place.
  ghosts?: (Mount & { name: string })[];
  // kept is the units reserved in this rack, and onKept opens one of them.
  kept?: readonly Kept[];
  onKept?: (r: Kept) => void;
  onPick?: (d: S["Device"]) => void;
  // onToggle picks a plate along with others: a click with Ctrl, Shift or Command, or a long press.
  onToggle?: (d: S["Device"]) => void;
  onAdd?: (spot: Spot) => void;
  // addWords is what a free place says it does.
  addWords?: string;
  grip?: Grip;
  // alive has the lights of the machines at work (Lamps.tsx), on a drawing of what stands there.
  alive?: boolean;
}) {
  const { t } = useT();
  const [hover, setHover] = useState<string | null>(null);
  const [lifted, setLifted] = useState<number | null>(null);
  const [sweep, setSweep] = useState<{ from: number; to: number } | null>(null);
  const held = useRef<Held | null>(null);
  // The units, for where the pointer is in them.
  const rails = useRef<HTMLDivElement>(null);
  // How wide the units are drawn, in pixels: what a plate has room for goes by it.
  const [across, setAcross] = useState(320);
  useLayoutEffect(() => {
    const el = rails.current;
    if (!el) return;
    const see = new ResizeObserver(() => setAcross(el.clientWidth));
    setAcross(el.clientWidth);
    see.observe(el);
    return () => see.disconnect();
  }, []);
  const [opened, setOpened] = useState<Set<number>>(new Set());
  const plates = fit[face];
  const free = fit.free[face];
  const live = !!onPick;
  // The units that are reserved, as they are drawn on this face, and all of them on either: a run of free
  // units ends at them.
  const blocks = useMemo(() => (kept ?? []).flatMap((r) => keptBlocks(r, [...devices.values()], face).map((b) => ({ r, ...b }))), [kept, devices, face]);
  const reserved = useMemo(() => {
    const units = new Set<number>();
    for (const r of kept ?? []) for (let u = r.position_u; u < r.position_u + (r.height_u ?? 1); u++) units.add(u);
    return units;
  }, [kept]);
  // The folded runs, top unit first. Free on both faces, so that a front and a rear drawn side
  // by side fold the same units and stay level.
  const runs = useMemo(() => {
    const out: { top: number; bottom: number }[] = [];
    if (!fold) return out;
    let top = 0;
    for (let u = height; u >= 0; u--) {
      const empty = u >= 1 && fit.free.front.has(u) && fit.free.rear.has(u) && !reserved.has(u);
      if (empty && !top) top = u;
      if (!empty && top) {
        if (top - u >= 3 && !opened.has(u + 1)) out.push({ top, bottom: u + 1 });
        top = 0;
      }
    }
    return out;
  }, [fold, height, fit, reserved, opened]);
  // Where each unit's row starts, from the top: one row per unit, one per folded run.
  const rows = useMemo(() => {
    const y: number[] = new Array(height + 1).fill(0);
    let at = 0;
    for (let u = height; u >= 1; ) {
      const r = runs.find((x) => x.top === u);
      for (let v = u; v >= (r ? r.bottom : u); v--) y[v] = at;
      at += uh;
      u = r ? r.bottom - 1 : u - 1;
    }
    return { y, h: at };
  }, [runs, height, uh]);
  // yOf is the top of unit u's row; a device that runs over the top of the rack goes on up.
  const yOf = (u: number) => (u > height ? -(u - height) * uh : rows.y[Math.max(1, u)]!);
  const folded = (u: number) => runs.some((r) => u <= r.top && u >= r.bottom);
  // unitAt is the unit whose row is at y pixels from the top of the units: in a folded run, the
  // run's top unit. Above the rack it counts on up, below it on down, for the clamp to stop.
  const unitAt = (y: number) => {
    if (y < 0) return height + Math.ceil(-y / uh);
    for (let u = height; u >= 1; u--) if (y < rows.y[u]! + uh) return u;
    return -Math.floor((y - rows.h) / uh);
  };
  const box = () => rails.current?.getBoundingClientRect() ?? new DOMRect();
  // pointerY is where a point of the window is, from the top of the units.
  const pointerY = (y: number) => y - box().top;
  const h = rows.h;
  // Unit numbers on every unit when there is room, else every fifth.
  const every = uh >= 13 ? 1 : 5;

  // A folded run that devices on the move would cover opens, so that what they land on is drawn
  // as units: a plate drawn over a folded row hid the row and said nothing of the units under it.
  // The rows above an opened run stay where they are, so the pointer stays on the unit it was over.
  useEffect(() => {
    if (!runs.length || (!moving && !ghosts?.length)) return;
    const placed = [...(moving?.at.values() ?? []), ...(ghosts ?? [])].filter((m) => m.position_u != null);
    const opening = runs.filter((r) => placed.some((m) => r.bottom <= m.position_u! + m.height_u - 1 && r.top >= m.position_u!));
    if (opening.length) setOpened((o) => new Set([...o, ...opening.map((r) => r.bottom)]));
  }, [moving, ghosts, runs]);

  // While something is held by a finger the page must not scroll with it. React's own touch
  // handlers cannot stop that, as the browser is told they never will.
  useEffect(() => {
    const el = rails.current;
    if (!el || (!grip && !onAdd)) return;
    const stop = (e: TouchEvent) => {
      if (held.current?.up) e.preventDefault();
    };
    el.addEventListener("touchmove", stop, { passive: false });
    return () => el.removeEventListener("touchmove", stop);
  }, [grip, onAdd]);
  // A press that the drawing goes away under ends with it.
  useEffect(
    () => () => {
      window.clearTimeout(held.current?.timer);
      cancelAnimationFrame(held.current?.frame ?? 0);
    },
    [],
  );

  // swept is the newest sweep: a release comes in the same breath as the last step, before that is drawn.
  const swept = useRef(sweep);
  const sweepTo = (s: typeof sweep) => {
    swept.current = s;
    setSweep(s);
  };
  const letGo = () => {
    window.clearTimeout(held.current?.timer);
    cancelAnimationFrame(held.current?.frame ?? 0);
    held.current = null;
    setLifted(null);
    sweepTo(null);
  };
  const press = (e: ReactPointerEvent, what: { plate?: Plate; spot?: Spot }) => {
    if (e.button !== 0 || held.current) return;
    const touch = e.pointerType === "touch";
    const p = what.plate;
    // A plate's own units are never folded, so the row under the pointer is one of them.
    const grab = p ? Math.max(0, Math.min(p.top - p.bottom, p.top - unitAt(pointerY(e.clientY)))) : 0;
    const now: Held = { ...what, x: e.clientX, y: e.clientY, touch, grab, up: !touch, moved: false, at: { x: e.clientX, y: e.clientY } };
    held.current = now;
    const el = e.currentTarget as HTMLElement;
    if (touch) {
      // A finger that rests picks the plate up, or starts a sweep; one that moves on first
      // scrolls the page, as anywhere else.
      now.timer = window.setTimeout(() => {
        if (held.current !== now) return;
        now.up = true;
        setLifted(p?.id ?? null);
        if (now.spot) sweepTo({ from: now.spot.position_u, to: now.spot.position_u });
        // A short buzz where the phone has one: the finger covers what it picked up.
        navigator.vibrate?.(12);
      }, HOLD);
    }
    el.setPointerCapture(e.pointerId);
  };
  const drag = (e: ReactPointerEvent) => {
    const now = held.current;
    if (!now) return;
    const far = Math.hypot(e.clientX - now.x, e.clientY - now.y) > (now.touch ? WOBBLE.touch : WOBBLE.mouse);
    if (!now.up) {
      if (far) letGo();
      return;
    }
    if (!now.moved && !far) return;
    now.moved = true;
    now.at = { x: e.clientX, y: e.clientY };
    follow.current();
    creep();
  };
  // creep scrolls while the pointer is held at an edge, and takes what it holds along: the row of
  // racks the drawing stands in, and the window where the rack goes on past it.
  const creep = () => {
    const now = held.current;
    if (!now || now.frame || (now.plate && !grip)) return;
    const b = box();
    const strip = rails.current?.closest<HTMLElement>("[data-strip]");
    const s = strip?.getBoundingClientRect();
    const dx = s && !now.spot ? pull(now.at.x, s.left, s.right) : 0;
    const dy = pull(now.at.y, HEAD, window.innerHeight);
    const [was, top] = [strip?.scrollLeft, window.scrollY];
    if (dx) strip!.scrollLeft += dx;
    if (dy > 0 ? b.bottom > window.innerHeight : b.top < HEAD) window.scrollBy(0, dy);
    if (strip?.scrollLeft === was && window.scrollY === top) return;
    follow.current();
    now.frame = requestAnimationFrame(() => {
      now.frame = undefined;
      if (held.current === now) creepOn.current();
    });
  };
  // follow puts what is held where the pointer is now.
  const followNow = () => {
    const now = held.current;
    if (!now) return;
    const at = unitAt(pointerY(now.at.y));
    if (now.spot) {
      // Over free units, from the one pressed as far as they are free without a break.
      const from = now.spot.position_u;
      const want = Math.min(height, Math.max(1, at));
      let to = from;
      while (to !== want && free.has(to + Math.sign(want - to)) && !folded(to + Math.sign(want - to))) to += Math.sign(want - to);
      sweepTo({ from, to });
      return;
    }
    const p = now.plate!;
    const d = devices.get(p.id);
    if (!d || !grip || !p.mounted || d.position_u == null) return;
    // The unit under the pointer, read off the rows as they are drawn, and the plate held by the
    // same unit as when it was picked up. Counting pixels as units moved the plate half as far as
    // the pointer once a folded run (one row for many units) was between them, and dropped it
    // where it had not been drawn.
    grip.move(d, at + now.grab - p.top, d.bays > 1 ? bayAt(box(), now.at.x, d.bays, face) : undefined, now.at.x);
  };
  // The steps of a scroll come from a frame on, when the drawing was drawn anew: they go by the
  // rows as they are then.
  const follow = useRef(followNow);
  follow.current = followNow;
  const creepOn = useRef(creep);
  creepOn.current = creep;
  const release = (e: ReactPointerEvent) => {
    const now = held.current;
    if (now?.moved && (now.at.x !== e.clientX || now.at.y !== e.clientY)) {
      // Where it is let go, also when no step was heard of there.
      now.at = { x: e.clientX, y: e.clientY };
      follow.current();
    }
    const last = swept.current;
    letGo();
    if (!now) return;
    if (now.spot) {
      const [a, b] = last ? [last.from, last.to] : [now.spot.position_u, now.spot.position_u];
      onAdd?.(last ? { ...now.spot, position_u: Math.min(a, b), height_u: Math.abs(a - b) + 1 } : now.spot);
      return;
    }
    const d = devices.get(now.plate!.id);
    if (!d) return;
    if (now.moved) return now.plate!.mounted ? grip?.drop() : undefined;
    // A long press that went nowhere picks the device, as a click with a modifier does.
    if (onToggle && ((now.touch && now.up) || e.ctrlKey || e.metaKey || e.shiftKey)) return onToggle(d);
    onPick?.(d);
  };
  const lose = () => {
    if (held.current?.moved && held.current.plate) grip?.cancel();
    letGo();
  };

  // The keys on a plate: the arrows move it, Enter and Space put it down there or, with nothing
  // on the move, open it.
  const keys = (e: ReactKeyboardEvent, d: S["Device"], p: Plate) => {
    const on = (moving?.at.has(d.id) || moving?.away?.has(d.id)) && !moving.sent;
    const step = { ArrowUp: [1, 0], ArrowDown: [-1, 0], ArrowRight: [0, 1], ArrowLeft: [0, -1] }[e.key];
    if (step) {
      if (!grip || !p.mounted || d.position_u == null) return;
      e.preventDefault();
      grip.step(d, step[0]!, step[1]!, face);
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      if (on) grip?.drop();
      else onPick?.(d);
    } else if (e.key === "Escape" && on) {
      e.stopPropagation();
      grip?.cancel();
    }
  };

  const scaleCol = scale !== "none" && (
    <div className="relative w-7 flex-none select-none" style={{ height: h }} aria-hidden="true">
      {Array.from({ length: height }, (_, i) => height - i).map((u) =>
        (u === 1 || u % every === 0) && !folded(u) ? (
          <div
            key={u}
            className={`mono absolute inset-x-0 text-[11px] leading-none text-ink-3 ${scale === "left" ? "pr-1.5 text-right" : "pl-1.5 text-left"}`}
            style={{ top: yOf(u) + uh / 2 - 5 }}
          >
            {u}
          </div>
        ) : null,
      )}
    </div>
  );

  // The free places: whole units, top first as the rack reads, and the bays beside devices.
  const places: { key: string; spot: Spot; top: number; left: number; width: number; rows: number }[] = [];
  if (onAdd) {
    for (let u = height; u >= 1; u--) {
      // Units that are reserved are opened as what they are, and nothing is added to them by a press.
      if (!free.has(u) || folded(u) || blocks.some((b) => b.bottom <= u && u <= b.top)) continue;
      places.push({ key: `u${u}`, spot: { position_u: u, height_u: 1, face, bays: 1, bay: 1 }, top: yOf(u), left: 0, width: 1, rows: 1 });
    }
    for (const o of fit.openings[face]) {
      places.push({ key: openKey(o), spot: { position_u: o.bottom, height_u: o.height, face, bays: o.bays, bay: o.bay }, top: yOf(o.bottom + o.height - 1), left: o.x, width: o.w, rows: o.height });
    }
  }
  // One of them is in the way of Tab; the arrows go on to the others. Each was a stop of its own
  // before, some forty between the front's first plate and its last.
  const entry = places.some((p) => p.key === hover) ? hover : places[0]?.key;
  const walk = (e: ReactKeyboardEvent<HTMLButtonElement>, i: number) => {
    const to = places[i + (e.key === "ArrowDown" || e.key === "ArrowRight" ? 1 : e.key === "ArrowUp" || e.key === "ArrowLeft" ? -1 : 0)];
    if (!to || to === places[i]) return;
    e.preventDefault();
    setHover(to.key);
    rails.current?.querySelector<HTMLElement>(`[data-place="${to.key}"]`)?.focus();
  };
  const words = addWords ?? t("rack.add_here");
  // What stands along the rack, seen from behind, outside the rails.
  const stands = useMemo(() => (face === "rear" ? standing(fit.unitless.flatMap((id) => devices.get(id) ?? [])) : []), [face, fit, devices]);
  const standW = compact ? STAND.compact : STAND.full;
  const [beyondL, beyondR] = [stands.some((s) => s.side === "left") ? standW : 0, stands.some((s) => s.side === "right") ? standW : 0];

  // A plate at where it stands, or where it is on its way to.
  const drawn = plates.map((p) => {
    const m = moving?.at.get(p.id);
    const to = m && p.mounted ? plateOf(m, face, height) : null;
    // The far end goes along with a device moved on the other face.
    const far = m && !p.mounted ? plateOf(m, face, height) : null;
    return { p: to ?? far ?? p, from: p, onMove: !!m, away: !!moving?.away?.has(p.id) };
  });

  // How much room the words of a plate take where there is not the usual for them, as in a row of racks: the longest among
  // those as high, so that their fronts still begin on one line. Of one unit both are on the first line.
  const wordy = (tall: boolean) =>
    Math.max(0, ...plates.filter((p) => p.mounted && p.w > 0.9 && !isOthers(p.id) && p.top > p.bottom === tall).map((p) => {
      const d = devices.get(p.id);
      const [name, more] = [(d?.name.length ?? 0) * 7.2, ((d && say?.(d)?.text?.length) ?? 0) * 7];
      return 48 + (tall ? Math.max(name, more) : name + (more && more + 8)) + APART;
    }));
  const takes = { tall: Math.min(NAME, wordy(true)), flat: Math.min(NAME, wordy(false)) };

  const urgent = plates.flatMap((p) => (p.mounted && devices.get(p.id)?.health === "critical" && devices.get(p.id)?.status !== "failed" ? [p.id] : []));

  // data-drawing: the rack drawn to scale; each device stands where its units put it, so the
  // layout checks (test/ui) leave the drawing out.
  return (
    <div data-drawing data-uh={uh} className="flex items-start select-none">
      {scale === "left" && scaleCol}
      <div
        className="cabinet relative min-w-0 flex-1 rounded-xs border border-black/60"
        // The frame: one flat graphite, its rails the strip each side of the bay, with the three
        // square holes of every unit that a device is screwed to.
        style={{
          backgroundColor: "var(--rail)",
          ...(uh >= 10
            ? {
                backgroundImage: holes(uh),
                backgroundSize: `3px ${uh}px, 3px ${uh}px`,
                backgroundPosition: `${beyondL + 4}px 0, calc(100% - ${beyondR + 4}px) 0`,
                backgroundRepeat: "repeat-y",
              }
            : {}),
        }}
        onPointerLeave={() => setHover(null)}
      >
        {stands.map((s) => {
          const d = devices.get(s.id)!;
          const value = say?.(d);
          const high = h / s.of - 2;
          const [w, name] = [standW - 2, !compact && high >= 90];
          const marked = picked?.has(d.id) || hot === d.id;
          return (
            <button
              key={`stand-${d.id}`}
              type="button"
              data-stand={s.side}
              data-plate={d.id}
              disabled={!live}
              title={d.name}
              aria-label={d.name}
              aria-pressed={live && picked?.size ? picked.has(d.id) : undefined}
              className={`face absolute flex flex-col items-center gap-1.5 overflow-hidden rounded-[1px] border border-line-2 py-1 text-ink ${live ? "hover:border-[color-mix(in_oklab,var(--line-2),var(--ink)_30%)] focus-visible:outline-2" : ""} ${marked ? "z-[3] outline-2 outline-[var(--accent)]" : ""} ${dim?.(d) ? "opacity-25" : ""}`}
              style={{ [s.side]: 1, width: w, top: (h / s.of) * s.part + 1, height: high }}
              onClick={(e) => (onToggle && (e.ctrlKey || e.metaKey || e.shiftKey) ? onToggle(d) : onPick?.(d))}
            >
              {/* A measure fills it from the foot up. */}
              {value?.measure && value.share != null && <Wash share={value.share} colour={value.colour} up />}
              <span className={`dot ${condition(d).light} relative flex-none ${compact ? "!m-0 !h-[6px] !w-[6px]" : ""}`} />
              {/* Its name reads up it, as the label on a cable does. */}
              {name && <span className="mono relative max-h-[60%] flex-none truncate text-[11px] leading-[14px] [writing-mode:vertical-rl] rotate-180">{d.name}</span>}
              {d.kind === "pdu" && <Outlets n={d.pdu_outlets} w={compact ? 4 : 7} still={d.status !== "active"} />}
            </button>
          );
        })}
        {/* The rails: a strip each side, as on a real frame; between them the units. */}
        <div
          ref={rails}
          data-units=""
          className="relative isolate border-x border-black/50"
          style={{
            height: h,
            marginLeft: (uh >= 10 ? RAIL : 6) + beyondL,
            marginRight: (uh >= 10 ? RAIL : 6) + beyondR,
            // Free units: the dark of the bay and a hairline between units.
            backgroundColor: "var(--bay)",
            backgroundImage: `repeating-linear-gradient(to bottom, transparent 0 ${uh - 1}px, rgb(255 255 255 / 0.07) ${uh - 1}px ${uh}px)`,
          }}
        >
          {runs.map((r) => (
            <button
              key={`run-${r.bottom}`}
              type="button"
              className="absolute inset-x-0 z-[1] flex items-center gap-2 bg-[var(--panel)] px-2 text-left text-xs text-ink-3 transition-colors duration-100 hover:text-ink"
              style={{ top: yOf(r.top), height: uh - 1 }}
              onClick={() => setOpened(new Set(opened).add(r.bottom))}
              title={t("rack.unfold")}
            >
              <span className="mono">
                U{r.bottom}-U{r.top}
              </span>
              <span className="flex-1">{t("rack.folded", { n: r.top - r.bottom + 1 })}</span>
              <ChevronsUpDown size={12} />
            </button>
          ))}
          {places.map(({ key, spot, top, left, width, rows: n }, i) => {
            const bay = spot.bays > 1;
            const name = bay ? t("rack.add_bay", { u: spot.position_u, n: spot.bay, of: spot.bays }) : t("rack.add_at", { u: spot.position_u });
            return (
              <button
                key={key}
                type="button"
                data-place={key}
                tabIndex={key === entry ? 0 : -1}
                className={`absolute flex items-center gap-2 overflow-hidden text-left whitespace-nowrap transition-colors duration-100 ${compact ? "px-1 text-[11px]" : "px-2 text-xs"} ${hover === key && !sweep ? "bg-[var(--accent-soft)] text-accent" : "text-transparent"}`}
                // A bay is as wide as a plate there would be, a hairline from its neighbours.
                style={{ top: bay ? top + 1 : top, height: n * uh - (bay ? 1 : 0), left: `${left * 100}%`, width: `${width * 100}%`, touchAction: "manipulation" }}
                onPointerEnter={() => setHover(key)}
                onFocus={() => setHover(key)}
                onBlur={() => setHover(null)}
                onPointerDown={(e) => press(e, { spot })}
                onPointerMove={drag}
                onPointerUp={release}
                onPointerCancel={lose}
                onContextMenu={(e) => held.current?.touch && e.preventDefault()}
                // From the keyboard or a screen reader; a pointer's press was answered as it ended.
                onClick={(e) => e.detail === 0 && onAdd?.(spot)}
                onKeyDown={(e) => walk(e, i)}
                aria-label={addWords ? `${addWords}: U${spot.position_u}` : name}
                title={bay ? name : undefined}
              >
                <span className="mono">{bay ? `+ ${spot.bay}/${spot.bays}` : `+ U${spot.position_u}`}</span>
                {!bay && <span>{words}</span>}
              </button>
            );
          })}
          {sweep && (
            <div
              className="pointer-events-none absolute inset-x-0 z-[2] flex items-center justify-center border-[1.5px] border-[var(--accent)] bg-[var(--accent-soft)] text-xs text-accent"
              style={{ top: yOf(Math.max(sweep.from, sweep.to)), height: (Math.abs(sweep.from - sweep.to) + 1) * uh }}
            >
              <span className="mono">
                U{Math.min(sweep.from, sweep.to)}
                {sweep.from !== sweep.to && `-${Math.max(sweep.from, sweep.to)}`}, {Math.abs(sweep.from - sweep.to) + 1}U
              </span>
            </div>
          )}
          {blocks.map(({ r, bottom, top }) => {
            const high = (top - bottom + 1) * uh;
            // What for on the first line, whom for and until when on the second.
            const lines = compact ? (uh >= 11 ? 1 : 0) : high >= 38 ? 2 : high >= 13 ? 1 : 0;
            const what = t("rack.kept", { name: r.name, units: spanOf(r) });
            const more = [r.kept_by, r.until && t("rack.kept.until", { day: r.until })].filter(Boolean).join(", ");
            const Tag = onKept ? "button" : "div";
            return (
              <Tag
                key={`kept-${r.id}-${bottom}`}
                {...(onKept ? { type: "button" as const, onClick: () => onKept(r) } : {})}
                data-kept={r.id}
                className={`absolute inset-x-0 flex flex-col items-start justify-center gap-px overflow-hidden rounded-[1px] border px-1 text-left ${onKept ? "transition-colors duration-100 hover:border-[var(--ink-2)] focus-visible:outline-2" : ""}`}
                style={{ top: yOf(top) + 1, height: high - 1, borderColor: KEPT_LINE, backgroundImage: HATCH }}
                title={[what, more].filter(Boolean).join(", ")}
                aria-label={onKept ? [what, more].filter(Boolean).join(", ") : undefined}
              >
                {/* On a ground of their own: straight on the hatching its strokes ran through the letters. */}
                {lines > 0 && (
                  <span className={`flex max-w-full items-center gap-1.5 bg-[var(--bay)] px-1 text-ink ${compact || high < 18 ? "text-[11px] leading-[13px]" : "leading-4"}`}>
                    {r.over && <span className="dot dot-warn" />}
                    <span className="min-w-0 truncate">{r.name}</span>
                  </span>
                )}
                {lines > 1 && more && <span className="max-w-full truncate bg-[var(--bay)] px-1 text-xs leading-4 text-ink-2">{more}</span>}
              </Tag>
            );
          })}
          {drawn.map(({ p, from, onMove, away }) => {
            const d = devices.get(p.id);
            const r = plateRect(p, height, uh, 100);
            const top = yOf(p.top);
            // Something of another team, which who is signed in does not see: its units, and no more. It is not pressed.
            if (isOthers(p.id))
              return (
                <div key={p.id} title={t("teams.other")} className="absolute flex items-center overflow-hidden rounded-[1px] border border-[var(--line-2)] bg-[color-mix(in_oklab,var(--panel)_55%,transparent)] text-ink-3" style={{ left: `${r.x}%`, width: `${r.w}%`, top: top + 1, height: r.h - 1 }}>
                  {!compact || r.h >= 11 ? <span className={`min-w-0 truncate ${compact || r.h < 18 ? "px-1.5 text-[11px] leading-[13px]" : "px-2.5 leading-4"}`}>{t("teams.other")}</span> : null}
                </div>
              );
            if (!d) return null;
            const bad = moving?.bad.has(p.id);
            const tall = r.h >= uh * 2;
            // Two units of a low rack hold both lines only when they stand close.
            const low = tall && r.h < 36;
            // A single unit of a low window has 13 pixels inside its edges: letters of 11 fit in them
            // whole, and those of 13 lost their feet.
            const snug = !tall && r.h < 18;
            const line = snug ? "leading-[13px]" : "leading-4";
            const named = !compact || r.h >= 11;
            const behind = !from.mounted;
            const can = !!grip && !behind && d.position_u != null;
            const value = !behind ? say?.(d) : undefined;
            // What there is room for beside the name: the unit's number and the power light on any
            // plate but the nodes of a chassis, which have the light on their second line; the
            // kind's picture on one at least half as wide as the rack.
            const px = p.w * across;
            const thin = px < 100;
            const wide = px >= 140;
            // One of six or eight in a single unit has room for small letters only.
            const slim = compact || (px < 70 && !tall);
            // One of four in a rack among others of its row: its name has the first line to itself, and
            // the light goes down to the second. Beside it the name was one letter and "...".
            const slip = !compact && !behind && tall && px < 70;
            // A measure stands beside the name where a rack has the window to itself. Among others of
            // its row, and on a node of a chassis, it goes under the name, and on a device of one unit
            // it takes the place of the kind, the power light and the unit's number, which the scale
            // says too: with all of them in one line the name was one letter and "...".
            const roomy = px >= 260;
            const aside = !!value?.text && !!value.measure && (roomy || !tall);
            const alone = aside && !roomy;
            const colour = strip?.(d);
            // The device's front at the right of its plate, every one from the same line, where the
            // name has its room first. A measure has a column beside it, and its meter in its place.
            const end = compact ? 5 : behind ? 10 : (p.w > 0.9 ? END : END - 32) + (value?.measure ? SAID : 0);
            const field = thin ? 0 : Math.round(Math.min(px * (compact ? 0.42 : 0.46), px - end - (compact ? 90 : p.w <= 0.9 ? 96 + APART : behind ? NAME - 60 : value?.measure || px - end - NAME >= 48 ? NAME : tall ? takes.tall : takes.flat)));
            const front = field >= 48 && r.h >= 13 ? field : 0;
            const metered = !!value?.measure && value.share != null && !bad;
            // Of a machine that is off the view of the power says what the mark of its power says beside it.
            const twice = !!value?.measure && d.observed.power_state === "off" && !d.observed.power_stale && value.text === t("power.off");
            // The words stand in the middle of the plate, however many units it has: at the top of a tall one
            // they hung over an empty half, and beside its front nothing was on one line.
            const two = tall && !compact && !behind && (thin || (!!value?.text && !aside));
            const inside = r.h - 3;
            const nameTop = (inside - (snug ? 13 : 16) - (two ? (low ? 13 : 16) : 0)) / 2;
            // The words beside the name of a device of one unit, where they are to be read whole: of a
            // model's name a narrow plate had a letter and "...".
            const left = px - 58 - (front ? front + end : 56) - d.name.length * 7.2 - 8;
            const beside = !compact && !tall && wide && !!value?.text && !value.measure && left >= value.text.length * 6.2;
            const tone = bad || p.overlap || p.above ? "border-[var(--bad-dot)] border-[1.5px]" : behind ? "border-dashed border-[var(--behind)]" : "border-line-2";
            const marked = onMove || picked?.has(p.id) || hot === p.id || lifted === p.id;
            return (
              <div
                key={`${p.id}-${from.mounted}`}
                data-plate={from.mounted ? p.id : undefined}
                role={live ? "button" : undefined}
                tabIndex={live ? 0 : undefined}
                aria-pressed={live && picked?.size ? picked.has(p.id) : undefined}
                title={
                  p.overlap
                    ? t("rack.overlap_with", { name: d.name })
                    : p.above
                      ? t("rack.above", { name: d.name })
                      : !behind
                        ? d.name
                        : t("rack.from_behind", { name: d.name })
                }
                className={`absolute flex overflow-hidden rounded-[1px] border ${tone} ${behind ? "bg-[color-mix(in_oklab,var(--panel)_55%,transparent)]" : "face"} ${
                  live ? `${can ? "cursor-grab" : "cursor-pointer"} hover:border-[color-mix(in_oklab,var(--line-2),var(--ink)_30%)] focus-visible:outline-2` : ""
                } ${marked ? "outline-2 outline-[var(--accent)]" : ""} ${
                  // What is in the way lies over what comes: a plate of the same size hid it, and
                  // with it which device it is. The one that comes keeps its outline round it.
                  bad ? "z-[11]" : onMove || lifted === p.id ? "z-10 cursor-grabbing" : marked ? "z-[3]" : ""
                } ${onMove && moving?.sent ? "opacity-70" : away ? "opacity-40" : dim?.(d) ? "opacity-25" : ""}`}
                style={{
                  left: `${r.x}%`,
                  width: `${r.w}%`,
                  top: top + 1,
                  height: r.h - 1,
                  // In the way: red as well as outlined, to be seen past the plate that comes.
                  ...(bad ? { backgroundColor: "color-mix(in oklab, var(--bad-dot) 34%, var(--face))" } : {}),
                  touchAction: live ? "manipulation" : undefined,
                }}
                onPointerDown={live ? (e) => press(e, { plate: from }) : undefined}
                onPointerMove={live ? drag : undefined}
                onPointerUp={live ? release : undefined}
                onPointerCancel={live ? lose : undefined}
                // A long press is ours; a phone's own menu over it would take the finger away.
                onContextMenu={live ? (e) => held.current?.touch && e.preventDefault() : undefined}
                onKeyDown={live ? (e) => keys(e, d, from) : undefined}
                // Left with the keyboard, a move that was not put down is not made.
                onBlur={(onMove || away) && !moving?.sent ? () => !held.current && grip?.cancel() : undefined}
              >
                {/* What the device is for, as a strip down its edge; and for a measure how
                    far up its scale it is, as a meter. */}
                {front > 0 && !value?.measure && (
                  <span className="absolute top-0" style={{ right: end }}>
                    <Front id={behind ? undefined : d.id} kind={d.kind} u={d.height_u} w={front} h={Math.round(r.h) - 3} gpu={d.observed.gpu_busy != null} outlets={d.pdu_outlets} bays={d.bays} behind={behind} still={!behind && (d.status !== "active" || d.observed.power_state === "off")} />
                  </span>
                )}
                {metered && (front > 0 ? (
                  // On the line of the name, which is in the middle of a plate of one unit.
                  <span className="absolute" style={{ right: end, width: front, top: tall ? Math.round(nameTop + 3) : Math.round((r.h - 13) / 2) }}>
                    <Meter share={value.share!} colour={value.colour ?? "var(--data)"} />
                  </span>
                ) : (
                  // Without the room for it, the plate itself is filled as far: along its foot the
                  // meter struck through the words of a device of one unit.
                  <Wash share={value.share!} colour={value.colour} />
                ))}
                {colour && !behind && <span className={`absolute inset-y-0 left-0 ${compact ? "w-[2px]" : "w-[3px]"}`} style={{ background: colour }} aria-hidden="true" />}
                {named && (
                  <div className={`relative flex min-w-0 flex-1 flex-col ${slim ? "px-1" : thin ? "px-1.5" : "px-2.5"} justify-center`}>
                    <div className={`flex min-w-0 items-center ${slim && thin ? "gap-1" : compact || !thin ? "gap-2" : "gap-1.5"}`}>
                      {!behind && !slim && !slip && (
                        <span className={`flex flex-none items-center gap-2 ${snug ? "h-[13px]" : "h-4"}`}>
                          <Light d={d} />
                          {wide && !alone && <KindIcon kind={d.kind} size={snug ? 12 : 14} className="text-ink-3" />}
                        </span>
                      )}
                      {slim && !behind && <span className={`dot ${condition(d).light} !m-0 !h-[6px] !w-[6px]`} />}
                      {/* Seen from behind there is no light, but the name keeps the light's place: it
                          stood against the dashed edge, 14 px left of the names on the front. */}
                      {slim && behind && <span className="w-[6px] flex-none" aria-hidden="true" />}
                      <div style={{ marginRight: front ? front + (compact ? 2 : behind ? end - 10 : APART) : undefined }} className={`flex min-w-0 flex-1 items-baseline gap-2 ${slim ? "text-[11px] leading-[14px]" : snug ? "text-[11px] leading-[13px] font-medium" : "leading-4 font-medium"} ${behind ? "text-ink-3" : ""}`}>
                        {/* Less the plate's edges, its light and the gap after it. */}
                        {/* Of the nodes of a chassis in a small drawing not two letters fit: the light alone says more. */}
                        {!(slim && thin && px < 40) && <Name of={d.name} room={slip ? px - 14 : slim && thin ? px - 20 : undefined} letter={slip ? 8 : undefined} />}
                        {/* A device of one unit has its words beside the name, a taller one under it. */}
                        {beside && <span className={`min-w-0 flex-[0_100_auto] truncate font-normal text-ink-3 ${snug ? "" : "text-xs"}`}>{value!.text}</span>}
                      </div>
                      {!behind && !compact && !thin && (
                        // With a front beside it, as wide on every plate, so that the fronts line up.
                        <span className={`flex flex-none items-center justify-end gap-2 ${snug ? "h-[13px]" : "h-4"}`} style={{ width: front ? end - 18 : undefined }}>
                          {/* A measure stands at the right, so that a rack reads as a column of them. */}
                          {aside && <span className={`text-right ${snug ? "text-[11px]" : "text-xs"} ${line} whitespace-nowrap tabular-nums ${roomy && p.w > 0.9 ? "w-[62px]" : ""} ${toneOf(value, metered && !front)}`}>{twice && !alone ? "" : value!.text}</span>}
                          {!alone && (
                            <>
                              <PowerMark state={d.observed.power_state} stale={d.observed.power_stale} />
                              {/* Side by side the name needs the room, and the units stand on the rail. */}
                              {p.w > 0.9 && <span className={`mono text-right text-[11px] text-ink-3 ${line} ${wide ? "w-6" : ""}`}>U{(onMove && moving?.at.get(p.id)?.position_u) || d.position_u}</span>}
                            </>
                          )}
                        </span>
                      )}
                    </div>
                    {/* Under the name; on a node of a chassis from the plate's edge, as wide as it
                        is: behind the light a model of nine letters was cut to three. */}
                    {two && (
                      <div className={`flex min-w-0 items-center gap-2 ${wide ? "pl-[38px]" : ""}`} style={{ paddingRight: front ? front + end - 4 : undefined }}>
                        {slip && !value?.measure ? (
                          <span className="flex h-4 flex-1 items-center">
                            <Light d={d} />
                          </span>
                        ) : (
                          <span className={`min-w-0 flex-1 truncate ${low ? "text-[11px] leading-[13px]" : "text-xs leading-4"} ${toneOf(value, metered && !front)}`}>{twice && !slip ? "" : value?.text}</span>
                        )}
                        {thin && !(slip && value?.measure) && <PowerMark state={d.observed.power_state} stale={d.observed.power_stale} />}
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
          <Sky by="data-plate" urgent={urgent} />
          {alive && <Lamps devices={[...devices.values()]} rack={[...devices.values()][0]?.rack_id ?? null} dark={!!moving} />}
          {/* Where the one that is held would come to stand, beside it as it goes. */}
          {moving &&
            !moving.sent &&
            [...moving.at.values()].slice(0, 1).map((m) => {
              const p = m.face === face ? plateOf(m, face, height) : null;
              if (!p) return null;
              return (
                <div
                  key="badge"
                  className={`mono pointer-events-none absolute right-1 z-20 rounded-xs px-1.5 text-[11px] leading-5 ${moving.bad.size ? "bg-[var(--bad-dot)] text-white" : "bg-[var(--ink)] text-[var(--panel)]"}`}
                  style={{ top: yOf(p.top) + 2 }}
                >
                  {/* Under what is in the way its own name is not seen. */}
                  {moving.bad.size > 0 && `${(devices.get(m.id) ?? ghosts?.find((g) => g.id === m.id))?.name} `}U{m.position_u}
                  {(m.bays ?? 1) > 1 && ` ${m.bay}/${m.bays}`}
                </div>
              );
            })}
          {ghosts?.map((g) => {
            const p = plateOf(g, face, height);
            if (!p) return null;
            return (
              <div
                key={`ghost-${g.id}`}
                className={`pointer-events-none absolute z-10 flex items-center overflow-hidden rounded-[1px] border-[1.5px] px-1 ${moving?.bad.size || p.above ? "border-[var(--bad-dot)]" : "border-[var(--accent)]"} ${p.mounted ? "" : "border-dashed"}`}
                style={{
                  left: `${p.x * 100}%`,
                  width: `${p.w * 100}%`,
                  top: yOf(p.top) + 1,
                  height: (p.top - p.bottom + 1) * uh - 1,
                  backgroundColor: "color-mix(in oklab, var(--accent) 22%, var(--face))",
                }}
              >
                {/* Under what is in the way only the edge of its name would be seen. */}
                {p.mounted && uh >= 11 && !(ghosts.length === 1 && moving?.bad.size) && (
                  <span className="flex min-w-0 text-[11px] leading-[14px] text-ink">
                    <Name of={g.name} />
                  </span>
                )}
              </div>
            );
          })}
        </div>
      </div>
      {scale === "right" && scaleCol}
    </div>
  );
}

// Name is a device's name cut in its middle where there is no room for it: the number at its end is
// what tells the nodes of a chassis apart, and cut at the end four of them read alike. Where not
// even a short name fits (room and the width of a letter, in pixels) the number stands alone. It
// gives no way to what is beside it: sharing the row, it lost a fifth of a pixel and with it its
// middle.
function Name({ of, room, letter = 6.6 }: { of: string; room?: number; letter?: number }) {
  const m = /^(.*?)([-_.]?\d{1,4}[a-z]?)$/i.exec(of);
  if (m?.[1] && room !== undefined && of.length * letter > room && (room < 40 || m[1].length < 4)) return <span className="min-w-0 truncate">{m[2]!.replace(/^[-_.]/, "")}</span>;
  if (!m || m[1]!.length < 4) return <span className="max-w-full flex-none truncate">{of}</span>;
  return (
    <span className="flex max-w-full flex-none">
      <span className="min-w-0 truncate whitespace-pre">{m[1]}</span>
      <span className="flex-none">{m[2]}</span>
    </span>
  );
}

// holes is one unit of a rail: its three square holes.
const holes = (uh: number) => {
  const at = (n: number) => Math.round((uh * (2 * n + 1)) / 6 - 1.5);
  const one = [0, 1, 2].map((n) => `transparent ${n ? at(n - 1) + 3 : 0}px ${at(n)}px, var(--hole) ${at(n)}px ${at(n) + 3}px`).join(", ");
  const g = `linear-gradient(to bottom, ${one}, transparent ${at(2) + 3}px)`;
  return `${g}, ${g}`;
};

const openKey = (o: Opening) => `b${o.bottom}-${o.bays}-${o.bay}`;

// On a plate that is filled with its measure (washed) the words are in the full ink.
const toneOf = (s: Said | undefined, washed: boolean) => (s?.tone === "bad" ? "text-bad" : s?.tone === "warn" ? "text-warn" : washed ? "text-ink" : s?.measure ? "text-ink-2" : "text-ink-3");

// Light is the light of a device on its plate and in the list beside the drawing, with the words
// for it: how the device is doing, as lib/rackview.ts decides.
export function Light({ d }: { d: S["Device"] }) {
  const { t } = useT();
  const c = condition(d);
  return <span className={`dot ${c.light}`} title={t(c.word)} role="img" aria-label={t(c.word)} />;
}

// Wash fills a plate as far as its measure goes, in the measure's colour and faint enough for the
// words on it; with up from the foot, for one that stands.
function Wash({ share, colour, up }: { share: number; colour?: string; up?: boolean }) {
  const far = `${Math.min(1, share) * 100}%`;
  return <span aria-hidden="true" data-wash="" className={`absolute bottom-0 left-0 ${up ? "right-0" : "top-0"}`} style={{ [up ? "height" : "width"]: far, background: `color-mix(in oklab, ${colour ?? "var(--data)"} 20%, transparent)` }} />;
}

// Outlets are those of a power strip that stands along the rack, down what its name leaves of it.
function Outlets({ n, w, still }: { n?: number | null; w: number; still: boolean }) {
  const box = useRef<HTMLSpanElement>(null);
  const [high, setHigh] = useState(0);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const see = new ResizeObserver(() => setHigh(el.clientHeight));
    setHigh(el.clientHeight);
    see.observe(el);
    return () => see.disconnect();
  }, []);
  return (
    <span ref={box} className="relative min-h-0 w-full flex-1 overflow-hidden" aria-hidden="true">
      {high >= 20 && (
        <svg data-drawing width={w} height={high} className="absolute inset-x-0 mx-auto block" opacity={still ? 0.45 : 1}>
          <path d={standOf(n, w, high)} style={{ fill: "var(--cut)" }} />
        </svg>
      )}
    </span>
  );
}
