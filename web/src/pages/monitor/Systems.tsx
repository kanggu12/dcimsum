// All machines as their operating systems say they are. What is asked here is where the work is and what waits: how the
// machines are spread over a measure, each of them in its rack in the shade of it, who has the most and who nothing to
// do, and what their kernels met.
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router";
import type { S } from "../../api/client";
import { useWidth } from "../../components/Chart";
import { EventLog } from "../../components/EventLog";
import { Segmented } from "../../components/Fields";
import { ScaleKey } from "../../components/Strip";
import { useT } from "../../i18n";
import { shadeOf, type Shade } from "../../lib/hues";
import { spreadOf } from "../../lib/spread";
import { inOrder } from "../../lib/text";
import { Columns, Median, Silent, Tile } from "./parts";

type Row = S["SystemRow"];

// waiting is the most any of the three made something wait: of one that waits for its disk half of the time it does not
// matter that it never waits for memory.
export const waiting = (r: Row): number | null => {
  const v = [r.stall_cpu, r.stall_memory, r.stall_io].filter((x): x is number => x != null);
  return v.length ? Math.max(...v) : null;
};

const measures = ["cpu", "memory", "disk", "gpu", "wait"] as const;
type Measure = (typeof measures)[number];
const valueOf: Record<Measure, (r: Row) => number | null> = { cpu: (r) => r.cpu ?? null, memory: (r) => r.memory ?? null, disk: (r) => r.disk ?? null, gpu: (r) => r.gpu ?? null, wait: waiting };
// What is worked with has the colour of work, and what fills up that of room.
const hueOf: Record<Measure, "load" | "room" | "steel"> = { cpu: "load", memory: "room", disk: "room", gpu: "load", wait: "steel" };

const RANKED = 10;

export function Systems({ rows, limits, room }: { rows: Row[]; limits: (key: string) => number | undefined; room: number }) {
  const { t } = useT();
  const go = useNavigate();
  const there = measures.filter((m) => rows.some((r) => valueOf[m](r) != null));
  const [picked, setPicked] = useState<Measure>("cpu");
  const m = there.includes(picked) ? picked : (there[0] ?? "cpu");
  const [least, setLeast] = useState(false);
  const [over, setOver] = useState<Row | null>(null);
  const pct = (v: number) => `${Math.round(v)}%`;
  const shade = (v: number, of: Measure = m): Shade => shadeOf(hueOf[of], v / 100);
  const limitsOf: Record<Measure, { value: number; level: "warning" | "critical" }[]> = {
    cpu: [],
    gpu: [],
    wait: [],
    memory: [{ value: limits("health.memory_warning_percent") ?? 0, level: "warning" }],
    disk: [{ value: limits("health.disk_warning_percent") ?? 0, level: "warning" }, { value: limits("health.disk_critical_percent") ?? 0, level: "critical" }],
  };
  const answering = rows.filter((r) => r.answers);
  const spreads = useMemo(() => Object.fromEntries(measures.map((x) => [x, spreadOf(answering.map(valueOf[x]), 0, 100, 20)])), [rows]);
  // Each machine in its rack, the racks in the order of their names, room by room.
  const halls = useMemo(() => {
    const by = new Map<string, Map<string, Row[]>>();
    for (const r of answering) {
      const hall = by.get(r.room) ?? new Map<string, Row[]>();
      hall.set(r.rack, [...(hall.get(r.rack) ?? []), r]);
      by.set(r.room, hall);
    }
    return [...by].sort(([a], [b]) => inOrder(a, b)).map(([name, racks]) => ({ name, racks: [...racks].sort(([a], [b]) => inOrder(a, b)) }));
  }, [rows]);
  const ranked = useMemo(() => {
    const with_ = answering.filter((r) => valueOf[m](r) != null).sort((a, b) => valueOf[m](b)! - valueOf[m](a)! || inOrder(a.name, b.name));
    return (least ? with_.reverse() : with_).slice(0, RANKED);
  }, [rows, m, least]);
  const silent = rows.filter((r) => !r.answers);
  const columns = there.length;
  return (
    <>
      <section className="panel mb-4 overflow-hidden">
        <ul role="radiogroup" aria-label={t("monitor.measure")} className={`-mr-px -mb-px grid grid-cols-1 sm:grid-cols-2 ${columns >= 5 ? "lg:grid-cols-5" : columns === 4 ? "lg:grid-cols-4" : "lg:grid-cols-3"}`}>
          {there.map((x) => {
            const s = spreads[x]!;
            const top = answering.reduce<Row | null>((a, r) => ((valueOf[x](r) ?? -1) > (a ? (valueOf[x](a) ?? -1) : -1) ? r : a), null);
            return (
              <Tile
                key={x}
                span=""
                label={t(`monitor.os.${x}`)}
                picked={x === m}
                onPick={() => setPicked(x)}
                figure={s.median != null && <Median value={Math.round(s.median)} unit="%" />}
                more={top && s.most != null && t("monitor.most", { v: pct(s.most), name: top.name })}
                picture={<Columns spread={s} shade={(v) => shade(v, x)} limits={limitsOf[x]} text={pct} label={t(`monitor.os.${x}`)} />}
              />
            );
          })}
        </ul>
      </section>
      <div className="mb-4 grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(300px,1fr)]">
        <section className="panel flex min-w-0 flex-col">
          <div className="pane-head flex-wrap gap-y-1 py-2.5">
            <h2>{t("monitor.os.each", { what: t(`monitor.os.${m}`) })}</h2>
            {/* The machine under the pointer, in words; the scale of the shades while there is none. */}
            <span className="ml-auto flex min-h-5 min-w-0 items-center text-ink-2" aria-live="off">
              {over ? (
                <span className="truncate">
                  <span className="font-medium text-ink">{over.name}</span>
                  <span className="mx-2 text-ink-3">{over.rack}</span>
                  <span className="tabular-nums">{valueOf[m](over) == null ? "-" : pct(valueOf[m](over)!)}</span>
                </span>
              ) : (
                <ScaleKey shade={(v) => shade(v)} from={0} to={100} text={pct} />
              )}
            </span>
          </div>
          <Racks halls={halls} value={valueOf[m]} shade={(v) => shade(v)} text={pct} onOver={setOver} onOpen={(r) => go(`/devices/${r.id}/trends`)} />
          <Silent items={silent} tab="/history" title={t("monitor.silent.os", { n: silent.length })} />
        </section>
        <section className="panel flex min-w-0 flex-col">
          <div className="pane-head flex-wrap gap-y-1 py-2.5">
            <h2 className="mr-auto">{t("monitor.ranked")}</h2>
            <Segmented value={least ? "least" : "most"} onChange={(v) => setLeast(v === "least")} label={t("monitor.ranked")} options={[{ value: "most", label: t("monitor.ranked.most") }, { value: "least", label: t("monitor.ranked.least") }]} />
          </div>
          <ol className="flex grow flex-col justify-between border-t border-line-soft px-4 pt-3 pb-4 sm:px-5">
            {ranked.map((r) => {
              const v = valueOf[m](r)!;
              return (
                <li key={r.id} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 py-1.5">
                  <Link to={`/devices/${r.id}/trends`} className="flex min-w-0 items-baseline gap-2 hover:underline">
                    <span className="truncate font-medium">{r.name}</span>
                    <span className="mono flex-none text-xs text-ink-3">{m === "disk" ? r.disk_mount : r.rack}</span>
                  </Link>
                  <span className="tabular-nums">{pct(v)}</span>
                  <span data-drawing aria-hidden="true" className="track col-span-2 mt-1 block h-1.5">
                    <span className="block h-full" style={{ width: `${v}%`, background: shade(Math.max(45, v)).css }} />
                  </span>
                </li>
              );
            })}
          </ol>
        </section>
      </div>
      <EventLog source="os" title={t("monitor.os.log")} room={room} />
    </>
  );
}

