// A provider's sheet: how it is reached, which groups have which role, and, for a directory, a
// look at what it says of someone. The secret never comes back from the server: it is sent only
// when it is typed.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, ChevronRight, Copy, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { useInfo } from "../../api/queries";
import { ProblemLine } from "../../components/Bits";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, TagInput, Toggle } from "../../components/Fields";
import { SecretField } from "../../components/SecretField";
import { Confirm, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { copyText } from "../../lib/copy";
import { adGroups, adUser, bodyOf, ready, sameSecret, shape, variants, type Form, type Variant } from "./provider";
import { useProviderTest } from "./Providers";
import { base } from "../../lib/base";

export function ProviderForm({ provider, onClose }: { provider?: S["IdentityProvider"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const test = useProviderTest();
  const start = useMemo(() => shape(provider), [provider]);
  const [f, setF] = useState<Form>(start);
  const [deleting, setDeleting] = useState(false);
  // The rest is open when something in it is not what it usually is.
  const [more, setMore] = useState(
    !!provider &&
      (provider.kind === "oidc"
        ? !!(provider.scopes || provider.username_claim || provider.groups_claim)
        : start.variant === "ad"
          ? provider.user_filter !== adUser || provider.group_filter !== adGroups || provider.group_base_dn !== provider.base_dn
          : !!(provider.user_filter || provider.username_attr || provider.group_base_dn || provider.group_filter)),
  );
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const oidc = f.variant === "oidc";
  const ad = f.variant === "ad";
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  const state = useSave({
    version: provider?.version,
    form: { start, value: f, set: setF, from: (p: S["IdentityProvider"]) => shape(p) },
    run: (version, f) => {
      const body = bodyOf(f);
      return provider ? call(api.PUT("/identity-providers/{id}", { params: { path: { id: provider.id } }, body, headers: ifMatch(version) })) : call(api.POST("/identity-providers", { body }));
    },
    done: (p) => {
      if (provider) toast(t("idp.saved"));
      else toast(t("idp.created", { name: p.name }), "ok", { action: { label: t("idp.test"), run: () => test.mutate(p) } });
      for (const k of ["identity-providers", "info", "me"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("idp.error.name");
      if (field === "secret") return t(f.variant === "oidc" ? "idp.error.client_secret" : "idp.error.password");
      const key = `idp.error.${field}`;
      const text = t(key);
      return text === key ? undefined : text;
    },
  });
  const fe = state.fe;
  const kept = sameSecret(f, provider);
  const mono =
    (field: "issuer" | "client_id" | "scopes" | "username_claim" | "groups_claim" | "bind_dn" | "base_dn" | "user_filter" | "username_attr" | "group_base_dn" | "group_filter", placeholder?: string) =>
    (id: string) => (
      <input
        id={id}
        className="field mono"
        autoComplete="off"
        spellCheck={false}
        placeholder={placeholder}
        value={f[field]}
        onChange={(e) => set({ [field]: e.target.value })}
        aria-invalid={!!fe(field)}
      />
    );
  return (
    <EditSheet
      title={provider ? provider.name : t("idp.add")}
      subtitle={provider ? t(`idp.kind.${start.variant}`) : undefined}
      onClose={onClose}
      dirty={dirty}
      state={state}
      canSave={ready(f, provider)}
      creating={!provider}
      footerStart={
        provider && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection title={t("idp.section.where")}>
        {!provider && (
          <Field label={t("idp.col.kind")} className="col-span-2">
            {(id) => (
              <Combo<Variant>
                id={id}
                value={f.variant}
                onChange={(v) => set({ variant: v, secret: "" })}
                options={variants.map((k) => ({ value: k, label: t(`idp.kind.${k}`), hint: t(`idp.kind.${k}.hint`) }))}
              />
            )}
          </Field>
        )}
        <Field label={t("idp.col.name")} hint={oidc ? t("idp.hint.name") : undefined} error={fe("name")} className="col-span-2">
          {(id) => (
            <input id={id} className="field" autoFocus={!provider} autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />
          )}
        </Field>
        {oidc ? (
          <>
            <Field label={t("idp.field.issuer")} error={fe("issuer")} className="col-span-2">
              {mono("issuer", "https://sso.example.com/realms/main")}
            </Field>
            {/* Each on a row of its own on a phone: a label on two lines pushed its field down beside the other. */}
            <Field label={t("idp.field.client_id")} error={fe("client_id")} className="max-sm:col-span-2">
              {mono("client_id", "dcimsum")}
            </Field>
            <Field label={t("idp.field.client_secret")} error={fe("secret")} optional={!provider} className="max-sm:col-span-2">
              {(id) => (
                <SecretField
                  id={id}
                  of={{ entity: "identity_provider", id: provider?.id }}
                  autoComplete="new-password"
                  placeholder={kept ? t("idp.unchanged") : ""}
                  value={f.secret}
                  onChange={(secret) => set({ secret })}
                  aria-invalid={!!fe("secret")}
                />
              )}
            </Field>
            <BackAddress />
          </>
        ) : (
          <>
            <Field label={t("idp.field.servers")} hint={t("idp.hint.servers")} error={fe("servers")}>
              {(id) => <TagInput id={id} value={f.servers} onChange={(v) => set({ servers: v })} placeholder={ad ? "dc1.ad.example.com" : "ldap.example.com"} />}
            </Field>
            <Field label={t("idp.field.security")}>
              {(id) => (
                <Combo<Form["security"]>
                  id={id}
                  value={f.security}
                  onChange={(v) => set({ security: v })}
                  options={(["tls", "starttls", "none"] as const).map((v) => ({ value: v, label: t(`idp.security.${v}`) }))}
                />
              )}
            </Field>
            <Field label={t("idp.field.bind_dn")} error={fe("bind_dn")} optional={!ad} className="col-span-2">
              {mono("bind_dn", ad ? "dcimsum@ad.example.com" : "cn=dcimsum,dc=example,dc=com")}
            </Field>
            <Field label={t("idp.field.password")} error={fe("secret")} className="col-span-2">
              {(id) => (
                <SecretField
                  id={id}
                  of={{ entity: "identity_provider", id: provider?.id }}
                  autoComplete="new-password"
                  disabled={!f.bind_dn.trim()}
                  placeholder={kept && f.bind_dn.trim() ? t("idp.unchanged") : ""}
                  value={f.secret}
                  onChange={(secret) => set({ secret })}
                  aria-invalid={!!fe("secret")}
                />
              )}
            </Field>
            <Field label={t("idp.field.base_dn")} error={fe("base_dn")} className="col-span-2">
              {mono("base_dn", ad ? "DC=ad,DC=example,DC=com" : "ou=people,dc=example,dc=com")}
            </Field>
          </>
        )}
        <div className="col-span-2">
          <Toggle checked={f.enabled} onChange={(v) => set({ enabled: v })} label={t("idp.field.on")} />
        </div>
      </FormSection>

      <FormSection title={t("idp.section.roles")}>
        {(["admin", "operator", "viewer"] as const).map((r) => (
          <Field key={r} label={t("idp.field.groups", { role: t(`role.${r}`) })} hint={r === "viewer" ? t(oidc ? "idp.hint.groups" : "idp.hint.groups_ldap") : undefined} className="col-span-2">
            {(id) => <TagInput whole id={id} value={f[`${r}_groups`]} onChange={(v) => set({ [`${r}_groups`]: v })} placeholder={oidc || !ad ? `dcim-${r}s` : "DCIM Admins"} />}
          </Field>
        ))}
        <Field label={t("idp.field.default_role")} className="col-span-2">
          {(id) => (
            <Combo<Form["default_role"]>
              id={id}
              value={f.default_role}
              onChange={(v) => set({ default_role: v })}
              options={(["none", "viewer", "operator"] as const).map((v) => ({ value: v, label: v === "none" ? t("idp.role.none") : t(`role.${v}`) }))}
            />
          )}
        </Field>
      </FormSection>

      <FormSection
        title={
          <button type="button" className="flex items-center gap-1.5 hover:text-ink-2" aria-expanded={more} onClick={() => setMore(!more)}>
            <ChevronRight size={14} className={`-ml-1 transition-transform duration-150 ${more ? "rotate-90" : ""}`} /> {t("idp.section.more")}
          </button>
        }
      >
        {more && (
          <>
            {oidc ? (
              <>
                <Field label={t("idp.field.username_claim")}>{mono("username_claim", "preferred_username")}</Field>
                <Field label={t("idp.field.groups_claim")}>{mono("groups_claim", "groups")}</Field>
                <Field label={t("idp.field.scopes")} className="col-span-2">
                  {mono("scopes", "openid profile email")}
                </Field>
              </>
            ) : (
              <>
                <Field label={t("idp.field.username_attr")} className="col-span-2">
                  {mono("username_attr", ad ? "sAMAccountName" : "uid")}
                </Field>
                <Field label={t("idp.field.user_filter")} error={fe("user_filter")} className="col-span-2">
                  {mono("user_filter", ad ? adUser : "(uid={username})")}
                </Field>
                <Field label={t("idp.field.group_base_dn")} hint={ad ? undefined : t("idp.hint.group_base_dn")} error={fe("group_base_dn")} className="col-span-2">
                  {mono("group_base_dn", f.base_dn.trim() && ad ? f.base_dn.trim() : "ou=groups,dc=example,dc=com")}
                </Field>
                <Field label={t("idp.field.group_filter")} error={fe("group_filter")} className="col-span-2">
                  {mono("group_filter", ad ? adGroups : "(member={dn})")}
                </Field>
              </>
            )}
            <Field label={t("idp.field.ca")} hint={t(oidc ? "idp.hint.ca" : "idp.hint.ca_ldap")} error={fe("ca")} className="col-span-2">
              {(id) => (
                <textarea
                  id={id}
                  className="field mono text-xs"
                  rows={4}
                  spellCheck={false}
                  placeholder="-----BEGIN CERTIFICATE-----"
                  value={f.ca}
                  onChange={(e) => set({ ca: e.target.value })}
                  aria-invalid={!!fe("ca")}
                />
              )}
            </Field>
          </>
        )}
      </FormSection>
      {provider?.kind === "ldap" && <LookUp provider={provider} dirty={dirty} />}
      {deleting && provider && (
        <Confirm
          title={t("idp.delete.title", { name: provider.name })}
          body={provider.users > 0 ? t("idp.delete.body", { n: provider.users }) : t("idp.delete.body_none")}
          action={t("action.delete")}
          name={provider.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/identity-providers/{id}", { params: { path: { id: provider.id } }, headers: ifMatch(provider.version) }));
            toast(t("idp.deleted", { name: provider.name }));
            for (const k of ["identity-providers", "info", "users"]) qc.invalidateQueries({ queryKey: [k] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// BackAddress is what has to be registered at the provider: where it sends people back to.
function BackAddress() {
  const { t } = useT();
  const info = useInfo().data;
  const [copied, setCopied] = useState(false);
  const address = `${(info?.public_url || location.origin + base).replace(/\/+$/, "")}/api/v1/auth/oidc/callback`;
  return (
    <Field label={t("idp.field.redirect")} hint={t("idp.hint.redirect")} className="col-span-2">
      {(id) => (
        <span className="flex items-center gap-2">
          <input id={id} className="field mono text-ink-2" readOnly value={address} onFocus={(e) => e.target.select()} />
          <button
            type="button"
            className="btn btn-icon flex-none"
            aria-label={t(copied ? "action.copied" : "action.copy")}
            title={t(copied ? "action.copied" : "action.copy")}
            onClick={async () => setCopied(await copyText(address))}
          >
            {copied ? <Check size={16} /> : <Copy size={16} />}
          </button>
        </span>
      )}
    </Field>
  );
}

// LookUp asks a directory about someone, with the settings as they are stored: whom a name finds,
// in which groups, and what they could do here.
function LookUp({ provider, dirty }: { provider: S["IdentityProvider"]; dirty: boolean }) {
  const { t } = useT();
  const [name, setName] = useState("");
  const look = useMutation({ mutationFn: (username: string) => call(api.POST("/identity-providers/{id}/test", { params: { path: { id: provider.id } }, body: { username } })) });
  const r = look.data;
  const answer = useRef<HTMLDivElement>(null);
  // The field stands at the sheet's end: what comes under it is brought into view.
  useEffect(() => answer.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }), [look.data, look.error]);
  return (
    <FormSection title={t("idp.section.look")}>
      <Field label={t("login.username")} hint={dirty ? t("idp.hint.look") : undefined} className="col-span-2">
        {(id) => (
          <span className="flex items-center gap-2">
            <input
              id={id}
              className="field mono"
              autoComplete="off"
              spellCheck={false}
              value={name}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key !== "Enter" || !name.trim()) return;
                // Enter looks, and does not save the sheet.
                e.preventDefault();
                look.mutate(name.trim());
              }}
            />
            <button type="button" className="btn flex-none" disabled={!name.trim() || look.isPending} onClick={() => look.mutate(name.trim())}>
              {t("idp.look")}
            </button>
          </span>
        )}
      </Field>
      {(look.error != null || r) && (
        <div ref={answer} className="col-span-2 scroll-mb-4">
          {look.error != null && <ProblemLine error={look.error} />}
          {r && !r.ok && (
            <p className="flex items-start gap-2 text-bad" role="alert">
              <span className="dot dot-bad mt-1.5" /> <span className="min-w-0 break-words">{r.detail}</span>
            </p>
          )}
          {r?.found && (
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2.5" aria-live="polite">
              <dt className="text-ink-3">{t("idp.found.name")}</dt>
              <dd>
                {r.found.display_name} <span className="mono text-ink-3">{r.found.username}</span>
              </dd>
              <dt className="text-ink-3">{t("users.col.role")}</dt>
              <dd>{r.found.role ? t(`role.${r.found.role}`) : t("idp.role.none")}</dd>
              <dt className="text-ink-3">{t("idp.found.groups")}</dt>
              <dd className="mono min-w-0 text-xs leading-5 break-words">{r.found.groups.length ? r.found.groups.map((g) => <div key={g}>{g}</div>) : t("idp.found.no_groups")}</dd>
            </dl>
          )}
        </div>
      )}
    </FormSection>
  );
}

// useProviders is the list, for the pages that name a user's provider.
export function useProviders() {
  return useQuery({ queryKey: ["identity-providers"], queryFn: () => call(api.GET("/identity-providers")) });
}
