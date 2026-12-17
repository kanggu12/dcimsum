// Sign-in and the first run. Both are a single card in the middle of the desk, with the mark
// above it: nothing else is on the page until someone is signed in.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import { ApiError, api, call, setCsrf, type S } from "../api/client";
import { useProblemText } from "../components/Bits";
import { Combo, Field } from "../components/Fields";
import { Logo } from "../components/Logo";
import { useT, type Locale } from "../i18n";

// foot is a line under the card, outside it: a note about the form rather than part of it.
function Card({ title, children, wide, foot }: { title: ReactNode; children: ReactNode; wide?: boolean; foot?: ReactNode }) {
  return (
    <div className="grid min-h-dvh place-items-center px-4 py-10">
      <div className={`w-full ${wide ? "max-w-[560px]" : "max-w-[380px]"}`}>
        <div className="mb-6 flex items-center justify-center gap-2.5 text-ink">
          <Logo size={28} />
          <span className="text-[20px] font-semibold tracking-tight">dcimsum</span>
        </div>
        {/* The heading's capitals stand 24 px in, as the sides and the button's foot do: its
            line has some 8 px over the capitals. */}
        <div className="panel px-6 pt-4 pb-6" style={{ boxShadow: "var(--shadow)" }}>
          <h1 className="mb-5">{title}</h1>
          {children}
        </div>
        {foot && <div className="mt-4 px-6 text-center text-xs text-ink-3">{foot}</div>}
      </div>
    </div>
  );
}

// signedIn takes the answer of a sign-in into the app: the CSRF value for writes, and the
// person's own language and theme.
function useSignedIn() {
  const qc = useQueryClient();
  return (me: S["Me"]) => {
    setCsrf(me.csrf ?? "");
    if (me.user.locale) localStorage.setItem("dcimsum.locale", me.user.locale);
    localStorage.setItem("dcimsum.theme", me.user.theme);
    qc.setQueryData(["me"], me);
  };
}

export function Login() {
  const { t } = useT();
  const signedIn = useSignedIn();
  const problem = useProblemText();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      signedIn(await call(api.POST("/auth/login", { body: { username, password } })));
    } catch (err) {
      setError(err instanceof ApiError && err.status === 401 ? t("login.wrong") : problem(err));
      setPassword("");
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card title={t("login.title")} foot={t("login.reset", { cmd: "dcimsum admin reset-password" })}>
      <form onSubmit={submit} className="flex flex-col gap-4">
        <Field label={t("login.username")}>
          {(id) => <input id={id} className="field" autoComplete="username" autoFocus value={username} onChange={(e) => setUsername(e.target.value)} />}
        </Field>
        <Field label={t("login.password")}>
          {(id) => (
            <input id={id} className="field" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          )}
        </Field>
        {error && (
          <div className="flex items-start gap-2 text-bad" role="alert">
            <span className="dot dot-bad mt-1.5" />
            {error}
          </div>
        )}
        <button className="btn btn-primary mt-1" disabled={busy || !username || !password}>
          {t("login.submit")}
        </button>
      </form>
    </Card>
  );
}

const steps = ["admin", "install", "start"] as const;

// Steps is the wizard's progress: three named steps, the done ones ticked.
function Steps({ at }: { at: (typeof steps)[number] }) {
  const { t } = useT();
  const n = steps.indexOf(at);
  return (
    <ol className="mb-6 flex items-center gap-2">
      {steps.map((s, i) => (
        <li key={s} className="flex flex-1 items-center gap-2">
          <span
            className={`grid h-5 w-5 flex-none place-items-center rounded-full border text-xs ${
              i < n ? "border-[var(--ink)] bg-[var(--ink)] text-[var(--panel)]" : i === n ? "border-[var(--ink)] text-ink" : "border-line-2 text-ink-3"
            }`}
          >
            {i < n ? <Check size={12} /> : i + 1}
          </span>
          <span className={`truncate ${i === n ? "font-semibold" : "text-ink-3"}`}>{t(`setup.step.${s}`)}</span>
          {i < steps.length - 1 && <span className="mx-1 h-px flex-1 bg-[var(--line-2)]" />}
        </li>
      ))}
    </ol>
  );
}

export function Setup({ state, me }: { state: S["SetupState"]; me: S["Me"] | null }) {
  const { t } = useT();
  return (
    <Card title={t("setup.title")} wide>
      <Steps at={state.step === "done" ? "start" : state.step} />
      {state.step === "admin" && <AdminStep />}
      {state.step === "install" && me && <InstallStep />}
      {state.step === "start" && me && <StartStep example={state.example_available} />}
    </Card>
  );
}

function takeCodeFromURL(): string {
  const url = new URL(window.location.href);
  const code = url.searchParams.get("code") ?? "";
  if (code) {
    url.searchParams.delete("code");
    window.history.replaceState(null, "", url.pathname + url.search + url.hash);
  }
  return code;
}

