// The parts of a provider's sheet that are SAML's: what the provider's metadata says, what the provider is
// told of dcimsum, dcimsum's own certificates, and a try that shows what an answer brings.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Download, FileUp, LogIn, Plus, Trash2 } from "lucide-react";
import { Fragment, useEffect, useRef, useState, type ReactNode } from "react";
import { api, ApiError, call, type S } from "../../api/client";
import { ErrorNote, ProblemLine } from "../../components/Bits";
import { withCode } from "../../components/Code";
import { FormSection } from "../../components/EditSheet";
import { Field } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { SkeletonRows } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { copyText } from "../../lib/copy";
import { toBeRead, type Form } from "./provider";

type Certificate = S["SAMLCertificate"];

const day = (iso: string) => iso.slice(0, 10);

// endOf is how a certificate stands: good, soon over (30 days), or over.
export function endOf(c: Pick<Certificate, "not_after">, now = Date.now()): "ok" | "warn" | "bad" {
  const left = new Date(c.not_after).getTime() - now;
  return left <= 0 ? "bad" : left < 30 * 86_400_000 ? "warn" : "ok";
}

// lastEnd is the end of the certificate that is good the longest: with it the sign-ins end.
export const lastEnd = (all: Certificate[]): Certificate | undefined => all.reduce<Certificate | undefined>((a, c) => (a && a.not_after >= c.not_after ? a : c), undefined);

export function useSAML(on = true) {
  return useQuery({ queryKey: ["saml"], queryFn: () => call(api.GET("/saml")), enabled: on, retry: false });
}

// CertificateLine is one certificate: whose it is, until when it is good, and the fingerprint to compare.
function CertificateLine({ c, children }: { c: Certificate; children?: ReactNode }) {
  const { t } = useT();
  const state = endOf(c);
  return (
    <div className="min-w-0">
      <div className="flex items-center gap-2">
        <span className={`dot dot-${state}`} />
        <span className="min-w-0 truncate">{c.subject}</span>
        <span className={`flex-none ${state === "bad" ? "text-bad" : "text-ink-2"}`}>{t(state === "bad" ? "idp.saml.ended" : "idp.saml.until", { day: day(c.not_after) })}</span>
        {children}
      </div>
      <div className="mono mt-0.5 pl-4 text-xs text-ink-3">
        {/* It breaks between two bytes and in none. */}
        {c.sha256.split(":").map((b, i) => (
          <Fragment key={i}>
            {i > 0 && (
              <>
                :<wbr />
              </>
            )}
            {b}
          </Fragment>
        ))}
      </div>
    </div>
  );
}

// Metadata is where the provider's metadata is read, from its address or a file, and what was in it.
export function Metadata({ f, set, about, onAbout, error }: { f: Form; set: (v: Partial<Form>) => void; about?: S["SAMLAbout"]; onAbout: (a: S["SAMLAbout"]) => void; error?: string }) {
  const { t } = useT();
  const file = useRef<HTMLInputElement>(null);
  const read = useMutation({
    mutationFn: (from: { url?: string; xml?: string }) => call(api.POST("/saml/metadata", { body: { ...from, ...(from.url && f.ca.trim() ? { ca: f.ca.trim() } : {}) } })),
    onSuccess: (r, from) => {
      set({ issuer: r.issuer, sign_in_url: r.sign_in_url, certificates: r.certificates, metadata_url: from.url ?? "", read_from: from.url ?? "" });
      onAbout(r.about);
    },
  });
  const url = f.metadata_url.trim();
  const why = read.error instanceof ApiError ? (read.error.problem.fields?.[0]?.message ?? read.error.problem.detail) : "";
  const shown = !!f.issuer && !toBeRead(f);
  return (
    <>
      <Field label={t("idp.saml.metadata")} hint={t("idp.saml.metadata.hint")} error={read.error ? t("idp.saml.read.bad", { why: why ?? "" }) : error} className="col-span-2">
        {(id) => (
          <span className="flex items-center gap-2">
            <input
              id={id}
              className="field mono"
              autoComplete="off"
              spellCheck={false}
              placeholder="https://sso.example.com"
              value={f.metadata_url}
              onChange={(e) => (read.reset(), set({ metadata_url: e.target.value }))}
              onKeyDown={(e) => {
                if (e.key !== "Enter" || !url) return;
                // Enter reads, and does not save the sheet.
                e.preventDefault();
                read.mutate({ url });
              }}
              aria-invalid={!!read.error || !!error}
            />
            <button type="button" className="btn flex-none" disabled={!url || read.isPending} onClick={() => read.mutate({ url })}>
              {t("idp.saml.read")}
            </button>
            <input ref={file} type="file" accept=".xml,application/xml,text/xml,application/samlmetadata+xml" className="hidden" aria-label={t("idp.saml.file")} onChange={(e) => (void e.target.files?.[0]?.text().then((xml) => read.mutate({ xml })), (e.target.value = ""))} />
            <button type="button" className="btn btn-icon flex-none" aria-label={t("idp.saml.file")} title={t("idp.saml.file")} disabled={read.isPending} onClick={() => file.current?.click()}>
              <FileUp size={16} />
            </button>
          </span>
        )}
      </Field>
      {shown && (
        <dl className="col-span-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2.5" aria-live="polite">
          <dt className="text-ink-3">{t("idp.saml.entity")}</dt>
          <dd className="mono break-all">{f.issuer}</dd>
          <dt className="text-ink-3">{t("idp.saml.sign_in")}</dt>
          <dd className="mono break-all">{f.sign_in_url}</dd>
          {about && about.certificates.length > 0 && (
            <>
              <dt className="text-ink-3">{t("idp.saml.certificates")}</dt>
              <dd className="flex min-w-0 flex-col gap-2">
                {about.certificates.map((c) => (
                  <CertificateLine key={c.sha256} c={c} />
                ))}
              </dd>
            </>
          )}
        </dl>
      )}
    </>
  );
}

