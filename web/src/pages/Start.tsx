// Sign-in and the first run. Both are a single card on the desk, with the mark and the name above
// it: nothing else is on the page until someone is signed in.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Boxes, Check, FileSpreadsheet, PencilRuler } from "lucide-react";
import { useEffect, useMemo, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { ApiError, api, call, setCsrf, type S } from "../api/client";
import { savePrefs, useInfo } from "../api/queries";
import { useProblemText } from "../components/Bits";
import { CodeBlock, withCode } from "../components/Code";
import { Combo, Field, PasswordField } from "../components/Fields";
import { Wordmark } from "../components/Logo";
import { Imprint } from "../components/Project";
import { I18nProvider, useT, type Locale } from "../i18n";
import { forget, keep } from "../lib/keep";
import { CollectStep } from "./setup/CollectStep";
import { Foot } from "./setup/Foot";
import { ReadyStep } from "./setup/ReadyStep";
import { setRest, useRest, type Begun } from "./setup/rest";
import { RoomStep } from "./setup/RoomStep";
import { base } from "../lib/base";
import { useTitled } from "../lib/title";

// foot is a line under the card, outside it: a note about the form rather than part of it. The
// card hangs from a fixed height, 12% of the window down: set in the middle, the mark and the
// steps moved 78 to 150 px up and down between the wizard's steps, whose cards differ in height.
// aside goes at the right end of the heading's line, and pane between the name and the words in the
// pane of glass.
//
// On a wide window a pane of glass stands down the left of the page, with the name and what
// dcimsum is for, set large in the name's face. On a narrower one the name stands
// over the card.
function Card({ title, children, wide, foot, aside, pane }: { title: ReactNode; children: ReactNode; wide?: boolean; foot?: ReactNode; aside?: ReactNode; pane?: ReactNode }) {
  const { t } = useT();
  const head = useTitled<HTMLHeadingElement>();
  return (
    <div className="flex min-h-dvh">
      <div className="glass relative hidden w-[38%] !bg-[var(--glass-thin)] max-w-[560px] flex-none flex-col justify-between border-y-0 border-l-0 p-12 lg:flex">
        {/* The steamer is drawn 8 units into its box: pulled back by as much, so that its edge
            and the words' stand on one line; and 4 units down: pulled up by as much, so that its
            top stands on the card's top line beside it. */}
        <div className="relative -mt-[3.5px] -ml-[7px]">
          <Wordmark height={44} />
        </div>
        {pane}
        <p className="relative max-w-[400px] font-display text-[30px] leading-[40px] font-semibold tracking-[-0.02em] text-balance">{t("login.tagline")}</p>
      </div>
      {/* The card's top on the same line as the name's top in the pane beside it (48 px down, as
          the pane's own padding); on a phone, where there is no pane, lower. */}
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex flex-1 items-start justify-center px-4 pt-[12vh] pb-6 lg:pt-12">
          <div className={`w-full ${wide ? "max-w-[560px]" : "max-w-[380px]"}`}>
            <div className="mb-7 flex justify-center lg:hidden">
              <Wordmark height={40} />
            </div>
            {/* The heading's capitals stand 24 px in, as the sides and the button's foot do: its
                line has some 8 px over the capitals. With a box beside it, the box's top edge is
                what stands 24 px in. */}
            {/* The card's title is the form's, in the body's face: the name's face is in the mark
                beside it or above it. */}
            <div className={`panel arrive rounded-[var(--r-xl)] px-6 pb-6 ${aside ? "pt-6" : "pt-4"}`}>
              {aside ? (
                <div className="mb-5 flex items-center gap-4">
                  {/* A step smaller on a phone, where the box beside it left room for half of it. */}
                  <h1 ref={head} className="min-w-0 flex-1 font-sans text-[15px] leading-7 sm:text-[20px]">{title}</h1>
                  {aside}
                </div>
              ) : (
                <h1 ref={head} className="mb-5 font-sans text-[20px] leading-7">{title}</h1>
              )}
              {children}
            </div>
            {foot && <div className="mt-4 text-center text-xs text-ink-3">{foot}</div>}
          </div>
        </div>
        <Imprint />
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
    // Somebody with no language of their own has the browser's, and not that of who was signed in here before.
    if (me.user.locale) keep("locale", me.user.locale);
    else forget("locale");
    keep("theme", me.user.theme);
    qc.setQueryData(["me"], me);
  };
}

// Why a sign-in with a provider did not come about, as the server says in the address it sends the
// browser back to. The address is put right, so that a reload does not say it again.
function useCameBack() {
  const { t } = useT();
  const [code] = useState(() => new URLSearchParams(location.search).get("sign_in"));
  useEffect(() => {
    if (code) history.replaceState(history.state, "", location.pathname);
  }, [code]);
  if (!code) return "";
  const text = t(`login.back.${code}`);
  return text === `login.back.${code}` ? t("login.back.provider_failed") : text;
}

// Login is the sign-in page. midway is a first run whose admin account is made already: the
// setup link opened in another browser came to a bare sign-in page, its code still in the address.
export function Login({ midway }: { midway?: boolean }) {
  const { t } = useT();
  const info = useInfo().data;
  const ways = info?.sign_in ?? [];
  useEffect(() => void (midway && takeCodeFromURL()), [midway]);
  const signedIn = useSignedIn();
  const problem = useProblemText();
  // Whoever signed out of the demo has no other way back in: its one account (internal/app/demo.go).
  const [username, setUsername] = useState(info?.demo ? "visitor" : "");
  const [password, setPassword] = useState(info?.demo ? "try-dcimsum" : "");
  const [error, setError] = useState(useCameBack());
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
    <Card
      title={t("login.title")}
      foot={
        <>
          <p className="px-6 text-balance">{t("login.reset")}</p>
          <CodeBlock className="mt-2" text={`dcimsum admin reset-password ${/^[\w.@-]+$/.test(username) ? username : t("login.reset.user")}`} />
        </>
      }
    >
      <form onSubmit={submit} className="flex flex-col gap-4">
        {midway && <p className="text-ink-2">{t("login.midway")}</p>}
        <Field label={t("login.username")}>
          {(id) => <input id={id} className="field" autoComplete="username" autoFocus value={username} onChange={(e) => setUsername(e.target.value)} />}
        </Field>
        <Field label={t("login.password")}>
          {(id) => (
            <PasswordField id={id} autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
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
      {ways.length > 0 && (
        <div className="mt-5 flex flex-col gap-3 border-t border-line pt-5">
          {ways.map((w) => (
            // A way out of the app and back: a plain link, not one of the app's own.
            <a key={w.id} className="btn justify-center" href={`${base}/api/v1/auth/${w.kind}/${w.id}/start?next=${encodeURIComponent(location.pathname + location.search)}`}>
              {t("login.with", { name: w.name })}
            </a>
          ))}
        </div>
      )}
    </Card>
  );
}

// The steps of the first run. The first three are the server's (internal/api/setup.go), the rest the
// browser's own (setup/rest.ts). What there is to do follows from how it is begun: the example has
// its rooms and its accounts, and a file brings its rooms along.
type Step = "admin" | "install" | "start" | "room" | "collect" | "ready";
type Choice = Begun | "example";
const steps: Record<Choice, Step[]> = {
  new: ["admin", "install", "start", "room", "collect", "ready"],
  file: ["admin", "install", "start", "collect", "ready"],
  example: ["admin", "install", "start"],
};

// Box is a step's number, or a tick once it is done.
function Box({ i, n }: { i: number; n: number }) {
  return (
    <span
      className={`relative grid h-6 w-6 flex-none place-items-center rounded-xs border text-xs transition-colors duration-200 ${
        i < n ? "border-[var(--primary)] bg-[var(--primary)] text-[var(--on-primary)]" : i === n ? "border-[var(--accent)] text-ink" : "border-line-2 text-ink-3"
      }`}
    >
      {i < n ? <Check size={14} /> : i + 1}
    </span>
  );
}

// StepList is the wizard's progress in the pane of a wide window: the named steps one under the
// other, joined by a line, with the done ones ticked.
function StepList({ list, at }: { list: Step[]; at: Step }) {
  const { t } = useT();
  const n = list.indexOf(at);
  return (
    <ol className="relative my-10">
      {list.map((s, i) => (
        <li key={s} aria-current={i === n ? "step" : undefined} className="relative flex items-center gap-4 pb-6 last:pb-0">
          {i < list.length - 1 && <span aria-hidden="true" className={`absolute top-6 bottom-0 left-3 w-px ${i < n ? "bg-[var(--primary)]" : "bg-[var(--line-2)]"}`} />}
          <Box i={i} n={n} />
          <span className={i === n ? "text-[15px] font-semibold" : i < n ? "text-ink-2" : "text-ink-3"}>{t(`setup.step.${s}`)}</span>
        </li>
      ))}
    </ol>
  );
}

// StepLine is the same on a narrow window, where there is no pane: a bar of as many parts as there
// are steps, and which one this is. Its name is the card's title.
function StepLine({ list, at }: { list: Step[]; at: Step }) {
  const n = list.indexOf(at);
  return (
    <div className="mb-5 flex items-center gap-3 lg:hidden">
      <div aria-hidden="true" className="flex flex-1 gap-1">
        {list.map((s, i) => (
          <span key={s} className={`h-[3px] flex-1 ${i < n ? "bg-[var(--primary)]" : i === n ? "bg-[var(--accent)]" : "bg-[var(--track)]"}`} />
        ))}
      </div>
      <span className="text-xs text-ink-3 tabular-nums">
        {n + 1}/{list.length}
      </span>
    </div>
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
// every step, then the step. The language was a field of its own in the first step's form, alone
// on its row with an empty half beside it; the heading's line has room for it at every width.
function SetupCard({ state, me, locale, onLocale }: { state: S["SetupState"]; me: S["Me"] | null; locale: Locale; onLocale: (l: Locale) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const rest = useRest();
  // How it is begun, as it is being chosen: the list of steps follows the choice at once.
  const [choice, setChoice] = useState<Choice>(rest?.begun ?? "new");
  // The name and the time zone once more, for someone who went back to them.
  const [again, setAgain] = useState(false);
  // Reading everything again takes the app past the first run: the server says it is done. The
  // page it opens on is the one its address names.
  const open = (to = "/") => {
    window.history.replaceState(null, "", to);
    setRest(null);
    void qc.invalidateQueries();
  };
  const beginning = rest?.step === "start";
  const at: Step = rest && !beginning ? rest.step : again && (beginning || state.step === "start") ? "install" : beginning || state.step === "done" ? "start" : state.step;
  const list = steps[rest && !beginning ? rest.begun : choice];
  return (
    <Card
      // On a phone the step's short name: the longer title wrapped beside the language.
      title={
        <>
          <span className="sm:hidden">{t(`setup.step.${at}`)}</span>
          <span className="max-sm:hidden">{t(`setup.title.${at}`)}</span>
        </>
      }
      wide
      pane={<StepList list={list} at={at} />}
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
      <StepLine list={list} at={at} />
      {at === "admin" && <AdminStep />}
      {at === "install" && me && <InstallStep done={() => setAgain(false)} again={again} />}
      {at === "start" && me && (
        <StartStep begun={beginning} example={state.example_available} choice={choice} onChoice={setChoice} back={() => setAgain(true)} onDone={() => (choice === "example" ? open() : setRest(choice === "new" ? "room" : "collect", choice))} />
      )}
      {rest?.step === "room" && <RoomStep next={() => setRest("collect", rest.begun)} back={() => (setChoice(rest.begun), setRest("start", rest.begun))} />}
      {rest?.step === "collect" && (
        <CollectStep next={() => setRest("ready", rest.begun)} back={() => (rest.begun === "new" ? setRest("room", rest.begun) : (setChoice(rest.begun), setRest("start", rest.begun)))} />
      )}
      {rest?.step === "ready" && <ReadyStep begun={rest.begun} open={open} back={() => setRest("collect", rest.begun)} />}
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
          {(id) => <PasswordField id={id} autoComplete="new-password" autoFocus={codeGiven} value={f.password} onChange={set("password")} />}
        </Field>
        <Field label={t("setup.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <PasswordField id={id} autoComplete="new-password" value={f.password2} onChange={set("password2")} aria-invalid={mismatch} />}
        </Field>
      </div>
      {general && <div className="text-bad">{withCode(general)}</div>}
      <div className="mt-1 flex justify-end">
        <button className="btn btn-primary" disabled={busy || !f.code || !f.username || f.password.length < 10 || f.password !== f.password2}>
          {t("setup.create_admin")}
        </button>
      </div>
    </form>
  );
}

// again is for someone who came back to the step: what they gave is in the fields.
function InstallStep({ done, again }: { done: () => void; again: boolean }) {
  const { t, tz: kept } = useT();
  const info = useInfo();
  const qc = useQueryClient();
  const problem = useProblemText();
  const zones = useMemo(() => {
    const list = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
    return ["UTC", ...list.filter((z) => z !== "UTC")].map((z) => ({ value: z, label: z, text: z }));
  }, []);
  const [name, setName] = useState(() => (again && info.data?.name !== "dcimsum" ? (info.data?.name ?? "") : ""));
  const [tz, setTz] = useState(() => (again && kept) || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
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
      await Promise.all([qc.invalidateQueries({ queryKey: ["setup"] }), qc.invalidateQueries({ queryKey: ["info"] })]);
      done();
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

// StartStep is how the installation is begun. The server is set up once it is chosen: an
// installation started with the example opens at once, as its devices are made up and there is
// nothing to sign in to.
// begun is set for someone who went back here: only the example is then still to be asked for.
function StartStep({ begun, example, choice, onChoice, back, onDone }: { begun: boolean; example: boolean; choice: Choice; onChoice: (c: Choice) => void; back: () => void; onDone: () => void }) {
  const { t } = useT();
  const problem = useProblemText();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const finish = async () => {
    if (begun && choice !== "example") return onDone();
    setBusy(true);
    setError("");
    try {
      await call(api.POST("/setup/finish", { body: { start: choice === "example" ? "example" : "empty" } }));
      onDone();
    } catch (err) {
      setError(problem(err));
      setBusy(false);
    }
  };
  // A new room is the default: an installation set up for real should not start with made-up racks
  // in it because the first choice was left as it was.
  const ways: { value: Choice; icon: ReactNode }[] = [
    { value: "new", icon: <PencilRuler size={18} /> },
    { value: "file", icon: <FileSpreadsheet size={18} /> },
    ...(example ? [{ value: "example" as const, icon: <Boxes size={18} /> }] : []),
  ];
  // The arrows go from one to the next, as in any group of choices; Tab goes past them all.
  const move = (e: KeyboardEvent<HTMLDivElement>) => {
    const by = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    if (!by) return;
    e.preventDefault();
    const next = (ways.findIndex((w) => w.value === choice) + by + ways.length) % ways.length;
    onChoice(ways[next]!.value);
    e.currentTarget.querySelectorAll<HTMLElement>("[role=radio]")[next]?.focus();
  };
  return (
    <div className="flex flex-col gap-4">
      <div role="radiogroup" aria-label={t("setup.title.start")} className="flex flex-col gap-3" onKeyDown={move}>
        {ways.map((w) => {
          const on = choice === w.value;
          return (
            <button
              key={w.value}
              type="button"
              role="radio"
              aria-checked={on}
              tabIndex={on ? 0 : -1}
              onClick={() => onChoice(w.value)}
              className={`flex items-center gap-4 rounded-[var(--r-md)] border px-4 py-3 text-left transition-colors duration-150 ${on ? "border-[var(--accent)] bg-[var(--accent-soft)]" : "border-line-2 hover:border-[var(--ink-3)]"}`}
            >
              <span className={`flex-none ${on ? "text-ink" : "text-ink-3"}`}>{w.icon}</span>
              <span className="min-w-0 flex-1">
                <span className="block font-semibold">{t(`setup.start.${w.value}`)}</span>
                <span className="mt-0.5 block text-ink-2">{t(`setup.start.${w.value}.body`)}</span>
              </span>
            </button>
          );
        })}
      </div>
      {error && <div className="text-bad">{error}</div>}
      <Foot back={back} busy={busy}>
        <button className="btn btn-primary" disabled={busy} onClick={finish} autoFocus>
          {choice === "example" ? t("setup.finish") : t("action.next")}
        </button>
      </Foot>
    </div>
  );
}

export function useSetup(enabled: boolean) {
  return useQuery({ queryKey: ["setup"], queryFn: () => call(api.GET("/setup")), enabled, staleTime: Infinity });
}
