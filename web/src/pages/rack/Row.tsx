// The row a rack stands in, or racks of any rows that were picked, drawn beside each other on one
// floor, so that a unit is at the same height in all of them: to see what the neighbors have free, to
// compare two of them, and to carry a device from one to another. The strip takes the whole width of
// the window, not only the page's, and scrolls sideways in itself; the scale of the units stays
// beside it.
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { ask } from "../../api/ask";
import { api, call, type S } from "../../api/client";
import { bayAt, Elevation, type Grip, type Moving, type Spot } from "../../components/Elevation";
import { RackDot } from "../../components/Health";
import { useT } from "../../i18n";
import { kwText, numberText } from "../../lib/facts";
import { useHeat } from "../../lib/heat";
import { fitRack, othersIn, type Face } from "../../lib/rackfit";
import { said, sumUp, type Said, type View } from "../../lib/rackview";
import { ofRack, type Kept } from "../../lib/reserve";
import { rowOf } from "../../lib/row";
import { tooHeavy, weightText } from "../../lib/weight";
import { useAllRacks } from "./Beside";
import type { Drawn, Over, Stand } from "./move";

type Device = S["Device"];
const none: Device[] = [];

// The least a rack of the row is wide, in pixels: a device's name beside its light and its unit; and
// a slim one its name alone, so that a whole row of a hall is in sight at once.
const LEAST = 224;
const SLIM = 110;
const GAP = 12;
// The widest one is drawn: two of them beside each other were each as wide as half a wall, and a slim
// one was not slim.
const MOST = 560;
const SLIM_MOST = 132;
// How wide a rack is where nothing is short: a row that has as much for each in the page's column
// does not reach over it. SCALE is the width of the units beside it.
const EASY = 300;
const SCALE = 28;

// useRoomRacks is the racks of a rack's room, as the steps to the racks beside it ask for them.
export const useRoomRacks = (room: number | undefined) =>
  useQuery({ queryKey: ["racks", { room }], queryFn: () => call(api.GET("/racks", { params: { query: { room_id: room! } } })), enabled: !!room }).data?.items;

// Beside is a rack of the row with its devices: undefined until they are there, and null when they
// could not be had.
export type Beside = { rack: S["Rack"]; devices: Device[] | null | undefined };

// useRow is the racks of a rack's row with their devices. Those of a rack are asked for when it
// first comes near the part of the row that is seen, or all of them when something is looked for.
// With others it is those racks beside this one instead, of whatever row and room.
export function useRow(rack: S["Rack"] | undefined, on: boolean, all: boolean, others: number[]) {
  const qc = useQueryClient();
  const mates = useRoomRacks(rack?.room_id);
  const chosen = others.join();
  const every = useAllRacks(on && !!chosen).data?.items;
  const racks = chosen ? every : mates;
  const row = useMemo(() => {
    if (!racks || !rack) return rack ? [rack] : [];
    return chosen ? [rack, ...chosen.split(",").flatMap((id) => racks.find((r) => r.id === Number(id)) ?? [])] : rowOf(racks, rack.id);
  }, [racks, rack, chosen]);
  const [near, setNear] = useState<ReadonlySet<number>>(new Set());
  const see = useCallback((id: number) => setNear((s) => (s.has(id) ? s : new Set(s).add(id))), []);
  const lists = useQueries({
    queries: row.map((r) => ({ ...ask.devicesOf(r.id), enabled: on && (all || near.has(r.id) || r.id === rack?.id) })),
    combine: useCallback((of: { data?: { items: Device[] }; error: unknown }[]) => of.map((q) => q.data?.items ?? (q.error ? null : undefined)), []),
  });
  const beside = useMemo<Beside[]>(() => row.map((r, i) => ({ rack: r, devices: lists[i] })), [row, lists]);
  const again = useCallback((id: number) => void qc.refetchQueries({ queryKey: ask.devicesOf(id).queryKey }), [qc]);
  return { beside, known: !!racks, alone: !!mates && !!rack && rowOf(mates, rack.id).length < 2, see, again };
}

// standsOf is the row as a move sees it. A rack whose devices are still to come takes a device all
// the same: what is in the way there is then the server's to say.
export const standsOf = (beside: Beside[]): Stand[] => beside.map(({ rack: r, devices }) => ({ id: r.id, name: r.name, height: r.height_u, devices: devices ?? none, limit: r.max_weight_kg }));

// overIn tells which rack of a strip a point of the window is over: past the last one it is that
// one, and between two the nearer.
export const overIn =
  (strip: HTMLElement | null, face: Face): Over =>
  (x, d) => {
    let best: { el: HTMLElement; off: number } | null = null;
    for (const el of strip?.querySelectorAll<HTMLElement>("[data-rack]") ?? []) {
      const b = el.getBoundingClientRect();
      const off = Math.max(b.left - x, x - b.right, 0);
      if (!best || off < best.off) best = { el, off };
    }
    if (!best) return null;
    const units = best.el.querySelector("[data-units]") ?? best.el;
    return { rack: Number(best.el.dataset.rack), bay: d.bays > 1 ? bayAt(units.getBoundingClientRect(), x, d.bays, face) : undefined };
  };

