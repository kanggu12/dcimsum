// What runs on devices that an order switches off, as their clusters said last: the nodes, the jobs or
// pods on them, and whether they take work. Where a cluster lets dcimsum, the power dialog offers to
// take the nodes out of work first and to put them back after; the steps of an order say how that
// went.
import { useQuery } from "@tanstack/react-query";
import { api, call, type S } from "../api/client";
import { ago, formatTime, useT } from "../i18n";
import { Field, Segmented, Toggle } from "./Fields";

type Node = S["PowerClusterNode"];
type Step = S["PowerStep"];

// How many nodes the dialog names; the rest are counted.
const NAMED = 8;

// usePowerNodes are the nodes of the devices. The menu asks for them already, as for who is signed in,
// so that the dialog opens with them.
export function usePowerNodes(devices: S["Device"][], enabled = true) {
  const ids = devices.map((d) => d.id);
  const q = useQuery({
    queryKey: ["power", "nodes", ids],
    queryFn: () => call(api.POST("/power/nodes", { body: { device_ids: ids } })),
    enabled: enabled && ids.length > 0,
    staleTime: 15_000,
  });
  return q.data?.items;
}

// work is what runs on a node in words: its jobs or its pods.
function useWork() {
  const { t } = useT();
  return (n: Node) => (n.jobs != null ? t("ops.jobs", { n: n.jobs }) : n.pods != null ? t("ops.pods", { n: n.pods }) : "");
}

// The light of a node: busy is amber, as switching it off ends what runs there.
const dotOf = (n: Node) => (n.state === "down" ? "dot-bad" : (n.jobs ?? n.pods ?? 0) > 0 ? "dot-warn" : n.out_of_work ? "dot-info" : "dot-ok");

// InClusters lists the nodes the devices are, each with its state, what runs on it and since when that
// is known. Nothing stands here for devices that are nodes of no cluster.
export function InClusters({ devices, nodes }: { devices: S["Device"][]; nodes?: Node[] }) {
  const ctx = useT();
  const { t } = ctx;
  const work = useWork();
  if (!nodes?.length) return null;
  const name = new Map(devices.map((d) => [d.id, d.name]));
  const several = devices.length > 1;
  return (
    <div className="flex flex-col gap-1">
      <p className="text-ink-3">{t("ops.in_clusters")}</p>
      <ul className="flex flex-col gap-1">
        {nodes.slice(0, NAMED).map((n) => (
          <li key={`${n.device_id} ${n.cluster_id} ${n.node}`} className="flex items-baseline gap-2">
            <span className={`dot ${dotOf(n)} shrink-0 translate-y-[-1px]`} />
            <span className="min-w-0 [overflow-wrap:anywhere]">
              <span className="text-ink">
                {several && `${name.get(n.device_id) ?? ""}: `}
                {n.cluster} <span className="mono">{n.node}</span>
              </span>
              {", "}
              {[
                t(`node.state.${n.state}`),
                work(n),
                n.ours ? t("ops.ours") : n.out_of_work ? t(n.kind === "kubernetes" ? "ops.cordoned" : "ops.drained") : "",
                n.answered_at ? (n.stale ? t("ops.as_of_stale", { at: ago(ctx, n.answered_at) }) : t("ops.as_of", { at: ago(ctx, n.answered_at) })) : "",
              ]
                .filter(Boolean)
                .join(", ")}
            </span>
          </li>
        ))}
      </ul>
      {nodes.length > NAMED && <p className="text-ink-2">{t("power.more", { n: nodes.length - NAMED })}</p>}
    </div>
  );
}

// Drain is what the dialog asks of the nodes: whether to take them out of work first and for how long
// to wait, and whether to put them back once the device is on again.
export type Drain = { drain: boolean; minutes: string; putBack: boolean };

// offers are what the dialog asks: taking the nodes out of work where a cluster lets dcimsum, for an
// order that ends what runs; putting them back after a start, what this order takes out or an
// earlier one did.
export function offers(nodes: Node[] | undefined, d: Drain, ends: boolean, starts: boolean) {
  const drain = ends && (nodes ?? []).some((n) => n.can_drain);
  const back = starts && ((nodes ?? []).some((n) => n.ours) || (drain && d.drain));
  return { drain, back };
}

