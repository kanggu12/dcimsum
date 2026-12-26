// Credentials: what dcimsum signs in with. The list shows what each is, how much uses it and when its
// secret was last changed; a secret never comes back from the server, so the form can only replace one.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Empty, ErrorNote, Name } from "../../components/Bits";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, PasswordField } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { useT } from "../../i18n";
import { ways } from "../../lib/ways";
import { PlaceCheck, TryOn, Uses, useUses } from "./CredentialMore";

export type ListQ<T> = { data?: { items: T[] }; error: Error | null; refetch: () => unknown };

export const credKinds = ["ssh_password", "ssh_key", "bmc", "snmp_v2c", "snmp_v3"] as const;
// What a version 3 user's messages are signed and encrypted with. None is the last: it is what an
// agent that nobody set a password on takes.
const signings = ["sha", "sha224", "sha256", "sha384", "sha512", "md5", ""] as const;
const ciphers = ["aes", "aes192", "aes256", "aes192c", "aes256c", "des", ""] as const;
// Names of algorithms are the same in every language.
const algorithms: Record<string, string> = {
  md5: "MD5", sha: "SHA-1", sha224: "SHA-224", sha256: "SHA-256", sha384: "SHA-384", sha512: "SHA-512",
  des: "DES", aes: "AES-128", aes192: "AES-192", aes256: "AES-256", aes192c: "AES-192 (Cisco)", aes256c: "AES-256 (Cisco)",
};
type Kind = (typeof credKinds)[number];

// What a credential is for: each way of collecting, and switching a PDU's outlets, which takes an
// SNMP credential that may set, apart from the one that reads.
export const purposes = [...ways, "snmp_write"] as const;
export type Purpose = (typeof purposes)[number];

// Which kinds of credential serve each purpose.
export const kindsFor: Record<Purpose, string[]> = { ssh: ["ssh_password", "ssh_key"], bmc: ["bmc"], snmp: ["snmp_v2c", "snmp_v3"], snmp_write: ["snmp_v2c", "snmp_v3"] };

