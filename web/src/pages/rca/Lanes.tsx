// What went wrong, over its time: a lane for each device with a bar for each of its issues, all on one axis, and a lane of
// what else is recorded. That one thing pulled the others after it is seen here at once. A bar leads to its line in the
// timeline, and the line under the pointer there is a line across the lanes here.
import { useState } from "react";
import { Link } from "react-router";
import { Swatch, TimeAxis, useWidth } from "../../components/Chart";
import { formatTime, useT } from "../../i18n";
import { duration } from "../../lib/facts";
import { faultLine } from "../../lib/health";
import { axisOf, lanesOf, type Entry, type Rca } from "../../lib/rca";

const ROW = 24;
const BAR = 10;
const HEAD = 18;
const FOOT = 20;
// How many devices have a lane before all of them are asked for.
const FEW = 8;

export function Lanes({ rca: r, at, onEntry }: { rca: Rca; at: number | null; onEntry: (id: number) => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [box, width] = useWidth<HTMLDivElement>();
  const [all, setAll] = useState(false);
  const lanes = lanesOf(r);
  if (!lanes.length) return null;
  const shown = all || lanes.length <= FEW + 1 ? lanes : lanes.slice(0, FEW);
  const now = Date.now();
  const axis = axisOf(r, now);
  const names = width < 480 ? 92 : width < 900 ? 130 : 170;
  const plot = Math.max(0, width - names);
  const x = (ms: number) => names + (Math.min(1, Math.max(0, (ms - axis.from) / (axis.to - axis.from))) * plot);
  // What else is recorded: what somebody did or wrote, and the lines of the logs that say something is wrong.
  const records = (r.entries ?? []).filter((e) => !e.hidden && !e.kind.startsWith("issue_") && Date.parse(e.at) >= axis.from && Date.parse(e.at) <= axis.to);
  const lineOf = (issue: number) => (r.entries ?? []).find((e) => e.kind === "issue_opened" && e.said?.issue_id === issue)?.id;
  const rows = shown.length + (records.length ? 1 : 0);
  const height = HEAD + rows * ROW + FOOT;
  const marks = [
    r.noticed_at ? { key: "noticed", ms: Date.parse(r.noticed_at) } : null,
    r.ended_at ? { key: "ended", ms: Date.parse(r.ended_at) } : null,
  ].filter((m) => m !== null);
  // The word of a line stands at its right, or at its left where the plot ends, and that of the end where the two are too near.
  const wordAt = (m: { key: string; ms: number }) => {
    const px = x(m.ms);
    const text = t(`rca.field.${m.key}`);
    const wide = text.length * (locale === "ko" ? 12 : 6.6) + 6;
    const left = px + wide > width;
    return { px, text, left, from: left ? px - wide : px, to: left ? px : px + wide };
  };
  const words = marks.map(wordAt);
  const levels = new Set(shown.flatMap((l) => l.spans.map((s) => s.level)));
  const near = (ms: number) => {
    const best = [...records].sort((a, b) => Math.abs(Date.parse(a.at) - ms) - Math.abs(Date.parse(b.at) - ms))[0];
    if (best) onEntry(best.id);
  };
  return (
    <div>
      <div className="mb-2 flex flex-wrap items-baseline gap-x-5 gap-y-1">
        <h2>{t("rca.lanes")}</h2>
        <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">
          {levels.has("critical") && (
            <li className="flex items-center gap-2">
              <Swatch colour="var(--bad-dot)" /> {t("rca.lanes.critical")}
            </li>
          )}
          {levels.has("warning") && (
            <li className="flex items-center gap-2">
              <Swatch colour="var(--warn-dot)" /> {t("rca.lanes.warning")}
            </li>
          )}
        </ul>
      </div>
      <div ref={box} className="relative" style={{ height }}>
        {plot > 0 && (
          <>
            <svg data-drawing width={width} height={height} className="absolute inset-0 block overflow-visible" aria-hidden="true">
              {Array.from({ length: rows }, (_, i) => {
                const y = HEAD + i * ROW + ROW / 2 + 0.5;
                return <line key={i} x1={names} x2={width} y1={y} y2={y} stroke="var(--line)" />;
              })}
              {words.map((w, i) => (
                <g key={marks[i]!.key}>
                  <line x1={Math.round(w.px) + 0.5} x2={Math.round(w.px) + 0.5} y1={HEAD - 4} y2={height - FOOT} stroke="var(--ink-3)" strokeDasharray="3 3" />
                  {!words.slice(i + 1).some((o) => o.from < w.to && o.to > w.from) && (
                    <text x={w.px + (w.left ? -4 : 4)} y={11} textAnchor={w.left ? "end" : "start"} className="fill-[var(--ink-2)] text-[11px]">
                      {w.text}
                    </text>
                  )}
                </g>
              ))}
              {at !== null && at >= axis.from && at <= axis.to && <line x1={Math.round(x(at)) + 0.5} x2={Math.round(x(at)) + 0.5} y1={HEAD - 4} y2={height - FOOT} stroke="var(--accent)" />}
              <TimeAxis frame={{ from: axis.from, step: (axis.to - axis.from) / 100, count: 100 }} width={plot} y={height - FOOT} at={null} x0={names} />
            </svg>
            {shown.map((l, i) => (
              <div key={l.key} className="absolute inset-x-0" style={{ top: HEAD + i * ROW, height: ROW }}>
                <span className="absolute inset-y-0 left-0 flex items-center pr-3" style={{ width: names }}>
                  {l.device ? (
                    <Link to={`/devices/${l.device}`} className="truncate hover:underline">
                      {l.name}
                    </Link>
                  ) : (
                    <span className="truncate text-ink-2">{l.name}</span>
                  )}
                </span>
                {l.spans.map((s) => {
                  const left = x(s.from);
                  const right = x(s.to ?? axis.to);
                  const line = lineOf(s.id);
                  const said = `${l.name}: ${s.issue ? faultLine(t, locale, s.issue) : ""}\n${formatTime(ctx, new Date(s.from).toISOString())} ~ ${s.to ? formatTime(ctx, new Date(s.to).toISOString()) : t("rca.not_over")}, ${duration(locale, ((s.to ?? now) - s.from) / 1000)}`;
                  return (
                    <button
                      key={s.id}
                      type="button"
                      className="lane-bar absolute"
                      data-level={s.level}
                      data-open={s.to ? undefined : ""}
                      style={{ left: Math.min(left, width - 4), width: Math.max(4, right - left), top: (ROW - BAR) / 2, height: BAR }}
                      aria-label={said.replace("\n", ", ")}
                      title={said}
                      disabled={!line}
                      onClick={() => line && onEntry(line)}
                    />
                  );
                })}
              </div>
            ))}
            {records.length > 0 && (
              <div className="absolute inset-x-0" style={{ top: HEAD + shown.length * ROW, height: ROW }}>
                <span className="absolute inset-y-0 left-0 flex items-center pr-3 text-ink-3" style={{ width: names }}>
                  {t("rca.lanes.records")}
                </span>
                {/* One line for each, and the nearest of them for a press anywhere in the lane: they are narrower than a finger.
                    The same lines are in the timeline, for the keyboard. */}
                <div
                  aria-hidden="true"
                  data-drawing
                  className="absolute inset-y-0 cursor-pointer"
                  style={{ left: names, width: plot }}
                  onClick={(e) => near(axis.from + ((e.clientX - e.currentTarget.getBoundingClientRect().left) / plot) * (axis.to - axis.from))}
                >
                  {records.map((e) => (
                    <span key={e.id} className="absolute w-[2px]" style={{ left: Math.min(plot - 2, x(Date.parse(e.at)) - names), top: 6, height: ROW - 12, background: toneOf(e) }} />
                  ))}
                </div>
              </div>
            )}
          </>
        )}
      </div>
      {lanes.length > FEW + 1 && (
        <button type="button" className="btn btn-quiet btn-sm mt-1 -ml-2" onClick={() => setAll(!all)} aria-expanded={all}>
          {all ? t("rca.lanes.less") : t("rca.lanes.more", { n: lanes.length - FEW })}
        </button>
      )}
    </div>
  );
}

// What somebody marked or wrote is in the accent, what a log calls bad in the colour of that, and all else in silver.
const toneOf = (e: Entry) => (e.pinned || e.kind === "note" ? "var(--accent)" : e.level === "critical" ? "var(--bad-dot)" : e.level === "warning" ? "var(--warn-dot)" : "var(--ink-3)");
