// Skeletons: while a page waits for the server, soft blocks stand where its parts will be, so a
// reload or a first visit shows the page's shape at once and nothing jumps when it comes. The
// light passing over them is app.css's .skeleton; what replaces them fades in (.arrive).
import type { CSSProperties } from "react";
import { useT } from "../i18n";

// Sk is one block. w and h are CSS lengths; a number is pixels.
export function Sk({ w = "100%", h = 12, r, className = "", style }: { w?: number | string; h?: number | string; r?: number | string; className?: string; style?: CSSProperties }) {
  return <span aria-hidden="true" className={`skeleton ${className}`} style={{ width: w, height: h, borderRadius: r, ...style }} />;
}

// Widths that differ from row to row and column to column, so the rows read as text and not
// as a grid of bars; fixed, so a reload draws the same shape.
const widths = [72, 56, 84, 64, 48, 78, 60, 88, 52, 70];
const width = (row: number, col: number) => `${widths[(row * 3 + col * 7) % widths.length]}%`;

// SkeletonRows fills a table's body while its rows are on their way: rows as tall as real ones,
// a block in each cell. Put it in the <tbody> for as long as the query has no data.
export function SkeletonRows({ cols, rows = 8 }: { cols: number; rows?: number }) {
  const { t } = useT();
  return (
    <>
      {Array.from({ length: rows }, (_, r) => (
        <tr key={r} aria-hidden={r > 0 ? "true" : undefined}>
          {Array.from({ length: cols }, (_, c) => (
            <td key={c}>
              {/* The first cell says it, once, for a screen reader. */}
              {r === 0 && c === 0 && <span className="sr-only">{t("loading")}</span>}
              <Sk w={width(r, c)} h={10} className="max-w-[220px]" />
            </td>
          ))}
        </tr>
      ))}
    </>
  );
}

// SkeletonHead is a page's heading while it waits: the title and the line of facts under it.
export function SkeletonHead() {
  return (
    // As tall as PageHead: the title's 32 px line, and the 20 px line of facts 4 px under it.
    <div className="pt-6 pb-4">
      <div className="flex h-8 items-center">
        <Sk w={220} h={24} r={10} />
      </div>
      <div className="mt-1 flex h-5 items-center">
        <Sk w={300} h={10} />
      </div>
    </div>
  );
}

// SkeletonPanel is a panel of lines: a heading, then rows of text.
export function SkeletonPanel({ lines = 5, className = "" }: { lines?: number; className?: string }) {
  return (
    <div className={`panel p-5 ${className}`}>
      <Sk w={140} h={14} />
      <div className="mt-4 flex flex-col gap-3">
        {Array.from({ length: lines }, (_, i) => (
          <Sk key={i} w={width(i, 1)} h={10} />
        ))}
      </div>
    </div>
  );
}

// SkeletonPage is a whole page while it waits: its heading and the panels a page of its kind
// has. table: one panel of rows (a list); cards: a grid of cards (rooms, tiles); detail: a wide
// panel beside a narrow one (a device, a rack).
export function SkeletonPage({ kind = "table", cols = 6 }: { kind?: "table" | "cards" | "detail"; cols?: number }) {
  const { t } = useT();
  return (
    <div role="status" aria-live="polite">
      <span className="sr-only">{t("loading")}</span>
      <SkeletonHead />
      {kind === "table" && (
        <div className="panel">
          <table className="table">
            <thead>
              <tr>
                {Array.from({ length: cols }, (_, c) => (
                  <th key={c}>
                    <Sk w={c === 0 ? 80 : 56} h={8} />
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              <SkeletonRows cols={cols} rows={10} />
            </tbody>
          </table>
        </div>
      )}
      {kind === "cards" && (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          {Array.from({ length: 4 }, (_, i) => (
            <div key={i} className="panel flex flex-col gap-3 p-5">
              <Sk w="45%" h={14} />
              <Sk w="30%" h={10} />
              <Sk h={88} r={12} className="mt-2" />
            </div>
          ))}
        </div>
      )}
      {kind === "detail" && (
        <div className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <SkeletonPanel lines={8} />
          <SkeletonPanel lines={5} />
        </div>
      )}
    </div>
  );
}
