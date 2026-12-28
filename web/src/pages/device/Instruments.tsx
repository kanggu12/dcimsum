// What a BMC reads, each kind of sensor in the form that tells whether it is well: temperatures on one scale with the
// limits of their maker, fans as columns beside each other, where the one that turns slower is seen, supplies by how much
// of what they can they give, voltages by how far they are from the middle of what they may be, and the parts as the slots
// they sit in. The same as a table is one press away, for whoever wants every limit in numbers.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useLocation } from "react-router";
import { HealthDot } from "../../components/Health";
import { useT } from "../../i18n";
import { factLabel, isData, rowsOf, toneOf, valueText, withUnit, type CatalogFact, type Row } from "../../lib/facts";
import { bytes } from "../../lib/format";
import { rowAt } from "../../lib/health";
import { heatOf, shadeOf } from "../../lib/hues";
import { FactTable, Toned } from "./Facts";
import { gaugeRange } from "./looks";
import { Section } from "./parts";
import { reveal } from "../../lib/parts";
import { slat } from "../../lib/slat";

const num = (v: unknown) => (typeof v === "number" ? v : null);
const text = (v: unknown) => (typeof v === "string" ? v : "");
// levelOf is how a sensor or a part is by its own word: nothing when it is well or says nothing.
const levelOf = (v: unknown): "warning" | "critical" | null => {
  const tone = toneOf("status", v);
  return tone === "bad" ? "critical" : tone === "warn" ? "warning" : null;
};
const inkOf = (level: "warning" | "critical" | null) => (level === "critical" ? "var(--bad-dot)" : level === "warning" ? "var(--warn-dot)" : null);

// useMarked is the row an issue led to, brought into sight.
function useMarked(fact: string) {
  const { hash } = useLocation();
  const is = rowAt(hash, fact, "name");
  const ref = useRef<HTMLElement>(null);
  useEffect(() => void reveal(ref.current), [hash]);
  return { is, ref: (on: boolean) => (on ? (ref as React.RefObject<never>) : undefined) };
}

export function Instruments({ value, catalog }: { value: (key: string) => unknown; catalog: CatalogFact[] }) {
  const { t } = useT();
  const [asTable, setTable] = useState(false);
  const sensors = rowsOf(value("bmc.sensors"));
  const fact = catalog.find((c) => c.key === "bmc.sensors");
  const of = (kind: string) => sensors.filter((s) => s.kind === kind && num(s.value) !== null);
  const [temps, fans, volts] = ["temperature", "fan", "voltage"].map(of) as [Row[], Row[], Row[]];
  const drawn = new Set([...temps, ...fans, ...volts]);
  const rest = sensors.filter((s) => !drawn.has(s));
  const psus = rowsOf(value("bmc.psus"));
  const slots = (["bmc.dimms", "bmc.gpus", "bmc.drives"] as const).map((key) => ({ key, rows: rowsOf(value(key)) })).filter((s) => s.rows.length > 0);
  const toggle = sensors.length > 0 && (
    <button type="button" className="btn btn-sm" onClick={() => setTable(!asTable)}>
      {t(asTable ? "trends.chart" : "trends.table")}
    </button>
  );
  const n = (list: unknown[]) => t("bmc.count", { n: list.length });
  // The press stands with the first section of the sensors, whichever that is.
  const first = temps.length ? "temps" : fans.length ? "fans" : volts.length ? "volts" : "rest";
  const extra = (name: string, list: unknown[]) => (
    <>
      <span className="block">{n(list)}</span>
      {name === first && <span className="mt-2 block">{toggle}</span>}
    </>
  );
  return (
    <>
      {asTable && fact ? (
        <Section name="sensors" title={factLabel(t, "bmc.sensors")} extra={<><span className="block">{n(sensors)}</span><span className="mt-2 block">{toggle}</span></>}>
          <FactTable fact={fact} value={sensors} bare />
        </Section>
      ) : (
        <>
          {temps.length > 0 && (
            <Section name="temps" title={t("bmc.temps")} extra={extra("temps", temps)}>
              <Temperatures rows={temps} />
            </Section>
          )}
          {fans.length > 0 && (
            <Section name="fans" title={fans.every((r) => r.unit === "percent") ? t("bmc.fans") : `${t("bmc.fans")} (RPM)`} extra={extra("fans", fans)}>
              <Fans rows={fans} />
            </Section>
          )}
        </>
      )}
      {psus.length > 0 && (
        <Section name="psus" title={factLabel(t, "bmc.psus")} extra={n(psus)}>
          <Supplies rows={psus} />
        </Section>
      )}
      {!asTable && volts.length > 0 && (
        <Section name="volts" title={t("bmc.volts")} extra={extra("volts", volts)}>
          <Voltages rows={volts} />
        </Section>
      )}
      {!asTable && rest.length > 0 && fact && (
        <Section name="rest" title={t(drawn.size ? "bmc.rest" : "fact.bmc.sensors")} extra={extra("rest", rest)}>
          <FactTable fact={fact} value={rest} bare />
        </Section>
      )}
      {slots.length > 0 && (
        <Section name="parts" title={t("bmc.parts")}>
          {/* The names of the parts stand in the middle of their buttons: the first is on the line of the section's. */}
          <div className="-mt-1 flex flex-col gap-4">
            {slots.map((s) => (
              <Slots key={s.key} fact={s.key} rows={s.rows} wide={widthOf(slots.flatMap((x) => x.rows))} />
            ))}
          </div>
        </Section>
      )}
    </>
  );
}

