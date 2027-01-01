// Secret stores: the Vaults and OpenBaos that credentials may have their secrets in. A credential then
// names a place there, and the secret is read from it every minute instead of being kept here.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, RefreshCw, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { Empty, entityHref, ErrorNote, Name, ServerWords, useInSight, useProblemText } from "../../components/Bits";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, PasswordField } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { ListBox } from "../../components/ListBox";
import { Write } from "../../components/Write";
import { useT } from "../../i18n";
import { useErrorText } from "../device/parts";
import type { ListQ } from "./Credentials";
import { plain } from "../../lib/markdown";

type Store = S["SecretStore"];

// useStoreWhy gives a sentence for why a store did not give what it was asked for.
export function useStoreWhy() {
  const { t } = useT();
  const short = useErrorText();
  return (cls: string) => {
    const key = `stores.why.${cls}`;
    const own = t(key);
    return own === key ? short(cls) : own;
  };
}

// In is what has its secret in a store: the credentials and the others.
function In({ store }: { store: Store }) {
  const { t } = useT();
  const creds = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) }).data?.items.filter((c) => c.store_id === store.id) ?? [];
  const items = [
    ...creds.map((c) => ({ key: `credential-${c.id}`, kind: t("audit.entity.credential"), name: c.name, path: c.store_path ?? "", to: "/access/credentials" })),
    ...store.refs.map((r) => ({ key: `${r.entity}-${r.id}`, kind: t(`audit.entity.${r.entity}`), name: r.name, path: r.path, to: entityHref(r.entity, r.id) })),
  ];
  if (items.length === 0) return null;
  return (
    <FormSection title={t("access.uses.title")}>
      <ul className="col-span-2 flex flex-col gap-2.5">
        {items.map((i) => (
          <li key={i.key} className="flex items-baseline gap-3">
            <span className="w-24 flex-none truncate text-ink-3">{i.kind}</span>
            {i.to ? (
              <Link to={i.to} className="min-w-0 truncate hover:underline">
                {i.name}
              </Link>
            ) : (
              <span className="min-w-0 truncate">{i.name}</span>
            )}
            <span className="mono ml-auto min-w-0 truncate text-ink-3">{i.path}</span>
          </li>
        ))}
      </ul>
    </FormSection>
  );
}

