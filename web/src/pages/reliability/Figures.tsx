// The figures of some time: for how much of it the devices were there, what is left of what they may be down for, how long
// an issue took until it was over and until somebody knew of it, and how long a device runs between two.
import type { ReactNode } from "react";
import { formatNumber, useT } from "../../i18n";
import { kept, shareText, spanText, targetText, type Numbers, type Report } from "./words";

type Ctx = ReturnType<typeof useT>;
export type Told = { key: string; label: string; abbr?: string; value: string | null; sub?: string; bad?: boolean; title?: string; used?: number };

// told are the figures, for the page and for the sheet of paper.
export function told({ t, locale }: Ctx, n: Numbers, before?: Numbers | null): Told[] {
  const was = (v: string | null | undefined) => (v ? t("reliability.before", { v }) : undefined);
  const join = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(", ") || undefined;
  const met = kept(n);
  const left = n.allowed_each_s - n.down_each_s;
  const lasted = (l: Numbers["repair"]) => (l ? spanText(locale, l.mean_s) : null);
  // The middle one says more than the mean of a few that one long one pulls up, where there are enough to have one.
  const more = (l: Numbers["repair"]) => (l && l.count >= 5 ? t("reliability.middle", { median: spanText(locale, l.median_s), p90: spanText(locale, l.p90_s) }) : undefined);
  return [
    { key: "availability", label: t("reliability.availability"), value: shareText(locale, n.availability), bad: met === false, sub: join(t("reliability.target", { v: targetText(locale, n.target) }), was(shareText(locale, before?.availability))) },
    {
      key: "left",
      label: t(left < 0 && met !== null ? "reliability.over" : "reliability.left"),
      value: met === null ? null : spanText(locale, Math.abs(left)),
      bad: met !== null && left < 0,
      sub: t("reliability.allowed", { v: spanText(locale, n.allowed_each_s) }),
      used: met === null || !n.allowed_each_s ? undefined : n.down_each_s / n.allowed_each_s,
      title: t("reliability.left.hint"),
    },
    { key: "mttr", label: t("reliability.mttr"), abbr: "MTTR", value: lasted(n.repair), sub: join(n.repair ? t("reliability.of_issues", { n: n.repair.count }) : undefined, was(lasted(before?.repair))), title: join(t("reliability.mttr.hint"), more(n.repair)) },
    { key: "mtta", label: t("reliability.mtta"), abbr: "MTTA", value: lasted(n.ack), sub: join(n.ack ? t("reliability.of_issues", { n: n.ack.count }) : undefined, was(lasted(before?.ack))), title: join(t("reliability.mtta.hint"), more(n.ack)) },
    { key: "mtbf", label: t("reliability.mtbf"), abbr: "MTBF", value: n.between_s != null ? spanText(locale, n.between_s) : null, sub: was(before?.between_s != null ? spanText(locale, before.between_s) : null), title: t("reliability.mtbf.hint") },
    { key: "issues", label: t("reliability.issues"), value: formatNumber(locale, n.issues), sub: join(n.open ? t("reliability.open", { n: n.open }) : undefined, was(before ? t("reliability.of_issues", { n: formatNumber(locale, before.issues) }) : null)), title: join(n.brief ? t("reliability.brief", { n: n.brief }) : undefined, n.in_planned ? t("reliability.in_planned", { n: n.in_planned }) : undefined) },
  ];
}

export function Figures({ report, waits }: { report?: Report; waits?: ReactNode }) {
  const ctx = useT();
  const list = told(ctx, report?.all ?? EMPTY, report?.before);
  return (
    <dl className="grid grid-cols-2 gap-x-5 gap-y-4 sm:grid-cols-3 xl:grid-cols-6">
      {list.map((f, i) => (
        <div key={f.key} data-figure={f.key} className="min-w-0" title={f.title}>
          <dt className="text-ink-2">
            {f.label}
            {/* On a narrow phone the two would take two lines. */}
            {f.abbr && <span className="hidden min-[430px]:inline"> ({f.abbr})</span>}
          </dt>
          <dd>
            {report ? (
              <>
                {/* The first is what the page is about: larger, on the line that the others stand on. */}
                <span className={`readout flex h-9 items-baseline pt-1 text-[19px] leading-8 min-[400px]:text-[22px] whitespace-nowrap ${i === 0 ? "readout-lead" : ""} ${f.bad ? "text-[var(--bad)]" : ""}`}>{f.value != null ? <span>{f.value}</span> : <span className="font-sans text-[13px] font-normal text-ink-3">-</span>}</span>
                {/* As high without a word as with one: what is under them stays where it is from month to month. */}
                <span className="block min-h-[18px] text-xs leading-[18px] text-ink-3">{f.sub}</span>
                {/* Under the words, which are all on one line with those of the other figures. */}
                {f.used !== undefined && <Used share={f.used} />}
              </>
            ) : (
              waits
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

// Used is how much of what is allowed is used up: a thin line that fills, and is red once there is nothing left of it.
function Used({ share }: { share: number }) {
  const over = share > 1;
  return (
    <span data-drawing aria-hidden="true" className="mt-1.5 block h-1 max-w-[180px] bg-[var(--track)]">
      <span className="block h-full" style={{ width: `${Math.min(100, Math.max(share > 0 ? 1 : 0, share * 100))}%`, background: over ? "var(--bad-dot)" : "var(--data)" }} />
    </span>
  );
}

const EMPTY: Numbers = { devices: 0, availability: null, target: 0, counted_s: 0, down_s: 0, planned_s: 0, off_s: 0, unwatched_s: 0, down_each_s: 0, allowed_each_s: 0, burn: 0, issues: 0, open: 0, brief: 0, in_planned: 0, unacked: 0, between_s: null };