// The options of an order, as the API takes them: only those the dialog offered.
export function drainBody(nodes: Node[] | undefined, d: Drain, ends: boolean, starts: boolean) {
  const o = offers(nodes, d, ends, starts);
  const minutes = Math.round(Number(d.minutes));
  return {
    ...(o.drain && d.drain ? { drain: true, ...(minutes !== 60 ? { drain_wait_min: minutes } : {}) } : {}),
    ...(o.back && d.putBack ? { put_back: true } : {}),
  };
}

// minutesOk tells whether the time to wait is one the server takes.
export const minutesOk = (d: Drain) => !d.drain || (/^\d+$/.test(d.minutes.trim()) && Number(d.minutes) >= 1 && Number(d.minutes) <= 1440);

// DrainChoice offers to take the nodes out of work first, where a cluster lets dcimsum, and to put
// them back after a start. ends and starts say what the order does to the machine.
export function DrainChoice({ nodes, value, onChange, ends, starts }: { nodes?: Node[]; value: Drain; onChange: (d: Drain) => void; ends: boolean; starts: boolean }) {
  const { t } = useT();
  const { drain: offerDrain, back: offerBack } = offers(nodes, value, ends, starts);
  if (!offerDrain && !offerBack) return null;
  return (
    <div className="flex flex-col gap-3 border-t border-line pt-3">
      {offerDrain && (
        <>
          <Segmented<"drain" | "now">
            label={t("ops.choice")}
            value={value.drain ? "drain" : "now"}
            onChange={(v) => onChange({ ...value, drain: v === "drain" })}
            options={[
              { value: "drain", label: t("ops.choice.drain") },
              { value: "now", label: t("ops.choice.now") },
            ]}
          />
          {value.drain ? (
            <Field label={t("ops.wait")} hint={t("ops.wait.hint")} error={minutesOk(value) ? undefined : t("ops.wait.bad")}>
              {(id) => <input id={id} className="field w-28" inputMode="numeric" value={value.minutes} onChange={(e) => onChange({ ...value, minutes: e.target.value })} />}
            </Field>
          ) : (
            <p>{t("ops.now.body")}</p>
          )}
        </>
      )}
      {offerBack && <Toggle checked={value.putBack} onChange={(v) => onChange({ ...value, putBack: v })} label={t("ops.put_back")} />}
    </div>
  );
}

// useSteps are the steps of an order, of a job, or the last of a device.
export function useSteps(query: { job_id?: number; device_id?: number; power_action_id?: number }, enabled = true) {
  const q = useQuery({
    queryKey: ["power", "steps", query],
    queryFn: () => call(api.GET("/power/steps", { params: { query } })),
    enabled,
  });
  return q.data?.items;
}

// The light of each end of a step.
const stepDots: Record<Step["state"], string> = {
  done: "dot-ok",
  already: "dot-ok",
  skipped: "",
  refused: "dot-bad",
  timeout: "dot-warn",
  failed: "dot-bad",
};

// StepList says what an order did besides switching, one line a step, with its time; named puts the
// device first, for a job of several.
export function StepList({ steps, named }: { steps: Step[]; named?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  if (!steps.length) return null;
  return (
    <ul className="flex flex-col gap-1.5">
      {steps.map((s) => (
        <li key={s.id} className="flex items-baseline gap-2">
          <span className={`dot ${stepDots[s.state]} shrink-0 translate-y-[-1px]`} />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            <span className="tabular-nums text-ink-3">{formatTime(ctx, s.at)}</span> {named && <span className="text-ink">{s.device_name}: </span>}
            <span className="text-ink">{t(`ops.step.${s.step}`)}</span>
            {s.target && (
              <>
                {" "}
                <span className="mono">{s.target}</span>
              </>
            )}
            , {t(`ops.state.${s.state}`)}
            {s.detail && <span className="mono block text-[12px] text-ink-3">{s.detail}</span>}
          </span>
        </li>
      ))}
    </ul>
  );
}
