// A provider's sheet: how it is reached, which groups have which role, and a look at what it says of
// someone: asked of a directory, and with SAML by a try (Saml.tsx). The secret never comes back from the
// server: it is sent only when it is typed.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronRight, Trash2, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { useInfo } from "../../api/queries";
import { ProblemLine } from "../../components/Bits";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, TagInput, Toggle } from "../../components/Fields";
import { Places } from "../../components/Where";
import { SecretField } from "../../components/SecretField";
import { Confirm, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { adGroups, adUser, bodyOf, ready, sameSecret, shape, variants, type Form, type Variant } from "./provider";
import { CopyRow, Metadata, OwnKeys, ToProvider, Try } from "./Saml";
import { useProviderTest } from "./Providers";
import { base } from "../../lib/base";

// tried is a try that the browser came back from, whose answer is shown.
export function ProviderForm({ provider, tried, onSaved, onClose }: { provider?: S["IdentityProvider"]; tried?: string; onSaved?: (p: S["IdentityProvider"]) => void; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const test = useProviderTest();
  const start = useMemo(() => shape(provider), [provider]);
  const [f, setF] = useState<Form>(start);
  const [about, setAbout] = useState(provider?.saml);
  const [deleting, setDeleting] = useState(false);
  // The rest is open when something in it is not what it usually is.
  const [more, setMore] = useState(
    !!provider &&
      (provider.kind === "oidc"
        ? !!(provider.scopes || provider.username_claim || provider.groups_claim)
        : provider.kind === "saml"
          ? !!(provider.allow_unsolicited || provider.ca)
          : start.variant === "ad"
            ? provider.user_filter !== adUser || provider.group_filter !== adGroups || provider.group_base_dn !== provider.base_dn
            : !!(provider.user_filter || provider.username_attr || provider.group_base_dn || provider.group_filter)),
  );
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const oidc = f.variant === "oidc";
  const saml = f.variant === "saml";
  const ad = f.variant === "ad";
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  const state = useSave({
    version: provider?.version,
    form: { start, value: f, set: setF, from: (p: S["IdentityProvider"]) => shape(p), asks: true },
    run: (version, f) => {
      const body = bodyOf(f);
      return provider ? call(api.PUT("/identity-providers/{id}", { params: { path: { id: provider.id } }, body, headers: ifMatch(version) })) : call(api.POST("/identity-providers", { body }));
    },
    done: (p) => {
      if (provider) toast(t("idp.saved"));
      else toast(t("idp.created", { name: p.name }), "ok", { action: { label: test.words(p), run: () => test.run(p) } });
      for (const k of ["identity-providers", "info", "me"]) qc.invalidateQueries({ queryKey: [k] });
      if (tried && onSaved) onSaved(p);
      else onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("idp.error.name");
      if (field === "issuer" && code === "taken") return t("idp.error.entity");
      if (field === "secret") return t(f.variant === "oidc" ? "idp.error.client_secret" : "idp.error.password");
      const key = `idp.error.${field}`;
      const text = t(key);
      return text === key ? undefined : text;
    },
  });
  const fe = state.fe;
  const kept = sameSecret(f, provider);
  const mono =
    (field: "issuer" | "client_id" | "scopes" | "username_claim" | "groups_claim" | "sign_in_url" | "name_claim" | "email_claim" | "bind_dn" | "base_dn" | "user_filter" | "username_attr" | "group_base_dn" | "group_filter", placeholder?: string) =>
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
                // The issuer is an address in one kind and an entity ID in another.
                onChange={(v) => set({ variant: v, secret: "", issuer: "" })}
                options={variants.map((k) => ({ value: k, label: t(`idp.kind.${k}`), hint: t(`idp.kind.${k}.hint`) }))}
              />
            )}
          </Field>
        )}
        <Field label={t("idp.col.name")} hint={oidc || saml ? t("idp.hint.name") : undefined} error={fe("name")} className="col-span-2">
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
        ) : saml ? (
          <>
            {/* What was read has fields of its own only under Advanced: what is wrong with it is said here while that is closed. */}
            <Metadata f={f} set={set} about={about} onAbout={setAbout} error={fe("metadata_url") ?? (more ? undefined : (fe("issuer") ?? fe("sign_in_url") ?? fe("certificates")))} />
            <ToProvider />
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

      {saml && (
        <FormSection title={t("idp.saml.section.names")}>
          <Field label={t("idp.saml.field.username")} className="max-sm:col-span-2">
            {mono("username_claim", about?.names.username ?? "username")}
          </Field>
          <Field label={t("idp.saml.field.name")} className="max-sm:col-span-2">
            {mono("name_claim", about?.names.name ?? "displayName")}
          </Field>
          <Field label={t("idp.saml.field.email")} className="max-sm:col-span-2">
            {mono("email_claim", about?.names.email ?? "email")}
          </Field>
          <Field label={t("idp.saml.field.groups")} className="max-sm:col-span-2">
            {mono("groups_claim", about?.names.groups ?? "groups")}
          </Field>
          <p className="hint col-span-2 -mt-3">{t(about?.maker ? "idp.saml.names.of" : "idp.saml.names", { maker: t(`idp.saml.maker.${about?.maker || "other"}`) })}</p>
        </FormSection>
      )}

      <FormSection title={t("idp.section.roles")}>
        {(["admin", "operator", "viewer"] as const).map((r) => (
          <Field key={r} label={t("idp.field.groups", { role: t(`role.${r}`) })} hint={r === "viewer" ? t(oidc || saml ? "idp.hint.groups" : "idp.hint.groups_ldap") : undefined} className="col-span-2">
            {(id) => <TagInput whole id={id} value={f[`${r}_groups`]} onChange={(v) => set({ [`${r}_groups`]: v })} placeholder={ad ? "DCIM Admins" : `dcim-${r}s`} />}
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

      <PlaceGroups value={f.place_groups} onChange={(place_groups) => set({ place_groups })} placeholder={ad ? "DCIM Seoul" : "dcim-seoul"} error={fe("place_groups")} />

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
            ) : saml ? (
              <>
                <div className="col-span-2">
                  <Toggle checked={f.allow_unsolicited} onChange={(v) => set({ allow_unsolicited: v })} label={t("idp.saml.unsolicited")} />
                  <div className="hint">{t("idp.saml.unsolicited.hint")}</div>
                </div>
                <Field label={t("idp.saml.entity")} error={fe("issuer")} className="col-span-2">
                  {mono("issuer", "https://sso.example.com/idp")}
                </Field>
                <Field label={t("idp.saml.sign_in")} error={fe("sign_in_url")} className="col-span-2">
                  {mono("sign_in_url", "https://sso.example.com/sso")}
                </Field>
                <Field label={t("idp.saml.certificates.pem")} error={fe("certificates")} className="col-span-2">
                  {(id) => (
                    <textarea
                      id={id}
                      className="field mono text-xs pointer-coarse:text-[16px]"
                      rows={4}
                      spellCheck={false}
                      placeholder="-----BEGIN CERTIFICATE-----"
                      value={f.certificates}
                      onChange={(e) => {
                        set({ certificates: e.target.value });
                        // What is known of the certificates is of those that were read.
                        setAbout(about && { ...about, certificates: [] });
                      }}
                      aria-invalid={!!fe("certificates")}
                    />
                  )}
                </Field>
                <OwnKeys />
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
            <Field label={t("idp.field.ca")} hint={t(oidc ? "idp.hint.ca" : saml ? "idp.saml.ca.hint" : "idp.hint.ca_ldap")} error={fe("ca")} className="col-span-2">
              {(id) => (
                <textarea
                  id={id}
                  className="field mono text-xs pointer-coarse:text-[16px]"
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
      {provider?.kind === "saml" && <Try provider={provider} tried={tried} dirty={dirty} />}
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

// PlaceGroups are the groups whose people see some places and not everything, each with its places. A group with none sees
// what is of their teams alone.
function PlaceGroups({ value, onChange, placeholder, error }: { value: Form["place_groups"]; onChange: (v: Form["place_groups"]) => void; placeholder: string; error?: string }) {
  const { t } = useT();
  const put = (i: number, v: Partial<Form["place_groups"][number]>) => onChange(value.map((g, n) => (n === i ? { ...g, ...v } : g)));
  return (
    <FormSection title={t("idp.section.places")}>
      <div className="col-span-2 flex flex-col gap-4">
        <p className="hint !mt-0">{t("idp.places.hint")}</p>
        {value.map((g, i) => (
          <div key={i} className="grid grid-cols-2 gap-x-4 gap-y-3 border-b border-line-soft pb-4">
            <Field label={t("idp.places.group")} className="max-sm:col-span-2">
              {(id) => (
                <span className="flex items-center gap-2">
                  <input id={id} className="field mono min-w-0 flex-1" autoComplete="off" spellCheck={false} maxLength={500} placeholder={placeholder} value={g.name} onChange={(e) => put(i, { name: e.target.value })} />
                  <button type="button" className="btn btn-quiet btn-icon btn-sm" aria-label={t("where.remove", { name: g.name })} title={t("where.remove", { name: g.name }).trim()} onClick={() => onChange(value.filter((_, n) => n !== i))}>
                    <X size={14} />
                  </button>
                </span>
              )}
            </Field>
            <Field label={t("idp.places.role")} className="max-sm:col-span-2">
              {() => <Segmented value={g.role} onChange={(role) => put(i, { role })} options={(["viewer", "operator"] as const).map((r) => ({ value: r, label: t(`role.${r}`) }))} />}
            </Field>
            <div className="col-span-2">
              <Places label={t("where.places")} first={g.role} value={g.places ?? []} onChange={(places) => put(i, { places })} />
            </div>
          </div>
        ))}
        {error && <div className="error-text">{error}</div>}
        {value.every((g) => g.name.trim()) && (
          <button type="button" className="btn btn-sm self-start" onClick={() => onChange([...value, { name: "", role: "viewer", places: [] }])}>
            {t("idp.places.add")}
          </button>
        )}
      </div>
    </FormSection>
  );
}

// BackAddress is what has to be registered at the provider: where it sends people back to.
function BackAddress() {
  const { t } = useT();
  const info = useInfo().data;
  return <CopyRow label={t("idp.field.redirect")} hint={t("idp.hint.redirect")} text={`${(info?.public_url || location.origin + base).replace(/\/+$/, "")}/api/v1/auth/oidc/callback`} />;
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
  useEffect(() => void answer.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }), [look.data, look.error]);
  return (
    <FormSection title={t("idp.section.look")}>
      <Field label={t("login.username")} hint={dirty ? t("idp.hint.look") : undefined} className="col-span-2">
        {(id) => (
          <span className="flex items-center gap-2 max-sm:flex-wrap">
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
              <dd>{r.found.role ? `${t(`role.${r.found.role}`)}${r.found.everywhere ? "" : `, ${t("where.some")}`}` : t("idp.role.none")}</dd>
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
