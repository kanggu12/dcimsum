// Parts that show a job: its state as a light and a word, how far it has come as a bar, and how
// it ended in a toast's words.
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { humanize } from "../lib/facts";
import { wayOf } from "../lib/ways";
import { useErrorText } from "../pages/device/parts";
import { usePowerEnd } from "./PowerWords";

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

// held is how many of a job's devices were not tried because their connection waits for an
// admin; real is how many failed for any other reason. The server counts the first among the
// failed, as the job did not do them; a person reads them apart, as nothing is broken.
export const realFailed = (j: Pick<S["Job"], "failed" | "held">) => Math.max(0, j.failed - (j.held ?? 0));

// What the look of a job's state is read from.
type JobLookIn = Pick<S["Job"], "state" | "failed" | "held" | "done">;

// jobLook is the light and the word of a job's state. A job that ended with failures is not
// "done" in green: red when nothing worked, amber when part did or what was left waits for an
// admin.
export function jobLook(job: JobLookIn): { dot: string; word: string } {
  const { state } = job;
  const real = realFailed(job);
  const ok = Math.max(0, job.done - job.failed);
  if (state === "done" && real > 0 && ok === 0) return { dot: "dot-bad", word: "failed" };
  if (state === "done" && real > 0) return { dot: "dot-warn", word: "partial" };
  if (state === "done" && (job.held ?? 0) > 0) return { dot: "dot-warn", word: "held" };
  const dot = state === "done" ? "dot-ok" : state === "failed" || state === "interrupted" ? "dot-bad" : state === "running" || state === "queued" ? "dot-info" : "";
  return { dot, word: state };
}

// JobState is the state as a light and a word.
export function JobState({ job }: { job: JobLookIn }) {
  const { t } = useT();
  const { dot, word } = jobLook(job);
  return (
    <span className="inline-flex items-center gap-2">
      <span className={`dot ${dot}`} />
      {t(`job.state.${word}`)}
    </span>
  );
}

// JobProgress is done of total as a bar, the failed part of it red and the part that waits for
// an admin amber, with the numbers beside it (and, on a job's own page, how many failed and
// wait; a list has columns for that). The bar grows as events say the job moved on; it does not
// move by itself.
export function JobProgress({ job, wide }: { job: S["Job"]; wide?: boolean }) {
  const { t } = useT();
  const total = Math.max(job.total, job.done, 1);
  const ok = Math.max(0, job.done - job.failed);
  const real = realFailed(job);
  return (
    // On a job's page the numbers go under the bar when both do not fit on a line (a phone).
    <span data-goes="" className={`flex items-center gap-3 ${wide ? "flex-wrap gap-y-1.5" : "min-w-[180px]"}`}>
      <span
        className={`flex overflow-hidden rounded-xs bg-[var(--hover)] ${wide ? "h-2.5 flex-[1_1_200px]" : "h-1.5 flex-1"}`}
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={job.total}
        aria-valuenow={job.done}
      >
        <span className="h-full bg-[var(--ok-dot)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * ok) / total}%` }} />
        <span className="h-full bg-[var(--bad-dot)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * real) / total}%` }} />
        <span className="h-full bg-[var(--warn-dot)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * (job.held ?? 0)) / total}%` }} />
      </span>
      {/* In a list the numbers have a width of their own, so that the bars line up. */}
      <span className={`flex-none text-ink-2 tabular-nums ${wide ? "" : "w-[88px]"}`}>
        {t("job.progress", { done: job.done, total: job.total })}
        {wide && real > 0 && <span className="ml-2 text-bad">{t("job.failed_n", { n: real })}</span>}
        {wide && (job.held ?? 0) > 0 && <span className="ml-2 text-warn">{t("job.held_n", { n: job.held })}</span>}
      </span>
    </span>
  );
}

// JobEnd is how a collection ended, in the words and tone of a toast.
export type JobEnd = { text: string; tone: "ok" | "bad" | "warn" };

// useJobEnd tells how a collection ended: finished, failed and why, finished with some failures,
// or not tried as the connection waits for an admin. Its words are those of the device's page
// (one device, not named) or of a note shown elsewhere (named, or counted). The reason comes from
// the job's runs: one reason when every failure had it, else the job's page tells them.
export function useJobEnd() {
  const { t } = useT();
  const errorText = useErrorText();
  const powerEnd = usePowerEnd();
  return async (job: S["Job"], who: { page: true } | { name?: string; n: number }): Promise<JobEnd> => {
    if (job.kind === "power") return powerEnd(job, "page" in who ? { n: 1 } : who);
    if (job.kind === "put_back") {
      // Putting nodes back is no collection: its end says whether they all take work again.
      const one = "page" in who ? "" : (who.name ?? "");
      const many = "page" in who ? 1 : who.n;
      const ok = job.state === "done" && job.failed === 0;
      return { text: t(`ops.watch.${ok ? "done" : "failed"}${one ? "" : "_n"}`, { name: one, n: many }), tone: ok ? "ok" : "bad" };
    }
    const page = "page" in who;
    const name = page ? "" : who.name ?? "";
    // The keys of the words: the device's page, a note about one device, or about many.
    const key = (k: string) => (page ? `detail.collect.${k}` : name ? `watch.${k}` : `watch.${k}_n`);
    const n = page ? 1 : who.n;
    if (job.state !== "done") return { text: t(key(job.state), { name, n }), tone: "bad" };
    if (job.failed === 0) return { text: t(key("done"), { name, n }), tone: "ok" };
    const real = realFailed(job);
    const held = job.held ?? 0;
    const ok = Math.max(0, job.done - job.failed);
    const runs = await call(api.GET("/jobs/{id}/runs", { params: { path: { id: job.id }, query: { limit: 200 } } })).catch(() => null);
    const failedRuns = (runs?.items ?? []).filter((r) => r.outcome === "failed" && r.error_class !== "reach_unconfirmed");
    // The operating system's reason first, then SNMP's: they are what most of a device's page shows.
    const rank = { ssh: 0, snmp: 1, bmc: 2 };
    failedRuns.sort((a, b) => rank[wayOf(a.source)] - rank[wayOf(b.source)]);
    const classes = [...new Set(failedRuns.map((r) => r.error_class))];
    const reason = errorText(classes[0] ?? "");
    if (n === 1) {
      if (real === 0) return { text: t(key("held"), { name, n }), tone: "warn" };
      // One device: a way that worked beside one that failed is a collection that finished.
      const worked = (runs?.items ?? []).some((r) => r.outcome === "ok" || r.outcome === "partial");
      const what = { ssh: "OS", bmc: "BMC", snmp: "SNMP" }[wayOf(failedRuns[0]?.source ?? "")];
      // Red all the same: the job counts the device failed, and its list says so in red.
      if (worked && reason) return { text: t(key("partial_why"), { name, n, what, reason }), tone: "bad" };
      return { text: reason ? t(key("failed_why"), { name, n, reason }) : t(key("failed"), { name, n }), tone: "bad" };
    }
    if (ok === 0 && held === 0) return { text: classes.length === 1 && reason ? t(key("failed_why"), { name, n, reason }) : t(key("failed"), { name, n }), tone: "bad" };
    const parts = [t(key("done"), { name, n })];
    if (real > 0) parts.push(t("watch.some_failed", { n: real }));
    if (held > 0) parts.push(t("watch.some_held", { n: held }));
    // Nothing collected and something broken is a failure; else part of it worked, or what is
    // left waits for an admin.
    return { text: parts.join(" "), tone: ok === 0 && real > 0 ? "bad" : "warn" };
  };
}
