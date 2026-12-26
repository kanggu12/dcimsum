// Importing from openDCIM: a sheet that connects, then checks, then imports. The openDCIM is kept on
// the server as it is loaded, with its password or key sealed there, so that the next import starts
// from it: the secret is typed once and never comes back to the page. Every check reads openDCIM
// again, so what is imported is what was just checked.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useState } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { Combo, Field, Segmented, TagInput, Toggle } from "../../components/Fields";
import { SecretField } from "../../components/SecretField";
import { SkField, SkText } from "../../components/Skeleton";
import { useUnsaved } from "../../components/Unsaved";
import { Confirm, Sheet, useToast } from "../../components/Layer";
import { formatTime, useT } from "../../i18n";
import { After, Options, Outcome } from "../Transfer";
import { Notes, Problems, useOpenDCIMKey } from "./Problems";
import { Steps } from "./Steps";

type Auth = "basic" | "key";
type Weights = "lb" | "kg";
type Form = { name: string; url: string; auth: Auth; user: string; secret: string; weights: Weights; ca: string; insecure: boolean; attributes: string[] };

const shape = (o?: S["OpenDCIM"]): Form => ({
  name: o?.name ?? "openDCIM",
  url: o?.url ?? "",
  auth: (o?.auth as Auth) ?? "basic",
  user: o?.user ?? "",
  secret: "",
  weights: (o?.weights as Weights) ?? "lb",
  ca: o?.ca ?? "",
  insecure: o?.insecure_tls ?? false,
  attributes: o?.attributes ?? [],
});

const bodyOf = (f: Form): S["OpenDCIMInput"] => ({
  name: f.name.trim(),
  url: f.url.trim(),
  auth: f.auth,
  user: f.user.trim(),
  secret: f.secret.trim() || undefined,
  weights: f.weights,
  ca: f.ca.trim() || undefined,
  insecure_tls: f.insecure,
  attributes: f.attributes,
});

// What openDCIM has, by kind, from how many objects of each were read.
const kinds = ["data_centers", "cabinets", "devices", "connections", "power_connections"] as const;

