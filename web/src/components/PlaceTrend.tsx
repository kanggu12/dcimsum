// The power and the air of a place over time: a room, a rack, the devices of a team, or everything. Power is what the PDUs of
// a rack measure when all of them do, or else its devices added up; the air is the warmest inlet among
// them, and of a rack a strip for each device, as which one it is is what is asked.
import { useQuery } from "@tanstack/react-query";
import { useContext, useEffect, useMemo, useRef, type ReactNode } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { formatNumber, useT, type Locale } from "../i18n";
import { lastOf } from "../lib/chart";
import { kwText, numberText } from "../lib/facts";
import { useHeat } from "../lib/heat";
import { heatOf } from "../lib/hues";
import { AsWide } from "../lib/match";
import { isOwn, lags, queryOf } from "../lib/range";
import { reveal } from "../lib/parts";
import { inOrder } from "../lib/text";
import { ErrorNote, ProblemLine } from "./Bits";
import { Chart, Legend, LimitNames, plotScale, usePointer, type Before, type Frame, type Limit, type Line } from "./Chart";
import { besideOf, ScaleKey, Strip } from "./Strip";
import { TimeBar, useRange, type Ranged } from "./TimeBar";

type RangeQuery = { hours?: number; from?: number; to?: number; fit?: boolean };
type PlaceOf = { room?: number; rack?: number; team?: number };

export function usePlaceGraph(place: PlaceOf, query: RangeQuery | number, enabled = true) {
  const q = typeof query === "number" ? { hours: query } : query;
  return useQuery({
    queryKey: ["graph", place, q],
    queryFn: () => call(api.GET("/graph", { params: { query: { room: place.room, rack: place.rack, team: place.team, ...q } } })),
    // Once an hour is the step of it: asked again now and then, not at every event.
    staleTime: 5 * 60_000,
    placeholderData: (last) => last,
    enabled,
  });
}

// unread is the first of some reads that failed with nothing to show for it. The pane then says so in its place: gone from
// the page without a word, it looked as if nothing had ever been measured.
export const unread = <Q extends { data?: unknown; error: unknown }>(...reads: Q[]): Q | undefined => reads.find((q) => q.error && !q.data);

// howRead says in a word or two what a place's power is of: the devices added up, or what the PDUs
// measured, which has all that has no BMC in it as well.
export function howRead(t: ReturnType<typeof useT>["t"], locale: Locale, g: Pick<S["PlaceGraph"], "devices" | "metered">, i: number, rack: boolean): string {
  const [n, metered] = [g.devices[i] ?? 0, g.metered[i] ?? 0];
  if (rack) return metered > 0 ? t("place.metered") : t("place.devices", { n: formatNumber(locale, n) });
  return [t("place.devices", { n: formatNumber(locale, n) }), metered > 0 && t("place.metered.racks", { n: formatNumber(locale, metered) })].filter(Boolean).join(", ");
}

// peakOf is the highest a place's power was: at one moment where that is known, and of an hour's
// average where only those are left.
export const peakOf = (g: Pick<S["PlaceGraph"], "watts" | "peak">) => Math.max(0, ...g.watts.map((w, i) => Math.max(w ?? 0, g.peak[i] ?? 0)));

