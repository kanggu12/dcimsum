// A strip for each of many of a kind over the same time: eight GPUs, twenty sensors, the racks of
// a room. As lines they lie over each other and none can be followed; as rows of colour the one
// that differs stands out at once, and when it began can be read off the axis. The value of each
// stands at the end of its row: the newest, or the one at the pointer.
import { useId, useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import { formatTime, useT } from "../i18n";
import { cells, lastOf, type Values } from "../lib/chart";
import type { Shade } from "../lib/hues";
import { useMatch } from "../lib/match";
import { textWidth } from "../lib/text";
import { ASIDE, FOOT, HEAD, ROOMY, Sweep, TimeAxis, useSweep, useWidth, type Frame } from "./Chart";

// rowOf is how high a row of so many is: a few are tall, many are low, but a name of 11 px always
// fits. tallOf is a strip of so many with its axis, for a graph that stands beside one.
const rowOf = (n: number) => (n <= 4 ? 30 : n <= 8 ? 22 : n <= 14 ? 18 : 16);
export const tallOf = (n: number) => n * rowOf(n) + FOOT;
// besideOf is how high a strip of so many and the graph beside it both are: as high as a graph is, but
// for two rows, which would be slabs.
// Its rows fill it to the pixel: over a rest of a few pixels the axis stood apart from them.
export const besideOf = (n: number) => HEAD + FOOT + n * Math.max(rowOf(n), Math.ceil(((n <= 2 ? 140 : 176) - HEAD - FOOT) / Math.max(1, n)));

// fitting is how many rows a strip so high has room for, with its axis, and how high it is then to the pixel: the graph beside it
// is as high, and the times of both stand in one line.
export function fitting(tall: number, most: number): { rows: number; tall: number } {
  let n = most;
  while (n > 1 && HEAD + FOOT + n * rowOf(n) > tall) n--;
  return { rows: n, tall: HEAD + FOOT + n * Math.max(rowOf(n), Math.floor((tall - HEAD - FOOT) / n)) };
}

// nameW is about how wide the longest of some names is in that column.
export const nameW = (names: string[]) => Math.ceil(Math.max(0, ...names.map((n) => textWidth(n, 6.1))));

// to is where the name of a row leads.
export type Row = { key: string; label: string; values: Values; last?: number | null; mark?: ReactNode; to?: string };

export function Strip({
  title,
  frame,
  rows,
  shade,
  of,
  format,
  at,
  onAt,
  picked,
  onPick,
  mono,
  names,
  onSpan,
  onBack,
  onCell,
  aside,
  tall: beside = 0,
  solid,
}: {
  title: string;
  frame: Frame;
  rows: Row[];
  shade: (v: number, row: Row) => Shade;
  // of says what the shades hang on, such as the limits in the settings: when it changes the rows
  // are coloured again.
  of?: string;
  format: (v: number) => string;
  at: number | null;
  onAt: (i: number | null) => void;
  // picked is the row that is read: its name and value are in full ink.
  picked?: string;
  onPick?: (key: string) => void;
  mono?: boolean;
  // names is how wide the column of the names is at the least, in pixels: for strips one under
  // the other, whose times then stand in one line.
  names?: number;
  // As in a graph (Chart.tsx): a stretch that was dragged out, and the way back from it.
  onSpan?: (from: number, to: number) => void;
  onBack?: () => void;
  // onCell is given the row and the time of a cell that was pressed.
  onCell?: (key: string, from: number, to: number) => void;
  // aside is how wide the column of the values is at the least, where they are words.
  aside?: number;
  // tall is how high it is at the least with its axis, beside a graph of that height: the first row
  // then begins where the highest line of the graph is, and the times of both stand in one line.
  tall?: number;
  // solid leaves no gap between two steps: a state that goes on is one block and not many.
  solid?: boolean;
}) {
  const ctx = useT();
  const { t } = ctx;
  const [box, width] = useWidth<HTMLDivElement>();
  const [frameBox, whole] = useWidth<HTMLDivElement>();
  const id = useId();
  const { count, from, step } = frame;
  // On a narrow window the graph is over it and not beside it: there it begins under its own words,
  // and is as high as its rows are.
  const least = useMatch("(min-width: 1024px)") ? beside : 0;
  const head = least ? HEAD : 0;
  const rowH = Math.max(rowOf(rows.length), Math.floor((least - FOOT - head) / Math.max(1, rows.length)));
  const gapY = rowH >= 22 ? 3 : 2;
  // The axis is where the other graph's is, to the pixel: the rows do not come out even.
  const tall = Math.max(rows.length * rowH, least - FOOT - head);
  const slot = width / count;
  const gap = solid ? 0 : slot >= 8 ? 2 : slot >= 5 ? 1 : 0;
  const shown = at !== null && at < count ? at : null;

  const drawn = useMemo(() => {
    if (!width) return null;
    const css = new Map<string, string>();
    const all = new Map<string, string>();
    rows.forEach((r, n) => {
      const keys = Array.from({ length: count }, (_, i) => {
        const v = r.values[i];
        if (v == null) return null;
        const c = shade(v, r);
        css.set(c.key, c.css);
        return c.key;
      });
      for (const [k, d] of cells(keys, 0, slot, n * rowH, rowH - gapY, gap)) all.set(k, (all.get(k) ?? "") + d);
    });
    return [...all].map(([key, d]) => ({ key, d, css: css.get(key)! }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rows, width, count, rowH, of]);

  const { sweep, handlers } = useSweep({
    frame,
    slot,
    at,
    onAt,
    onSpan,
    onBack,
    onTap: onCell && ((i, y) => {
      const r = rows[Math.floor((y - head) / rowH)];
      if (r) onCell(r.key, from + i * step, from + (i + 1) * step);
    }),
  });
  const time = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
  const line = { height: rowH - gapY, marginBottom: gapY };
  return (
    <div ref={frameBox} className="grid grid-cols-[minmax(0,auto)_minmax(0,1fr)_auto] gap-x-3 text-[11px]">
      <ul className="max-w-[150px] min-w-0" style={{ paddingTop: head, minWidth: names && Math.min(150, names) }}>
        {rows.map((r) => {
          const on = r.key === picked;
          const name = (
            <span className={`flex h-full w-full items-center gap-1.5 ${on ? "font-semibold text-ink" : "text-ink-2"}`}>
              <span className={`truncate ${mono ? "mono text-[11px]" : ""}`} title={r.label}>
                {r.label}
              </span>
              {r.mark}
            </span>
          );
          return (
            <li key={r.key} style={line} className="leading-none">
              {onPick ? (
                <button type="button" role="radio" aria-checked={on} aria-label={r.label} onClick={() => onPick(r.key)} className="block h-full w-full text-left hover:text-ink">
                  {name}
                </button>
              ) : r.to ? (
                <Link to={r.to} className="block h-full w-full hover:underline">
                  {name}
                </Link>
              ) : (
                name
              )}
            </li>
          );
        })}
      </ul>
      <div ref={box} className="min-w-0">
        <svg
          data-drawing
          role="img"
          aria-labelledby={id}
          tabIndex={0}
          width={width || "100%"}
          height={head + tall + FOOT}
          className={`block touch-pan-y overflow-visible outline-offset-4 select-none ${onCell ? "cursor-pointer" : onSpan ? "cursor-crosshair" : ""}`}
          {...handlers}
        >
          <title id={id}>{t("trends.read", { title, from: time(from), to: time(from + step * count) })}</title>
          {drawn && (
            <g transform={head ? `translate(0 ${head})` : undefined}>
              {/* Where nothing was read the row is an empty groove. */}
              {rows.map((r, n) => (
                <rect key={r.key} y={n * rowH} width={width} height={rowH - gapY} fill="var(--track)" opacity={0.45} />
              ))}
              <g className="in-wipe" shapeRendering="crispEdges">
                {drawn.map((c) => (
                  <path key={c.key} d={c.d} style={{ fill: c.css }} />
                ))}
              </g>
              {shown !== null && (
                <rect x={shown * slot - 1} y={-1} width={Math.max(2, slot - gap) + 2} height={tall - gapY + 2} fill="none" stroke="var(--ink)" strokeWidth={1.5} />
              )}
              <Sweep sweep={sweep} slot={slot} top={0} height={tall - gapY} />
              <TimeAxis frame={frame} width={width} y={tall} at={shown} sweep={sweep} />
            </g>
          )}
        </svg>
      </div>
      {/* As wide as the scale beside a graph (ASIDE, less the gap). */}
      <ul className="text-right tabular-nums" style={{ paddingTop: head, minWidth: whole >= ROOMY ? Math.max(ASIDE - 12, aside ?? 0) : undefined }}>
        {rows.map((r) => {
          const v = shown !== null ? r.values[shown] : (r.last ?? lastOf(r.values));
          return (
            <li key={r.key} style={line} className={`flex items-center justify-end leading-none whitespace-nowrap ${r.key === picked ? "font-semibold text-ink" : "text-ink-2"}`}>
              {v == null ? "-" : format(v)}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

// Scale is the key of the colours of strips: from little to much, with the limits where the colour
// changes for good.
export function ScaleKey({ shade, from, to, text, limits = [] }: { shade: (v: number) => Shade; from: number; to: number; text: (v: number) => string; limits?: number[] }) {
  const n = 24;
  return (
    <span className="inline-flex items-center gap-2 text-ink-3">
      <span className="tabular-nums">{text(from)}</span>
      <span aria-hidden="true" data-drawing className="flex h-2.5 gap-px">
        {Array.from({ length: n }, (_, i) => (
          <span key={i} className="h-full w-[3px]" style={{ background: shade(from + ((i + 0.5) / n) * (to - from)).css }} />
        ))}
      </span>
      <span className="tabular-nums">{text(to)}</span>
      {limits.length > 0 && <span className="sr-only">{limits.map(text).join(", ")}</span>}
    </span>
  );
}

// StateKey is the key of strips of states: a block in the colour of each, and its word.
export function StateKey({ items }: { items: { css: string; label: string }[] }) {
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-3">
      {items.map((i) => (
        <li key={i.label} className="flex items-center gap-2">
          <span aria-hidden="true" className="h-2.5 w-2.5 flex-none" style={{ background: i.css }} />
          {i.label}
        </li>
      ))}
    </ul>
  );
}
