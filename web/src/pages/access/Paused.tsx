// Where the schedule stopped using a credential: a device refused its sign-in three times in a
// row, and going on would lock the account. One password changed on a hundred nodes pauses on a
// hundred, so they are listed by credential and released together.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { ProblemLine } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";

export const usePaused = () => useQuery({ queryKey: ["paused"], queryFn: () => call(api.GET("/credentials/paused")) });

// few is how many devices a credential names before the rest are asked for.
const few = 8;

export function Paused({ items }: { items: S["PausedOn"][] }) {
  const { t } = useT();
  const groups = new Map<number, S["PausedOn"][]>();
  for (const p of items) groups.set(p.credential_id, [...(groups.get(p.credential_id) ?? []), p]);
  return (
    <section className="panel mb-4 px-4 pt-4 pb-2 sm:px-5 sm:pb-[3px]" aria-label={t("access.paused.title")}>
      <h2>{t("access.paused.title")}</h2>
      <p className="mt-1 text-ink-2">{t("access.paused.body")}</p>
      {/* The names, how many devices and when are a column each, and the buttons one at the right. */}
      <ul className="mt-3 sm:grid sm:grid-cols-[auto_auto_minmax(0,1fr)_auto]">
        {[...groups.values()].map((g) => (
          <Group key={g[0]!.credential_id} on={g} />
        ))}
      </ul>
    </section>
  );
}

// Group is one credential with the devices it is paused on.
function Group({ on }: { on: S["PausedOn"][] }) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const [all, setAll] = useState(false);
  const first = on[0]!;
  const last = on.reduce((a, p) => (p.last_at > a ? p.last_at : a), first.last_at);
  const release = useMutation({
    mutationFn: () => call(api.POST("/credentials/{id}/release", { params: { path: { id: first.credential_id } }, body: {} })),
    onSuccess: (r) => {
      toast(t("access.paused.released", { name: first.name, n: r.released }));
      return qc.invalidateQueries({ queryKey: ["paused"] });
    },
  });
  const shown = all ? on : on.slice(0, few);
  return (
    // The button stands in the middle of the two lines beside it; on a phone it is under them.
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2.5 border-t border-line py-3 sm:col-span-full sm:grid sm:grid-cols-subgrid">
      <div className="min-w-0 flex-1 basis-[260px] sm:col-span-3 sm:grid sm:grid-cols-subgrid">
        <p className="flex flex-wrap gap-x-3 sm:col-span-full sm:grid sm:grid-cols-subgrid">
          <span className="font-medium">{first.name}</span>
          <span className="text-warn">{t("access.paused.n", { n: on.length })}</span>
          <span className="text-ink-2"><Ago at={last} say={(when) => t("access.paused.last", { when })} /></span>
        </p>
        <p className="mt-1 flex flex-wrap gap-x-4 gap-y-1 sm:col-span-full">
          {shown.map((p) => (
            <Link key={p.device_id} to={`/devices/${p.device_id}`} className="text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink">
              {p.device_name}
            </Link>
          ))}
          {on.length > shown.length && (
            <button className="text-ink-2 hover:text-ink" onClick={() => setAll(true)}>
              {t("access.paused.more", { n: on.length - shown.length })}
            </button>
          )}
        </p>
        {release.error && (
          <div className="mt-2 sm:col-span-full">
            <ProblemLine error={release.error} />
          </div>
        )}
      </div>
      <button className="btn flex-none" onClick={() => release.mutate()} disabled={release.isPending} aria-label={t("access.paused.release_of", { name: first.name })}>
        {t("access.paused.release")}
      </button>
    </li>
  );
}
