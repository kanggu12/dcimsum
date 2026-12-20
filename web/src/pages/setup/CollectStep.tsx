// The accounts to collect with: one for the servers' own system over SSH, one for their BMCs,
// either or both, each kept with a rule that gives it to every device, so that the first
// collection has something to sign in with. It can be passed over; the access pages do the same
// and more later.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { useState, type FormEvent, type ReactNode } from "react";
import { ApiError, api, call, type S } from "../../api/client";
import { ErrorNote, useProblemText } from "../../components/Bits";
import { useFieldText } from "../../components/EditSheet";
import { Combo, Field, PasswordField, Segmented } from "../../components/Fields";
import { useT } from "../../i18n";
import { Foot } from "./Foot";

type Purpose = "ssh" | "bmc";
type SSH = "ssh_password" | "ssh_key";
type Sudo = "none" | "nopasswd" | "password";

export function CollectStep({ next, back }: { next: () => void; back?: () => void }) {
  const rules = useQuery({ queryKey: ["credential-rules"], queryFn: () => call(api.GET("/credential-rules")) });
  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) });
  const failed = rules.error ?? credentials.error;
  if (failed) return <ErrorNote error={failed} retry={() => (rules.refetch(), credentials.refetch())} />;
  // As high as the form that comes, so that the card does not grow under the pointer.
  if (!rules.data || !credentials.data) return <div className="min-h-[370px]" aria-busy="true" />;
  // The account every device gets already, of each way: for someone who comes back to the step.
  const kept = (p: Purpose) => {
    const rule = rules.data.items.find((r) => r.purpose === p && r.match === "all");
    return rule && credentials.data.items.find((c) => c.id === rule.credential_id);
  };
  return <Accounts kept={{ ssh: kept("ssh"), bmc: kept("bmc") }} next={next} back={back} />;
}

