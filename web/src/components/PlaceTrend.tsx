// The power and the air of a place over time: a room, a rack, or everything. Power is added up
// over the devices whose BMC says; the air is the warmest inlet among them.
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { api, call } from "../api/client";
import { formatNumber, useT } from "../i18n";
import { lastOf } from "../lib/chart";
import { numberText } from "../lib/facts";
import { Chart, Legend, usePointer, type Frame, type Line } from "./Chart";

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
export function PlaceTrend({ place, hours, stacked }: { place: { room?: number; rack?: number }; hours: number; stacked?: boolean }) {
  const { t, locale } = useT();
  const q = usePlaceGraph(place, hours);
  const [at, setAt] = usePointer(hours);
  const g = q.data;
  const watts = useMemo<Line[]>(() => (g ? [{ key: "w", label: t("place.power"), avg: g.watts, tone: "main" }] : []), [g, t]);
  const inlet = useMemo<Line[]>(() => (g ? [{ key: "c", label: t("place.inlet"), avg: g.inlet_c, tone: "main" }] : []), [g, t]);
  if (!g || (lastOf(g.watts) === null && lastOf(g.inlet_c) === null)) return null;
  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const kw = (v: number, axis?: boolean) => (axis ? numberText(locale, v / 1000, 1) : `${numberText(locale, v / 1000, v < 10_000 ? 2 : 1)} kW`);
  const heat = (v: number, axis?: boolean) => (axis ? numberText(locale, v, 1) : `${numberText(locale, v, 1)} °C`);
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
        <Chart title={t("place.power")} frame={frame} lines={watts} format={kw} from0 at={at} onAt={setAt} />
      </div>
      <div className="min-w-0">
        <div className="mb-2 flex min-h-5 items-center">
          <Legend lines={inlet} at={at} format={(v) => heat(v)} />
        </div>
        <Chart title={t("place.inlet")} frame={frame} lines={inlet} format={heat} at={at} onAt={setAt} />
      </div>
    </div>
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
        {top > 0 && <span className="text-ink-3">{t("place.top", { kw: numberText(locale, top / 1000, 1) })}</span>}
      </div>
      <div className="px-5 pb-5">
        <PlaceTrend place={place} hours={24} />
      </div>
    </section>
  );
}
