// The copies of the database, in the sheet of the backup settings: making one now, saving one to
// this computer and deleting one. Putting one back is a command on the server, which has to be
// stopped for it, so the list says where the files are and what the command is.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Download, Trash2 } from "lucide-react";
import { useState } from "react";
import { ask } from "../api/ask";
import { api, call, type S } from "../api/client";
import { formatTime, useT } from "../i18n";
import { bytes } from "../lib/format";
import { ErrorNote, ProblemLine } from "./Bits";
import { CodeBlock } from "./Code";
import { Confirm, useToast } from "./Layer";
import { Sk, SkText, useArrive } from "./Skeleton";
import { base } from "../lib/base";

export const useBackups = () => useQuery(ask.backups());

// BackupState is how the daily backup goes, for its tile: when the last copy was made, or that the
// daily one failed, which nobody would notice until the day it is needed.
export function BackupState() {
  const ctx = useT();
  const { t } = ctx;
  const { data, error } = useBackups();
  const last = data?.items[0];
  return (
    <div className="contents">
      <dt className="min-w-0 truncate text-ink-2">{t("backup.last")}</dt>
      <dd className="text-right whitespace-nowrap text-ink-2">
        {!data ? (
          error ? "-" : <SkText w={84} />
        ) : data.failed ? (
          <span className="text-warn">{t("backup.failed_short")}</span>
        ) : last ? (
          formatTime(ctx, last.at)
        ) : (
          t("backup.none_short")
        )}
      </dd>
    </div>
  );
}

export function Backups() {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const list = useBackups();
  const [asked, setAsked] = useState<S["Backup"] | null>(null);
  const make = useMutation({
    mutationFn: () => call(api.POST("/backups")),
    onSuccess: (f) => {
      toast(t("backup.made", { size: bytes(f.bytes) }));
      return qc.invalidateQueries({ queryKey: ["backups"] });
    },
  });
  const arrive = useArrive(!!list.data);
  const d = list.data;
  return (
    <section className="mt-5 border-t border-line pt-5">
      <div className="mb-3 flex items-center gap-3">
        <h2 className="flex-1">{t("backup.files")}</h2>
        <button className="btn" onClick={() => make.mutate()} disabled={make.isPending}>
          {make.isPending ? t("backup.making") : t("backup.now")}
        </button>
      </div>
      {d && (
        <p className="mb-3 text-ink-2">
          {t("backup.database")}{" "}
          <span className="text-ink">
            {d.database.name} {d.database.version}
          </span>{" "}
          <span className="mono [overflow-wrap:anywhere]">{d.database.at}</span>
        </p>
      )}
      {make.error && (
        <div className="mb-3">
          <ProblemLine error={make.error} />
        </div>
      )}
      {d?.failed && (
        // The server's own words: the cause is in its folder or on its disk.
        <p className="mb-3 text-warn" role="alert">
          {t("backup.failed", { when: formatTime(ctx, d.failed_at) })} <span className="mono [overflow-wrap:anywhere]">{d.failed}</span>
        </p>
      )}
      {d?.next_at && <p className="mb-3 text-ink-2">{t("backup.next", { when: formatTime(ctx, d.next_at) })}</p>}
      {!d && list.error ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : !d ? (
        <Sk h={156} />
      ) : d.items.length === 0 ? (
        <p className="border border-line px-4 py-5 text-ink-2">{t("backup.none")}</p>
      ) : (
        <ul className={`border border-line ${arrive}`}>
          {d.items.map((f) => (
            <li key={`${f.server ?? ""}/${f.name}`} className="flex items-center gap-3 border-b border-line py-2 pr-2 pl-4 last:border-b-0">
              <span className="min-w-0 flex-1">
                <span className="block">{formatTime(ctx, f.at, "long")}</span>
                <span className="block text-ink-2">
                  {t(f.automatic ? "backup.daily" : "backup.by_hand")}
                  {f.light && <span className="ml-3">{t("backup.light")}</span>}
                  <span className="mono ml-3">{bytes(f.bytes)}</span>
                  {f.server && <span className="mono ml-3 [overflow-wrap:anywhere]">{f.server}</span>}
                </span>
                {/* The file as it is in the folder. Its name has the time in UTC, which is another day than the one above for
                    half of the world. */}
                <span className="mono block text-ink-3 [overflow-wrap:anywhere]">{f.name}</span>
              </span>
              <a className="btn btn-quiet btn-icon flex-none" href={`${base}/api/v1/backups/${f.name}${f.server ? `?server=${encodeURIComponent(f.server)}` : ""}`} download aria-label={t("backup.get", { name: f.name })} title={t("backup.get", { name: f.name })}>
                <Download size={16} />
              </a>
              <button className="btn btn-quiet btn-icon flex-none" onClick={() => setAsked(f)} aria-label={t("backup.delete", { name: f.name })} title={t("backup.delete", { name: f.name })}>
                <Trash2 size={16} />
              </button>
            </li>
          ))}
        </ul>
      )}
      {d?.away && d.away.length > 0 && <p className="mt-3 text-warn">{t("backup.away", { names: d.away.join(", ") })}</p>}
      {d && d.items.length > 0 && (
        <div className="mt-3 text-ink-2">
          <p>{d.items[0]!.server ? t("backup.restore.several", { server: d.items[0]!.server }) : t("backup.restore")}</p>
          <CodeBlock className="mt-2" text={`dcimsum restore ${d.items[0]!.name} ${d.flags}`} />
        </div>
      )}
      {asked && (
        <Confirm
          title={t("backup.delete.title")}
          body={t("backup.delete.body", { when: formatTime(ctx, asked.at, "long") })}
          action={t("action.delete")}
          onConfirm={async () => {
            await call(api.DELETE("/backups/{name}", { params: { path: { name: asked.name }, query: { server: asked.server } } }));
            toast(t("backup.deleted"));
            await qc.invalidateQueries({ queryKey: ["backups"] });
          }}
          onClose={() => setAsked(null)}
        />
      )}
    </section>
  );
}
