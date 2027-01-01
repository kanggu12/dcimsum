// The small graphs of a number: the form follows what the number is. A share of a processor is a
// dial, what fills up is blocks or bars with the limit marked, the GPUs of a machine a column for
// each card, a temperature a scale with the limits on it, and the day behind each number is drawn
// small in the form it has at full size. None has numbers of its own: they stand beside it.
import { useId, useMemo, type ReactNode } from "react";
import { useT } from "../i18n";
import { between, cells, extent, smooth, type Values } from "../lib/chart";
import { heatOf, heatStops, restOf, shadeOf, type Hue, type Warmth } from "../lib/hues";
import { slats } from "../lib/wall";
import { useWidth } from "./Chart";
import { numberWriter } from "../lib/writers";
import { Turning } from "./Turning";

// Figure is a number that turns over to the next one when it changes, with its unit small. The turning digits are a
// drawing to a screen reader, and to a search in the page: the number is written out beside them.
export function Figure({ value, unit, digits = 0, className = "text-[26px]" }: { value: number; unit?: string; digits?: number; className?: string }) {
  const { locale } = useT();
  const text = numberWriter(locale === "ko" ? "ko-KR" : "en-US", { maximumFractionDigits: digits }).format(value);
  return (
    <span className={`readout relative inline-flex items-baseline leading-8 whitespace-nowrap ${className}`}>
      <span className="sr-only">{text}</span>
      <Turning text={text} value={value} />
      {unit && <span className="ml-1 font-sans text-[13px] font-medium tracking-normal text-ink-2">{unit}</span>}
    </span>
  );
}

// Dial is a share of a whole on a ring of rules that is open at its foot, with what it holds in
// its middle. The rules past the limit are golden.
export function Dial({ share, limit, hue = "load", size = 124, children }: { share: number; limit?: number; hue?: Exclude<Hue, "heat">; size?: number; children?: ReactNode }) {
  const N = 41;
  const SWEEP = 250;
  const r = size / 2;
  const lit = Math.round((Math.max(0, Math.min(100, share)) / 100) * N);
  return (
    <div className="relative flex-none" style={{ width: size, height: size * 0.82 }}>
      <svg data-drawing aria-hidden="true" width={size} height={size * 0.82} className="block">
        {Array.from({ length: N }, (_, i) => {
          const past = limit !== undefined && (100 * (i + 0.5)) / N >= limit;
          const on = i < lit;
          return (
            <rect
              key={i}
              x={r - 1.5}
              y={1}
              width={3}
              height={on ? 14 : 10}
              transform={`rotate(${-SWEEP / 2 + (i * SWEEP) / (N - 1)} ${r} ${r})`}
              className="[transition:height_300ms_var(--spring),fill_200ms]"
              style={{ fill: on ? (past ? "var(--warn-dot)" : `var(--${hue})`) : past ? "color-mix(in oklab, var(--warn-dot) 45%, var(--track))" : "var(--track)" }}
            />
          );
        })}
      </svg>
      <div className="absolute inset-x-0 text-center" style={{ top: size * 0.31 }}>
        {children}
      </div>
    </div>
  );
}

// Blocks is what is taken of something that comes in pieces, as memory does: a wall of small
// blocks, filled from the left.
export function Blocks({ share, limit, hue = "room", rows = 4 }: { share: number; limit?: number; hue?: Exclude<Hue, "heat">; rows?: number }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const S = 10;
  const cols = Math.max(1, Math.floor((width + 2) / S));
  // The blocks fill the width to its last pixel, so that their edge is the pane's.
  const w = cols ? (width + 2) / cols : S;
  const all = cols * rows;
  const lit = Math.round((Math.max(0, Math.min(100, share)) / 100) * all);
  const drawn = new Map<string, string>();
  for (let i = 0; width > 0 && i < all; i++) {
    const past = limit !== undefined && (100 * (i + 0.5)) / all >= limit;
    const fill = i < lit ? (past ? "var(--warn-dot)" : `var(--${hue})`) : past ? "color-mix(in oklab, var(--warn-dot) 30%, var(--track))" : "var(--track)";
    drawn.set(fill, `${drawn.get(fill) ?? ""}M${Math.floor(i / rows) * w} ${(rows - 1 - (i % rows)) * S}h${w - 2}v${S - 2}h${2 - w}z`);
  }
  return (
    <div ref={box} style={{ height: rows * S - 2 }}>
      {width > 0 && (
        <svg data-drawing aria-hidden="true" width={width} height={rows * S - 2} className="in-wipe block">
          {/* One shape for all blocks of a colour: some hundred of them are drawn anew for every pixel a window is made
              wider by. */}
          {[...drawn].map(([fill, d]) => (
            <path key={fill} d={d} style={{ fill }} />
          ))}
        </svg>
      )}
    </div>
  );
}

