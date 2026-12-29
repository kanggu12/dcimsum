// The accounts to collect with: one for the servers' own system over SSH, one for their BMCs,
// either or both, each kept with a rule that gives it to every device, so that the first
// collection has something to sign in with. It can be passed over; the access pages do the same
// and more later.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { useState, type FormEvent, type ReactNode } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote, useProblemText } from "../../components/Bits";
import { useFieldText } from "../../components/EditSheet";
import { Combo, Field, PasswordField, Segmented } from "../../components/Fields";
import { useT } from "../../i18n";
import { Foot } from "./Foot";

type Purpose = "ssh" | "bmc";
type SSH = "ssh_password" | "ssh_key";
type Sudo = "none" | "nopasswd" | "password";

export function CollectStep({ next, over, back }: { next: () => void; over: () => void; back?: () => void }) {
  const { t } = useT();
  const rules = useQuery({ queryKey: ["credential-rules"], queryFn: () => call(api.GET("/credential-rules")) });
  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) });
  const failed = [rules, credentials].filter((q) => q.error && !q.data);
  if (failed[0])
    return (
      <div className="flex flex-col gap-4">
        <ErrorNote error={failed[0].error} retry={() => failed.forEach((q) => void q.refetch())} />
        <Foot back={back}>
          <button type="button" className="btn" onClick={over}>
            {t("setup.skip")}
          </button>
        </Foot>
      </div>
    );
  // As high as the form that comes, so that the card does not grow under the pointer.
  if (!rules.data || !credentials.data) return <div className="min-h-[300px]" aria-busy="true" />;
  // The account every device gets already, of each way: for someone who comes back to the step.
  const there = (p: Purpose) => {
    const rule = rules.data.items.find((r) => r.purpose === p && r.match === "all");
    return rule && credentials.data.items.find((c) => c.id === rule.credential_id);
  };
  const loose = (name: string, p: Purpose) => credentials.data.items.find((c) => c.name === name && (c.kind === "bmc") === (p === "bmc"));
  return <Accounts there={{ ssh: there("ssh"), bmc: there("bmc") }} loose={loose} next={next} over={over} back={back} />;
}

