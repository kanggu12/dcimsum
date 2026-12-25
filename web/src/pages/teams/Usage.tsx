// What the devices of each team drew over a month and the units they took: what a room's costs are shared out by. The bars
// are the energy, as that is what adds up; a team's part of all of it stands beside its number.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Download } from "lucide-react";
import { useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { fileHref } from "../../components/DevicesFile";
import { ListBox } from "../../components/ListBox";
import { MoreMenu } from "../../components/MoreMenu";
import { monthYear } from "../../components/WarrantyMonths";
import { useT } from "../../i18n";
import { kwTenths, kwText, numberText } from "../../lib/facts";
import { inOrder } from "../../lib/text";
import { stepMonth, thisMonth } from "./months";

// useUsage is the use of a month, which is in the address of the page.
function useUsage() {
  const { tz } = useT();
  const [params, setParams] = useSearchParams();
  const now = thisMonth(tz);
  const asked = params.get("month") ?? "";
  const month = /^\d{4}-(0[1-9]|1[0-2])$/.test(asked) && asked <= now ? asked : now;
  const go = (m: string) =>
    setParams(
      (p) => {
        const n = new URLSearchParams(p);
        if (m === now) n.delete("month");
        else n.set("month", m);
        return n;
      },
      { replace: true, preventScrollReset: true },
    );
  const use = useQuery({ queryKey: ["team-usage", month], queryFn: () => call(api.GET("/teams/usage", { params: { query: { month } } })), placeholderData: keepPreviousData, staleTime: 5 * 60_000 });
  return { month, now, go, use };
}
type Used = ReturnType<typeof useUsage>;

// Month goes from one month to the next.
function Month({ of: { month, now, go } }: { of: Used }) {
  const { t, locale } = useT();
  return (
    <>
      <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => go(stepMonth(month, -1))} aria-label={t("teams.use.before")} title={t("teams.use.before")}>
        <ChevronLeft size={14} />
      </button>
      <span className="min-w-[104px] text-center">{monthYear(month, locale)}</span>
      <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={month === now} onClick={() => go(stepMonth(month, 1))} aria-label={t("teams.use.after")} title={t("teams.use.after")}>
        <ChevronRight size={14} />
      </button>
    </>
  );
}

function Save({ month }: { month: string }) {
  const { t } = useT();
  const file = (format: string) => {
    const a = document.createElement("a");
    a.href = fileHref("/teams/usage/export", { month, format });
    a.download = "";
    a.click();
  };
  return <MoreMenu label={t("teams.use.file")} icon={Download} className="btn-sm" bare="phone" actions={[{ label: "Excel (.xlsx)", icon: Download, run: () => file("xlsx") }, { label: "CSV (.csv)", icon: Download, run: () => file("csv") }]} />;
}

// UsageOf is the use of one team, in figures: a bar of it against itself would always be a full one.
export function UsageOf({ id }: { id: number }) {
  const { t, locale } = useT();
  const used = useUsage();
  const x = used.use.data?.items.find((i) => i.id === id);
  const rows: [label: string, value: string | null, unit: string][] = [
    [t("teams.use.energy"), x && x.hours > 0 ? numberText(locale, x.kwh, x.kwh < 100 ? 1 : 0) : null, "kWh"],
    [t("teams.use.average_power"), x?.average_w != null ? kwText(locale, x.average_w) : null, "kW"],
    [t("teams.use.peak_power"), x?.peak_w != null ? kwText(locale, x.peak_w) : null, "kW"],
    [t("teams.use.units"), x?.units_average != null ? numberText(locale, x.units_average, 1) : null, "U"],
    [t("teams.use.devices"), x?.devices_average != null ? numberText(locale, x.devices_average, 1) : null, ""],
  ];
  return (
    <section className="panel" aria-label={t("teams.use")}>
      <div className="pane-head">
        <h2>{t("teams.use")}</h2>
      </div>
      {used.use.error && !used.use.data ? (
        <ErrorNote error={used.use.error} retry={() => used.use.refetch()} />
      ) : (
        <div className="px-4 pb-3 sm:px-5">
          <div className="mb-1 -ml-1.5 flex items-center gap-1">
            <Month of={used} />
            <span className="ml-auto">
              <Save month={used.month} />
            </span>
          </div>
          <dl className={used.use.isPlaceholderData ? "opacity-60 transition-opacity" : ""}>
            {rows.map(([label, value, unit]) => (
              <div key={label} className="flex min-h-9 items-center justify-between gap-3 border-b border-line-soft last:border-b-0">
                <dt className="text-ink-2">{label}</dt>
                <dd className="mono">
                  {value ?? <span className="text-ink-3">-</span>}
                  {value && unit && <span className="ml-1.5 text-ink-3">{unit}</span>}
                </dd>
              </div>
            ))}
          </dl>
        </div>
      )}
    </section>
  );
}

