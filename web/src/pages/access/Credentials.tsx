// Credentials: what dcimsum signs in with. The list shows what each is and how much uses it;
// a secret never comes back from the server, so the form can only replace one.
import { useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { Empty, ErrorNote } from "../../components/Bits";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { ago, useT } from "../../i18n";

export type ListQ<T> = { data?: { items: T[] }; error: Error | null; refetch: () => unknown };

export const credKinds = ["ssh_password", "ssh_key", "bmc", "snmp_v2c", "snmp_v3"] as const;
// The kinds a new credential can be. SNMP credentials are kept for reading switches, which this
// version does not do yet, so they are not offered; one made through the API shows as it is.
const offeredKinds: readonly string[] = ["ssh_password", "ssh_key", "bmc"];
type Kind = (typeof credKinds)[number];

// Which kinds of credential serve each way of collecting.
export const kindsFor: Record<"ssh" | "bmc" | "snmp", string[]> = { ssh: ["ssh_password", "ssh_key"], bmc: ["bmc"], snmp: ["snmp_v2c", "snmp_v3"] };

export function Credentials({ me, list, adding, onAdd, onAdded }: { me: S["Me"]; list: ListQ<S["Credential"]>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const { t } = useT();
  const ctx = useT();
  const [editing, setEditing] = useState<S["Credential"] | null>(null);
  const admin = can(me, "admin");
  const items = list.data?.items ?? [];
  // The credentials fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th>{t("access.col.kind")}</th>
                <th className="hidden sm:table-cell">{t("access.col.username")}</th>
                <th className="hidden lg:table-cell">{t("access.col.sudo")}</th>
                <th className="num">{t("access.col.used_by")}</th>
                <th className="hidden md:table-cell">{t("access.col.last_used")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={4} cols={["", "", "hidden sm:table-cell", "hidden lg:table-cell", "num", "hidden md:table-cell"]} />}
              {items.map((c) => (
                <tr
                  key={c.id}
                  className={admin ? "cursor-default" : ""}
                  onClick={admin ? () => setEditing(c) : undefined}
                  tabIndex={admin ? 0 : undefined}
                  onKeyDown={admin ? (e) => e.key === "Enter" && setEditing(c) : undefined}
                >
                  <td>
                    <span className="flex items-center gap-2">
                      <span className="font-medium">{c.name}</span>
                      {!c.has_secret && <span className="tag tag-warn">{t("access.no_secret")}</span>}
                    </span>
                  </td>
                  <td className="text-ink-2">{t(`access.kind.${c.kind}`)}</td>
                  <td className="mono hidden sm:table-cell">{c.username}</td>
                  <td className="hidden text-ink-2 lg:table-cell">{c.kind.startsWith("ssh") ? t(`access.sudo.${c.sudo || "none"}`) : ""}</td>
                  <td className="num mono">{c.used_by || <span className="text-ink-3">0</span>}</td>
                  <td className="hidden text-ink-2 md:table-cell">{c.last_used_at ? ago(ctx, c.last_used_at) : <span className="text-ink-3">{t("access.never_used")}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              title={t("access.credentials.none")}
              action={
                admin && (
                  <button className="btn btn-primary" onClick={onAdd}>
                    <Plus size={15} /> {t("access.add.credentials")}
                  </button>
                )
              }
            />
          )}
        </div>
      </div>
      {(adding || editing) && (
        <CredentialForm
          cred={editing ?? undefined}
          onClose={() => {
            setEditing(null);
            onAdded();
          }}
        />
      )}
    </>
  );
}

type In = S["CredentialInput"];

// credShape is what the form holds of a credential: never its secret, which the API does not
// send; an empty secret keeps the stored one.
const credShape = (cred?: S["Credential"]): In => ({
  name: cred?.name ?? "",
  kind: (cred?.kind as Kind) ?? "ssh_password",
  username: cred?.username ?? "",
  secret: "",
  passphrase: "",
  sudo: (cred?.sudo as In["sudo"]) || "none",
  description: cred?.description ?? "",
});

function CredentialForm({ cred, onClose }: { cred?: S["Credential"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => credShape(cred), [cred]);
  const [f, setF] = useState<In>(start);
  const [deleting, setDeleting] = useState(false);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const ssh = f.kind === "ssh_password" || f.kind === "ssh_key";
  // A credential that changes kind needs the secret of the new kind: the stored one was a
  // password, not a key.
  const needSecret = !cred || f.kind !== cred.kind || !cred.has_secret;
  const state = useSave({
    version: cred?.version,
    form: { start, value: f, set: setF, from: credShape },
    run: (version, f) => {
      const ssh = f.kind === "ssh_password" || f.kind === "ssh_key";
      const body: In = {
        ...f,
        name: f.name.trim(),
        username: f.kind === "snmp_v2c" ? "" : f.username?.trim(),
        // sudo with the password only makes sense when there is a password.
        sudo: ssh ? (f.kind === "ssh_key" && f.sudo === "password" ? "none" : f.sudo) : "none",
        passphrase: f.kind === "ssh_key" ? f.passphrase : "",
      };
      return cred ? call(api.PUT("/credentials/{id}", { params: { path: { id: cred.id } }, body, headers: ifMatch(version) })) : call(api.POST("/credentials", { body }));
    },
    done: () => {
      toast(cred ? t("access.credential.saved") : t("access.credential.created"));
      qc.invalidateQueries({ queryKey: ["credentials"] });
      onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("access.error.name_taken");
      if (field === "secret") return f.kind === "ssh_key" ? t("access.error.key") : undefined;
      if (field === "passphrase") return code === "required" ? t("access.error.passphrase_required") : t("access.error.passphrase");
      return undefined;
    },
  });
  const fe = state.fe;
  const secretLabel = f.kind === "ssh_key" ? t("access.field.key") : f.kind === "snmp_v2c" ? t("access.field.community") : t("access.field.password");
  const keepHint = cred && !needSecret ? t(f.kind === "ssh_key" ? "access.keep.key" : "access.keep.password") : undefined;
  const sudoOptions = (["none", "nopasswd", "password"] as const)
    .filter((s) => s !== "password" || f.kind === "ssh_password")
    .map((s) => ({ value: s, label: t(`access.sudo.${s}`) }));

  return (
    <EditSheet
      title={cred ? cred.name : t("access.add.credentials")}
      subtitle={cred ? t(`access.kind.${cred.kind}`) : undefined}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== "" && (!needSecret || (f.secret ?? "") !== "")}
      creating={!cred}
      footerStart={
        cred && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("access.col.name")} error={fe("name")} className="col-span-2">
          {(id) => (
            <input id={id} className="field" autoFocus={!cred} autoComplete="off" placeholder={t("access.name.placeholder")} value={f.name} onChange={(e) => set("name", e.target.value)} aria-invalid={!!fe("name")} />
          )}
        </Field>
        <Field label={t("access.col.kind")} className="col-span-2">
          {(id) => <Combo id={id} value={f.kind} onChange={(v) => set("kind", v)} options={credKinds.filter((k) => offeredKinds.includes(k) || k === cred?.kind).map((k) => ({ value: k, label: t(`access.kind.${k}`) }))} />}
        </Field>
        {f.kind !== "snmp_v2c" && (
          <Field label={t("access.col.username")} className="col-span-2">
            {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.username ?? ""} onChange={(e) => set("username", e.target.value)} />}
          </Field>
        )}
        {f.kind === "ssh_key" ? (
          <Field label={secretLabel} hint={keepHint} error={fe("secret")} className="col-span-2">
            {(id) => (
              <textarea
                id={id}
                className="field mono"
                rows={6}
                spellCheck={false}
                placeholder={cred && !needSecret ? t("access.unchanged") : "-----BEGIN OPENSSH PRIVATE KEY-----"}
                value={f.secret ?? ""}
                onChange={(e) => set("secret", e.target.value)}
                aria-invalid={!!fe("secret")}
              />
            )}
          </Field>
        ) : (
          <Field label={secretLabel} hint={keepHint} error={fe("secret")} className="col-span-2">
            {(id) => (
              <input
                id={id}
                className="field mono"
                type="password"
                // new-password keeps the browser from filling in the person's own dcimsum password.
                autoComplete="new-password"
                placeholder={cred && !needSecret ? t("access.unchanged") : ""}
                value={f.secret ?? ""}
                onChange={(e) => set("secret", e.target.value)}
                aria-invalid={!!fe("secret")}
              />
            )}
          </Field>
        )}
        {f.kind === "ssh_key" && (
          <Field label={t("access.field.passphrase")} hint={t("access.passphrase.hint")} error={fe("passphrase")} optional className="col-span-2">
            {(id) => (
              <input id={id} className="field mono" type="password" autoComplete="new-password" value={f.passphrase ?? ""} onChange={(e) => set("passphrase", e.target.value)} aria-invalid={!!fe("passphrase")} />
            )}
          </Field>
        )}
        {ssh && (
          <Field label={t("access.col.sudo")} hint={t("access.sudo.hint")} className="col-span-2">
            {(id) => <Combo id={id} value={f.sudo === "password" && f.kind !== "ssh_password" ? "none" : f.sudo} onChange={(v) => set("sudo", v)} options={sudoOptions} />}
          </Field>
        )}
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} />}
        </Field>
      </FormSection>
      {deleting && cred && (
        <Confirm
          title={t("access.credential.delete.title", { name: cred.name })}
          body={t("access.credential.delete.body")}
          action={t("action.delete")}
          name={cred.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/credentials/{id}", { params: { path: { id: cred.id } }, headers: ifMatch(cred.version) }));
            toast(t("access.credential.deleted", { name: cred.name }));
            qc.invalidateQueries({ queryKey: ["credentials"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
