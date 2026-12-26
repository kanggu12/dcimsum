// What both pages of monitoring are made of: a tile with a figure and how all machines are spread over it, and the
// line of those that do not answer.
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { Ago } from "../../components/Ago";
import { useWidth } from "../../components/Chart";
import { Figure } from "../../components/Mini";
import { useT } from "../../i18n";
import { numberText } from "../../lib/facts";
import type { Shade } from "../../lib/hues";
import type { Spread } from "../../lib/spread";

// Columns is how many machines there are in each step of a measure, each column in the shade of what it stands for, with
// the limits marked and the two ends of the scale under it.
export function Columns({ spread: s, shade, limits = [], text, height = 64, label }: { spread: Spread; shade: (v: number) => Shade; limits?: { value: number; level: "warning" | "critical" }[]; text: (v: number) => string; height?: number; label: string }) {
  const { t } = useT();
  const [box, width] = useWidth<HTMLDivElement>();
  const most = Math.max(1, ...s.counts);
  const w = width / s.counts.length;
  const x = (v: number) => ((v - s.from) / (s.to - s.from)) * width;
  return (
    <div ref={box} role="img" aria-label={t("monitor.spread", { what: label, n: s.n })}>
      <svg data-drawing width={width || "100%"} height={height} className="in-wipe block overflow-visible">
        {width > 0 && (
          <>
            {s.counts.map((n, i) => {
              const from = s.from + i * s.step;
              // One machine of a thousand is a mark and not nothing.
              const h = n ? Math.max(3, (n / most) * (height - 2)) : 0;
              return (
                <g key={i}>
                  <title>{t("monitor.spread.step", { from: text(from), to: text(from + s.step), n })}</title>
                  <rect x={i * w} width={w} height={height} fill="transparent" />
                  <rect x={i * w} y={height - 1} width={Math.max(1, w - 2)} height={1} style={{ fill: "var(--track)" }} />
                  {n > 0 && <rect x={i * w} y={height - h} width={Math.max(1, w - 2)} height={h} style={{ fill: shade(from + s.step / 2).css }} />}
                </g>
              );
            })}
            {limits
              .filter((l) => l.value > s.from && l.value < s.to)
              .map((l) => (
                <line key={l.value} x1={Math.round(x(l.value)) - 1} x2={Math.round(x(l.value)) - 1} y1={0} y2={height} strokeWidth={1.5} style={{ stroke: l.level === "critical" ? "var(--bad-dot)" : "var(--warn-dot)" }} />
              ))}
          </>
        )}
      </svg>
      <div className="mt-1.5 flex justify-between text-[11px] leading-4 text-ink-3 tabular-nums">
        <span>{text(s.from)}</span>
        <span>{text(s.to)}</span>
      </div>
    </div>
  );
}

// Median is the figure of the machine in the middle, and says that it is that.
export function Median({ value, unit, digits }: { value: number; unit: string; digits?: number }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-baseline gap-2">
      <Figure value={value} unit={unit} digits={digits} />
      <span className="text-ink-3">{t("monitor.median")}</span>
    </span>
  );
}

// Tile is one cell of the ruled row at the top: what it is of, its figure, a word beside it, and its picture at the foot.
// With onPick it is one of several to choose from, and says whether it is the one.
export function Tile({ label, figure, more, picture, picked, onPick, span }: { label: string; figure: ReactNode; more?: ReactNode; picture: ReactNode; picked?: boolean; onPick?: () => void; span: string }) {
  const inside = (
    <>
      <span className={`flex items-center gap-2 ${picked ? "font-medium text-ink" : "text-ink-3"}`}>
        <span className="flex-none whitespace-nowrap">{label}</span>
        {more && <span className="ml-auto min-w-0 truncate font-normal text-ink-3 max-sm:hidden">{more}</span>}
      </span>
      <span className="mt-0.5 mb-3 block">
        {figure}
        {/* Two of these stand side by side on a phone. */}
        {more && <span className="block truncate text-ink-3 sm:hidden">{more}</span>}
      </span>
      <span className="mt-auto block w-full">{picture}</span>
      {onPick && <span data-drawing aria-hidden="true" className={`absolute inset-x-0 bottom-0 h-0.5 transition-colors duration-150 ${picked ? "bg-[var(--accent)]" : "bg-transparent"}`} />}
    </>
  );
  const box = "relative flex h-full w-full flex-col px-4 pt-3.5 pb-3.5 text-left sm:px-5";
  return (
    <li className={`border-r border-b border-line-soft ${span}`}>
      {onPick ? (
        <button type="button" role="radio" aria-checked={picked} onClick={onPick} className={`${box} hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]`}>
          {inside}
        </button>
      ) : (
        <div className={box}>{inside}</div>
      )}
    </li>
  );
}

// Silent are the machines whose one side does not answer: they are in no drawing over them, and are named here.
export function Silent({ items, tab, title }: { items: { id: number; name: string; seen_at?: string | null }[]; tab: string; title: string }) {
  const ctx = useT();
  const [whole, setWhole] = useState(false);
  if (!items.length) return null;
  return (
    <p className="flex flex-wrap items-baseline gap-x-4 gap-y-1 border-t border-line-soft px-4 py-3 sm:px-5">
      <span className="text-ink-3">{title}</span>
      {(whole ? items : items.slice(0, 12)).map((i) => (
        <Link key={i.id} to={`/devices/${i.id}${tab}`} className="hover:underline">
          {i.name}
          {i.seen_at && <span className="ml-1.5 text-ink-3"><Ago at={i.seen_at} /></span>}
        </Link>
      ))}
      {!whole && items.length > 12 && (
        <button type="button" onClick={() => setWhole(true)} className="text-ink-3 hover:underline">
          {ctx.t("monitor.more", { n: numberText(ctx.locale, items.length - 12) })}
        </button>
      )}
    </p>
  );
}