export function Credentials({ me, list, adding, onAdd, onAdded }: { me: S["Me"]; list: ListQ<S["Credential"]>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const { t } = useT();
  const [editing, setEditing] = useState<S["Credential"] | null>(null);
  const admin = can(me, "admin");
  const items = list.data?.items ?? [];
  // What names it, by kind: a rule may give it to hundreds of devices, which the sheet counts.
  const usedBy = (c: S["Credential"]) =>
    ([["rules", c.used_by_rules], ["devices", c.used_by - c.used_by_rules - c.used_by_paths], ["paths", c.used_by_paths]] as const)
      .filter(([, n]) => n > 0)
      .map(([k, n]) => t(`access.used.${k}`, { n }));
  // Where each is kept is said only where one is kept elsewhere.
  const elsewhere = items.some((c) => c.store_id);
  // The credentials fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th>{t("access.col.kind")}</th>
                <th className="hidden sm:table-cell">{t("access.col.username")}</th>
                <th className="hidden lg:table-cell">{t("access.col.sudo")}</th>
                {elsewhere && <th className="hidden xl:table-cell">{t("access.col.kept")}</th>}
                <th>{t("access.col.used_by")}</th>
                <th className="hidden md:table-cell">{t("access.col.last_used")}</th>
                <th className="hidden md:table-cell">{t("access.col.changed")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={4} cols={["", "", "hidden sm:table-cell", "hidden lg:table-cell", "", "hidden md:table-cell", "hidden md:table-cell"]} />}
              {items.map((c) => (
                <tr
                  key={c.id}
                  className={admin ? "cursor-default" : ""}
                  onClick={admin ? () => setEditing(c) : undefined}
                  tabIndex={admin ? 0 : undefined}
                  onKeyDown={admin ? (e) => e.key === "Enter" && setEditing(c) : undefined}
                >
                  <td>
                    <Name title={c.name} className="font-medium" beside={!c.has_secret && !(c.kind === "snmp_v3" && !c.auth_protocol) && <span className="tag tag-warn">{t(c.kind === "ssh_key" ? "access.no_key" : "access.no_secret")}</span>}>
                      {c.name}
                    </Name>
                  </td>
                  <td className="text-ink-2">{t(`access.kind.${c.kind}`)}</td>
                  <td className="mono hidden sm:table-cell">
                    <Name title={c.username}>{c.username}</Name>
                  </td>
                  <td className="hidden text-ink-2 lg:table-cell">{c.kind.startsWith("ssh") ? t(`access.sudo.${c.sudo || "none"}`) : ""}</td>
                  {elsewhere && (
                    <td className="hidden max-w-[280px] text-ink-2 xl:table-cell">
                      {c.store_id ? (
                        <span className="flex gap-2">
                          {c.store_name}
                          <span className="mono min-w-0 truncate text-ink-3" title={c.store_path}>
                            {c.store_path}
                          </span>
                        </span>
                      ) : (
                        "dcimsum"
                      )}
                    </td>
                  )}
                  <td className="text-ink-2 max-lg:py-2 max-lg:!whitespace-normal">
                    {/* Where the table is narrow it goes on under itself, between two of its counts and not within one. */}
                    {usedBy(c).map((x, i, all) => (
                      <Fragment key={x}>
                        <span className="whitespace-nowrap">
                          {x}
                          {i < all.length - 1 && ","}
                        </span>{" "}
                      </Fragment>
                    ))}
                    {!usedBy(c).length && <span className="text-ink-3">{t("access.used.none")}</span>}
                  </td>
                  <td className="hidden text-ink-2 md:table-cell">{c.last_used_at ? <Ago at={c.last_used_at} /> : <span className="text-ink-3">{t("access.never_used")}</span>}</td>
                  <td className={`hidden md:table-cell ${c.old ? "text-warn" : "text-ink-2"}`}>{c.secret_at ? <Ago at={c.secret_at} /> : ""}</td>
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
                    <Plus size={14} /> {t("access.add.credentials")}
                  </button>
                )
              }
            />
          )}
        </ListBox>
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
  // What most switches take, for a new one.
  auth_protocol: cred ? cred.auth_protocol : "sha",
  priv_protocol: cred ? cred.priv_protocol : "aes",
  store_id: cred?.store_id,
  store_path: cred?.store_path ?? "",
  store_field: cred?.store_field ?? "",
  store_passphrase_field: cred?.store_passphrase_field ?? "",
});

