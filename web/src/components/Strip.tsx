// A strip for each of many of a kind over the same time: eight GPUs, twenty sensors, the racks of
// a room. As lines they lie over each other and none can be followed; as rows of colour the one
// that differs stands out at once, and when it began can be read off the axis. The value of each
// stands at the end of its row: the newest, or the one at the pointer.
import { useId, useMemo, type ReactNode } from "react";
import { formatTime, useT } from "../i18n";
import { cells, lastOf, type Values } from "../lib/chart";
import type { Shade } from "../lib/hues";
import { textWidth } from "../lib/text";
import { ASIDE, FOOT, ROOMY, TimeAxis, useWidth, type Frame } from "./Chart";

// rowOf is how high a row of so many is: a few are tall, many are low, but a name of 11 px always
// fits. tallOf is a strip of so many with its axis, for a graph that stands beside one.
const rowOf = (n: number) => (n <= 4 ? 30 : n <= 8 ? 22 : n <= 14 ? 18 : 16);
export const tallOf = (n: number) => n * rowOf(n) + FOOT;

// nameW is about how wide the longest of some names is in that column.
export const nameW = (names: string[]) => Math.ceil(Math.max(0, ...names.map((n) => textWidth(n, 6.1))));

export type Row = { key: string; label: string; values: Values; last?: number | null; mark?: ReactNode };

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
}) {
  const ctx = useT();
  const { t } = ctx;
  const [box, width] = useWidth<HTMLDivElement>();
  const [frameBox, whole] = useWidth<HTMLDivElement>();
  const id = useId();
  const { count, from, step } = frame;
  const rowH = rowOf(rows.length);
  const gapY = rowH >= 22 ? 3 : 2;
  const tall = rows.length * rowH;
  const slot = width / count;
  const gap = slot >= 8 ? 2 : slot >= 5 ? 1 : 0;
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

  const pick = (clientX: number, el: Element) => {
    const i = Math.floor((clientX - el.getBoundingClientRect().left) / slot);
    onAt(i < 0 || i >= count ? null : i);
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    const by = { ArrowLeft: -1, ArrowRight: 1, PageUp: -12, PageDown: 12 }[e.key];
    if (by) {
      e.preventDefault();
      onAt(Math.max(0, Math.min(count - 1, (at ?? count) + by)));
    } else if (e.key === "Escape" && at !== null) {
      e.stopPropagation();
      onAt(null);
    }
  };
  const time = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
  const line = { height: rowH - gapY, marginBottom: gapY };
  return (
    <div ref={frameBox} className="grid grid-cols-[minmax(0,auto)_minmax(0,1fr)_auto] gap-x-3 text-[11px]">
      <ul className="max-w-[150px] min-w-0" style={{ minWidth: names && Math.min(150, names) }}>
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
          height={tall + FOOT}
          className="block touch-pan-y outline-offset-4"
          onPointerMove={(e) => pick(e.clientX, e.currentTarget)}
          onPointerDown={(e) => pick(e.clientX, e.currentTarget)}
          onPointerLeave={() => onAt(null)}
          onKeyDown={onKeyDown}
          onBlur={() => onAt(null)}
        >
          <title id={id}>{t("trends.read", { title, from: time(from), to: time(from + step * count) })}</title>
          {drawn && (
            <>
              {/* Where nothing was read the row is an empty groove. */}
              {rows.map((r, n) => (
                <rect key={r.key} y={n * rowH} width={width} height={rowH - gapY} fill="var(--track)" opacity={0.45} />
              ))}
              <g className="wipe" shapeRendering="crispEdges">
                {drawn.map((c) => (
                  <path key={c.key} d={c.d} style={{ fill: c.css }} />
                ))}
              </g>
              {shown !== null && (
                <rect x={shown * slot - 1} y={-1} width={Math.max(2, slot - gap) + 2} height={tall - gapY + 2} fill="none" stroke="var(--ink)" strokeWidth={1.5} />
              )}
              <TimeAxis frame={frame} width={width} y={tall} at={shown} />
            </>
          )}
        </svg>
      </div>
      {/* As wide as the scale beside a graph (ASIDE, less the gap). */}
      <ul className="text-right tabular-nums" style={{ minWidth: whole >= ROOMY ? ASIDE - 12 : undefined }}>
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