// PlaceTrend is both as graphs side by side, or one over the other in a narrow pane. Nothing is
// drawn until something has been read.
// beside is what stands beside the power instead of the warmest inlet, under the same pointer, and
// height that of the power's graph, so that the times of the two stand in one line. budget is the
// power a rack may draw.
export function PlaceTrend({ place, ranged, stacked, height, beside, budget, plain }: {
  place: PlaceOf;
  // plain is without how many devices the sum is of, where there is room for one line only.
  plain?: boolean;
  // ranged is the time of the page; without it, it is the last day, and nothing can be dragged out.
  ranged?: Ranged;
  stacked?: boolean;
  height?: number;
  beside?: (p: { at: number | null; onAt: (i: number | null) => void }) => ReactNode;
  budget?: number | null;
}) {
  const { t, locale } = useT();
  const query = ranged ? queryOf(ranged.range) : { hours: 24 };
  const q = usePlaceGraph(place, query);
  const [at, setAt] = usePointer(ranged?.key ?? 24);
  const limits = useHeat();
  const wide = useContext(AsWide);
  const g = q.data;
  const lag = ranged?.compared && g && !q.isPlaceholderData ? lags[ranged.compared] : 0;
  const then = usePlaceGraph(place, lag ? { from: new Date(g!.from).getTime() - lag, to: new Date(g!.to).getTime() - lag } : 24, lag > 0);
  const watts = useMemo<Line[]>(() => (g ? [{ key: "w", label: t("place.power"), avg: g.watts, tone: "main" }] : []), [g, t]);
  const inlet = useMemo<Line[]>(() => (g ? [{ key: "c", label: t("place.inlet"), avg: g.inlet_c, tone: "main" }] : []), [g, t]);
  const before = useMemo(() => {
    const b = then.data;
    if (!lag || !b || then.isPlaceholderData || !ranged?.compared) return undefined;
    const label = t(`range.${ranged.compared}`);
    const frame: Frame = { from: new Date(b.from).getTime() + lag, step: b.step, count: b.count };
    return { watts: { frame, main: b.watts, label } as Before, inlet: { frame, main: b.inlet_c, label } as Before };
  }, [then.data, then.isPlaceholderData, lag, ranged?.compared, t]);
  if (!g) return null;
  if (lastOf(g.watts) === null && lastOf(g.inlet_c) === null) return ranged && (isOwn(ranged.range) || ranged.range.hours !== "24") ? <p className="text-ink-3">{t("trends.none")}</p> : null;
  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const kw = (v: number, axis?: boolean, exact?: boolean) => (exact ? numberText(locale, v / 1000) : kwText(locale, v)) + (axis ? "" : " kW");
  const heat = (v: number, axis?: boolean, exact?: boolean) => (axis ? numberText(locale, v, exact ? 2 : 1) : `${numberText(locale, v, 1)} °C`);
  // How many devices the sum is of: one that fell because fewer answered is not power saved.
  let i = at;
  if (i === null) for (i = g.count - 1; i > 0 && g.watts[i] == null; ) i--;
  const hours = g.step / 3_600_000;
  // How much of its budget it draws, at the pointer or in the last hour.
  const of = budget && g.watts[i] != null ? `, ${Math.round((100 * g.watts[i]!) / budget)}%` : "";
  const budgets: Limit[] = budget ? [{ value: budget, level: "critical", always: true, label: t("trends.limit.budget", { value: kw(budget) }) + of }] : [];
  const drag = { onSpan: ranged?.onSpan, onBack: ranged?.onBack };
  const quiet = q.isPlaceholderData ? "opacity-70 transition-opacity" : "";
  const column = `min-w-0 ${stacked ? "" : wide ? "row-span-2 grid grid-cols-[minmax(0,1fr)] grid-rows-subgrid" : "lg:row-span-2 lg:grid lg:grid-cols-[minmax(0,1fr)] lg:grid-rows-subgrid"}`;
  return (
    <div className={`grid gap-x-10 gap-y-5 ${quiet} ${stacked ? "" : wide ? "grid-cols-2 !gap-y-0" : "lg:grid-cols-2 lg:gap-y-0"}`}>
      {/* What the two are of may take two lines in one of them: the graphs begin and end on the same lines all the same. */}
      <div className={column}>
        <div className="mb-2 flex min-h-5 flex-wrap content-start items-center gap-x-4 gap-y-1">
          {/* Its points are averages: the last one is not what the rack draws this moment, which its
              own page and the plan say beside it. */}
          <Legend lines={watts} at={at} format={(v) => kw(v)} before={before?.watts} frame={frame} note={hours >= 1 ? t("place.average", { n: Math.round(hours) }) : undefined} />
          {at !== null && g.peak[at] != null && <span className="text-ink-3">{t("place.top", { kw: kwText(locale, g.peak[at]!) })}</span>}
          {!plain && <span className="text-ink-3">{howRead(t, locale, g, i, !!place.rack)}</span>}
          {budgets.length > 0 && <LimitNames limits={budgets} within={plotScale({ lines: watts, limits: budgets, form: "columns", from0: true, before: before?.watts, peak: g.peak })} />}
        </div>
        <Chart title={t("place.power")} form="columns" hue="watt" frame={frame} lines={watts} peak={g.peak} limits={budgets} format={kw} height={height} from0 at={at} onAt={setAt} before={before?.watts} {...drag} />
      </div>
      {beside ? (
        <div className={column}>{beside({ at, onAt: setAt })}</div>
      ) : (
        <div className={column}>
          <div className="mb-2 flex min-h-5 flex-wrap content-start items-center gap-x-4 gap-y-1">
            <Legend lines={inlet} at={at} format={(v) => heat(v)} before={before?.inlet} frame={frame} note={hours >= 1 ? t("place.highest", { n: Math.round(hours) }) : undefined} />
          </div>
          <Chart title={t("place.inlet")} height={height} form="line" hue="heat" warmth={{ low: 15, warm: limits.warm, hot: limits.hot }} frame={frame} lines={inlet} format={heat} at={at} onAt={setAt} before={before?.inlet} {...drag} />
        </div>
      )}
    </div>
  );
}