function Accounts({ there, loose, next, over, back }: { there: Record<Purpose, S["Credential"] | undefined>; loose: (name: string, p: Purpose) => S["Credential"] | undefined; next: () => void; over: () => void; back?: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const problem = useProblemText();
  // What was saved here, before it was read again: a credential made before its rule failed, or before the other account
  // did, is not made once more on the next try, and what is typed for it then is put into it.
  const [made, setMade] = useState<Partial<Record<Purpose, { of: S["Credential"]; rule: boolean }>>>({});
  const own = (p: Purpose) => {
    const [a, b] = [there[p], made[p]?.rule ? made[p].of : undefined];
    return a && b ? (a.version >= b.version ? a : b) : (a ?? b);
  };
  const [way, setWay] = useState<SSH>("ssh_password");
  const [ssh, setSsh] = useState({ username: "", secret: "", passphrase: "", sudo: "none" as Sudo });
  const [bmc, setBmc] = useState({ username: "", secret: "" });
  // An account that is there is shown, until it is asked to be another: the search said that it was refused.
  const [changing, setChanging] = useState<Partial<Record<Purpose, boolean>>>({});
  const kept = { ssh: changing.ssh ? undefined : own("ssh"), bmc: changing.bmc ? undefined : own("bmc") };
  const change = (p: Purpose) => {
    const c = own(p)!;
    if (p === "ssh") {
      setWay(c.kind === "ssh_key" ? "ssh_key" : "ssh_password");
      setSsh({ username: c.username, secret: "", passphrase: "", sudo: (c.sudo as Sudo) ?? "none" });
    } else setBmc({ username: c.username, secret: "" });
    setChanging((x) => ({ ...x, [p]: true }));
  };
  // Whose account was refused, with the answer: its fields say what is wrong with them.
  const [err, setErr] = useState<{ of: Purpose; error: ApiError } | null>(null);
  const [busy, setBusy] = useState(false);
  // The keyboard begins at the way on where the account is there already, and stays in the fields once something was typed.
  const [typed, setTyped] = useState(false);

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
  const given = (p: Purpose) => !kept[p] && (p === "ssh" ? !!ssh.username.trim() && !!ssh.secret : !!bmc.username.trim() && !!bmc.secret);
  const begun = (p: Purpose) => !kept[p] && (p === "ssh" ? !!ssh.username.trim() || !!ssh.secret : !!bmc.username.trim() || !!bmc.secret);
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
        const has = own(of);
        const body: S["CredentialInput"] =
          of === "ssh"
            ? { name: has?.name ?? t("setup.collect.name.ssh"), kind: way, username: ssh.username.trim(), secret: ssh.secret, passphrase: way === "ssh_key" ? ssh.passphrase : "", sudo }
            : { name: has?.name ?? t("setup.collect.name.bmc"), kind: "bmc", username: bmc.username.trim(), secret: bmc.secret, sudo: "none" };
        // One of the step's own name without its rule was left when the step was cut short.
        const was = has ?? done[of]?.of ?? loose(body.name, of);
        const now = was
          ? await call(api.PUT("/credentials/{id}", { params: { path: { id: was.id } }, body, headers: ifMatch(was.version) }))
          : await call(api.POST("/credentials", { body }));
        done[of] = { of: now, rule: !!has };
        // The rule of one that was there gives it to every device already.
        if (!has) await call(api.POST("/credential-rules", { body: { purpose: of, match: "all", value: "", credential_id: now.id, priority: 0 } }));
        done[of] = { of: now, rule: true };
        const saved = of;
        setChanging((x) => ({ ...x, [saved]: false }));
      }
      await Promise.all(["credentials", "credential-rules"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
      next();
    } catch (e) {
      // The first of the two may have been saved: it stands there with its name, to be changed as any other.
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
    <form onSubmit={save} onInput={() => typed || setTyped(true)} className="flex flex-col gap-4">
      <p className="text-ink-2">{t("setup.collect.lead")}</p>
      <div className="-mx-6 grid border-y border-line @min-[620px]:grid-cols-2">
        <Account title={t("setup.collect.ssh")} kept={kept.ssh} onChange={() => change("ssh")}>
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
          <div className="grid gap-4 sm:grid-cols-2">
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
        <Account title={t("setup.collect.bmc")} kept={kept.bmc} onChange={() => change("bmc")}>
          <p className="flex h-7 items-center text-ink-3">{t("setup.collect.bmc.ways")}</p>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("access.col.username")} hint={missing("bmc", "username")} error={ofBmc.fe("username")}>
              {(id) => <input id={id} className="field mono" autoFocus={!!changing.bmc} autoComplete="off" spellCheck={false} value={bmc.username} onChange={(e) => setBmc({ ...bmc, username: e.target.value })} aria-invalid={!!ofBmc.fe("username")} />}
            </Field>
            <Field label={t("access.field.password")} hint={missing("bmc", "secret")} error={ofBmc.fe("secret")}>
              {(id) => <PasswordField id={id} autoComplete="new-password" value={bmc.secret} onChange={(e) => setBmc({ ...bmc, secret: e.target.value })} aria-invalid={!!ofBmc.fe("secret")} />}
            </Field>
          </div>
        </Account>
      </div>
      {general && <div className="text-bad">{general}</div>}
      <Foot back={back} busy={busy}>
        {/* With an account here already, or none begun, the step is left as it is. */}
        {!any && !half && !!(kept.ssh || kept.bmc) ? (
          <button type="button" className="btn btn-primary" onClick={next} autoFocus={!typed && !!kept.ssh && !changing.bmc}>
            {t("action.next")}
          </button>
        ) : (
          <>
            <button type="button" className="btn btn-quiet" disabled={busy} onClick={there.ssh || there.bmc ? next : over}>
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

// Account is one of the two: its name over its fields, or the account that is there already. In a wide card they stand side
// by side, with the fields of the second in the line of those of the first.
function Account({ title, kept, onChange, children }: { title: string; kept?: S["Credential"]; onChange: () => void; children: ReactNode }) {
  const { t } = useT();
  return (
    <section className="flex min-w-0 flex-col gap-3 border-line px-6 py-5 not-first:border-t @min-[620px]:not-first:border-t-0 @min-[620px]:not-first:border-l">
      <h2>{title}</h2>
      {kept ? (
        <div className="flex h-8 items-center gap-2">
          <Check size={14} className="flex-none text-[var(--accent)]" />
          <span className="mono min-w-0 truncate">{kept.username}</span>
          <button type="button" className="btn btn-sm ml-auto" onClick={onChange}>
            {t("setup.collect.change")}
          </button>
        </div>
      ) : (
        children
      )}
    </section>
  );
}
