// How things are now, for who looks up from their work: the room in the middle as it stands, at its left how long all has been
// well and what goes up and down, at its right what is wrong, the worst first, and under it what has just happened. What
// stays the same for hours, as how full the racks are, is on the dashboard.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { api, call, type S } from "../../api/client";
import { ask } from "../../api/ask";
import { HealthDot } from "../../components/Health";
import { Day, Figure, Parts, Warm } from "../../components/Mini";
import { peakOf, usePlaceGraph } from "../../components/PlaceTrend";
import { useT } from "../../i18n";
import { duration, kwText } from "../../lib/facts";
import { faultName, ofIssue } from "../../lib/health";
import { useHeat } from "../../lib/heat";
import { useSize } from "../../lib/size";
import type { Frame } from "./frame";
import { HallStage } from "./HallStage";
import { Issues } from "./Issues";

// How long a room is in the middle before the next, in ms.
const STAY = 55_000;

export type At = { room: number; rack: number };

export function Situation({ o, frame, rooms, racks, issues, at, card }: { o: S["Overview"]; frame: Frame; rooms: S["Room"][]; racks: S["Rack"][]; issues?: { items: S["Issue"][]; total: number }; at: At | null; card?: ReactNode }) {
  const { kind, halls } = frame;
  const drawn = rooms.filter((r) => racks.some((k) => k.room_id === r.id)).map((r) => r.id);
  const shown = useTurns(drawn, halls, at?.room);
  const middle = (
    <div className="relative grid min-h-0 min-w-0 gap-5" style={{ gridTemplateColumns: `repeat(${Math.max(1, shown.length)}, minmax(0, 1fr))` }}>
      {shown.map((id) => (
        <HallStage key={id} id={id} at={at?.room === id ? at.rack : null} by={frame.by} tall={kind === "tall"} />
      ))}
      {card}
    </div>
  );
  if (kind === "tall")
    return (
      <div className="grid h-full grid-rows-[minmax(0,9fr)_auto_minmax(0,7fr)_auto] gap-5">
        {middle}
        <Standing o={o} racks={racks} form="row" most={4} />
        <Issues of={issues} />
        <Lately issues={issues} />
      </div>
    );
  if (kind === "small")
    return (
      <div className="grid h-full grid-cols-[minmax(0,13fr)_minmax(0,8fr)] gap-5">
        {middle}
        <div className="flex min-h-0 min-w-0 flex-col gap-5">
          <Standing o={o} racks={racks} form="row" most={3} />
          <div className="grid min-h-0 flex-1">
            <Issues of={issues} />
          </div>
        </div>
      </div>
    );
  const side = kind === "ultra" ? "grid-cols-[440px_minmax(0,1fr)_560px]" : frame.w > 2200 ? "grid-cols-[440px_minmax(0,1fr)_580px]" : "grid-cols-[372px_minmax(0,1fr)_500px]";
  return (
    <div className="grid h-full grid-rows-[minmax(0,1fr)_auto] gap-5">
      <div className={`grid min-h-0 gap-5 ${side}`}>
        <Standing o={o} racks={racks} form="column" most={5} roomy={frame.h > 1250} />
        {middle}
        <Issues of={issues} />
      </div>
      <Lately issues={issues} />
    </div>
  );
}

// useTurns is which rooms are in the middle now: as many as there is room for, one set after the other, and the one that
// something has happened in for as long as that is looked at.
function useTurns(ids: number[], halls: number, held?: number): number[] {
  const sets = Math.max(1, Math.ceil(ids.length / halls));
  const [n, setN] = useState(0);
  useEffect(() => {
    if (held != null || sets < 2) return;
    const id = window.setInterval(() => setN((x) => x + 1), STAY);
    return () => window.clearInterval(id);
  }, [held, sets]);
  // Looked at, its room is the one that goes on turning afterwards.
  const at = held != null ? ids.indexOf(held) : -1;
  const set = at >= 0 ? Math.floor(at / halls) : n % sets;
  useEffect(() => {
    if (at >= 0) setN(Math.floor(at / halls));
  }, [at, halls]);
  // The last of them are filled up from the first, so that a wide screen has no gap.
  const from = Math.min(set * halls, Math.max(0, ids.length - halls));
  return ids.slice(from, from + halls);
}