export function OpenDCIMImport({ onClose }: { onClose: () => void }) {
  const ctx = useT();
  const { t } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const key = useOpenDCIMKey();
  const list = useQuery({ queryKey: ["opendcims"], queryFn: () => call(api.GET("/opendcims")) });
  const stored = list.data?.items ?? [];
  // Which stored openDCIM the form is of; 0 for one not stored yet. The first stored one until the
  // person picks: most have one.
  const [picked, setPicked] = useState<number | null>(null);
  const pick = picked ?? stored[0]?.id ?? 0;
  const box = stored.find((o) => o.id === pick);
  const [f, setF] = useState<Form | null>(null);
  const form = f ?? shape(box);
  const set = (v: Partial<Form>) => setF({ ...form, ...v });
  const choose = (id: number) => {
    setPicked(id);
    setF(shape(stored.find((o) => o.id === id)));
    setFields({});
    setSaid({});
  };

  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState<"" | "try" | "read" | "store">("");
  const [error, setError] = useState("");
  const [fields, setFields] = useState<Record<string, string>>({});
  const [said, setSaid] = useState<Record<string, string>>({});
  // What the test of the connection found, and of which address and sign-in: changed after it, the
  // form is of another door, and "signed in" says nothing of that one.
  const door = JSON.stringify([pick, form.url.trim(), form.auth, form.user.trim(), form.secret, form.ca.trim(), form.insecure]);
  const [tried, setTried] = useState<{ n: number; at: string } | null>(null);
  const [removing, setRemoving] = useState(false);
  const [mode, setMode] = useState<"create" | "update">("create");
  const [skip, setSkip] = useState(false);
  const [out, setOut] = useState<S["OpenDCIMResult"] | null>(null);
  // Import is on only while the options are those checked: the openDCIM itself is read again by both.
  // Which openDCIM it is stays out: Load stores a new one and so changes it while it checks, and
  // another one is picked only on the first step, which Load leaves through a check again.
  const now = JSON.stringify([mode, skip]);
  const [checkedAt, setCheckedAt] = useState<string | null>(null);
  const checked = checkedAt === now;

  // The stored password or key goes with the settings it was given for: for another address, user,
  // way of signing in, certificate or check of the certificate it is asked for again, before
  // anything is sent, as the server asks for it then.
  const sameDoor =
    !!box?.has_secret &&
    box.url === form.url.trim().replace(/\/+$/, "") &&
    box.user === form.user.trim() &&
    box.auth === form.auth &&
    (box.ca ?? "").trim() === form.ca.trim() &&
    !!box.insecure_tls === form.insecure;
  const ready = !!form.name.trim() && !!form.url.trim() && !!form.user.trim() && (form.secret.trim() !== "" || sameDoor);

  // What a refusal names is said at its field in the page's words; what openDCIM answered stays
  // under them, in the server's words, on demand.
  const refused = (e: unknown) => {
    const all = e instanceof ApiError ? (e.problem.fields ?? []) : [];
    const at: Record<string, string> = {};
    const raw: Record<string, string> = {};
    for (const x of all) {
      const field = x.field === "body" ? "" : x.field;
      if (!field || at[field]) continue;
      if (field === "name" && x.code === "taken") at.name = t("error.taken");
      else if (field === "secret" && x.code === "required") at.secret = t(box ? "opendcim.error.secret_again" : "error.required");
      else if (field === "ca") at.ca = t("netbox.error.ca");
      else if (["url", "auth", "user", "secret"].includes(field)) at[field] = t(`opendcim.error.${field}`);
      else at[field] = t("admin.field.invalid");
      if (x.code === "invalid" && ["url", "auth", "secret"].includes(field)) raw[field] = x.message;
    }
    if (!Object.keys(at).length) return false;
    setTried(null);
    setFields(at);
    setSaid(raw);
    setStep(0);
    return true;
  };

  const tryIt = async () => {
    setBusy("try");
    setError("");
    setFields({});
    setSaid({});
    setTried(null);
    const at = door;
    try {
      const res = await call(api.POST("/opendcims/try", { body: { ...bodyOf(form), id: box?.id ?? 0 } }));
      setTried({ n: res.data_centers, at });
    } catch (e) {
      if (!refused(e)) setError(problem(e));
    } finally {
      setBusy("");
    }
  };

  // Load keeps the openDCIM as the form has it, then checks what an import would do.
  const load = async () => {
    setBusy("read");
    setError("");
    setFields({});
    setSaid({});
    try {
      let id = box?.id ?? 0;
      const changed = !box || form.secret.trim() !== "" || JSON.stringify(bodyOf({ ...form, secret: "" })) !== JSON.stringify(bodyOf(shape(box)));
      if (changed) {
        const kept = box
          ? await call(api.PUT("/opendcims/{id}", { params: { path: { id: box.id } }, body: bodyOf(form), headers: ifMatch(box.version) }))
          : await call(api.POST("/opendcims", { body: bodyOf(form) }));
        id = kept.id;
        setPicked(id);
        setF({ ...shape(kept) });
        await qc.invalidateQueries({ queryKey: ["opendcims"] });
      }
      await run(id, true);
    } catch (e) {
      if (!refused(e)) setError(problem(e));
    } finally {
      setBusy("");
    }
  };

  const run = async (id: number, dry: boolean) => {
    const at = now;
    const res = await call(api.POST("/opendcims/{id}/import", { params: { path: { id } }, body: { mode, dry_run: dry, skip_problems: skip } }));
    setOut(res);
    setCheckedAt(dry && (res.result?.problems.length ?? 0) === 0 ? at : null);
    setStep(res.result?.applied ? 2 : 1);
    if (res.result?.applied) {
      toast(t("transfer.outcome.done"));
      await qc.invalidateQueries();
    }
  };
  const runHere = async (dry: boolean) => {
    setBusy(dry ? "read" : "store");
    setError("");
    try {
      await run(pick, dry);
    } catch (e) {
      if (!refused(e)) setError(problem(e));
    } finally {
      setBusy("");
    }
  };
  const again = () => setCheckedAt(null);

  const has = (read: Record<string, number>) => {
    const what = kinds
      .filter((k) => (read[k] ?? 0) > 0)
      .map((k) => t(`opendcim.n.${k}`, { n: read[k] ?? 0 }))
      .join(", ");
    return t("opendcim.has", { what: what || t("opendcim.empty") });
  };

  // Once it was loaded, what was typed is stored with it.
  const { hold, close, question } = useUnsaved(step === 0 && JSON.stringify(form) !== JSON.stringify(shape(box)), busy === "store", onClose);
  const footer =
    step === 0 ? (
      <>
        <button className="btn" onClick={close}>
          {t("action.cancel")}
        </button>
        <button className="btn" disabled={!!busy || !ready} onClick={tryIt}>
          {t("opendcim.try")}
        </button>
        <button className="btn btn-primary" disabled={!!busy || !ready} onClick={load}>
          {t("opendcim.read")}
        </button>
      </>
    ) : step === 1 ? (
      <>
        <button className="btn" disabled={!!busy} onClick={() => setStep(0)}>
          {t("action.back")}
        </button>
        <button className="btn" disabled={!!busy} onClick={() => runHere(true)}>
          {t(out ? "transfer.check_again" : "transfer.check")}
        </button>
        {/* Says it is at work while it imports, which takes minutes: the button only went grey. */}
        <button className="btn btn-primary" disabled={!!busy || !checked} onClick={() => runHere(false)}>
          {t(busy === "store" ? "opendcim.importing.short" : "transfer.import")}
        </button>
      </>
    ) : (
      <After result={out?.result} onClose={onClose} />
    );

  const secretLabel = t(form.auth === "key" ? "opendcim.secret.key" : "opendcim.secret.basic");
  return (
    <Sheet title={t("opendcim.title")} subtitle={step > 0 ? box?.url : undefined} onClose={onClose} hold={hold} step={step} footer={footer} width={640}>
      <Steps names={[t("transfer.step.connect"), t("transfer.step.check")]} at={step} />
      {/* Until the kept ones are known: a form typed into before then would be of the wrong one. */}
      {step === 0 && list.isPending && (
        <div className="flex flex-col gap-4">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="flex flex-col gap-1.5">
              <SkText w={90} />
              <SkField w="100%" />
            </div>
          ))}
        </div>
      )}
      {step === 0 && !list.isPending && (
        <div className="flex flex-col gap-4">
          {stored.length > 0 && (
            <Field label={t("opendcim.stored")} hint={box?.imported_at ? t("opendcim.imported", { at: formatTime(ctx, box.imported_at) }) : undefined}>
              {(id) => (
                <Combo
                  id={id}
                  value={pick}
                  onChange={(v) => choose(v)}
                  options={[...stored.map((o) => ({ value: o.id, label: o.name, hint: o.url })), { value: 0, label: t("opendcim.stored.new"), rule: true }]}
                />
              )}
            </Field>
          )}
          <Field label={t("opendcim.name")} hint={t("opendcim.name.hint")} error={fields.name}>
            {(id) => <input id={id} className="field" value={form.name} aria-invalid={!!fields.name} onChange={(e) => set({ name: e.target.value })} />}
          </Field>
          <Field label={t("opendcim.url")} hint={t("opendcim.url.hint")} error={fields.url} said={said.url}>
            {(id) => (
              <input
                id={id}
                className="field mono"
                type="url"
                spellCheck={false}
                placeholder="https://dcim.example.net"
                value={form.url}
                autoFocus={!box}
                aria-invalid={!!fields.url}
                onChange={(e) => set({ url: e.target.value })}
              />
            )}
          </Field>
          <Field label={t("opendcim.auth")} hint={t(`opendcim.auth.${form.auth}.hint`)} error={fields.auth} said={said.auth}>
            {() => (
              <Segmented
                label={t("opendcim.auth")}
                value={form.auth}
                onChange={(v) => set({ auth: v })}
                options={[
                  { value: "basic", label: t("opendcim.auth.basic") },
                  { value: "key", label: t("opendcim.auth.key") },
                ]}
              />
            )}
          </Field>
          <Field label={t("opendcim.user")} hint={t("opendcim.user.hint")} error={fields.user}>
            {(id) => <input id={id} className="field" autoComplete="off" spellCheck={false} value={form.user} aria-invalid={!!fields.user} onChange={(e) => set({ user: e.target.value })} />}
          </Field>
          <Field
            label={secretLabel}
            hint={sameDoor ? t("opendcim.secret.stored") : form.auth === "key" ? t("opendcim.secret.key.hint") : t("opendcim.secret.sealed")}
            error={fields.secret}
            said={said.secret}
          >
            {(id) => <SecretField key={pick} id={id} of={{ entity: "opendcim", id: box?.id }} autoComplete="new-password" aria-invalid={!!fields.secret} value={form.secret} onChange={(secret) => set({ secret })} />}
          </Field>
          {/* What the test of the connection found, where a refusal of the password is said: at the
              foot of the form it was out of sight on a phone. */}
          {tried?.at === door && (
            <p className="flex items-center gap-2" role="status">
              <span className="dot dot-ok" />
              {t("opendcim.tried", { n: tried.n })}
            </p>
          )}
          <Field label={t("opendcim.weights")} hint={t("opendcim.weights.hint")} error={fields.weights}>
            {() => (
              <Segmented
                label={t("opendcim.weights")}
                value={form.weights}
                onChange={(v) => set({ weights: v })}
                options={[
                  { value: "lb", label: t("opendcim.weights.lb") },
                  { value: "kg", label: t("opendcim.weights.kg") },
                ]}
              />
            )}
          </Field>
          <Field label={t("opendcim.attributes")} hint={t("opendcim.attributes.hint")} error={fields.attributes} optional>
            {(id) => <TagInput id={id} value={form.attributes} onChange={(attributes) => set({ attributes })} />}
          </Field>
          <Field label={t("netbox.form.ca")} hint={t("opendcim.ca.hint")} error={fields.ca} optional>
            {(id) => <textarea id={id} className="field mono text-xs pointer-coarse:text-[16px]" rows={2} spellCheck={false} aria-invalid={!!fields.ca} value={form.ca} onChange={(e) => set({ ca: e.target.value })} />}
          </Field>
          <Toggle checked={form.insecure} onChange={(v) => set({ insecure: v })} label={t("opendcim.insecure")} />
          {box && (
            <div>
              <button className="btn btn-quiet btn-danger btn-sm btn-lead" disabled={!!busy} onClick={() => setRemoving(true)}>
                <Trash2 size={14} />
                {t("opendcim.remove")}
              </button>
            </div>
          )}
        </div>
      )}
      {step >= 1 && out && (
        <div className="flex flex-col gap-4">
          <p className="text-ink-2">{has(out.read)}</p>
          {step === 1 && (
            <>
              {/* No switch to make missing racks and rooms, as for a sheet: what openDCIM's devices stand in
                  comes with them, so it did nothing. */}
              <Options mode={mode} setMode={(m) => (setMode(m), again())} update={t("opendcim.mode.update")} />
              <Toggle checked={skip} onChange={(v) => (setSkip(v), again())} label={t("transfer.netbox.skip")} />
            </>
          )}
          {out.result && <Outcome result={out.result} />}
          {out.left_out.length > 0 && (
            <details>
              <summary className="cursor-pointer text-ink-2">{t("transfer.netbox.left_out", { n: out.left_out.length })}</summary>
              <div className="mt-2">
                <Problems problems={out.left_out} />
              </div>
            </details>
          )}
          {out.notes.length > 0 && (
            <details>
              <summary className="cursor-pointer text-ink-2">{t("transfer.netbox.notes", { n: out.notes.length })}</summary>
              <Notes notes={out.notes} where={key} />
            </details>
          )}
        </div>
      )}
      {busy === "read" && <p className="mt-4 text-ink-2">{t("opendcim.reading")}</p>}
      {busy === "store" && (
        <p className="mt-4 inline-flex items-center gap-2.5 text-ink-2" role="status">
          <span className="dot dot-info dot-wait" />
          {t("opendcim.importing")}
        </p>
      )}
      {error && (
        <div className="error-text mt-4" role="alert">
          {error}
        </div>
      )}
      {removing && box && (
        <Confirm
          title={t("opendcim.remove.title", { name: box.name })}
          body={t("opendcim.remove.body")}
          action={t("opendcim.remove")}
          onConfirm={async () => {
            await call(api.DELETE("/opendcims/{id}", { params: { path: { id: box.id } }, headers: ifMatch(box.version) }));
            toast(t("opendcim.removed", { name: box.name }));
            setPicked(null);
            setF(null);
            await qc.invalidateQueries({ queryKey: ["opendcims"] });
          }}
          onClose={() => setRemoving(false)}
        />
      )}
      {question}
    </Sheet>
  );
}
