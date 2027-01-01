// The NetBoxes that are followed, on the page for import and export: each with what its last run did
// and when the next one is, and the ways to look ahead, to run it now and to change it.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, Pencil, Plus, RefreshCw } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router";
import { ask } from "../../api/ask";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { SkText, useArrive } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { NetBoxForm } from "./NetBoxForm";
import { PreviewSheet, RunSheet } from "./RunReport";
import { useEvery, useNetBoxWhy } from "./words";
import { plain } from "../../lib/markdown";

type Open = { what: "form"; box?: S["NetBox"] } | { what: "results" | "preview"; box: S["NetBox"] } | null;

export function NetBoxes() {
  const { t } = useT();
  const [open, setOpen] = useState<Open>(null);
  const list = useQuery(ask.netboxes());
  const items = list.data?.items ?? [];
  // A job's page leads to the results of its run: /import?netbox=3&run=12.
  const [asked, setAsked] = useSearchParams();
  const askedBox = items.find((b) => b.id === Number(asked.get("netbox")));
  const arrive = useArrive(!!list.data);
  const add = (
    <button className="btn" onClick={() => setOpen({ what: "form" })}>
      <Plus size={14} /> {t("netbox.add")}
    </button>
  );
  return (
    <section className="mt-6">
      {/* As tall with the button as without it, so nothing moves when the list comes. */}
      <div className="mb-3 flex min-h-[30px] items-center justify-between gap-3">
        <h2 className="text-ink-2">{t("netbox.title")}</h2>
        {items.length > 0 && add}
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : list.data && items.length === 0 ? (
        <div className={`panel ${arrive}`}>
          <Empty
            of="file"
            title={
              <span className="flex flex-col items-center gap-1.5">
                <span className="text-ink">{t("netbox.none")}</span>
                <span className="max-w-[560px] text-balance">{t("netbox.none.body")}</span>
              </span>
            }
            action={add}
          />
        </div>
      ) : (
        <ul className={`panel overflow-hidden ${arrive}`}>
          {!list.data && <RowSkeleton />}
          {items.map((b) => (
            <Row key={b.id} box={b} onOpen={(what) => setOpen({ what, box: b })} />
          ))}
        </ul>
      )}
      {askedBox && (
        <RunSheet
          box={askedBox}
          run={Number(asked.get("run")) || undefined}
          onClose={() =>
            setAsked(
              (q) => {
                q.delete("netbox");
                q.delete("run");
                return q;
              },
              { replace: true },
            )
          }
        />
      )}
      {open?.what === "form" && <NetBoxForm box={open.box} onClose={() => setOpen(null)} />}
      {open?.what === "results" && <RunSheet box={open.box} onClose={() => setOpen(null)} />}
      {open?.what === "preview" && <PreviewSheet box={open.box} onClose={() => setOpen(null)} />}
    </section>
  );
}

// The columns of a line: which NetBox it is, what its last run did, when, and the buttons. On a narrow
// window they stand over each other, the buttons beside the name.
const line =
  "grid grid-cols-[minmax(0,1fr)_auto] gap-x-6 gap-y-2 border-b border-line-soft px-5 pt-4 pb-4 last:border-b-0 lg:py-3.5 lg:grid-cols-[minmax(160px,220px)_minmax(0,1fr)_minmax(150px,210px)_auto] lg:items-center max-sm:px-4 max-sm:pointer-coarse:pb-3";

