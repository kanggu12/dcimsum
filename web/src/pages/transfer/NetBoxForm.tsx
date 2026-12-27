// The sheet of a followed NetBox: where it is and how it is read, how often, and what becomes of a
// value that was changed here. A new one is read before it is stored, so that its first run holds no
// surprise; one that is there shows on request what a run would do with what stands in the form. The
// token never comes back from the server; it is sent only when a new one is typed.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Unlink } from "lucide-react";
import { useMemo, useState } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ProblemLine } from "../../components/Bits";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Toggle } from "../../components/Fields";
import { SecretField } from "../../components/SecretField";
import { Confirm, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { Previewed } from "./RunReport";
import { Steps } from "./Steps";
import { useEvery } from "./words";

const differences = ["keep", "netbox", "add"] as const;
type Differences = (typeof differences)[number];

type Form = { name: string; url: string; token: string; ca: string; insecure: boolean; every: number; differences: Differences; partly: boolean; missing: boolean; trust: boolean; description: string };

const shape = (b?: S["NetBox"]): Form => ({
  name: b?.name ?? "NetBox",
  url: b?.url ?? "",
  token: "",
  ca: b?.ca ?? "",
  insecure: b?.insecure_tls ?? false,
  // Every night is often enough for an inventory, and what one asks for by hand comes at once.
  every: b ? (b.every_hours ?? 0) : 24,
  differences: b?.differences ?? "keep",
  partly: b?.partly ?? true,
  missing: b?.create_missing ?? false,
  trust: b?.trust_addresses ?? false,
  description: b?.description ?? "",
});

const bodyOf = (f: Form): S["NetBoxInput"] => ({
  name: f.name.trim(),
  url: f.url.trim(),
  token: f.token.trim() || undefined,
  ca: f.ca.trim() || undefined,
  insecure_tls: f.insecure,
  every_hours: f.every,
  differences: f.differences,
  partly: f.partly,
  create_missing: f.missing,
  trust_addresses: f.trust,
  description: f.description.trim() || undefined,
});

export function NetBoxForm({ box, onClose }: { box?: S["NetBox"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const every = useEvery();
  const start = useMemo(() => shape(box), [box]);
  const [f, setF] = useState<Form>(start);
  // What a run would do with the form as it stands, while it is looked at.
  const [looking, setLooking] = useState(false);
  const [removing, setRemoving] = useState(false);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const preview = useMutation({
    mutationFn: (body: S["NetBoxInput"]) => call(api.POST("/netboxes/preview", { body: { ...body, id: box?.id ?? 0 } })),
    onSuccess: () => setLooking(true),
  });

  const words = (field: string, code: string) => {
    if (field === "name" && code === "taken") return t("netbox.error.name");
    if (field === "url" && !/^https?:\/\/[^/]/i.test(f.url.trim())) return t("netbox.error.url");
    if (field === "ca") return t("netbox.error.ca");
    if (field === "token" && code === "required" && box) return t("netbox.error.token");
    return undefined;
  };
  const state = useSave({
    version: box?.version,
    form: { start, value: f, set: setF, from: (b: S["NetBox"]) => shape(b), asks: true },
    run: (version, f) => {
      const body = bodyOf(f);
      return box ? call(api.PUT("/netboxes/{id}", { params: { path: { id: box.id } }, body, headers: ifMatch(version) })) : call(api.POST("/netboxes", { body }));
    },
    done: (b) => {
      toast(box ? t("netbox.saved") : t("netbox.created", { name: b.name }));
      qc.invalidateQueries({ queryKey: ["netboxes"] });
      onClose();
    },
    words,
  });
  // What the preview was refused for stands at its field as what a save is refused for does. Why the
  // NetBox could not be read is in the server's words, which name what it answered.
  const refused = preview.error instanceof ApiError ? preview.error : null;
  const fe = (field: string) => {
    const p = refused?.field(field);
    if (!p) return state.fe(field);
    return words(field, p.code) ?? (p.code === "invalid" && (field === "url" || field === "token") ? t(`transfer.netbox.error.${field}`) : t("admin.field.invalid"));
  };
  // What NetBox answered is in the server's words, kept under the page's.
  const said = (field: string) => {
    const p = refused?.field(field);
    return p && p.code === "invalid" && (field === "url" || field === "token") && !words(field, p.code) ? p.message : undefined;
  };
  // The stored token goes with its address, certificate and check of the certificate: for others it
  // is asked for again, as the server asks for it then.
  const sameDoor = !!box?.has_secret && box.url === f.url.trim().replace(/\/+$/, "") && (box.ca ?? "").trim() === f.ca.trim() && !!box.insecure_tls === f.insecure;
  const ready = !!f.name.trim() && !!f.url.trim() && (f.token.trim() !== "" || sameDoor);
  const look = (
    <button className={box ? "btn" : "btn btn-primary"} disabled={!ready || preview.isPending} onClick={() => preview.mutate(bodyOf(f))}>
      {preview.isPending ? t("transfer.pick.reading") : t(box ? "netbox.preview" : "action.next")}
    </button>
  );
  const everies = [1, 6, 12, 24, 72, 168, 0];
  if (!everies.includes(f.every)) everies.unshift(f.every);

  return (
    <EditSheet
      title={box ? box.name : t("netbox.add")}
      subtitle={looking ? t("netbox.preview.lead") : undefined}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={ready}
      width={looking ? 640 : 520}
      creating={!box}
      saveLabel={box ? undefined : t("netbox.form.start")}
      // A new one goes by what it would take in to the button that stores it.
      primary={!box && !looking ? look : undefined}
      problem={preview.error}
      step={looking ? 1 : 0}
      footerStart={
        looking ? (
          <button className="btn" onClick={() => setLooking(false)}>
            {t("action.back")}
          </button>
        ) : !box ? (
          // A large NetBox takes a while, and the button alone would not say that this is so.
          preview.isPending && (
            <span role="status" className="min-w-0 text-ink-2 max-sm:hidden">
              {t("transfer.netbox.reading")}
            </span>
          )
        ) : (
          <>
              <button className="btn btn-quiet btn-danger" onClick={() => setRemoving(true)} aria-label={t("netbox.remove")}>
                <Unlink size={14} /> <span className="max-sm:hidden">{t("netbox.remove")}</span>
              </button>
              {look}
          </>
        )
      }
    >
      {!box && <Steps names={[t("transfer.step.connect"), t("transfer.step.check")]} at={looking ? 1 : 0} />}
      {looking && preview.data ? (
        <Previewed report={preview.data} partly={f.partly} />
      ) : (
        <>
          {preview.error && !refused?.problem.fields?.length && (
            <div className="mb-4">
              <ProblemLine error={preview.error} />
            </div>
          )}
          <FormSection title={t("netbox.form.section.where")}>
            <Field label={t("netbox.form.name")} error={fe("name")} className="col-span-2">
              {(id) => <input id={id} className="field" autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name")} />}
            </Field>
            <Field label={t("transfer.netbox.url")} hint={t("transfer.netbox.url.hint")} error={fe("url")} said={said("url")} className="col-span-2">
              {(id) => (
                <input id={id} className="field mono" type="url" autoFocus={!box} autoComplete="off" spellCheck={false} placeholder="https://netbox.example.net" value={f.url} onChange={(e) => set({ url: e.target.value })} aria-invalid={!!fe("url")} />
              )}
            </Field>
            <Field label={t("transfer.netbox.token")} hint={t("netbox.form.token.hint")} error={fe("token")} said={said("token")} className="col-span-2">
              {(id) => <SecretField id={id} of={{ entity: "netbox", id: box?.id }} autoComplete="new-password" placeholder={sameDoor ? t("netbox.form.unchanged") : ""} value={f.token} onChange={(token) => set({ token })} aria-invalid={!!fe("token")} />}
            </Field>
            <Field label={t("netbox.form.ca")} hint={t("netbox.form.ca.hint")} error={fe("ca")} optional className="col-span-2">
              {(id) => <textarea id={id} className="field mono text-[12px] pointer-coarse:text-[16px]" rows={3} spellCheck={false} value={f.ca} onChange={(e) => set({ ca: e.target.value })} aria-invalid={!!fe("ca")} />}
            </Field>
            <div className="col-span-2">
              <Toggle checked={f.insecure} onChange={(v) => set({ insecure: v })} label={t("transfer.netbox.insecure")} />
            </div>
          </FormSection>
          <FormSection title={t("netbox.form.section.how")}>
            <Field label={t("netbox.form.every")} className="col-span-2">
              {(id) => <Combo id={id} value={f.every} onChange={(v) => set({ every: v })} options={everies.map((h) => ({ value: h, label: every(h) }))} />}
            </Field>
            <Field label={t("netbox.form.differences")} hint={t(`netbox.differences.${f.differences}.hint`)} className="col-span-2">
              {(id) => <Combo<Differences> id={id} value={f.differences} onChange={(v) => set({ differences: v })} options={differences.map((v) => ({ value: v, label: t(`netbox.differences.${v}`) }))} />}
            </Field>
            <div className="col-span-2">
              <Toggle checked={f.partly} onChange={(v) => set({ partly: v })} label={t("transfer.netbox.skip")} />
            </div>
            <div className="col-span-2">
              <Toggle checked={f.missing} onChange={(v) => set({ missing: v })} label={t("transfer.missing")} />
            </div>
            <div className="col-span-2 flex flex-col gap-1">
              <Toggle checked={f.trust} onChange={(v) => set({ trust: v })} label={t("netbox.form.trust")} />
              <p className="text-[12px] text-ink-3">{t(f.trust ? "netbox.form.trust.on" : "netbox.form.trust.off")}</p>
            </div>
            <Field label={t("netbox.form.description")} optional className="col-span-2">
              {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} />}
            </Field>
          </FormSection>
        </>
      )}
      {removing && box && (
        <Confirm
          title={t("netbox.remove.title", { name: box.name })}
          body={t("netbox.remove.body")}
          action={t("netbox.remove")}
          onClose={() => setRemoving(false)}
          onConfirm={async () => {
            await call(api.DELETE("/netboxes/{id}", { params: { path: { id: box.id } }, headers: ifMatch(box.version) }));
            toast(t("netbox.removed", { name: box.name }));
            qc.invalidateQueries({ queryKey: ["netboxes"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
