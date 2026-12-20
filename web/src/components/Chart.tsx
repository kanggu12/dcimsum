// Graphs of readings over time. What kind of graph a measure has follows from what it is:
//   area     a share of a whole, or an amount that flows: ruled under its line, from zero
//   columns  an amount for each step of time, such as the average power of each hour
//   line     a number that stands on no zero, such as a temperature, in the colours of heat
//   mirror   two ways of one thing, such as in and out: one up, the other down from one zero
//   pile     parts that add up to something
// Many of a kind at once (eight GPUs, twenty sensors) are no lines at all but strips (Strip.tsx).
// The numbers of the scale stand at the right, where the newest reading is, which has its value
// there on a tab. Every graph of a page shares one pointer: the time under it is marked in all of
// them, and what comes after it steps back. A limit is a dashed line.
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { formatTime, useT } from "../i18n";
import { between, extent, piled, scale, smooth, tickText, timeTicks, zoneOffset, type Values } from "../lib/chart";
import { heatStops, type Hue, type Warmth } from "../lib/hues";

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
export type Form = "area" | "columns" | "line" | "mirror" | "pile";

// useWidth is the width of an element as it is laid out.
export function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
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

// Under the plot the axis of time, over it room for the number of the highest column.
export const FOOT = 22;
const HEAD = 16;

// ASIDE is how wide the numbers beside a plot are, the scale of a graph as the values of strips:
// one width for all, so that the plots of a page end at one line and their times stand under each
// other. A longer number takes more, and on a phone a graph gives away no more than it has to.
export const ASIDE = 56;
export const ROOMY = 400;

// The colour of a part of a graph: the line it is about in the colour of its nature; what stands
// beside it in grey, but for the second way of two, which has a colour of its own.
const paintOf = (hue: Hue, form: Form, tone: Line["tone"]) =>
  form === "mirror" ? (tone === "main" ? "var(--into)" : "var(--outof)") : tone === "main" ? (hue === "heat" ? "var(--ink)" : `var(--${hue})`) : "var(--ink-3)";

const none: Limit[] = [];

// useSame is what was first given for as long as what comes is the same.
function useSame<T>(v: T, same: (a: T, b: T) => boolean): T {
  const kept = useRef(v);
  if (kept.current !== v && !same(kept.current, v)) kept.current = v;
  return kept.current;
}

