// How many of something there were in each step of time: the issues that began, the errors of a port.
// Columns as an amount for each step has, but of whole things: the scale is of whole numbers, a step
// with none is empty, and what they are of stands on each other, the worst at the foot where its height
// can be read.
import { useMemo } from "react";
import { formatTime, useT } from "../i18n";
import { ASIDE, FOOT, ROOMY, Swatch, Sweep, TimeAxis, useSweep, useWidth, type Frame } from "./Chart";

export type Part = { key: string; label: string; values: readonly (number | null)[]; colour: string };

const HEAD = 16;

// wholeTicks are the marks of a scale of whole things: three steps at most, and never half of one.
export function wholeTicks(most: number): number[] {
  const need = Math.max(1, most) / 3;
  const p = 10 ** Math.floor(Math.log10(Math.max(1, need)));
  const step = Math.max(1, ([1, 2, 5, 10].find((m) => m * p >= need) ?? 10) * p);
  return Array.from({ length: Math.ceil(Math.max(1, most) / step) + 1 }, (_, i) => i * step);
}

export function Counts({ title, frame, parts, height = 176, at, onAt, onSpan, onBack, onStep }: {
  title: string;
  frame: Frame;
  parts: Part[];
  height?: number;
  at: number | null;
  onAt: (i: number | null) => void;
  onSpan?: (from: number, to: number) => void;
  onBack?: () => void;
  // onStep is given the step whose column was pressed.
  onStep?: (from: number, to: number) => void;
}) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [box, width] = useWidth<HTMLDivElement>();
  const { from, step, count } = frame;
  const gutter = width < ROOMY ? 34 : ASIDE;
  const plotW = Math.max(0, width - gutter);
  const slot = plotW / count;
  const plotH = height - HEAD - FOOT;
  const sums = useMemo(() => Array.from({ length: count }, (_, i) => parts.reduce((a, p) => a + (p.values[i] ?? 0), 0)), [parts, count]);
  const most = Math.max(0, ...sums);
  const ticks = wholeTicks(most);
  const top = ticks[ticks.length - 1]!;
  const y = (v: number) => HEAD + (1 - v / top) * plotH;
  const highest = most > 0 ? sums.indexOf(most) : -1;
  const shown = at !== null && at < count ? at : null;
  const { sweep, handlers } = useSweep({ frame, slot, at, onAt, onSpan, onBack, onTap: onStep && ((i) => sums[i]! > 0 && onStep(from + i * step, from + (i + 1) * step)) });
  const gap = slot >= 12 ? 3 : slot >= 5 ? 2 : slot >= 3 ? 1 : 0;
  const time = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
  const write = (n: number) => n.toLocaleString(locale === "ko" ? "ko-KR" : "en-US");
  return (
    <div ref={box}>
      <svg
        data-drawing
        role="img"
        aria-label={t("trends.read", { title, from: time(from), to: time(from + step * count) })}
        tabIndex={0}
        width={width || "100%"}
        height={height}
        className={`block touch-pan-y overflow-visible outline-offset-4 select-none ${onStep && shown !== null && sums[shown]! > 0 ? "cursor-pointer" : onSpan ? "cursor-crosshair" : ""}`}
        {...handlers}
      >
        {plotW > 0 && (
          <>
            {ticks.map((v) => (
              <g key={v}>
                <line x1={0} x2={plotW} y1={Math.round(y(v)) + 0.5} y2={Math.round(y(v)) + 0.5} stroke={v ? "var(--line)" : "var(--line-2)"} strokeDasharray={v ? "1 7" : undefined} />
                <text x={plotW + 10} y={y(v) + 4} className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                  {write(v)}
                </text>
              </g>
            ))}
            <TimeAxis frame={frame} width={plotW} y={height - FOOT} at={shown} sweep={sweep} />
            <g className="in-wipe">
              {sums.map((n, i) => {
                if (!n) return null;
                let under = 0;
                return (
                  <g key={i} opacity={shown === null || shown === i ? 1 : 0.5}>
                    {parts.map((p) => {
                      const v = p.values[i] ?? 0;
                      if (!v) return null;
                      const [a, b] = [y(under), y(under + v)];
                      // One of a thousand is a line and not nothing, and between two parts the page shows.
                      const cut = under > 0 && a - b > 3 ? 1 : 0;
                      under += v;
                      return <rect key={p.key} x={i * slot + gap / 2} y={Math.min(b, a - 1.5)} width={Math.max(1, slot - gap)} height={Math.max(1.5, a - b) - cut} style={{ fill: p.colour }} />;
                    })}
                  </g>
                );
              })}
            </g>
            {highest >= 0 && shown === null && (
              <text x={Math.max(14, Math.min(plotW - 14, (highest + 0.5) * slot))} y={y(most) - 5} textAnchor="middle" className="fill-[var(--ink-2)] text-[11px] tabular-nums">
                {write(most)}
              </text>
            )}
            {shown !== null && <line x1={(shown + 0.5) * slot} x2={(shown + 0.5) * slot} y1={HEAD - 6} y2={height - FOOT} stroke="var(--ink-2)" />}
            <Sweep sweep={sweep} slot={slot} top={HEAD - 6} height={plotH + 6} />
          </>
        )}
      </svg>
    </div>
  );
}

// Names is what the columns are of, with how many there were at the pointer, or in all.
function Names({ parts, at, format }: { parts: Part[]; at: number | null; format: (v: number) => string }) {
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1">
      {parts.map((p) => (
        <li key={p.key} className="flex items-center gap-2">
          <Swatch colour={p.colour} />
          <span className="text-ink-3">{p.label}</span>
          <span className="font-medium tabular-nums">{format(at !== null ? (p.values[at] ?? 0) : p.values.reduce<number>((a, v) => a + (v ?? 0), 0))}</span>
        </li>
      ))}
    </ul>
  );
}
Counts.Names = Names;