// bodyOf is what is sent of a form: only what its kind and its place have.
function bodyOf(f: In): In {
  const ssh = f.kind === "ssh_password" || f.kind === "ssh_key";
  const { store_id, store_path, store_field, store_passphrase_field, ...rest } = f;
  const two = f.kind === "ssh_key" || f.kind === "snmp_v3";
  return {
    ...rest,
    name: f.name.trim(),
    username: f.kind === "snmp_v2c" ? "" : f.username?.trim(),
    // sudo with the password only makes sense when there is a password.
    sudo: ssh ? (f.kind === "ssh_key" && f.sudo === "password" ? "none" : f.sudo) : "none",
    secret: store_id ? "" : f.secret,
    passphrase: two && !store_id ? f.passphrase : "",
    auth_protocol: f.kind === "snmp_v3" ? f.auth_protocol : "",
    priv_protocol: f.kind === "snmp_v3" && f.auth_protocol ? f.priv_protocol : "",
    ...(store_id && { store_id, store_path: store_path?.trim(), store_field: store_field?.trim(), store_passphrase_field: two ? store_passphrase_field?.trim() : "" }),
  };
}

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
  const needSecret = !cred || f.kind !== cred.kind || !cred.has_secret || !!cred.store_id;
  const stores = useQuery({ queryKey: ["secret-stores"], queryFn: () => call(api.GET("/secret-stores")) }).data?.items ?? [];
  const store = stores.find((x) => x.id === f.store_id);
  const uses = useUses(cred?.id);
  const v3 = f.kind === "snmp_v3";
  // A version 3 user has two passwords, each asked for when its protocol had none before. A
  // message is encrypted only when it is signed, so without the first there is no second.
  const signed = v3 && !!f.auth_protocol;
  const sealed = signed && !!f.priv_protocol;
  const needAuth = signed && (needSecret || !cred?.auth_protocol);
  const needPriv = sealed && (needSecret || !cred?.priv_protocol);
  const state = useSave({
    version: cred?.version,
    form: { start, value: f, set: setF, from: credShape },
    run: (version, f) => {
      const body = bodyOf(f);
      return cred ? call(api.PUT("/credentials/{id}", { params: { path: { id: cred.id } }, body, headers: ifMatch(version) })) : call(api.POST("/credentials", { body }));
    },
    done: () => {
      toast(cred ? t("access.credential.saved") : t("access.credential.created"));
      qc.invalidateQueries({ queryKey: ["credentials"] });
      onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("access.error.name_taken");
      if (field === "store_path") return t("access.error.store_path");
      if (field === "secret") return f.kind === "ssh_key" ? t("access.error.key") : undefined;
      if (field === "passphrase" && f.kind === "snmp_v3") return undefined;
      if (field === "passphrase") return code === "required" ? t("access.error.passphrase_required") : t("access.error.passphrase");
      return undefined;
    },
  });
  const fe = state.fe;
  const secretLabel = f.kind === "ssh_key" ? t("access.field.key") : f.kind === "snmp_v2c" ? t("access.field.community") : v3 ? t("access.field.auth_password") : t("access.field.password");
  const keep = cred && (v3 ? signed && !needAuth : !needSecret);
  const keepHint = keep ? t(f.kind === "ssh_key" ? "access.keep.key" : f.kind === "snmp_v2c" ? "access.keep.community" : "access.keep.password") : undefined;
  // What signs in is all there: typed, stored, or at a place in a store.
  const placed = !!(f.store_path ?? "").trim().includes("/") && ((v3 && !signed) || !!(f.store_field ?? "").trim()) && (!sealed || !!(f.store_passphrase_field ?? "").trim());
  const complete =
    (!v3 || (f.username ?? "").trim() !== "") && (f.store_id ? placed : v3 ? (!needAuth || !!f.secret) && (!needPriv || !!f.passphrase) : !needSecret || (f.secret ?? "") !== "");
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
      canSave={f.name.trim() !== "" && complete}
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
          {(id) => <Combo id={id} value={f.kind} onChange={(v) => set("kind", v)} options={credKinds.map((k) => ({ value: k, label: t(`access.kind.${k}`) }))} />}
        </Field>
        {f.kind !== "snmp_v2c" && (
          <Field label={t("access.col.username")} error={fe("username")} className="col-span-2">
            {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.username ?? ""} onChange={(e) => set("username", e.target.value)} aria-invalid={!!fe("username")} />}
          </Field>
        )}
        {(stores.length > 0 || f.store_id) && (
          <Field label={t("access.col.kept")} error={fe("store_id")} className="col-span-2">
            {(id) => (
              <Combo<number>
                id={id}
                value={f.store_id ?? 0}
                onChange={(v) => setF((x) => ({ ...x, store_id: v || undefined, store_field: x.store_field || (v ? (x.kind === "ssh_key" ? "private_key" : "password") : ""), secret: "", passphrase: "" }))}
                options={[{ value: 0, label: "dcimsum" }, ...stores.map((x) => ({ value: x.id, label: x.name }))]}
                invalid={!!fe("store_id")}
              />
            )}
          </Field>
        )}
        {v3 && (
          <Field label={t("access.field.auth_protocol")} error={fe("auth_protocol")} className={signed ? "max-sm:col-span-2" : "col-span-2"}>
            {(id) => <Combo id={id} value={f.auth_protocol ?? ""} onChange={(v) => set("auth_protocol", v)} options={signings.map((p) => ({ value: p, label: algorithms[p] ?? t("access.unsigned") }))} invalid={!!fe("auth_protocol")} />}
          </Field>
        )}
        {f.store_id ? null : f.kind === "ssh_key" ? (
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
          (!v3 || signed) && (
          <Field label={secretLabel} hint={keepHint} error={fe("secret")} className={v3 ? "max-sm:col-span-2" : "col-span-2"}>
            {(id) => (
              <PasswordField
                id={id}
                // new-password keeps the browser from filling in the person's own dcimsum password.
                autoComplete="new-password"
                placeholder={keep ? t("access.unchanged") : ""}
                value={f.secret ?? ""}
                onChange={(e) => set("secret", e.target.value)}
                aria-invalid={!!fe("secret")}
              />
            )}
          </Field>
          )
        )}
        {signed && (
          <Field label={t("access.field.priv_protocol")} error={fe("priv_protocol")} className={sealed ? "max-sm:col-span-2" : "col-span-2"}>
            {(id) => <Combo id={id} value={f.priv_protocol ?? ""} onChange={(v) => set("priv_protocol", v)} options={ciphers.map((p) => ({ value: p, label: algorithms[p] ?? t("access.unencrypted") }))} invalid={!!fe("priv_protocol")} />}
          </Field>
        )}
        {sealed && !f.store_id && (
          <Field label={t("access.field.priv_password")} hint={cred && !needPriv ? t("access.keep.password") : undefined} error={fe("passphrase")} className="max-sm:col-span-2">
            {(id) => (
              <PasswordField
                id={id}
                autoComplete="new-password"
                placeholder={cred && !needPriv ? t("access.unchanged") : ""}
                value={f.passphrase ?? ""}
                onChange={(e) => set("passphrase", e.target.value)}
                aria-invalid={!!fe("passphrase")}
              />
            )}
          </Field>
        )}
        {f.kind === "ssh_key" && !f.store_id && (
          <Field label={t("access.field.passphrase")} hint={t("access.passphrase.hint")} error={fe("passphrase")} optional className="col-span-2">
            {(id) => (
              <PasswordField id={id} autoComplete="new-password" value={f.passphrase ?? ""} onChange={(e) => set("passphrase", e.target.value)} aria-invalid={!!fe("passphrase")} />
            )}
          </Field>
        )}
        {!!f.store_id && (
          <>
            <Field label={t("access.place.path")} hint={t("access.place.path.hint")} error={fe("store_path")} className="col-span-2">
              {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} placeholder="secret/dc/bmc" value={f.store_path ?? ""} onChange={(e) => set("store_path", e.target.value)} aria-invalid={!!fe("store_path")} />}
            </Field>
            {(!v3 || signed) && (
              <Field label={t("access.place.field", { what: secretLabel })} error={fe("store_field")} className={f.kind === "ssh_key" || sealed ? "max-sm:col-span-2" : "col-span-2"}>
                {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} placeholder="password" value={f.store_field ?? ""} onChange={(e) => set("store_field", e.target.value)} aria-invalid={!!fe("store_field")} />}
              </Field>
            )}
            {(f.kind === "ssh_key" || sealed) && (
              <Field label={t("access.place.field", { what: t(sealed ? "access.field.priv_password" : "access.field.passphrase") })} error={fe("store_passphrase_field")} optional={!sealed} className="max-sm:col-span-2">
                {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.store_passphrase_field ?? ""} onChange={(e) => set("store_passphrase_field", e.target.value)} aria-invalid={!!fe("store_passphrase_field")} />}
              </Field>
            )}
            <PlaceCheck store={store} path={(f.store_path ?? "").trim()} field={(f.store_field ?? "").trim()} passphrase={f.kind === "ssh_key" || sealed ? (f.store_passphrase_field ?? "").trim() : ""} ready={placed && !(v3 && !signed)} />
          </>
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
      <TryOn id={cred?.id} body={bodyOf(f)} ready={complete} first={uses.data?.devices[0]} />
      {cred && <Uses q={uses} />}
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