// Standing is how it has been going: each a figure with its picture, one under the other beside the room, or in a row.
function Standing({ o, racks, form, most, roomy = false }: { o: S["Overview"]; racks: S["Rack"][]; form: "column" | "row"; most: number; roomy?: boolean }) {
  const { t, locale } = useT();
  const limits = useHeat();
  const now = useMinute();
  const day = usePlaceGraph({}, 24).data;
  const graph = useQuery({ queryKey: ["issues", "graph", "display"], queryFn: () => call(api.GET("/issues/graph", { params: { query: { hours: 24 } } })), refetchInterval: 5 * 60_000 }).data;
  const ended = useQuery(ask.issues({ state: "closed", level: "critical", limit: 1 })).data?.items[0];
  // All that are open, also those that somebody has said they know of: until the last is over it is not calm.
  const critical = useQuery(ask.issues({ state: "open", level: "critical", limit: 500 })).data?.items ?? [];
  const oldest = critical.reduce<string | null>((a, i) => (a === null || i.opened_at < a ? i.opened_at : a), null);
  const since = oldest ?? ended?.closed_at ?? null;
  const warmest = racks.reduce<S["Rack"] | null>((a, r) => (r.stats?.inlet_max_c != null && (a === null || r.stats.inlet_max_c > a.stats!.inlet_max_c!) ? r : a), null);
  const inlet = o.inlet_max_c ?? warmest?.stats?.inlet_max_c;
  const top = day ? peakOf(day) : 0;
  const sum = (v?: number[]) => (v ?? []).reduce((a, b) => a + b, 0);
  const began = graph?.critical.map((n, i) => n + graph.warning[i]!) ?? [];
  const answering = Math.max(0, o.collected - o.failing);
  const column = form === "column";
  // On a large screen the pictures have a line of their own, and are as high as they can be read from afar.
  const high = roomy ? 84 : 36;
  const big = column ? "text-[42px] leading-[50px]" : "text-[32px] leading-10";
  const cells = [
    <Cell key="calm" label={t(critical.length ? "display.critical_for" : "display.calm_for")}>
      <span className={`readout block whitespace-nowrap ${column ? "text-[34px] leading-[50px]" : "text-[24px] leading-10"}`}>{since ? duration(locale, Math.max(60, Math.round((now - Date.parse(since)) / 60_000) * 60)) : "-"}</span>
    </Cell>,
    o.watts > 0 && (
      <Cell key="power" roomy={roomy} label={t("place.power")} more={column && top > 0 ? t("place.top", { kw: kwText(locale, top) }) : undefined} picture={column && day && <Day values={day.watts} form="columns" hue="watt" height={high} />}>
        <Figure value={o.watts / 1000} unit="kW" digits={1} className={big} />
      </Cell>
    ),
    inlet != null && (
      <Cell key="inlet" roomy={roomy} label={t("overview.inlet")} more={column ? warmest?.name : undefined} picture={column && <Warm value={inlet} warmth={{ low: 15, warm: limits.warm, hot: limits.hot }} text={(v) => `${v}°`} />}>
        <Figure value={inlet} unit="°C" digits={1} className={big} />
      </Cell>
    ),
    o.collected > 0 && (
      <Cell
        key="answers"
        roomy={roomy}
        label={t("display.answering")}
        more={t("display.of", { n: o.collected })}
        picture={
          column && (
            <Parts
              height={roomy ? 40 : 22}
              parts={[
                { key: "ok", value: answering, label: t("display.answering"), colour: "var(--fine)" },
                { key: "failing", value: o.failing, label: t("display.silent"), colour: "var(--bad-dot)" },
              ]}
            />
          )
        }
      >
        <Figure value={answering} className={big} />
      </Cell>
    ),
    graph && (
      <Cell key="day" roomy={roomy} label={t("display.day")} more={t("display.ended", { n: sum(graph.closed) })} picture={column && <Day values={began} form="columns" height={high} />}>
        <Figure value={sum(began)} className={big} />
      </Cell>
    ),
  ].filter(Boolean);
  return <section className={`panel min-h-0 min-w-0 overflow-hidden ${column ? `grid ${roomy ? "grid-rows-[minmax(0,3fr)] auto-rows-[minmax(0,5fr)]" : "auto-rows-[minmax(0,1fr)]"}` : "grid auto-cols-[minmax(max-content,1fr)] grid-flow-col"}`}>{cells.slice(0, most)}</section>;
}