// into scrolls a strip to one of its racks: to its middle, or no further than it has to. It stops where a rack begins, so
// that none is cut at either side.
function into(strip: HTMLElement, rack: number, middle: boolean) {
  const mine = strip.querySelector<HTMLElement>(`[data-rack="${rack}"]`);
  if (!mine) return;
  const [left, right] = [mine.offsetLeft, mine.offsetLeft + mine.offsetWidth];
  const step = mine.offsetWidth + GAP;
  if (middle) strip.scrollLeft = Math.round((left + right - strip.clientWidth) / 2 / step) * step;
  else if (left < strip.scrollLeft) strip.scrollLeft = left;
  else if (right > strip.scrollLeft + strip.clientWidth) strip.scrollLeft = Math.ceil((right - strip.clientWidth) / step) * step;
}

// useWhole is how wide a rack is where they do not all go into the strip: as many whole ones as it holds share its width.
// Null where they all go in, and on a phone, which holds one: there the edge of the next says that there is more.
function useWhole(strip: React.RefObject<HTMLElement | null>, count: number, least: number): number | null {
  const [wide, setWide] = useState(0);
  useLayoutEffect(() => {
    const el = strip.current;
    if (!el) return;
    const measure = () => setWide(el.clientWidth);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [strip]);
  const fit = Math.floor((wide + GAP) / (least + GAP));
  return fit > 1 && count > fit ? Math.max(least, Math.floor((wide - (fit - 1) * GAP) / fit)) : null;
}

// useBleed is how far a box in the page's column has to reach over it on either side to be so many
// pixels wide, or as wide as the window with the page's own margins left. One that has room in the
// column stays in it, under the page's name.
function useBleed(box: React.RefObject<HTMLElement | null>, wide: number) {
  const [by, setBy] = useState({ left: 0, right: 0 });
  useLayoutEffect(() => {
    const column = box.current?.parentElement;
    if (!column) return;
    const measure = () => {
      const b = column.getBoundingClientRect();
      const side = Math.min(24, b.left);
      const over = Math.max(0, (wide - b.width) / 2);
      const left = Math.round(Math.min(over, b.left - side));
      const right = Math.round(Math.min(over, document.documentElement.clientWidth - b.right - side));
      setBy((was) => (was.left === left && was.right === right ? was : { left: Math.max(0, left), right: Math.max(0, right) }));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(document.documentElement);
    return () => ro.disconnect();
  }, [box, wide]);
  return by;
}

export function RackRow({
  beside,
  label,
  slim,
  current,
  face,
  view,
  uh,
  strip: ref,
  strips,
  picked,
  hits,
  drawn,
  carried,
  grip,
  see,
  again,
  kept,
  onKept,
  onPick,
  onToggle,
  onAdd,
}: {
  beside: Beside[];
  // kept is what is reserved in any rack, and onKept opens one of them.
  kept?: Kept[];
  onKept: (r: Kept) => void;
  // label is what they are together: a row, or racks that were picked.
  label: string;
  // slim draws them as narrow as their devices' names let them be.
  slim: boolean;
  current: number;
  face: Face;
  view: View;
  uh: number;
  strip: React.RefObject<HTMLDivElement | null>;
  // strips is the colour down the edge of a device's plate.
  strips: (d: Device) => string | undefined;
  picked: Set<number>;
  // hits is what was looked for, null when nothing was.
  hits: Set<number> | null;
  drawn: (rack: number) => Drawn;
  // carried is a device the keys carry, and the rack it would stand in.
  carried?: { id: number; rack: number };
  grip?: Grip;
  see: (rack: number) => void;
  again: (rack: number) => void;
  onPick: (d: Device) => void;
  onToggle?: (d: Device) => void;
  onAdd?: (rack: number, spot: Spot) => void;
}) {
  const height = Math.max(...beside.map((b) => b.rack.height_u));
  // The row opens with the rack the page is about in its middle, and goes to it again when the
  // page goes to another rack; not when the row itself changes.
  const known = beside.length;
  const least = slim ? SLIM : LEAST;
  const whole = useWhole(ref, beside.length, least);
  useLayoutEffect(() => {
    if (ref.current) into(ref.current, current, true);
  }, [ref, current, known, whole]);
  // What was looked for may be in a rack that is out of sight: the row goes to the first of them,
  // unless one is seen.
  const found = hits ? beside.filter((b) => b.devices?.some((d) => hits.has(d.id))).map((b) => b.rack.id) : [];
  const first = found.join();
  useEffect(() => {
    const el = ref.current;
    if (!el || !first) return;
    const b = el.getBoundingClientRect();
    const ids = first.split(",").map(Number);
    const seen = ids.some((id) => {
      const r = el.querySelector(`[data-rack="${id}"]`)?.getBoundingClientRect();
      return r && r.left >= b.left - 1 && r.right <= b.right + 1;
    });
    if (!seen) into(el, ids[0]!, true);
  }, [ref, first]);
  // Carried by the keys, a device is followed to the rack it would stand in, and has the focus
  // there once it is put down: the plate that had it is gone.
  const last = useRef<{ id: number; rack: number } | null>(null);
  const [carriedId, carriedTo] = [carried?.id, carried?.rack];
  useEffect(() => {
    if (!carriedId || !carriedTo || !ref.current) return;
    last.current = { id: carriedId, rack: carriedTo };
    into(ref.current, carriedTo, false);
  }, [ref, carriedId, carriedTo]);
  useEffect(() => {
    const to = last.current;
    if (carriedId || !to || document.activeElement !== document.body) return;
    const plate = ref.current?.querySelector<HTMLElement>(`[data-rack="${to.rack}"] [data-plate="${to.id}"]`);
    if (!plate) return;
    last.current = null;
    plate.focus({ preventScroll: true });
  });

  const all = useRef<HTMLDivElement>(null);
  const bleed = useBleed(all, SCALE + beside.length * ((slim ? SLIM_MOST : EASY) + GAP) - GAP);
  return (
    <div ref={all} className="flex" style={{ marginLeft: -bleed.left, marginRight: -bleed.right }} role="group" aria-label={label}>
      {/* The units, beside the strip and not in it: they stay while it scrolls. One pixel up for
          the frame each rack stands in, and the room of its scroll bar is under the floor. */}
      <div className="relative w-7 flex-none select-none" aria-hidden="true">
        <div className="absolute inset-x-0" style={{ top: HEADROOM + 1 }}>
          {Array.from({ length: height }, (_, i) => height - i).map((u) => (
            <div key={u} className="mono pr-1.5 text-right text-[11px] text-ink-3" style={{ height: uh, lineHeight: `${uh}px` }}>
              {u}
            </div>
          ))}
        </div>
      </div>
      <div ref={ref} data-strip="" className="relative min-w-0 flex-1 overflow-x-auto overflow-y-hidden pb-3">
        {/* The floor they all stand on. */}
        <div className="grid grid-flow-col border-b-2 border-line-2" style={{ gridAutoColumns: whole ? `${whole}px` : `minmax(${least}px, ${slim ? SLIM_MOST : MOST}px)`, columnGap: GAP, minWidth: beside.length * ((whole ?? least) + GAP) - GAP }}>
          {beside.map(({ rack, devices }) => {
            const { moving, ghosts } = drawn(rack.id);
            return (
              <RackInRow
                key={rack.id}
                rack={rack}
                devices={devices}
                slim={slim}
                current={rack.id === current}
                face={face}
                view={view}
                uh={uh}
                tall={height}
                strips={strips}
                picked={picked}
                hits={hits}
                moving={moving}
                ghosts={ghosts}
                grip={grip}
                see={see}
                again={again}
                kept={kept}
                onKept={onKept}
                onPick={onPick}
                onToggle={onToggle}
                onAdd={onAdd}
              />
            );
          })}
        </div>
      </div>
    </div>
  );
}

// The height of a rack's name and figures over it, in pixels.
const HEADROOM = 52;

// RackInRow is one rack of the row: its name, what it holds of the figure the view is about, and
// its face. It is drawn again only when something of it changes.
const RackInRow = memo(function RackInRow({
  rack,
  devices,
  slim,
  current,
  face,
  view,
  uh,
  tall,
  strips,
  picked,
  hits,
  moving,
  ghosts,
  grip,
  see,
  again,
  kept: all,
  onKept,
  onPick,
  onToggle,
  onAdd,
}: {
  kept?: Kept[];
  onKept: (r: Kept) => void;
  rack: S["Rack"];
  devices: Device[] | null | undefined;
  slim: boolean;
  current: boolean;
  face: Face;
  view: View;
  uh: number;
  // tall is the units of the tallest rack of the row.
  tall: number;
  strips: (d: Device) => string | undefined;
  picked: Set<number>;
  hits: Set<number> | null;
  moving: Moving | null;
  ghosts?: Device[];
  grip?: Grip;
  see: (rack: number) => void;
  again: (rack: number) => void;
  onPick: (d: Device) => void;
  onToggle?: (d: Device) => void;
  onAdd?: (rack: number, spot: Spot) => void;
}) {
  const { t, locale } = useT();
  const el = useRef<HTMLElement>(null);
  // Its devices are asked for once it is within half a window of being seen.
  useEffect(() => {
    if (devices !== undefined || !el.current) return;
    const eye = new IntersectionObserver((all) => all.some((x) => x.isIntersecting) && see(rack.id), { rootMargin: "0px 50%" });
    eye.observe(el.current);
    return () => eye.disconnect();
  }, [devices, see, rack.id]);
  const here = devices ?? none;
  const fit = useMemo(() => fitRack(rack.height_u, [...here, ...othersIn(rack.taken)]), [rack.height_u, rack.taken, here]);
  const byId = useMemo(() => new Map(here.map((d) => [d.id, d])), [here]);
  const kept = useMemo(() => ofRack(all, rack.id), [all, rack.id]);
  // What it would hold with the devices on their way to it, and without those on their way out.
  const sum = useMemo(() => {
    const coming = ghosts ?? none;
    return sumUp([...here.filter((d) => !moving?.away?.has(d.id) && !coming.some((g) => g.id === d.id)), ...coming]);
  }, [here, moving, ghosts]);
  const own = useMemo(() => sumUp(here), [here]);
  const heat = useHeat();
  const say = useCallback((d: Device): Said => said(view, d, own, t, heat), [view, own, t, heat]);
  const dim = useMemo(() => (hits ? (d: Device) => !hits.has(d.id) : undefined), [hits]);
  const over = tooHeavy(sum.kg, rack.max_weight_kg);
  const trouble = rack.status === "failed" ? null : own.critical > 0 ? "critical" : own.warning > 0 ? "warning" : null;
  // The figure the view is about, and the weight with the others: it is what says whether a rack
  // can take another machine where units are free.
  const figure =
    view === "power"
      ? sum.watts != null
        ? { text: rack.power_budget_w ? t("rack.power_of", { now: kwText(locale, sum.watts), budget: kwText(locale, rack.power_budget_w) }) : t("rack.power.now", { now: kwText(locale, sum.watts) }), bad: !!rack.power_budget_w && sum.watts > rack.power_budget_w }
        : null
      : view === "temp"
        ? sum.inlet != null
          ? { text: `${numberText(locale, sum.inlet, 1)} °C`, bad: false }
          : null
        : sum.kg != null || rack.max_weight_kg
          ? { text: weightText(locale, { kg: sum.kg ?? 0, unweighed: sum.unweighed }, rack.max_weight_kg), bad: over }
          : null;

  return (
    <section ref={el} data-rack={rack.id} className="flex min-w-0 flex-col" aria-label={rack.name}>
      <div className="flex flex-none flex-col justify-start" style={{ height: HEADROOM }}>
        <h2 className="flex min-w-0 items-center gap-2">
          <RackDot trouble={trouble} rack={rack} />
          <Link to={`/racks/${rack.id}${view === "model" ? "" : `?view=${view}`}`} className={`mono min-w-0 truncate hover:underline ${current ? "text-accent" : ""}`} aria-current={current ? "true" : undefined} title={rack.name}>
            {rack.name}
          </Link>
        </h2>
        <div className="flex items-baseline justify-between gap-2 text-xs whitespace-nowrap text-ink-2 tabular-nums">
          {/* A slim one has room for one of the two: what the view is about. */}
          {!(slim && figure && devices && (view === "power" || view === "temp" || view === "weight")) && <span>{t("rack.units", { used: rack.used_u, total: rack.height_u })}</span>}
          {figure && devices && (!slim || view === "power" || view === "temp" || view === "weight") && <span className={`truncate ${figure.bad ? "text-bad" : ""}`}>{figure.text}</span>}
        </div>
      </div>
      {/* A lower rack stands on the same floor. */}
      <div style={{ height: (tall - rack.height_u) * uh }} />
      {devices ? (
        <Elevation
          height={rack.height_u}
          fit={fit}
          devices={byId}
          face={face}
          uh={uh}
          compact={slim}
          scale="none"
          say={say}
          strip={strips}
          picked={picked}
          dim={dim}
          moving={moving}
          ghosts={ghosts}
          kept={kept}
          onKept={onKept}
          onPick={onPick}
          onToggle={onToggle}
          onAdd={onAdd ? (s) => onAdd(rack.id, s) : undefined}
          grip={grip}
          alive
        />
      ) : devices === null ? (
        <div className="cabinet flex flex-col items-center justify-center gap-3 rounded-xs border border-black/60 bg-[var(--bay)] px-3 text-center text-ink-2" style={{ height: rack.height_u * uh + 2 }}>
          {t("rack.row.failed")}
          <button type="button" className="btn btn-sm" onClick={() => again(rack.id)}>
            {t("action.retry")}
          </button>
        </div>
      ) : (
        <span aria-hidden="true" className="skeleton block" style={{ height: rack.height_u * uh + 2 }} />
      )}
    </section>
  );
});
