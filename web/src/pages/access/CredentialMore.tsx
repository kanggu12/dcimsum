// What stands under a credential's fields: trying it on one device before it is saved for all of them, and
// what it is used for.
import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, type S } from "../../api/client";
import { ServerWords, useInSight, useProblemText } from "../../components/Bits";
import { withCode } from "../../components/Code";
import { DevicePicker } from "../../components/DevicePicker";
import { FormSection } from "../../components/EditSheet";
import { Field } from "../../components/Fields";
import { SkText } from "../../components/Skeleton";
import { ago, useT } from "../../i18n";
import { useErrorText } from "../device/parts";
import { useStoreWhy } from "./Stores";

export function useUses(id?: number) {
  return useQuery({ queryKey: ["credential-uses", id], queryFn: () => call(api.GET("/credentials/{id}/uses", { params: { path: { id: id! } } })), enabled: !!id });
}

// Verdict is a dot with what happened, and the server's own words for it folded under.
function Verdict({ ok, text, detail }: { ok: boolean; text: string; detail?: string }) {
  return (
    <div className="flex items-start gap-2.5">
      <span className={`dot mt-1.5 ${ok ? "dot-ok" : "dot-bad"}`} />
      <div className="min-w-0">
        <p>{withCode(text)}</p>
        {detail && <ServerWords text={detail} />}
      </div>
    </div>
  );
}