function Cell({ label, more, roomy, picture, children }: { label: string; more?: string; roomy?: boolean; picture?: ReactNode; children: ReactNode }) {
  return (
    <div data-cell className="flex min-h-0 min-w-0 flex-col justify-center gap-1 border-line-soft px-7 py-4 not-last:border-b in-[.grid-flow-col]:px-4 in-[.grid-flow-col]:not-last:border-r in-[.grid-flow-col]:not-last:border-b-0">
      <span className="flex items-baseline gap-3 text-[18px] leading-7 whitespace-nowrap">
        <span className="truncate text-ink-2">{label}</span>
        {more && <span className="ml-auto flex-none text-ink-3">{more}</span>}
      </span>
      {/* Beside each other, where there is no room for the picture on a line of its own. */}
      <span className={roomy ? "grid gap-5" : "flex items-center gap-7"}>
        <span className="flex h-10 flex-none items-center">{children}</span>
        {picture && <span className="block min-w-0 flex-1">{picture}</span>}
      </span>
    </div>
  );
}

// Lately is what has just begun and what is over, the last first, as many as go beside each other.
const WIDE = 330;
function Lately({ issues }: { issues?: { items: S["Issue"][] } }) {
  const { t, locale, tz } = useT();
  const over = useQuery(ask.issues({ state: "closed", limit: 12 })).data?.items ?? [];
  const [box, { w }] = useSize<HTMLUListElement>();
  const n = Math.max(1, Math.floor(w / WIDE));
  const all = [...(issues?.items ?? []).map((i) => ({ i, at: i.opened_at, over: false })), ...over.flatMap((i) => [{ i, at: i.closed_at!, over: true }, { i, at: i.opened_at, over: false }])]
    .sort((a, b) => (a.at < b.at ? 1 : -1))
    .slice(0, n);
  const clock = new Intl.DateTimeFormat(locale === "ko" ? "ko-KR" : "en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hour12: false });
  return (
    <section className="panel flex h-[108px] min-w-0 items-stretch overflow-hidden" aria-label={t("display.lately")}>
      <ul ref={box} className="grid min-w-0 flex-1 auto-cols-[minmax(0,1fr)] grid-flow-col">
        {all.map(({ i, at, over }) => (
          <li key={`${i.id} ${over}`} className="flex min-w-0 flex-col justify-center border-line-soft px-7 not-last:border-r [animation:fade-in_600ms_ease-out]">
            <span className="flex items-center gap-3 text-[18px] leading-7 whitespace-nowrap">
              <time className="tabular-nums text-ink-2">{clock.format(new Date(at))}</time>
              <span className="display-mark">{over ? <span className="dot dot-ok" /> : <HealthDot state={i.level} />}</span>
              <span className={over ? "text-ink-2" : "text-ink"}>{t(over ? "display.over" : "display.began")}</span>
            </span>
            <span className="flex min-w-0 items-baseline gap-3 text-[20px] leading-8">
              <span className="flex-none font-semibold">{ofIssue(i)}</span>
              <span className="truncate text-ink-2">{faultName(t, i.code)}</span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

// useMinute is the time, as it goes on by the minute.
function useMinute(): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 20_000);
    return () => window.clearInterval(id);
  }, []);
  return now;
}
