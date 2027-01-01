// The top of a device's page: what is wrong with it, and how it is doing at this moment, each
// number in the form that fits it: a dial for the processor, blocks for memory, a column for each
// GPU, a scale with its limits for the air.
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { useEffect, useRef, type CSSProperties, type ReactNode } from "react";
import { Link, useLocation } from "react-router";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Swatch } from "../../components/Chart";
import { AckButton, AckedBy, FaultText, HealthDot } from "../../components/Health";
import { ReportOf, useReports } from "../../components/Reports";
import { ReturnOf } from "../../components/Returns";
import { can } from "../../components/Header";
import { useLimit } from "../../components/Limits";
import { Blocks, Cards, Day, Dial, Few, Figure, Fills, Two, Warm } from "../../components/Mini";
import { NodeDot, NodeReason } from "../../components/NodeState";
import { Tickets } from "../../components/Tickets";
import { useT } from "../../i18n";
import { faultLine, issuePath } from "../../lib/health";
import { lastOf, type Values } from "../../lib/chart";
import { kwText, withUnit } from "../../lib/facts";
import { carriedNow, ownPorts } from "../../lib/traffic";
import { bits, bytes } from "../../lib/format";
import { reveal } from "../../lib/parts";
import { inOrder } from "../../lib/text";
import { systemWay, ways } from "../../lib/ways";
import { Since, useDevice, useFacts } from "./parts";
import { bankCell, probeCells } from "./probes";
import { numberWriter } from "../../lib/writers";
import { slat } from "../../lib/slat";

// useGraph is the readings of some metrics of a device over the last hours.
export function useGraph(id: number, hours: number, metric: readonly string[], keep = false) {
  return useQuery({
    queryKey: ["device", id, "graph", hours, ...metric],
    queryFn: () => call(api.GET("/devices/{id}/graph", { params: { path: { id }, query: { hours, metric: [...metric] } } })),
    // Another range is drawn in the frame of the last one until it has come.
    placeholderData: keep ? (last) => last : undefined,
  });
}

// useRanged is those over any time, and useTimeline how the device answered in it.
export function useRanged(id: number, query: RangeQuery, metric: readonly string[], enabled = true) {
  return useQuery({
    queryKey: ["device", id, "graph", query, ...metric],
    queryFn: () => call(api.GET("/devices/{id}/graph", { params: { path: { id }, query: { ...query, metric: [...metric] } } })),
    placeholderData: (last) => last,
    enabled,
  });
}

export function useTimeline(id: number, query: RangeQuery) {
  return useQuery({
    queryKey: ["device", id, "timeline", query],
    queryFn: () => call(api.GET("/devices/{id}/timeline", { params: { path: { id }, query } })),
    placeholderData: (last) => last,
  });
}

// useForecast is when its file systems are full. It turns with the week behind it, not with a reading.
export function useForecast(id: number, enabled = true) {
  return useQuery({
    queryKey: ["forecast", id],
    queryFn: () => call(api.GET("/devices/{id}/forecast", { params: { path: { id } } })),
    staleTime: 10 * 60_000,
    enabled,
  });
}

type RangeQuery = { hours?: number; from?: number; to?: number; fit?: boolean };