// CopyRow is a value that is to be put in elsewhere, whole at any width: cut off at the end of a field, two
// addresses that begin the same cannot be told apart.
export function CopyRow({ label, hint, text, children }: { label: string; hint?: string; text: string; children?: ReactNode }) {
  const { t } = useT();
  const [copied, setCopied] = useState(false);
  return (
    <Field label={label} hint={hint} className="col-span-2">
      {(id) => (
        <span className="flex items-start gap-2">
          <output id={id} className="field mono value">
            {/* A long one breaks after a slash. */}
            {(text.match(/[^/]+\/*|\/+/g) ?? []).map((part, i) => (
              <Fragment key={i}>
                {part}
                <wbr />
              </Fragment>
            ))}
          </output>
          <button type="button" className="btn btn-icon flex-none" aria-label={t(copied ? "action.copied" : "action.copy")} title={t(copied ? "action.copied" : "action.copy")} onClick={async () => setCopied(await copyText(text))}>
            {copied ? <Check size={16} /> : <Copy size={16} />}
          </button>
          {children}
        </span>
      )}
    </Field>
  );
}

// ToProvider is what the provider is told of dcimsum. Its metadata has all of it; the two addresses are for a
// provider that asks for them one by one.
export function ToProvider() {
  const { t } = useT();
  const self = useSAML();
  if (self.error instanceof ApiError && self.error.problem.code === "no_public_url")
    return (
      <p className="col-span-2 flex items-start gap-2 text-ink-2">
        <span className="dot dot-warn mt-1.5" /> <span className="min-w-0">{withCode(t("error.no_public_url"))}</span>
      </p>
    );
  if (self.error)
    return (
      <div className="col-span-2">
        <ErrorNote error={self.error} retry={() => self.refetch()} />
      </div>
    );
  const s = self.data;
  return (
    <>
      <CopyRow label={t("idp.saml.self")} text={s?.metadata_url ?? ""}>
        <a className="btn btn-icon flex-none" href={s?.metadata_url && new URL(s.metadata_url).pathname} download="dcimsum-saml.xml" aria-label={t("idp.saml.download")} title={t("idp.saml.download")}>
          <Download size={16} />
        </a>
      </CopyRow>
      <CopyRow label={t("idp.saml.acs")} hint={t("idp.saml.self.hint")} text={s?.answer_address ?? ""} />
    </>
  );
}

// OwnKeys are dcimsum's certificates: the one in use, and the next one while the providers are told of it.
export function OwnKeys() {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const self = useSAML();
  const [ending, setEnding] = useState<S["SAMLKey"] | null>(null);
  const add = useMutation({
    mutationFn: () => call(api.POST("/saml/keys")),
    onSuccess: (r) => (qc.setQueryData(["saml"], r), toast(t("idp.saml.key.added"))),
  });
  if (self.error) return null;
  const keys = self.data?.keys;
  return (
    <div className="col-span-2">
      <div className="label">{t("idp.saml.keys")}</div>
      {!keys ? (
        <table className="w-full">
          <tbody>
            <SkeletonRows rows={1} cols={[""]} />
          </tbody>
        </table>
      ) : (
        <div className="flex flex-col gap-2.5">
          {keys.map((k) => (
            <CertificateLine key={k.id} c={k}>
              {keys.length > 1 && <span className="tag">{t(k.in_use ? "idp.saml.key.now" : "idp.saml.key.next")}</span>}
              {keys.length > 1 && (
                <button type="button" className="btn btn-sm btn-icon btn-quiet btn-danger ml-auto flex-none" aria-label={t("action.delete")} title={t("action.delete")} onClick={() => setEnding(k)}>
                  <Trash2 size={14} />
                </button>
              )}
            </CertificateLine>
          ))}
          {keys.length === 1 && (
            <div>
              <button type="button" className="btn btn-sm" disabled={add.isPending} onClick={() => add.mutate()}>
                <Plus size={14} /> {t("idp.saml.key.add")}
              </button>
            </div>
          )}
          {add.error != null && <ProblemLine error={add.error} />}
        </div>
      )}
      <div className="hint">{t(keys && keys.length > 1 ? "idp.saml.keys.two" : "idp.saml.keys.hint")}</div>
      {ending && (
        <Confirm
          title={t("idp.saml.key.delete", { day: day(ending.not_after) })}
          body={t(ending.in_use ? "idp.saml.key.delete_now" : "idp.saml.key.delete_next")}
          action={t("action.delete")}
          onClose={() => setEnding(null)}
          onConfirm={async () => {
            await call(api.DELETE("/saml/keys/{id}", { params: { path: { id: ending.id } } }));
            await qc.invalidateQueries({ queryKey: ["saml"] });
          }}
        />
      )}
    </div>
  );
}

// useTry sends the browser to a provider for a sign-in that signs nobody in. It comes back to the provider's sheet.
export function useTry() {
  return useMutation({
    mutationFn: (id: number) => call(api.POST("/identity-providers/{id}/tries", { params: { path: { id } } })),
    onSuccess: (r) => location.assign(r.address),
  });
}

// Try begins a sign-in that signs nobody in, and shows what came of it when the browser is back.
export function Try({ provider, tried, dirty }: { provider: S["IdentityProvider"]; tried?: string; dirty: boolean }) {
  const { t } = useT();
  const begin = useTry();
  const result = useQuery({
    // Read again with each version of the settings: a change of the groups shows in the same answer.
    queryKey: ["identity-providers", provider.id, "try", tried, provider.version],
    queryFn: () => call(api.GET("/identity-providers/{id}/tries/{try}", { params: { path: { id: provider.id, try: tried ?? "" } } })),
    enabled: !!tried,
    retry: false,
  });
  const r = result.data;
  const answer = useRef<HTMLDivElement>(null);
  // It stands at the sheet's end, and is what the browser came back for.
  useEffect(() => void ((r || result.error) && answer.current?.scrollIntoView({ block: "start" })), [r, result.error]);
  const found = r?.found;
  return (
    <div ref={answer} className="border-b border-line pb-5 last:border-b-0 last:pb-0 [&]:pt-4">
      <FormSection title={t("idp.saml.try.title")}>
        <div className="col-span-2">
          <button type="button" className="btn" disabled={dirty || begin.isPending} onClick={() => begin.mutate(provider.id)}>
            <LogIn size={14} /> {t(tried ? "idp.saml.try.again" : "idp.saml.try")}
          </button>
          <div className="hint">{t(dirty ? "idp.saml.try.dirty" : "idp.saml.try.hint")}</div>
          {begin.error != null && <ProblemLine error={begin.error} />}
        </div>
        {result.error != null && (
          <p className="col-span-2 text-ink-2">{t("idp.saml.try.gone")}</p>
        )}
        {r?.done && (
          <>
            <p className={`col-span-2 flex items-start gap-2 ${r.ok ? "" : "text-bad"}`} role={r.ok ? "status" : "alert"}>
              <span className={`dot mt-1.5 ${r.ok ? "dot-ok" : "dot-bad"}`} />
              <span className="min-w-0 break-words">
                {r.ok && found ? t("idp.saml.try.ok", { name: found.display_name || found.username, role: t(`role.${found.role}`) }) : !found ? t("idp.saml.try.bad", { why: r.detail ?? "" }) : r.detail ? t("idp.saml.try.no_name") : t("idp.saml.try.no_role")}
              </span>
            </p>
            {found && (
              <dl className="col-span-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2.5">
                <dt className="text-ink-3">{t("login.username")}</dt>
                <dd className="mono break-all">{found.username || "-"}</dd>
                <dt className="text-ink-3">{t("idp.saml.field.name")}</dt>
                <dd>{found.display_name || "-"}</dd>
                <dt className="text-ink-3">{t("idp.saml.field.email")}</dt>
                <dd className="mono break-all">{r.email || "-"}</dd>
                <dt className="text-ink-3">{t("idp.found.groups")}</dt>
                <dd className="mono min-w-0 text-xs leading-5 break-words">{found.groups.length ? found.groups.map((g) => <div key={g}>{g}</div>) : t("idp.found.no_groups")}</dd>
              </dl>
            )}
            {found && (
              <div className="col-span-2">
                <div className="label">{t("idp.saml.try.sent")}</div>
                <dl className="grid gap-y-2.5">
                  {[{ name: "NameID", values: r.name_id ? [r.name_id] : [], friendly_name: r.format?.split(":").pop() }, ...r.attributes].map((a, i) => (
                    <div key={i} className="min-w-0">
                      <dt className="mono text-xs break-all text-ink-3">
                        {a.name}
                        {a.friendly_name && ` (${a.friendly_name})`}
                      </dt>
                      <dd className="mono min-w-0 text-xs leading-5 break-all">{a.values.length ? a.values.map((v, n) => <div key={n}>{v}</div>) : "-"}</dd>
                    </div>
                  ))}
                </dl>
              </div>
            )}
          </>
        )}
      </FormSection>
    </div>
  );
}
