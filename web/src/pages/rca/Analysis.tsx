// What all the reports come to: how often and how badly things went wrong month by month, by what causes, how long it took,
// whether what was to be done was done, and what was in more than one of them.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router";
import { ask } from "../../api/ask";
import { Empty, ErrorNote, PageHead } from "../../components/Bits";
import { Swatch, useWidth } from "../../components/Chart";
import { Segmented } from "../../components/Fields";
import { SkText, SkeletonPanel } from "../../components/Skeleton";
import { monthYear } from "../../components/WarrantyMonths";
import { formatNumber, useT } from "../../i18n";
import { scale } from "../../lib/chart";
import { duration, numberText } from "../../lib/facts";
import { faultName } from "../../lib/health";
import { severities, type Severity } from "../../lib/rca";
import { timeWriter } from "../../lib/writers";
import type { S } from "../../api/client";
import { CauseKind, RcaTabs } from "./bits";

type Analysis = S["RCAAnalysis"];
const spans = [6, 12, 24] as const;

export function RcaAnalysis() {
  const { t, locale } = useT();
  const [params, setParams] = useSearchParams();
  const months = spans.find((n) => String(n) === params.get("months")) ?? 12;
  const q = useQuery({ ...ask.rcaAnalysis({ months }), placeholderData: keepPreviousData });
  const a = q.data;
  return (
    <>
      <PageHead
        title={t("rca.title")}
        facts={a ? <span>{[a.months[0], a.months.at(-1)].map((m) => m && monthYear(m.month, locale)).join(" ~ ")}</span> : !q.error && <SkText w={150} />}
        actions={
          <Segmented<string>
            label={t("rca.an.span")}
            value={String(months)}
            onChange={(v) => {
              const next = new URLSearchParams(params);
              if (v === "12") next.delete("months");
              else next.set("months", v);
              setParams(next, { replace: true });
            }}
            options={spans.map((n) => ({ value: String(n), label: t("rca.an.months", { n }) }))}
          />
        }
      />
      <RcaTabs />
      {q.error && !a ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : !a ? (
        <>
          <SkeletonPanel lines={2} className="mb-4" />
          <div className="grid gap-4 lg:grid-cols-2">
            <SkeletonPanel lines={7} />
            <SkeletonPanel lines={7} />
          </div>
        </>
      ) : a.reports === 0 ? (
        <div className="panel">
          <Empty of="calm" title={t("rca.an.none")} />
        </div>
      ) : (
        <div className={q.isPlaceholderData ? "opacity-60 transition-opacity" : ""}>
          <Figures of={a} />
          <div className="grid gap-4 lg:grid-cols-2">
            <ByMonth of={a} />
            <ByCause of={a} />
          </div>
          <Repeats of={a} />
        </div>
      )}
    </>
  );
}

