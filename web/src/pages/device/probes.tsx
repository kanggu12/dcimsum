// What the sensors of a room say at the top of their device's page: the temperatures and the humidities each
// on one scale, so that the odd one is seen, and what found water, smoke or an open door in words.
import { HealthDot } from "../../components/Health";
import { Day, Fills, Figure, Warm } from "../../components/Mini";
import { useT } from "../../i18n";
import { numberText, rowsOf, withUnit, type Row, type Translate } from "../../lib/facts";
import type { Values } from "../../lib/chart";
import { heatOf, type Warmth } from "../../lib/hues";
import type { Locale } from "../../i18n";
import { Reading } from "./looks";
import type { Cell } from "./Now";
import { slat } from "../../lib/slat";

const num = (v: unknown) => (typeof v === "number" ? v : null);

// How many of one kind stand in a cell; the others are in the table of the hardware tab.
const MOST = 6;

// found are the states that say a sensor found what it is there to find. A door that is open is no fault.
const found = new Set(["wet", "smoke", "detected", "alarm"]);
export const isFound = (r: Row) => found.has(String(r.state));

// warmthOf is where a sensor of the room is cold and too warm, by the limits set on it.
export const warmthOf = (r: Row): Warmth => ({ low: 12, warm: num(r.upper_warning) ?? undefined, hot: num(r.upper_critical) ?? undefined, top: 45 });

// Scale is the reading of each sensor as a bar on the scale of all of them.
function Scale({ rows, most, colour, digits }: { rows: Row[]; most: number; colour: (r: Row) => string; digits: number }) {
  const { t, locale } = useT();
  return (
    <ul className="grid gap-y-2">
      {rows.slice(0, MOST).map((r) => (
        <li key={String(r.name)} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 text-xs">
          <span className="truncate text-ink-2" title={String(r.name)}>{String(r.probe || r.name)}</span>
          <span className="tabular-nums">{r.unit === "celsius" ? `${numberText(locale, num(r.value)!, digits)} °C` : withUnit(locale, num(r.value)!, String(r.unit))}</span>
          <span data-drawing aria-hidden="true" className="track col-span-2 mt-0.5 block h-2">
            <span className="in-grow block h-full" style={{ width: slat(Math.max(1, (100 * num(r.value)!) / most)), background: colour(r) }} />
          </span>
        </li>
      ))}
      {rows.length > MOST && <li className="text-xs text-ink-3">{t("now.probes.more", { n: rows.length - MOST })}</li>}
    </ul>
  );
}

// probeCells are the cells of the sensors of a room, and none for a device without any. day is what one of them
// read over the last day: a sensor that is alone of its kind has that under it, and several are held against
// each other.
export function probeCells(t: Translate, value: unknown, worst: (...codes: string[]) => string | undefined, day: (metric: string, label: string) => Values): Cell[] {
  const all = rowsOf(value);
  const of = (kind: string) => all.filter((r) => r.kind === kind && num(r.value) !== null).sort((a, b) => num(b.value)! - num(a.value)!);
  const out: Cell[] = [];
  const temps = of("temperature");
  if (temps.length) {
    const top = Math.max(45, ...temps.map((r) => num(r.value)!));
    out.push({
      key: "temps", to: "heat", label: t("now.probes.temperature"), level: temps.some((r) => r.status !== "ok") ? worst("sensor") : undefined, value: <Figure value={num(temps[0]!.value)!} unit="°C" digits={1} />,
      more: temps.length > 1 && String(temps[0]!.probe || temps[0]!.name), picture:
        temps.length > 1 ? (
          <Scale rows={temps} most={top} digits={1} colour={(r) => heatOf(num(r.value)!, warmthOf(r)).css} />
        ) : (
          <>
            <Warm value={num(temps[0]!.value)!} warmth={warmthOf(temps[0]!)} text={(v) => `${v}°`} />
            <Day values={day("temp.sensor", String(temps[0]!.name))} form="line" hue="heat" warmth={warmthOf(temps[0]!)} height={40} />
          </>
        ),
    });
  }
  const damp = of("humidity");
  if (damp.length)
    out.push({
      key: "damp", to: "heat", label: t("now.probes.humidity"), level: damp.some((r) => r.status !== "ok") ? worst("sensor") : undefined, value: <Figure value={Math.round(num(damp[0]!.value)!)} unit="%" />,
      more: damp.length > 1 && String(damp[0]!.probe || damp[0]!.name), picture: damp.length > 1 ? <Scale rows={damp} most={100} digits={0} colour={() => "var(--room)"} /> : <Day values={day("humidity", String(damp[0]!.name))} form="area" hue="room" min={0} max={100} height={72} />,
    });
  const states = all.filter((r) => typeof r.state === "string" && r.state !== "").sort((a, b) => Number(isFound(b)) - Number(isFound(a)));
  if (states.length) {
    const n = states.filter(isFound).length;
    out.push({
      key: "states", to: "../hardware#fact-env.sensors", label: t("now.probes.states"), level: n ? worst("leak.detected", "snmp.smoke", "sensor") : undefined,
      value: <span className="readout block pt-[3px] pb-[5px] text-[22px] leading-8">{n ? t("now.probes.found", { n }) : t("now.probes.fine")}</span>,
      picture: (
        <ul className="grid gap-y-1.5 text-xs">
          {states.slice(0, MOST).map((r) => (
            <li key={String(r.name)} className="flex items-center gap-2">
              <HealthDot state={isFound(r) ? "critical" : "ok"} />
              <span className="min-w-0 flex-1 truncate text-ink-2" title={String(r.name)}>{String(r.name)}</span>
              <Reading row={r} />
            </li>
          ))}
          {states.length > MOST && <li className="text-ink-3">{t("now.probes.more", { n: states.length - MOST })}</li>}
        </ul>
      ),
    });
  }
  return out;
}

// bankCell is the phases and breakers of a PDU by how much of its rating each carries, the fullest first.
export function bankCell(t: Translate, locale: Locale, value: unknown, limit: number | undefined, level: string | undefined): Cell[] {
  const all = rowsOf(value).filter((r) => num(r.load_percent) !== null);
  const parts = all.some((r) => r.kind !== "input") ? all.filter((r) => r.kind !== "input") : all;
  if (parts.length === 0) return [];
  const rows = parts.sort((a, b) => num(b.load_percent)! - num(a.load_percent)!);
  const top = rows[0]!;
  const amps = num(top.current_amps) === null ? "" : `, ${withUnit(locale, num(top.current_amps)!, "amps")}`;
  return [
    {
      key: "banks", to: "bank", label: t("now.banks"), level, value: <Figure value={Math.round(num(top.load_percent)!)} unit="%" />, more: `${String(top.name)}${amps}`,
      picture: <Fills hue="load" plain rows={rows.slice(0, 4).map((r) => ({ key: String(r.name), label: String(r.name), share: num(r.load_percent)! }))} limit={limit} />,
    },
  ];
}
