// Graphs of readings over time. One line is the ice blue of every measure; a second one beside it
// is grey; where there are many of a kind (the sensors, the disks) all are thin grey lines and the
// one picked is in ice blue. A limit is a dashed line. Every graph of a page shares
// one pointer: the time under it is marked in all of them.
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { formatTime, useT } from "../i18n";
import { band, extent, path, scale, tickText, timeTicks, zoneOffset, type Values } from "../lib/chart";

// Line is one line of a graph, its points the steps of the graph's time.
export type Line = {
  key: string;
  label: string;
  avg: Values;
  min?: Values;
  max?: Values;
  // last is the newest reading itself, where the line's points are averages of many.
  last?: number | null;
  // main is the line the graph is about, side the one beside it, and one of many has no part.
  tone: "main" | "side" | "many";
};
export type Limit = { value: number; label: string; level?: "warning" | "critical" };
export type Frame = { from: number; step: number; count: number };

// useWidth is the width of an element as it is laid out.
function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const read = () => setW(Math.round(el.clientWidth));
    read();
    const ro = new ResizeObserver(read);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

const HEIGHT = 168;
// Under the plot the axis of time, over it half a line of the highest mark's number.
const FOOT = 20;
const HEAD = 8;

const ink = { main: "var(--data)", side: "var(--ink-3)", many: "var(--ink-3)" };

