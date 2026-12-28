// Graphs of readings over time. What kind of graph a measure has follows from what it is:
//   area     a share of a whole, or an amount that flows: ruled under its line, from zero
//   columns  an amount for each step of time, such as the average power of each hour
//   line     a number that stands on no zero, such as a temperature, in the colours of heat
//   mirror   two ways of one thing, such as in and out: one up, the other down from one zero
//   pair     two that belong together and are read by how far apart they are, such as the air a
//            cooling unit gives and the air it takes back: two lines and what is between them
//   pile     parts that add up to something
// Many of a kind at once (eight GPUs, twenty sensors) are no lines at all but strips (Strip.tsx).
// The numbers of the scale stand at the right, where the newest reading is, which has its value
// there on a tab. Every graph of a page shares one pointer: the time under it is marked in all of
// them, and what comes after it steps back. A limit is a dashed line.
//
// A stretch dragged out with the mouse, or with Shift and the arrow keys, is what the page shows then;
// a double click goes back (useSweep). The same hours of the day or the week before lie behind a graph
// as a thin grey line (Before), in steps of their own, as what is long ago is kept by the hour. An
// issue is a rail over the plot from when it began to when it was over (Mark).
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { formatTime, useT } from "../i18n";
import { between, extent, piled, scale, smooth, tickText, timeTicks, zoneOffset, type Values } from "../lib/chart";
import { heatStops, restOf, type Hue, type Warmth } from "../lib/hues";
import { calm } from "../lib/motion";
import { wallOf } from "../lib/quiet";
import { useSlide } from "../lib/slide";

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
// Limit is where something ends. One that a value fills up to is always in the picture (always): how far
// a PDU is from what it can give is what its graph is looked at for.
export type Limit = { value: number; label: string; level?: "warning" | "critical"; always?: boolean };
export type Frame = { from: number; step: number; count: number };
export type Form = "area" | "columns" | "line" | "mirror" | "pair" | "pile";
// Before is what the graph's line, and the one beside it, were a day or a week before. Its frame is
// that of its readings, moved to the time they are held against.
export type Before = { frame: Frame; main: Values; side?: Values; label: string };
// Mark is something that went on for a time, such as an issue: to is null while it does.
export type Mark = { key: string; from: number; to: number | null; label: string; level?: string };
// Band is some steps of a graph in which something was so, such as a UPS on its battery.
export type Band = { from: number; to: number };

// beforeAt is what a line was that long before a time.
export function beforeAt(f: Frame, v: Values | undefined, at: number): number | null {
  return v?.[Math.floor((at - f.from) / f.step)] ?? null;
}

// bandsOf are the runs of steps in which a line is so.
export function bandsOf(v: Values, is: (v: number) => boolean): Band[] {
  const out: Band[] = [];
  for (let i = 0; i < v.length; i++) {
    if (v[i] == null || !is(v[i]!)) continue;
    const last = out[out.length - 1];
    if (last && last.to === i) last.to = i + 1;
    else out.push({ from: i, to: i + 1 });
  }
  return out;
}

// How far out of sight something still counts as in it: a turn of the wheel.
const REACH = 160;
// useWidth is the width of an element as it is laid out. While a window is dragged what is in sight follows it at every
// frame; what is far out of sight is drawn anew once, when the window has come to rest.
export function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    // One that has none for a moment, as in a window made small, keeps the width it had: a graph drawn
    // anew for it came in once more.
    const read = () => setW((w) => Math.round(el.clientWidth) || w);
    read();
    let rest = 0;
    const ro = new ResizeObserver(() => {
      window.clearTimeout(rest);
      const { top, bottom } = el.getBoundingClientRect();
      if (bottom > -REACH && top < window.innerHeight + REACH) read();
      else rest = window.setTimeout(read, 120);
    });
    ro.observe(el);
    return () => (window.clearTimeout(rest), ro.disconnect());
  }, []);
  return [ref, w];
}

// Under the plot the axis of time, over it room for the number of the highest column. The axis is as
// high as its words down to the line they stand on, so that a pane has the same room under them as over
// its name; what reaches further down, as the tab at the pointer, is drawn past it.
export const FOOT = 18;
export const HEAD = 16;

// ASIDE is how wide the numbers beside a plot are, the scale of a graph as the values of strips:
// one width for all, so that the plots of a page end at one line and their times stand under each
// other. A longer number takes more, and on a phone a graph gives away no more than it has to.
export const ASIDE = 56;
export const ROOMY = 400;

// The colour of a part of a graph: the line it is about in the colour of its nature; what stands
// beside it in grey, but for the second way of two, which has a colour of its own.
const paintOf = (hue: Hue, form: Form, tone: Line["tone"]) =>
  form === "mirror" || form === "pair" ? (tone === "main" ? "var(--into)" : "var(--outof)") : tone === "main" ? (hue === "heat" ? "var(--ink)" : `var(--${hue})`) : "var(--ink-3)";

const none: Limit[] = [];
const noMarks: Mark[] = [];

// useSame is what was first given for as long as what comes is the same.
function useSame<T>(v: T, same: (a: T, b: T) => boolean): T {
  const kept = useRef(v);
  if (kept.current !== v && !same(kept.current, v)) kept.current = v;
  return kept.current;
}