// Fills is several things that fill up, a row of slats each with the limit marked on it. Names of the
// machine itself, as a mount point, are set as they are; plain is for those in words.
export function Fills({ rows, limit, hue = "room", plain }: { rows: { key: string; label: string; share: number }[]; limit?: number; hue?: "room" | "load"; plain?: boolean }) {
  return (
    <ul className="grid gap-y-2">
      {rows.map((r) => (
        <li key={r.key} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 text-xs">
          <span className={`truncate text-xs text-ink-2 ${plain ? "" : "mono"}`} title={r.label}>
            {r.label}
          </span>
          <span className="tabular-nums">{Math.round(r.share)}%</span>
          <span data-drawing aria-hidden="true" className="relative col-span-2 mt-0.5 block h-2.5">
            <span className="track block h-full">
              <span className="in-grow block h-full" style={{ width: `${Math.min(100, r.share)}%`, background: limit !== undefined && r.share >= limit ? "var(--warn-dot)" : `var(--${hue})` }} />
            </span>
            {limit !== undefined && limit < 100 && <span className="absolute -top-0.5 -bottom-0.5 w-0.5 bg-[var(--warn-dot)]" style={{ left: `${limit}%` }} />}
          </span>
        </li>
      ))}
    </ul>
  );
}

// Cards is the GPUs of a machine as they sit in it, a column each: how far it is filled is how
// busy the card is, its foot the colour of how hot. A card that is gone or has a fault has its
// sign, and no column where nothing is read.
export function Cards({ cards, warmth, height = 96 }: { cards: { key: string; label: string; busy: number | null; temp: number | null; mark?: ReactNode; title?: string }[]; warmth: Warmth; height?: number }) {
  return (
    <ul className="flex gap-1.5" data-drawing>
      {cards.map((c) => (
        <li key={c.key} title={c.title} className="flex min-w-0 max-w-14 flex-1 flex-col items-center gap-1.5">
          <span className="relative block w-full overflow-hidden bg-[var(--track)]" style={{ height, mask: "repeating-linear-gradient(to top, #000 0 3px, transparent 3px 5px)" }}>
            <span className="absolute inset-x-0 bottom-0 block bg-[var(--load)] [transition:height_500ms_var(--glide)]" style={{ height: `${c.busy ?? 0}%` }} />
          </span>
          <span className="block h-1.5 w-full" style={{ background: c.temp == null ? "var(--track)" : heatOf(c.temp, warmth).css }} />
          <span className="flex h-4 items-center gap-1 text-[11px] text-ink-2 tabular-nums">
            {c.mark}
            {c.label}
          </span>
        </li>
      ))}
    </ul>
  );
}