// plotScale is from where to where a graph runs, and its marks.
export function plotScale({ lines, limits = none, percent, from0, binary, form = "area" }: { lines: Line[]; limits?: Limit[]; percent?: boolean; from0?: boolean; binary?: boolean; form?: Form }): { min: number; max: number; ticks: number[] } {
  const main = lines.find((l) => l.tone === "main") ?? lines[0];
  const side = lines.find((l) => l.tone === "side");
  const pile = form === "pile" ? piled(lines.map((l) => l.avg)) : null;
  if (percent) return { min: 0, max: 100, ticks: [0, 25, 50, 75, 100] };
  if (form === "mirror") {
    // Each way has the room it needs, on one scale: a port that mostly sends is mostly under
    // the zero.
    const up = extent([main?.max ?? main?.avg ?? []])?.[1] ?? 0;
    const down = extent([side?.max ?? side?.avg ?? []])?.[1] ?? 0;
    const whole = scale([0, Math.max(up, down, 1e-9)], { from0: true, binary, steps: 2 });
    const each = whole.ticks[1]! - whole.ticks[0]!;
    const hi = Math.max(1, Math.ceil(up / each - 1e-9));
    const lo = Math.max(1, Math.ceil(down / each - 1e-9));
    return { min: -lo * each, max: hi * each, ticks: Array.from({ length: hi + lo + 1 }, (_, i) => (i - lo) * each) };
  }
  const range = extent(pile ? pile.map((p) => p.high) : lines.flatMap((l) => (l.tone !== "many" && l.max && l.min && form !== "columns" ? [l.avg, l.max, l.min] : [l.avg])));
  if (!range) return { min: 0, max: 1, ticks: [] as number[] };
  // A limit is drawn when the readings come near it; far above them it would flatten the line.
  const near = limits.filter((l) => l.value <= range[1] + (range[1] - (from0 ? 0 : range[0])) * 0.6).map((l) => l.value);
  return scale([Math.min(range[0], ...near), Math.max(range[1], ...near)], { from0: from0 || form !== "line", binary });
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
  at,
  onAt,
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
  // The step under the pointer, shared by the graphs of a page.
  at: number | null;
  onAt: (i: number | null) => void;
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

  const s = useMemo(() => plotScale({ lines, limits, percent, from0, binary, form }), [lines, limits, percent, from0, binary, form]);

  // The numbers of the scale stand at the right in a column as wide as the longest of them, which
  // the tab of the newest value has to fit as well.
  const marks = s.ticks.map((v) => format(Math.abs(v), true, true));
  const gutter = Math.max(width < ROOMY ? 34 : ASIDE, ...marks.map((m) => m.length * 7.2 + 14));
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
        const bars = main.avg.map((v, i) => (v == null ? null : { i, v, x: i * slot + gap / 2, w: Math.max(1, slot - gap), y: y(v), h: Math.max(1, base - y(v)) }));
        const top = bars.reduce<(typeof bars)[number]>((a, b) => (b && (!a || b.v > a.v) ? b : a), null);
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
              area: form === "area" && l.tone === "main" ? between(Math.max(0, s.min), l.avg, x, y) : "",
              band: l.tone === "main" && l.min && l.max ? between(l.min, l.max, x, y) : "",
            })),
        };
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lines, plotW, s, count, form, height]);

  const pick = (clientX: number, el: Element) => {
    const i = Math.floor((clientX - el.getBoundingClientRect().left) / slot);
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
  const time = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
  const paint = (tone: Line["tone"]) => paintOf(hue, form, tone);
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
        className="block touch-pan-y outline-offset-4"
        onPointerMove={(e) => (setHere(true), pick(e.clientX, e.currentTarget))}
        onPointerDown={(e) => (setHere(true), pick(e.clientX, e.currentTarget))}
        onPointerLeave={leave}
        onKeyDown={onKeyDown}
        onBlur={leave}
      >
        <title id={`${id}-t`}>{t("trends.read", { title, from: time(from), to: time(to) })}</title>
        {plotW > 0 && drawn && (
          <>
            <defs>
              <Ruled id={`${id}-a`} colour={form === "mirror" ? "var(--into)" : paint("main")} />
              <Ruled id={`${id}-b`} colour="var(--outof)" />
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
                {!(told !== null && form !== "mirror" && Math.abs(y(v) - tabAt(y(told))) < 14) && (
                  <text x={plotW + 10} y={y(v) + 4} className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                    {marks[i]}
                  </text>
                )}
              </g>
            ))}
            <TimeAxis frame={frame} width={plotW} y={height - FOOT} at={shown} />
            <g mask={`url(#${id}-m)`}>
              <g className="reveal">
                {"bars" in drawn &&
                  drawn.bars!.map(
                    (b) =>
                      b && <rect key={b.i} x={b.x} y={b.y} width={b.w} height={b.h} fill={paint("main")} opacity={shown === null ? (b === drawn.top ? 1 : 0.72) : b.i === shown ? 1 : 0.5} />,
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
                      {l.area && <path d={l.area} fill={`url(#${id}-a)`} />}
                      <path d={l.edge} fill="none" stroke={l.tone === "main" ? edge : paint(l.tone)} strokeWidth={l.tone === "main" ? 2 : l.tone === "side" ? 1.5 : 1} opacity={l.tone === "many" ? 0.42 : 1} strokeLinejoin="round" />
                    </g>
                  ))}
              </g>
            </g>
            {"top" in drawn && drawn.top && shown === null && (
              // The highest column has its number on it: what the breakers had to carry.
              <text x={Math.max(14, Math.min(plotW - 14, drawn.top.x + drawn.top.w / 2))} y={drawn.top.y - 5} textAnchor="middle" className="fill-[var(--ink-2)] text-[11px] tabular-nums">
                {format(drawn.top.v, true)}
              </text>
            )}
            {limits
              .filter((l) => l.value >= s.min && l.value <= s.max)
              .map((l) => {
                const py = Math.round(y(l.value)) + 0.5;
                // Unnamed in the plot: beside a line that runs near it the name was unreadable. It
                // is in the head, with the same dashes (LimitNames).
                return <line key={l.label} x1={0} x2={plotW} y1={py} y2={py} stroke={dash(l)} strokeWidth={1.5} strokeDasharray="5 4" />;
              })}
            {shown !== null && <line x1={x(shown)} x2={x(shown)} y1={HEAD - 6} y2={height - FOOT} stroke="var(--ink-2)" strokeWidth={1} />}
            {mark !== null && told !== null && (
              <>
                {form !== "columns" && <Head x={x(mark)} y={y(told)} colour={hue === "heat" && form === "line" ? "var(--ink)" : paint("main")} live={shown === null} />}
                {form === "mirror" && side?.avg[mark] != null && <Head x={x(mark)} y={y(-side.avg[mark]!)} colour="var(--outof)" live={shown === null} />}
                {form !== "mirror" && <Tab right={width} y={tabAt(y(told))} least={gutter - 4} text={format(said!, true)} colour={hue === "heat" ? "var(--ink)" : `var(--${hue}-hi)`} />}
              </>
            )}
          </>
        )}
      </svg>
      {rows.length > 0 && shown !== null && (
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

// Head is the end of a line, where the newest reading is: a point with a ring that beats once in
// a while, as the graph goes on by itself.
function Head({ x, y, colour, live }: { x: number; y: number; colour: string; live: boolean }) {
  return (
    <g>
      {live && <circle cx={x} cy={y} r={5} className="beat" style={{ fill: colour, transformOrigin: `${x}px ${y}px` }} />}
      <circle cx={x} cy={y} r={4} style={{ fill: colour, stroke: "var(--panel)" }} strokeWidth={2} />
    </g>
  );
}

// Tab is the value on the scale, over the number it stands on. It ends at the graph's right edge
// and is as long as what it says.
function Tab({ right, y, least, text, colour }: { right: number; y: number; least: number; text: string; colour: string }) {
  const w = Math.max(least, text.length * 6.9 + 12);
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
export function TimeAxis({ frame, width, y, at, x0 = 0 }: { frame: Frame; width: number; y: number; at: number | null; x0?: number }) {
  const ctx = useT();
  const { tz, locale } = ctx;
  const { from, step, count } = frame;
  const to = from + step * count;
  const ticks = useMemo(() => timeTicks(from, to, Math.max(2, Math.floor(width / (width < 300 ? 62 : 84))), zoneOffset(tz)), [from, to, width, tz]);
  const said = at === null ? "" : formatTime(ctx, new Date(from + at * step).toISOString());
  const w = said.length * 6.6 + 14;
  const px = at === null ? 0 : x0 + Math.max(0, Math.min(width - w, ((at + 0.5) / count) * width - w / 2));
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

// Legend names the lines of a graph of two, each with what it says where the pointer is, or now.
export function Legend({ lines, at, format, form = "area", hue = "load" }: { lines: Line[]; at: number | null; format: (v: number) => string; form?: Form; hue?: Hue }) {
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