export function Stores({ me, list, adding, onAdd, onAdded }: { me: S["Me"]; list: ListQ<Store>; adding: boolean; onAdd: () => void; onAdded: () => void }) {
  const ctx = useT();
  const { t } = ctx;
  const [editing, setEditing] = useState<Store | null>(null);
  const admin = can(me, "admin");
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  const why = useStoreWhy();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const read = useMutation({
    mutationFn: (s: Store) => call(api.POST("/secret-stores/{id}/read", { params: { path: { id: s.id } } })),
    onSuccess: (s) => toast(s.error ? t("stores.read.bad", { name: s.name, why: why(s.error) }) : t("stores.read.done", { name: s.name }), s.error ? "bad" : undefined),
    onError: (e) => (e instanceof ApiError && e.code === "not_running" ? toast(t("clusters.read.off"), "info") : toast(problem(e), "bad")),
    onSettled: () => {
      for (const k of ["secret-stores", "credentials"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
  if (list.error && !list.data) return <ErrorNote error={list.error} retry={() => list.refetch()} />;
  return (
    <>
      <div className="panel overflow-clip">
        <ListBox>
          <table className="table">
            <thead>
              <tr>
                <th>{t("access.col.name")}</th>
                <th className="hidden sm:table-cell">{t("access.col.address")}</th>
                <th>{t("access.col.state")}</th>
                <th className="num hidden sm:table-cell">{t("stores.col.credentials")}</th>
                <th className="w-0" aria-label={t("stores.read")} />
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={2} cols={["", "hidden sm:table-cell", "", "num hidden sm:table-cell", ""]} />}
              {items.map((s) => (
                <tr key={s.id} onClick={admin ? () => setEditing(s) : undefined} tabIndex={admin ? 0 : undefined} onKeyDown={admin ? (e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(s) : undefined}>
                  <td>
                    <Name title={[s.name, plain(s.description ?? "")].filter(Boolean).join("\n")} className="font-medium">
                      {s.name}
                    </Name>
                  </td>
                  <td className="mono hidden sm:table-cell">
                    <Name title={s.url}>{s.url}</Name>
                  </td>
                  <td className={s.error ? "py-2 max-sm:py-3 max-sm:whitespace-normal" : ""}>
                    {s.error ? (
                      <span className="flex items-start gap-2 whitespace-normal text-bad">
                        <span className="dot dot-bad mt-1.5" />
                        <span className="min-w-0">
                          {why(s.error)}
                          {s.detail && <span className="mono block text-xs text-ink-2 [overflow-wrap:anywhere]">{s.detail}</span>}
                          {s.answered_at && <span className="block text-ink-3"><Ago at={s.answered_at} say={(at) => t("stores.answered", { at })} /></span>}
                        </span>
                      </span>
                    ) : (
                      <span className="flex items-center gap-2 text-ink-2">
                        <span className={`dot ${s.answered_at ? "dot-ok" : ""}`} />
                        {s.answered_at ? <Ago at={s.answered_at} /> : t("clusters.waiting")}
                      </span>
                    )}
                  </td>
                  <td className="num hidden sm:table-cell">{s.used_by || <span className="text-ink-3">0</span>}</td>
                  <td>
                    <button
                      className="btn btn-sm btn-icon"
                      disabled={read.isPending}
                      onClick={(e) => {
                        e.stopPropagation();
                        read.mutate(s);
                      }}
                      aria-label={`${t("stores.read")}: ${s.name}`}
                      title={t("stores.read")}
                    >
                      <RefreshCw size={14} />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && (
            <Empty
              of="keys"
              title={
                <span className="flex flex-col items-center gap-1.5">
                  <span className="text-ink">{t("stores.none")}</span>
                  {admin && <span className="max-w-[560px] text-balance">{t("stores.none.body")}</span>}
                </span>
              }
              action={
                admin && (
                  <button className="btn btn-primary" onClick={onAdd}>
                    <Plus size={14} /> {t("access.add.stores")}
                  </button>
                )
              }
            />
          )}
        </ListBox>
      </div>
      {(adding || editing) && (
        <StoreForm
          store={editing ?? undefined}
          onClose={() => {
            setEditing(null);
            onAdded();
          }}
        />
      )}
    </>
  );
}

type Form = Required<Pick<S["SecretStoreInput"], "name" | "url" | "ca" | "namespace" | "auth" | "auth_mount" | "role_id" | "description">> & { secret: string };

const shape = (s?: Store): Form => ({
  name: s?.name ?? "",
  url: s?.url ?? "",
  ca: s?.ca ?? "",
  namespace: s?.namespace ?? "",
  auth: s?.auth ?? "token",
  auth_mount: s?.auth_mount ?? "",
  role_id: s?.role_id ?? "",
  description: s?.description ?? "",
  secret: "",
});

function bodyOf(f: Form): S["SecretStoreInput"] {
  const role = f.auth === "approle";
  return {
    name: f.name.trim(),
    url: f.url.trim(),
    ca: f.ca.trim(),
    namespace: f.namespace.trim(),
    auth: f.auth,
    auth_mount: role ? f.auth_mount.trim() : "",
    role_id: role ? f.role_id.trim() : "",
    description: f.description.trim(),
    // What is not typed is not sent, and stays as it is.
    ...(f.secret && { secret: f.secret }),
  };
}

function StoreForm({ store, onClose }: { store?: Store; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const why = useStoreWhy();
  const start = useMemo(() => shape(store), [store]);
  const [f, setF] = useState<Form>(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const role = f.auth === "approle";
  const test = useMutation({ mutationFn: (body: S["SecretStoreInput"]) => call(api.POST("/secret-stores/test", { body: { ...body, id: store?.id ?? 0 } })) });
  // An answer is of what was in the form then.
  const forget = test.reset;
  useEffect(() => forget(), [f, forget]);
  const words = (field: string, code: string) => {
    if (field === "name" && code === "taken") return t("access.error.name_taken");
    if (field === "url") return /^https?:\/\/[^/]/i.test(f.url.trim()) ? t("clusters.error.this_host") : t("stores.error.url");
    if (field === "ca") return t("clusters.error.ca");
    if (field === "secret" && store?.has_secret) return t("stores.error.secret");
    return undefined;
  };
  const state = useSave({
    version: store?.version,
    form: { start, value: f, set: setF, from: (s: Store) => shape(s), asks: true },
    run: (version, f) => {
      const body = bodyOf(f);
      return store ? call(api.PUT("/secret-stores/{id}", { params: { path: { id: store.id } }, body, headers: ifMatch(version) })) : call(api.POST("/secret-stores", { body }));
    },
    done: (s) => {
      toast(store ? t("stores.saved") : t("stores.created", { name: s.name }));
      qc.invalidateQueries({ queryKey: ["secret-stores"] });
      onClose();
    },
    words,
  });
  const refused = test.error instanceof ApiError ? test.error : null;
  const fe = (field: string) => {
    const p = refused?.field(field);
    return state.fe(field) ?? (p ? (words(field, p.code) ?? (p.code === "required" ? t("error.required") : t("admin.field.invalid"))) : undefined);
  };
  // The stored token goes only where it was given for, as the server has it.
  const same =
    !!store?.has_secret && store.url === f.url.trim() && (store.ca ?? "").trim() === f.ca.trim() && (store.namespace ?? "") === f.namespace.trim() && store.auth === f.auth && (store.auth_mount ?? "") === f.auth_mount.trim() && (store.role_id ?? "") === f.role_id.trim();
  const ready = !!f.name.trim() && !!f.url.trim() && (f.secret !== "" || same) && (!role || !!f.role_id.trim());
  const r = test.data;
  const said = useInSight<HTMLDivElement>(r ?? test.error);
  return (
    <EditSheet
      title={store ? store.name : t("access.add.stores")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      creating={!store}
      footerStart={
        <>
          {store && (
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
      <FormSection>
        <Field label={t("access.col.name")} error={fe("name")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!store} autoComplete="off" maxLength={100} placeholder="Vault" value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />}
        </Field>
        <Field label={t("access.col.address")} hint={t("stores.url.hint")} error={fe("url")} className="col-span-2">
          {(id) => <input id={id} className="field mono" type="url" autoComplete="off" spellCheck={false} placeholder="https://vault.example:8200" value={f.url} onChange={(e) => set({ url: e.target.value })} aria-invalid={!!fe("url")} />}
        </Field>
        <Field label={t("stores.auth")} className="col-span-2">
          {(id) => <Combo<Form["auth"]> id={id} value={f.auth} onChange={(v) => set({ auth: v, secret: "" })} options={(["token", "approle"] as const).map((v) => ({ value: v, label: t(`stores.auth.${v}`) }))} />}
        </Field>
        {role && (
          <Field label={t("stores.role_id")} error={fe("role_id")} className="col-span-2">
            {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.role_id} onChange={(e) => set({ role_id: e.target.value })} aria-invalid={!!fe("role_id")} />}
          </Field>
        )}
        <Field label={t(role ? "stores.secret_id" : "stores.token")} hint={t(role ? "stores.secret_id.hint" : "stores.token.hint")} error={fe("secret")} className="col-span-2">
          {(id) => <PasswordField id={id} autoComplete="new-password" placeholder={same ? t("access.unchanged") : ""} value={f.secret} onChange={(e) => set({ secret: e.target.value.trim() })} aria-invalid={!!fe("secret")} />}
        </Field>
        {role && (
          <Field label={t("stores.auth_mount")} optional className="max-sm:col-span-2">
            {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} placeholder="approle" value={f.auth_mount} onChange={(e) => set({ auth_mount: e.target.value })} />}
          </Field>
        )}
        <Field label={t("stores.namespace")} optional className={role ? "max-sm:col-span-2" : "col-span-2"}>
          {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={f.namespace} onChange={(e) => set({ namespace: e.target.value })} />}
        </Field>
        <Field label={t("clusters.form.ca")} hint={t("clusters.form.ca.hint")} error={fe("ca")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field mono text-[12px] pointer-coarse:text-[16px]" rows={4} spellCheck={false} value={f.ca} onChange={(e) => set({ ca: e.target.value })} aria-invalid={!!fe("ca")} />}
        </Field>
        <Field label={t("device.description")} optional className="col-span-2">
          {(id) => <Write id={id} rows={2} value={f.description} onChange={(v) => set({ description: v })} />}
        </Field>
        <div role="status" className={r || (test.error && !refused?.problem.fields?.length) ? "col-span-2 border-t border-line pt-4" : "hidden"} ref={said}>
          {r?.ok && (
            <p className="flex items-start gap-2.5">
              <span className="dot dot-ok mt-1.5" />
              {t("stores.test.ok")}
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
          {test.error && !refused?.problem.fields?.length && <p className="text-bad">{t("error.internal")}</p>}
        </div>
      </FormSection>
      {store && <In store={store} />}
      {deleting && store && (
        <Confirm
          title={t("stores.delete.title", { name: store.name })}
          body={t("stores.delete.body")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/secret-stores/{id}", { params: { path: { id: store.id } }, headers: ifMatch(store.version) }));
            toast(t("stores.deleted", { name: store.name }));
            qc.invalidateQueries({ queryKey: ["secret-stores"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
