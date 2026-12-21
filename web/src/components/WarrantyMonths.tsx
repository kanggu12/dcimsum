// When the warranties of the devices end, month by month for the year to come: an amount for each
// step of time, so columns that stand on zero, each with its number over it. What ends within the
// days of the settings, what has ended and what is not on record are counted beside them.
import { Link } from "react-router";
import type { S } from "../api/client";
import { useT } from "../i18n";

// The columns' height: the highest column is this tall, and a month of none has none.
const TALL = 72;

export function WarrantyMonths({ data }: { data: S["Warranties"] }) {
  const { t, locale } = useT();
  const most = Math.max(1, ...data.months.map((m) => m.devices));
  const month = (m: string) => {
    const [y, n] = m.split("-").map(Number);
    return new Intl.DateTimeFormat(locale, { month: "short" }).format(new Date(y!, n! - 1, 1));
  };
  return (
    <section className="panel mb-3">
      <div className="pane-head flex-wrap gap-x-6">
        <h2>{t("life.chart.title")}</h2>
        {/* What the columns leave out, each a link to the devices it counts. */}
        <span className="ml-auto flex flex-wrap items-center gap-x-5 gap-y-1 text-ink-2">
          <Link to={`/devices?warranty_within=${data.days}&sort=warranty`} className="inline-flex items-center gap-2 hover:text-ink">
            <span className={`dot ${data.soon ? "dot-warn" : ""}`} />
            {t("life.chart.soon", { n: data.soon, days: data.days })}
          </Link>
          <Link to="/devices?warranty_ended=1&sort=warranty" className="hover:text-ink">
            {t("life.chart.ended", { n: data.ended })}
          </Link>
          <span>{t("life.chart.none", { n: data.none })}</span>
        </span>
      </div>
      {/* A month a column; a new year begins with its number under its first month. */}
      <ol className="grid grid-cols-12 items-end gap-1.5 border-t border-line px-5 pt-4 pb-4 sm:gap-3" aria-label={t("life.chart.title")}>
        {data.months.map((m, i) => (
          <li key={m.month} className="flex min-w-0 flex-col items-center">
            <span className={`mono text-xs ${m.devices ? "text-ink" : "text-ink-3"}`}>{m.devices}</span>
            <span className="mt-1 w-full max-w-10 rounded-xs bg-[var(--data-1)]" style={{ height: Math.round((m.devices / most) * TALL) }} aria-hidden />
            {/* The zero line every column stands on. */}
            <span className="h-px w-full bg-[var(--line)]" aria-hidden />
            <span className="mt-1.5 truncate text-xs text-ink-3" title={m.month}>
              {month(m.month)}
            </span>
            {/* The year starts at its first month and may run on under the next ones, which
                have none of their own to cover it with. */}
            <span className="relative h-4 w-full text-xs text-ink-3">
              {(i === 0 || m.month.endsWith("-01")) && (
                // On a phone the first month's year ran into that of a January beside it, which
                // says the year that matters.
                <span className={`absolute left-1/2 -translate-x-1/2 whitespace-nowrap max-sm:left-0 max-sm:translate-x-0 ${i === 0 && data.months[1]?.month.endsWith("-01") ? "max-sm:hidden" : ""}`}>
                  {m.month.slice(0, 4)}
                </span>
              )}
            </span>
          </li>
        ))}
      </ol>
    </section>
  );
}
