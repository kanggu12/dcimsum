// The time the graphs of a page are of, in one row over all of them: the last hours or days, a step
// back and forward, twice as long, a stretch by its two ends, and what to hold it against. The same is
// done in a graph itself, by dragging out what to look at (Chart.tsx).
import { CalendarRange, ChevronLeft, ChevronRight, ZoomOut } from "lucide-react";
import { useCallback, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { formatTime, useT } from "../i18n";
import { readTime, wallOf } from "../lib/quiet";
import { comparable, ends, isOwn, moved, named, presets, readRange, wider, writeRange, zoomed, type Compared, type Preset, type Range } from "../lib/range";
import { Drop } from "./Drop";
import { Segmented } from "./Fields";

// useRange is the time in the address of the page. A stretch of its own is a step in the browser's
// history, so that Back is the way out of a zoom; from one preset to the next is none.
export function useRange(usual: Preset = "24") {
  const [params, setParams] = useSearchParams();
  const range = readRange(params, usual);
  const set = useCallback(
    (r: Range) => setParams((p) => writeRange(p, r, usual), { replace: !isOwn(r) && !hasOwn(params), preventScrollReset: true }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [setParams, usual, params],
  );
  const compared = (params.get("vs") === "day" || params.get("vs") === "week" ? params.get("vs") : null) as Compared | null;
  const setCompared = (c: Compared | null) =>
    setParams(
      (p) => {
        const n = new URLSearchParams(p);
        if (c) n.set("vs", c);
        else n.delete("vs");
        return n;
      },
      { replace: true, preventScrollReset: true },
    );
  return {
    range,
    set,
    // What a stretch cannot be held against is not: a month against the week before shows most of it twice.
    compared: compared && comparable(range).includes(compared) ? compared : null,
    setCompared,
    onSpan: (from: number, to: number) => set(zoomed(range, from, to)),
    onBack: isOwn(range) ? () => set({ hours: range.hours }) : undefined,
    key: isOwn(range) ? `${range.from}-${range.to}` : range.hours,
  };
}

// hasOwn is whether an address has a stretch of its own in it.
const hasOwn = (p: URLSearchParams) => p.has("from");

export type Ranged = ReturnType<typeof useRange>;

// useSpanWords writes a stretch as the axes of the graphs write times: the day of its end only where it
// is another, and the years where one of them is not this year.
function useSpanWords() {
  const ctx = useT();
  return (from: number, to: number) => {
    const [a, b, now] = [from, to, Date.now()].map((ms) => wallOf(new Date(ms), ctx.tz)) as [string, string, string];
    if (a.slice(0, 4) !== now.slice(0, 4) || b.slice(0, 4) !== now.slice(0, 4)) return `${a} ~ ${a.slice(0, 10) === b.slice(0, 10) ? b.slice(11) : b}`;
    const say = (ms: number) => formatTime(ctx, new Date(ms).toISOString());
    return `${say(from)} ~ ${a.slice(0, 10) === b.slice(0, 10) ? b.slice(11) : say(to)}`;
  };
}

export function TimeBar({ ranged, compare, options = presets }: { ranged: Ranged; compare?: boolean; options?: readonly Preset[] }) {
  const { t } = useT();
  const words = useSpanWords();
  const { range, set, compared, setCompared } = ranged;
  const own = isOwn(range);
  const [from, to] = ends(range);
  const against = comparable(range);
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5" role="group" aria-label={t("trends.range")}>
      {/* None is on while a stretch of its own is shown, and a press on any is the way back. */}
      <Segmented<Preset | "own"> value={own ? "own" : range.hours} options={options.map((r) => ({ value: r, label: t(`trends.${r}`) }))} onChange={(v) => v !== "own" && set({ hours: v })} label={t("trends.range")} />
      {/* The first sign, and not the edge of its button, stands under the words over it, and the last
          one as far from what comes after as the first from what is before. */}
      <span className="-mr-1 -ml-[9px] flex items-center gap-0.5">
        {/* On a phone its tone would be 7 px from the edge of the pane, a line beside a line. */}
        <button type="button" className="btn btn-quiet btn-icon btn-sm max-sm:!bg-transparent" onClick={() => set(moved(range, -1))} aria-label={t("range.back")} title={t("range.back")}>
          <ChevronLeft size={16} />
        </button>
        <Drop
          name={t("range.pick")}
          title={own ? undefined : t("range.pick")}
          className={own ? "btn-sm" : "btn-icon btn-sm"}
          button={
            <>
              <CalendarRange size={14} />
              {own && <span className="tabular-nums">{words(from, to)}</span>}
            </>
          }
        >
          {(close) => <Pick range={range} onPick={(r) => (set(r), close())} />}
        </Drop>
        <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={!own || to >= Date.now() - 60_000} onClick={() => set(moved(range, 1))} aria-label={t("range.forward")} title={t("range.forward")}>
          <ChevronRight size={16} />
        </button>
        <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => set(wider(range))} aria-label={t("range.wider")} title={t("range.wider")}>
          <ZoomOut size={14} />
        </button>
      </span>
      {compare && against.length > 0 && (
        <span className="flex items-center gap-2.5">
          {/* As far in as the words of the choices over it on a phone. */}
          <span className="ml-0.5 text-ink-3">{t("range.against")}</span>
          <Segmented<Compared | "none">
            value={compared ?? "none"}
            options={[{ value: "none" as const, label: t("range.none") }, ...against.map((c) => ({ value: c, label: t(`range.${c}`) }))]}
            onChange={(v) => setCompared(v === "none" ? null : v)}
            label={t("range.against")}
          />
        </span>
      )}
    </div>
  );
}

