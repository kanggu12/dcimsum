// A node of a cluster in a sheet: everything its cluster says of it, and which device it is. A device
// picked here is saved at once, as it is the one thing there is to change.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Fragment, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { useProblemText } from "../../components/Bits";
import { Copyable } from "../../components/Copyable";
import { DevicePicker } from "../../components/DevicePicker";
import { HealthDot } from "../../components/Health";
import { Sheet, useToast } from "../../components/Layer";
import { NodeWord } from "../../components/NodeState";
import { useT } from "../../i18n";
import { Since } from "../device/parts";

export function NodeSheet({ node: n, operator, pick, onClose }: { node: S["ClusterNode"]; operator: boolean; pick?: boolean; onClose: () => void }) {
  const ctx = useT();
  const { t } = ctx;
  const nav = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const problem = useProblemText();
  const match = useMutation({
    mutationFn: (body: S["NodeMatchInputBody"]) => call(api.PUT("/cluster-nodes/{id}/device", { params: { path: { id: n.id } }, body })),
    onSuccess: (v) => {
      const said = v.matched === "none" ? "none" : !v.device_id ? "unfound" : v.matched === "picked" ? "picked" : "auto";
      toast(t(`clusters.node.matched.${said}`, { node: v.name, device: v.device_name }));
      // What was waited for is done: the list behind has the device now.
      if (pick && v.device_id) onClose();
    },
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      for (const k of ["cluster-nodes", "clusters", "devices", "device", "overview"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
  const a = n.about;
  const list = (v?: string[] | null) => v && v.length > 0 && <span className="mono break-words">{v.join(", ")}</span>;
  const rows: [string, ReactNode][] = [
    [t("clusters.col.cluster"), n.cluster_name],
    [t("clusters.col.since"), <Since at={n.since} />],
    [t("clusters.col.reason"), n.reason && (
      <span className="break-words">
        {n.reason}
        {n.set_by && <span className="ml-1.5 text-ink-3">{t("clusters.by", { who: n.set_by })}</span>}
      </span>
    )],
    [t("clusters.node.says"), n.says && <span className="mono break-words">{n.says}</span>],
    [t("clusters.node.pressure"), list(a.pressure)],
    [t("clusters.node.hostname"), n.hostname && <Copyable className="mono" text={n.hostname} />],
    [t("clusters.node.addresses"), n.addresses.length > 0 && <span className="flex flex-col">{n.addresses.map((x) => <Copyable key={x} className="mono" text={x} />)}</span>],
    [t("clusters.node.roles"), list(a.roles)],
    [t("clusters.node.partitions"), list(a.partitions)],
    [t("clusters.node.version"), a.version && <span className="mono">{a.version}</span>],
    [t("clusters.node.taints"), list(a.taints)],
    [t("clusters.node.pods"), a.pods != null && a.pods],
    [t("clusters.node.cpus"), !!a.cpus && t("clusters.node.cpus.of", { used: a.cpus_used ?? 0, total: a.cpus })],
    [t("clusters.node.gres"), a.gres && <span className="mono break-words">{a.gres}</span>],
  ];
  const found = n.matched === "" ? "no" : n.matched;
  return (
    <Sheet
      title={n.name}
      subtitle={
        <span className="flex flex-wrap items-center gap-x-3">
          <NodeWord state={n.state} className={n.state === "down" ? "text-bad" : n.state === "firing" ? "text-warn" : ""} />
          {n.stale && <span><Ago at={n.answered_at} say={(at) => t("clusters.states_of", { at })} /></span>}
        </span>
      }
      onClose={onClose}
      width={460}
      footer={
        n.device_id ? (
          <button className="btn btn-primary" onClick={() => nav(`/devices/${n.device_id}`)}>
            {t("clusters.node.open")}
          </button>
        ) : undefined
      }
    >
      <section className="mb-5 border-b border-line pb-5">
        <h2 className="mb-3">{t("clusters.node.device")}</h2>
        {operator ? (
          <DevicePicker value={n.device_id} name={n.device_name} placeholder={t("clusters.node.find")} onChange={(id) => id && match.mutate({ device_id: id })} openNow={pick} />
        ) : (
          n.device_name && <p className="font-medium">{n.device_name}</p>
        )}
        <div className="mt-2 flex min-h-[26px] flex-wrap items-center gap-x-3 gap-y-2">
          <span className="flex-1 text-ink-3">{t(`clusters.node.found.${found}`)}</span>
          {/* Back to what the names say, where a person had said otherwise. */}
          {operator && (n.matched === "picked" || n.matched === "none") && (
            <button className="btn btn-sm" disabled={match.isPending} onClick={() => match.mutate({})}>
              {t("clusters.node.auto")}
            </button>
          )}
          {operator && n.matched !== "none" && (
            <button className="btn btn-sm" disabled={match.isPending} onClick={() => match.mutate({ none: true })}>
              {t("clusters.node.set_none")}
            </button>
          )}
        </div>
      </section>
      {(a.alerts?.length ?? 0) > 0 && (
        <section className="mb-5 border-b border-line pb-5">
          <h2 className="mb-2">{t("clusters.node.alerts")}</h2>
          <ul>
            {a.alerts!.map((x, i) => (
              <li key={i} className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-baseline gap-x-2.5 border-t border-line-soft py-2 first:border-t-0">
                <HealthDot state={x.level || "unknown"} title={x.severity || undefined} />
                <span className="min-w-0 break-words">
                  <span className="font-medium">{x.name}</span>
                  {x.summary && <span className="mt-0.5 block text-ink-2">{x.summary}</span>}
                </span>
                <Since at={x.since} className="text-ink-3" />
              </li>
            ))}
          </ul>
        </section>
      )}
      <h2 className="mb-3">{t("clusters.node.about")}</h2>
      <dl className="grid grid-cols-[120px_minmax(0,1fr)] gap-x-4 gap-y-2.5">
        {rows
          .filter(([, v]) => v || v === 0)
          .map(([k, v]) => (
            <Fragment key={k}>
              <dt className="text-ink-3">{k}</dt>
              <dd className="min-w-0">{v}</dd>
            </Fragment>
          ))}
      </dl>
    </Sheet>
  );
}