// ROWS is how many racks stand under each other at most: the warmest of more.
const ROWS = 14;

// useRackHeat is the warmest inlet of each rack over a time, the last day without one: a row for each
// of the warmest, in the order they stand in, and how many racks are left out. most is how many rows there is room for.
export function useRackHeat(racks: S["Rack"][], many: boolean, ranged?: Ranged, room?: number, most = ROWS) {
  const query = ranged ? queryOf(ranged.range) : { hours: 24 };
  const read = useQuery({
    queryKey: ["graph", "racks", "inlet", query, room ?? 0],
    queryFn: () => call(api.GET("/graph/racks", { params: { query: { measure: "inlet", room, ...query } } })),
    staleTime: 5 * 60_000,
    placeholderData: (last) => last,
  });
  const g = read.data;
  const rows = useMemo(() => {
    if (!g) return [];
    const of = new Map(racks.map((r) => [r.id, r]));
    const all = g.racks.flatMap((l) => {
      const r = of.get(l.rack_id);
      return r ? [{ key: String(r.id), label: many ? `${r.room_name} ${r.name}` : r.name, to: `/racks/${r.id}`, values: l.values, top: Math.max(...l.values.map((v) => v ?? 0)) }] : [];
    });
    // The warmest of them, in the order the racks stand in.
    return all
      .sort((a, b) => b.top - a.top)
      .slice(0, Math.min(ROWS, most))
      .sort((a, b) => inOrder(a.label, b.label));
  }, [g, racks, many, most]);
  return { g, failed: unread(read), rows, left: g ? g.racks.length - rows.length : 0, height: rows.length ? besideOf(rows.length) : undefined };
}

// RackHeat is those rows as strips. The name of a row leads to the rack, and a cell to the rack at that
// time: a few hours round it, as what led to it is what one goes there for. tall is how high the strips are with their axis.
// plain is for where little room is: how many racks are left out is said by who asks then.
export function RackHeat({ heat, at, onAt, ranged, tall, plain }: { heat: ReturnType<typeof useRackHeat>; at: number | null; onAt: (i: number | null) => void; ranged?: Ranged; tall?: number; plain?: boolean }) {
  const { t, locale } = useT();
  const go = useNavigate();
  const limits = useHeat();
  const { g, failed, rows, left } = heat;
  if (failed) return <ProblemLine error={failed.error} />;
  if (!g || rows.length === 0) return null;
  const warmth = { low: 15, warm: limits.warm, hot: limits.hot };
  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const text = (v: number) => `${numberText(locale, v, 1)} °C`;
  const around = (from: number, to: number) => {
    const pad = Math.max(0, 6 * 3_600_000 - (to - from)) / 2;
    return `from=${Math.round(from - pad)}&to=${Math.round(Math.min(Date.now(), to + pad))}`;
  };
  return (
    <>
      <div className="mb-2 flex min-h-5 flex-wrap content-start items-center gap-x-4 gap-y-1">
        <span className="text-ink-3">{t("place.racks")}</span>
        {at === null && !plain && <span className="text-ink-3">{t("place.highest", { n: Math.max(1, Math.round(g.step / 3_600_000)) })}</span>}
        <ScaleKey shade={(v) => heatOf(v, warmth)} from={15} to={limits.hot + 5} text={(v) => `${v} °C`} limits={[limits.warm, limits.hot]} />
        {left > 0 && !plain && (
          <Link to="/racks?sort=-inlet" className="ml-auto text-ink-3 hover:text-ink">
            {t("place.racks.more", { n: left })}
          </Link>
        )}
      </div>
      <Strip title={t("place.racks")} tall={tall ?? besideOf(rows.length)} frame={frame} rows={rows} shade={(v) => heatOf(v, warmth)} of={`${limits.warm} ${limits.hot}`} format={text} at={at} onAt={onAt} onSpan={ranged?.onSpan} onBack={ranged?.onBack} onCell={(rack, from, to) => void go(`/racks/${rack}?${around(from, to)}#trend`)} />
    </>
  );
}