// marked is the ground of the row an issue led to: that of a table's.
const marked = "row-marked bg-[var(--accent-soft)] shadow-[inset_2px_0_0_var(--accent)]";

// Temperatures are on one scale all together: a processor at 70 degrees and the air at 24 are what they are beside each
// other, and each has its own limits marked. What is left to the limit is in words at the end.
function Temperatures({ rows }: { rows: Row[] }) {
  const { t, locale } = useT();
  const mark = useMarked("bmc.sensors");
  const most = Math.max(100, ...rows.flatMap((r) => [num(r.value) ?? 0, num(r.upper_critical) ?? 0]));
  const hi = Math.ceil(most / 10) * 10;
  const at = (v: number) => `${Math.max(0, Math.min(100, (100 * v) / hi))}%`;
  // One column while they are few: a scale is read the better the longer it is.
  return (
    <ul className={`-my-[7px] grid gap-x-10 ${rows.length > 8 ? "xl:grid-cols-2" : ""}`}>
      {rows.map((r) => {
        const v = num(r.value)!;
        const [warm, hot] = [num(r.upper_warning), num(r.upper_critical)];
        const level = levelOf(r.status);
        const on = !!mark.is?.(r);
        return (
          <li key={text(r.name)} ref={mark.ref(on)} className={`-mx-2.5 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 px-2.5 py-[7px] sm:grid-cols-[150px_64px_minmax(0,1fr)_124px] ${on ? marked : ""}`}>
            <span className="flex min-w-0 items-center gap-2">
              <span className="truncate">{text(r.name)}</span>
              {level && <HealthDot state={level} />}
            </span>
            <span className="text-right font-medium tabular-nums">{withUnit(locale, v, text(r.unit))}</span>
            <span data-drawing aria-hidden="true" className="relative block h-3 max-sm:order-last max-sm:col-span-2">
              <span className="track block h-full">
                <span className="in-grow block h-full [transition:width_500ms_var(--glide)]" style={{ width: at(v), background: inkOf(level) ?? heatOf(v, { low: 15, warm: warm ?? undefined, hot: hot ?? undefined, top: 95 }).css }} />
              </span>
              {warm !== null && <span className="absolute -inset-y-[3px] w-[1.5px] bg-[var(--warn-dot)]" style={{ left: at(warm) }} />}
              {hot !== null && <span className="absolute -inset-y-[3px] w-[1.5px] bg-[var(--bad-dot)]" style={{ left: at(hot) }} />}
            </span>
            <span className="text-right text-ink-3 tabular-nums max-sm:hidden">{(hot ?? warm) !== null && t("bmc.limit", { v: withUnit(locale, (hot ?? warm)!, text(r.unit)) })}</span>
          </li>
        );
      })}
    </ul>
  );
}

// How many blocks a fan's column has.
const BLOCKS = 12;

