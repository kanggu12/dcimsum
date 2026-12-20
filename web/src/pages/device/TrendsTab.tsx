// The graphs of a device: what it did over the last hour, day or months. Each section is a part
// of the machine, with its graphs side by side; one pointer marks the same time in all of them.
// What kind of graph each has follows from what is measured.
import { useQuery } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useLocation, useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Chart, Legend, LimitNames, plotScale, usePointer, type Form, type Frame, type Limit, type Line } from "../../components/Chart";
import { Combo, Segmented } from "../../components/Fields";
import { HealthDot } from "../../components/Health";
import { useArrive } from "../../components/Skeleton";
import { nameW, ScaleKey, Strip, tallOf } from "../../components/Strip";
import { useT } from "../../i18n";
import { lastOf, summary } from "../../lib/chart";
import { numberText, withUnit } from "../../lib/facts";
import { bits, bytes } from "../../lib/format";
import { heatOfMachine } from "../../lib/intake";
import { heatOf, shadeOf, type Hue, type Shade, type Warmth } from "../../lib/hues";
import { inOrder } from "../../lib/text";
import { SkeletonSections } from "../../components/Skeleton";
import { useGraph } from "./Now";
import { useDevice, useFacts } from "./parts";

const ranges = ["1", "6", "24", "168", "720", "2160", "4320"] as const;
type Range = (typeof ranges)[number];

// Every metric with a graph here, for the one question that fetches them all.
const metrics = [
  "cpu.busy", "cpu.iowait", "load.1m", "memory.used", "memory.swap", "filesystem.used", "net.rx", "net.tx", "disk.read", "disk.write", "gpu.busy", "gpu.memory", "gpu.temp", "gpu.power",
  "power.draw", "temp.inlet", "temp.cpu", "temp.sensor", "fan.speed", "fan.duty",
] as const;

type Raw = S["Line"];

const positive = (v: unknown) => (typeof v === "number" && v > 0 ? v : undefined);