// Issues are the faults open on the device, the worst first, each with the way to the part it is
// about and to say that someone knows of it.
function Issues() {
  const { t, locale } = useT();
  const { device: d, operator } = useDevice();
  // Who has seen one, and the note they left: kept with the list of all of them.
  const seen = useQuery({
    queryKey: ["issues", "device", d.id],
    queryFn: () => call(api.GET("/issues", { params: { query: { device: d.id, limit: 200 } } })),
    enabled: d.issues.some((i) => i.acked),
  }).data?.items;
  const reports = useReports(operator && d.issues.length > 0);
  if (d.issues.length === 0) return null;
  return (
    // Each row draws the line at its foot, and the last one's falls outside the pane and is cut
    // where nothing comes under the list: a pane of issues alone ends at its last row, as one of
    // rows of a table does.
    // From a tablet on they are columns, so that keys and times begin under each other.
    <ul className="-mb-px border-t border-line-soft sm:grid sm:grid-cols-[auto_minmax(0,1fr)_auto_minmax(0,auto)_auto_auto]" aria-label={t("issues.here", { n: d.issues.length })}>
      {d.issues.map((i) => {
        const said = i.acked ? seen?.find((x) => x.id === i.id) : undefined;
        return (
          <li key={i.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft px-4 py-2 sm:col-span-full sm:grid sm:min-h-10 sm:grid-cols-subgrid sm:py-1.5 sm:px-5">
            <HealthDot state={i.level} />
            {/* On a phone the fault has the line for itself, and who can do what stands under it. */}
            <Link to={issuePath(d.id, i, d)} className={`group flex min-w-0 flex-1 items-center gap-1 max-sm:basis-[calc(100%-20px)] ${i.acked ? "text-ink-2" : ""}`}>
              <FaultText fault={i} />
              <ChevronRight size={14} className="flex-none text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
            </Link>
            <Tickets list={i.tickets} className="max-sm:order-last max-sm:ml-5 max-sm:basis-full sm:col-start-3" />
            {said && (
              <span className="min-w-0 max-sm:order-last max-sm:basis-full sm:col-start-4 sm:max-w-[320px] sm:truncate">
                <AckedBy issue={said} />
              </span>
            )}
            <Since at={i.opened_at} className="flex-none text-ink-3 max-sm:mr-auto max-sm:ml-5 sm:col-start-5" />
            {operator && (
              <span className="flex items-center gap-2.5 sm:col-start-6 sm:justify-self-end">
                <ReportOf issue={i.id} of={reports} start />
                <ReturnOf device={d.id} issue={i} />
                <AckButton id={i.id} acked={i.acked} what={`${d.name}, ${faultLine(t, locale, i)}`} />
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}

// Nodes is what the clusters say of the device: a line for each, with its state, why, who said so
// and since when. One that stopped answering says what it said last, and when that was.
function Nodes() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const { hash } = useLocation();
  const list = useRef<HTMLUListElement>(null);
  // A fault a cluster reported leads here.
  useEffect(() => {
    // In the first pane, and most often in sight already: brought to the middle, it pushed the name of the device out of it.
    if (hash === "#nodes") reveal(list.current, "nearest");
  }, [hash]);
  if (d.nodes.length === 0) return null;
  return (
    <ul ref={list} id="nodes" className="border-t border-line-soft" aria-label={t("detail.nodes")}>
      {d.nodes.map((n) => (
        <li key={`${n.cluster_id} ${n.node}`} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-t border-line-soft px-4 py-3 first:border-t-0 sm:px-5">
          <NodeDot state={n.state} />
          <span className="min-w-0 flex-1">
            <Link to={`/clusters?cluster=${n.cluster_id}&q=${encodeURIComponent(n.node)}`} className="font-medium hover:underline">
              {n.cluster}
            </Link>
            {/* The node has a name of its own only where it is not the device's. */}
            {n.node !== d.name && <span className="ml-2 text-ink-3">{t("detail.node.as", { node: n.node })}</span>}
            <span className={`ml-2 ${n.stale ? "text-ink-2" : n.state === "down" ? "text-bad" : n.state === "firing" ? "text-warn" : ""}`}>{t(`node.state.${n.state}`)}</span>
            <NodeReason node={n} className="ml-2 text-ink-2 max-sm:ml-0 max-sm:block" />
          </span>
          <span className="flex-none text-ink-3">{n.stale ? <span className="text-warn"><Ago at={n.answered_at} say={(at) => t("detail.node.stale", { at })} /></span> : <Since at={n.since} />}</span>
        </li>
      ))}
    </ul>
  );
}

// The kinds that are read over SNMP by the lists of their makers.
const bySNMP = new Set(["pdu", "ups", "cooling", "sensor"]);

// The metrics behind the tiles, all in one question.
const behind = ["cpu.busy", "memory.used", "filesystem.used", "gpu.busy", "gpu.temp", "net.rx", "net.tx", "power.draw", "temp.inlet"];
const behindPDU = [...behind, "temp.sensor", "humidity"];
const behindPlant = ["ups.charge", "ups.runtime", "ups.load", "ups.output", "ups.battery", "cooling.supply", "cooling.return", "cooling.fan", "cooling.output", "temp.sensor", "humidity"];

// GPU_COLD and COLD are what no card and no room is colder than, where the shades of heat begin.
const GPU_COLD = 25;
const COLD = 15;

// Cell is one thing the device says of itself: its name, the number, and its picture in the form
// that fits it.
export type Cell = { key: string; to: string; label: string; level?: string; value: ReactNode; more?: ReactNode; picture: ReactNode; wide?: boolean };

// rowsOf puts the cells in rows with no hole at the end of one. The GPUs of a machine take half a
// row, as they are drawn card by card; the others share what is left evenly.
export function rowsOf<T extends { wide?: boolean }>(cells: T[]): { cell: T; span: number }[] {
  const wide = cells.find((c) => c.wide);
  const rest = cells.filter((c) => c !== wide);
  const n = rest.length;
  const even = (list: T[], room = 12) => list.map((cell) => ({ cell, span: Math.floor(room / list.length) }));
  if (!wide) {
    const first = n <= 4 ? n : Math.ceil(n / 2);
    return [...even(rest.slice(0, first)), ...even(rest.slice(first))];
  }
  // Two beside the GPUs at most, and those above them up to four in a row.
  const beside = n <= 2 ? n : n === 3 ? 0 : n - Math.min(4, n - 1);
  const above = rest.slice(0, n - beside);
  return [...even(above), { cell: wide, span: beside ? 6 : 12 }, ...even(rest.slice(n - beside), 6)];
}

// doubled is which of the cells take both columns where there are two: a wide one, and the first of an odd number of the
// others, so that none stands alone in its line.
export function doubled(cells: readonly { wide?: boolean }[]): boolean[] {
  const out = cells.map((c) => !!c.wide);
  for (let i = 0; i < cells.length; i++) {
    if (cells[i]!.wide) continue;
    let end = i;
    while (end < cells.length && !cells[end]!.wide) end++;
    out[i] = (end - i) % 2 === 1;
    i = end;
  }
  return out;
}

// Now is how the device is doing: a cell for each thing there is a reading of.
export function Now() {
  const ctx = useT();
  const { t, locale } = ctx;
  const { device: d, me } = useDevice();
  const facts = useFacts(d.id);
  const limit = useLimit(d.id);
  const o = d.observed;
  const plant = d.kind === "ups" || d.kind === "cooling" || d.kind === "sensor";
  const graph = useGraph(d.id, 24, plant ? behindPlant : d.kind === "pdu" ? behindPDU : behind);
  const forecast = useForecast(d.id, !plant && o.disk_used != null);
  const fact = (k: string) => facts.data?.facts.find((f) => f.key === k)?.value;
  const all = (metric: string) => graph.data?.lines.filter((l) => l.metric === metric) ?? [];
  const line = (metric: string): Values => all(metric)[0]?.avg ?? [];
  // What all the ports carry together.
  const ports = (metric: string) => ownPorts(all(metric), fact("net.interfaces"));
  const sum = (metric: string): Values | undefined => {
    const lines = ports(metric);
    if (!lines.length) return undefined;
    return lines[0]!.avg.map((_, i) => {
      const at = lines.map((l) => l.avg[i]).filter((v): v is number => v != null);
      return at.length ? at.reduce((a, b) => a + b, 0) : null;
    });
  };
  // A cell whose reading has a fault open carries the fault's light.
  const worst = (...codes: string[]) => {
    const l = d.issues.filter((i) => codes.includes(i.code)).map((i) => i.level);
    return l.includes("critical") ? "critical" : l[0];
  };
  const pct = (v: number) => `${Math.round(v)}%`;
  const num = (v: number, digits = 1) => numberWriter(locale === "ko" ? "ko-KR" : "en-US", { maximumFractionDigits: digits }).format(v);
  const most = (v: Values) => v.reduce<number | null>((a, x) => (x != null && (a === null || x > a) ? x : a), null);
  // The highest of the last day, beside a number of now.
  const peak = (v: Values, text: (n: number) => string) => {
    const top = most(v);
    return top === null ? null : t("now.peak", { v: text(top) });
  };
  const watts = (v: number) => withUnit(locale, Math.round(v), "watts");
  const celsius = (v: number) => withUnit(locale, v, "celsius");

  // A day nothing was read on leaves no hole in its cell; while it is fetched its place is kept.
  const day = (v: Values, drawn: ReactNode) => (graph.data && most(v) === null ? null : drawn);

  const cells: Cell[] = [];
  // What it said before it stopped answering stands in no cell: the graphs have it, with its time.
  const live = !o.reading_stale;
  if (live && o.cpu_busy != null) {
    const cores = fact("cpu.cores");
    cells.push({
      key: "cpu", to: "cpu", label: t("now.cpu"), value: null,
      picture: (
        // The rules of the dial end 4 px over the foot of its box, and the day 2 px over its own: both
        // are let down to where the pictures of the other cells end.
        <div className="flex items-end gap-5">
          <div className="-mb-1 flex-none">
            <Dial share={o.cpu_busy} size={136}>
              <Figure value={Math.round(o.cpu_busy)} unit="%" />
            </Dial>
          </div>
          <div className="-mb-0.5 min-w-0 flex-1">
            <p className="text-ink-2">{o.load_1m != null && (typeof cores === "number" ? t("now.load", { load: num(o.load_1m), cores }) : t("now.load_only", { load: num(o.load_1m) }))}</p>
            <p className="mb-2 text-ink-3">{peak(line("cpu.busy"), pct)}</p>
            {day(line("cpu.busy"), <Day values={line("cpu.busy")} form="area" min={0} max={100} height={40} />)}
          </div>
        </div>
      ),
    });
  }
  if (live && o.memory_used != null) {
    const used = fact("memory.used_bytes");
    const total = fact("memory.total_bytes");
    cells.push({
      key: "memory", to: "memory", label: t("now.memory"), level: worst("memory"), value: <Figure value={Math.round(o.memory_used)} unit="%" />,
      more: typeof used === "number" && typeof total === "number" && t("now.of", { used: bytes(used), total: bytes(total) }),
      picture: <Blocks share={o.memory_used} limit={limit("memory_warning_percent")} rows={5} />,
    });
  }
  if (live && o.disk_used != null) {
    // The fullest first: up to three, which is what a machine usually has.
    const disks = all("filesystem.used")
      .map((l) => ({ key: l.label, label: l.label, share: l.last ?? lastOf(l.avg) ?? 0 }))
      .sort((a, b) => b.share - a.share);
    const shown = disks.length ? disks : [{ key: o.disk_mount, label: o.disk_mount, share: o.disk_used }];
    // The first to be full, going on as it does, when that is near enough to do something about.
    const full = forecast.data?.items.find((f) => f.full_at);
    const left = full ? Math.floor((Date.parse(full.full_at!) - Date.now()) / 86_400_000) : Infinity;
    cells.push({
      key: "disk", to: "memory", label: t("now.disk"), level: worst("filesystem"), value: <Figure value={Math.round(o.disk_used)} unit="%" />,
      more: left <= 90 ? t(left < 1 ? "trends.full.today" : "trends.full", { mount: full!.mount, n: left }) : shown.length > 2 ? t("now.disks", { n: shown.length }) : undefined,
      picture: <Fills rows={shown.slice(0, 2)} limit={limit("disk_warning_percent")} />,
    });
  }
  const rx = sum("net.rx");
  const tx = sum("net.tx");
  // The traffic is from the way the ports are read by, which for most switches is SNMP.
  const told = systemWay(d) === "snmp" ? !o.snmp_stale : live;
  // Now is the last reading of each port, as in the list of them, and not the average of the hour.
  const inNow = rx && carriedNow(ports("net.rx"));
  const outNow = tx && carriedNow(ports("net.tx"));
  if (told && inNow != null && outNow != null)
    cells.push({
      key: "network", to: "io", label: t("now.network"), level: worst("link"),
      value: (
        <span className="flex gap-6">
          <Rate v={inNow} way={t("now.in")} colour="var(--into)" />
          <Rate v={outNow} way={t("now.out")} colour="var(--outof)" />
        </span>
      ),
      picture: <Day values={rx!} other={tx!} form="mirror" height={64} />,
    });
  if (live && o.gpu_busy != null) {
    const busy = all("gpu.busy");
    const temps = all("gpu.temp");
    const warmth = { low: GPU_COLD, warm: limit("gpu_warning_c"), hot: limit("gpu_critical_c") };
    // A card the driver no longer has is named by its fault and has no reading: it keeps its place.
    const gone = d.issues.filter((i) => /^GPU \S+$/.test(i.subject)).map((i) => i.subject.slice(4));
    const names = [...new Set([...busy.map((l) => l.label), ...gone])].sort(inOrder);
    const cards = names.map((label) => {
      const b = busy.find((l) => l.label === label);
      const c = temps.find((l) => l.label === label);
      const fault = d.issues.find((i) => i.subject === `GPU ${label}`);
      const now = b ? (b.last ?? lastOf(b.avg)) : null;
      const temp = c ? (c.last ?? lastOf(c.avg)) : null;
      return { key: label, label, busy: now, temp, mark: fault && <HealthDot state={fault.level} />, title: [`GPU ${label}`, now != null && pct(now), temp != null && celsius(temp)].filter(Boolean).join(", ") };
    });
    cells.push({
      key: "gpu", to: "gpu", label: t("now.gpu"), level: worst("gpu_lost", "gpu_ecc", "gpu_temp", "gpu_link"), wide: true, value: <Figure value={Math.round(o.gpu_busy)} unit="%" />,
      more: cards.length > 0 && (o.gpu_temp != null ? t("now.gpus", { n: busy.length, temp: celsius(o.gpu_temp) }) : t("now.gpus.plain", { n: busy.length })),
      picture: (
        <div className="grid grid-cols-1 gap-x-6 sm:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]">
          <Cards cards={cards} warmth={warmth} height={84} />
          {/* Out of sight on a phone, and not out of the page: shown again as a window grew, it was
              drawn from its first hour once more, half a strip over an axis of a day. */}
          <div className="max-sm:h-0 max-sm:overflow-hidden">
            <Few rows={cards.map((c) => ({ key: c.key, values: busy.find((l) => l.label === c.key)?.avg ?? [] }))} height={96} />
            <p className="mt-1.5 flex justify-between text-[11px] leading-4 text-ink-3">
              <span>{t("now.ago", { n: 24 })}</span>
              <span>{t("issues.axis.now")}</span>
            </p>
          </div>
        </div>
      ),
    });
  }
  if (o.power_watts != null) {
    const off = o.power_state === "off" && !o.power_stale;
    cells.push({
      key: "power", to: "heat", label: t("now.power"), level: worst("psu", "power_off"), value: off ? <span className="readout block pt-[3px] pb-[5px] text-[26px] leading-8">{t("now.off")}</span> : <Figure value={Math.round(o.power_watts)} unit="W" />,
      more: !off && peak(line("power.draw"), watts),
      picture: day(line("power.draw"), <Day values={line("power.draw")} form="columns" hue="watt" max={100} height={cells.some((c) => c.wide) ? 100 : 64} />),
    });
  }
  if (o.inlet_c != null && !o.power_stale) {
    const warmth = { low: COLD, warm: limit("inlet_warning_c"), hot: limit("inlet_critical_c") };
    cells.push({
      key: "inlet", to: "heat", label: t("now.inlet"), level: worst("inlet", "sensor"), value: <Figure value={o.inlet_c} unit="°C" digits={1} />,
      more: live && o.cpu_temp != null && t("now.cpu_temp", { temp: celsius(Math.round(o.cpu_temp)) }),
      picture: (
        <>
          <Warm value={o.inlet_c} warmth={warmth} text={(v) => `${v}°`} />
          {day(line("temp.inlet"), <Day values={line("temp.inlet")} form="line" hue="heat" warmth={warmth} height={cells.some((c) => c.wide) ? 52 : 24} />)}
        </>
      ),
    });
  }
  if (plant && !o.snmp_stale && o.snmp_seen_at) {
    // What a UPS and a cooling unit say of themselves, each in the form that fits it: what fills up to a
    // limit is filled, the two airs of a cooling unit are one picture, and how long a battery lasts is a
    // time in words.
    const n = (key: string) => {
      const v = fact(key);
      return typeof v === "number" ? v : null;
    };
    const kilo = (v: number) => kwText(locale, v);
    const [charge, load, runtime, output] = ["ups.charge_pct", "ups.load_pct", "ups.runtime_seconds", "ups.output_watts"].map(n);
    const onBattery = fact("ups.on_battery") === true;
    if (charge != null)
      cells.push({
        key: "charge", to: "battery", label: t("trends.ups_charge"), level: worst("power.battery_low", "power.on_battery"), value: <Figure value={Math.round(charge)} unit="%" />,
        more: onBattery ? t("trends.on_battery") : undefined, picture: <Blocks share={charge} rows={5} />,
      });
    if (runtime != null)
      cells.push({
        key: "runtime", to: "battery", label: t("now.runtime"), value: <Lasts minutes={Math.round(runtime / 60)} />,
        picture: day(line("ups.runtime"), <Day values={line("ups.runtime")} form="area" hue="room" min={0} height={48} />),
      });
    if (load != null)
      cells.push({
        key: "ups_load", to: "ups", label: t("trends.ups_load"), value: <Figure value={Math.round(load)} unit="%" />, more: peak(line("ups.load"), pct),
        picture: (
          <>
            <Level share={load} />
            {day(line("ups.load"), <div className="mt-3"><Day values={line("ups.load")} form="area" min={0} max={100} height={28} /></div>)}
          </>
        ),
      });
    if (output != null)
      cells.push({
        key: "ups_output", to: "ups", label: t("trends.ups_output"), value: <Figure value={output / 1000} unit="kW" digits={1} />, more: peak(line("ups.output"), (v) => `${kilo(v)} kW`),
        picture: day(line("ups.output"), <Day values={line("ups.output")} form="columns" hue="watt" height={48} />),
      });
    const [supply, back, fan, heat] = ["cooling.supply_c", "cooling.return_c", "cooling.fan_pct", "cooling.output_watts"].map(n);
    if (supply != null && back != null)
      cells.push({
        key: "air", to: "cooling", wide: true, label: t("trends.cooling_air"), level: worst("leak.detected", "cooling.alarm"), more: `${t("trends.apart")} ${celsius(Math.round((back - supply) * 10) / 10)}`,
        value: (
          <span className="flex gap-6">
            <Air v={supply} way={t("trends.line.cooling.supply")} colour="var(--into)" />
            <Air v={back} way={t("trends.line.cooling.return")} colour="var(--outof)" />
          </span>
        ),
        picture: day(line("cooling.supply"), <Two a={line("cooling.supply")} b={line("cooling.return")} height={56} />),
      });
    if (fan != null)
      cells.push({
        key: "fan", to: "cooling", label: t("trends.cooling_fan"), value: <Figure value={Math.round(fan)} unit="%" />,
        picture: (
          <>
            <Level share={fan} hue="air" />
            {day(line("cooling.fan"), <div className="mt-3"><Day values={line("cooling.fan")} form="area" hue="air" min={0} max={100} height={28} /></div>)}
          </>
        ),
      });
    if (heat != null)
      cells.push({
        key: "heat", to: "cooling", label: t("trends.cooling_output"), value: <Figure value={heat / 1000} unit="kW" digits={1} />, more: peak(line("cooling.output"), (v) => `${kilo(v)} kW`),
        picture: day(line("cooling.output"), <Day values={line("cooling.output")} form="columns" hue="air" height={52} />),
      });
  }
  // What the phases and breakers of a PDU carry, and what sensors of the room said, plugged into it or its own.
  if (!o.snmp_stale && o.snmp_seen_at) cells.push(...bankCell(t, locale, fact("pdu.loads"), limit("bank_warning_percent"), worst("snmp.bank_over")), ...probeCells(t, fact("env.sensors"), worst, (metric, label) => all(metric).find((l) => l.label === label)?.avg ?? []));
  // A way that stopped answering takes its readings out of the cells, and the head says since when.
  // One that never answered had none.
  // A device that its BMC says is off answers over neither SSH nor SNMP, and nothing is wrong with that.
  const off = o.power_state === "off" && !o.power_stale;
  const silent = off ? "" : [o.reading_stale && "SSH", o.power_stale && "BMC", o.snmp_stale && "SNMP"].filter(Boolean).join(", ");
  const seen = { ssh: o.ssh_seen_at, bmc: o.bmc_seen_at, snmp: o.snmp_seen_at };
  // One that answers and says nothing of what its kind is there for: its maker is not one of those known here,
  // and an admin can say how it is read.
  const unlisted = bySNMP.has(d.kind) && o.snmp_seen_at && !o.snmp_stale && facts.data && !facts.data.facts.some((f) => /^(pdu|ups|cooling|env)\./.test(f.key));
  // A pane of a large window has them all in one row, the wide ones taking two of its columns.
  const rows = rowsOf(cells);
  const both = doubled(rows.map((r) => r.cell));
  const one = cells.reduce((a, c) => a + (c.wide ? 2 : 1), 0);
  const row = inOne[one];
  if (cells.length === 0 && d.issues.length === 0 && d.nodes.length === 0 && !silent && !unlisted) return null;
  return (
    <section className="panel @container mb-4 overflow-hidden" data-lit={d.issues.some((i) => i.level === "critical" && !i.acked) ? "bad" : undefined}>
      <div className="pane-head flex-wrap gap-x-4 gap-y-0">
        <h2>{t("now.title")}</h2>
        <span className="flex flex-wrap gap-x-4 text-ink-3">
          {ways.map((w) => seen[w] && <span key={w}><Ago at={seen[w]} say={(at) => t(`now.read.${w}`, { at })} /></span>)}
          {silent && <span className="text-warn">{t("now.stale", { way: silent })}</span>}
          {off && (o.reading_stale || o.snmp_stale) && <span>{t("now.stale.off")}</span>}
        </span>
      </div>
      <Issues />
      <Nodes />
      {unlisted && (
        <p className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line-soft px-4 pt-5 pb-5 text-ink-2 sm:px-5">
          {t("now.unlisted")}
          {can(me, "admin") && (
            <Link to={`/access/snmp?new=1&device=${d.id}`} className="btn btn-sm">
              {t("access.add.snmp")}
            </Link>
          )}
        </p>
      )}
      {/* Cells of one ruled grid: each draws the line at its right and its foot, and the last ones'
          fall outside the pane and are cut. */}
      <ul hidden={cells.length === 0} data-flow className={`-mr-px -mb-px grid border-t border-line-soft @min-[560px]:grid-cols-2 @min-[1180px]:grid-cols-12 ${row?.grid ?? ""}`} style={{ "--one": `repeat(${one}, minmax(0, 1fr))` } as CSSProperties}>
        {rows.map(({ cell: c, span }, i) => (
          <li key={c.key} className={`border-r border-b border-line-soft ${spans[span]} ${both[i] ? "@min-[560px]:@max-[1180px]:col-span-2" : ""} ${row ? (c.wide ? row.two : row.one) : ""}`}>
            {/* Most lead to their graphs, and one without any to the table it is out of. */}
            <Link to={c.to.startsWith("../") ? `/devices/${d.id}/${c.to.slice(3)}` : `/devices/${d.id}/trends#${c.to}`} className="flex h-full flex-col px-4 pt-3.5 pb-4 sm:px-5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]">
              <span className="flex items-center gap-2 text-ink-3">
                {c.label}
                {c.level && <HealthDot state={c.level} />}
                {c.value !== null && c.more && <span className="ml-auto truncate">{c.more}</span>}
              </span>
              {c.value !== null && <span className="mt-0.5 mb-3 block">{c.value}</span>}
              <span className="mt-auto block">{c.picture}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}

// Lasts is a time in hours and minutes, the numbers set as every other of the tiles.
function Lasts({ minutes: m }: { minutes: number }) {
  const { t } = useT();
  return (
    <span className="flex gap-2.5">
      {m >= 60 && <Figure value={Math.floor(m / 60)} unit={t("dur.h")} />}
      {(m < 60 || m % 60 > 0) && <Figure value={m % 60} unit={t("dur.m")} />}
    </span>
  );
}

// Level is how much of what it can do something does, as a bar up to all of it.
function Level({ share, hue = "load" }: { share: number; hue?: "load" | "air" }) {
  return (
    <span data-drawing aria-hidden="true" className="track block h-3">
      <span className="in-grow block h-full" style={{ width: slat(share), background: share >= 100 ? "var(--bad-dot)" : `var(--${hue})` }} />
    </span>
  );
}

// Air is one of the two airs of a cooling unit, with a block in the colour its line has.
function Air({ v, way, colour }: { v: number; way: string; colour: string }) {
  return (
    <span>
      <Figure value={v} unit="°C" digits={1} />
      <span className="flex items-center gap-1.5 text-xs text-ink-3">
        <Swatch colour={colour} />
        {way}
      </span>
    </span>
  );
}

// How many of the twelve columns of a wide screen a cell takes.
const spans: Record<number, string> = { 2: "@min-[1180px]:col-span-2", 3: "@min-[1180px]:col-span-3", 4: "@min-[1180px]:col-span-4", 6: "@min-[1180px]:col-span-6", 12: "@min-[1180px]:col-span-12" };

// From which width on so many columns stand in one row: 350 px for each, which the dial of the processors needs with its
// words beside it in one line.
const inOne: Record<number, { grid: string; one: string; two: string } | undefined> = {
  5: { grid: "@min-[1750px]:grid-cols-(--one)", one: "@min-[1750px]:col-span-1", two: "@min-[1750px]:col-span-2" },
  6: { grid: "@min-[2100px]:grid-cols-(--one)", one: "@min-[2100px]:col-span-1", two: "@min-[2100px]:col-span-2" },
  7: { grid: "@min-[2450px]:grid-cols-(--one)", one: "@min-[2450px]:col-span-1", two: "@min-[2450px]:col-span-2" },
  8: { grid: "@min-[2800px]:grid-cols-(--one)", one: "@min-[2800px]:col-span-1", two: "@min-[2800px]:col-span-2" },
};

// Rate is a way's traffic as a figure, with a block in the colour the way has in the graph.
function Rate({ v, way, colour }: { v: number; way: string; colour: string }) {
  const [n, unit] = bits(v).split(" ");
  return (
    <span>
      {/* Two of them have room only when smaller: let down by what they are lower, they stand on the
          line of the figures of the other cells. */}
      <span className="readout block pt-1.5 text-[20px] leading-8 whitespace-nowrap">
        {n}
        <span className="ml-1 font-sans text-[13px] font-medium tracking-normal text-ink-2">{unit}</span>
      </span>
      <span className="flex items-center gap-1.5 text-xs text-ink-3">
        <Swatch colour={colour} />
        {way}
      </span>
    </span>
  );
}

export type Graph = S["Graph"];