// DevicesHeat is the air each device of a rack takes in, as strips from the top of the rack down: which
// one it is that is warm, and since when.
function DevicesHeat({ rack, ranged, at, onAt, heat }: { rack: number; ranged: Ranged; at: number | null; onAt: (i: number | null) => void; heat: S["RackDevicesGraph"] }) {
  const { t, locale } = useT();
  const go = useNavigate();
  const limits = useHeat();
  const warmth = { low: 15, warm: limits.warm, hot: limits.hot };
  const frame: Frame = { from: new Date(heat.from).getTime(), step: heat.step, count: heat.count };
  const rows = useMemo(() => heat.devices.map((d) => ({ key: String(d.id), label: d.name, to: `/devices/${d.id}/trends`, values: d.values, last: d.last })), [heat]);
  const around = (from: number, to: number) => `from=${Math.round(from - 2 * 3_600_000)}&to=${Math.round(Math.min(Date.now(), to + 2 * 3_600_000))}`;
  return (
    <>
      <div className="mb-2 flex min-h-5 flex-wrap content-start items-center gap-x-4 gap-y-1">
        <span className="text-ink-3">{t("place.each")}</span>
        <ScaleKey shade={(v) => heatOf(v, warmth)} from={15} to={limits.hot + 5} text={(v) => `${v} °C`} limits={[limits.warm, limits.hot]} />
      </div>
      <Strip key={rack} title={t("place.each")} tall={besideOf(rows.length)} frame={frame} rows={rows} shade={(v) => heatOf(v, warmth)} of={`${limits.warm} ${limits.hot}`} format={(v) => `${numberText(locale, v, 1)} °C`} at={at} onAt={onAt} onSpan={ranged.onSpan} onBack={ranged.onBack} onCell={(id, from, to) => void go(`/devices/${id}/trends?${around(from, to)}#heat`)} />
    </>
  );
}

// TrendPanel is the power and the air of a rack over a time in a pane of its own, with the highest power
// of that time beside its name: what the breakers have to carry. Where nothing was ever read there is
// no pane.
export function TrendPanel({ rack, budget, className = "" }: { rack: number; budget?: number | null; className?: string }) {
  const { t, locale } = useT();
  const ranged = useRange();
  const query = queryOf(ranged.range);
  const read = usePlaceGraph({ rack }, query);
  const g = read.data;
  const heat = useQuery({
    queryKey: ["graph", "devices", rack, "inlet", query],
    queryFn: () => call(api.GET("/racks/{id}/graph", { params: { path: { id: rack }, query: { measure: "inlet", ...query } } })),
    staleTime: 5 * 60_000,
    placeholderData: (last) => last,
  }).data;
  // Whether there is anything at all is asked once of all there is: a time without readings keeps the
  // pane, as it is where another time is chosen.
  const all = usePlaceGraph({ rack }, { hours: 4320, fit: true });
  const ever = all.data;
  const failed = unread(read, all);
  const box = useRef<HTMLElement>(null);
  const { hash } = useLocation();
  const ready = !!g && !!ever;
  useEffect(() => {
    if (ready && hash === "#trend") reveal(box.current, "start");
  }, [ready, hash]);
  if (!failed && (!g || !ever || (lastOf(ever.watts) === null && lastOf(ever.inlet_c) === null && lastOf(g.watts) === null && lastOf(g.inlet_c) === null))) return null;
  const top = g ? peakOf(g) : 0;
  const rows = heat?.devices.length ?? 0;
  return (
    <section ref={box} id="trend" className={`panel scroll-mt-16 ${className}`}>
      <div className="pane-head flex-wrap gap-x-5 gap-y-1.5 sm:py-3">
        <span className="flex flex-wrap items-baseline gap-x-5">
          <h2>{t("place.title")}</h2>
          {top > 0 && <span className="text-ink-3">{t("place.top", { kw: kwText(locale, top) })}</span>}
        </span>
        <div className="sm:ml-auto">
          <TimeBar ranged={ranged} compare />
        </div>
      </div>
      {failed ? (
        <ErrorNote bare error={failed.error} retry={() => failed.refetch()} />
      ) : (
        <div className="px-4 pt-1 pb-5 sm:px-5">
          <PlaceTrend place={{ rack }} ranged={ranged} budget={budget} height={rows > 1 ? besideOf(rows) : undefined} beside={heat && rows > 1 ? (p) => <DevicesHeat rack={rack} ranged={ranged} heat={heat} {...p} /> : undefined} />
        </div>
      )}
    </section>
  );
}
