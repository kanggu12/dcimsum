// All machines as their operating systems say they are. What is asked here is where the work is and what waits: how the
// machines are spread over a measure, each of them in its rack in the shade of it, who has the most and who nothing to
// do, and what their kernels met.
import { useMemo, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import type { S } from "../../api/client";
import { useWidth } from "../../components/Chart";
import { EventLog } from "../../components/EventLog";
import { Segmented } from "../../components/Fields";
import { Sky } from "../../components/Sky";
import { ScaleKey } from "../../components/Strip";
import { useT } from "../../i18n";
import { beside } from "../../lib/beside";
import { evenly } from "../../lib/even";
import { numberText } from "../../lib/facts";
import { shadeOf, type Shade } from "../../lib/hues";
import type { RoomNames } from "../../lib/rooms";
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
// With more racks than this the drawing of them is higher than the window, and the ranking stays in sight beside it.
const HIGH = 72;

// waitsFor is which of the three a machine waits for the most.
const waitsFor = (r: Row): "cpu" | "memory" | "io" => {
  const v = waiting(r);
  return v === r.stall_io ? "io" : v === r.stall_memory ? "memory" : "cpu";
};

export function Systems({ rows, limits, room, rooms }: { rows: Row[]; limits: (key: string) => number | undefined; room: number; rooms: RoomNames }) {
  const { t, locale } = useT();
  const go = useNavigate();
  // What was picked is the address's: whoever opens one machine after the other comes back to it.
  const [params, setParams] = useSearchParams();
  const keep = (k: string, v: string | null) => {
    const n = new URLSearchParams(params);
    if (v) n.set(k, v);
    else n.delete(k);
    setParams(n, { replace: true });
  };
  const there = measures.filter((m) => rows.some((r) => valueOf[m](r) != null));
  const picked = params.get("measure") as Measure;
  const m = there.includes(picked) ? picked : (there[0] ?? "cpu");
  const least = params.get("order") === "least";
  const [over, setOver] = useState<Row | null>(null);
  const pct = (v: number) => `${Math.round(v)}%`;
  // Past a limit it has the colour of what it is, as in the list of the devices.
  const shade = (v: number, of: Measure = m): Shade => {
    const past = limitsOf[of].filter((l) => l.value > 0 && v >= l.value).at(-1);
    return past ? { key: past.level, css: past.level === "critical" ? "var(--bad-dot)" : "var(--warn-dot)" } : shadeOf(hueOf[of], v / 100);
  };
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
    // By their numbers, as two sites can have a hall of one name, and two halls a rack.
    const by = new Map<number, Hall & { of: Map<number, Rack> }>();
    for (const r of answering) {
      const at = r.room_id ?? 0;
      const hall = by.get(at) ?? { id: at, name: at ? rooms.of(at, r.room) : "", racks: [], of: new Map<number, Rack>() };
      by.set(at, hall);
      const rack = hall.of.get(r.rack_id ?? 0) ?? { id: r.rack_id ?? 0, name: r.rack, machines: [] };
      if (!rack.machines.length) hall.racks.push(rack);
      hall.of.set(rack.id, rack);
      rack.machines.push(r);
    }
    const all = [...by.values()].sort((a, b) => inOrder(a.name, b.name));
    for (const h of all) h.racks.sort((a, b) => inOrder(a.name, b.name));
    return all;
  }, [rows, rooms]);
  const racks = halls.reduce((a, h) => a + h.racks.length, 0);
  const placeOf = (r: Row) => [halls.length > 1 && r.room, r.rack].filter(Boolean).join(" ");
  const ranked = useMemo(() => {
    const with_ = answering.filter((r) => valueOf[m](r) != null).sort((a, b) => valueOf[m](b)! - valueOf[m](a)! || inOrder(a.name, b.name));
    return (least ? with_.reverse() : with_).slice(0, RANKED);
  }, [rows, m, least]);
  const silent = rows.filter((r) => !r.answers);
  const row = evenly(there.length);
  return (
    <>
      <section className="panel @container mb-4 overflow-hidden">
        <ul role="radiogroup" aria-label={t("monitor.measure")} data-flow className={`-mr-px -mb-px grid ${row.grid}`}>
          {there.map((x, i) => {
            const s = spreads[x]!;
            const top = answering.reduce<Row | null>((a, r) => ((valueOf[x](r) ?? -1) > (a ? (valueOf[x](a) ?? -1) : -1) ? r : a), null);
            return (
              <Tile
                key={x}
                span={i ? "" : row.lead}
                label={t(`monitor.os.${x}`)}
                picked={x === m}
                onPick={() => keep("measure", x)}
                figure={s.median != null && <Median value={Math.round(s.median)} unit="%" />}
                more={top && s.most != null && t("monitor.most", { v: pct(s.most), name: top.name })}
                picture={<Columns spread={s} shade={(v) => shade(v, x)} limits={limitsOf[x]} text={pct} label={t(`monitor.os.${x}`)} />}
              />
            );
          })}
        </ul>
      </section>
      {/* In a wide window the log stands beside both and not under them. */}
      <div data-flow className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(300px,1fr)] 3xl:grid-cols-[minmax(0,5fr)_minmax(320px,3fr)_minmax(0,6fr)]">
        <section className="panel flex min-w-0 flex-col">
          <div className="pane-head flex-wrap gap-y-1 py-2.5">
            <h2>{t("monitor.os.each", { what: t(`monitor.os.${m}`) })}</h2>
            {/* The machine under the pointer, in words; the scale of the shades while there is none. */}
            <span className="ml-auto flex min-h-5 min-w-0 items-center text-ink-2" aria-live="off">
              {over ? (
                <span className="truncate">
                  <Link to={`/devices/${over.id}/trends`} className="font-medium text-ink hover:underline">
                    {over.name}
                  </Link>
                  <span className="mx-2 text-ink-3">{placeOf(over)}</span>
                  <span className="tabular-nums">{valueOf[m](over) == null ? "-" : pct(valueOf[m](over)!)}</span>
                </span>
              ) : (
                <ScaleKey shade={(v) => shade(v)} from={0} to={100} text={pct} />
              )}
            </span>
          </div>
          <Racks halls={halls} value={valueOf[m]} shade={(v) => shade(v)} text={pct} over={over?.id} onOver={setOver} onOpen={(r) => go(`/devices/${r.id}/trends`)} />
          <Silent items={silent} tab="/history" title={t("monitor.silent.os", { n: numberText(locale, silent.length) })} />
        </section>
        <section ref={beside} className={`panel flex min-w-0 flex-col ${racks > HIGH ? "lg:sticky lg:self-start" : ""}`}>
          <div className="pane-head flex-wrap gap-y-1 py-2.5">
            <h2 className="mr-auto">{t("monitor.ranked")}</h2>
            <Segmented value={least ? "least" : "most"} onChange={(v) => keep("order", v === "least" ? v : null)} label={t("monitor.ranked")} options={[{ value: "most", label: t("monitor.ranked.most") }, { value: "least", label: t("monitor.ranked.least") }]} />
          </div>
          {/* As high as the drawing beside it, its rows shared out over that as far as they still read as one list. */}
          <ol className="flex grow flex-col border-t border-line-soft px-4 pt-3 pb-4 sm:px-5">
            {ranked.map((r) => {
              const v = valueOf[m](r)!;
              return (
                <li key={r.id} className="grid max-h-[60px] flex-auto grid-cols-[minmax(0,1fr)_auto] content-start gap-x-3 py-1.5">
                  <Link to={`/devices/${r.id}/trends`} className="flex min-w-0 items-baseline gap-2 hover:underline">
                    <span className="truncate font-medium">{r.name}</span>
                    <span className={`flex-none text-xs text-ink-3 ${m === "wait" ? "" : "mono"}`}>{m === "disk" ? r.disk_mount : m === "wait" ? t(`trends.wait.${waitsFor(r)}`) : placeOf(r)}</span>
                  </Link>
                  <span className="tabular-nums">{pct(v)}</span>
                  <span data-drawing aria-hidden="true" className="track col-span-2 mt-1 block h-1.5">
                    <span className="in-grow block h-full" style={{ width: `${v}%`, background: shade(Math.max(45, v)).css }} />
                  </span>
                </li>
              );
            })}
          </ol>
        </section>
        <EventLog source="os" title={t("monitor.os.log")} room={room} className="lg:max-3xl:col-span-2" />
      </div>
    </>
  );
}

