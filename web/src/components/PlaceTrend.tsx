// The power and the air of a place over time: a room, a rack, or everything. Power is added up
// over the devices whose BMC says; the air is the warmest inlet among them.
import { useQuery } from "@tanstack/react-query";
import { useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { formatNumber, useT } from "../i18n";
import { lastOf } from "../lib/chart";
import { kwText, numberText } from "../lib/facts";
import { useHeat } from "../lib/heat";
import { heatOf } from "../lib/hues";
import { inOrder } from "../lib/text";
import { Chart, Legend, usePointer, type Frame, type Line } from "./Chart";
import { ScaleKey, Strip, tallOf } from "./Strip";

export function usePlaceGraph(place: { room?: number; rack?: number }, hours: number) {
  return useQuery({
    queryKey: ["graph", place, hours],
    queryFn: () => call(api.GET("/graph", { params: { query: { room: place.room, rack: place.rack, hours } } })),
    // Once an hour is the step of it: asked again now and then, not at every event.
    staleTime: 5 * 60_000,
    placeholderData: (last) => last,
  });
}

// PlaceTrend is both as graphs side by side, or one over the other in a narrow pane. Nothing is
// drawn until something has been read.
// beside is what stands beside the power instead of the warmest inlet, under the same pointer, and
// height that of the power's graph, so that the times of the two stand in one line.
export function PlaceTrend({ place, hours, stacked, height, beside }: { place: { room?: number; rack?: number }; hours: number; stacked?: boolean; height?: number; beside?: (p: { at: number | null; onAt: (i: number | null) => void }) => ReactNode }) {
  const { t, locale } = useT();
  const q = usePlaceGraph(place, hours);
  const [at, setAt] = usePointer(hours);
  const limits = useHeat();
  const g = q.data;
  const watts = useMemo<Line[]>(() => (g ? [{ key: "w", label: t("place.power"), avg: g.watts, tone: "main" }] : []), [g, t]);
  const inlet = useMemo<Line[]>(() => (g ? [{ key: "c", label: t("place.inlet"), avg: g.inlet_c, tone: "main" }] : []), [g, t]);
  if (!g || (lastOf(g.watts) === null && lastOf(g.inlet_c) === null)) return null;
  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const kw = (v: number, axis?: boolean, exact?: boolean) => (exact ? numberText(locale, v / 1000) : kwText(locale, v)) + (axis ? "" : " kW");
  const heat = (v: number, axis?: boolean, exact?: boolean) => (axis ? numberText(locale, v, exact ? 2 : 1) : `${numberText(locale, v, 1)} °C`);
  // How many devices the sum is of: one that fell because fewer answered is not power saved.
  let i = at;
  if (i === null) for (i = g.count - 1; i > 0 && !g.devices[i]; ) i--;
  return (
    <div className={`grid gap-x-10 gap-y-5 ${stacked ? "" : "lg:grid-cols-2"}`}>
      <div className="min-w-0">
        <div className="mb-2 flex min-h-5 flex-wrap items-center gap-x-4 gap-y-1">
          <Legend lines={watts} at={at} format={(v) => kw(v)} />
          {/* Its points are averages: the last one is not what the rack draws this moment, which its
              own page and the plan say beside it. */}
          {at === null && <span className="text-ink-3">{t("place.average", { n: Math.max(1, Math.round(g.step / 3_600_000)) })}</span>}
          <span className="text-ink-3">{t("place.devices", { n: formatNumber(locale, g.devices[i] ?? 0) })}</span>
        </div>
        <Chart title={t("place.power")} form="columns" hue="watt" frame={frame} lines={watts} format={kw} height={height} from0 at={at} onAt={setAt} />
      </div>
      {beside ? (
        <div className="min-w-0">{beside({ at, onAt: setAt })}</div>
      ) : (
      <div className="min-w-0">
        <div className="mb-2 flex min-h-5 flex-wrap items-center gap-x-4 gap-y-1">
          <Legend lines={inlet} at={at} format={(v) => heat(v)} />
          {at === null && <span className="text-ink-3">{t("place.highest", { n: Math.max(1, Math.round(g.step / 3_600_000)) })}</span>}
        </div>
        <Chart title={t("place.inlet")} form="line" hue="heat" warmth={{ low: 15, warm: limits.warm, hot: limits.hot }} frame={frame} lines={inlet} format={heat} at={at} onAt={setAt} />
      </div>
      )}
    </div>
  );
}

// ROWS is how many racks stand under each other at most: the warmest of more.
const ROWS = 14;

// useRackHeat is the warmest inlet of each rack over the last day: a row for each of the warmest,
// in the order they stand in, and how many racks are left out.
export function useRackHeat(racks: S["Rack"][], many: boolean) {
  const g = useQuery({
    queryKey: ["graph", "racks", "inlet", 24],
    queryFn: () => call(api.GET("/graph/racks", { params: { query: { measure: "inlet", hours: 24 } } })),
    staleTime: 5 * 60_000,
  }).data;
  const rows = useMemo(() => {
    if (!g) return [];
    const of = new Map(racks.map((r) => [r.id, r]));
    const all = g.racks.flatMap((l) => {
      const r = of.get(l.rack_id);
      return r ? [{ key: String(r.id), label: many ? `${r.room_name} ${r.name}` : r.name, values: l.values, top: Math.max(...l.values.map((v) => v ?? 0)) }] : [];
    });
    // The warmest of them, in the order the racks stand in.
    return all
      .sort((a, b) => b.top - a.top)
      .slice(0, ROWS)
      .sort((a, b) => inOrder(a.label, b.label));
  }, [g, racks, many]);
  return { g, rows, left: g ? g.racks.length - rows.length : 0, height: rows.length ? Math.max(176, tallOf(rows.length)) : undefined };
}

// RackHeat is those rows as strips.
export function RackHeat({ heat, at, onAt }: { heat: ReturnType<typeof useRackHeat>; at: number | null; onAt: (i: number | null) => void }) {
  const { t, locale } = useT();
  const limits = useHeat();
  const { g, rows, left } = heat;
  if (!g || rows.length === 0) return null;
  const warmth = { low: 15, warm: limits.warm, hot: limits.hot };
  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const text = (v: number) => `${numberText(locale, v, 1)} °C`;
  return (
    <>
      <div className="mb-2 flex min-h-5 flex-wrap items-center gap-x-4 gap-y-1">
        <span className="text-ink-3">{t("place.racks")}</span>
        {at === null && <span className="text-ink-3">{t("place.highest", { n: Math.max(1, Math.round(g.step / 3_600_000)) })}</span>}
        <ScaleKey shade={(v) => heatOf(v, warmth)} from={15} to={limits.hot + 5} text={(v) => `${v} °C`} limits={[limits.warm, limits.hot]} />
        {left > 0 && (
          <Link to="/racks?sort=-inlet" className="ml-auto text-ink-3 hover:text-ink">
            {t("place.racks.more", { n: left })}
          </Link>
        )}
      </div>
      <Strip title={t("place.racks")} frame={frame} rows={rows} shade={(v) => heatOf(v, warmth)} of={`${limits.warm} ${limits.hot}`} format={text} at={at} onAt={onAt} />
    </>
  );
}

// TrendPanel is the last day of a place in a pane of its own, with the highest power of the day
// beside its name: what the breakers have to carry. Where nothing is read there is no pane.
export function TrendPanel({ place, className = "" }: { place: { room?: number; rack?: number }; className?: string }) {
  const { t, locale } = useT();
  const g = usePlaceGraph(place, 24).data;
  if (!g || (lastOf(g.watts) === null && lastOf(g.inlet_c) === null)) return null;
  const top = Math.max(...g.watts.map((w) => w ?? 0));
  return (
    <section className={`panel ${className}`}>
      <div className="pane-head">
        <h2>{t("place.title")}</h2>
        <span className="text-ink-3">{t("place.day")}</span>
        {top > 0 && <span className="text-ink-3">{t("place.top", { kw: kwText(locale, top) })}</span>}
      </div>
      <div className="px-5 pb-5">
        <PlaceTrend place={place} hours={24} />
      </div>
    </section>
  );
}
