// The figures of one month of a place, each with what it is worth beside it: where it is from, and of how much of the time.
import type { ReactNode } from "react";
import type { S } from "../../api/client";
import type { useT } from "../../i18n";
import { kwTenths, numberText } from "../../lib/facts";
import { carbonText, itKnown, kwhText, meterShare, moneyText, pueText, readShare, type Use } from "./words";

type Ctx = ReturnType<typeof useT>;
export type Told = { key: string; label: string; value: string | null; unit?: string; sub?: string };

// sourceOf says where the figure of the facility is from.
export function sourceOf(t: Ctx["t"], u: Use): string {
  if (!u.facility_from) return t("energy.from.none");
  if (u.facility_from === "places" && (u.rooms_known ?? 0) < (u.rooms ?? 0)) return t("energy.rooms", { known: u.rooms_known ?? 0, n: u.rooms ?? 0 });
  // Meters are worth as much as the hours that they were read in.
  const share = meterShare(u);
  const part = share !== null && share < 100 && (u.facility_from === "meters" || u.facility_from === "places");
  return t(`energy.from.${u.facility_from}${part ? ".read" : ""}`, { pct: share ?? 0 });
}

// readText says how much of the time the IT equipment was read, and of a site of which there was no hour with all of it that
// it is a part.
export function readText(t: Ctx["t"], u: Use): string | undefined {
  const share = readShare(u);
  if (share === null) return undefined;
  return u.hours === 0 && itKnown(u) ? t("energy.read.part") : t("energy.read", { pct: share });
}

// told are the figures of a month, for the page and for the sheet of paper. A cost and carbon dioxide are among them only
// where the settings or a bill say something of them.
export function told({ t, locale }: Ctx, u: Use, report: S["EnergyReport"], costs: boolean): Told[] {
  const over = u.pue == null ? undefined : u.pue < 1 ? "energy.below" : (u.rooms_known ?? 0) < (u.rooms ?? 0) && u.facility_from === "places" ? "energy.rooms" : u.facility_from === "bill" ? "energy.over.month" : u.facility_from === "meters" ? "energy.over.both" : undefined;
  const list: Told[] = [
    { key: "facility", label: t("energy.facility"), value: u.facility_kwh != null ? kwhText(locale, u.facility_kwh) : null, unit: "kWh", sub: sourceOf(t, u) },
    { key: "it", label: t("energy.it"), value: itKnown(u) ? kwhText(locale, u.it_kwh) : null, unit: "kWh", sub: readText(t, u) },
    { key: "power", label: t("energy.power"), value: u.average_w != null ? kwTenths(locale, u.average_w) : null, unit: "kW", sub: u.peak_w != null ? t("energy.peak", { kw: kwTenths(locale, u.peak_w) }) : undefined },
    { key: "pue", label: t("energy.pue"), value: u.pue != null ? pueText(locale, u.pue) : null, sub: over && t(over, { known: u.rooms_known ?? 0, n: u.rooms ?? 0 }) },
  ];
  if (costs)
    list.push({
      key: "cost",
      label: t("energy.cost"),
      value: u.cost != null ? moneyText(locale, u.cost, report.currency) : null,
      sub: u.cost == null || u.total_kwh <= 0 ? undefined : u.cost_partly ? t("energy.cost.partly") : t("energy.price", { price: moneyText(locale, Number((u.cost / u.total_kwh).toPrecision(3)), report.currency, true) }),
    });
  if (report.co2 != null) {
    const [value, unit] = carbonText(locale, u.co2_kg ?? 0);
    list.push({ key: "co2", label: t("energy.co2"), value: u.co2_kg != null ? value : null, unit, sub: t("energy.co2.rate", { g: numberText(locale, report.co2, 1) }) });
  }
  return list;
}

// Of four one row, and of six two of three or one of all: no row of them ends early.
const GRID: Record<number, string> = { 4: "grid-cols-2 sm:grid-cols-4", 5: "grid-cols-2 sm:grid-cols-3 xl:grid-cols-5", 6: "grid-cols-2 sm:grid-cols-3 2xl:grid-cols-6" };

export function Figures({ list, waits }: { list: Told[]; waits?: ReactNode }) {
  return (
    <dl className={`grid gap-x-5 gap-y-4 ${GRID[list.length] ?? GRID[6]}`}>
      {list.map((f) => (
        <div key={f.key} data-figure={f.key} className="min-w-0">
          <dt className="text-ink-2">{f.label}</dt>
          <dd>
            {waits ?? (
              <>
                <span className="readout flex h-8 items-baseline text-[22px] leading-8 whitespace-nowrap">
                  {f.value ?? <span className="font-sans text-[13px] font-normal text-ink-3">-</span>}
                  {f.value !== null && f.unit && <span className="ml-1 font-sans text-[13px] font-medium tracking-normal text-ink-2">{f.unit}</span>}
                </span>
                {/* As high without a word as with one: the graph under them stays where it is from month to month. */}
                <span className="block min-h-[18px] text-xs leading-[18px] text-ink-3">{f.sub}</span>
              </>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}
