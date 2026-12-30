// The energy of twelve months, or of as many as were asked for: a column for each, of what went to the IT equipment and,
// on it, of what did not. One axis, of energy; the PUE of a month is a number over its column.
import { useRef, type KeyboardEvent } from "react";
import { Swatch, useWidth } from "../../components/Chart";
import { monthYear } from "../../components/WarrantyMonths";
import { useT } from "../../i18n";
import { scale } from "../../lib/chart";
import { numberText } from "../../lib/facts";
import { timeWriter } from "../../lib/writers";
import { anyKnown, kwhText, partsOf, pueText, readShare, type Month } from "./words";

// Gold is power, and the part of it that reached the equipment. The rest of what the facility took is steel beside it, and a
// month of which only the total is known an outline: three that are told apart without their colours, too.
export const FILL = { it: "var(--watt)", other: "var(--energy-other)", unsplit: "var(--watt-lo)" };

// Over the plot is room for the PUE, and under it for the names of the months and their years.
const HEAD = 20;
const FOOT = 38;

export function Bars({ months, chosen, onPick, height, paper }: { months: Month[]; chosen: string; onPick?: (month: string) => void; height: number; paper?: boolean }) {
  const { t, locale } = useT();
  const [box, measured] = useWidth<HTMLDivElement>();
  const row = useRef<HTMLDivElement>(null);
  // On paper the width is that of the sheet's text, whatever window it is printed from.
  const width = paper ? 680 : measured;
  const most = Math.max(...months.map((m) => m.total_kwh), 1);
  // In megawatt-hours where a year of kilowatt-hours has seven figures and more.
  const mega = most >= 1_000_000;
  const { ticks, max } = scale([0, most], { from0: true, steps: 3 });
  // As wide as its longest number.
  const marks = ticks.map((v) => numberText(locale, mega ? v / 1000 : v, 1));
  const gutter = 10 + Math.max(3, ...marks.map((m) => m.length)) * 6.8;
  const plot = Math.max(0, width - gutter);
  const slot = plot / months.length;
  const tall = height - HEAD - FOOT;
  const y = (v: number) => HEAD + (1 - v / max) * tall;
  const wide = Math.min(44, slot - Math.max(4, slot * 0.3));
  const short = slot < 34;
  // On a phone the PUE of two months side by side would touch: every other one has it there, with the chosen one among them.
  const every = slot < 30 ? 2 : 1;
  const from = Math.max(0, months.findIndex((m) => m.month === chosen));
  const name = (m: string) => {
    const [year, n] = m.split("-").map(Number);
    return short ? String(n) : timeWriter(locale, { month: "short" }).format(new Date(year!, n! - 1, 1));
  };
  const said = (m: Month) => {
    const p = partsOf(m);
    const share = readShare(m);
    const lines = [monthYear(m.month, locale)];
    if (!anyKnown(m)) return `${lines[0]}\n-`;
    if (m.pue != null) lines.push(t("energy.total.pue", { pue: pueText(locale, m.pue) }));
    for (const k of ["it", "other", "unsplit"] as const) if (p[k] > 0) lines.push(`${t(k === "unsplit" ? "energy.facility" : `energy.${k}`)}: ${kwhText(locale, p[k])} kWh`);
    if (share !== null && m.hours > 0) lines.push(t("energy.read", { pct: share }));
    return lines.join("\n");
  };
  // One stop for the keyboard, and the arrows from month to month.
  const keys = (e: KeyboardEvent<HTMLDivElement>) => {
    const by = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    const at = months.findIndex((m) => m.month === chosen) + (by ?? 0);
    if (!by || !months[at]) return;
    e.preventDefault();
    onPick?.(months[at].month);
    row.current?.querySelectorAll("button")[at]?.focus();
  };
  const ink = paper ? "#000" : "var(--ink-2)";
  const faint = paper ? "#444" : "var(--ink-3)";
  return (
    <div ref={box} className="relative" style={{ height }}>
      {plot > 0 && (
        <svg data-drawing width={width} height={height} className="block overflow-visible" aria-hidden="true">
          {ticks.map((v, i) => (
            <g key={v}>
              <line x1={0} x2={plot} y1={Math.round(y(v)) + 0.5} y2={Math.round(y(v)) + 0.5} stroke={paper ? "#999" : v ? "var(--line)" : "var(--line-2)"} strokeDasharray={v ? "1 7" : undefined} />
              <text x={plot + 10} y={y(v) + 4} fill={faint} className="text-[11px] tabular-nums">
                {marks[i]}
              </text>
            </g>
          ))}
          {/* What the numbers of the scale are of, over the uppermost of them. */}
          <text x={plot + 10} y={y(max) - 9} fill={faint} className="text-[11px]">
            {mega ? "MWh" : "kWh"}
          </text>
          {months.map((m, i) => {
            const p = partsOf(m);
            const x = Math.round(i * slot + (slot - wide) / 2);
            const w = Math.round(wide);
            let under = 0;
            return (
              <g key={m.month}>
                {(["it", "other", "unsplit"] as const).map((k) => {
                  if (!(p[k] > 0)) return null;
                  const a = Math.round(y(under));
                  under += p[k];
                  // Two pixels of the page between two parts, and never less than one of a part.
                  const h = Math.max(1, a - Math.round(y(under)) - (under > p[k] ? 2 : 0));
                  const top = Math.round(y(under));
                  return k === "unsplit" ? (
                    <rect key={k} x={x + 0.5} y={top + 0.5} width={w - 1} height={Math.max(1, h - 1)} fill={FILL.unsplit} stroke="var(--watt)" />
                  ) : (
                    <rect key={k} x={x} y={top} width={w} height={h} fill={FILL[k]} />
                  );
                })}
                {m.pue != null && (i - from) % every === 0 && (
                  <text x={(i + 0.5) * slot} y={y(m.total_kwh) - 6} textAnchor="middle" fill={ink} className="text-[11px] tabular-nums">
                    {pueText(locale, m.pue)}
                  </text>
                )}
                <text x={(i + 0.5) * slot} y={height - FOOT + 17} textAnchor="middle" fill={m.month === chosen ? (paper ? "#000" : "var(--ink)") : faint} className={`text-xs ${m.month === chosen ? "font-semibold" : ""}`}>
                  {name(m.month)}
                </text>
                {(i === 0 || m.month.endsWith("-01")) && !(i === 0 && short && months[1]?.month.endsWith("-01")) && (
                  <text x={(i + 0.5) * slot} y={height - 3} textAnchor="middle" fill={faint} className="text-[11px]">
                    {m.month.slice(0, 4)}
                  </text>
                )}
                {m.month === chosen && !paper && <rect x={x} y={height - FOOT + 1} width={w} height={2} fill="var(--accent)" />}
              </g>
            );
          })}
        </svg>
      )}
      {onPick && plot > 0 && (
        <div ref={row} role="radiogroup" aria-label={t("energy.chart")} className="absolute inset-y-0 left-0 grid" style={{ width: plot, gridTemplateColumns: `repeat(${months.length}, minmax(0, 1fr))` }} onKeyDown={keys}>
          {months.map((m) => (
            <button
              key={m.month}
              type="button"
              role="radio"
              aria-checked={m.month === chosen}
              tabIndex={m.month === chosen || (!months.some((x) => x.month === chosen) && m === months[0]) ? 0 : -1}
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

// BarNames are what the parts of the columns are. Only those that are there: of a year of bills alone there is but one.
export function BarNames({ months }: { months: Month[] }) {
  const { t } = useT();
  const has = { it: false, other: false, unsplit: false };
  for (const m of months) {
    const p = partsOf(m);
    for (const k of ["it", "other", "unsplit"] as const) has[k] ||= p[k] > 0;
  }
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1">
      {(["it", "other", "unsplit"] as const).map(
        (k) =>
          has[k] && (
            <li key={k} className="flex items-center gap-2 text-ink-2">
              {k === "unsplit" ? <span aria-hidden="true" className="h-2.5 w-1.5 flex-none border border-[var(--watt)] bg-[var(--watt-lo)]" /> : <Swatch colour={FILL[k]} />}
              {t(`energy.${k}`)}
            </li>
          ),
      )}
      {months.some((m) => m.pue != null) && <li className="text-ink-3">{t("energy.over_bars")}</li>}
    </ul>
  );
}
