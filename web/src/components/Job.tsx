// Parts that show a job: its state as a light and a word, and how far it has come as a bar.
import type { S } from "../api/client";
import { useT } from "../i18n";
import { humanize } from "../lib/facts";

// The states in which a job has stopped working.
export const jobEnded = (state: string) => state === "done" || state === "failed" || state === "canceled" || state === "interrupted";

// jobKind names a kind of job; a kind without words of its own is named from its key.
export function useJobKind() {
  const { t } = useT();
  return (kind: string) => {
    const k = `job.kind.${kind}`;
    const v = t(k);
    return v === k ? humanize(kind) : v;
  };
}

export function JobState({ state }: { state: S["Job"]["state"] }) {
  const { t } = useT();
  const dot = state === "done" ? "dot-ok" : state === "failed" || state === "interrupted" ? "dot-bad" : state === "running" || state === "queued" ? "dot-info" : "";
  return (
    <span className="inline-flex items-center gap-2">
      <span className={`dot ${dot}`} />
      {t(`job.state.${state}`)}
    </span>
  );
}

// JobProgress is done of total as a bar, the failed part of it red, with the numbers beside it
// (and, on a job's own page, how many failed; a list has a column for that).
// The bar grows as events say the job moved on; it does not move by itself.
export function JobProgress({ job, wide }: { job: S["Job"]; wide?: boolean }) {
  const { t } = useT();
  const total = Math.max(job.total, job.done, 1);
  const ok = Math.max(0, job.done - job.failed);
  return (
    <span className={`flex items-center gap-3 ${wide ? "" : "min-w-[180px]"}`}>
      <span
        className={`flex flex-1 overflow-hidden rounded-xs bg-[var(--hover)] ${wide ? "h-2.5" : "h-1.5"}`}
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={job.total}
        aria-valuenow={job.done}
      >
        <span className="h-full bg-[var(--ok-dot)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * ok) / total}%` }} />
        <span className="h-full bg-[var(--bad-dot)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * job.failed) / total}%` }} />
      </span>
      {/* In a list the numbers have a width of their own, so that the bars line up. */}
      <span className={`flex-none text-ink-2 tabular-nums ${wide ? "" : "w-[88px]"}`}>
        {t("job.progress", { done: job.done, total: job.total })}
        {wide && job.failed > 0 && <span className="ml-2 text-bad">{t("job.failed_n", { n: job.failed })}</span>}
      </span>
    </span>
  );
}
