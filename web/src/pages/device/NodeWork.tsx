// What a device's nodes in the clusters went through with its orders: the nodes the last order took
// out of work and how long it waited for them, the question again when they did not empty in time,
// and the way to put back what dcimsum took out.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, call } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { PowerConfirm, useGive, useOpenOrder } from "../../components/Power";
import { StepList, usePowerNodes, useSteps } from "../../components/PowerNodes";
import { useWatchJob } from "../../components/Watch";
import { useT } from "../../i18n";
import { Section, useDevice } from "./parts";

export function NodeWork() {
  const { t } = useT();
  const { device: d, me } = useDevice();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const give = useGive();
  const watch = useWatchJob();
  const [now, setNow] = useState(false);
  const [busy, setBusy] = useState(false);
  const nodes = usePowerNodes([d]);
  const open = useOpenOrder(d.id);
  // The newest order, as the list of orders below asks for it.
  const last = useQuery({
    queryKey: ["power", "device", d.id, "last"],
    queryFn: () => call(api.GET("/power/actions", { params: { query: { device_id: d.id, limit: 1 } } })),
  }).data?.items[0];
  const steps = useSteps({ power_action_id: last?.id }, !!last && (last.drain || last.put_back));
  const ours = (nodes ?? []).filter((n) => n.ours);
  // Asked again: the nodes still ran work when the time was up, and nothing was switched.
  const again = !open && last?.state === "failed" && last.error_class === "not_empty" ? last : undefined;
  if (!steps?.length && !ours.length && !again) return null;
  const putBack = async () => {
    setBusy(true);
    try {
      const r = await call(api.POST("/power/put-back", { body: { device_ids: [d.id] } }));
      toast(t("ops.putting_back"));
      watch({ job: r.job_id, to: `/devices/${d.id}/bmc`, name: d.name, n: 1, always: true });
      void qc.invalidateQueries({ queryKey: ["power"] });
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      setBusy(false);
    }
  };
  const can = me.can_power && !open;
  return (
    <Section title={t("ops.section")}>
      <div className="flex flex-col gap-3">
        {again && (
          <div className="flex flex-col gap-2">
            <p className="text-ink">{t("ops.again", { what: t(`power.order.${again.action}`), n: Math.round(again.drain_wait / 60) })}</p>
            {can && (
              <div className="flex flex-wrap gap-2.5">
                <button className="btn btn-sm" onClick={() => give([d], { action: again.action, drain: true, ...(again.drain_wait !== 3600 ? { drain_wait_min: Math.max(1, Math.round(again.drain_wait / 60)) } : {}), ...(again.put_back ? { put_back: true } : {}) }).catch((e) => toast(problem(e), "bad"))}>
                  {t("ops.again.wait")}
                </button>
                <button className="btn btn-sm" onClick={() => setNow(true)}>
                  {t("ops.again.now", { what: t(`power.order.${again.action}`) })}
                </button>
              </div>
            )}
          </div>
        )}
        {ours.length > 0 && (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <span>{t("ops.taken_out", { nodes: ours.map((n) => `${n.cluster} ${n.node}`).join(", ") })}</span>
            {can && (
              <button className="btn btn-sm" disabled={busy} onClick={putBack}>
                {t("ops.put_back.button")}
              </button>
            )}
          </div>
        )}
        {!!steps?.length && <StepList steps={steps} />}
      </div>
      {now && again && <PowerConfirm devices={[d]} action={again.action} now onClose={() => setNow(false)} />}
    </Section>
  );
}