// Usage is the use of all the teams beside each other.
export function Usage({ teams }: { teams: S["Team"][] }) {
  const { t, locale } = useT();
  const used = useUsage();
  const { use } = used;
  const mine = new Set(teams.map((x) => x.id));
  const items = (use.data?.items ?? []).filter((x) => mine.has(x.id)).sort((a, b) => b.kwh - a.kwh || inOrder(a.name, b.name));
  const most = Math.max(0.001, ...items.map((x) => x.kwh));
  const all = items.reduce((n, x) => n + x.kwh, 0);
  const dash = <span className="text-ink-3">-</span>;
  return (
    <section className="panel overflow-hidden" aria-label={t("teams.use")}>
      <div className="pane-head flex-wrap gap-x-5 gap-y-1.5 sm:py-3">
        <span className="flex flex-wrap items-baseline gap-x-5">
          <h2>{t("teams.use")}</h2>
          {all > 0 && <span className="text-ink-3">{t("teams.use.all", { kwh: numberText(locale, all, 0) })}</span>}
        </span>
        <span className="flex items-center gap-2.5 sm:ml-auto">
          <Month of={used} />
          <Save month={used.month} />
        </span>
      </div>
      {use.error && !use.data ? (
        <ErrorNote error={use.error} retry={() => use.refetch()} />
      ) : (
        <ListBox>
          <table className={`table ${use.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
            <thead>
              <tr>
                <th>{t("teams.one")}</th>
                {/* Over the bars, and over the numbers where a phone has no room for bars. */}
                <th className="w-[36%] max-sm:!text-right">{t("teams.use.kwh")}</th>
                <th className="num hidden sm:table-cell">{t("teams.use.average")}</th>
                <th className="num hidden sm:table-cell">{t("teams.use.peak")}</th>
                <th className="num max-md:!pr-5">{t("teams.use.units")}</th>
                <th className="num hidden md:table-cell">{t("teams.use.devices")}</th>
              </tr>
            </thead>
            <tbody>
              {items.map((x) => (
                <tr key={x.id}>
                  <td className="font-medium">
                    <span className="block max-w-[240px] truncate">{x.name}</span>
                  </td>
                  <td>
                    <span className="flex items-center gap-3">
                      <span data-drawing className="hidden h-2.5 min-w-0 flex-1 sm:block" aria-hidden="true">
                        <span className="block h-full rounded-xs bg-[var(--watt)]" style={{ width: `${(100 * x.kwh) / most}%`, minWidth: x.kwh > 0 ? 2 : 0 }} />
                      </span>
                      <span className="mono w-[76px] flex-none text-right max-sm:ml-auto">{x.hours > 0 ? numberText(locale, x.kwh, x.kwh < 100 ? 1 : 0) : dash}</span>
                      <span className="mono hidden w-9 flex-none text-right text-ink-3 lg:inline">{all > 0 && x.hours > 0 && items.length > 1 ? `${Math.round((100 * x.kwh) / all)}%` : ""}</span>
                    </span>
                  </td>
                  <td className="num mono hidden sm:table-cell">{x.average_w != null ? kwTenths(locale, x.average_w) : dash}</td>
                  <td className="num mono hidden sm:table-cell">{x.peak_w != null ? kwTenths(locale, x.peak_w) : dash}</td>
                  <td className="num mono max-md:!pr-5">{x.units_average != null ? numberText(locale, x.units_average, 1) : dash}</td>
                  <td className="num mono hidden md:table-cell">{x.devices_average != null ? numberText(locale, x.devices_average, 1) : dash}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ListBox>
      )}
    </section>
  );
}
