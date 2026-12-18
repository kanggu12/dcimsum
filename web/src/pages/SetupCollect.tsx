// The last step of the first run, for an installation started empty: one credential and one
// rule that gives it to every device, in one short form, so that the first collection has
// something to sign in with. It can be skipped; the access pages do the same and more later.
import { useState, type FormEvent } from "react";
import { ApiError, api, call } from "../api/client";
import { useProblemText } from "../components/Bits";
import { useFieldText } from "../components/EditSheet";
import { Field, Segmented } from "../components/Fields";
import { useT } from "../i18n";

type Way = "ssh_password" | "ssh_key" | "bmc";

export function CollectStep({ done }: { done: () => void }) {
  const { t } = useT();
  const problem = useProblemText();
  const [way, setWay] = useState<Way>("ssh_password");
  const [username, setUsername] = useState("");
  const [secret, setSecret] = useState("");
  // A key locked with a passphrase needs it: without the field such a key could not be given
  // here at all.
  const [passphrase, setPassphrase] = useState("");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  // What the server found wrong is said under the field, in the words the access page's form of
  // a credential uses: here it was one line for all ("Some values are not right."), which did not
  // say that the key was not one, or that it was locked.
  const { fe, stray } = useFieldText(err, (field, code) => {
    if (field === "secret") return way === "ssh_key" ? t("access.error.key") : undefined;
    if (field === "passphrase") return code === "required" ? t("access.error.passphrase_required") : t("access.error.passphrase");
    return undefined;
  });
  // A credential made before the rule failed is not made again on the next try: its name is
  // taken by then.
  const [made, setMade] = useState<{ id: number; way: Way } | null>(null);
  const purpose = way === "bmc" ? "bmc" : "ssh";

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      let id = made?.way === way ? made.id : 0;
      if (!id) {
        const body = { name: t(`setup.collect.name.${purpose}`), kind: way, username: username.trim(), secret, passphrase: way === "ssh_key" ? passphrase : "", sudo: "none" as const };
        const c = await call(api.POST("/credentials", { body }));
        id = c.id;
        setMade({ id, way });
      }
      await call(api.POST("/credential-rules", { body: { purpose, match: "all", value: "", credential_id: id, priority: 0 } }));
      done();
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", code: "internal", detail: String(e) }));
      setBusy(false);
    }
  };
  // A refusal of no field shown here is said under the form: the server's code in words, or the
  // fields this form has no place for.
  const others = stray();
  const general = !err ? "" : others.length ? others.map((x) => x.text).join(" ") : err.problem.fields?.length ? "" : problem(err);

  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <p className="text-ink-2">{t("setup.collect.lead")}</p>
      <Field label={t("setup.collect.way")}>
        {() => (
          <Segmented<Way>
            value={way}
            onChange={(v) => {
              setWay(v);
              setSecret("");
              setPassphrase("");
              setErr(null);
            }}
            options={(["ssh_password", "ssh_key", "bmc"] as const).map((k) => ({ value: k, label: t(`access.kind.${k}`) }))}
          />
        )}
      </Field>
      <Field label={t("access.col.username")} error={fe("username")}>
        {(id) => (
          <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={username} onChange={(e) => setUsername(e.target.value)} aria-invalid={!!fe("username")} />
        )}
      </Field>
      {way === "ssh_key" ? (
        <>
          <Field label={t("access.field.key")} error={fe("secret")}>
            {(id) => (
              <textarea
                id={id}
                className="field mono"
                rows={5}
                spellCheck={false}
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                aria-invalid={!!fe("secret")}
              />
            )}
          </Field>
          <Field label={t("access.field.passphrase")} hint={t("access.passphrase.hint")} error={fe("passphrase")} optional>
            {(id) => (
              <input id={id} className="field mono" type="password" autoComplete="new-password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} aria-invalid={!!fe("passphrase")} />
            )}
          </Field>
        </>
      ) : (
        <Field label={t("access.field.password")} error={fe("secret")}>
          {/* new-password keeps the browser from filling in the admin's own dcimsum password. */}
          {(id) => <input id={id} className="field mono" type="password" autoComplete="new-password" value={secret} onChange={(e) => setSecret(e.target.value)} aria-invalid={!!fe("secret")} />}
        </Field>
      )}
      {general && <div className="text-bad">{general}</div>}
      <div className="mt-1 flex justify-end gap-2">
        <button type="button" className="btn btn-quiet" disabled={busy} onClick={done}>
          {t("setup.collect.skip")}
        </button>
        <button className="btn btn-primary" disabled={busy || username.trim() === "" || secret === ""}>
          {t("setup.collect.save")}
        </button>
      </div>
    </form>
  );
}
