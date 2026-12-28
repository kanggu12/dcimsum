// What the data takes, in the sheet of the times that histories are kept: how full the disk is, what
// each kind of data has of it, and how fast that grows. Shortening a time is seen here a day later.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { ask } from "../api/ask";
import { api, call } from "../api/client";
import { Ago } from "./Ago";
import { useT } from "../i18n";
import { bytes } from "../lib/format";
import { ErrorNote, ProblemLine } from "./Bits";
import { useToast } from "./Layer";
import { Sk, SkText } from "./Skeleton";
import { slat } from "../lib/slat";

export const useStorage = () =>
  useQuery({
    ...ask.storage(),
    // While the file is written anew the page looks whether that is done, also after it was opened again.
    refetchInterval: (q) => (q.state.data?.compacting ? 2000 : false),
  });

// growth is a number of bytes a day with its sign.
export const growth = (n: number) => `${n < 0 ? "−" : "+"}${bytes(Math.abs(n))}`;

// Free space inside the file is worth giving back from here on.
const much = 64 * 1024 * 1024;

export function StorageState() {
  const { t } = useT();
  const { data, error } = useStorage();
  return (
    <div className="contents">
      <dt className="min-w-0 truncate text-ink-2">{t("storage.size")}</dt>
      <dd className="text-right whitespace-nowrap text-ink-2">{data ? bytes(data.bytes) : error ? "-" : <SkText w={64} />}</dd>
    </div>
  );
}

// Disk is one bar as long as the disk: what the database, its backups and everything else have of it. What
// is left is the bar's empty end.
function Disk({ parts, all }: { parts: { key: string; label: string; bytes: number; colour: string }[]; all: number }) {
  return (
    <div data-drawing className="track flex h-2.5 overflow-hidden" role="img" aria-label={parts.map((p) => `${p.label} ${bytes(p.bytes)}`).join(", ")}>
      {parts.map((p) => (
        <span key={p.key} title={`${p.label} ${bytes(p.bytes)}`} className="flex-none" style={{ width: slat((p.bytes / all) * 100), background: p.colour }} />
      ))}
    </div>
  );
}