// plotScale is from where to where a graph runs, and its marks.
export function plotScale({ lines, limits = none, percent, from0, binary, form = "area", before, peak }: { lines: Line[]; limits?: Limit[]; percent?: boolean; from0?: boolean; binary?: boolean; form?: Form; before?: Before; peak?: Values }): { min: number; max: number; ticks: number[] } {
  const main = lines.find((l) => l.tone === "main") ?? lines[0];
  const side = lines.find((l) => l.tone === "side");
  const pile = form === "pile" ? piled(lines.map((l) => l.avg)) : null;
  if (percent) return { min: 0, max: 100, ticks: [0, 25, 50, 75, 100] };
  if (form === "mirror") {
    // Each way has the room it needs, on one scale: a port that mostly sends is mostly under
    // the zero.
    let up = extent([main?.max ?? main?.avg ?? [], before?.main ?? []])?.[1] ?? 0;
    let down = extent([side?.max ?? side?.avg ?? [], before?.side ?? []])?.[1] ?? 0;
    // The speed of a port is drawn once a way comes near it.
    for (const l of limits) {
      if (l.value <= up * 1.6) up = Math.max(up, l.value);
      if (l.value <= down * 1.6) down = Math.max(down, l.value);
    }
    const whole = scale([0, Math.max(up, down, 1e-9)], { from0: true, binary, steps: 2 });
    const each = whole.ticks[1]! - whole.ticks[0]!;
    const hi = Math.max(1, Math.ceil(up / each - 1e-9));
    const lo = Math.max(1, Math.ceil(down / each - 1e-9));
    return { min: -lo * each, max: hi * each, ticks: Array.from({ length: hi + lo + 1 }, (_, i) => (i - lo) * each) };
  }
  const range = extent([...(pile ? pile.map((p) => p.high) : lines.flatMap((l) => (l.tone !== "many" && l.max && l.min && form !== "columns" ? [l.avg, l.max, l.min] : [l.avg]))), before?.main ?? [], (form === "pair" && before?.side) || [], peak ?? []]);
  if (!range) return { min: 0, max: 1, ticks: [] as number[] };
  // A limit is drawn when the readings come near it; far above them it would flatten the line.
  const near = limits.filter((l) => l.always || l.value <= range[1] + (range[1] - (from0 ? 0 : range[0])) * 0.6).map((l) => l.value);
  return scale([Math.min(range[0], ...near), Math.max(range[1], ...near)], { from0: from0 || (form !== "line" && form !== "pair"), binary });
}

// useSweep is what the pointer and the keys do over steps of time, in a graph as in strips: the step
// under the pointer is read, and a stretch that is dragged out is given to onSpan. A finger only reads:
// dragged sideways it goes along the line, as it did before there was anything to drag out, and the
// buttons over the graphs zoom for it. onTap is a press that was no drag.
export function useSweep({ frame, slot, at, onAt, onSpan, onBack, onTap, onHere }: {
  frame: Frame;
  slot: number;
  at: number | null;
  onAt: (i: number | null) => void;
  onSpan?: (from: number, to: number) => void;
  onBack?: () => void;
  onTap?: (i: number, y: number) => void;
  onHere?: (on: boolean) => void;
}) {
  const { from, step, count } = frame;
  const [sweep, setSweep] = useState<[number, number] | null>(null);
  // to is how far a sweep has come, which a release needs before it is drawn.
  const begun = useRef<{ x: number; i: number; to?: number } | null>(null);
  const place = (clientX: number, el: Element) => Math.floor((clientX - el.getBoundingClientRect().left) / slot);
  const inside = (i: number) => Math.max(0, Math.min(count - 1, i));
  const read = (i: number) => (onHere?.(true), onAt(i < 0 || i >= count ? null : i));
  const leave = () => {
    if (begun.current) return;
    onHere?.(false);
    onAt(null);
  };
  const give = ([a, b]: [number, number]) => {
    setSweep(null);
    onSpan?.(from + Math.min(a, b) * step, from + (Math.max(a, b) + 1) * step);
  };
  return {
    sweep,
    leave,
    handlers: {
      onPointerDown: (e: React.PointerEvent) => {
        const i = place(e.clientX, e.currentTarget);
        read(i);
        if (e.pointerType === "mouse" && e.button === 0 && (onSpan || onTap)) begun.current = { x: e.clientX, i: inside(i) };
      },
      onPointerMove: (e: React.PointerEvent) => {
        const i = place(e.clientX, e.currentTarget);
        const b = begun.current;
        if (!b || !onSpan || (b.to === undefined && Math.abs(e.clientX - b.x) < 6)) return b ? undefined : read(i);
        // Held on to once it is a drag, so that it goes on past the edge of the plot. Taken at the
        // press, it kept a link under the pointer from being one.
        if (b.to === undefined) e.currentTarget.setPointerCapture(e.pointerId);
        b.to = inside(i);
        setSweep([b.i, b.to]);
        read(inside(i));
      },
      onPointerUp: (e: React.PointerEvent) => {
        const b = begun.current;
        begun.current = null;
        if (b?.to !== undefined) give([b.i, inside(place(e.clientX, e.currentTarget))]);
        else if (sweep) give(sweep);
        else if (b && onTap) onTap(b.i, e.clientY - e.currentTarget.getBoundingClientRect().top);
      },
      onPointerCancel: () => ((begun.current = null), setSweep(null)),
      onPointerLeave: leave,
      onDoubleClick: onBack,
      onKeyDown: (e: React.KeyboardEvent) => {
        const by = { ArrowLeft: -1, ArrowRight: 1, PageUp: -12, PageDown: 12 }[e.key];
        if (by) {
          e.preventDefault();
          const i = inside((at ?? count) + by);
          setSweep(e.shiftKey && onSpan ? [sweep?.[0] ?? inside(at ?? count - 1), i] : null);
          read(i);
        } else if (e.key === "Enter" && sweep) {
          e.preventDefault();
          give(sweep);
        } else if (e.key === "Escape" && (sweep || at !== null)) {
          e.stopPropagation();
          begun.current = null;
          setSweep(null);
          if (!sweep) leave();
        }
      },
      onBlur: () => ((begun.current = null), setSweep(null), leave()),
    },
  };
}

