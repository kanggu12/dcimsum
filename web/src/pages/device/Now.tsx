// The top of a device's page: what is wrong with it, and how it is doing at this moment, each
// number with the day behind it.
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { Spark } from "../../components/Chart";
import { AckButton, AckedBy, FaultText, HealthDot } from "../../components/Health";
import { ago, useT } from "../../i18n";
import { faultLine, tabOf } from "../../lib/health";
import { lastOf, type Values } from "../../lib/chart";
import { withUnit } from "../../lib/facts";
import { bits, bytes } from "../../lib/format";
import { systemWay, ways } from "../../lib/ways";
import { Since, useDevice, useFacts } from "./parts";

// useGraph is the readings of some metrics of a device over the last hours.
export function useGraph(id: number, hours: number, metric: readonly string[], keep = false) {
  return useQuery({
    queryKey: ["device", id, "graph", hours, ...metric],
    queryFn: () => call(api.GET("/devices/{id}/graph", { params: { path: { id }, query: { hours, metric: [...metric] } } })),
    // Another range is drawn in the frame of the last one until it has come.
    placeholderData: keep ? (last) => last : undefined,
  });
}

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
  if (d.issues.length === 0) return null;
  return (
    <ul className="border-t border-line-soft" aria-label={t("issues.here", { n: d.issues.length })}>
      {d.issues.map((i) => {
        const said = i.acked ? seen?.find((x) => x.id === i.id) : undefined;
        return (
          <li key={i.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-line-soft px-5 py-2 first:border-t-0 sm:min-h-12 sm:flex-nowrap">
            <HealthDot state={i.level} />
            <Link to={`/devices/${d.id}/${tabOf(i.code, d)}`} className={`group flex min-w-0 flex-1 items-center gap-1 ${i.acked ? "text-ink-2" : ""}`}>
              <FaultText fault={i} />
              <ChevronRight size={14} className="flex-none text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
            </Link>
            {said && (
              <span className="min-w-0 max-sm:order-last max-sm:basis-full sm:max-w-[40%] sm:truncate">
                <AckedBy issue={said} />
              </span>
            )}
            <Since at={i.opened_at} className="flex-none text-ink-3" />
            {operator && <AckButton id={i.id} acked={i.acked} what={`${d.name}, ${faultLine(t, locale, i)}`} />}
          </li>
        );
      })}
    </ul>
  );
}

// The metrics behind the tiles, all in one question.
const behind = ["cpu.busy", "memory.used", "filesystem.used", "gpu.busy", "net.rx", "net.tx", "power.draw", "temp.inlet"];

type Tile = { key: string; to: string; label: string; value: ReactNode; more?: ReactNode; line?: Values; min?: number; max?: number; level?: string };

