// A cluster's sheet: where it is asked and how, and what becomes of what it says. The token never
// comes back from the server; it is sent only when a new one is typed. Test asks the cluster with
// what stands in the form, before anything is saved.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Copy, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ServerWords } from "../../components/Bits";
import { withCode } from "../../components/Code";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, TagInput, Toggle } from "../../components/Fields";
import { SecretField } from "../../components/SecretField";
import { Confirm, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { copyText } from "../../lib/copy";
import { readerCommands } from "./reader";
import { useWhy } from "./words";

const kinds = ["kubernetes", "slurm", "prometheus"] as const;
type Kind = (typeof kinds)[number];
type SignIn = "none" | "token" | "basic";

type Form = { name: string; kind: Kind; enabled: boolean; issues: boolean; drain: boolean; url: string; signin: SignIn; username: string; secret: string; ca: string; labels: string[]; device_id: number | null; device_name: string; description: string };

const shape = (c?: S["Cluster"]): Form => ({
  name: c?.name ?? "",
  kind: c?.kind ?? "kubernetes",
  enabled: c?.enabled ?? true,
  issues: c?.issues ?? true,
  drain: c?.drain ?? false,
  url: c?.url ?? "",
  signin: c?.username ? "basic" : c?.has_secret ? "token" : "none",
  username: c?.username ?? "",
  secret: "",
  ca: c?.ca ?? "",
  labels: c?.labels ?? [],
  device_id: c?.device_id ?? null,
  device_name: c?.device_name ?? "",
  description: c?.description ?? "",
});

// Only what its kind has is sent: an address typed before the kind was changed is no part of it.
function bodyOf(f: Form): S["ClusterInput"] {
  const prometheus = f.kind === "prometheus";
  return {
    name: f.name.trim(),
    kind: f.kind,
    enabled: f.enabled,
    issues: f.issues,
    // Alerts have no nodes to take out of work.
    drain: !prometheus && f.drain,
    description: f.description.trim(),
    ...(f.kind === "slurm" ? { device_id: f.device_id ?? undefined } : { url: f.url.trim(), ca: f.ca.trim() }),
    ...(prometheus && { labels: f.labels, username: f.signin === "basic" ? f.username.trim() : "" }),
    // What is not typed is not sent, and stays as it is; a sign-in taken away is.
    ...(prometheus && f.signin === "none" ? { secret: "" } : f.secret ? { secret: f.secret } : {}),
  };
}

export function ClusterForm({ cluster, onClose }: { cluster?: S["Cluster"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const why = useWhy();
  const start = useMemo(() => shape(cluster), [cluster]);
  const [f, setF] = useState<Form>(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const kubernetes = f.kind === "kubernetes";
  const prometheus = f.kind === "prometheus";
  const test = useMutation({ mutationFn: (body: S["ClusterInput"]) => call(api.POST("/clusters/test", { body: { ...body, id: cluster?.id ?? 0 } })) });
  // An answer is of what was in the form then: a change of it takes the answer away.
  const forget = test.reset;
  useEffect(() => forget(), [f, forget]);

  const words = (field: string, code: string) => {
    if (field === "name" && code === "taken") return t("clusters.error.name");
    if (field === "url") return /^https?:\/\/[^/]/i.test(f.url.trim()) ? t("clusters.error.this_host") : t("clusters.error.url");
    if (field === "ca") return t("clusters.error.ca");
    if (field === "device_id") return t("clusters.error.device");
    if (field === "secret" && cluster?.has_secret) return t("clusters.error.secret");
    return undefined;
  };
  const state = useSave({
    version: cluster?.version,
    form: { start, value: f, set: setF, from: (c: S["Cluster"]) => shape(c), asks: true },
    run: (version, f) => {
      const body = bodyOf(f);
      return cluster ? call(api.PUT("/clusters/{id}", { params: { path: { id: cluster.id } }, body, headers: ifMatch(version) })) : call(api.POST("/clusters", { body }));
    },
    done: (c) => {
      toast(cluster ? t("clusters.saved") : t("clusters.created", { name: c.name }));
      qc.invalidateQueries({ queryKey: ["clusters"] });
      onClose();
    },
    words,
  });
  // A field the test was refused for says so as one the save was refused for does.
  const refused = test.error instanceof ApiError ? test.error : null;
  const fe = (field: string) => {
    const p = refused?.field(field);
    return state.fe(field) ?? (p ? (words(field, p.code) ?? (p.code === "required" ? t("error.required") : t("admin.field.invalid"))) : undefined);
  };
  // The stored token goes with its address, user and certificate: for another it is asked for again,
  // as the server asks for it then.
  const sameDoor =
    !!cluster?.has_secret && cluster.url === f.url.trim() && (cluster.username ?? "") === (f.signin === "basic" ? f.username.trim() : "") && (cluster.ca ?? "").trim() === f.ca.trim();
  const secret = f.secret !== "" || sameDoor;
  const ready = !!f.name.trim() && (f.kind === "slurm" ? f.device_id !== null : !!f.url.trim() && (kubernetes ? secret : f.signin === "none" || (secret && (f.signin === "token" || !!f.username.trim()))));
  const r = test.data;

  return (
    <EditSheet
      title={cluster ? cluster.name : t("clusters.add")}
      subtitle={cluster ? t(`clusters.kind.${cluster.kind}`) : undefined}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      creating={!cluster}
      footerStart={
        <>
          {cluster && (
            <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)} aria-label={t("action.delete")}>
              <Trash2 size={14} /> <span className="max-sm:hidden">{t("action.delete")}</span>
            </button>
          )}
          <button className="btn" disabled={!ready || test.isPending} onClick={() => test.mutate(bodyOf(f))}>
            {t(test.isPending ? "clusters.test.run" : "clusters.test")}
          </button>
        </>
      }
    >
      <FormSection title={t("clusters.form.section.where")}>
        {/* A cluster keeps its kind: its nodes are nodes of that kind. */}
        {!cluster && (
          <Field label={t("clusters.form.kind")} className="col-span-2">
            {(id) => <Combo<Kind> id={id} value={f.kind} onChange={(v) => set({ kind: v, secret: "" })} options={kinds.map((k) => ({ value: k, label: t(`clusters.kind.${k}`) }))} />}
          </Field>
        )}
        <Field label={t("clusters.form.name")} error={fe("name")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!cluster} autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />}
        </Field>
        {f.kind === "slurm" ? (
          <Field label={t("clusters.form.device")} hint={t("clusters.form.device.hint")} error={fe("device_id")} className="col-span-2">
            {(id) => <DevicePicker id={id} value={f.device_id} name={f.device_name} onChange={(device_id, device_name) => set({ device_id, device_name })} placeholder={t("clusters.node.find")} invalid={!!fe("device_id")} />}
          </Field>
        ) : (
          <>
            <Field label={t(`clusters.form.url.${f.kind}`)} error={fe("url")} className="col-span-2">
              {(id) => (
                <input id={id} className="field mono" type="url" autoComplete="off" spellCheck={false} placeholder={kubernetes ? "https://203.0.113.10:6443" : "https://prometheus.example.net"} value={f.url} onChange={(e) => set({ url: e.target.value })} aria-invalid={!!fe("url")} />
              )}
            </Field>
            {prometheus && (
              <Field label={t("clusters.form.signin")} className="col-span-2">
                {(id) => <Combo<SignIn> id={id} value={f.signin} onChange={(v) => set({ signin: v, secret: "" })} options={(["none", "token", "basic"] as const).map((v) => ({ value: v, label: t(`clusters.form.signin.${v}`) }))} />}
              </Field>
            )}
            {prometheus && f.signin === "basic" && (
              <Field label={t("clusters.form.user")} error={fe("username")}>
                {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.username} onChange={(e) => set({ username: e.target.value })} aria-invalid={!!fe("username")} />}
              </Field>
            )}
            {(kubernetes || f.signin !== "none") && (
              <Field
                label={t(f.signin === "basic" && prometheus ? "clusters.form.password" : "clusters.form.token")}
                error={fe("secret")}
                // What makes a token is there to be pasted in a terminal, as the way to one is half of
                // adding a Kubernetes.
                hint={
                  kubernetes && (
                    <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                      {t("clusters.form.token.hint")}
                      <button type="button" className="inline-flex items-center gap-1 text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]" onClick={() => void copyText(readerCommands).then((ok) => ok && toast(t("clusters.form.token.copied")))}>
                        <Copy size={12} /> {t("clusters.form.token.copy")}
                      </button>
                    </span>
                  )
                }
                className={prometheus && f.signin === "basic" ? "" : "col-span-2"}
              >
                {(id) => <SecretField id={id} of={{ entity: "cluster", id: cluster?.id }} autoComplete="new-password" placeholder={sameDoor ? t("clusters.form.unchanged") : ""} value={f.secret} onChange={(v) => set({ secret: v.trim() })} aria-invalid={!!fe("secret")} />}
              </Field>
            )}
            <Field label={t("clusters.form.ca")} hint={t("clusters.form.ca.hint")} error={fe("ca")} optional className="col-span-2">
              {(id) => <textarea id={id} className="field mono text-[12px] pointer-coarse:text-[16px]" rows={4} spellCheck={false} value={f.ca} onChange={(e) => set({ ca: e.target.value })} aria-invalid={!!fe("ca")} />}
            </Field>
          </>
        )}
      </FormSection>
      <FormSection title={t("clusters.form.section.use")}>
        {prometheus && (
          <Field label={t("clusters.form.labels")} hint={t("clusters.form.labels.hint")} error={fe("labels")} optional className="col-span-2">
            {(id) => <TagInput id={id} value={f.labels} onChange={(v) => set({ labels: v })} placeholder="instance" />}
          </Field>
        )}
        <div className="col-span-2">
          <Toggle checked={f.enabled} onChange={(v) => set({ enabled: v })} label={t("clusters.form.enabled")} />
        </div>
        <div className="col-span-2">
          <Toggle checked={f.issues} onChange={(v) => set({ issues: v })} label={t(prometheus ? "clusters.form.issues.prometheus" : "clusters.form.issues")} />
        </div>
        {/* Off unless someone turns it on: it lets dcimsum change the cluster (docs/connections.md). */}
        {!prometheus && (
          <div className="col-span-2 flex flex-col gap-1">
            <Toggle checked={f.drain} onChange={(v) => set({ drain: v })} label={t("ops.form.drain")} />
            <div className="hint">{withCode(t(f.kind === "slurm" ? "ops.form.drain.hint.slurm" : "ops.form.drain.hint.kubernetes"))}</div>
          </div>
        )}
        <Field label={t("clusters.form.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
        </Field>
        {/* What the test found, at the end of the form over its button. */}
        <div role="status" className={r || test.error ? "col-span-2 border-t border-line pt-4" : "hidden"} ref={(el) => void (r && el?.scrollIntoView({ block: "nearest" }))}>
          {r?.ok && (
            <p className="flex items-start gap-2.5">
              <span className="dot dot-ok mt-1.5" />
              {t(prometheus ? "clusters.test.ok.alerts" : "clusters.test.ok", { software: r.software ?? "", n: r.nodes, found: r.matched })}
            </p>
          )}
          {r && !r.ok && (
            <div className="flex items-start gap-2.5">
              <span className="dot dot-bad mt-1.5" />
              <div className="min-w-0">
                <p>{why(r.error ?? "")}</p>
                {r.detail && <ServerWords text={r.detail} />}
              </div>
            </div>
          )}
          {test.error && !refused?.problem.fields?.length && <p className="text-bad">{refused?.code === "not_running" ? t("clusters.read.off") : t("error.internal")}</p>}
        </div>
      </FormSection>
      {deleting && cluster && (
        <Confirm
          title={t("clusters.delete.title", { name: cluster.name })}
          body={t("clusters.delete.body")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/clusters/{id}", { params: { path: { id: cluster.id } }, headers: ifMatch(cluster.version) }));
            toast(t("clusters.deleted", { name: cluster.name }));
            for (const k of ["clusters", "cluster-nodes"]) qc.invalidateQueries({ queryKey: [k] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
