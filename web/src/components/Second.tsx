// The second step of a sign-in: the code from the phone. Its field at sign-in, setting it up with a picture for the app,
// and the recovery codes, which are shown once.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Download, Smartphone } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ask } from "../api/ask";
import { ApiError, api, call, type S } from "../api/client";
import { useInfo } from "../api/queries";
import { useT } from "../i18n";
import { copyText } from "../lib/copy";
import { save } from "../lib/file";
import { qr, qrPath } from "../lib/qr";
import { ProblemLine, useProblemText } from "./Bits";
import { Field, PasswordField } from "./Fields";
import { SkText } from "./Skeleton";

// typesHere is whether somebody enters their password in dcimsum, and so can have a second step here: a provider with a page
// of its own has its own.
export const typesHere = (u: S["User"], providers?: S["IdentityProvider"][]) => !u.provider_id || providers?.find((p) => p.id === u.provider_id)?.kind === "ldap";

// SecondState is how many of them have it on, for the tile of the setting that asks it of all of them.
export function SecondState() {
  const { t } = useT();
  const users = useQuery(ask.users());
  const providers = useQuery(ask.providers());
  const those = users.data && providers.data && users.data.items.filter((u) => !u.disabled && typesHere(u, providers.data.items));
  return (
    <div className="contents">
      <dt className="min-w-0 truncate text-ink-2">{t("second.users")}</dt>
      <dd className="text-right whitespace-nowrap text-ink-2">
        {those ? t("second.users.n", { n: those.filter((u) => u.second_step).length, all: those.length }) : users.error || providers.error ? "-" : <SkText w={48} />}
      </dd>
    </div>
  );
}

// six is a code of the app, written with a space in the middle or without one.
const six = (code: string) => /^\d{6}$/.test(code.replace(/\s/g, ""));

// CodeField takes a code of the app and, where a recovery code does as well (either), one of those. The sixth digit sends
// it: there is nothing left to say.
export function CodeField({ value, onChange, onWhole, error, label, hint, either, focus, busy }: { value: string; onChange: (v: string) => void; onWhole?: (v: string) => void; error?: string; label?: string; hint?: ReactNode; either?: boolean; focus?: boolean; busy?: boolean }) {
  const { t } = useT();
  return (
    <Field label={label ?? t("second.code")} hint={hint ?? (either ? t("second.code.either") : undefined)} error={error}>
      {(id) => (
        <input
          id={id}
          className="field mono tracking-[0.08em]"
          autoFocus={focus}
          // Phones offer the code of the app over their keys by this, and digits where only digits do.
          autoComplete="one-time-code"
          inputMode={either ? "text" : "numeric"}
          autoCapitalize="off"
          spellCheck={false}
          readOnly={busy}
          value={value}
          onChange={(e) => {
            const v = e.target.value;
            onChange(v);
            if (six(v) && !six(value)) onWhole?.(v);
          }}
          aria-invalid={!!error}
        />
      )}
    </Field>
  );
}

// codeError is what to say of a code that was not taken, by its field in the answer.
export function useCodeError() {
  const { t } = useT();
  return (err: unknown): string | undefined => {
    const f = err instanceof ApiError ? err.field("code") : undefined;
    if (!f) return undefined;
    return t(f.code === "used" || f.code === "clock" ? `error.${f.code}` : "error.bad_code");
  };
}

// Picture is the address for the app as a QR code, dark on white in either theme.
function Picture({ text, label }: { text: string; label: string }) {
  const code = qr(text);
  if (!code) return null;
  const { d, side } = qrPath(code);
  return (
    <svg viewBox={`0 0 ${side} ${side}`} shapeRendering="crispEdges" role="img" aria-label={label} className="w-[212px] rounded-xs">
      <rect width={side} height={side} fill="#fff" />
      <path d={d} fill="#000" />
    </svg>
  );
}