// TimeFilter is the same choice as one field of a list's filters, with all times as its first line.
export function TimeFilter({ range, onChange }: { range: Range | null; onChange: (r: Range | null) => void }) {
  const { t } = useT();
  const words = useSpanWords();
  const word = range && isOwn(range) ? words(range.from, range.to) : range ? t(range.hours === "24" ? "range.24h" : range.hours === "168" ? "range.7d" : `trends.${range.hours}`) : t("range.any");
  return (
    <Drop
      name={t("range.pick")}
      field
      button={
        <>
          <CalendarRange size={14} className="flex-none text-ink-3" />
          <span className="truncate tabular-nums">{word}</span>
        </>
      }
    >
      {(close) => (
        <Pick range={range ?? { hours: "24" }} onPick={(r) => (onChange(r), close())}>
          {([null, "24", "168"] as const).map((h) => (
            <button key={h ?? "any"} type="button" className="drop-row w-full pl-3 text-left" onClick={() => (onChange(h ? { hours: h } : null), close())}>
              {t(h === null ? "range.any" : h === "24" ? "range.24h" : "range.7d")}
            </button>
          ))}
        </Pick>
      )}
    </Drop>
  );
}

// Pick is a stretch by its name or by its two ends, in the time zone of the server room as all times are.
function Pick({ range, onPick, children }: { range: Range; onPick: (r: Range) => void; children?: ReactNode }) {
  const { t, tz } = useT();
  const [from, to] = ends(range);
  const [a, setA] = useState(() => wallOf(new Date(from), tz));
  const [b, setB] = useState(() => wallOf(new Date(to), tz));
  const [tried, setTried] = useState(false);
  const read = (s: string) => readTime(s, tz, new Date(0));
  const [start, end] = [read(a), read(b)];
  const good = !!start && !!end && start < end && start.getTime() < Date.now();
  const error = good ? "" : !start || !end ? t("range.error.time") : start >= end ? t("range.error.order") : t("range.error.future");
  const field = (id: string, label: string, value: string, set: (v: string) => void, wrong: boolean) => (
    <label className="grid gap-1" htmlFor={id}>
      <span className="text-ink-3">{label}</span>
      <input id={id} className="field w-full tabular-nums" value={value} onChange={(e) => set(e.target.value)} placeholder="2026-12-24 18:00" autoComplete="off" spellCheck={false} aria-invalid={tried && wrong} />
    </label>
  );
  return (
    <>
      <div className="drop-rows">
        {children}
        {named(tz).map((n) => (
          <button key={n.key} type="button" className="drop-row w-full pl-3 text-left" onClick={() => onPick({ hours: range.hours, from: n.from, to: n.to })}>
            {t(`range.${n.key}`)}
          </button>
        ))}
      </div>
      <form
        className="grid gap-2.5 border-t border-line px-3 pt-2.5 pb-3"
        onSubmit={(e) => {
          e.preventDefault();
          setTried(true);
          if (good) onPick(zoomed(range, start!.getTime(), end!.getTime()));
        }}
      >
        {field("range-from", t("range.from"), a, setA, !start || (!!end && start >= end))}
        {field("range-to", t("range.to"), b, setB, !end || (!!start && start >= end))}
        {tried && error && (
          <p className="text-bad" role="alert">
            {error}
          </p>
        )}
        <button type="submit" className="btn btn-primary justify-center">
          {t("range.show")}
        </button>
      </form>
    </>
  );
}