export function Storage() {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const q = useStorage();
  const measure = useMutation({ mutationFn: () => call(api.POST("/storage/measure")), onSuccess: (d) => qc.setQueryData(["storage"], d) });
  const compact = useMutation({
    mutationFn: () => call(api.POST("/storage/compact")),
    onSuccess: (now) => {
      toast(t("storage.compacted", { size: bytes(Math.max(0, (q.data?.bytes ?? now.bytes) - now.bytes)) }));
      qc.setQueryData(["storage"], now);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["storage"] }),
  });
  const d = q.data;
  const busy = compact.isPending || !!d?.compacting;
  // On a server of its own the database is not on this disk.
  const here = d?.can_compact ? d.bytes : 0;
  const rest = d ? Math.max(0, d.disk_bytes - d.disk_free - here - d.backup_bytes) : 0;
  const parts = d
    ? [
        { key: "data", label: t("storage.data"), bytes: here, colour: "var(--load)" },
        { key: "backups", label: t("storage.backups", { n: d.backups }), bytes: d.backup_bytes, colour: "var(--load-lo)" },
        { key: "rest", label: t("storage.other"), bytes: rest, colour: "var(--ink-3)" },
      ].filter((p) => p.bytes > 0)
    : [];
  const most = Math.max(1, ...(d?.kinds ?? []).map((k) => k.bytes));
  return (
    <section className="mt-5 border-t border-line pt-5">
      <div className="mb-3 flex items-center gap-3">
        <h2 className="flex-1">{t("storage.title")}</h2>
        {d?.can_compact && (busy || d.unused > much) && (
          <button type="button" className="btn" onClick={() => compact.mutate()} disabled={busy}>
            {busy ? t("storage.compacting") : t("storage.compact", { size: bytes(d.unused) })}
          </button>
        )}
        <button type="button" className="btn btn-icon" onClick={() => measure.mutate()} disabled={!d || measure.isPending} aria-label={t("storage.measure")} title={t("storage.measure")}>
          <RefreshCw size={14} />
        </button>
      </div>
      {(compact.error || measure.error) && (
        <div className="mb-3">
          <ProblemLine error={compact.error ?? measure.error} />
        </div>
      )}
      {!d && q.error ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : !d ? (
        <Sk h={240} />
      ) : (
        <>
          {d.disk_bytes > 0 && (
            <div className="mb-5">
              <div className="mb-2 flex items-baseline justify-between gap-4">
                <span>
                  {t("storage.free", { size: bytes(d.disk_free) })} <span className="text-ink-3">/ {bytes(d.disk_bytes)}</span>
                </span>
                {d.days_left != null && d.days_left < 3650 && <span className={d.days_left < 30 ? "text-warn" : "text-ink-2"}>{t("storage.days_left", { n: d.days_left })}</span>}
              </div>
              <Disk parts={parts} all={d.disk_bytes} />
              <ul className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-ink-2">
                {parts.map((p) => (
                  <li key={p.key} className="flex items-center gap-2">
                    <span aria-hidden="true" className="h-2.5 w-1.5 flex-none" style={{ background: p.colour }} />
                    {p.label}
                    <span className="text-ink tabular-nums">{bytes(p.bytes)}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {d.kinds.length === 0 ? (
            <p className="text-ink-2">{t("storage.none")}</p>
          ) : (
            <table className="w-full tabular-nums">
              <thead>
                <tr className="text-left text-xs text-ink-3">
                  <th className="py-2 font-normal">{t("storage.col.kind")}</th>
                  <th className="py-2 text-right font-normal">{t("storage.col.size")}</th>
                  <th className="py-2 pl-4 text-right font-normal">{t("storage.col.per_day")}</th>
                  <th className="py-2 pl-4 text-right font-normal max-sm:hidden">{t("storage.col.kept")}</th>
                </tr>
              </thead>
              {/* The last bar stands off the rule under it as the words do on the other side. */}
              <tbody className="[&>tr:last-child>td]:pb-3">
                {d.kinds.map((k) => (
                  <tr key={k.kind}>
                    <td className="w-1/2 py-1 pr-4" title={t("storage.rows", { n: k.rows })}>
                      <span className="block truncate text-ink-2">{t(`storage.kind.${k.kind}`)}</span>
                      <span data-drawing aria-hidden="true" className="mt-1 block h-1.5">
                        <span className="block h-full bg-[var(--load)]" style={{ width: `${(k.bytes / most) * 100}%`, minWidth: 1 }} />
                      </span>
                    </td>
                    <td className="py-1 text-right align-top whitespace-nowrap">{bytes(k.bytes)}</td>
                    <td className="py-1 pl-4 text-right align-top whitespace-nowrap text-ink-2">{k.per_day == null ? "" : k.per_day === 0 ? "0" : growth(k.per_day)}</td>
                    <td className="py-1 pl-4 text-right align-top whitespace-nowrap text-ink-2 max-sm:hidden">{k.keep_days ? t("settings.n_days", { n: k.keep_days }) : t("storage.always")}</td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t border-line">
                  <td className="py-2.5 pr-4 text-ink-3">{d.at ? <Ago at={d.at} say={(at) => t("storage.at", { at })} /> : ""}</td>
                  <td className="py-2.5 text-right font-medium whitespace-nowrap">{bytes(d.kinds.reduce((a, k) => a + k.bytes, 0))}</td>
                  <td className="py-2.5 pl-4 text-right whitespace-nowrap">{d.per_day == null ? "" : growth(d.per_day)}</td>
                  <td className="max-sm:hidden" />
                </tr>
              </tfoot>
            </table>
          )}
        </>
      )}
    </section>
  );
}