// Warm is a temperature on a scale that runs from cold to past the last limit, coloured as the
// graphs are, with a pointer at what it is now.
export function Warm({ value, warmth, text }: { value: number; warmth: Warmth; text: (v: number) => string }) {
  const lo = warmth.low;
  const hi = (warmth.hot ?? warmth.warm ?? lo + 30) + 5;
  const [box, width] = useWidth<HTMLDivElement>();
  // As many slats as have the width of those beside them, each on whole pixels: on a phone forty-eight were hairs.
  const n = Math.min(48, Math.floor((width + 2) / 6));
  const wide = Math.floor((width + 2) / Math.max(1, n)) - 2;
  const pos = (v: number) => `${Math.max(0, Math.min(100, (100 * (v - lo)) / (hi - lo)))}%`;
  let marks = [warmth.warm, warmth.hot].filter((v): v is number => v !== undefined);
  // Where the two would touch, the one that it gets to next.
  if (marks.length === 2 && width && ((marks[1]! - marks[0]!) / (hi - lo)) * width < 30) marks = [value < marks[0]! ? marks[0]! : marks[1]!];
  return (
    <div ref={box} data-drawing aria-hidden="true" className="relative pt-3 pb-4">
      <svg className="block h-4 w-full">
        {Array.from({ length: n }, (_, i) => {
          const v = lo + ((i + 0.5) / n) * (hi - lo);
          return <rect key={i} x={Math.round(n > 1 ? (i * (width - wide)) / (n - 1) : 0)} width={wide} height={16} style={{ fill: heatOf(v, warmth).css, opacity: v <= value ? 1 : 0.22 }} />;
        })}
      </svg>
      <span className="absolute top-0 -ml-[5px] h-0 w-0 border-x-[5px] border-t-[7px] border-x-transparent border-t-[var(--ink)] [transition:left_500ms_var(--glide)]" style={{ left: pos(value) }} />
      {marks.map((m) => (
        <span key={m} className="absolute bottom-[-2px] -translate-x-1/2 text-[11px] leading-4 text-ink-3 tabular-nums" style={{ left: pos(m) }}>
          {text(m)}
        </span>
      ))}
    </div>
  );
}

// Day is the last day of a number, small: in the form it has as a graph, without an axis.
export function Day({ values, other, form, hue = "load", warmth, min, max, height = 44 }: { values: Values; other?: Values; form: "area" | "columns" | "line" | "mirror"; hue?: Hue; warmth?: Warmth; min?: number; max?: number; height?: number }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const id = useId().replaceAll(":", "");
  const d = useMemo(() => {
    if (!width || !values.length) return null;
    // A line needs two readings: the first one alone would be a dot in a corner.
    if (form !== "columns" && values.filter((v) => v != null).length < 2) return null;
    if (form === "mirror") {
      const up = extent([values])?.[1] ?? 0;
      const down = extent([other ?? []])?.[1] ?? 0;
      const all = up + down || 1;
      // Each way at least a quarter of the height, or the quiet one is a hair.
      const zero = 1 + Math.min(0.75, Math.max(0.25, up / all)) * (height - 2);
      const k = Math.min((zero - 1) / (up || 1), (height - 1 - zero) / (down || 1));
      const x = (i: number) => ((i + 0.5) / values.length) * width;
      const u = (v: number) => zero - v * k;
      const l = (v: number) => zero + v * k;
      return { zero, up: between(0, values, x, u), upEdge: smooth(values, x, u), down: other ? between(0, other, x, l) : "", downEdge: other ? smooth(other, x, l) : "" };
    }
    if (form === "columns") {
      // As many columns as there is room for at five pixels each, every one the average of its
      // part of the day.
      const n = Math.max(1, Math.min(values.length, Math.floor(width / 5)));
      const each = Array.from({ length: n }, (_, c) => {
        const part = values.slice(Math.floor((c * values.length) / n), Math.max(Math.floor((c * values.length) / n) + 1, Math.floor(((c + 1) * values.length) / n))).filter((v): v is number => v != null);
        return part.length ? part.reduce((a, b) => a + b, 0) / part.length : null;
      });
      const top = Math.max(1e-9, max ?? 0, ...each.map((v) => v ?? 0));
      return { bars: each.map((v, i) => (v === null ? null : { x: (i * width) / n, w: width / n - 2, h: Math.max(1, (v / top) * height) })) };
    }
    const range = extent([values]);
    if (!range) return null;
    let lo = min ?? range[0];
    let hi = max ?? range[1];
    // A number that hardly moves is a flat line in the middle, not a mountain range.
    if (hi - lo < Math.abs(hi) * 0.04) [lo, hi] = [lo - Math.abs(hi) * 0.1 - 0.01, hi + Math.abs(hi) * 0.1 + 0.01];
    const x = (i: number) => ((i + 0.5) / values.length) * width;
    const y = (v: number) => 2 + (1 - (Math.min(hi, Math.max(lo, v)) - lo) / (hi - lo)) * (height - 4);
    return { lo, hi, top: y(hi), foot: y(lo), edge: smooth(values, x, y), area: form === "area" ? between(lo, values, x, y) : "" };
  }, [values, other, width, form, min, max, height]);
  const colour = hue === "heat" ? `url(#${id}-h)` : `var(--${hue})`;
  return (
    <div ref={box} aria-hidden="true" style={{ height }}>
      {d && (
        <svg data-drawing width={width} height={height} className="in-wipe block overflow-visible">
          <defs>
            <Rules id={`${id}-a`} colour={form === "mirror" ? "var(--into)" : hue === "heat" ? "var(--ink-3)" : `var(--${hue})`} />
            <Rules id={`${id}-b`} colour="var(--outof)" />
            {hue === "heat" && "edge" in d && (
              <linearGradient id={`${id}-h`} gradientUnits="userSpaceOnUse" x1={0} x2={0} y1={d.top} y2={d.foot}>
                {heatStops(d.lo!, d.hi!, warmth ?? { low: 15 }).map((c, i) => (
                  <stop key={i} offset={c.at} style={{ stopColor: c.css }} />
                ))}
              </linearGradient>
            )}
          </defs>
          {"bars" in d && d.bars!.map((b, i) => b && <rect key={i} x={b.x} y={height - b.h} width={b.w} height={b.h} style={{ fill: restOf(hue) ?? colour }} opacity={restOf(hue) ? 1 : 0.85} />)}
          {"edge" in d && (
            <>
              {d.area && <path d={d.area} fill={`url(#${id}-a)`} />}
              <path d={d.edge} fill="none" stroke={colour} strokeWidth={1.75} strokeLinejoin="round" />
            </>
          )}
          {"up" in d && (
            <>
              <path d={d.up} fill={`url(#${id}-a)`} />
              <path d={d.upEdge} fill="none" stroke="var(--into)" strokeWidth={1.5} strokeLinejoin="round" />
              <path d={d.down} fill={`url(#${id}-b)`} />
              <path d={d.downEdge} fill="none" stroke="var(--outof)" strokeWidth={1.5} strokeLinejoin="round" />
              <line x1={0} x2={width} y1={Math.round(d.zero!) + 0.5} y2={Math.round(d.zero!) + 0.5} stroke="var(--line-2)" />
            </>
          )}
        </svg>
      )}
    </div>
  );
}

