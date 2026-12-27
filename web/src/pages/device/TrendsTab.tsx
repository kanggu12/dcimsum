// The graphs of a device: what it did over the last hour, day or months. Each section is a part
// of the machine, with its graphs side by side; one pointer marks the same time in all of them.
// What kind of graph each has follows from what is measured.
import { useQuery } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { createContext, useContext, useEffect, useMemo, useState, type CSSProperties, type ReactNode } from "react";
import { useLocation, useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { bandsOf, beforeAt, Chart, Held, Legend, LimitNames, MarkNames, plotScale, usePointer, type Band, type Before, type Form, type Frame, type Limit, type Line, type Mark } from "../../components/Chart";
import { Counts, type Part } from "../../components/Counts";
import { useFew } from "../../components/Few";
import { Combo } from "../../components/Fields";
import { HealthDot } from "../../components/Health";
import { useLimit } from "../../components/Limits";
import { useArrive } from "../../components/Skeleton";
import { StateStrip } from "../../components/StateStrip";
import { besideOf, nameW, ScaleKey, StateKey, Strip } from "../../components/Strip";
import { TimeBar, useRange, type Ranged } from "../../components/TimeBar";
import { useT } from "../../i18n";
import { lastOf, summary, type Values } from "../../lib/chart";
import { faultLine, trendOf } from "../../lib/health";
import { isOwn, lags, queryOf } from "../../lib/range";
import { duration, kwText, numberText, rowsOf, withUnit } from "../../lib/facts";
import { bits, bytes } from "../../lib/format";
import { heatOfMachine } from "../../lib/intake";
import { heatOf, shadeOf, type Hue, type Shade, type Warmth } from "../../lib/hues";
import { inOrder } from "../../lib/text";
import { SkeletonSections } from "../../components/Skeleton";
import { useForecast, useRanged, useTimeline } from "./Now";
import { outletNumber } from "./Outlets";
import { useDevice, useFacts } from "./parts";
import { reveal } from "../../lib/parts";

// Every metric with a graph here, for the one question that fetches them all.
const metrics = [
  "cpu.busy", "cpu.iowait", "load.1m", "pressure.cpu", "pressure.memory", "pressure.io", "cpu.throttled", "memory.corrected", "memory.uncorrected", "memory.oom", "pci.errors", "memory.used", "memory.swap", "filesystem.used", "net.rx", "net.tx", "net.errors", "net.drops", "disk.read", "disk.write",
  "gpu.busy", "gpu.memory", "gpu.temp", "gpu.power", "gpu.clock", "gpu.limit", "power.draw", "outlet.power", "temp.inlet", "temp.cpu", "temp.sensor", "fan.speed", "fan.duty", "pdu.load", "pdu.current", "humidity",
] as const;
// A UPS, a cooling unit and a room sensor have readings of their own and none of those, but what a card in them says.
const plantMetrics = [
  "ups.charge", "ups.runtime", "ups.battery", "ups.load", "ups.output", "cooling.supply", "cooling.return", "cooling.inlet", "cooling.fan", "cooling.output", "temp.sensor", "humidity", "net.rx", "net.tx",
] as const;

type Raw = S["Line"];

const positive = (v: unknown) => (typeof v === "number" && v > 0 ? v : undefined);

export function TrendsTab() {
  const { t, locale } = useT();
  const { device: d } = useDevice();
  const [params, setParams] = useSearchParams();
  const ranged = useRange();
  const { range, compared } = ranged;
  const asTable = params.get("as") === "table";
  const setTable = (on: boolean) => {
    const n = new URLSearchParams(params);
    if (on) n.set("as", "table");
    else n.delete("as");
    setParams(n, { replace: true, preventScrollReset: true });
  };
  const plant = d.kind === "ups" || d.kind === "cooling" || d.kind === "sensor";
  const query = useMemo(() => queryOf(range), [range.hours, range.from, range.to]);
  const q = useRanged(d.id, query, plant ? plantMetrics : metrics);
  const timeline = useTimeline(d.id, query);
  // The same hours a day or a week before, by what is drawn now, whose start may be the first reading.
  const lag = compared && q.data && !q.isPlaceholderData ? lags[compared] : 0;
  const then = useRanged(d.id, lag ? { from: new Date(q.data!.from).getTime() - lag, to: new Date(q.data!.to).getTime() - lag } : {}, plant ? plantMetrics : metrics, lag > 0);
  const facts = useFacts(d.id);
  const limit = useLimit(d.id);
  const forecast = useForecast(d.id, !plant);
  const pdu = useQuery({ queryKey: ["device", d.id, "pdu"], queryFn: () => call(api.GET("/devices/{id}/pdu", { params: { path: { id: d.id } } })), enabled: d.kind === "pdu" }).data;
  const [at, setAt] = usePointer(ranged.key);
  const arrive = useArrive(!!q.data);
  // The GPU picked stands out in all four graphs of the section.
  const [gpu, setGpu] = useState<string | null>(null);

  // A tile of the overview leads to its section here, which is there once the readings are.
  const { hash } = useLocation();
  const ready = !!q.data;
  useEffect(() => {
    if (ready && hash) reveal(document.getElementById(`trend-${hash.slice(1)}`), "start");
  }, [ready, hash]);

  const by = useMemo(() => {
    const m = new Map<string, Raw[]>();
    for (const l of q.data?.lines ?? []) m.set(l.metric, [...(m.get(l.metric) ?? []), l]);
    for (const list of m.values()) list.sort((a, b) => inOrder(a.label, b.label));
    // The temperatures inside one machine are on one scale, and the air that goes in is on its own,
    // as a line with the limits a room answers for: on the scale of the others 25 degrees of air
    // and 50 of a processor had one colour.
    const { air, inside } = heatOfMachine(m.get("temp.inlet"), m.get("temp.sensor") ?? []);
    m.set("heat.inside", [...inside, ...(m.get("temp.cpu") ?? [])]);
    m.set("heat.air", air);
    return m;
  }, [q.data]);

  if (q.error && !q.data) return <ErrorNote error={q.error} retry={() => q.refetch()} />;
  if (!q.data) return <SkeletonSections n={4} lines={6} />;
  const g = q.data;
  if (g.lines.length === 0 && range.hours === "4320" && !isOwn(range))
    return (
      <div className="panel flex flex-col items-center gap-1 px-6 pt-14 pb-[59px] text-center">
        <div className="font-medium">{t("trends.empty")}</div>
        <div className="text-ink-2">{t("trends.empty.body")}</div>
      </div>
    );

  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const limitsOf = (warn: string | null, crit: string | null, unit: string): Limit[] =>
    ([["warning", warn], ["critical", crit]] as const).flatMap(([level, key]) => {
      const v = key ? limit(key) : undefined;
      return v ? [{ value: v, level, label: t(`trends.limit.${level}`, { value: withUnit(locale, v, unit) }) }] : [];
    });
  const cores = facts.data?.facts.find((f) => f.key === "cpu.cores")?.value;

  const pct = (v: number) => `${Math.round(v)}%`;
  const rate = (v: number, axis?: boolean) => (axis ? (v === 0 ? "0" : bytes(v).replace("iB", "")) : `${bytes(v)}/s`);
  // A port's traffic in bits, as its speed is told.
  const net = (v: number, axis?: boolean) => (axis ? bits(v).replace("b/s", "") : bits(v));
  const heat = (v: number, axis?: boolean, exact?: boolean) => (axis ? numberText(locale, v, exact ? 2 : 1) : withUnit(locale, v, "celsius"));
  const watts = (v: number, axis?: boolean) => numberText(locale, v, axis && v < 100 ? 1 : 0) + (axis ? "" : " W");
  const amps = (v: number, axis?: boolean) => numberText(locale, v, 1) + (axis ? "" : " A");
  const rpm = (v: number, axis?: boolean) => (axis ? numberText(locale, v, 0) : t("trends.rpm", { n: Math.round(v) }));

  const line = (r: Raw, tone: Line["tone"], label = t(`trends.line.${r.metric}`)): Line => ({ key: `${r.metric}/${r.label}`, label, avg: r.avg, min: r.min, max: r.max, last: r.last, tone });
  const one = (metric: string, tone: Line["tone"]) => (by.get(metric) ?? []).map((r) => line(r, tone));
  const common = { frame, at, onAt: setAt, asTable, onSpan: ranged.onSpan, onBack: ranged.onBack };
  // What a line was that long before, in the steps it has there.
  const beforeOf = (metric: string, side?: string, label = "", factor = 1): Before | undefined => {
    if (!lag || !then.data || then.isPlaceholderData) return undefined;
    const find = (m?: string) => m && then.data!.lines.find((l) => l.metric === m && l.label === label)?.avg;
    const main = find(metric);
    if (!main) return undefined;
    const scaled = (v: Values) => (factor === 1 ? v : v.map((n) => (n == null ? null : n * factor)));
    return { frame: { from: new Date(then.data.from).getTime() + lag, step: then.data.step, count: then.data.count }, main: scaled(main), side: find(side) || undefined, label: t(`range.${compared}`) };
  };
  // The issues of that time, each over the graph it shows in.
  const marksOf = (key: string): Mark[] =>
    (timeline.data?.issues ?? [])
      .filter((i) => trendOf(i.code) === key)
      .map((i) => ({ key: String(i.id), from: Date.parse(i.opened_at), to: i.closed_at ? Date.parse(i.closed_at) : null, label: faultLine(t, locale, i), level: i.level }));
  const gpuLines = (metric: string) => by.get(metric) ?? [];
  const gpuName = (l: string) => t("trends.gpu_n", { n: l });
  const gpus = [...new Set(["gpu.busy", "gpu.temp"].flatMap((m) => gpuLines(m).map((l) => l.label)))].sort(inOrder);
  // Until one is picked it is the one with something wrong, or the hottest.
  const unwell = d.issues.find((i) => i.code.startsWith("gpu_") && i.subject.startsWith("GPU "))?.subject.slice(4);
  const hottest = gpuLines("gpu.temp").reduce<Raw | null>((a, r) => ((r.last ?? -1) > (a?.last ?? -1) ? r : a), null)?.label;
  const oneGpu = [gpu, unwell, hottest].find((x) => x != null && gpus.includes(x)) ?? gpus[0] ?? "";

  const heatLines = by.get("heat.inside") ?? [];
  const airLines = by.get("heat.air") ?? [];
  const number = (key: string) => {
    const v = limit(key);
    return typeof v === "number" && v > 0 ? v : undefined;
  };
  const gpuWarmth: Warmth = { low: 25, warm: number("gpu_warning_c"), hot: number("gpu_critical_c") };
  const inletWarmth: Warmth = { low: 15, warm: number("inlet_warning_c"), hot: number("inlet_critical_c") };
  // Inside a machine it is warmer than in front of it: a processor at 70 degrees is at work, not
  // in trouble, so the shades of what has no limit of its own run up to 95.
  // What stands in a room is as warm as the room.
  const insideWarmth: Warmth = d.kind === "sensor" ? { low: 12, top: 45 } : { low: 20, top: 95 };
  // A sensor whose BMC says where its own limits are takes those.
  const table = facts.data?.facts.find((f) => f.key === "bmc.sensors")?.value;
  const probes = rowsOf(facts.data?.facts.find((f) => f.key === "env.sensors")?.value);
  const told = new Map([...(Array.isArray(table) ? (table as Record<string, unknown>[]) : []), ...probes].map((x) => [x.name, { warm: positive(x.upper_warning), hot: positive(x.upper_critical) }]));
  const warmthOf = (r: Raw): Warmth => ({ ...insideWarmth, ...told.get(r.label) });
  const fanMost = Math.max(1, ...(by.get("fan.speed") ?? []).flatMap((r) => r.avg.map((v) => v ?? 0)));
  // The outlets that gave something in this time, each with the device in it: a row for every free
  // one said nothing, 24 times.
  const outlets = (by.get("outlet.power") ?? []).filter((r) => r.max.some((v) => (v ?? 0) > 0));
  const plugged = new Map((pdu?.outlets ?? []).map((o) => [outletNumber(o.port) || o.port, o.device_name]));
  const outletName = (r: Raw) => [r.label, plugged.get(outletNumber(r.label) || r.label)].filter(Boolean).join("  ");
  const outletMost = Math.max(1, ...outlets.flatMap((r) => r.avg.map((v) => v ?? 0)));
  // The fans, the outlets and the temperatures stand one under the other, and under the strip of the states.
  const heatNames = nameW([...outlets.map(outletName), ...[...(by.get("fan.speed") ?? []), ...(by.get("fan.duty") ?? [])].map((r) => r.label), ...heatLines.map((r) => r.label || t(`trends.line.${r.metric}`))]);
  const gpuRow = { name: (r: Raw) => gpuName(r.label), picked: oneGpu, onPick: setGpu };
  // The most a card may do, as it says itself, for the scales of its power and its clock.
  const cards = facts.data?.facts.find((f) => f.key === "gpu.state")?.value;
  const mostOf = (column: string, metric: string) =>
    Math.max(...(Array.isArray(cards) ? (cards as Record<string, unknown>[]) : []).map((c) => positive(c[column]) ?? 0), ...gpuLines(metric).flatMap((l) => l.avg.map((v) => v ?? 0)), 1);
  const gpuMost = mostOf("power_limit_watts", "gpu.power");
  const clockMost = mostOf("clock_max_mhz", "gpu.clock");
  const rated = pdu?.rated_w;
  const drawn = by.get("power.draw")?.[0];
  const draws = drawn && (at !== null ? drawn.avg[at] : (drawn.last ?? lastOf(drawn.avg)));
  const ofRated = rated && draws != null ? `, ${Math.round((100 * draws) / rated)}%` : "";
  const ghz = (v: number, axis?: boolean) => numberText(locale, v / 1000) + (axis ? "" : " GHz");
  // How fast each port is, to tell how much of that goes through it.
  const ports = facts.data?.facts.find((f) => f.key === "net.interfaces")?.value;
  const speeds = new Map((Array.isArray(ports) ? (ports as Record<string, unknown>[]) : []).map((x) => [String(x.name), positive(x.speed_mbps)]));
  // The day the fullest file system is full, going on as it does.
  const full = forecast.data?.items.find((f) => f.full_at);
  const left = full ? Math.floor((Date.parse(full.full_at!) - Date.now()) / 86_400_000) : 0;
  const onBattery = bandsOf(by.get("ups.battery")?.[0]?.max ?? [], (v) => v > 0);
  const kw = (v: number, axis?: boolean, exact?: boolean) => (exact ? numberText(locale, v / 1000) : kwText(locale, v)) + (axis ? "" : " kW");
  // How long a battery lasts is counted in minutes, so that its scale has round ones.
  const minutes = (v: number, axis?: boolean) => (axis ? numberText(locale, v, 0) : duration(locale, Math.round(v) * 60));
  const inMinutes = (l: Line): Line => {
    const m = (v?: Values) => v?.map((n) => (n == null ? null : n / 60));
    return { ...l, avg: m(l.avg)!, min: m(l.min), max: m(l.max), last: l.last == null ? l.last : l.last / 60 };
  };

  const waits = ["pressure.cpu", "pressure.memory", "pressure.io"].flatMap((m) => by.get(m) ?? []);
  // What is counted, over all parts of a machine; with none in the time shown there is nothing to draw.
  const whole = (v: number) => numberText(locale, v, 0);
  const counted = (metric: string, colour: string) => {
    const lines = by.get(metric) ?? [];
    const values = Array.from({ length: g.count }, (_, i) => lines.reduce<number>((a, l) => a + (l.sum?.[i] ?? 0), 0));
    return values.some((v) => v > 0) ? [{ key: metric, label: t(`trends.line.${metric}`), values, colour }] : [];
  };
  const errors = [...counted("memory.uncorrected", "var(--bad-dot)"), ...counted("memory.corrected", "var(--warn-dot)"), ...counted("pci.errors", "var(--ink-3)")];
  const kernel = [...counted("memory.oom", "var(--bad-dot)"), ...counted("cpu.throttled", "var(--warn-dot)")];

  // Each measure has the kind of graph that fits what it is (Chart.tsx says which): parts of one
  // whole are piled, two ways of one thing mirrored, amounts are columns, and many of a kind are
  // strips.
  const upsLimits: Limit[] = [{ value: 100, level: "critical", label: t("trends.limit.rated", { value: "100%" }) }];
  const sections: [string, (Shown | false)[]][] = [
    [
      "battery",
      [
        by.has("ups.charge") && { node: <Graph key="charge" {...common} title={t("trends.ups_charge")} hue="room" lines={one("ups.charge", "main")} format={pct} percent bands={onBattery} marks={marksOf("battery")} before={beforeOf("ups.charge")} /> },
        by.has("ups.runtime") && { node: <Graph key="runtime" {...common} title={t("trends.ups_runtime")} hue="room" lines={one("ups.runtime", "main").map(inMinutes)} format={minutes} from0 bands={onBattery} before={beforeOf("ups.runtime", undefined, "", 1 / 60)} /> },
      ],
    ],
    [
      "ups",
      [
        by.has("ups.load") && { node: <Graph key="load" {...common} title={t("trends.ups_load")} lines={one("ups.load", "main")} format={pct} percent limits={upsLimits} bands={onBattery} before={beforeOf("ups.load")} /> },
        by.has("ups.output") && { node: <Graph key="output" {...common} title={t("trends.ups_output")} form="columns" hue="watt" lines={one("ups.output", "main")} peak={by.get("ups.output")![0]!.max} format={kw} from0 before={beforeOf("ups.output")} /> },
      ],
    ],
    [
      "cooling",
      [
        by.has("cooling.supply") && by.has("cooling.return") && {
          full: true,
          node: <Graph key="air" {...common} title={t("trends.cooling_air")} form="pair" lines={[...one("cooling.supply", "main"), ...one("cooling.return", "side")]} format={heat} before={beforeOf("cooling.supply", "cooling.return")} marks={marksOf("cooling")} />,
        },
        by.has("cooling.inlet") && { node: <Graph key="front" {...common} title={t("trends.cooling_inlet")} form="line" hue="heat" warmth={inletWarmth} lines={one("cooling.inlet", "main")} format={heat} limits={limitsOf("inlet_warning_c", "inlet_critical_c", "celsius")} before={beforeOf("cooling.inlet")} /> },
        by.has("cooling.fan") && { node: <Graph key="fan" {...common} title={t("trends.cooling_fan")} hue="air" lines={one("cooling.fan", "main")} format={pct} percent before={beforeOf("cooling.fan")} /> },
        by.has("cooling.output") && { node: <Graph key="heat" {...common} title={t("trends.cooling_output")} form="columns" hue="air" lines={one("cooling.output", "main")} peak={by.get("cooling.output")![0]!.max} format={kw} from0 before={beforeOf("cooling.output")} /> },
      ],
    ],
    [
      "bank",
      [
        by.has("pdu.load") && {
          full: true,
          node: <Many key="load" {...common} title={t("trends.bank_load")} hue="load" raw={by.get("pdu.load")!} name={(r) => r.label} format={pct} percent beforeOf={beforeOf} marks={marksOf("bank")} limits={limitsOf("bank_warning_percent", "bank_critical_percent", "percent")} />,
        },
        by.has("pdu.current") && { full: true, node: <Many key="amps" {...common} title={t("trends.bank_current")} hue="load" raw={by.get("pdu.current")!} name={(r) => r.label} format={amps} from0 beforeOf={beforeOf} marks={marksOf("bank")} /> },
      ],
    ],
    [
      "cpu",
      [
        by.has("cpu.busy") && { node: <Graph key="cpu" {...common} title={t("trends.cpu")} form="pile" before={beforeOf("cpu.busy")} lines={[...one("cpu.busy", "main"), ...one("cpu.iowait", "side")]} format={pct} percent /> },
        by.has("load.1m") && {
          node: (
            <Graph key="load" {...common} title={t("trends.load")} before={beforeOf("load.1m")} lines={one("load.1m", "main")} format={(v) => numberText(locale, v, v < 1 ? 2 : 1)} from0
              limits={typeof cores === "number" ? [{ value: cores, label: t("trends.limit.cores", { n: cores }) }] : []} />
          ),
        },
        // Three shares of one time, read against each other: which of them it was that work waited for.
        waits.length > 0 && { full: true, node: <Rows key="wait" {...common} title={t("trends.wait")} raw={waits} names={heatNames} name={(r) => t(`trends.wait.${r.metric.slice(9)}`)} format={pct} shade={(v) => shadeOf("steel", v / 100)} span={[0, 100]} /> },
      ],
    ],
    [
      "memory",
      [
        by.has("memory.used") && {
          node: <Graph key="memory" {...common} title={t("trends.memory")} hue="room" before={beforeOf("memory.used")} marks={marksOf("memory")} lines={[...one("memory.used", "main"), ...one("memory.swap", "side")]} format={pct} percent limits={limitsOf("memory_warning_percent", null, "percent")} />,
        },
        by.has("filesystem.used") && {
          node: (
            <Many key="fs" {...common} title={t("trends.filesystem")} hue="room" raw={by.get("filesystem.used")!} name={(r) => r.label} format={pct} percent beforeOf={beforeOf} marks={marksOf("filesystem")}
              note={full && !isOwn(range) ? t(left < 1 ? "trends.full.today" : "trends.full", { mount: full.mount, n: left }) : undefined}
              limits={limitsOf("disk_warning_percent", "disk_critical_percent", "percent")} />
          ),
        },
      ],
    ],
    [
      "io",
      [
        by.has("net.rx") && { node: <Pair key="net" {...common} title={t("trends.network")} part={t("trends.part.port")} a={by.get("net.rx")!} b={by.get("net.tx") ?? []} line={line} format={net} speeds={speeds} beforeOf={beforeOf} /> },
        by.has("disk.read") && { node: <Pair key="disk" {...common} title={t("trends.disk")} part={t("trends.part.disk")} a={by.get("disk.read")!} b={by.get("disk.write") ?? []} line={line} format={rate} binary beforeOf={beforeOf} /> },
        (by.has("net.errors") || by.has("net.drops")) && { full: true, node: <PortErrors key="errors" {...common} title={t("trends.port_errors")} errors={by.get("net.errors") ?? []} drops={by.get("net.drops") ?? []} format={(v) => numberText(locale, v, 0)} /> },
      ],
    ],
    [
      "errors",
      [
        errors.length > 0 && { node: <Counted key="hardware" {...common} title={t("trends.hardware_errors")} parts={errors} format={whole} /> },
        kernel.length > 0 && { node: <Counted key="kernel" {...common} title={t("trends.kernel_counts")} parts={kernel} format={whole} /> },
      ],
    ],
    [
      "gpu",
      [
        gpuLines("gpu.busy").length > 0 && { node: <Rows key="busy" {...common} {...gpuRow} title={t("trends.gpu")} raw={gpuLines("gpu.busy")} format={pct} shade={(v) => shadeOf("load", v / 100)} span={[0, 100]} /> },
        gpuLines("gpu.temp").length > 0 && {
          node: <Rows key="temp" {...common} {...gpuRow} title={t("trends.gpu_temp")} raw={gpuLines("gpu.temp")} format={heat} shade={(v) => heatOf(v, gpuWarmth)} of={JSON.stringify(gpuWarmth)} span={[gpuWarmth.low, (gpuWarmth.hot ?? 90) + 5]} />,
        },
        gpuLines("gpu.memory").length > 0 && { node: <Rows key="mem" {...common} {...gpuRow} title={t("trends.gpu_memory")} raw={gpuLines("gpu.memory")} format={pct} shade={(v) => shadeOf("room", v / 100)} span={[0, 100]} /> },
        // Power adds up over the cards, as none of the others does: the pile is what they draw
        // together. One card that draws less than the others is a little less of it, and a row of its own
        // in a strip.
        gpuLines("gpu.power").length > 0 && { node: <Sum key="power" {...common} title={t("trends.gpu_power")} raw={gpuLines("gpu.power")} name={(r) => gpuName(r.label)} format={watts} picked={oneGpu} height={besideOf(gpus.length)} />, graph: true },
        gpuLines("gpu.power").length > 1 && { node: <Rows key="each" {...common} {...gpuRow} title={t("trends.gpu_power.each")} raw={gpuLines("gpu.power")} format={watts} shade={(v) => shadeOf("watt", v / gpuMost)} of={String(gpuMost)} span={[0, gpuMost]} /> },
        gpuLines("gpu.clock").length > 0 && { node: <Rows key="clock" {...common} {...gpuRow} title={t("trends.gpu_clock")} raw={gpuLines("gpu.clock")} format={ghz} bare shade={(v) => shadeOf("load", v / clockMost)} of={String(clockMost)} span={[0, clockMost]} /> },
        // What holds the clock down is a state: the worst of each step, in the colour of what it is.
        gpuLines("gpu.limit").length > 0 && { node: <Limits key="limit" {...common} {...gpuRow} title={t("trends.gpu_limit")} raw={gpuLines("gpu.limit")} /> },
      ],
    ],
    [
      "heat",
      [
        by.has("power.draw") && {
          // What a PDU is rated for is where its breaker goes: how far its power is from there is what is asked of it.
          node: <Graph key="power" {...common} title={t("trends.power")} form="columns" hue="watt" lines={one("power.draw", "main")} peak={by.get("power.draw")![0]!.max} before={beforeOf("power.draw")} marks={marksOf("power")} format={watts} from0
            limits={rated ? [{ value: rated, level: "critical", always: true, label: t("trends.limit.rated", { value: withUnit(locale, rated, "watts") }) + ofRated }] : []} />,
        },
        // Many of a kind, told apart by which draws more and when one stopped: a strip for each.
        outlets.length > 0 && { full: true, strips: true, node: <Rows key="outlets" {...common} title={t("trends.outlets")} raw={outlets} name={outletName} names={heatNames} format={watts} shade={(v) => shadeOf("watt", v / outletMost)} of={String(outletMost)} span={[0, outletMost]} /> },
        airLines.length > 0 && {
          node: <Many key="air" {...common} beforeOf={beforeOf} marks={marksOf("inlet")} title={t("trends.inlet")} form="line" hue="heat" warmth={inletWarmth} raw={airLines} name={(r) => r.label || t(`trends.line.${r.metric}`)} format={heat} limits={limitsOf("inlet_warning_c", "inlet_critical_c", "celsius")} />,
        },
        by.has("fan.speed") && { node: <Rows key="fan" {...common} title={t("trends.fan")} raw={by.get("fan.speed")!} name={(r) => r.label} format={rpm} bare names={heatNames} shade={(v) => shadeOf("air", v / fanMost)} span={[0, fanMost]} /> },
        // Given as a share of its most by some BMCs, which is no speed.
        by.has("fan.duty") && { node: <Rows key="duty" {...common} title={t("trends.fan_duty")} raw={by.get("fan.duty")!} name={(r) => r.label} format={pct} bare names={heatNames} shade={(v) => shadeOf("air", v / 100)} span={[0, 100]} /> },
        // One sensor is a line of its own: a strip tells many apart, and of one it was a bar of a
        // single blue.
        heatLines.length === 1 && {
          node: <Many key="temp" {...common} beforeOf={beforeOf} title={t(d.kind === "sensor" ? "now.probes.temperature" : "trends.temperature")} form="line" hue="heat" warmth={warmthOf(heatLines[0]!)} raw={heatLines} name={(r) => r.label || t(`trends.line.${r.metric}`)} format={heat} />,
        },
        heatLines.length > 1 && {
          full: true,
          strips: true,
          node: (
            <Rows key="temp" {...common} title={t(d.kind === "sensor" ? "now.probes.temperature" : "trends.temperature")} raw={heatLines} names={heatNames} name={(r) => r.label || t(`trends.line.${r.metric}`)} format={heat} shade={(v, r) => heatOf(v, r ? warmthOf(r) : insideWarmth)} of={JSON.stringify([...told])} span={[insideWarmth.low, insideWarmth.top!]} />
          ),
        },
        by.has("humidity") && { node: <Many key="humidity" {...common} title={t("trends.humidity")} form="line" hue="room" raw={by.get("humidity")!} name={(r) => r.label} format={pct} beforeOf={beforeOf} /> },
      ],
    ],
  ].map(([key, list]) => [key, (list as (Shown | false)[]).filter(Boolean)] as [string, Shown[]]);
  const any = sections.some(([, list]) => list.length > 0);
  // The strips of a page have their names left of them, and the graphs over the whole width begin where the strips do.
  const stripped = sections.some(([, list]) => (list as Shown[]).some((s) => s.strips));

  return (
    <div className={arrive}>
      {/* What all the graphs under it show, in one row. */}
      <div className="mb-3 flex flex-wrap items-center gap-x-5 gap-y-2">
        <TimeBar ranged={ranged} compare />
        <div className="flex items-center gap-2 sm:ml-auto">
          <button className="btn btn-sm" onClick={() => setTable(!asTable)}>
            {t(asTable ? "trends.chart" : "trends.table")}
          </button>
          <button className="btn btn-sm" disabled={!any} onClick={() => download(`${d.name}-${isOwn(range) ? new Date(range.from).toISOString().slice(0, 16).replace(":", "") : `${range.hours}h`}.csv`, csvOf(g))}>
            <Download size={14} /> {t("trends.csv")}
          </button>
        </div>
      </div>
      <div className={`panel ${q.isPlaceholderData ? "opacity-70 transition-opacity" : ""}`}>
        {timeline.data && timeline.data.ways.length > 0 && !asTable && (
          <section id="trend-state" className="scroll-mt-16 px-4 pt-[13px] pb-5 sm:px-5">
            <StateStrip timeline={timeline.data} at={at} onAt={setAt} onSpan={ranged.onSpan} onBack={ranged.onBack} names={heatNames} />
          </section>
        )}
        {!any && <p className="px-4 py-10 text-center sm:px-5 text-ink-2">{t("trends.none")}</p>}
        {sections
          .filter(([, list]) => list.length > 0)
          .map(([key, list]) => (
            <section key={key} id={`trend-${key}`} className="scroll-mt-16 border-t border-line first:border-t-0">
              {/* As high with the choice of a GPU in it as without: the names of the sections stand as far
                  under their lines in all of them. */}
              <div className="flex min-h-7 flex-wrap items-center gap-x-5 gap-y-2 px-4 pt-[13px] sm:px-5">
                <h2>{t(key === "heat" && d.kind === "sensor" ? "trends.section.room" : `trends.section.${key}`)}</h2>
                {key === "gpu" && gpus.length > 1 && !asTable && <GpuPicker gpus={gpus} value={oneGpu} name={gpuName} onPick={setGpu} faults={d.issues} />}
                {/* The shaded time is in the graphs of both sections of a UPS: named once over each. */}
                {(key === "battery" || key === "ups") && onBattery.length > 0 && !asTable && (
                  <span className="flex items-center gap-2 text-ink-3">
                    <span aria-hidden="true" className="h-2.5 w-3.5 flex-none bg-[var(--warn-dot)] opacity-40" />
                    {t("trends.on_battery")}
                  </span>
                )}
              </div>
              {/* A graph alone in its row takes the whole of it: there is no hole beside it. A
                  graph and its head are two rows of this grid, so that beside a head of two lines
                  the plots still stand at one height. */}
              <div className="grid gap-x-10 px-4 pb-5 sm:px-5 lg:grid-cols-2">
                {paired(list as Shown[]).map(({ node, full, beside }, i) => (
                  <div key={i} className={`row-span-2 mt-3 grid min-w-0 grid-cols-[minmax(0,1fr)] grid-rows-subgrid gap-y-2 ${full ? "lg:col-span-2" : ""}`}>
                    <Beside value={!!beside}>
                      <Lead value={(key === "heat" || key === "bank") && full && stripped ? Math.min(150, heatNames) + 12 : 0}>{node}</Lead>
                    </Beside>
                  </div>
                ))}
              </div>
            </section>
          ))}
      </div>
    </div>
  );
}

// Shown is a graph of a section; full takes the whole width. graph is one that stands among strips, and
// beside a strip with one next to it: the two are then of one height, and begin and end at one line.
// strips are the strips over the whole width, whose names stand left of their plots.
type Shown = { node: ReactNode; full?: boolean; graph?: boolean; beside?: boolean; strips?: boolean };
const Beside = createContext(false);
// Lead is how far in from the left a graph begins, to stand over the plots of the strips under it: the
// times of the two are read down one line.
const Lead = createContext(0);

// paired lets a graph with none beside it take the whole row.
function paired(list: Shown[]): Shown[] {
  let half: Shown | null = null;
  const out = list.map((g) => ({ ...g }));
  for (const g of out) {
    if (g.full) {
      if (half) half.full = true;
      half = null;
    } else if (half) {
      if (g.graph && !half.graph) half.beside = true;
      if (half.graph && !g.graph) g.beside = true;
      half = null;
    } else half = g;
  }
  if (half) half.full = true;
  return out;
}

type Common = Pick<Ranged, "onSpan" | "onBack"> & { before?: Before; marks?: Mark[]; bands?: Band[]; peak?: Values; form?: Form; hue?: Hue; warmth?: Warmth; title: string; frame: Frame; at: number | null; onAt: (i: number | null) => void; asTable: boolean; format: (v: number, axis?: boolean, exact?: boolean) => string; from0?: boolean; binary?: boolean; percent?: boolean; limits?: Limit[]; height?: number };

// Graph is one graph with its name and, beside it, what its lines say at the pointer or now.
function Graph({ title, lines, extra, names = true, limitNames = true, asTable, ...p }: Common & { lines: Line[]; extra?: ReactNode; names?: boolean; limitNames?: boolean }) {
  const { t } = useT();
  const any = lines.some((l) => l.avg.some((v) => v !== null));
  const lead = useContext(Lead);
  return (
    <>
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        {names && any && !asTable && <Legend lines={lines} at={p.at} format={(v) => p.format(v)} form={p.form} hue={p.hue} before={p.before} frame={p.frame} />}
        {extra}
        {/* How far apart the two are is what a pair is read by. */}
        {any && !asTable && p.form === "pair" && <Apart lines={lines} at={p.at} format={(v) => p.format(v)} />}
        {limitNames && any && !asTable && p.limits && p.limits.length > 0 && <LimitNames limits={p.limits} within={plotScale({ lines, ...p })} />}
        {any && !asTable && p.marks && <MarkNames marks={p.marks} />}
      </div>
      {!any ? (
        <p className="text-ink-3">{t("trends.none")}</p>
      ) : asTable ? (
        <Stats lines={lines} format={(v) => p.format(v)} />
      ) : (
        <div className="min-w-0 sm:pl-[var(--lead)]" style={{ "--lead": `${lead}px` } as CSSProperties}>
          <Chart title={title} lines={lines} {...p} />
        </div>
      )}
    </>
  );
}

// Apart is how far the two lines of a pair are from each other, at the pointer or now.
function Apart({ lines, at, format }: { lines: Line[]; at: number | null; format: (v: number) => string }) {
  const { t } = useT();
  const [a, b] = lines.map((l) => (at !== null ? l.avg[at] : (l.last ?? lastOf(l.avg))));
  if (a == null || b == null) return null;
  return (
    <span className="flex items-center gap-2">
      <span className="text-ink-3">{t("trends.apart")}</span>
      <span className="font-medium tabular-nums">{format(b - a)}</span>
    </span>
  );
}

// Limits is what held the clock of each GPU down: a row for each, the worst of every step.
function Limits({ title, raw, name, picked, onPick, asTable, frame, at, onAt, onSpan, onBack }: Omit<Common, "format"> & { raw: Raw[]; name: (r: Raw) => string; picked?: string; onPick?: (label: string) => void }) {
  const { t } = useT();
  const rows = useMemo(() => raw.map((r) => ({ key: r.label, label: name(r), values: r.max, last: r.last })), [raw]);
  const word = (v: number) => t(`trends.gpu_limit.${["none", "power", "heat", "hardware"][Math.round(v)] ?? "none"}`);
  return (
    <>
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        {!asTable && <StateKey items={[1, 2, 3].map((v) => ({ css: heldBy(v).css, label: word(v) }))} />}
      </div>
      {asTable ? (
        <Stats lines={raw.map((r) => ({ key: r.label, label: name(r), avg: r.avg, min: r.min, max: r.max, last: r.last, tone: "many" as const }))} format={word} bare />
      ) : (
        <Strip title={title} frame={frame} rows={rows} solid shade={heldBy} format={word} at={at} onAt={onAt} onSpan={onSpan} onBack={onBack} picked={picked} onPick={onPick} />
      )}
    </>
  );
}

// heldBy is the colour of what holds a clock down: nothing is quiet, its power limit the colour of
// power, heat that of trouble, and a brake from outside that of a warning.
const heldBy = (v: number): Shade => [{ key: "s0", css: "var(--load-lo)" }, { key: "s1", css: "var(--watt)" }, { key: "s2", css: "var(--bad-dot)" }, { key: "s3", css: "var(--warn-dot)" }][Math.round(v)] ?? { key: "s0", css: "var(--load-lo)" };

// PortErrors is how many errors the ports counted in each step: when they came, which the count since
// the machine started does not say. The port with the most is picked, as one bad cable is what it is.
function PortErrors({ title, errors, drops, format, asTable, frame, at, onAt, onSpan, onBack }: Common & { errors: Raw[]; drops: Raw[] }) {
  const { t } = useT();
  const [own, setOwn] = useState<string | null>(null);
  const all = (l?: Raw) => (l?.sum ?? []).reduce<number>((a, v) => a + (v ?? 0), 0);
  const names = [...new Set([...errors, ...drops].map((r) => r.label))].sort(inOrder);
  const of = (list: Raw[], name: string) => list.find((r) => r.label === name);
  const worst = names.reduce((a, b) => (all(of(errors, b)) * 1e6 + all(of(drops, b)) > all(of(errors, a)) * 1e6 + all(of(drops, a)) ? b : a), names[0]!);
  const main = own !== null && names.includes(own) ? own : worst;
  const parts = [
    { key: "errors", label: t("trends.line.net.errors"), values: of(errors, main)?.sum ?? [], colour: "var(--bad-dot)" },
    { key: "drops", label: t("trends.line.net.drops"), values: of(drops, main)?.sum ?? [], colour: "var(--ink-3)" },
  ].filter((x) => x.values.length > 0);
  return (
    <>
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        <Counts.Names parts={parts} at={at} format={format} />
        <span className="ml-auto flex items-center gap-2">
          <span className="text-ink-3">{t("trends.part.port")}</span>
          {names.length > 1 ? (
            <span className="w-[150px]">
              <Combo value={main} onChange={setOwn} options={names.map((n) => ({ value: n, label: <span className="mono">{n}</span>, text: n, hint: format(all(of(errors, n)) + all(of(drops, n))) }))} />
            </span>
          ) : (
            <span className="mono">{main}</span>
          )}
        </span>
      </div>
      {!asTable && <Counts title={title} parts={parts} height={120} frame={frame} at={at} onAt={onAt} onSpan={onSpan} onBack={onBack} />}
    </>
  );
}

// Counted is how many of some things there were in each step, piled as they are all of one kind.
function Counted({ title, parts, format, asTable, frame, at, onAt, onSpan, onBack }: Common & { parts: Part[] }) {
  const { t } = useT();
  return (
    <>
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        <Counts.Names parts={parts} at={at} format={format} />
      </div>
      {asTable ? (
        <Stats lines={parts.map((x) => ({ key: x.key, label: x.label, avg: x.values, last: lastOf(x.values), tone: "many" as const }))} format={format} />
      ) : (
        <Counts title={title || t("trends.section.errors")} parts={parts} height={120} frame={frame} at={at} onAt={onAt} onSpan={onSpan} onBack={onBack} />
      )}
    </>
  );
}

// Rows is a graph of many of a kind: a strip for each, with the key of its colours in the head.
function Rows({ title, raw, name, shade, of, span, picked, onPick, bare, names, asTable, limits, format, frame, at, onAt, onSpan, onBack }: Common & {
  raw: Raw[];
  name: (r: Raw) => string;
  // shade is the colour of a value of a row, or with none of the key.
  shade: (v: number, r?: Raw) => Shade;
  // of is what the shades hang on (Strip).
  of?: string;
  // span is from where to where the key of the colours runs.
  span: [number, number];
  picked?: string;
  onPick?: (label: string) => void;
  // bare leaves the unit to the key of the colours, where it is a long one.
  bare?: boolean;
  names?: number;
}) {
  const { t } = useT();
  const rows = useMemo(() => raw.map((r) => ({ key: onPick ? r.label : `${r.metric}/${r.label}`, label: name(r), values: r.avg, last: r.last, raw: r })), [raw]);
  const beside = useContext(Beside);
  const any = raw.some((l) => l.avg.some((v) => v !== null));
  return (
    <>
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        {any && !asTable && <ScaleKey shade={(v) => shade(v)} from={span[0]} to={span[1]} text={(v) => format(v)} />}
        {any && !asTable && limits && limits.length > 0 && <LimitNames limits={limits} />}
      </div>
      {!any ? (
        <p className="text-ink-3">{t("trends.none")}</p>
      ) : asTable ? (
        <Stats lines={raw.map((r) => ({ key: `${r.metric}/${r.label}`, label: name(r), avg: r.avg, min: r.min, max: r.max, last: r.last, tone: "many" }))} format={(v) => format(v)} />
      ) : (
        <Strip title={title} frame={frame} rows={rows} shade={(v, r) => shade(v, (r as (typeof rows)[number]).raw)} of={of} format={(v) => format(v, bare)} at={at} onAt={onAt} onSpan={onSpan} onBack={onBack} picked={picked} onPick={onPick} names={names} tall={beside ? besideOf(rows.length) : undefined} />
      )}
    </>
  );
}

// Sum is the parts of something that adds up, piled, the picked one at the foot where its own
// height can be read.
function Sum({ raw, name, picked, ...p }: Common & { raw: Raw[]; name: (r: Raw) => string; picked: string }) {
  const { t } = useT();
  const lines: Line[] = [...raw]
    .sort((a, b) => Number(b.label === picked) - Number(a.label === picked))
    .map((r) => ({ key: r.label, label: name(r), avg: r.avg, min: r.min, max: r.max, last: r.last, tone: r.label === picked ? "main" : "many" }));
  const at = p.at;
  const now = lines.map((l) => (at !== null ? l.avg[at] : (l.last ?? lastOf(l.avg)))).filter((v): v is number => v != null);
  return (
    <Graph
      {...p}
      form="pile"
      hue="watt"
      from0
      names={false}
      lines={lines}
      extra={
        !p.asTable && (
          <>
            <span className="flex items-center gap-2">
              <span className="text-ink-3">{t("trends.sum")}</span>
              <span className="font-medium tabular-nums">{now.length ? p.format(now.reduce((a, b) => a + b, 0)) : "-"}</span>
            </span>
            <Legend lines={lines.filter((l) => l.tone === "main")} at={at} format={(v) => p.format(v)} />
          </>
        )
      }
    />
  );
}

// Stats are a graph's lines as numbers. bare is for states, of which only the last and the worst say
// anything.
function Stats({ lines, format, bare }: { lines: Line[]; format: (v: number) => string; bare?: boolean }) {
  const { t } = useT();
  const { shown, more } = useFew(lines, 8);
  return (
    <div className="-mx-2.5 overflow-x-auto">
      <table className="table">
        <thead>
          <tr>
            <th>{t("trends.col.line")}</th>
            {(["last", "avg", "min", "max"] as const).map((c) => (
              <th key={c} className="num">
                {t(`trends.col.${c}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {shown.map((l) => {
            const s = summary(l.avg, l.min ?? l.avg, l.max ?? l.avg);
            const last = l.last ?? lastOf(l.avg);
            return (
              <tr key={l.key}>
                {/* The name takes two lines on a phone if it must: the numbers then stay in the pane. */}
                <td className="max-sm:py-1.5 max-sm:whitespace-normal">{l.label}</td>
                {[last, bare ? null : s?.avg, bare ? null : s?.min, s?.max].map((v, i) => (
                  <td key={i} className="num tabular-nums">
                    {v == null ? "-" : format(v)}
                  </td>
                ))}
              </tr>
            );
          })}
        </tbody>
      </table>
      {more}
    </div>
  );
}

// How many letters the buttons of a graph's parts may have together to stand in one line beside
// its name. With more, the part is picked from a list: two lines of buttons pushed the plot under
// them away from the one beside it.
const LETTERS = 44;

// Many is a graph of one line for each part, for what changes slowly and runs towards a limit: the
// one picked stands out, the others are the crowd it is in. Until one is picked it is the highest,
// as that is the one a person looks for.
function Many({ raw, name, beforeOf, note, ...p }: Common & { raw: Raw[]; name: (r: Raw) => string; beforeOf: (metric: string, side: string | undefined, label: string) => Before | undefined; note?: string }) {
  const [own, setOwn] = useState<string | null>(null);
  const top = raw.reduce<Raw | null>((a, r) => ((r.last ?? -Infinity) > (a?.last ?? -Infinity) ? r : a), null);
  const main = raw.find((r) => r.label === own) ?? top ?? raw[0]!;
  const lines: Line[] = raw.map((r) => ({ key: r.label, label: name(r), avg: r.avg, min: r.min, max: r.max, last: r.last, tone: r === main ? "main" : "many" }));
  const before = beforeOf(main.metric, undefined, main.label);
  const said = before && !p.asTable && <Was before={before} frame={p.frame} line={main} at={p.at} format={(v) => p.format(v)} />;
  return (
    <Graph
      {...p}
      before={before}
      lines={lines}
      names={false}
      extra={
        // A table has every part in a row of its own: there is nothing to pick.
        p.asTable ? null : (
          <>
            {raw.length > 1 ? (
              <Picker raw={raw} main={main.label} keyOf={(r) => r.label} name={name} onPick={setOwn} format={p.format} at={p.at} others={<Others lines={lines} at={p.at} format={(v) => p.format(v)} />} />
            ) : (
              <Legend lines={lines} at={p.at} format={(v) => p.format(v)} />
            )}
            {said}
            {note && <span className="text-ink-2">{note}</span>}
          </>
        )
      }
    />
  );
}

// Was is what the picked line was a day or a week before, beside its name where the legend has no room.
function Was({ before, frame, line, at, format }: { before: Before; frame: Frame; line: Raw; at: number | null; format: (v: number) => string }) {
  if (at === null)
    return (
      <ul className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <Held now={[line.avg]} before={before} frame={frame} format={format} />
      </ul>
    );
  const v = beforeAt(before.frame, before.main, frame.from + (at + 0.5) * frame.step);
  return (
    <span className="flex items-center gap-2 whitespace-nowrap">
      <span aria-hidden="true" className="h-[1.5px] w-3.5 flex-none bg-[var(--ink-3)]" />
      <span className="text-ink-3">{before.label}</span>
      <span className="text-ink-2 tabular-nums">{v == null ? "-" : format(v)}</span>
    </span>
  );
}

// Others is the range of the lines that are not picked, at the pointer or now.
function Others({ lines, at, format }: { lines: Line[]; at: number | null; format: (v: number) => string }) {
  const { t } = useT();
  const v = lines.filter((l) => l.tone === "many").map((l) => (at !== null ? l.avg[at] : (l.last ?? lastOf(l.avg)))).filter((x): x is number => x != null);
  if (!v.length) return null;
  const [lo, hi] = [format(Math.min(...v)), format(Math.max(...v))];
  return <span className="whitespace-nowrap text-ink-3">{lo === hi ? t("trends.others.same", { v: lo }) : t("trends.others", { lo, hi })}</span>;
}

// GpuPicker picks the GPU that stands out in the section's graphs; one with a fault has its light.
function GpuPicker({ gpus, value, name, onPick, faults }: { gpus: string[]; value: string; name: (l: string) => string; onPick: (l: string) => void; faults: S["DeviceIssue"][] }) {
  return (
    // On a phone they are a line of their own, and the first word of it stands under the name.
    <span className="flex flex-wrap gap-1 max-sm:-ml-1.5" role="radiogroup">
      {gpus.map((g) => {
        const fault = faults.find((i) => i.subject === `GPU ${g}`);
        return (
          <button key={g} type="button" role="radio" aria-checked={g === value} className={chip(g === value)} onClick={() => onPick(g)}>
            {name(g)}
            {fault && <HealthDot state={fault.level} />}
          </button>
        );
      })}
    </span>
  );
}

// chip is the look of one of a few parts to pick.
const chip = (on: boolean) =>
  `flex h-7 items-center gap-1.5 rounded-xs px-1.5 text-xs sm:px-2 transition-colors duration-150 ${on ? "bg-[var(--accent-soft)] text-ink" : "text-ink-3 hover:bg-[var(--hover)] hover:text-ink-2"}`;

// Picker picks the part that stands out: a few as buttons with what each says, more as a list.
function Picker({ raw, main, keyOf, name, onPick, format, at, others }: { raw: Raw[]; main: string; keyOf: (r: Raw) => string; name: (r: Raw) => string; onPick: (k: string) => void; format: (v: number) => string; at: number | null; others: ReactNode }) {
  const now = (r: Raw) => {
    const v = at !== null ? r.avg[at] : (r.last ?? lastOf(r.avg));
    return v == null ? "-" : format(v);
  };
  const chosen = raw.find((r) => keyOf(r) === main);
  const letters = raw.reduce((n, r) => n + name(r).length + (lastOf(r.avg) === null ? 1 : format(lastOf(r.avg)!).length) + 3, 0);
  if (letters > LETTERS) {
    return (
      <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
        <span className="w-[170px]">
          <Combo className="h-7" value={main} onChange={onPick} options={raw.map((r) => ({ value: keyOf(r), label: name(r), text: name(r), hint: now(r) }))} />
        </span>
        {chosen && <span className="font-medium tabular-nums">{now(chosen)}</span>}
        {others}
      </span>
    );
  }
  return (
    <span className="flex flex-wrap gap-x-1 gap-y-1 max-sm:-ml-1.5" role="radiogroup">
      {raw.map((r) => {
        const on = keyOf(r) === main;
        return (
          <button
            key={keyOf(r)}
            type="button"
            role="radio"
            aria-checked={on}
            className={chip(on)}
            onClick={() => onPick(keyOf(r))}
          >
            {name(r)}
            <span className={`tabular-nums ${on ? "font-semibold" : ""}`}>{now(r)}</span>
          </button>
        );
      })}
    </span>
  );
}

// Pair is a graph of two ways of one part (in and out of a port): the part is picked from a list,
// the busiest to begin with.
function Pair({ a, b, part, line, speeds, beforeOf, ...p }: Common & { a: Raw[]; b: Raw[]; part: string; line: (r: Raw, tone: Line["tone"]) => Line; speeds?: Map<string, number | undefined>; beforeOf: (metric: string, side: string | undefined, label: string) => Before | undefined }) {
  const { t, locale } = useT();
  const share = (v: number) => (v > 0 && v < 1 ? "<1%" : `${Math.round(v)}%`);
  const [own, setOwn] = useState<string | null>(null);
  const other = (l: string) => b.find((r) => r.label === l);
  // Over the whole time shown, not at this moment: a port resting now may be the one that works.
  const work = (r: Raw) => {
    const sum = (v?: Raw) => (v ? (summary(v.avg, v.avg, v.avg)?.avg ?? 0) : 0);
    return sum(r) + sum(other(r.label));
  };
  const top = useMemo(() => a.reduce((m, r) => (work(r) > work(m) ? r : m), a[0]!), [a, b]);
  const main = a.find((r) => r.label === own) ?? top;
  const second = other(main.label);
  const lines = [line(main, "main"), ...(second ? [line(second, "side")] : [])];
  // How much of what the port can carry goes through it, of the way that carries more: in bytes, as the
  // readings are, of its megabits.
  const speed = speeds?.get(main.label);
  const most = speed ? (speed * 1e6) / 8 : 0;
  const now = [main, second].map((r) => (r ? ((p.at !== null ? r.avg[p.at] : (r.last ?? lastOf(r.avg))) ?? null) : null)).filter((v): v is number => v !== null);
  const limits: Limit[] = most ? [{ value: most, label: now.length ? t("trends.of_speed", { share: share((100 * Math.max(...now)) / most), speed: withUnit(locale, speed!, "mbps") }) : withUnit(locale, speed!, "mbps") }] : [];
  const before = beforeOf(main.metric, second?.metric, main.label);
  return (
    <Graph
      {...p}
      form="mirror"
      lines={lines}
      limits={limits}
      limitNames={false}
      before={before}
      extra={
        <>
          {/* Before the field of the port, which stands at the end of the row. */}
          {!p.asTable && limits.length > 0 && <LimitNames limits={limits} within={plotScale({ lines, limits, form: "mirror", binary: p.binary, before })} />}
          {a.length > 1 && (
            // As wide as the name in it and without a word before it, which is said to a reader of the
            // screen: with both the field went to a line of its own, half of it empty.
            <span className="ml-auto max-w-[170px]">
              <Combo className="h-7 w-auto max-w-full" label={part} value={main.label} onChange={setOwn} options={a.map((r) => ({ value: r.label, label: <span className="mono">{r.label}</span>, text: r.label, hint: p.format(work(r)) }))} />
            </span>
          )}
        </>
      }
    />
  );
}

// csvOf writes the readings shown, one line of the file for each time.
export function csvOf(g: S["Graph"]): string {
  const cell = (s: string) => (/[",\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s);
  const head = ["time", ...g.lines.map((l) => cell(l.label ? `${l.metric} ${l.label}` : l.metric))];
  const from = new Date(g.from).getTime();
  const rows = Array.from({ length: g.count }, (_, i) => [new Date(from + i * g.step).toISOString(), ...g.lines.map((l) => l.avg[i] ?? "")].join(","));
  return [head.join(","), ...rows].join("\r\n") + "\r\n";
}

function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/csv" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  // The browser has begun reading it by the next turn.
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
