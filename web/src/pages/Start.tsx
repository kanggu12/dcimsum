// Sign-in and the first run. Both are a single card on the desk, with the mark and the name above
// it: nothing else is on the page until someone is signed in.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { useMemo, useState, useSyncExternalStore, type FormEvent, type ReactNode } from "react";
import { ApiError, api, call, setCsrf, type S } from "../api/client";
import { savePrefs } from "../api/queries";
import { useProblemText } from "../components/Bits";
import { Combo, Field } from "../components/Fields";
import { Wordmark } from "../components/Logo";
import { I18nProvider, useT, type Locale } from "../i18n";
import { keep } from "../lib/keep";
import { CollectStep } from "./SetupCollect";

// foot is a line under the card, outside it: a note about the form rather than part of it. The
// card hangs from a fixed height, 12% of the window down: set in the middle, the mark and the
// steps moved 78 to 150 px up and down between the wizard's steps, whose cards differ in height.
// aside goes at the right end of the heading's line.
//
// On a wide window the left of the page is the lid: graphite, as the bar over the app is, with
// the name and what dcimsum is for, set large in the name's face. On a narrower one the name
// stands over the card.
function Card({ title, children, wide, foot, aside }: { title: ReactNode; children: ReactNode; wide?: boolean; foot?: ReactNode; aside?: ReactNode }) {
  const { t } = useT();
  return (
    <div className="flex min-h-dvh">
      <div className="lid relative hidden w-[38%] max-w-[560px] flex-none flex-col justify-between overflow-hidden bg-[var(--panel)] p-12 lg:flex">
        {/* The mark's lid and knob, large, as a poster would set them: a half disc running off
            the edge between the name and the line under it, lit softly, and the dot above. */}
        <svg className="pointer-events-none absolute top-[34%] -right-[72px] h-[150px] w-[300px] overflow-visible" viewBox="0 0 300 150" aria-hidden="true">
          <path d="M0 150A150 150 0 0 1 300 150Z" fill="var(--brand)" style={{ filter: "drop-shadow(0 0 40px oklch(0.82 0.08 181 / 0.22))" }} />
          <circle cx="58" cy="-30" r="14" fill="var(--ink)" />
        </svg>
        {/* The steamer is drawn 8 units into its box: pulled back by as much, so that its edge
            and the words' stand on one line; and 4 units down: pulled up by as much, so that its
            top stands on the card's top line beside it. */}
        <div className="relative -mt-[3.5px] -ml-[7px]">
          <Wordmark height={44} />
        </div>
        <p className="relative max-w-[400px] font-display text-[30px] leading-[40px] font-semibold tracking-[-0.02em] text-balance">{t("login.tagline")}</p>
      </div>
      {/* The card's top on the same line as the name's top in the pane beside it (48 px down, as
          the pane's own padding); on a phone, where there is no pane, lower. */}
      <div className="flex min-w-0 flex-1 items-start justify-center px-4 pt-[12vh] pb-10 lg:pt-12">
        <div className={`w-full ${wide ? "max-w-[560px]" : "max-w-[380px]"}`}>
          <div className="mb-7 flex justify-center lg:hidden">
            <Wordmark height={40} />
          </div>
          {/* The heading's capitals stand 24 px in, as the sides and the button's foot do: its
              line has some 8 px over the capitals. With a box beside it, the box's top edge is
              what stands 24 px in. */}
          {/* The card's title is the form's, in the body's face: the name's face is in the mark
              beside it or above it. */}
          <div className={`panel page-in rounded-[var(--r-xl)] px-6 pb-6 ${aside ? "pt-6" : "pt-4"}`}>
            {aside ? (
              <div className="mb-5 flex items-center gap-4">
                {/* A step smaller on a phone, where the box beside it left room for half of it. */}
                <h1 className="min-w-0 flex-1 font-sans text-[18px] leading-7 sm:text-[22px]">{title}</h1>
                {aside}
              </div>
            ) : (
              <h1 className="mb-5 font-sans text-[22px] leading-7">{title}</h1>
            )}
            {children}
          </div>
          {foot && <div className="mt-4 px-6 text-center text-xs text-ink-3">{foot}</div>}
        </div>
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
    if (me.user.locale) keep("locale", me.user.locale);
    keep("theme", me.user.theme);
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

// collect is a step of the browser alone, after the server's setup is done: an installation
// started empty is asked for one credential before it opens, and may skip it.
const steps = ["admin", "install", "start", "collect"] as const;

// Steps is the wizard's progress: the named steps, the done ones ticked. On a phone only the
// step being done keeps its name, so that the four fit on one line uncut.
function Steps({ at }: { at: (typeof steps)[number] }) {
  const { t } = useT();
  const n = steps.indexOf(at);
  return (
    // Tighter on a phone, so the step being done keeps its whole name ("Admin account" was cut by
    // a few pixels at 360).
    <ol className="mb-6 flex items-center gap-1.5 sm:gap-2">
      {steps.map((s, i) => (
        // Each step takes its name's width first and the steps before the last share what is left,
        // for the line that joins them to the next: shared evenly from nothing, the four cut the
        // longer English names at 1280. The last holds no line after it, so it takes only its own.
        <li key={s} className={`flex min-w-0 items-center gap-1.5 sm:gap-2 ${i < steps.length - 1 ? "flex-auto" : "flex-none"}`}>
          <span
            className={`grid h-5 w-5 flex-none place-items-center rounded-xs border text-xs ${
              i < n ? "border-[var(--primary)] bg-[var(--primary)] text-[var(--on-primary)]" : i === n ? "border-[var(--accent)] text-ink" : "border-line-2 text-ink-3"
            }`}
          >
            {i < n ? <Check size={12} /> : i + 1}
          </span>
          <span className={`truncate ${i === n ? "font-semibold" : "hidden text-ink-3 sm:block"}`}>{t(`setup.step.${s}`)}</span>
          {i < steps.length - 1 && <span className="mx-0.5 h-px min-w-2 flex-1 bg-[var(--line-2)] sm:mx-1 sm:min-w-3" />}
        </li>
      ))}
    </ol>
  );
}

// The step of collection is the browser's own: the server's setup is done once the start is
// chosen. A mark in the tab's session storage keeps the step until it is saved or skipped; held
// in the page alone, any new read of the server's state (the network back after a minute, a
// reload) took the app past the step, and it was gone without a word.
const COLLECTING = "dcimsum.collect-step";
const collectWatchers = new Set<() => void>();
// Held here too, for a browser that keeps nothing: there the step lasts until a reload.
let collectingNow = false;
function setCollecting(on: boolean) {
  collectingNow = on;
  try {
    if (on) sessionStorage.setItem(COLLECTING, "1");
    else sessionStorage.removeItem(COLLECTING);
  } catch {
    // Nothing is kept in this browser.
  }
  for (const f of collectWatchers) f();
}
export function useCollecting() {
  return useSyncExternalStore(
    (f) => {
      collectWatchers.add(f);
      return () => collectWatchers.delete(f);
    },
    () => {
      try {
        return collectingNow || sessionStorage.getItem(COLLECTING) === "1";
      } catch {
        return collectingNow;
      }
    },
  );
}

export function Setup({ state, me }: { state: S["SetupState"]; me: S["Me"] | null }) {
  const outer = useT();
  // Before the admin exists nobody is signed in: the language is this page's own, kept in the
  // browser and given to the new admin. After that it is the admin's, saved as the account menu
  // saves it, and the whole app follows.
  const [own, setOwn] = useState<Locale>(outer.locale);
  const locale = me ? outer.locale : own;
  const choose = (l: Locale) => {
    keep("locale", l);
    if (!me) return setOwn(l);
    void savePrefs({ locale: l });
  };
  return (
    <I18nProvider locale={locale} tz={outer.tz}>
      <SetupCard state={state} me={me} locale={locale} onLocale={choose} />
    </I18nProvider>
  );
}

// SetupCard is the wizard in the language chosen: the language at the right of the heading, on
// every step, then the steps and the step. The language was a field of its own in the first
// step's form, alone on its row with an empty half beside it. Beside the steps it cut their
// names on a phone; the heading's line has room at every width.
function SetupCard({ state, me, locale, onLocale }: { state: S["SetupState"]; me: S["Me"] | null; locale: Locale; onLocale: (l: Locale) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const collect = useCollecting();
  // Reading everything again takes the app past the first run: the server says it is done.
  const open = () => {
    setCollecting(false);
    qc.invalidateQueries();
  };
  return (
    <Card
      title={t("setup.title")}
      wide
      aside={
        <Combo
          value={locale}
          onChange={onLocale}
          className="w-[104px] flex-none"
          label={t("setup.language")}
          options={[
            { value: "en" as Locale, label: "English" },
            { value: "ko" as Locale, label: "한국어" },
          ]}
        />
      }
    >
      <Steps at={collect ? "collect" : state.step === "done" ? "start" : state.step} />
      {state.step === "admin" && <AdminStep />}
      {state.step === "install" && me && <InstallStep />}
      {state.step === "start" && me && !collect && <StartStep example={state.example_available} onEmpty={() => setCollecting(true)} />}
      {collect && <CollectStep done={open} />}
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
  const [f, setF] = useState(() => ({ code: takeCodeFromURL(), username: "admin", display_name: "", password: "", password2: "" }));
  // With the code given by the link, the password is the first thing to type.
  const [codeGiven] = useState(() => f.code !== "");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const mismatch = f.password2 !== "" && f.password !== f.password2;
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });
  // Each field's words in the page's language: the server's own detail is English only, and a
  // user name with a letter it does not take showed its pattern as it came.
  const fieldError = (name: string) => {
    const p = err?.field(name);
    if (!p) return undefined;
    if (name === "code") return t("setup.code.wrong");
    if (p.code === "weak") return t("error.weak");
    if (name === "username") return t("setup.username.rule");
    if (name === "display_name") return t("field.chars", { n: 100 });
    if (name === "password") return t("field.chars", { n: 1024 });
    return t("admin.field.invalid");
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (mismatch) return;
    setBusy(true);
    setErr(null);
    try {
      const me = await call(
        api.POST("/setup/admin", { body: { code: f.code.trim(), username: f.username, display_name: f.display_name, password: f.password, locale } }),
      );
      keep("locale", locale);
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
          {(id) => <input id={id} className="field" autoComplete="username" value={f.username} onChange={set("username")} aria-invalid={!!fieldError("username")} />}
        </Field>
        <Field label={t("setup.display")} optional error={fieldError("display_name")}>
          {(id) => <input id={id} className="field" autoComplete="name" value={f.display_name} onChange={set("display_name")} aria-invalid={!!fieldError("display_name")} />}
        </Field>
        <Field label={t("setup.password")} hint={t("setup.password.hint")} error={fieldError("password")}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" autoFocus={codeGiven} value={f.password} onChange={set("password")} />}
        </Field>
        <Field label={t("setup.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" value={f.password2} onChange={set("password2")} aria-invalid={mismatch} />}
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
  // A field the server refused is said under it, in the page's language.
  const [fields, setFields] = useState<{ name?: string; timezone?: string }>({});
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    setFields({});
    try {
      // An empty name is the one the field shows greyed: the installation is called dcimsum, as
      // the header calls it until it is given a name. Sending it empty was refused, with words
      // about a length nobody had typed.
      await call(api.PUT("/setup/install", { body: { name: name.trim() || "dcimsum", timezone: tz } }));
      await qc.invalidateQueries({ queryKey: ["setup"] });
      qc.invalidateQueries({ queryKey: ["info"] });
    } catch (err) {
      const named = err instanceof ApiError ? (err.problem.fields ?? []) : [];
      const at = {
        // Empty is sent as the shown name, so a refused name is one that is too long.
        name: named.some((p) => p.field === "name") ? t("field.chars", { n: 200 }) : undefined,
        timezone: named.some((p) => p.field === "timezone") ? t("settings.error.timezone") : undefined,
      };
      if (at.name || at.timezone) setFields(at);
      else setError(problem(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <Field label={t("setup.name")} hint={t("setup.name.hint")} error={fields.name}>
        {(id) => <input id={id} className="field" autoFocus value={name} placeholder="dcimsum" onChange={(e) => setName(e.target.value)} aria-invalid={!!fields.name} />}
      </Field>
      <Field label={t("setup.timezone")} hint={t("setup.timezone.hint")} error={fields.timezone}>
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

// onEmpty goes on to the step of collection: an installation started with the example opens
// at once, as its devices are made up and there is nothing to sign in to.
function StartStep({ example, onEmpty }: { example: boolean; onEmpty: () => void }) {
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
      if (start === "empty") return onEmpty();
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
      className={`flex items-start gap-3 rounded-[var(--r-md)] border px-4 py-3 text-left transition-colors duration-150 ${
        start === value ? "border-[var(--accent)] bg-[var(--accent-soft)]" : "border-line-2 hover:border-[var(--ink-3)]"
      }`}
    >
      <span className={`mt-0.5 grid h-4 w-4 flex-none place-items-center rounded-full border ${start === value ? "border-[var(--accent)]" : "border-line-2"}`}>
        {start === value && <span className="h-2 w-2 rounded-full bg-[var(--accent)]" />}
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
          {start === "empty" ? t("action.next") : t("setup.finish")}
        </button>
      </div>
    </div>
  );
}

export function useSetup(enabled: boolean) {
  return useQuery({ queryKey: ["setup"], queryFn: () => call(api.GET("/setup")), enabled, staleTime: Infinity });
}
