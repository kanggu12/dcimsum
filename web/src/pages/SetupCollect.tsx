// The last step of the first run, for an installation started empty: one credential and one
// rule that gives it to every device, in one short form, so that the first collection has
// something to sign in with. It can be skipped; the access pages do the same and more later.
import { useState, type FormEvent } from "react";
import { api, call } from "../api/client";
import { useProblemText } from "../components/Bits";
import { Field, Segmented } from "../components/Fields";
import { useT } from "../i18n";

type Way = "ssh_password" | "ssh_key" | "bmc";

export function CollectStep({ done }: { done: () => void }) {
  const { t } = useT();
  const problem = useProblemText();
  const [way, setWay] = useState<Way>("ssh_password");
  const [username, setUsername] = useState("");
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // A credential made before the rule failed is not made again on the next try: its name is
  // taken by then.
  const [made, setMade] = useState<{ id: number; way: Way } | null>(null);
  const purpose = way === "bmc" ? "bmc" : "ssh";

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      let id = made?.way === way ? made.id : 0;
      if (!id) {
        const c = await call(api.POST("/credentials", { body: { name: t(`setup.collect.name.${purpose}`), kind: way, username: username.trim(), secret, sudo: "none" } }));
        id = c.id;
        setMade({ id, way });
      }
      await call(api.POST("/credential-rules", { body: { purpose, match: "all", value: "", credential_id: id, priority: 0 } }));
      done();
    } catch (err) {
      setError(problem(err));
      setBusy(false);
    }
  };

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
            }}
            options={(["ssh_password", "ssh_key", "bmc"] as const).map((k) => ({ value: k, label: t(`access.kind.${k}`) }))}
          />
        )}
      </Field>
      <Field label={t("access.col.username")}>
        {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={username} onChange={(e) => setUsername(e.target.value)} />}
      </Field>
      {way === "ssh_key" ? (
        <Field label={t("access.field.key")}>
          {(id) => (
            <textarea id={id} className="field mono" rows={5} spellCheck={false} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" value={secret} onChange={(e) => setSecret(e.target.value)} />
          )}
        </Field>
      ) : (
        <Field label={t("access.field.password")}>
          {/* new-password keeps the browser from filling in the admin's own dcimsum password. */}
          {(id) => <input id={id} className="field mono" type="password" autoComplete="new-password" value={secret} onChange={(e) => setSecret(e.target.value)} />}
        </Field>
      )}
      {error && <div className="text-bad">{error}</div>}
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