function Figures({ of: a }: { of: Analysis }) {
  const { t, locale } = useT();
  const list = [
    { key: "reports", label: t("rca.an.reports"), value: formatNumber(locale, a.reports), sub: a.reports > (a.states["done"] ?? 0) ? t("rca.unfinished", { n: a.reports - (a.states["done"] ?? 0) }) : "" },
    { key: "lasted", label: t("rca.an.lasted"), value: a.lasted_s != null && duration(locale, a.lasted_s), title: t("rca.an.typical") },
    { key: "noticed", label: t("rca.an.noticed"), value: a.noticed_s != null && duration(locale, a.noticed_s), title: t("rca.an.typical") },
    { key: "down", label: t("rca.down"), value: a.down_s > 0 && duration(locale, a.down_s), title: t("rca.down.hint") },
    { key: "in_time", label: t("rca.an.in_time"), value: a.done_due > 0 && `${numberText(locale, (a.in_time / a.done_due) * 100, 0)}%`, sub: a.done_due > 0 ? t("rca.an.in_time.of", { n: a.in_time, total: a.done_due }) : "" },
    { key: "left", label: t("rca.an.left"), value: formatNumber(locale, a.open), sub: a.late > 0 ? t("rca.an.late", { n: a.late }) : "", bad: a.late > 0, to: "/rca/actions" },
  ];
  return (
    <section className="panel mb-4">
      <dl className="grid grid-cols-2 gap-x-5 gap-y-4 px-4 pt-4 pb-3.5 sm:grid-cols-3 sm:px-5 xl:grid-cols-6">
        {list.map((f, i) => (
          <div key={f.key} data-figure={f.key} className="min-w-0" title={f.title}>
            <dt className="text-ink-2">{f.label}</dt>
            <dd>
              <span className={`readout flex h-9 items-baseline pt-1 text-[19px] leading-8 min-[400px]:text-[22px] whitespace-nowrap ${i === 0 ? "readout-lead" : ""}`}>
                {f.value ? f.to ? <Link to={f.to} className="hover:underline">{f.value}</Link> : <span>{f.value}</span> : <span className="font-sans text-[13px] font-normal text-ink-3">-</span>}
              </span>
              <span className={`block min-h-[18px] text-xs leading-[18px] ${f.bad ? "text-bad" : "text-ink-3"}`}>{f.sub}</span>
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

const PAINT: Record<Severity, string> = { critical: "var(--bad-dot)", major: "var(--warn-dot)", minor: "var(--off-dot)" };
const TALL = 216;
const HEAD = 20;
const FOOT = 38;

// ByMonth are the reports of each month on top of each other by how bad they were, the worst on the ground, where they can be
// compared from month to month.
function ByMonth({ of: a }: { of: Analysis }) {
  const { t, locale } = useT();
  const [box, width] = useWidth<HTMLDivElement>();
  const order = severities.toReversed();
  const all = (m: Analysis["months"][number]) => m.critical + m.major + m.minor;
  const { ticks, max } = scale([0, Math.max(3, ...a.months.map(all))], { from0: true, steps: 3 });
  const whole = ticks.filter((v) => Number.isInteger(v));
  const gutter = 24;
  const plot = Math.max(0, width - gutter);
  const slot = plot / Math.max(1, a.months.length);
  const wide = Math.round(Math.min(36, slot - Math.max(4, slot * 0.36)));
  const floor = TALL - FOOT;
  const y = (n: number) => Math.round(HEAD + (1 - n / max) * (floor - HEAD));
  const every = slot < 20 ? 3 : slot < 30 ? 2 : 1;
  const name = (m: string) => {
    const [year, n] = m.split("-").map(Number);
    return slot < 34 ? String(n) : timeWriter(locale, { month: "short" }).format(new Date(year!, n! - 1, 1));
  };
  const has = new Set(order.filter((s) => a.months.some((m) => m[s] > 0)));
  const said = (m: Analysis["months"][number]) => [monthYear(m.month, locale), ...order.filter((s) => m[s] > 0).map((s) => `${t(`rca.severity.${s}`)}: ${m[s]}`), ...(all(m) ? [] : ["0"])].join("\n");
  return (
    <section className="panel flex flex-col" aria-label={t("rca.an.by_month")}>
      <div className="pane-head flex-wrap gap-y-1">
        <h2 className="mr-auto">{t("rca.an.by_month")}</h2>
        <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">
          {order
            .filter((s) => has.has(s))
            .map((s) => (
              <li key={s} className="flex items-center gap-2">
                <Swatch colour={PAINT[s]} /> {t(`rca.severity.${s}`)}
              </li>
            ))}
        </ul>
      </div>
      <div className="px-4 pb-5 sm:px-5">
        <div ref={box} className="relative" style={{ height: TALL }}>
          {plot > 0 && (
            <svg data-drawing width={width} height={TALL} className="block overflow-visible" aria-hidden="true">
              {whole.map((v) => (
                <g key={v}>
                  <line x1={0} x2={plot} y1={y(v) + 0.5} y2={y(v) + 0.5} stroke={v ? "var(--line)" : "var(--line-2)"} strokeDasharray={v ? "1 7" : undefined} />
                  <text x={plot + 10} y={y(v) + 4} className="fill-[var(--ink-3)] text-[11px] tabular-nums">
                    {v}
                  </text>
                </g>
              ))}
              {a.months.map((m, i) => {
                let sum = 0;
                const x = Math.round(i * slot + (slot - wide) / 2);
                const mid = (i + 0.5) * slot;
                return (
                  <g key={m.month}>
                    {order.map((s) => {
                      if (!m[s]) return null;
                      const foot = y(sum);
                      sum += m[s];
                      // A line of the ground between two of them.
                      const top = y(sum);
                      return <rect key={s} x={x} y={top} width={wide} height={Math.max(1, foot - top - (sum > m[s] ? 2 : 0))} fill={PAINT[s]} />;
                    })}
                    {sum > 0 && (
                      <text x={mid} y={y(sum) - 6} textAnchor="middle" className="fill-[var(--ink-2)] text-[11px] tabular-nums">
                        {sum}
                      </text>
                    )}
                    {i % every === 0 && (
                      <text x={mid} y={floor + 17} textAnchor="middle" className="fill-[var(--ink-3)] text-xs">
                        {name(m.month)}
                      </text>
                    )}
                    {(i === 0 || m.month.endsWith("-01")) && !(i === 0 && slot < 34 && a.months[1]?.month.endsWith("-01")) && (
                      <text x={mid} y={TALL - 3} textAnchor="middle" className="fill-[var(--ink-3)] text-[11px]">
                        {m.month.slice(0, 4)}
                      </text>
                    )}
                  </g>
                );
              })}
            </svg>
          )}
          {plot > 0 && (
            <ul className="absolute inset-y-0 left-0 grid" style={{ width: plot, gridTemplateColumns: `repeat(${a.months.length}, minmax(0, 1fr))` }}>
              {a.months.map((m) => (
                <li key={m.month} title={said(m)} className="hover:bg-[var(--hover)]">
                  <span className="sr-only">{said(m).replaceAll("\n", ", ")}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </section>
  );
}

// ByCause is in how many reports each kind of cause was, and in how many of them as the root. A line leads to those reports.
function ByCause({ of: a }: { of: Analysis }) {
  const { t } = useT();
  const most = Math.max(1, ...a.causes.map((c) => c.reports));
  const others = a.causes.some((c) => c.reports > c.root);
  return (
    <section className="panel flex flex-col" aria-label={t("rca.an.by_cause")}>
      <div className="pane-head flex-wrap gap-y-1">
        <h2 className="mr-auto">{t("rca.an.by_cause")}</h2>
        {a.causes.length > 0 && (
          <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">
            <li className="flex items-center gap-2">
              <Swatch colour="var(--data)" /> {t("rca.an.as_root")}
            </li>
            {others && (
              <li className="flex items-center gap-2">
                <Swatch colour="var(--off-dot)" /> {t("rca.an.as_other")}
              </li>
            )}
          </ul>
        )}
      </div>
      {a.causes.length === 0 ? (
        <p className="px-4 pb-5 text-ink-2 sm:px-5">{t("rca.no_cause")}</p>
      ) : (
        <ul className="flex flex-col pb-2.5 lg:pb-3.5">
          {a.causes.map((c) => (
            <li key={c.kind}>
              <Link to={`/rca?cause=${c.kind}`} className="grid min-h-9 grid-cols-[120px_minmax(0,1fr)_28px] items-center gap-3 px-4 hover:bg-[var(--hover)] sm:px-5">
                <CauseKind of={c.kind} />
                <span data-drawing aria-hidden="true" className="flex h-2.5 gap-[2px]">
                  {c.root > 0 && <span className="bg-[var(--data)]" style={{ width: `${(c.root / most) * 100}%` }} />}
                  {c.reports > c.root && <span className="bg-[var(--off-dot)]" style={{ width: `${((c.reports - c.root) / most) * 100}%` }} />}
                </span>
                <span className="text-right font-medium tabular-nums">{c.reports}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

// Repeats is what was in more than one report, those that were in most first: what was done about them did not do.
function Repeats({ of: a }: { of: Analysis }) {
  const { t } = useT();
  return (
    <section className="panel mt-4 overflow-clip" aria-label={t("rca.an.repeats")} data-lit={a.repeats.length ? "warn" : undefined}>
      <div className="pane-head">
        <h2>{t("rca.an.repeats")}</h2>
        {a.repeats.length > 0 && <span className="text-ink-3 tabular-nums">{a.repeats.length}</span>}
      </div>
      {a.repeats.length === 0 ? (
        <p className="px-4 pb-5 text-ink-2 sm:px-5">{t("rca.an.repeats.none")}</p>
      ) : (
        <ul className="pb-1">
          {a.repeats.map((r) => (
            <li key={`${r.what} ${r.device_id ?? ""} ${r.code} ${r.name}`} className="grid gap-x-5 gap-y-1 border-t border-line-soft px-4 py-2.5 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] sm:px-5">
              <span className="flex min-w-0 items-baseline gap-2.5">
                <span className="min-w-0 font-medium [overflow-wrap:anywhere]">{r.device_id ? <Link to={`/devices/${r.device_id}`} className="hover:underline">{r.name}</Link> : r.what === "issue" ? faultName(t, r.code) : r.name}</span>
                <span className="flex-none text-ink-3">{t(`rca.an.what.${r.what}`)}</span>
                <span className="ml-auto flex-none tabular-nums">{t("rca.count", { n: r.reports.length })}</span>
              </span>
              <span className="flex min-w-0 flex-col gap-1">
                {r.reports.map((x) => (
                  <Link key={x.id} to={`/rca/${x.id}`} className="min-w-0 text-ink-2 hover:text-ink hover:underline [overflow-wrap:anywhere]">
                    {x.name}
                  </Link>
                ))}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