// useSecondSetup turns the second step on: the password once more when the sign-in was a while ago, the picture and a first
// code, and the recovery codes. It gives what is shown and the button for it, as it stands in a dialog and in a card.
export function useSecondSetup({ onDone, onOn }: { onDone: () => void; onOn?: () => void }): { title: string; body: ReactNode; button: ReactNode; stage: "wait" | "password" | "app" | "codes" } {
  const { t } = useT();
  const codeError = useCodeError();
  const [begun, setBegun] = useState<S["SecondStepBegun"] | null>(null);
  const [password, setPassword] = useState<string | null>(null);
  const [code, setCode] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const form = "second-setup";
  const begin = async (pw?: string) => {
    setBusy(true);
    setErr(null);
    try {
      setBegun(await call(api.POST("/auth/second-step", { body: { password: pw } })));
    } catch (e) {
      const needed = e instanceof ApiError && e.field("password");
      if (needed && password === null) setPassword("");
      if (!needed || needed.code !== "needed") setErr(e);
    } finally {
      setBusy(false);
    }
  };
  // Once, also where React draws everything twice to find mistakes: a second secret would take the first one's place.
  const asked = useRef(false);
  useEffect(() => {
    if (asked.current) return;
    asked.current = true;
    void begin();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- when it opens
  }, []);
  const confirm = async (code: string) => {
    if (busy) return;
    setBusy(true);
    setErr(null);
    try {
      setCodes((await call(api.PUT("/auth/second-step", { body: { code: code.trim() } }))).codes);
      onOn?.();
    } catch (e) {
      setErr(e);
      setCode("");
    } finally {
      setBusy(false);
    }
  };
  const stage = codes ? "codes" : begun ? "app" : password !== null ? "password" : "wait";
  const wrong = err instanceof ApiError && err.field("password") ? t("second.password.wrong") : undefined;
  const other = err != null && !wrong && !codeError(err) ? <ProblemLine error={err} /> : null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (stage === "password") void begin(password ?? "");
    else void confirm(code);
  };
  const body =
    stage === "codes" ? (
      <Recovery codes={codes!} />
    ) : stage === "password" ? (
      <form id={form} onSubmit={submit} className="flex flex-col gap-4">
        <p className="text-ink-2">{t("second.password.body")}</p>
        <Field label={t("login.password")} error={wrong}>
          {(id) => <PasswordField id={id} autoFocus autoComplete="current-password" value={password ?? ""} onChange={(e) => setPassword(e.target.value)} aria-invalid={!!wrong} />}
        </Field>
        {other}
      </form>
    ) : (
      <form id={form} onSubmit={submit} className="grid gap-x-6 gap-y-4 sm:grid-cols-[212px_1fr]">
        {/* Its place is kept while the secret is on its way. */}
        <div className="aspect-square w-[212px] rounded-xs bg-[var(--track)] max-sm:mx-auto">{begun && <Picture text={begun.address} label={t("second.picture")} />}</div>
        <div className="flex min-w-0 flex-col gap-4">
          <div>
            <p className="text-ink">{t("second.scan")}</p>
            <p className="hint">{t("second.scan.type")}</p>
            {begun ? <Secret text={begun.secret} /> : <SkText w={190} />}
          </div>
          {/* On the phone itself there is no other camera to hold before the picture: the app takes the address. */}
          {begun && (
            <a className="btn self-start pointer-fine:hidden" href={begun.address}>
              <Smartphone size={14} /> {t("second.open_app")}
            </a>
          )}
          <div className="mt-auto">
            <CodeField label={t("second.first")} value={code} onChange={setCode} onWhole={(v) => void confirm(v)} error={codeError(err)} focus busy={busy} />
          </div>
          {other}
        </div>
      </form>
    );
  const button =
    stage === "codes" ? (
      <button className="btn btn-primary" onClick={onDone}>
        {t("second.kept")}
      </button>
    ) : (
      <button type="submit" form={form} className="btn btn-primary" disabled={busy || (stage === "password" ? !password : !begun || !six(code))}>
        {t(stage === "password" ? "action.next" : "second.turn_on")}
      </button>
    );
  return { title: t(stage === "codes" ? "second.codes.title" : "second.setup.title"), body, button, stage };
}

// Secret is the secret in groups of four, to type into an app that reads no picture, and to copy on a phone, where the
// picture is on the same screen as the app.
function Secret({ text }: { text: string }) {
  const { t } = useT();
  const [copied, setCopied] = useState(false);
  return (
    <div className="mt-1.5 flex items-start gap-2">
      <span className="mono min-w-0 flex-1 pt-[5px] text-[13px] leading-5 text-ink select-all">{text}</span>
      <button type="button" className="btn btn-quiet btn-icon btn-sm flex-none" aria-label={t("action.copy")} title={t("action.copy")} onClick={() => void copyText(text.replace(/ /g, "")).then(setCopied)}>
        {copied ? <Check size={14} /> : <Copy size={14} />}
      </button>
    </div>
  );
}

// Recovery is new recovery codes, two in a row, with buttons that copy them and that keep them in a file.
export function Recovery({ codes }: { codes: string[] }) {
  const { t } = useT();
  const name = useInfo().data?.name || "dcimsum";
  const [copied, setCopied] = useState(false);
  const text = codes.join("\n") + "\n";
  return (
    <div>
      <p className="text-ink-2">{t("second.codes.body")}</p>
      <ul aria-label={t("second.codes")} className="mono mt-4 grid justify-between gap-x-6 gap-y-1.5 text-ink select-text min-[440px]:grid-cols-[auto_auto]">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <div className="mt-4 flex flex-wrap gap-3">
        <button type="button" className="btn" onClick={() => void copyText(text).then(setCopied)}>
          {copied ? <Check size={14} /> : <Copy size={14} />} {copied ? t("action.copied") : t("action.copy")}
        </button>
        <button type="button" className="btn" onClick={() => save(new Blob([t("second.codes.file", { name }) + "\n\n" + text], { type: "text/plain" }), `${name.replace(/[\\/:*?"<>|\s]+/g, "-")}-recovery-codes.txt`)}>
          <Download size={14} /> {t("second.codes.save")}
        </button>
      </div>
    </div>
  );
}

// useSecondLogin is the code at sign-in: whether it is asked for, and what was said of the last one. Those who have no
// second step never hear of it.
export function useSecondLogin() {
  const { t } = useT();
  const problem = useProblemText();
  const [code, setCode] = useState<string | null>(null);
  return {
    code,
    setCode,
    // said is what an answer to a sign-in means: "" where the code is what is missing, and the page asks for it.
    said: (err: unknown): string => {
      if (!(err instanceof ApiError) || err.status !== 401) return problem(err);
      switch (err.code) {
        case "code_needed":
          setCode("");
          return "";
        case "bad_code":
        case "code_used":
          setCode("");
          return problem(err);
      }
      setCode(null);
      return t("login.wrong");
    },
  };
}

// useSecondChanged reads again what shows how a second step stands.
export function useSecondChanged() {
  const qc = useQueryClient();
  return () => {
    for (const k of ["me", "users"]) void qc.invalidateQueries({ queryKey: [k] });
  };
}