function AdminStep() {
  const { t, locale } = useT();
  const signedIn = useSignedIn();
  const qc = useQueryClient();
  const problem = useProblemText();
  // The link the server prints carries the code; it is taken once and dropped from the address
  // bar, so that it is not left in the browser's history or on a shared screen.
  const [f, setF] = useState(() => ({ code: takeCodeFromURL(), username: "admin", display_name: "", password: "", password2: "", locale: locale as Locale }));
  // With the code given by the link, the password is the first thing to type.
  const [codeGiven] = useState(() => f.code !== "");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const mismatch = f.password2 !== "" && f.password !== f.password2;
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });
  const fieldError = (name: string) => {
    const p = err?.field(name);
    if (!p) return undefined;
    if (name === "code") return t("setup.code.wrong");
    return p.code === "weak" ? t("error.weak") : p.message;
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (mismatch) return;
    setBusy(true);
    setErr(null);
    try {
      const me = await call(
        api.POST("/setup/admin", { body: { code: f.code.trim(), username: f.username, display_name: f.display_name, password: f.password, locale: f.locale } }),
      );
      localStorage.setItem("dcimsum.locale", f.locale);
      signedIn(me);
      await qc.invalidateQueries({ queryKey: ["setup"] });
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, { code: "internal" } as S["Problem"]));
    } finally {
      setBusy(false);
    }
  };
  const general = err && !err.problem.fields?.length ? problem(err) : "";
  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <Field label={t("setup.code")} hint={t("setup.code.hint")} error={fieldError("code")}>
        {(id) => <input id={id} className="field mono" autoFocus={!codeGiven} autoComplete="off" autoCapitalize="off" spellCheck={false} value={f.code} onChange={set("code")} aria-invalid={!!fieldError("code")} />}
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("setup.username")} error={fieldError("username")}>
          {(id) => <input id={id} className="field" autoComplete="username" value={f.username} onChange={set("username")} />}
        </Field>
        <Field label={t("setup.display")} optional>
          {(id) => <input id={id} className="field" autoComplete="name" value={f.display_name} onChange={set("display_name")} />}
        </Field>
        <Field label={t("setup.password")} hint={t("setup.password.hint")} error={fieldError("password")}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" autoFocus={codeGiven} value={f.password} onChange={set("password")} />}
        </Field>
        <Field label={t("setup.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" value={f.password2} onChange={set("password2")} aria-invalid={mismatch} />}
        </Field>
        <Field label={t("setup.language")}>
          {(id) => (
            <Combo
              id={id}
              value={f.locale}
              onChange={(v) => setF({ ...f, locale: v })}
              options={[
                { value: "en" as Locale, label: "English" },
                { value: "ko" as Locale, label: "한국어" },
              ]}
            />
          )}
        </Field>
      </div>
      {general && <div className="text-bad">{general}</div>}
      <div className="mt-1 flex justify-end">
        <button className="btn btn-primary" disabled={busy || !f.code || !f.username || f.password.length < 10 || f.password !== f.password2}>
          {t("setup.create_admin")}
        </button>
      </div>
    </form>
  );
}

function InstallStep() {
  const { t } = useT();
  const qc = useQueryClient();
  const problem = useProblemText();
  const zones = useMemo(() => {
    const list = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
    return ["UTC", ...list.filter((z) => z !== "UTC")].map((z) => ({ value: z, label: z, text: z }));
  }, []);
  const [name, setName] = useState("");
  const [tz, setTz] = useState(() => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await call(api.PUT("/setup/install", { body: { name: name.trim(), timezone: tz } }));
      await qc.invalidateQueries({ queryKey: ["setup"] });
      qc.invalidateQueries({ queryKey: ["info"] });
    } catch (err) {
      setError(problem(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <Field label={t("setup.name")} hint={t("setup.name.hint")}>
        {(id) => <input id={id} className="field" autoFocus value={name} placeholder="dcimsum" onChange={(e) => setName(e.target.value)} />}
      </Field>
      <Field label={t("setup.timezone")} hint={t("setup.timezone.hint")}>
        {(id) => <Combo id={id} value={tz} options={zones} onChange={setTz} />}
      </Field>
      {error && <div className="text-bad">{error}</div>}
      <div className="mt-1 flex justify-end">
        <button className="btn btn-primary" disabled={busy}>
          {t("action.next")}
        </button>
      </div>
    </form>
  );
}

function StartStep({ example }: { example: boolean }) {
  const { t } = useT();
  const qc = useQueryClient();
  const problem = useProblemText();
  // Empty is the default: an installation set up for real should not start with made-up racks
  // in it because the first choice was left as it was.
  const [start, setStart] = useState<"empty" | "example">("empty");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const finish = async () => {
    setBusy(true);
    setError("");
    try {
      await call(api.POST("/setup/finish", { body: { start } }));
      await qc.invalidateQueries();
    } catch (err) {
      setError(problem(err));
      setBusy(false);
    }
  };
  const choice = (value: "empty" | "example", title: string, body: string) => (
    <button
      type="button"
      role="radio"
      aria-checked={start === value}
      onClick={() => setStart(value)}
      className={`flex items-start gap-3 rounded-xs border px-4 py-3 text-left transition-colors duration-150 ${
        start === value ? "border-[var(--ink)] bg-[var(--panel-2)]" : "border-line-2 hover:border-[var(--ink-3)]"
      }`}
    >
      <span className={`mt-0.5 grid h-4 w-4 flex-none place-items-center rounded-full border ${start === value ? "border-[var(--ink)]" : "border-line-2"}`}>
        {start === value && <span className="h-2 w-2 rounded-full bg-[var(--ink)]" />}
      </span>
      <span>
        <span className="block font-semibold">{title}</span>
        <span className="mt-0.5 block text-ink-2">{body}</span>
      </span>
    </button>
  );
  return (
    <div className="flex flex-col gap-4">
      <div role="radiogroup" className="flex flex-col gap-2">
        {choice("empty", t("setup.start.empty"), t("setup.start.empty.body"))}
        {example && choice("example", t("setup.start.example"), t("setup.start.example.body"))}
      </div>
      {error && <div className="text-bad">{error}</div>}
      <div className="mt-1 flex justify-end">
        <button className="btn btn-primary" disabled={busy} onClick={finish} autoFocus>
          {t("setup.finish")}
        </button>
      </div>
    </div>
  );
}

export function useSetup(enabled: boolean) {
  return useQuery({ queryKey: ["setup"], queryFn: () => call(api.GET("/setup")), enabled, staleTime: Infinity });
}
