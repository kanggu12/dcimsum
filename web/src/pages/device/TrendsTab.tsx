// The graphs of a device: what it did over the last hour, day or months. Each section is a part
// of the machine, with its graphs side by side; one pointer marks the same time in all of them.
import { useQuery } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useLocation, useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Chart, Legend, LimitNames, usePointer, type Frame, type Limit, type Line } from "../../components/Chart";
import { Combo, Segmented } from "../../components/Fields";
import { HealthDot } from "../../components/Health";
import { useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { lastOf, summary } from "../../lib/chart";
import { numberText, withUnit } from "../../lib/facts";
import { bits, bytes } from "../../lib/format";
import { inOrder } from "../../lib/text";
import { SkeletonSections } from "../../components/Skeleton";
import { useGraph } from "./Now";
import { useDevice, useFacts } from "./parts";

const ranges = ["1", "6", "24", "168", "720", "2160"] as const;
type Range = (typeof ranges)[number];

// Every metric with a graph here, for the one question that fetches them all.
const metrics = [
  "cpu.busy", "cpu.iowait", "load.1m", "memory.used", "memory.swap", "filesystem.used", "net.rx", "net.tx", "disk.read", "disk.write", "gpu.busy", "gpu.memory", "gpu.temp", "gpu.power",
  "power.draw", "temp.inlet", "temp.cpu", "temp.sensor", "fan.speed",
] as const;

type Raw = S["Line"];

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
    return m;
  }, [q.data]);

  if (q.error && !q.data) return <ErrorNote error={q.error} retry={() => q.refetch()} />;
  if (!q.data) return <SkeletonSections n={4} lines={6} />;
  const g = q.data;
  if (g.lines.length === 0 && range === "2160")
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
  const rate = (v: number, axis?: boolean) => (axis ? bytes(v).replace("iB", "") : `${bytes(v)}/s`);
  // A port's traffic in bits, as its speed is told.
  const net = (v: number, axis?: boolean) => (axis ? bits(v).replace("b/s", "") : bits(v));
  const heat = (v: number, axis?: boolean) => (axis ? numberText(locale, v, 1) : withUnit(locale, v, "celsius"));
  const watts = (v: number, axis?: boolean) => numberText(locale, v, axis ? 1 : 0) + (axis ? "" : " W");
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

  // The temperatures of one machine on one scale. The BMC's inlet is among its sensors as well:
  // it is drawn once.
  const sensors = by.get("temp.sensor") ?? [];
  const heatLines = [...sensors, ...(sensors.some((s) => /inlet/i.test(s.label)) ? [] : (by.get("temp.inlet") ?? [])), ...(by.get("temp.cpu") ?? [])];
  const heatName = (r: Raw) => r.label || t(`trends.line.${r.metric}`);

  const sections: [string, ReactNode[]][] = [
    [
      "cpu",
      [
        by.has("cpu.busy") && <Graph key="cpu" {...common} title={t("trends.cpu")} lines={[...one("cpu.busy", "main"), ...one("cpu.iowait", "side")]} format={pct} percent />,
        by.has("load.1m") && (
          <Graph key="load" {...common} title={t("trends.load")} lines={one("load.1m", "main")} format={(v) => numberText(locale, v, 1)} from0
            limits={typeof cores === "number" ? [{ value: cores, label: t("trends.limit.cores", { n: cores }) }] : []} />
        ),
      ].filter(Boolean),
    ],
    [
      "memory",
      [
        by.has("memory.used") && (
          <Graph key="memory" {...common} title={t("trends.memory")} lines={[...one("memory.used", "main"), ...one("memory.swap", "side")]} format={pct} percent limits={limitsOf("health.memory_warning_percent", null, "percent")} />
        ),
        by.has("filesystem.used") && (
          <Many key="fs" {...common} title={t("trends.filesystem")} raw={by.get("filesystem.used")!} name={(r) => r.label} format={pct} percent
            limits={limitsOf("health.disk_warning_percent", "health.disk_critical_percent", "percent")} />
        ),
      ].filter(Boolean),
    ],
    [
      "io",
      [
        by.has("net.rx") && <Pair key="net" {...common} title={t("trends.network")} part={t("trends.part.port")} a={by.get("net.rx")!} b={by.get("net.tx") ?? []} line={line} format={net} />,
        by.has("disk.read") && <Pair key="disk" {...common} title={t("trends.disk")} part={t("trends.part.disk")} a={by.get("disk.read")!} b={by.get("disk.write") ?? []} line={line} format={rate} binary />,
      ].filter(Boolean),
    ],
    [
      "gpu",
      by.has("gpu.busy") || by.has("gpu.temp")
        ? [
            gpuLines("gpu.busy").length > 0 && <Many key="busy" {...common} title={t("trends.gpu")} raw={gpuLines("gpu.busy")} name={(r) => gpuName(r.label)} format={pct} percent picked={oneGpu} />,
            gpuLines("gpu.memory").length > 0 && <Many key="mem" {...common} title={t("trends.gpu_memory")} raw={gpuLines("gpu.memory")} name={(r) => gpuName(r.label)} format={pct} percent picked={oneGpu} />,
            gpuLines("gpu.temp").length > 0 && (
              <Many key="temp" {...common} title={t("trends.gpu_temp")} raw={gpuLines("gpu.temp")} name={(r) => gpuName(r.label)} format={heat} picked={oneGpu} limits={limitsOf("health.gpu_warning_c", "health.gpu_critical_c", "celsius")} />
            ),
            gpuLines("gpu.power").length > 0 && <Many key="power" {...common} title={t("trends.gpu_power")} raw={gpuLines("gpu.power")} name={(r) => gpuName(r.label)} format={watts} from0 picked={oneGpu} />,
          ].filter(Boolean)
        : [],
    ],
    [
      "heat",
      [
        by.has("power.draw") && <Graph key="power" {...common} title={t("trends.power")} lines={one("power.draw", "main")} format={watts} from0 />,
        heatLines.length > 0 && (
          <Many key="temp" {...common} title={t("trends.temperature")} raw={heatLines} name={heatName} format={heat} prefer={/inlet/i} limits={limitsOf("health.inlet_warning_c", null, "celsius").map((l) => ({ ...l, label: t("trends.limit.inlet", { value: withUnit(locale, l.value, "celsius") }) }))} limitFor={(r) => r.metric === "temp.inlet" || /inlet/i.test(r.label)} />
        ),
        by.has("fan.speed") && <Many key="fan" {...common} title={t("trends.fan")} raw={by.get("fan.speed")!} name={(r) => r.label} format={rpm} from0 />,
      ].filter(Boolean),
    ],
  ];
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
            <Download size={13} /> {t("trends.csv")}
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
              {/* A graph alone in its section takes the whole row: there is no hole beside it. A
                  graph and its head are two rows of this grid, so that beside a head of two lines
                  the plots still stand at one height. */}
              <div className="grid gap-x-10 px-5 pt-2 pb-5 lg:grid-cols-2 lg:[&>:last-child:nth-child(odd)]:col-span-2">{list}</div>
            </section>
          ))}
      </div>
    </div>
  );
}