function Row({ box: b, onOpen }: { box: S["NetBox"]; onOpen: (what: "form" | "results" | "preview") => void }) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const every = useEvery();
  const run = useMutation({
    mutationFn: () => call(api.POST("/netboxes/{id}/run", { params: { path: { id: b.id } } })),
    onSuccess: () => toast(t("netbox.run.started", { name: b.name })),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => qc.invalidateQueries({ queryKey: ["netboxes"] }),
  });
  return (
    <li className={line}>
      <div className="min-w-0">
        <p className="truncate text-[15px] font-semibold" title={plain(b.description ?? "") || undefined}>
          {b.name}
        </p>
        <p className="mono truncate text-[12px] text-ink-3" title={b.url}>
          {b.url}
        </p>
      </div>
      <div className="min-w-0 max-lg:order-last max-lg:col-span-2">
        {b.running ? (
          <p className="flex items-center gap-2.5 text-ink-2">
            <span className="dot dot-info" />
            {t("netbox.running")}
          </p>
        ) : b.last_run ? (
          <button className="group block max-w-full text-left" onClick={() => onOpen("results")} title={t("netbox.report")}>
            <Did run={b.last_run} />
          </button>
        ) : (
          <p className="text-ink-3">{t("netbox.never")}</p>
        )}
      </div>
      <div className="min-w-0 text-ink-3 max-lg:order-last max-lg:col-span-2 max-lg:flex max-lg:flex-wrap max-lg:gap-x-4">
        {b.run_at && <p title={formatTime(ctx, b.run_at, "long")}><Ago at={b.run_at} /></p>}
        <p title={b.next_at ? `${every(b.every_hours ?? 0)}, ${formatTime(ctx, b.next_at, "long")}` : undefined}>{b.next_at ? <Ago at={b.next_at} say={(at) => t("netbox.next", { at })} /> : t("netbox.by_hand")}</p>
      </div>
      <div className="flex items-center gap-2.5">
        <button className="btn btn-sm btn-icon" onClick={() => onOpen("preview")} aria-label={`${t("netbox.preview")}: ${b.name}`} title={t("netbox.preview")}>
          <Eye size={14} />
        </button>
        <button className="btn btn-sm btn-icon" disabled={b.running || run.isPending} onClick={() => run.mutate()} aria-label={`${t("netbox.run")}: ${b.name}`} title={t("netbox.run")}>
          <RefreshCw size={14} />
        </button>
        <button className="btn btn-sm btn-icon" onClick={() => onOpen("form")} aria-label={t("netbox.edit", { name: b.name })} title={t("action.edit")}>
          <Pencil size={14} />
        </button>
      </div>
    </li>
  );
}

// Did is what a run did, in a line: why it stored nothing, or how many things it added, changed, left
// out and kept.
function Did({ run: r }: { run: S["NetBoxRun"] }) {
  const { t } = useT();
  const why = useNetBoxWhy();
  if (r.outcome === "failed" || r.outcome === "refused")
    return (
      <span className="flex items-start gap-2.5 text-bad group-hover:underline">
        <span className="dot dot-bad mt-1.5" />
        {r.outcome === "failed" ? why(r.error) : t("netbox.refused", { n: r.problems })}
      </span>
    );
  const parts = (["created", "updated", "problems", "kept", "gone", "removed"] as const).filter((k) => r[k] > 0);
  const fresh = r.created + r.updated > 0;
  return (
    <span className="flex items-start gap-2.5">
      <span className={`dot mt-1.5 ${r.problems > 0 ? "dot-warn" : "dot-ok"}`} />
      <span className="flex flex-wrap gap-x-4 gap-y-0.5 text-ink-2 group-hover:text-ink">
        {!fresh && <span>{t("netbox.nothing_new")}</span>}
        {parts.map((k) => (
          <span key={k} className={`tabular-nums ${k === "created" || k === "updated" ? "text-ink" : ""}`}>
            {t(`netbox.n.${k}`, { n: r[k] })}
          </span>
        ))}
      </span>
    </span>
  );
}

function RowSkeleton() {
  return (
    <li className={line}>
      <div>
        <div className="flex h-[22px] items-center">
          <SkText w={90} h={13} />
        </div>
        <div className="flex h-[18px] items-center">
          <SkText w={190} />
        </div>
      </div>
      <div className="max-lg:order-last max-lg:col-span-2">
        <SkText w={220} />
      </div>
      <div className="max-lg:order-last max-lg:col-span-2">
        <SkText w={110} />
      </div>
      <div />
    </li>
  );
}