// Two is the last day of two that belong together, on one scale, with what is between them: the air a
// cooling unit gives and the air it takes back.
export function Two({ a, b, height = 48 }: { a: Values; b: Values; height?: number }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const id = useId().replaceAll(":", "");
  const range = extent([a, b]);
  const n = a.length;
  const x = (i: number) => ((i + 0.5) / n) * width;
  const y = (v: number) => 2 + (1 - (v - range![0]) / (range![1] - range![0] || 1)) * (height - 4);
  return (
    <div ref={box} aria-hidden="true" style={{ height }}>
      {width > 0 && range && n > 1 && (
        <svg data-drawing width={width} height={height} className="in-wipe block overflow-visible">
          <defs>
            <Rules id={`${id}-c`} colour="var(--ink-3)" />
          </defs>
          <path d={between(a, b, x, y)} fill={`url(#${id}-c)`} />
          <path d={smooth(a, x, y)} fill="none" stroke="var(--into)" strokeWidth={1.75} strokeLinejoin="round" />
          <path d={smooth(b, x, y)} fill="none" stroke="var(--outof)" strokeWidth={1.75} strokeLinejoin="round" />
        </svg>
      )}
    </div>
  );
}

// The fine upright rules under a line, as in the graphs.
function Rules({ id, colour }: { id: string; colour: string }) {
  return (
    <pattern id={id} width={4} height={4} patternUnits="userSpaceOnUse">
      <rect width={1.5} height={4} style={{ fill: colour }} opacity={0.45} />
    </pattern>
  );
}