// PlaceCheck looks whether the place that was typed is there, without a device.
export function PlaceCheck({ store, path, field, passphrase, ready }: { store?: S["SecretStore"]; path: string; field: string; passphrase: string; ready: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const why = useStoreWhy();
  const problem = useProblemText();
  const check = useMutation({
    mutationFn: () => {
      const { name, url, ca, namespace, auth, auth_mount, role_id } = store!;
      return call(api.POST("/secret-stores/test", { body: { id: store!.id, name, url, ca, namespace, auth, auth_mount, role_id, path, field, passphrase_field: passphrase || undefined } }));
    },
  });
  const forget = check.reset;
  useEffect(() => forget(), [store?.id, path, field, passphrase, forget]);
  const r = check.data;
  return (
    <div className="col-span-2 flex items-start gap-3">
      <button type="button" className="btn btn-sm flex-none" disabled={!store || !ready || check.isPending} onClick={() => check.mutate()}>
        {t("access.place.check")}
      </button>
      {/* On the line of the button's word, which is taller where it is touched. */}
      <div role="status" className="min-w-0 pt-1 pointer-coarse:pt-2">
        {r && <Verdict ok={r.ok} text={r.ok ? (r.changed_at ? t("access.place.ok_at", { at: ago(ctx, r.changed_at) }) : t("access.place.ok")) : why(r.error ?? "")} detail={r.ok ? undefined : r.detail} />}
        {check.error && <Verdict ok={false} text={problem(check.error)} />}
      </div>
    </div>
  );
}

export function TryOn({ id, body, ready, first }: { id?: number; body: S["CredentialInput"]; ready: boolean; first?: S["CredentialUse"] }) {
  const { t } = useT();
  const short = useErrorText();
  const problem = useProblemText();
  const [picked, setPicked] = useState<{ id: number | null; name: string } | null>(null);
  // Until another is chosen it is a device that uses it.
  const device = picked ?? { id: first?.id ?? null, name: first?.name ?? "" };
  const run = useMutation({ mutationFn: () => call(api.POST("/credentials/test", { body: { ...body, id: id ?? 0, device_id: device.id! } })) });
  const forget = run.reset;
  const key = JSON.stringify(body) + device.id;
  useEffect(() => forget(), [key, forget]);
  const r = run.data;
  const said = useInSight<HTMLDivElement>(r ?? run.error);
  const refused = run.error instanceof ApiError ? run.error : null;
  return (
    <FormSection title={t("access.try.title")}>
      <Field label={t("access.try.device")} className="col-span-2">
        {(fid) => (
          <div className="flex gap-3">
            <DevicePicker id={fid} className="min-w-0 flex-1" value={device.id} name={device.name} onChange={(id, name) => setPicked({ id, name })} placeholder={t("clusters.node.find")} />
            <button type="button" className="btn flex-none" disabled={!device.id || !ready || run.isPending} onClick={() => run.mutate()}>
              {t(run.isPending ? "access.try.run" : "access.try")}
            </button>
          </div>
        )}
      </Field>
      {/* The answer comes under the button, where the foot of the sheet may stand. */}
      <div role="status" className={r || run.error ? "col-span-2" : "hidden"} ref={said}>
        {r && (
          <Verdict
            ok={r.ok}
            text={r.ok ? t(r.sudo === "refused" ? "access.try.ok.nosudo" : r.sudo === "ok" ? "access.try.ok.sudo" : "access.try.ok", { name: device.name, ms: r.took_ms }) : `${device.name}: ${short(r.error ?? "")}`}
            detail={r.ok ? undefined : r.detail}
          />
        )}
        {refused && <Verdict ok={false} text={refused.code === "no_address" ? t("access.try.no_address") : refused.code === "reach_unconfirmed" ? t("collect.error.reach_unconfirmed") : problem(refused)} detail={refused.problem.detail} />}
        {run.error && !refused && <Verdict ok={false} text={problem(run.error)} />}
      </div>
    </FormSection>
  );
}

// Few is how many devices are named before the rest are asked for.
const few = 12;

export function Uses({ q }: { q: ReturnType<typeof useUses> }) {
  const { t } = useT();
  const [all, setAll] = useState(false);
  const u = q.data;
  const problem = useProblemText();
  if (q.error && !u)
    return (
      <FormSection title={t("access.uses.title")}>
        <p className="col-span-2 text-bad">{problem(q.error)}</p>
      </FormSection>
    );
  const devices = u ? (all ? u.devices : u.devices.slice(0, few)) : [];
  const rest = u ? u.total - devices.length : 0;
  const nothing = u && u.total === 0 && u.rules.length === 0 && u.paths.length === 0;
  return (
    <FormSection title={t("access.uses.title")}>
      <dl className="col-span-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2.5">
        {!u && (
          <>
            <dt>
              <SkText w={40} />
            </dt>
            <dd>
              <SkText w={220} />
            </dd>
          </>
        )}
        {nothing && <dd className="col-span-2 text-ink-3">{t("access.uses.none")}</dd>}
        {u && u.total > 0 && (
          <>
            <dt className="text-ink-3">
              {t("access.col.devices")} <span className="text-ink-2 tabular-nums">{u.total}</span>
            </dt>
            <dd className="flex flex-wrap gap-x-3 gap-y-1">
              {devices.map((d) => (
                <Link key={d.id} to={`/devices/${d.id}`} className="mono text-ink-2 hover:text-ink hover:underline">
                  {d.name}
                </Link>
              ))}
              {rest > 0 && u.devices.length > devices.length && (
                <button type="button" className="text-ink-3 underline decoration-line-2 underline-offset-2 hover:text-ink" onClick={() => setAll(true)}>
                  {t("access.paused.more", { n: rest })}
                </button>
              )}
              {rest > 0 && u.devices.length === devices.length && <span className="text-ink-3">{t("access.paused.more", { n: rest })}</span>}
            </dd>
          </>
        )}
        {u && u.rules.length > 0 && (
          <>
            <dt className="text-ink-3">{t("access.tab.rules")}</dt>
            <dd className="flex flex-wrap gap-x-3 gap-y-1 text-ink-2">
              <Link to="/access/rules" className="hover:text-ink hover:underline">
                {t("access.uses.n", { n: u.rules.length })}
              </Link>
            </dd>
          </>
        )}
        {u && u.paths.length > 0 && (
          <>
            <dt className="text-ink-3">{t("access.tab.paths")}</dt>
            <dd className="flex flex-wrap gap-x-3 gap-y-1">
              {u.paths.map((p) => (
                <Link key={p.id} to="/access/paths" className="text-ink-2 hover:text-ink hover:underline">
                  {p.name}
                </Link>
              ))}
            </dd>
          </>
        )}
      </dl>
    </FormSection>
  );
}