// Fans stand side by side: they turn together, and the one that does not is the shorter column.
function Fans({ rows }: { rows: Row[] }) {
  const { t, locale } = useT();
  const mark = useMarked("bmc.sensors");
  const share = rows.every((r) => r.unit === "percent");
  // No BMC says how fast a fan can turn: the fastest of them stands at three quarters, and what matters is who is not as
  // the others are.
  const most = share ? 100 : Math.max(1, ...rows.map((r) => num(r.value)!)) / 0.75;
  return (
    <ul className="-mx-1.5 -my-1.5 flex flex-wrap gap-x-2 gap-y-4">
      {rows.map((r) => {
        const v = num(r.value)!;
        const level = levelOf(r.status);
        const lit = Math.round((v / most) * BLOCKS);
        const colour = inkOf(level) ?? shadeOf("air", (0.6 * v) / most).css;
        const low = num(r.lower_critical) ?? num(r.lower_warning);
        const on = !!mark.is?.(r);
        return (
          <li key={text(r.name)} ref={mark.ref(on)} title={low === null ? undefined : t("bmc.least", { v: withUnit(locale, low, text(r.unit)) })} className={`flex w-[76px] flex-col items-center px-1.5 py-1.5 ${on ? marked : ""}`}>
            <span data-drawing aria-hidden="true" className="flex w-full flex-col gap-[2px]">
              {Array.from({ length: BLOCKS }, (_, i) => (
                <span key={i} className="h-[5px] w-full transition-colors duration-300" style={{ background: BLOCKS - i <= lit ? colour : level && i === BLOCKS - 1 ? colour : "var(--track)" }} />
              ))}
            </span>
            <span className={`mt-2 font-medium tabular-nums ${level === "critical" ? "text-bad" : level ? "text-warn" : ""}`}>{valueText(v, "number", share ? "percent" : undefined, locale, t)}</span>
            <span className="flex max-w-full items-center gap-1.5 text-xs text-ink-3">
              <span className={`truncate ${isData(r.name) ? "mono" : ""}`}>{text(r.name)}</span>
              {level && <HealthDot state={level} />}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

// Supplies are how much of what each can it gives: two that share the work give about the same, and one that is gone gives
// nothing while the other carries all of it.
function Supplies({ rows }: { rows: Row[] }) {
  const { t, locale } = useT();
  const mark = useMarked("bmc.psus");
  return (
    <ul className="-my-[7px]">
      {rows.map((r) => {
        const [input, capacity] = [num(r.input_watts), num(r.capacity_watts)];
        const state = text(r.state);
        const level = levelOf(state);
        const on = !!mark.is?.(r);
        return (
          <li key={text(r.name)} ref={mark.ref(on)} className={`-mx-2.5 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 px-2.5 py-[7px] sm:grid-cols-[150px_64px_minmax(0,1fr)_124px] ${on ? marked : ""}`}>
            <span className="truncate">{text(r.name)}</span>
            <span className="text-right">
              <Toned tone={toneOf("state", state)}>{valueText(state, "string", undefined, locale, t)}</Toned>
            </span>
            <span data-drawing aria-hidden="true" className="track block h-3 max-sm:order-last max-sm:col-span-2">
              <span className="in-grow block h-full [transition:width_500ms_var(--glide)]" style={{ width: slat(input !== null && capacity ? (100 * input) / capacity : 0), background: inkOf(level) ?? "var(--watt)" }} />
            </span>
            <span className="text-right whitespace-nowrap tabular-nums max-sm:hidden">
              {input === null ? "-" : withUnit(locale, Math.round(input), "watts")}
              {capacity ? <span className="text-ink-3"> / {withUnit(locale, capacity, "watts")}</span> : null}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

// Voltages are each in the middle of the band they may be in, or on their way out of it.
function Voltages({ rows }: { rows: Row[] }) {
  const { locale } = useT();
  const mark = useMarked("bmc.sensors");
  return (
    <ul className="grid grid-cols-[repeat(auto-fill,minmax(168px,1fr))] gap-x-8 gap-y-4">
      {rows.map((r) => {
        const v = num(r.value)!;
        const g = gaugeRange(r);
        const level = levelOf(r.status) ?? (g?.past || null);
        const x = (n: number) => `${((n - g!.lo) / (g!.hi - g!.lo)) * 100}%`;
        const on = !!mark.is?.(r);
        return (
          <li key={text(r.name)} ref={mark.ref(on)} className={on ? `-m-1.5 p-1.5 ${marked}` : ""}>
            <span className="flex items-baseline justify-between gap-3">
              <span className={`truncate ${isData(r.name) ? "mono" : ""}`}>{text(r.name)}</span>
              <span className="font-medium whitespace-nowrap tabular-nums">{withUnit(locale, v, text(r.unit))}</span>
            </span>
            {g && (
              <span data-drawing aria-hidden="true" className="relative mt-2 block h-3">
                <span className="track absolute inset-x-0 top-[3px] block h-1.5" />
                {g.marks.map((m, i) => (
                  <span key={i} className={`absolute inset-y-0 w-[1.5px] ${m.critical ? "bg-[var(--bad-dot)]" : "bg-[var(--warn-dot)]"}`} style={{ left: x(m.at) }} />
                ))}
                <span className="absolute inset-y-0 -ml-[2px] w-1 transition-[left] duration-500" style={{ left: x(v), background: inkOf(level) ?? "var(--ink)" }} />
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}

// widthOf is as wide as the longest name of these with its light. All parts of a machine have the same, so that every line
// of them stands under the one before, also those of another kind.
const widthOf = (rows: Row[]) => Math.min(180, Math.max(36, Math.ceil(Math.max(...rows.map((r) => text(r.name).length)) * 7.3) + 17 + (rows.some((r) => levelOf(r.health)) ? 20 : 0)));

// Slots are the parts of one kind as they sit in the machine. The one picked says what it is, with what is asked for when
// a new one is ordered: its part number and its serial.
function Slots({ fact, rows, wide }: { fact: "bmc.dimms" | "bmc.gpus" | "bmc.drives"; rows: Row[]; wide: number }) {
  const { t, locale } = useT();
  const mark = useMarked(fact);
  const [picked, setPicked] = useState<string | null>(null);
  const ledTo = mark.is && rows.find((r) => mark.is!(r));
  const ill = rows.find((r) => levelOf(r.health));
  const open = rows.find((r) => r.name === picked) ?? ledTo ?? ill;
  const size = open && (num(open.size_bytes) ?? num(open.capacity_bytes));
  const words = open && [open.manufacturer, open.model, open.type ?? open.media, size ? bytes(size) : null].filter((v): v is string => typeof v === "string" && v !== "");
  return (
    <div className="grid gap-x-4 gap-y-2 sm:grid-cols-[150px_minmax(0,1fr)]">
      <h3 className="leading-7">
        {t(`bmc.slots.${fact.slice(4)}`)} <span className="ml-1 text-ink-3 tabular-nums">{rows.length}</span>
      </h3>
      <div className="min-w-0">
        <ul className="grid gap-1.5" style={{ gridTemplateColumns: `repeat(auto-fill, ${wide}px)` }} role="radiogroup" aria-label={t(`bmc.slots.${fact.slice(4)}`)}>
          {rows.map((r) => {
            const level = levelOf(r.health);
            const gone = r.state === "absent" || (fact === "bmc.dimms" && !num(r.size_bytes));
            const is = r === open;
            return (
              <li key={text(r.name)} ref={mark.ref(r === ledTo)} className={r === ledTo ? "row-marked" : undefined}>
                <button
                  type="button"
                  role="radio"
                  aria-checked={is}
                  onClick={() => setPicked(text(r.name))}
                  className={`flex h-7 w-full items-center justify-center gap-1.5 border-b-2 px-2 text-xs transition-colors duration-150 ${gone ? "text-ink-3" : ""} ${is ? "bg-[var(--accent-soft)]" : "bg-[var(--panel-2)] hover:bg-[var(--hover)]"}`}
                  style={{ borderColor: inkOf(level) ?? (gone ? "var(--track)" : "var(--fine)") }}
                >
                  <span className={`truncate ${isData(r.name) ? "mono" : ""}`}>{text(r.name)}</span>
                  {level && <HealthDot state={level} />}
                </button>
              </li>
            );
          })}
        </ul>
        {open && (
          <p className="mt-2 flex flex-wrap items-baseline gap-x-4 gap-y-0.5 text-ink-2">
            {text(open.health) && <Toned tone={toneOf("health", open.health)}>{valueText(open.health, "string", undefined, locale, t)}</Toned>}
            <span>{words!.join(" ")}</span>
            {text(open.part_number) && <Named label={t("factcol.part_number")}>{text(open.part_number)}</Named>}
            {text(open.serial) && <Named label={t("factcol.serial")}>{text(open.serial)}</Named>}
          </p>
        )}
      </div>
    </div>
  );
}

function Named({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className="whitespace-nowrap">
      <span className="text-ink-3">{label}</span> <span className="mono">{children}</span>
    </span>
  );
}