export function Chart({
  title,
  frame,
  lines,
  limits = [],
  format,
  from0,
  binary,
  percent,
  at,
  onAt,
}: {
  title: string;
  frame: Frame;
  lines: Line[];
  limits?: Limit[];
  // format writes a value: with its unit in the box by the pointer, bare on the axis.
  format: (v: number, axis?: boolean) => string;
  from0?: boolean;
  binary?: boolean;
  // percent is a share: the scale is always the whole of it, so a quiet machine looks quiet.
  percent?: boolean;
  // The step under the pointer, shared by the graphs of a page.
  at: number | null;
  onAt: (i: number | null) => void;
}) {
  const ctx = useT();
  const { t, tz, locale } = ctx;
  const [box, width] = useWidth<HTMLDivElement>();
  const [here, setHere] = useState(false);
  const id = useId();
  const { from, step, count } = frame;
  const to = from + step * count;

  const s = useMemo(() => {
    if (percent) return { min: 0, max: 100, ticks: [0, 25, 50, 75, 100] };
    const range = extent(lines.flatMap((l) => (l.tone !== "many" && l.max && l.min ? [l.avg, l.max, l.min] : [l.avg])));
    if (!range) return { min: 0, max: 1, ticks: [] as number[] };
    // A limit is drawn when the readings come near it; far above them it would flatten the line.
    const near = limits.filter((l) => l.value <= range[1] + (range[1] - (from0 ? 0 : range[0])) * 0.6).map((l) => l.value);
    return scale([Math.min(range[0], ...near), Math.max(range[1], ...near)], { from0, binary });
  }, [lines, limits, percent, from0, binary]);

  // The numbers of the scale stand in a column as wide as the longest of them.
  const marks = s.ticks.map((v) => format(v, true));
  const left = Math.max(24, ...marks.map((m) => m.length * 7.4 + 10));
  const plotW = Math.max(0, width - left - 1);
  const plotH = HEIGHT - HEAD - FOOT;
  const x = (i: number) => left + ((i + 0.5) / count) * plotW;
  const y = (v: number) => HEAD + (1 - (v - s.min) / (s.max - s.min)) * plotH;

  const ticks = useMemo(() => timeTicks(from, to, Math.max(2, Math.floor(plotW / 72)), zoneOffset(tz)), [from, to, plotW, tz]);
  const drawn = useMemo(() => {
    if (!plotW) return [];
    // Many first, so that the one the graph is about lies over them.
    const order = { many: 0, side: 1, main: 2 };
    return [...lines]
      .sort((a, b) => order[a.tone] - order[b.tone])
      .map((l) => ({ key: l.key, tone: l.tone, d: path(l.avg, x, y), area: l.tone === "main" && l.min && l.max ? band(l.min, l.max, x, y) : "" }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lines, plotW, s, count]);

  const pick = (clientX: number, el: Element) => {
    const r = el.getBoundingClientRect();
    const i = Math.floor(((clientX - r.left - left) / plotW) * count);
    onAt(i < 0 || i >= count ? null : i);
  };
  const leave = () => (setHere(false), onAt(null));
  const onKeyDown = (e: React.KeyboardEvent) => {
    const by = { ArrowLeft: -1, ArrowRight: 1, PageUp: -12, PageDown: 12 }[e.key];
    if (by) {
      e.preventDefault();
      setHere(true);
      onAt(Math.max(0, Math.min(count - 1, (at ?? count) + by)));
    } else if (e.key === "Escape" && at !== null) {
      e.stopPropagation();
      leave();
    }
  };
  const shown = at !== null && at < count ? at : null;
  const time = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
  // What the box by the pointer lists: the picked lines, then the others from the highest down.
  const rows = useMemo(() => {
    if (shown === null || !here) return [];
    const rank = { main: 0, side: 1, many: 2 };
    return lines
      .map((l) => ({ l, v: l.avg[shown] ?? null }))
      .filter((r) => r.v !== null)
      .sort((a, b) => rank[a.l.tone] - rank[b.l.tone] || b.v! - a.v!);
  }, [lines, shown, here]);
  const MOST = 9;

  return (
    <div ref={box} className="relative">
      <svg
        data-drawing
        role="img"
        aria-labelledby={id}
        tabIndex={0}
        width={width || "100%"}
        height={HEIGHT}
        className="block touch-pan-y outline-offset-4"
        onPointerMove={(e) => (setHere(true), pick(e.clientX, e.currentTarget))}
        onPointerDown={(e) => (setHere(true), pick(e.clientX, e.currentTarget))}
        onPointerLeave={leave}
        onKeyDown={onKeyDown}
        onBlur={leave}
      >
        <title id={id}>{t("trends.read", { title, from: time(from), to: time(to) })}</title>
        {plotW > 0 && (
          <>
            {s.ticks.map((v, i) => (
              <g key={v}>
                <line x1={left} x2={width} y1={Math.round(y(v)) + 0.5} y2={Math.round(y(v)) + 0.5} stroke={i === 0 ? "var(--line-2)" : "var(--line-soft)"} />
                <text x={left - 8} y={y(v) + 4} textAnchor="end" className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                  {marks[i]}
                </text>
              </g>
            ))}
            {ticks.map((ms) => {
              const px = left + ((ms - from) / (to - from)) * plotW;
              // Near an edge the words stand a little aside of their mark: left out, a narrow graph
              // had one time on its axis, which says nothing of how long it is.
              const at = Math.min(width - 17, Math.max(left + 14, px));
              return (
                <g key={ms}>
                  <line x1={Math.round(px) + 0.5} x2={Math.round(px) + 0.5} y1={HEAD + plotH} y2={HEAD + plotH + 4} stroke="var(--line-2)" />
                  <text x={at} y={HEIGHT - 2} textAnchor="middle" className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                    {tickText(ms, to - from, locale, tz)}
                  </text>
                </g>
              );
            })}
            {drawn.map((l) => (
              <g key={l.key}>
                {l.area && <path d={l.area} fill="var(--data)" opacity={0.16} />}
                <path
                  d={l.d}
                  fill="none"
                  stroke={ink[l.tone]}
                  strokeWidth={l.tone === "main" ? 2 : l.tone === "side" ? 1.5 : 1}
                  opacity={l.tone === "many" ? 0.42 : 1}
                  strokeLinejoin="round"
                />
              </g>
            ))}
            {limits
              .filter((l) => l.value >= s.min && l.value <= s.max)
              .map((l) => {
                const py = Math.round(y(l.value)) + 0.5;
                // Unnamed in the plot: beside a line that runs near it the name was unreadable. It
                // is in the head, with the same dashes (LimitNames).
                return <line key={l.label} x1={left} x2={width} y1={py} y2={py} stroke={dash(l)} strokeWidth={1.5} strokeDasharray="5 4" />;
              })}
            {shown !== null && (
              <>
                <line x1={x(shown)} x2={x(shown)} y1={HEAD} y2={HEAD + plotH} stroke="var(--ink-2)" strokeWidth={1} />
                {lines
                  .filter((l) => l.tone !== "many" && l.avg[shown] != null)
                  .map((l) => (
                    <circle key={l.key} cx={x(shown)} cy={y(l.avg[shown]!)} r={4} fill={ink[l.tone]} stroke="var(--panel)" strokeWidth={2} />
                  ))}
              </>
            )}
          </>
        )}
      </svg>
      {shown !== null && here && rows.length > 0 && (
        // Beside the pointer, on the side with more room, so that it never covers what is read.
        <div
          className="panel absolute z-10 w-max max-w-[260px] px-3 py-2 text-xs"
          style={{ top: HEAD, ...(x(shown) < left + plotW / 2 ? { left: x(shown) + 12 } : { right: width - x(shown) + 12 }), pointerEvents: "none" }}
        >
          <div className="mb-1 text-ink-3 tabular-nums">{time(from + shown * step)}</div>
          {rows.slice(0, MOST).map(({ l, v }) => (
            <div key={l.key} className="flex items-center gap-2">
              <Swatch tone={l.tone} />
              <span className="font-medium tabular-nums">{format(v!)}</span>
              <span className="truncate text-ink-2">{l.label}</span>
            </div>
          ))}
          {rows.length > MOST && <div className="text-ink-3">{t("detail.more", { n: rows.length - MOST })}</div>}
        </div>
      )}
    </div>
  );
}

// Swatch is a short piece of a line, beside its name.
export function Swatch({ tone }: { tone: Line["tone"] }) {
  return <span aria-hidden="true" className="h-0.5 w-3 flex-none" style={{ background: ink[tone], opacity: tone === "many" ? 0.6 : 1 }} />;
}

const dash = (l: Limit) => (l.level === "critical" ? "var(--bad-dot)" : l.level === "warning" ? "var(--warn-dot)" : "var(--ink-3)");

// LimitNames are the names of a graph's limits with a piece of their dashes.
export function LimitNames({ limits }: { limits: Limit[] }) {
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-3">
      {limits.map((l) => (
        <li key={l.label} className="flex items-center gap-2">
          <svg aria-hidden="true" width={14} height={2} className="flex-none">
            <line x1={0} x2={14} y1={1} y2={1} stroke={dash(l)} strokeWidth={2} strokeDasharray="4 2" />
          </svg>
          {l.label}
        </li>
      ))}
    </ul>
  );
}

// Spark is a line the size of a word: how a number came to be what it is. It has no scale of its
// own in words; the graphs do.
export function Spark({ values, min, max, height = 32 }: { values: Values; min?: number; max?: number; height?: number }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const d = useMemo(() => {
    const range = extent([values]);
    if (!range || !width) return null;
    let lo = min ?? range[0];
    let hi = max ?? range[1];
    // A number that hardly moves is a flat line in the middle, not a mountain range.
    if (hi - lo < Math.abs(hi) * 0.04) [lo, hi] = [lo - Math.abs(hi) * 0.1 - 0.01, hi + Math.abs(hi) * 0.1 + 0.01];
    const x = (i: number) => 1 + (i / Math.max(1, values.length - 1)) * (width - 2);
    const y = (v: number) => 2 + (1 - (Math.min(hi, Math.max(lo, v)) - lo) / (hi - lo)) * (height - 4);
    const line = path(values, x, y);
    const all = values.map((v) => (v === null ? null : lo));
    return { line, area: band(all, values, x, y) };
  }, [values, width, min, max, height]);
  return (
    <div ref={box} aria-hidden="true" style={{ height }}>
      {d && (
        <svg data-drawing width={width} height={height} className="block">
          <path d={d.area} fill="var(--data)" opacity={0.13} />
          <path d={d.line} fill="none" stroke="var(--data)" strokeWidth={1.5} strokeLinejoin="round" />
        </svg>
      )}
    </div>
  );
}

// Legend names the lines of a graph of two, each with what it says where the pointer is, or now.
export function Legend({ lines, at, format }: { lines: Line[]; at: number | null; format: (v: number) => string }) {
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1">
      {lines.map((l) => {
        let v = at !== null ? l.avg[at] : l.last;
        if (at === null) for (let i = l.avg.length - 1; i >= 0 && v == null; i--) v = l.avg[i] ?? null;
        return (
          <li key={l.key} className="flex items-center gap-2">
            {lines.length > 1 && <Swatch tone={l.tone} />}
            <span className="text-ink-3">{l.label}</span>
            <span className="font-medium whitespace-nowrap tabular-nums">{v == null ? "-" : format(v)}</span>
          </li>
        );
      })}
    </ul>
  );
}

// usePointer is the step under the pointer, which the graphs of a page share: null while nobody
// reads one. reset is what the steps hang on.
export function usePointer(reset: ReactNode): [number | null, (i: number | null) => void] {
  const [at, setAt] = useState<number | null>(null);
  // Another range has other steps: the one marked is not the same time any more.
  useEffect(() => setAt(null), [reset]);
  return [at, setAt];
}