type Rack = { id: number; name: string; machines: Row[] };
type Hall = { id: number; name: string; racks: Rack[] };

// A name that does not fit loses its beginning: racks of a row differ in the end of theirs.
const CHARS = 16;
const shortened = (name: string) => (name.length > CHARS ? `…${name.slice(1 - CHARS)}` : name);

// standing is in how many columns the racks stand in a drawing so wide, and how many machines a line of one has: widest is
// the most that a rack has. A cell is 15 px wide at the least: with more machines in a rack its row takes two lines.
export function standing(width: number, racks: number, widest: number, label: number, gap: number): { cols: number; inRow: number } {
  const most = Math.max(1, Math.floor((width + gap) / (label + 6 * 18 + gap)));
  const rowOf = (cols: number) => Math.min(widest, Math.max(1, Math.floor(((width - (cols - 1) * gap) / cols - label + 3) / 18)));
  const wished = Math.min(most, racks <= 10 ? 1 : racks <= 32 ? 2 : racks <= 72 ? 3 : 4);
  // A column less where every rack then has its machines in one line: in two lines each, a cell or two hung under it. Not
  // where the drawing gets longer than a window by that, as with fifty racks of which one is full of small machines.
  let cols = wished;
  while (cols > 1 && rowOf(cols) < widest && Math.ceil(racks / (cols - 1)) <= TALL) cols--;
  if (rowOf(cols) < widest) cols = wished;
  return { cols, inRow: rowOf(cols) };
}
const TALL = 24;