type Common = { title: string; frame: Frame; at: number | null; onAt: (i: number | null) => void; asTable: boolean; format: (v: number, axis?: boolean) => string; from0?: boolean; binary?: boolean; percent?: boolean; limits?: Limit[] };

// Graph is one graph with its name and, beside it, what its lines say at the pointer or now.
function Graph({ title, lines, extra, names = true, asTable, ...p }: Common & { lines: Line[]; extra?: ReactNode; names?: boolean }) {
  const { t } = useT();
  const any = lines.some((l) => l.avg.some((v) => v !== null));
  return (
    <div className="row-span-2 mt-3 grid min-w-0 grid-rows-subgrid gap-y-2">
      <div className="flex min-h-7 flex-wrap content-start items-center gap-x-5 gap-y-1">
        <h3 className="flex h-7 items-center font-semibold">{title}</h3>
        {names && any && !asTable && <Legend lines={lines} at={p.at} format={(v) => p.format(v)} />}
        {extra}
        {any && !asTable && p.limits && p.limits.length > 0 && <LimitNames limits={p.limits} />}
      </div>
      {!any ? (
        <p className="text-ink-3">{t("trends.none")}</p>
      ) : asTable ? (
        <Stats lines={lines} format={(v) => p.format(v)} />
      ) : (
        <Chart title={title} lines={lines} {...p} />
      )}
    </div>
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
                <td>{l.label}</td>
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

// Many is a graph of one line for each part: the one picked stands out, the others are the crowd
// it is in. Until one is picked it is the highest, as that is the one a person looks for, or the
// one prefer names. picked is the pick of a whole section, made in its head.
function Many({ raw, name, picked, prefer, limitFor, limits, ...p }: Common & {
  raw: Raw[];
  name: (r: Raw) => string;
  picked?: string;
  prefer?: RegExp;
  // limitFor is whether the limits are of a part: a limit of the inlet says nothing of a CPU.
  limitFor?: (r: Raw) => boolean;
}) {
  const [own, setOwn] = useState<string | null>(null);
  const key = (r: Raw) => (picked !== undefined ? r.label : `${r.metric}/${r.label}`);
  const chosen = picked ?? own;
  const top = raw.reduce<Raw | null>((a, r) => ((r.last ?? -Infinity) > (a?.last ?? -Infinity) ? r : a), null);
  const main = raw.find((r) => key(r) === chosen) ?? (prefer && raw.find((r) => prefer.test(r.label) || prefer.test(r.metric))) ?? top ?? raw[0]!;
  const lines: Line[] = raw.map((r) => ({ key: key(r), label: name(r), avg: r.avg, min: r.min, max: r.max, last: r.last, tone: r === main ? "main" : "many" }));
  return (
    <Graph
      {...p}
      lines={lines}
      names={false}
      limits={!limitFor || limitFor(main) ? limits : []}
      extra={
        // A table has every part in a row of its own: there is nothing to pick.
        p.asTable ? null : raw.length > 1 && picked === undefined ? (
          <Picker raw={raw} main={key(main)} keyOf={key} name={name} onPick={setOwn} format={p.format} at={p.at} others={<Others lines={lines} at={p.at} format={(v) => p.format(v)} />} />
        ) : (
          <>
            <Legend lines={lines.filter((l) => l.tone === "main")} at={p.at} format={(v) => p.format(v)} />
            {raw.length > 1 && <Others lines={lines} at={p.at} format={(v) => p.format(v)} />}
          </>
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
    const v = at !== null ? r.avg[at] : lastOf(r.avg);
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
      from0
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
