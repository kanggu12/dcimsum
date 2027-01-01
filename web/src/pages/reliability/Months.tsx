// Twelve months beside each other: a column for how long a device was down in each, on average, and a line for how long it
// may be. Drawn from nothing up, as 99.95 and 99.7 percent are one height on a scale of percents; the share of each month
// is the number over its column.
import { useRef, type KeyboardEvent } from "react";
import { Swatch, useWidth } from "../../components/Chart";
import { monthYear } from "../../components/WarrantyMonths";
import { useT } from "../../i18n";
import { scale } from "../../lib/chart";
import { numberText } from "../../lib/facts";
import { timeWriter } from "../../lib/writers";
import { kept, shareText, spanText, targetText, type Report } from "./words";

type Month = Report["months"][number];

const HEAD = 20;
const FOOT = 38;

export function Months({ months, chosen, onPick, height, paper }: { months: Month[]; chosen: string; onPick?: (month: string) => void; height: number; paper?: boolean }) {
  const { t, locale } = useT();
  const [box, measured] = useWidth<HTMLDivElement>();
  const row = useRef<HTMLDivElement>(null);
  // On paper the width is that of the sheet's text, whatever window it is printed from.
  const width = paper ? 680 : measured;
  const known = months.filter((m) => m.availability != null);
  const most = Math.max(...known.map((m) => Math.max(m.down_each_s, m.allowed_each_s)), 60);
  // In hours from two of them on, and in minutes before.
  const unit = most >= 7200 ? 3600 : 60;
  const { ticks, max } = scale([0, most / unit], { from0: true, steps: 3 });
  const marks = ticks.map((v) => numberText(locale, v, 1));
  const gutter = 10 + Math.max(4, ...marks.map((m) => m.length)) * 6.8;
  const plot = Math.max(0, width - gutter);
  const slot = plot / Math.max(1, months.length);
  const tall = height - HEAD - FOOT;
  const y = (s: number) => HEAD + (1 - s / unit / max) * tall;
  const wide = Math.min(40, slot - Math.max(4, slot * 0.34));
  const short = slot < 34;
  const every = slot < 44 ? 2 : 1;
  const from = Math.max(0, months.findIndex((m) => m.month === chosen));
  const name = (m: string) => {
    const [year, n] = m.split("-").map(Number);
    return short ? String(n) : timeWriter(locale, { month: "short" }).format(new Date(year!, n! - 1, 1));
  };
  const said = (m: Month) => {
    if (m.availability == null) return `${monthYear(m.month, locale)}\n${t("reliability.none_known")}`;
    return [
      monthYear(m.month, locale),
      `${t("reliability.availability")}: ${shareText(locale, m.availability)}`,
      `${t("reliability.down_each")}: ${spanText(locale, m.down_each_s)}`,
      `${t("reliability.target", { v: targetText(locale, m.target) })}: ${spanText(locale, m.allowed_each_s)}`,
      `${t("reliability.issues")}: ${m.issues}`,
    ].join("\n");
  };
  // One stop for the keyboard, and the arrows from month to month.
  const keys = (e: KeyboardEvent<HTMLDivElement>) => {
    const by = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!by) return;
    const buttons = [...(row.current?.querySelectorAll("button") ?? [])];
    const at = buttons.indexOf(document.activeElement as HTMLButtonElement) + by;
    if (!months[at]) return;
    e.preventDefault();
    onPick?.(months[at].month);
    buttons[at]?.focus();
  };
  const ink = paper ? "#000" : "var(--ink-2)";
  const faint = paper ? "#444" : "var(--ink-3)";
  return (
    <div ref={box} className="relative" style={{ height }}>
      {plot > 0 && (
        <svg data-drawing width={width} height={height} className="block overflow-visible" aria-hidden="true">
          {ticks.map((v, i) => (
            <g key={v}>
              <line x1={0} x2={plot} y1={Math.round(y(v * unit)) + 0.5} y2={Math.round(y(v * unit)) + 0.5} stroke={paper ? "#999" : v ? "var(--line)" : "var(--line-2)"} strokeDasharray={v ? "1 7" : undefined} />
              <text x={plot + 10} y={y(v * unit) + 4} fill={faint} className="text-[11px] tabular-nums">
                {marks[i]}
              </text>
            </g>
          ))}
          <text x={plot + 10} y={y(max * unit) - 9} fill={faint} className="text-[11px]">
            {t(unit === 3600 ? "dur.h" : "dur.m")}
          </text>
          {months.map((m, i) => {
            const x = Math.round(i * slot + (slot - wide) / 2);
            const w = Math.round(wide);
            const at = Math.round(y(m.down_each_s));
            const line = Math.round(y(m.allowed_each_s)) + 0.5;
            const on = m.month === chosen;
            // On its column, or over the line where the column would have the line go through it.
            const number = at - line > 18 || at < line - 2 ? at : Math.min(at, line);
            return (
              <g key={m.month}>
                {m.availability != null && (
                  <>
                    {/* A month with nothing down has a pixel too: it was watched, and that is what came of it. */}
                    <rect x={x} y={Math.min(at, Math.round(y(0)) - 1)} width={w} height={Math.max(1, Math.round(y(0)) - at)} fill={kept(m) ? "var(--fine)" : "var(--bad-dot)"} />
                    <line x1={i * slot + 1} x2={(i + 1) * slot - 1} y1={line} y2={line} stroke={paper ? "#000" : "var(--ink-2)"} strokeWidth={1} strokeDasharray="4 3" />
                    {(i - from) % every === 0 && (
                      <text x={(i + 0.5) * slot} y={number - 6} textAnchor="middle" fill={ink} className="text-[11px] tabular-nums">
                        {shareText(locale, short ? Math.floor(m.availability * 100 + 1e-6) / 100 : m.availability)!.replace("%", "")}
                      </text>
                    )}
                  </>
                )}
                <text x={(i + 0.5) * slot} y={height - FOOT + 17} textAnchor="middle" fill={on ? (paper ? "#000" : "var(--ink)") : faint} className={`text-xs ${on ? "font-semibold" : ""}`}>
                  {name(m.month)}
                </text>
                {(i === 0 || m.month.endsWith("-01")) && !(i === 0 && short && months[1]?.month.endsWith("-01")) && (
                  <text x={(i + 0.5) * slot} y={height - 3} textAnchor="middle" fill={faint} className="text-[11px]">
                    {m.month.slice(0, 4)}
                  </text>
                )}
                {on && !paper && <rect x={x} y={height - FOOT + 1} width={w} height={2} fill="var(--accent)" />}
              </g>
            );
          })}
        </svg>
      )}
      {onPick && plot > 0 && (
        <div ref={row} role="group" aria-label={t("reliability.months")} className="absolute inset-y-0 left-0 grid" style={{ width: plot, gridTemplateColumns: `repeat(${months.length}, minmax(0, 1fr))` }} onKeyDown={keys}>
          {months.map((m, i) => (
            <button
              key={m.month}
              type="button"
              aria-pressed={m.month === chosen}
              tabIndex={m.month === chosen || (!months.some((x) => x.month === chosen) && i === months.length - 1) ? 0 : -1}
              aria-label={said(m).replaceAll("\n", ", ")}
              title={said(m)}
              onClick={() => onPick(m.month)}
              className="rounded-xs hover:bg-[var(--hover)]"
            />
          ))}
        </div>
      )}
    </div>
  );
}

// MonthNames are what the colours of the columns and the line are.
export function MonthNames({ months, paper }: { months: Month[]; paper?: boolean }) {
  const { t } = useT();
  const known = months.filter((m) => m.availability != null);
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">
      {known.some((m) => kept(m)) && (
        <li className="flex items-center gap-2">
          <Swatch colour="var(--fine)" /> {t("reliability.kept")}
        </li>
      )}
      {known.some((m) => !kept(m)) && (
        <li className="flex items-center gap-2">
          <Swatch colour="var(--bad-dot)" /> {t("reliability.missed")}
        </li>
      )}
      <li className="flex items-center gap-2">
        <svg width="16" height="2" aria-hidden="true">
          <line x1="0" x2="16" y1="1" y2="1" stroke={paper ? "#000" : "var(--ink-2)"} strokeDasharray="4 3" />
        </svg>
        {t("reliability.may_be")}
      </li>
      <li className="text-ink-3">{t("reliability.over_bars")}</li>
    </ul>
  );
}