// Sweep is the stretch being dragged out: the page shows it when it is let go.
export function Sweep({ sweep, slot, top, height }: { sweep: [number, number] | null; slot: number; top: number; height: number }) {
  if (!sweep) return null;
  const [a, b] = [Math.min(...sweep) * slot, (Math.max(...sweep) + 1) * slot];
  return (
    <g pointerEvents="none">
      <rect x={a} y={top} width={b - a} height={height} style={{ fill: "var(--accent-soft)" }} />
      <path d={`M${Math.round(a) + 0.5} ${top}v${height}M${Math.round(b) - 0.5} ${top}v${height}`} stroke="var(--accent)" />
    </g>
  );
}

// SLIM is the narrowest a column can be and still be one: with more steps than that the columns
// run into each other, and an amount is ruled under its line like any other.
const SLIM = 4;

export function Chart({
  title,
  frame,
  lines: given,
  limits: named = none,
  format,
  form: asked = "area",
  hue = "load",
  warmth,
  height = 176,
  from0,
  binary,
  percent,
  before,
  marks: things = noMarks,
  bands,
  peak,
  at,
  onAt,
  onSpan,
  onBack,
}: {
  title: string;
  frame: Frame;
  lines: Line[];
  limits?: Limit[];
  // format writes a value: with its unit in the box by the pointer, bare on the axis, and exact for
  // the marks of the scale, which are round and are written whole (0.25 is not 0.3).
  format: (v: number, axis?: boolean, exact?: boolean) => string;
  form?: Form;
  hue?: Hue;
  // warmth is where a temperature is cold, a warning and critical, for the colours of its line.
  warmth?: Warmth;
  height?: number;
  from0?: boolean;
  binary?: boolean;
  // percent is a share: the scale is always the whole of it, so a quiet machine looks quiet.
  percent?: boolean;
  before?: Before;
  marks?: Mark[];
  // bands are steps with a tone behind them, and peak the highest within each column.
  bands?: Band[];
  peak?: Values;
  // The step under the pointer, shared by the graphs of a page.
  at: number | null;
  onAt: (i: number | null) => void;
  // onSpan is given a stretch that was dragged out, and onBack goes back from it.
  onSpan?: (from: number, to: number) => void;
  onBack?: () => void;
}) {
  const ctx = useT();
  const { t } = ctx;
  // The lines as they were first given, while the same readings come again in a new list: a page
  // gives them anew each time the pointer moves, and every curve was worked out again for it.
  const lines = useSame(given, (a, b) => a.length === b.length && a.every((l, i) => (Object.keys(l) as (keyof Line)[]).every((k) => l[k] === b[i]![k])));
  const limits = useSame(named, (a, b) => JSON.stringify(a) === JSON.stringify(b));
  const [box, width] = useWidth<HTMLDivElement>();
  const [here, setHere] = useState(false);
  const id = useId().replaceAll(":", "");
  const { from, step, count } = frame;
  const to = from + step * count;
  const form: Form = asked === "columns" && width > 0 && width / count < SLIM ? "area" : asked;
  const main = lines.find((l) => l.tone === "main") ?? lines[0];
  const side = lines.find((l) => l.tone === "side");
  const pile = useMemo(() => (form === "pile" ? piled(lines.map((l) => l.avg)) : null), [form, lines]);

  const s = useMemo(() => plotScale({ lines, limits, percent, from0, binary, form, before, peak }), [lines, limits, percent, from0, binary, form, before, peak]);

  // The numbers of the scale stand at the right in a column as wide as the longest of them, which
  // the tab of the newest value has to fit as well.
  const marks = s.ticks.map((v) => format(Math.abs(v), true, true));
  const tab = main?.last != null && form !== "mirror" ? tabWidth(format(main.last, true)) + 4 : 0;
  const gutter = Math.max(width < ROOMY ? 34 : ASIDE, tab, ...marks.map((m) => m.length * 7.2 + 14));
  const plotW = Math.max(0, width - gutter);
  const plotH = height - HEAD - FOOT;
  const slot = plotW / count;
  const x = (i: number) => (i + 0.5) * slot;
  const y = (v: number) => HEAD + (1 - (v - s.min) / (s.max - s.min)) * plotH;
  const base = y(Math.max(s.min, 0));

  const shown = at !== null && at < count ? at : null;
  const newest = useMemo(() => {
    if (!main) return null;
    const line = pile ? pile[pile.length - 1]!.high : main.avg;
    for (let i = count - 1; i >= 0; i--) if (line[i] != null) return i;
    return null;
  }, [main, pile, count]);

  const drawn = useMemo(() => {
    if (!plotW || !main) return null;
    const down = (v: Values): Values => v.map((n) => (n == null ? null : -n));
    switch (form) {
      case "columns": {
        // As wide as the step, with a gap where there is room for one.
        const gap = slot >= 12 ? 3 : slot >= 5 ? 2 : slot >= 3 ? 1 : 0;
        const bars = main.avg.map((v, i) => (v == null ? null : { i, v, top: peak?.[i] ?? v, x: i * slot + gap / 2, w: Math.max(1, slot - gap), y: y(v), h: Math.max(1, base - y(v)) }));
        const top = bars.reduce<(typeof bars)[number]>((a, b) => (b && (!a || b.top > a.top) ? b : a), null);
        return { bars, top };
      }
      case "pile":
        return { layers: pile!.map((p, i) => ({ key: lines[i]!.key, tone: lines[i]!.tone, d: between(p.low, p.high, x, y), edge: smooth(p.high, x, y) })) };
      case "mirror":
        return {
          up: { area: between(0, main.avg, x, y), edge: smooth(main.avg, x, y) },
          down: side && { area: between(0, down(side.avg), x, y), edge: smooth(down(side.avg), x, y) },
        };
      default: {
        const order = { many: 0, side: 1, main: 2 };
        return {
          lines: [...lines]
            .sort((a, b) => order[a.tone] - order[b.tone])
            .map((l) => ({
              key: l.key,
              tone: l.tone,
              edge: smooth(l.avg, x, y),
              // From zero up: what it did. Its lowest and highest in each step lie round the line.
              area: form === "area" && l.tone === "main" ? between(Math.max(0, s.min), l.avg, x, y) : form === "pair" && l.tone === "main" && side ? between(l.avg, side.avg, x, y) : "",
              band: form !== "pair" && l.tone === "main" && l.min && l.max ? between(l.min, l.max, x, y) : "",
            })),
        };
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lines, peak, plotW, s, count, form, height]);

  // The line behind, by the times of its own steps, each at its middle: under columns as their outline,
  // so that a step of one is held against the same step of the other.
  const ghost = useMemo(() => {
    if (!before || !plotW) return [];
    const f = before.frame;
    const px = (ms: number) => ((ms - from) / (step * count)) * plotW;
    const gx = (i: number) => px(f.from + (i + 0.5) * f.step);
    const shown = (v: Values, sign: 1 | -1): Values => v.map((n, i) => (n == null || gx(i) < 0 || gx(i) > plotW ? null : sign * n));
    const lines = [shown(before.main, 1), ...(before.side ? [shown(before.side, form === "mirror" ? -1 : 1)] : [])];
    if (form !== "columns") return lines.map((v) => smooth(v, gx, y));
    let d = "";
    lines[0]!.forEach((v, i) => {
      if (v === null) return;
      const [a, b] = [Math.max(0, px(f.from + i * f.step)), Math.min(plotW, px(f.from + (i + 1) * f.step))];
      d += `${lines[0]![i - 1] == null ? "M" : "L"}${a.toFixed(1)} ${y(v).toFixed(1)}H${b.toFixed(1)}`;
    });
    return [d];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [before, plotW, s, from, step, count, form, height]);

  // It goes on as its next readings come.
  const [plot, axis] = [useRef<SVGGElement>(null), useRef<SVGGElement>(null)];
  useSlide({ from, step, count, slot, min: s.min, max: s.max, tall: plotH }, HEAD, plot, axis);

  const { sweep, handlers } = useSweep({ frame, slot, at, onAt, onSpan, onBack, onHere: setHere });
  const time = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
  const paint = (tone: Line["tone"]) => paintOf(hue, form, tone);
  const rest = restOf(hue);
  const edge = form === "line" && hue === "heat" ? `url(#${id}-heat)` : paint("main");

  // What the box by the pointer lists: the picked lines, then the others from the highest down.
  const rows = useMemo(() => {
    if (shown === null || !here || lines.length < 2) return [];
    const rank = { main: 0, side: 1, many: 2 };
    return lines
      .map((l) => ({ l, v: l.avg[shown] ?? null }))
      .filter((r) => r.v !== null)
      .sort((a, b) => rank[a.l.tone] - rank[b.l.tone] || b.v! - a.v!);
  }, [lines, shown, here]);
  const MOST = 9;

  // The tab at the right says the value at the pointer, or the newest. That one is the reading
  // itself, as in the head of the graph: the last point of the line is an average up to it.
  const mark = shown ?? newest;
  // Of parts that are not one another's like, as the work of a processor and its waiting for
  // disks, it says the one the graph is of, at the height of that one.
  const whole = pile && !side ? pile : null;
  const told = mark === null || !main ? null : whole ? (whole[whole.length - 1]!.high[mark] ?? null) : (main.avg[mark] ?? null);
  const lasts = (whole ? lines : main ? [main] : []).map((l) => l.last);
  const said = shown === null && lasts.every((v) => v != null) ? lasts.reduce<number>((a, v) => a + v!, 0) : told;

  // The end of the line, for the ring that goes out from it when another reading has come. A time of another length is no
  // reading that came.
  const end = `${step}/${count} ${from + (newest ?? 0) * step} ${said}`;

  // Where the middle of the tab stands: at its value, but inside the plot.
  const tabAt = (py: number) => Math.max(HEAD + 5, Math.min(height - FOOT - 1, py));

  return (
    <div ref={box} className="relative">
      <svg
        data-drawing
        role="img"
        aria-labelledby={`${id}-t`}
        tabIndex={0}
        width={width || "100%"}
        height={height}
        className={`block touch-pan-y overflow-visible outline-offset-4 select-none ${onSpan ? "cursor-crosshair" : ""}`}
        {...handlers}
      >
        <title id={`${id}-t`}>{t("trends.read", { title, from: time(from), to: time(to) })}</title>
        {plotW > 0 && drawn && (
          <>
            <defs>
              <Ruled id={`${id}-a`} colour={form === "mirror" ? "var(--into)" : paint("main")} />
              <Ruled id={`${id}-b`} colour="var(--outof)" />
              {form === "pair" && <Ruled id={`${id}-c`} colour="var(--ink-3)" />}
              {hue === "heat" && (
                <linearGradient id={`${id}-heat`} gradientUnits="userSpaceOnUse" x1={0} x2={0} y1={y(s.max)} y2={y(s.min)}>
                  {heatStops(s.min, s.max, warmth ?? { low: 15 }).map((c, i) => (
                    <stop key={i} offset={c.at} style={{ stopColor: c.css }} />
                  ))}
                </linearGradient>
              )}
              <Later id={`${id}-m`} at={shown} slot={slot} width={plotW} height={height} />
            </defs>
            {/* The scale: a short rule at each number and one line, the zero. */}
            {s.ticks.map((v, i) => (
              <g key={v}>
                {v === 0 || (i === 0 && s.min > 0) ? (
                  <line x1={0} x2={plotW} y1={Math.round(y(v)) + 0.5} y2={Math.round(y(v)) + 0.5} stroke="var(--line-2)" />
                ) : (
                  <line x1={0} x2={plotW} y1={Math.round(y(v)) + 0.5} y2={Math.round(y(v)) + 0.5} stroke="var(--line)" strokeDasharray="1 7" />
                )}
                {/* The number the tab lies over is not drawn: half of it looked out from under. */}
                {!(told !== null && form !== "mirror" && Math.abs(y(v) - tabAt(y(told))) < 16) && (
                  <text x={plotW + 10} y={y(v) + 4} className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                    {marks[i]}
                  </text>
                )}
              </g>
            ))}
            <g ref={axis}>
              <TimeAxis frame={frame} width={plotW} y={height - FOOT} at={shown} sweep={sweep} />
            </g>
            {bands?.map((b) => <rect key={b.from} x={b.from * slot} y={HEAD - 6} width={(b.to - b.from) * slot} height={plotH + 6} style={{ fill: "var(--warn-dot)" }} opacity={0.2} />)}
            <g mask={`url(#${id}-m)`}>
             <g ref={plot}>
              <g className="in-wipe">
                {"bars" in drawn &&
                  drawn.bars!.map(
                    (b) =>
                      b && (
                        <g
                          key={b.i}
                          fill={(shown === null ? b === drawn.top : b.i === shown) ? paint("main") : (rest ?? paint("main"))}
                          opacity={shown === null ? (b === drawn.top || rest ? 1 : 0.72) : b.i === shown ? 1 : rest ? 0.7 : 0.5}
                        >
                          <rect x={b.x} y={b.y} width={b.w} height={b.h} />
                          {/* How high it went within the step, as a cap over its average. */}
                          {b.top > b.v && y(b.v) - y(b.top) >= 2 && <rect x={b.x} y={y(b.top)} width={b.w} height={1.5} />}
                        </g>
                      ),
                  )}
                {"layers" in drawn &&
                  drawn.layers!.map((l, i) => (
                    <g key={l.key}>
                      {/* The picked part is full, the others take turns in two strengths, so that
                          each can be told from the next without a line between them; the line is
                          what they come to together. */}
                      <path d={l.d} fill={l.tone === "side" ? "var(--ink-3)" : `url(#${id}-a)`} opacity={l.tone === "side" ? 0.6 : l.tone === "main" ? 1 : i % 2 ? 0.75 : 0.45} />
                      {(l.tone === "main" || (i === drawn.layers!.length - 1 && l.tone === "many")) && <path d={l.edge} fill="none" stroke={`var(--${hue})`} strokeWidth={1.75} strokeLinejoin="round" />}
                    </g>
                  ))}
                {"up" in drawn && (
                  <>
                    <path d={drawn.up!.area} fill={`url(#${id}-a)`} />
                    <path d={drawn.up!.edge} fill="none" stroke="var(--into)" strokeWidth={1.75} strokeLinejoin="round" />
                    {drawn.down && (
                      <>
                        <path d={drawn.down.area} fill={`url(#${id}-b)`} />
                        <path d={drawn.down.edge} fill="none" stroke="var(--outof)" strokeWidth={1.75} strokeLinejoin="round" />
                      </>
                    )}
                  </>
                )}
                {"lines" in drawn &&
                  drawn.lines!.map((l) => (
                    <g key={l.key}>
                      {l.band && <path d={l.band} fill={hue === "heat" ? edge : paint("main")} opacity={0.18} />}
                      {l.area && <path d={l.area} fill={`url(#${id}-${form === "pair" ? "c" : "a"})`} />}
                      <path d={l.edge} fill="none" stroke={l.tone === "main" ? edge : paint(l.tone)} strokeWidth={l.tone === "main" ? 2 : l.tone === "side" ? 1.5 : 1} opacity={l.tone === "many" ? 0.42 : 1} strokeLinejoin="round" />
                    </g>
                  ))}
              </g>
             </g>
            </g>
            {ghost.map((d, i) => (
              <path key={i} d={d} fill="none" stroke="var(--ink-3)" strokeWidth={1.5} strokeLinejoin="round" opacity={0.65} />
            ))}
            {"top" in drawn && drawn.top && shown === null && (
              // The highest column has its number on it: what the breakers had to carry.
              <text x={Math.max(14, Math.min(plotW - 14, drawn.top.x + drawn.top.w / 2))} y={y(drawn.top.top) - 5} textAnchor="middle" className="fill-[var(--ink-2)] text-[11px] tabular-nums">
                {format(drawn.top.top, true)}
              </text>
            )}
            {limits
              .flatMap((l) => (form === "mirror" ? [l, { ...l, value: -l.value }] : [l]))
              .filter((l) => l.value >= s.min && l.value <= s.max)
              .map((l) => {
                const py = Math.round(y(l.value)) + 0.5;
                // Unnamed in the plot: beside a line that runs near it the name was unreadable. It
                // is in the head, with the same dashes (LimitNames).
                return <line key={l.label + Math.sign(l.value)} x1={0} x2={plotW} y1={py} y2={py} stroke={dash(l)} strokeWidth={1.5} strokeDasharray="5 4" />;
              })}
            <Marks marks={things} frame={frame} width={plotW} foot={height - FOOT} />
            <Sweep sweep={sweep} slot={slot} top={HEAD - 6} height={plotH + 6} />
            {shown !== null && <line x1={x(shown)} x2={x(shown)} y1={HEAD - 6} y2={height - FOOT} stroke="var(--ink-2)" strokeWidth={1} />}
            {mark !== null && told !== null && (
              <>
                {form !== "columns" && <Head x={x(mark)} y={y(told)} colour={hue === "heat" && form === "line" ? "var(--ink)" : paint("main")} live={shown === null} end={end} />}
                {form === "mirror" && side?.avg[mark] != null && <Head x={x(mark)} y={y(-side.avg[mark]!)} colour="var(--outof)" live={shown === null} end={end} />}
                {form === "pair" && side?.avg[mark] != null && <Head x={x(mark)} y={y(side.avg[mark]!)} colour="var(--outof)" live={shown === null} end={end} />}
                {form !== "mirror" && <Tab right={width} y={tabAt(y(told))} least={gutter - 4} text={format(said!, true)} colour={hue === "heat" ? "var(--ink)" : `var(--${hue}-hi)`} />}
              </>
            )}
          </>
        )}
      </svg>
      {rows.length > 0 && shown !== null && !sweep && (
        // Beside the pointer, on the side with more room, so that it never covers what is read.
        <div className="panel absolute z-10 w-max max-w-[260px] px-3 py-2 text-xs" style={{ top: HEAD, ...(x(shown) < plotW / 2 ? { left: x(shown) + 12 } : { right: width - x(shown) + 12 }), pointerEvents: "none" }}>
          {rows.slice(0, MOST).map(({ l, v }) => (
            <div key={l.key} className="flex items-center gap-2">
              <Swatch colour={paint(l.tone)} />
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

// Marks are what went on for a time, as rails over the plot: a thin line where one begins and ends.
function Marks({ marks, frame, width, foot }: { marks: Mark[]; frame: Frame; width: number; foot: number }) {
  const span = frame.step * frame.count;
  const px = (ms: number) => ((ms - frame.from) / span) * width;
  return (
    <g pointerEvents="none">
      {marks.map((m) => {
        const [a, b] = [px(m.from), m.to === null ? width : px(m.to)];
        if (b < 0 || a > width) return null;
        const colour = m.level === "critical" ? "var(--bad-dot)" : "var(--warn-dot)";
        return (
          <g key={m.key}>
            <title>{m.label}</title>
            <rect x={Math.max(0, a)} y={2} width={Math.max(2, Math.min(width, b) - Math.max(0, a))} height={3} fill={colour} />
            {[a, m.to === null ? -1 : b].filter((v) => v >= 0 && v <= width).map((v, i) => (
              <line key={i} x1={Math.round(v) + 0.5} x2={Math.round(v) + 0.5} y1={2} y2={foot} stroke={colour} strokeDasharray={i ? "2 3" : undefined} opacity={0.8} />
            ))}
          </g>
        );
      })}
    </g>
  );
}

// MarkNames say what the rails over a graph are and since when, with a piece of the rail.
export function MarkNames({ marks }: { marks: Mark[] }) {
  const ctx = useT();
  if (!marks.length) return null;
  const MOST = 2;
  const dayOf = (ms: number) => wallOf(new Date(ms), ctx.tz).slice(0, 10);
  return (
    <ul className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-ink-3">
      {marks.slice(0, MOST).map((m) => (
        <li key={m.key} className="flex min-w-0 gap-2">
          {/* Beside the first line of its words, where they take two. */}
          <span aria-hidden="true" className="mt-[9px] h-[3px] w-3.5 flex-none" style={{ background: m.level === "critical" ? "var(--bad-dot)" : "var(--warn-dot)" }} />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {m.label},{" "}
            {/* The times stay together, and the day is said once where it ended on the one it began on. */}
            <span className="inline-block">
              {formatTime(ctx, new Date(m.from).toISOString())}
              {m.to !== null && ` ~ ${dayOf(m.to) === dayOf(m.from) ? wallOf(new Date(m.to), ctx.tz).slice(11) : formatTime(ctx, new Date(m.to).toISOString())}`}
            </span>
          </span>
        </li>
      ))}
      {marks.length > MOST && <li>{ctx.t("detail.more", { n: marks.length - MOST })}</li>}
    </ul>
  );
}

// Ruled is the surface under a line: fine upright rules, like the slats of a steamer or the blades
// in a chassis. The page shows between them, so that two surfaces and a limit can lie over each
// other.
function Ruled({ id, colour }: { id: string; colour: string }) {
  return (
    <pattern id={id} width={4} height={4} patternUnits="userSpaceOnUse">
      <rect width={1.5} height={4} style={{ fill: colour }} opacity={0.5} />
    </pattern>
  );
}

// Later lets what comes after the pointer step back, so that the number read is the end of what
// is seen.
function Later({ id, at, slot, width, height }: { id: string; at: number | null; slot: number; width: number; height: number }) {
  const cut = at === null ? width : (at + 0.5) * slot + Math.max(1, slot / 2);
  return (
    <mask id={id} maskUnits="userSpaceOnUse" x={0} y={0} width={width} height={height}>
      <rect width={cut} height={height} fill="#fff" />
      <rect x={cut} width={Math.max(0, width - cut)} height={height} fill="#fff" opacity={0.28} />
    </mask>
  );
}

// Head is the end of a line, where the newest reading is. When the next one comes it goes there, and a ring goes out from
// it once: end says which reading it is, after the time that is looked at.
function Head({ x, y, colour, live, end }: { x: number; y: number; colour: string; live: boolean; end: string }) {
  const [ring, point] = [useRef<SVGCircleElement>(null), useRef<SVGGElement>(null)];
  const was = useRef({ end, x, y });
  const at = (x: number, y: number) => `translate(${x}px, ${y}px)`;
  useLayoutEffect(() => {
    if (!live) return;
    const old = was.current;
    was.current = { end, x, y };
    if (old.end === end || old.end.split(" ")[0] !== end.split(" ")[0] || calm() || document.hidden) return;
    point.current?.animate([{ transform: at(old.x, old.y) }, { transform: at(x, y) }], { duration: 700, easing: "cubic-bezier(0.22, 1, 0.36, 1)" });
    ring.current?.animate([{ transform: "scale(0.8)", opacity: 0.6 }, { transform: "scale(3.4)", opacity: 0 }], { duration: 1000, easing: "ease-out" });
  }, [end, x, y, live]);
  return (
    <g ref={point} style={{ transform: at(x, y) }}>
      <circle ref={ring} r={5} opacity={0} style={{ fill: colour }} />
      <circle r={4} style={{ fill: colour, stroke: "var(--panel)" }} strokeWidth={2} />
    </g>
  );
}

// Tab is the value on the scale, over the number it stands on. It ends at the graph's right edge
// and is as long as what it says.
const tabWidth = (text: string) => text.length * 6.9 + 12;
function Tab({ right, y, least, text, colour }: { right: number; y: number; least: number; text: string; colour: string }) {
  const w = Math.max(least, tabWidth(text));
  return (
    <g style={{ transform: `translate(${right - w}px, ${y - 9}px)`, transition: "transform 180ms var(--glide)" }}>
      <rect width={w} height={18} rx={2} style={{ fill: colour }} />
      <text x={6} y={13} className="text-[11px] font-semibold tabular-nums" style={{ fill: "var(--on-tab)" }}>
        {text}
      </text>
    </g>
  );
}

// TimeAxis is the times under a plot, with the one at the pointer on a tab of its own.
export function TimeAxis({ frame, width, y, at, sweep, x0 = 0 }: { frame: Frame; width: number; y: number; at: number | null; sweep?: [number, number] | null; x0?: number }) {
  const ctx = useT();
  const { tz, locale } = ctx;
  const { from, step, count } = frame;
  const to = from + step * count;
  const ticks = useMemo(() => timeTicks(from, to, Math.max(2, Math.floor(width / (width < 300 ? 62 : 84))), zoneOffset(tz)), [from, to, width, tz]);
  const say = (i: number) => formatTime(ctx, new Date(from + i * step).toISOString());
  // While a stretch is dragged out it says both of its ends.
  const [a, b] = sweep ? [Math.min(...sweep), Math.max(...sweep) + 1] : [at ?? 0, at ?? 0];
  const said = at === null ? "" : sweep ? `${say(a)} ~ ${say(b)}` : say(at);
  const w = said.length * 6.6 + 14;
  const px = at === null ? 0 : x0 + Math.max(0, Math.min(width - w, ((sweep ? (a + b) / 2 : at + 0.5) / count) * width - w / 2));
  // Where the words of a mark are. Those the pointer's tab lies over are not drawn: half of "18:00"
  // beside it read as another time.
  const middle = (ms: number) => x0 + Math.min(width - 17, Math.max(17, ((ms - from) / (to - from)) * width));
  const under = (ms: number) => at !== null && middle(ms) + 20 > px && middle(ms) - 20 < px + w;
  return (
    <g>
      {ticks.map((ms) => {
        const tx = ((ms - from) / (to - from)) * width;
        // Near an edge the words stand a little aside of their mark: left out, a narrow graph had
        // one time on its axis, which says nothing of how long it is.
        return (
          <g key={ms} opacity={at === null ? 1 : 0.35}>
            <line x1={x0 + Math.round(tx) + 0.5} x2={x0 + Math.round(tx) + 0.5} y1={y} y2={y + 4} stroke="var(--line-2)" />
            {!under(ms) && (
              <text x={middle(ms)} y={y + 17} textAnchor="middle" className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                {tickText(ms, to - from, locale, tz)}
              </text>
            )}
          </g>
        );
      })}
      {at !== null && (
        <g style={{ transform: `translate(${px}px, ${y + 3}px)` }}>
          <rect width={w} height={18} rx={2} style={{ fill: "var(--primary)" }} />
          <text x={w / 2} y={13} textAnchor="middle" className="text-[11px] font-medium tabular-nums" style={{ fill: "var(--on-primary)" }}>
            {said}
          </text>
        </g>
      )}
    </g>
  );
}

// Swatch is a small block in the colour of a part of a graph, beside its name.
export function Swatch({ colour }: { colour: string }) {
  return <span aria-hidden="true" className="h-2.5 w-1.5 flex-none" style={{ background: colour }} />;
}

const dash = (l: Limit) => (l.level === "critical" ? "var(--bad-dot)" : l.level === "warning" ? "var(--warn-dot)" : "var(--ink-3)");

// LimitNames are the names of a graph's limits, each with a piece of its dashes where it is drawn:
// one far from the readings is not, and keeps its name and its number.
export function LimitNames({ limits, within }: { limits: Limit[]; within?: { min: number; max: number } }) {
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-3">
      {limits.map((l) => (
        <li key={l.label} className="flex items-center gap-2">
          {within && l.value >= within.min && l.value <= within.max && (
            <svg aria-hidden="true" width={14} height={2} className="flex-none">
              <line x1={0} x2={14} y1={1} y2={1} stroke={dash(l)} strokeWidth={2} strokeDasharray="4 2" />
            </svg>
          )}
          {l.label}
        </li>
      ))}
    </ul>
  );
}

// Held is a time against the one before it, both on average, which is said once: the last step of each says little
// of the whole. Only the steps that both have are in it.
export function Held({ now, before, frame, format }: { now: Values[]; before: Before; frame: Frame; format: (v: number) => string }) {
  const { t } = useT();
  const was = [before.main, before.side];
  const both = now.map((v, k) => {
    const pairs = v.flatMap((x, i): [number, number][] => {
      const y = beforeAt(before.frame, was[k], frame.from + (i + 0.5) * frame.step);
      return x == null || y === null ? [] : [[x, y]];
    });
    return pairs.length ? [0, 1].map((n) => format(pairs.reduce((sum, p) => sum + p[n]!, 0) / pairs.length)) : ["-", "-"];
  });
  const all = (n: number) => both.map((b) => b[n]).join(" / ");
  return (
    <>
      <li className="flex items-center gap-2">
        <span className="text-ink-3">{t("trends.col.avg")}</span>
        <span className="whitespace-nowrap text-ink-2 tabular-nums">{all(0)}</span>
      </li>
      <li className="flex items-center gap-2">
        <span aria-hidden="true" className="h-[1.5px] w-3.5 flex-none bg-[var(--ink-3)]" />
        <span className="text-ink-3">{before.label}</span>
        <span className="whitespace-nowrap text-ink-2 tabular-nums">{all(1)}</span>
      </li>
    </>
  );
}

// Legend names the lines of a graph of two, each with what it says where the pointer is, or now.
// note is what its values without a pointer are of, such as the last hour.
export function Legend({ lines, at, format, form = "area", hue = "load", before, frame, note }: { lines: Line[]; at: number | null; format: (v: number) => string; form?: Form; hue?: Hue; before?: Before; frame?: Frame; note?: string }) {
  // What it was that long before, at the pointer.
  const then = before && frame && at !== null ? frame.from + (at + 0.5) * frame.step : null;
  const was = then === null ? [] : [before!.main, ...(before!.side ? [before!.side] : [])].map((v) => beforeAt(before!.frame, v, then));
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1">
      {lines.map((l) => {
        let v = at !== null ? l.avg[at] : l.last;
        if (at === null) for (let i = l.avg.length - 1; i >= 0 && v == null; i--) v = l.avg[i] ?? null;
        return (
          <li key={l.key} className="flex items-center gap-2">
            {lines.length > 1 && <Swatch colour={paintOf(hue, form, l.tone)} />}
            <span className="text-ink-3">{l.label}</span>
            <span className="font-medium whitespace-nowrap tabular-nums">{v == null ? "-" : format(v)}</span>
            {at === null && note && <span className="text-ink-3">{note}</span>}
          </li>
        );
      })}
      {before && frame && at === null && <Held now={lines.slice(0, before.side ? 2 : 1).map((l) => l.avg)} before={before} frame={frame} format={format} />}
      {before && at !== null && (
        <li className="flex items-center gap-2">
          <span aria-hidden="true" className="h-[1.5px] w-3.5 flex-none bg-[var(--ink-3)]" />
          <span className="text-ink-3">{before.label}</span>
          <span className="whitespace-nowrap text-ink-2 tabular-nums">{was.map((v) => (v == null ? "-" : format(v))).join(" / ")}</span>
        </li>
      )}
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