export function TrendsTab() {
  const { t, locale } = useT();
  const { device: d } = useDevice();
  const [params, setParams] = useSearchParams();
  const range = (ranges.includes(params.get("h") as Range) ? params.get("h") : "24") as Range;
  const asTable = params.get("as") === "table";
  const set = (k: string, v: string | null) => {
    const n = new URLSearchParams(params);
    if (v === null) n.delete(k);
    else n.set(k, v);
    setParams(n, { replace: true, preventScrollReset: true });
  };
  const q = useGraph(d.id, Number(range), metrics, true);
  const facts = useFacts(d.id);
  const settings = useQuery({ queryKey: ["settings"], queryFn: () => call(api.GET("/settings")) });
  const [at, setAt] = usePointer(`${range}`);
  const arrive = useArrive(!!q.data);
  // The GPU picked stands out in all four graphs of the section.
  const [gpu, setGpu] = useState<string | null>(null);

  // A tile of the overview leads to its section here, which is there once the readings are.
  const { hash } = useLocation();
  const ready = !!q.data;
  useEffect(() => {
    if (ready && hash) document.getElementById(`trend-${hash.slice(1)}`)?.scrollIntoView({ block: "start" });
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
  if (g.lines.length === 0 && range === "4320")
    return (
      <div className="panel flex flex-col items-center gap-1 px-6 pt-14 pb-[59px] text-center">
        <div className="font-medium">{t("trends.empty")}</div>
        <div className="text-ink-2">{t("trends.empty.body")}</div>
      </div>
    );

  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const limit = (key: string) => settings.data?.items.find((s) => s.key === key)?.value;
  const limitsOf = (warn: string | null, crit: string | null, unit: string): Limit[] =>
    ([["warning", warn], ["critical", crit]] as const).flatMap(([level, key]) => {
      const v = key ? limit(key) : undefined;
      return typeof v === "number" && v > 0 ? [{ value: v, level, label: t(`trends.limit.${level}`, { value: withUnit(locale, v, unit) }) }] : [];
    });
  const cores = facts.data?.facts.find((f) => f.key === "cpu.cores")?.value;

  const pct = (v: number) => `${Math.round(v)}%`;
  const rate = (v: number, axis?: boolean) => (axis ? (v === 0 ? "0" : bytes(v).replace("iB", "")) : `${bytes(v)}/s`);
  // A port's traffic in bits, as its speed is told.
  const net = (v: number, axis?: boolean) => (axis ? bits(v).replace("b/s", "") : bits(v));
  const heat = (v: number, axis?: boolean, exact?: boolean) => (axis ? numberText(locale, v, exact ? 2 : 1) : withUnit(locale, v, "celsius"));
  const watts = (v: number, axis?: boolean) => numberText(locale, v, axis && v < 100 ? 1 : 0) + (axis ? "" : " W");
  const rpm = (v: number, axis?: boolean) => (axis ? numberText(locale, v, 0) : t("trends.rpm", { n: Math.round(v) }));

  const line = (r: Raw, tone: Line["tone"], label = t(`trends.line.${r.metric}`)): Line => ({ key: `${r.metric}/${r.label}`, label, avg: r.avg, min: r.min, max: r.max, last: r.last, tone });
  const one = (metric: string, tone: Line["tone"]) => (by.get(metric) ?? []).map((r) => line(r, tone));
  const common = { frame, at, onAt: setAt, asTable };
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
  const gpuWarmth: Warmth = { low: 25, warm: number("health.gpu_warning_c"), hot: number("health.gpu_critical_c") };
  const inletWarmth: Warmth = { low: 15, warm: number("health.inlet_warning_c"), hot: number("health.inlet_critical_c") };
  // Inside a machine it is warmer than in front of it: a processor at 70 degrees is at work, not
  // in trouble, so the shades of what has no limit of its own run up to 95.
  const insideWarmth: Warmth = { low: 20, top: 95 };
  // A sensor whose BMC says where its own limits are takes those.
  const table = facts.data?.facts.find((f) => f.key === "bmc.sensors")?.value;
  const told = new Map((Array.isArray(table) ? (table as Record<string, unknown>[]) : []).map((x) => [x.name, { warm: positive(x.upper_warning), hot: positive(x.upper_critical) }]));
  const warmthOf = (r: Raw): Warmth => ({ ...insideWarmth, ...told.get(r.label) });
  const fanMost = Math.max(1, ...(by.get("fan.speed") ?? []).flatMap((r) => r.avg.map((v) => v ?? 0)));
  // The fans and the temperatures stand one under the other.
  const heatNames = nameW([...[...(by.get("fan.speed") ?? []), ...(by.get("fan.duty") ?? [])].map((r) => r.label), ...heatLines.map((r) => r.label || t(`trends.line.${r.metric}`))]);
  const gpuRow = { name: (r: Raw) => gpuName(r.label), picked: oneGpu, onPick: setGpu };

  // Each measure has the kind of graph that fits what it is (Chart.tsx says which): parts of one
  // whole are piled, two ways of one thing mirrored, amounts are columns, and many of a kind are
  // strips.
  const sections: [string, (Shown | false)[]][] = [
    [
      "cpu",
      [
        by.has("cpu.busy") && { node: <Graph key="cpu" {...common} title={t("trends.cpu")} form="pile" lines={[...one("cpu.busy", "main"), ...one("cpu.iowait", "side")]} format={pct} percent /> },
        by.has("load.1m") && {
          node: (
            <Graph key="load" {...common} title={t("trends.load")} lines={one("load.1m", "main")} format={(v) => numberText(locale, v, v < 1 ? 2 : 1)} from0
              limits={typeof cores === "number" ? [{ value: cores, label: t("trends.limit.cores", { n: cores }) }] : []} />
          ),
        },
      ],
    ],
    [
      "memory",
      [
        by.has("memory.used") && {
          node: <Graph key="memory" {...common} title={t("trends.memory")} hue="room" lines={[...one("memory.used", "main"), ...one("memory.swap", "side")]} format={pct} percent limits={limitsOf("health.memory_warning_percent", null, "percent")} />,
        },
        by.has("filesystem.used") && {
          node: (
            <Many key="fs" {...common} title={t("trends.filesystem")} hue="room" raw={by.get("filesystem.used")!} name={(r) => r.label} format={pct} percent
              limits={limitsOf("health.disk_warning_percent", "health.disk_critical_percent", "percent")} />
          ),
        },
      ],
    ],
    [
      "io",
      [
        by.has("net.rx") && { node: <Pair key="net" {...common} title={t("trends.network")} part={t("trends.part.port")} a={by.get("net.rx")!} b={by.get("net.tx") ?? []} line={line} format={net} /> },
        by.has("disk.read") && { node: <Pair key="disk" {...common} title={t("trends.disk")} part={t("trends.part.disk")} a={by.get("disk.read")!} b={by.get("disk.write") ?? []} line={line} format={rate} binary /> },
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
        // together.
        gpuLines("gpu.power").length > 0 && { node: <Sum key="power" {...common} title={t("trends.gpu_power")} raw={gpuLines("gpu.power")} name={(r) => gpuName(r.label)} format={watts} picked={oneGpu} height={Math.max(176, tallOf(gpus.length))} /> },
      ],
    ],
    [
      "heat",
      [
        by.has("power.draw") && { node: <Graph key="power" {...common} title={t("trends.power")} form="columns" hue="watt" lines={one("power.draw", "main")} format={watts} from0 /> },
        airLines.length > 0 && {
          node: <Many key="air" {...common} title={t("trends.inlet")} form="line" hue="heat" warmth={inletWarmth} raw={airLines} name={(r) => r.label || t(`trends.line.${r.metric}`)} format={heat} limits={limitsOf("health.inlet_warning_c", "health.inlet_critical_c", "celsius")} />,
        },
        by.has("fan.speed") && { node: <Rows key="fan" {...common} title={t("trends.fan")} raw={by.get("fan.speed")!} name={(r) => r.label} format={rpm} bare names={heatNames} shade={(v) => shadeOf("air", v / fanMost)} span={[0, fanMost]} /> },
        // Given as a share of its most by some BMCs, which is no speed.
        by.has("fan.duty") && { node: <Rows key="duty" {...common} title={t("trends.fan_duty")} raw={by.get("fan.duty")!} name={(r) => r.label} format={pct} bare names={heatNames} shade={(v) => shadeOf("air", v / 100)} span={[0, 100]} /> },
        // One sensor is a line of its own: a strip tells many apart, and of one it was a bar of a
        // single blue.
        heatLines.length === 1 && {
          node: <Many key="temp" {...common} title={t("trends.temperature")} form="line" hue="heat" warmth={warmthOf(heatLines[0]!)} raw={heatLines} name={(r) => r.label || t(`trends.line.${r.metric}`)} format={heat} />,
        },
        heatLines.length > 1 && {
          full: true,
          node: (
            <Rows key="temp" {...common} title={t("trends.temperature")} raw={heatLines} names={heatNames} name={(r) => r.label || t(`trends.line.${r.metric}`)} format={heat} shade={(v, r) => heatOf(v, r ? warmthOf(r) : insideWarmth)} of={JSON.stringify([...told])} span={[insideWarmth.low, insideWarmth.top!]} />
          ),
        },
      ],
    ],
  ].map(([key, list]) => [key, (list as (Shown | false)[]).filter(Boolean)] as [string, Shown[]]);
  const any = sections.some(([, list]) => list.length > 0);

  return (
    <div className={arrive}>
      {/* What all the graphs under it show, in one row. */}
      <div className="mb-3 flex flex-wrap items-center gap-x-5 gap-y-2" aria-label={t("trends.range")}>
        <Segmented<Range> value={range} options={ranges.map((r) => ({ value: r, label: t(`trends.${r}`) }))} onChange={(v) => set("h", v === "24" ? null : v)} />
        <div className="ml-auto flex items-center gap-2">
          <button className="btn btn-sm" onClick={() => set("as", asTable ? null : "table")}>
            {t(asTable ? "trends.chart" : "trends.table")}
          </button>
          <button className="btn btn-sm" disabled={!any} onClick={() => download(`${d.name}-${range}h.csv`, csvOf(g))}>
            <Download size={14} /> {t("trends.csv")}
          </button>
        </div>
      </div>
      <div className={`panel ${q.isPlaceholderData ? "opacity-70 transition-opacity" : ""}`}>
        {!any && <p className="px-5 py-10 text-center text-ink-2">{t("trends.none")}</p>}
        {sections
          .filter(([, list]) => list.length > 0)
          .map(([key, list]) => (
            <section key={key} id={`trend-${key}`} className="scroll-mt-16 border-t border-line first:border-t-0">
              <div className="flex flex-wrap items-center gap-x-5 gap-y-2 px-5 pt-4">
                <h2>{t(`trends.section.${key}`)}</h2>
                {key === "gpu" && gpus.length > 1 && !asTable && <GpuPicker gpus={gpus} value={oneGpu} name={gpuName} onPick={setGpu} faults={d.issues} />}
              </div>
              {/* A graph alone in its row takes the whole of it: there is no hole beside it. A
                  graph and its head are two rows of this grid, so that beside a head of two lines
                  the plots still stand at one height. */}
              <div className="grid gap-x-10 px-5 pt-2 pb-5 lg:grid-cols-2">
                {paired(list as Shown[]).map(({ node, full }, i) => (
                  <div key={i} className={`row-span-2 mt-3 grid min-w-0 grid-rows-subgrid gap-y-2 ${full ? "lg:col-span-2" : ""}`}>
                    {node}
                  </div>
                ))}
              </div>
            </section>
          ))}
      </div>
    </div>
  );
}

// Shown is a graph of a section; full takes the whole width.
type Shown = { node: ReactNode; full?: boolean };

// paired lets a graph with none beside it take the whole row.
function paired(list: Shown[]): Shown[] {
  let half: Shown | null = null;
  const out = list.map((g) => ({ ...g }));
  for (const g of out) {
    if (g.full) {
      if (half) half.full = true;
      half = null;
    } else half = half ? null : g;
  }
  if (half) half.full = true;
  return out;
}

type Common = { form?: Form; hue?: Hue; warmth?: Warmth; title: string; frame: Frame; at: number | null; onAt: (i: number | null) => void; asTable: boolean; format: (v: number, axis?: boolean, exact?: boolean) => string; from0?: boolean; binary?: boolean; percent?: boolean; limits?: Limit[]; height?: number };

// Graph is one graph with its name and, beside it, what its lines say at the pointer or now.
function Graph({ title, lines, extra, names = true, asTable, ...p }: Common & { lines: Line[]; extra?: ReactNode; names?: boolean }) {
  const { t } = useT();
  const any = lines.some((l) => l.avg.some((v) => v !== null));
  return (
    <>
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        {names && any && !asTable && <Legend lines={lines} at={p.at} format={(v) => p.format(v)} form={p.form} hue={p.hue} />}
        {extra}
        {any && !asTable && p.limits && p.limits.length > 0 && <LimitNames limits={p.limits} within={plotScale({ lines, ...p })} />}
      </div>
      {!any ? (
        <p className="text-ink-3">{t("trends.none")}</p>
      ) : asTable ? (
        <Stats lines={lines} format={(v) => p.format(v)} />
      ) : (
        <Chart title={title} lines={lines} {...p} />
      )}
    </>
  );
}

// Rows is a graph of many of a kind: a strip for each, with the key of its colours in the head.
function Rows({ title, raw, name, shade, of, span, picked, onPick, bare, names, asTable, limits, format, frame, at, onAt }: Common & {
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
        <Strip title={title} frame={frame} rows={rows} shade={(v, r) => shade(v, (r as (typeof rows)[number]).raw)} of={of} format={(v) => format(v, bare)} at={at} onAt={onAt} picked={picked} onPick={onPick} names={names} />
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

// Stats are a graph's lines as numbers.
function Stats({ lines, format }: { lines: Line[]; format: (v: number) => string }) {
  const { t } = useT();
  return (
    <div className="-mx-2.5 max-h-[320px] overflow-auto">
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
          {lines.map((l) => {
            const s = summary(l.avg, l.min ?? l.avg, l.max ?? l.avg);
            const last = l.last ?? lastOf(l.avg);
            return (
              <tr key={l.key}>
                {/* The name takes two lines on a phone if it must: the numbers then stay in the pane. */}
                <td className="max-sm:py-1.5 max-sm:whitespace-normal">{l.label}</td>
                {[last, s?.avg, s?.min, s?.max].map((v, i) => (
                  <td key={i} className="num tabular-nums">
                    {v == null ? "-" : format(v)}
                  </td>
                ))}
              </tr>
            );
          })}
        </tbody>
      </table>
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
function Many({ raw, name, ...p }: Common & { raw: Raw[]; name: (r: Raw) => string }) {
  const [own, setOwn] = useState<string | null>(null);
  const top = raw.reduce<Raw | null>((a, r) => ((r.last ?? -Infinity) > (a?.last ?? -Infinity) ? r : a), null);
  const main = raw.find((r) => r.label === own) ?? top ?? raw[0]!;
  const lines: Line[] = raw.map((r) => ({ key: r.label, label: name(r), avg: r.avg, min: r.min, max: r.max, last: r.last, tone: r === main ? "main" : "many" }));
  return (
    <Graph
      {...p}
      lines={lines}
      names={false}
      extra={
        // A table has every part in a row of its own: there is nothing to pick.
        p.asTable ? null : raw.length > 1 ? (
          <Picker raw={raw} main={main.label} keyOf={(r) => r.label} name={name} onPick={setOwn} format={p.format} at={p.at} others={<Others lines={lines} at={p.at} format={(v) => p.format(v)} />} />
        ) : (
          <Legend lines={lines} at={p.at} format={(v) => p.format(v)} />
        )
      }
    />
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
    <span className="flex flex-wrap gap-1" role="radiogroup">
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
  `flex h-7 items-center gap-1.5 rounded-xs px-2 text-xs transition-colors duration-150 ${on ? "bg-[var(--accent-soft)] text-ink" : "text-ink-3 hover:bg-[var(--hover)] hover:text-ink-2"}`;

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
      <span className="flex min-w-0 items-center gap-3">
        <span className="w-[170px]">
          <Combo value={main} onChange={onPick} options={raw.map((r) => ({ value: keyOf(r), label: name(r), text: name(r), hint: now(r) }))} />
        </span>
        {chosen && <span className="font-medium tabular-nums">{now(chosen)}</span>}
        {others}
      </span>
    );
  }
  return (
    <span className="flex flex-wrap gap-x-1 gap-y-1" role="radiogroup">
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
function Pair({ a, b, part, line, ...p }: Common & { a: Raw[]; b: Raw[]; part: string; line: (r: Raw, tone: Line["tone"]) => Line }) {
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
  return (
    <Graph
      {...p}
      form="mirror"
      lines={lines}
      extra={
        a.length > 1 && (
          <span className="ml-auto flex items-center gap-2">
            <span className="text-ink-3">{part}</span>
            <span className="w-[150px]">
              <Combo value={main.label} onChange={setOwn} options={a.map((r) => ({ value: r.label, label: <span className="mono">{r.label}</span>, text: r.label, hint: p.format(work(r)) }))} />
            </span>
          </span>
        )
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