// Racks is every machine as a cell in the row of its rack, all cells of one size, so that the eye goes along a rack and
// down a column alike. The racks stand in as many columns as keep the drawing about as high as the ranking beside it.
function Racks({ halls, value, shade, text, over, onOver, onOpen }: { halls: Hall[]; value: (r: Row) => number | null; shade: (v: number) => Shade; text: (v: number) => string; over?: number; onOver: (r: Row | null) => void; onOpen: (r: Row) => void }) {
  const { t } = useT();
  const [box, width] = useWidth<HTMLDivElement>();
  // A finger has no way to look first: what it meets is named, and opened when it is pressed once more.
  const looks = useRef(false);
  const racks = halls.reduce((a, h) => a + h.racks.length, 0);
  const widest = Math.max(1, ...halls.flatMap((h) => h.racks.map((k) => k.machines.length)));
  // As wide as the longest name of a rack, in the letters of one width.
  const LABEL = Math.max(44, Math.ceil(Math.max(0, ...halls.flatMap((h) => h.racks.map((k) => shortened(k.name).length))) * 7.3) + 10);
  const GAP = 28;
  // Wider than this a cell alone in its rack reads as a bar, and its shade as nothing.
  const WIDE = 44;
  const { cols, inRow } = standing(width, racks, widest, LABEL, GAP);
  const lines = Math.ceil(racks / cols) * Math.ceil(widest / inRow);
  const high = lines <= 9 ? 30 : lines <= 13 ? 22 : 16;
  return (
    <div className="grow border-t border-line-soft px-4 pt-4 pb-5 sm:px-5" onPointerLeave={(e) => e.pointerType !== "touch" && onOver(null)}>
     <div ref={box} className="relative flex flex-col gap-5">
      <Sky />
      {width > 0 &&
        halls.map((h) => (
          <div key={h.id}>
            {halls.length > 1 && <h3 className="mb-2.5 font-semibold">{h.name || t("device.no_rack")}</h3>}
            {/* Down the columns, as the racks of a row are read. */}
            <ul className="grid gap-y-[7px]" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`, columnGap: GAP, gridAutoFlow: "column", gridTemplateRows: `repeat(${Math.ceil(h.racks.length / cols)}, auto)` }}>
              {h.racks.map((rack) => (
                <li key={rack.id} className="grid items-start" style={{ gridTemplateColumns: `${LABEL}px minmax(0, 1fr)` }}>
                  <span className="mono truncate text-xs text-ink-3" style={{ lineHeight: `${high}px` }} title={rack.name}>
                    {shortened(rack.name) || "-"}
                  </span>
                  <span data-drawing className="grid gap-[3px]" style={{ gridTemplateColumns: `repeat(${inRow}, minmax(0, ${WIDE}px))` }}>
                    {rack.machines.map((r) => {
                      const v = value(r);
                      const words = `${r.name} ${v == null ? "-" : text(v)}`;
                      return (
                        <button
                          key={r.id}
                          data-id={r.id}
                          type="button"
                          aria-label={words}
                          title={words}
                          onPointerEnter={(e) => e.pointerType !== "touch" && onOver(r)}
                          onPointerDown={(e) => (looks.current = e.pointerType === "touch" && over !== r.id)}
                          onFocus={() => onOver(r)}
                          onClick={() => {
                            if (!looks.current) return onOpen(r);
                            looks.current = false;
                            onOver(r);
                          }}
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