function Accounts({ kept, next, back }: { kept: Record<Purpose, S["Credential"] | undefined>; next: () => void; back?: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const problem = useProblemText();
  const [way, setWay] = useState<SSH>("ssh_password");
  const [ssh, setSsh] = useState({ username: "", secret: "", passphrase: "", sudo: "none" as Sudo });
  const [bmc, setBmc] = useState({ username: "", secret: "" });
  // Whose account was refused, with the answer: its fields say what is wrong with them.
  const [err, setErr] = useState<{ of: Purpose; error: ApiError } | null>(null);
  const [busy, setBusy] = useState(false);
  // A credential made before its rule failed, or before the other account did, is not made again
  // on the next try: its name is taken by then.
  const [made, setMade] = useState<Partial<Record<Purpose, { id: number; rule: boolean }>>>({});

  // What the server found wrong is said under the field, in the words the access page's form of a
  // credential uses.
  const words = (field: string, code: string) => {
    if (field === "secret" && way === "ssh_key") return t("access.error.key");
    if (field === "passphrase") return code === "required" ? t("access.error.passphrase_required") : t("access.error.passphrase");
    return undefined;
  };
  const ofSsh = useFieldText(err?.of === "ssh" ? err.error : null, words);
  const ofBmc = useFieldText(err?.of === "bmc" ? err.error : null);

  // root needs no sudo, and a key is no password to give it.
  const root = ssh.username.trim() === "root";
  const sudo: Sudo = root ? "none" : way === "ssh_key" && ssh.sudo === "password" ? "nopasswd" : ssh.sudo;
  const given = (p: Purpose) => !kept[p] && !made[p]?.rule && (p === "ssh" ? !!ssh.username.trim() && !!ssh.secret : !!bmc.username.trim() && !!bmc.secret);
  const begun = (p: Purpose) => !kept[p] && !made[p]?.rule && (p === "ssh" ? !!ssh.username.trim() || !!ssh.secret : !!bmc.username.trim() || !!bmc.secret);
  // Half an account is neither saved nor passed over: the button waits for the other half.
  const half = (["ssh", "bmc"] as const).some((p) => begun(p) && !given(p));
  const any = given("ssh") || given("bmc");
  // missing says under the half not given yet what the button waits for: it was only greyed out.
  const missing = (p: Purpose, part: "username" | "secret") => {
    if (!begun(p) || given(p)) return undefined;
    const a = p === "ssh" ? ssh : bmc;
    if (part === "username") return a.username.trim() ? undefined : t(p === "ssh" && way === "ssh_key" ? "setup.collect.needs_user_key" : "setup.collect.needs_user");
    return a.secret ? undefined : t("setup.collect.needs_name");
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (busy || half) return;
    setBusy(true);
    setErr(null);
    const done = { ...made };
    let of: Purpose = "ssh";
    try {
      for (of of ["ssh", "bmc"] as const) {
        if (!given(of)) continue;
        const body: S["CredentialInput"] =
          of === "ssh"
            ? { name: t("setup.collect.name.ssh"), kind: way, username: ssh.username.trim(), secret: ssh.secret, passphrase: way === "ssh_key" ? ssh.passphrase : "", sudo }
            : { name: t("setup.collect.name.bmc"), kind: "bmc", username: bmc.username.trim(), secret: bmc.secret, sudo: "none" };
        done[of] ??= { id: (await call(api.POST("/credentials", { body }))).id, rule: false };
        await call(api.POST("/credential-rules", { body: { purpose: of, match: "all", value: "", credential_id: done[of]!.id, priority: 0 } }));
        done[of] = { id: done[of]!.id, rule: true };
      }
      for (const k of ["credentials", "credential-rules"]) await qc.invalidateQueries({ queryKey: [k] });
      next();
    } catch (e) {
      setMade(done);
      setErr({ of, error: e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", code: "internal", detail: String(e) }) });
      setBusy(false);
    }
  };
  // A refusal of no field shown here is said under the form: the server's code in words, or the
  // fields this form has no place for.
  const others = [...ofSsh.stray(), ...ofBmc.stray()];
  const general = !err ? "" : others.length ? others.map((x) => x.text).join(" ") : err.error.problem.fields?.length ? "" : problem(err.error);

  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <p className="text-ink-2">{t("setup.collect.lead")}</p>
      <Account title={t("setup.collect.ssh")} kept={kept.ssh}>
        <Segmented<SSH>
          label={t("setup.collect.way")}
          value={way}
          onChange={(v) => {
            setWay(v);
            setSsh({ ...ssh, secret: "", passphrase: "" });
            setErr(null);
          }}
          options={(["ssh_password", "ssh_key"] as const).map((k) => ({ value: k, label: t(`setup.collect.${k}`) }))}
        />
        <div className="grid gap-x-4 gap-y-3 sm:grid-cols-2">
          <Field label={t("access.col.username")} hint={missing("ssh", "username")} error={ofSsh.fe("username")}>
            {(id) => <input id={id} className="field mono" autoFocus autoComplete="off" spellCheck={false} value={ssh.username} onChange={(e) => setSsh({ ...ssh, username: e.target.value })} aria-invalid={!!ofSsh.fe("username")} />}
          </Field>
          {way === "ssh_password" ? (
            <Field label={t("access.field.password")} hint={missing("ssh", "secret")} error={ofSsh.fe("secret")}>
              {/* new-password keeps the browser from filling in the admin's own dcimsum password. */}
              {(id) => <PasswordField id={id} autoComplete="new-password" value={ssh.secret} onChange={(e) => setSsh({ ...ssh, secret: e.target.value })} aria-invalid={!!ofSsh.fe("secret")} />}
            </Field>
          ) : (
            <Field label={t("access.field.passphrase")} error={ofSsh.fe("passphrase")} optional>
              {(id) => <PasswordField id={id} autoComplete="new-password" value={ssh.passphrase} onChange={(e) => setSsh({ ...ssh, passphrase: e.target.value })} aria-invalid={!!ofSsh.fe("passphrase")} />}
            </Field>
          )}
          {way === "ssh_key" && (
            <Field label={t("access.field.key")} hint={missing("ssh", "secret")} error={ofSsh.fe("secret")} className="sm:col-span-2">
              {(id) => (
                <textarea
                  id={id}
                  className="field mono"
                  rows={4}
                  spellCheck={false}
                  placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                  value={ssh.secret}
                  onChange={(e) => setSsh({ ...ssh, secret: e.target.value })}
                  aria-invalid={!!ofSsh.fe("secret")}
                />
              )}
            </Field>
          )}
          {/* Asked of an account that is not root's, once there is one. */}
          {ssh.username.trim() !== "" && !root && (
            <Field label={t("access.col.sudo")} hint={t("access.sudo.hint")} error={ofSsh.fe("sudo")} className="sm:col-span-2">
              {(id) => (
                <Combo<Sudo>
                  id={id}
                  value={sudo}
                  onChange={(v) => setSsh({ ...ssh, sudo: v })}
                  options={(["none", "nopasswd", "password"] as const).filter((s) => s !== "password" || way === "ssh_password").map((s) => ({ value: s, label: t(`access.sudo.${s}`) }))}
                />
              )}
            </Field>
          )}
        </div>
      </Account>
      <Account title={t("setup.collect.bmc")} kept={kept.bmc}>
        <div className="grid gap-x-4 gap-y-3 sm:grid-cols-2">
          <Field label={t("access.col.username")} hint={missing("bmc", "username")} error={ofBmc.fe("username")}>
            {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} value={bmc.username} onChange={(e) => setBmc({ ...bmc, username: e.target.value })} aria-invalid={!!ofBmc.fe("username")} />}
          </Field>
          <Field label={t("access.field.password")} hint={missing("bmc", "secret")} error={ofBmc.fe("secret")}>
            {(id) => <PasswordField id={id} autoComplete="new-password" value={bmc.secret} onChange={(e) => setBmc({ ...bmc, secret: e.target.value })} aria-invalid={!!ofBmc.fe("secret")} />}
          </Field>
        </div>
      </Account>
      {general && <div className="text-bad">{general}</div>}
      <Foot back={back} busy={busy}>
        {/* With an account here already, or none begun, the step is left as it is. */}
        {!any && !half && !!(kept.ssh || kept.bmc) ? (
          <button type="button" className="btn btn-primary" onClick={next}>
            {t("action.next")}
          </button>
        ) : (
          <>
            <button type="button" className="btn btn-quiet" disabled={busy} onClick={next}>
              {t("setup.skip")}
            </button>
            <button className="btn btn-primary" disabled={busy || half || !any}>
              {t("setup.collect.save")}
            </button>
          </>
        )}
      </Foot>
    </form>
  );
}

// Account is one of the two: its name over its fields, or the account that is there already.
function Account({ title, kept, children }: { title: string; kept?: S["Credential"]; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3 border-t border-line pt-4">
      <h2 className="flex items-center gap-2 text-[14px]">
        {title}
        {kept && (
          <span className="ml-auto flex items-center gap-1.5 text-[13px] font-normal text-ink-2">
            <Check size={14} className="text-[var(--accent)]" />
            <span className="mono">{kept.username}</span>
          </span>
        )}
      </h2>
      {!kept && children}
    </section>
  );
}