// Few is a strip of the parts of a small number of things over a day without names or an axis, for
// a tile: a row for each, its shade how much.
export function Few({ rows, height = 96 }: { rows: { key: string; values: Values }[]; height?: number }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const shapes = useMemo(() => {
    if (!width || !rows.length) return [];
    const h = Math.floor(height / rows.length);
    const css = new Map<string, string>();
    const out = new Map<string, string>();
    rows.forEach((r, n) => {
      const keys = r.values.map((v) => {
        if (v == null) return null;
        const c = shadeOf("load", v / 100);
        css.set(c.key, c.css);
        return c.key;
      });
      for (const [k, d] of cells(keys, 0, width / Math.max(1, keys.length), n * h, h - 2, 0)) out.set(k, (out.get(k) ?? "") + d);
    });
    return [...out].map(([key, d]) => ({ key, d, css: css.get(key)! }));
  }, [rows, width, height]);
  return (
    <div ref={box} aria-hidden="true" className="min-w-0" style={{ height }}>
      {shapes.length > 0 && (
        <svg data-drawing width={width} height={height} className="in-wipe block" shapeRendering="crispEdges">
          {shapes.map((s) => (
            <path key={s.key} d={s.d} style={{ fill: s.css }} />
          ))}
        </svg>
      )}
    </div>
  );
}

// slatsAt is so many upright slats in one shape, the first in the place from; x is where the one in a place begins, and inset
// how far a line is drawn from their edge, for an outline.
const slatsAt = (from: number, n: number, x: (place: number) => number, wide: number, inset: number, high: number) => Array.from({ length: n }, (_, k) => `M${x(from + k) + inset} ${inset}h${wide}v${high}h${-wide}z`).join("");

// Parts is one whole split into its parts, a slat for each thing that is counted, as long as there
// is room for one each: how many there are is seen as well as how they are split. A part that is
// not there yet (planned) is an outline. fill takes the whole width however few they are, beside
// other measures that do; grow takes the height that what it stands in has to spare, up to a point.
export function Parts({ parts, height = 22, fill = false, grow = false }: { parts: { key: string; value: number; label: string; colour: string; hollow?: boolean }[]; height?: number; fill?: boolean; grow?: boolean }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const shown = parts.filter((p) => p.value > 0);
  const each = slats(
    shown.map((p) => p.value),
    Math.floor((width + 2) / 5),
  );
  const n = each.reduce((a, b) => a + b, 0);
  // Few things are not stretched into slabs: a slat is twelve pixels wide at most.
  const w = n ? Math.min(fill ? Infinity : 14, (width + 2) / n) : 0;
  // All of them are as wide, and each begins on a pixel of the screen: between two, the edges of some were
  // brighter than those of others. What is left of the width goes between them, so that the last ends where it does.
  const wide = Math.max(1, Math.floor(w) - 2);
  const x = (place: number) => Math.round(n > 1 ? (place * (n * w - 2 - wide)) / (n - 1) : 0);
  let at = 0;
  return (
    <div ref={box} className={grow ? "relative max-h-24 flex-auto" : ""} style={grow ? { minHeight: height } : { height }} role="img" aria-label={shown.map((p) => `${p.label} ${p.value}`).join(", ")}>
      {width > 0 && (
        <svg data-drawing {...(grow ? { viewBox: `0 0 ${width} ${height}`, preserveAspectRatio: "none" } : { width, height })} className={`in-wipe block ${grow ? "absolute inset-0 size-full" : ""}`}>
          {shown.map((p, i) => {
            const from = at;
            at += each[i]!;
            return (
              <g key={p.key}>
                <title>{`${p.label}: ${p.value}`}</title>
                {/* Under the slats, so that the gaps between them answer to the pointer as well. */}
                <rect x={from * w} width={each[i]! * w} height={height} fill="transparent" />
                {/* One shape for all slats of a part, for what the blocks have one. */}
                {p.hollow ? (
                  <path d={slatsAt(from, each[i]!, x, Math.max(1, wide - 1), 0.5, height - 1)} fill="none" vectorEffect="non-scaling-stroke" style={{ stroke: p.colour }} />
                ) : (
                  <path d={slatsAt(from, each[i]!, x, wide, 0, height)} style={{ fill: p.colour }} />
                )}
              </g>
            );
          })}
        </svg>
      )}
    </div>
  );
}