// Now is how the device is doing: a tile for each thing there is a reading of.
export function Now() {
  const ctx = useT();
  const { t, locale } = ctx;
  const { device: d } = useDevice();
  const facts = useFacts(d.id);
  const o = d.observed;
  const graph = useGraph(d.id, 24, behind);
  const fact = (k: string) => facts.data?.facts.find((f) => f.key === k)?.value;
  const line = (metric: string, label?: string) => graph.data?.lines.find((l) => l.metric === metric && (label === undefined || l.label === label))?.avg;
  // Several lines as one: the GPUs' average, or what all the ports carry together.
  const joined = (metric: string, how: "sum" | "mean"): Values | undefined => {
    const all = graph.data?.lines.filter((l) => l.metric === metric) ?? [];
    if (!all.length) return undefined;
    return all[0]!.avg.map((_, i) => {
      const at = all.map((l) => l.avg[i]).filter((v): v is number => v != null);
      return at.length ? at.reduce((a, b) => a + b, 0) / (how === "mean" ? at.length : 1) : null;
    });
  };
  // A tile whose reading has a fault open carries the fault's light.
  const worst = (...codes: string[]) => {
    const l = d.issues.filter((i) => codes.includes(i.code)).map((i) => i.level);
    return l.includes("critical") ? "critical" : l[0];
  };
  const pct = (v: number) => `${Math.round(v)}%`;
  const num = (v: number, digits = 1) => new Intl.NumberFormat(locale === "ko" ? "ko-KR" : "en-US", { maximumFractionDigits: digits }).format(v);

  const tiles: Tile[] = [];
  // What it said before it stopped answering stands in no tile: the graphs have it, with its time.
  const live = !o.reading_stale;
  if (live && o.cpu_busy != null) {
    const cores = fact("cpu.cores");
    tiles.push({
      key: "cpu", to: "cpu", label: t("now.cpu"), value: pct(o.cpu_busy), line: line("cpu.busy"), min: 0, max: 100,
      more: o.load_1m != null && (typeof cores === "number" ? t("now.load", { load: num(o.load_1m), cores }) : t("now.load_only", { load: num(o.load_1m) })),
    });
  }
  if (live && o.memory_used != null) {
    const used = fact("memory.used_bytes");
    const total = fact("memory.total_bytes");
    tiles.push({
      key: "memory", to: "memory", label: t("now.memory"), value: pct(o.memory_used), line: line("memory.used"), min: 0, max: 100, level: worst("memory"),
      more: typeof used === "number" && typeof total === "number" && t("now.of", { used: bytes(used), total: bytes(total) }),
    });
  }
  if (live && o.disk_used != null)
    tiles.push({ key: "disk", to: "memory", label: t("now.disk"), value: pct(o.disk_used), line: line("filesystem.used", o.disk_mount), min: 0, max: 100, level: worst("filesystem"), more: <span className="mono">{o.disk_mount}</span> });
  if (live && o.gpu_busy != null) {
    const n = graph.data?.lines.filter((l) => l.metric === "gpu.busy").length ?? 0;
    tiles.push({
      key: "gpu", to: "gpu", label: t("now.gpu"), value: pct(o.gpu_busy), line: joined("gpu.busy", "mean"), min: 0, max: 100, level: worst("gpu_lost", "gpu_ecc", "gpu_temp", "gpu_link"),
      more: n > 0 && (o.gpu_temp != null ? t("now.gpus", { n, temp: withUnit(locale, o.gpu_temp, "celsius") }) : t("now.gpus.plain", { n })),
    });
  }
  const rx = joined("net.rx", "sum");
  const tx = joined("net.tx", "sum");
  // The traffic is from the way the ports are read by, which for most switches is SNMP.
  const told = systemWay(d) === "snmp" ? !o.snmp_stale : live;
  const inNow = rx && lastOf(rx);
  const outNow = tx && lastOf(tx);
  if (told && inNow != null && outNow != null) {
    // The busier way is the figure, the other beside it.
    const way = inNow >= outNow ? "in" : "out";
    tiles.push({
      key: "network", to: "io", label: t("now.network"), value: <Rate v={Math.max(inNow, outNow)} way={t(`now.${way}`)} />, line: way === "in" ? rx : tx, min: 0, level: worst("link"),
      more: `${t(way === "in" ? "now.out" : "now.in")} ${bits(Math.min(inNow, outNow))}`,
    });
  }
  if (o.power_watts != null && !o.power_stale)
    tiles.push({ key: "power", to: "heat", label: t("now.power"), value: o.power_state === "off" ? t("now.off") : withUnit(locale, Math.round(o.power_watts), "watts"), line: o.power_state === "off" ? undefined : line("power.draw"), min: 0, level: worst("psu", "power_off") });
  if (o.inlet_c != null && !o.power_stale)
    tiles.push({ key: "inlet", to: "heat", label: t("now.inlet"), value: withUnit(locale, o.inlet_c, "celsius"), line: line("temp.inlet"), level: worst("inlet", "sensor"), more: live && o.cpu_temp != null && t("now.cpu_temp", { temp: withUnit(locale, Math.round(o.cpu_temp), "celsius") }) });
  // A way that stopped answering takes its readings out of the tiles, and the head says since when.
  // One that never answered had none.
  const silent = [o.reading_stale && "SSH", o.power_stale && "BMC", o.snmp_stale && "SNMP"].filter(Boolean).join(", ");
  const seen = { ssh: o.ssh_seen_at, bmc: o.bmc_seen_at, snmp: o.snmp_seen_at };
  if (tiles.length === 0 && d.issues.length === 0 && !silent) return null;
  return (
    <section className="panel mb-4 overflow-hidden">
      <div className="pane-head flex-wrap gap-x-4 gap-y-0">
        <h2>{t("now.title")}</h2>
        <span className="flex flex-wrap gap-x-4 text-ink-3">
          {ways.map((w) => seen[w] && <span key={w}>{t(`now.read.${w}`, { at: ago(ctx, seen[w]) })}</span>)}
          {silent && <span className="text-warn">{t("now.stale", { way: silent })}</span>}
        </span>
      </div>
      <Issues />
      {/* Cells of one ruled grid: each draws the line at its right and its foot into the gap, and
          the last ones' fall outside the pane and are cut. */}
      <ul hidden={tiles.length === 0} className={`grid grid-cols-2 gap-px border-t border-line-soft sm:grid-cols-3 ${wide[tiles.length] ?? "xl:grid-cols-7"}`}>
        {tiles.map((c) => (
          <li key={c.key} className="shadow-[1px_0_0_var(--line-soft),0_1px_0_var(--line-soft)]">
            <Link to={`/devices/${d.id}/trends#${c.to}`} className="flex h-full flex-col px-5 pt-3 pb-3.5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]">
              <span className="flex items-center gap-2 text-ink-3">
                {c.label}
                {c.level && <HealthDot state={c.level} />}
              </span>
              <span className="readout mt-0.5 truncate text-[22px] leading-8">{c.value}</span>
              <span className="mb-2 block min-h-5 truncate text-ink-2">{c.more || " "}</span>
              <span className="mt-auto block">{c.line ? <Spark values={c.line} min={c.min} max={c.max} /> : <span className="block h-8" />}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}

// As many columns as there are tiles on a wide screen, so that the row has no hole.
const wide: Record<number, string> = { 1: "xl:grid-cols-1", 2: "xl:grid-cols-2", 3: "xl:grid-cols-3", 4: "xl:grid-cols-4", 5: "xl:grid-cols-5", 6: "xl:grid-cols-6" };

// Rate is a port's traffic as a figure, its unit and way smaller beside it. The small words add
// nothing to the height of the line, or this tile's would stand lower than its neighbours'.
function Rate({ v, way }: { v: number; way: string }) {
  const [n, unit] = bits(v).split(" ");
  return (
    <>
      {n}
      <span className="ml-1 font-sans text-[13px] leading-none font-medium tracking-normal text-ink-2">
        {unit} {way}
      </span>
    </>
  );
}

export type Graph = S["Graph"];