type Hall = { name: string; racks: [string, Row[]][] };

// Racks is every machine as a cell in the row of its rack, all cells of one size, so that the eye goes along a rack and
// down a column alike. The racks stand in as many columns as keep the drawing about as high as the ranking beside it.
function Racks({ halls, value, shade, text, onOver, onOpen }: { halls: Hall[]; value: (r: Row) => number | null; shade: (v: number) => Shade; text: (v: number) => string; onOver: (r: Row | null) => void; onOpen: (r: Row) => void }) {
  const { t } = useT();
  const [box, width] = useWidth<HTMLDivElement>();
  const racks = halls.reduce((a, h) => a + h.racks.length, 0);
  const widest = Math.max(1, ...halls.flatMap((h) => h.racks.map(([, l]) => l.length)));
  const LABEL = 44;
  const GAP = 28;
  // A cell is 15 px wide at the least: with more machines in a rack its row takes two lines.
  const most = Math.max(1, Math.floor((width + GAP) / (LABEL + 6 * 18 + GAP)));
  const cols = Math.min(most, racks <= 10 ? 1 : racks <= 32 ? 2 : racks <= 72 ? 3 : 4);
  const each = (width - (cols - 1) * GAP) / cols - LABEL;
  const inRow = Math.min(widest, Math.max(1, Math.floor((each + 3) / 18)));
  const lines = Math.ceil(racks / cols) * Math.ceil(widest / inRow);
  const high = lines <= 9 ? 30 : lines <= 13 ? 22 : 16;
  return (
    <div className="grow border-t border-line-soft px-4 pt-4 pb-5 sm:px-5" onPointerLeave={() => onOver(null)}>
     <div ref={box} className="flex flex-col gap-5">
      {width > 0 &&
        halls.map((h) => (
          <div key={h.name}>
            {halls.length > 1 && <h3 className="mb-2.5 font-semibold">{h.name || t("device.no_rack")}</h3>}
            {/* Down the columns, as the racks of a row are read. */}
            <ul className="grid gap-y-[7px]" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`, columnGap: GAP, gridAutoFlow: "column", gridTemplateRows: `repeat(${Math.ceil(h.racks.length / cols)}, auto)` }}>
              {h.racks.map(([rack, list]) => (
                <li key={rack} className="grid items-start" style={{ gridTemplateColumns: `${LABEL}px minmax(0, 1fr)` }}>
                  <span className="mono truncate text-xs text-ink-3" style={{ lineHeight: `${high}px` }} title={rack}>
                    {rack || "-"}
                  </span>
                  <span className="grid gap-[3px]" style={{ gridTemplateColumns: `repeat(${inRow}, minmax(0, 1fr))` }}>
                    {list.map((r) => {
                      const v = value(r);
                      const words = `${r.name} ${v == null ? "-" : text(v)}`;
                      return (
                        <button
                          key={r.id}
                          type="button"
                          aria-label={words}
                          title={words}
                          onPointerEnter={() => onOver(r)}
                          onFocus={() => onOver(r)}
                          onClick={() => onOpen(r)}
                          className="outline-1 outline-transparent transition-[background-color,outline-color] duration-300 hover:outline-[var(--ink)]"
                          style={{ height: high, background: v == null ? "var(--track)" : shade(v).css }}
                        />
                      );
                    })}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ))}
     </div>
    </div>
  );
}
