// Sign-in and the first run. Both are a single card on the desk, with the mark and the name above
// it: nothing else is on the page until someone is signed in.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Minus } from "lucide-react";
import { useEffect, useMemo, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { ApiError, api, call, setCsrf, signedOut, type S } from "../api/client";
import { savePrefs, useInfo } from "../api/queries";
import { useProblemText } from "../components/Bits";
import { CodeBlock, withCode } from "../components/Code";
import { Combo, Field, PasswordField } from "../components/Fields";
import { CodeField, useSecondChanged, useSecondLogin, useSecondSetup } from "../components/Second";
import { Wordmark } from "../components/Logo";
import { Imprint } from "../components/Project";
import { I18nProvider, useT, type Locale } from "../i18n";
import { forget, keep } from "../lib/keep";
import { later } from "../components/Later";
import { Beginning } from "./setup/Beginning";
import { Foot } from "./setup/Foot";
import { useMade, type Made } from "./setup/made";
import { begin, goTo, leave, steps, useRest, type Begun, type Rest, type Step } from "./setup/rest";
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
// over the card. With the steps of the first run in it the pane is as narrow as they need, and a step
// with a picture has a card of the width of both (wide is how many pixels).
function Card({ title, children, wide = 380, foot, aside, pane }: { title: ReactNode; children: ReactNode; wide?: number; foot?: ReactNode; aside?: ReactNode; pane?: ReactNode }) {
  const { t } = useT();
  const head = useTitled<HTMLHeadingElement>();
  return (
    <div className="flex min-h-dvh">
      <div className={`glass relative hidden !bg-[var(--glass-thin)] flex-none border-y-0 border-l-0 lg:block ${pane ? "w-[288px] 2xl:w-[340px]" : "w-[38%] max-w-[560px]"}`}>
        {/* What is on the glass stays in the window while a long step is scrolled beside it. */}
        <div className={`sticky top-0 flex h-dvh flex-col justify-between ${pane ? "p-8 pt-12 2xl:px-10" : "p-12"}`}>
          {/* The steamer is drawn 8 units into its box: pulled back by as much, so that its edge
              and the words' stand on one line; and 4 units down: pulled up by as much, so that its
              top stands on the card's top line beside it. */}
          <div className="relative -mt-[3.5px] -ml-[7px]">
            <Wordmark height={pane ? 38 : 44} />
          </div>
          {pane}
          <p className={`relative font-display font-semibold tracking-[-0.02em] text-balance ${pane ? "text-[20px] leading-[29px] [@media(max-height:840px)]:hidden" : "max-w-[400px] text-[30px] leading-[40px]"}`}>{t("login.tagline")}</p>
        </div>
      </div>
      {/* The card's top on the same line as the name's top in the pane beside it (48 px down, as
          the pane's own padding); on a phone, where there is no pane, lower. */}
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex flex-1 items-start justify-center px-4 pt-[12vh] pb-6 sm:px-6 lg:pt-12">
          <div className="w-full transition-[max-width] duration-300 ease-[var(--glide)]" style={{ maxWidth: wide }}>
            <div className="mb-7 flex justify-center lg:hidden">
              <Wordmark height={40} />
            </div>
            {/* The heading's capitals stand 24 px in, as the sides and the button's foot do: its
                line has some 8 px over the capitals. With a box beside it, the box's top edge is
                what stands 24 px in. */}
            {/* The card's title is the form's, in the body's face: the name's face is in the mark
                beside it or above it. */}
            <div className={`panel arrive @container rounded-[var(--r-xl)] px-6 pb-6 ${aside ? "pt-6" : "pt-4"}`}>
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
  // The code of the second step, once the server has said that this user has one.
  const { code, setCode, said } = useSecondLogin();
  // Whoever signed out of the demo has no other way back in: its one account (internal/app/demo.go).
  const [username, setUsername] = useState(info?.demo ? "visitor" : "");
  const [password, setPassword] = useState(info?.demo ? "try-dcimsum" : "");
  const [error, setError] = useState(useCameBack());
  const [busy, setBusy] = useState(false);
  const go = async (code?: string) => {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      signedIn(await call(api.POST("/auth/login", { body: { username, password, code } })));
    } catch (err) {
      setError(said(err));
      // A wrong password is typed again; one that was right is what the code comes with.
      if (err instanceof ApiError && err.code === "bad_login") setPassword("");
    } finally {
      setBusy(false);
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void go(code ?? undefined);
  };
  const user = /^[\w.@-]+$/.test(username) ? username : t("login.reset.user");
  const bad = error && (
    <div className="flex items-start gap-2 text-bad" role="alert">
      <span className="dot dot-bad mt-1.5" />
      {error}
    </div>
  );
  if (code !== null)
    return (
      <Card
        title={t("second.title")}
        foot={
          <>
            <p className="px-6 text-balance">{t("second.lost")}</p>
            <CodeBlock className="mt-2" text={`dcimsum admin reset-second-step ${user}`} />
          </>
        }
      >
        <form onSubmit={submit} className="flex flex-col gap-4">
          <p className="text-ink-2">{t("second.ask", { name: username })}</p>
          {/* A field of its own for every try, so that it has the caret again after a wrong one. */}
          <CodeField value={code} onChange={setCode} onWhole={(v) => void go(v)} either focus busy={busy} />
          {bad}
          <div className="mt-1 flex gap-3">
            <button
              type="button"
              className="btn"
              onClick={() => {
                setCode(null);
                setError("");
                setPassword("");
              }}
            >
              {t("action.back")}
            </button>
            <button className="btn btn-primary flex-1" disabled={busy || !code.trim()}>
              {t("login.submit")}
            </button>
          </div>
        </form>
      </Card>
    );
  return (
    <Card
      title={t("login.title")}
      foot={
        <>
          <p className="px-6 text-balance">{t("login.reset")}</p>
          <CodeBlock className="mt-2" text={`dcimsum admin reset-password ${user}`} />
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
        {bad}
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

// SecondFirst is for somebody whom the settings ask a second step of and who has none yet: nothing else answers them.
export function SecondFirst({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const qc = useQueryClient();
  const changed = useSecondChanged();
  const setup = useSecondSetup({ onDone: changed });
  return (
    <Card title={setup.title} wide={560}>
      {setup.stage !== "codes" && <p className="mb-5 text-ink-2">{t("second.needed", { name: me.user.username })}</p>}
      {setup.body}
      <div className="mt-6 flex justify-end gap-3">
        {setup.stage !== "codes" && (
          <button className="btn btn-quiet mr-auto -ml-[13px]" onClick={() => void call(api.POST("/auth/logout")).finally(() => qc.setQueryData(["me"], null))}>
            {t("menu.signout")}
          </button>
        )}
        {setup.button}
      </div>
    </Card>
  );
}

type Choice = Begun | "example";

// The steps after the server's own setup, with the space of one kept until their code is here.
const Steps = later(() => import("./setup/Steps"), <div className="min-h-[470px]" aria-busy="true" />);

// Box is a step's number, a tick once it is done, or a stroke where it was passed over.
function Box({ i, how }: { i: number; how: "done" | "passed" | "now" | "ahead" }) {
  return (
    <span
      className={`relative grid h-6 w-6 flex-none place-items-center rounded-xs border text-xs transition-colors duration-200 ${
        how === "done" ? "border-[var(--primary)] bg-[var(--primary)] text-[var(--on-primary)]" : how === "now" ? "border-[var(--accent)] bg-[var(--accent-soft)] text-ink" : "border-line-2 text-ink-3"
      }`}
    >
      {how === "done" ? <Check size={14} /> : how === "passed" ? <Minus size={14} /> : <span aria-hidden="true">{i + 1}</span>}
    </span>
  );
}

// StepList is the wizard's progress in the pane of a wide window: the named steps one under the
// other, joined by a line, with what was given in each once it is done. One that was open leads back to it, where go has a way.
function StepList({ list, at, far, passed, said, go }: { list: Step[]; at: Step; far: Step; passed: readonly Step[]; said: Partial<Record<Step, string>>; go: (s: Step) => (() => void) | undefined }) {
  const { t } = useT();
  const n = list.indexOf(at);
  const end = Math.max(n, list.indexOf(far));
  return (
    <ol className="relative my-8">
      {list.map((s, i) => {
        const how = i === n ? "now" : i < end ? (passed.includes(s) ? "passed" : "done") : "ahead";
        const to = i <= end && i !== n ? go(s) : undefined;
        const words = (
          <>
            <Box i={i} how={how} />
            <span className="min-w-0 flex-1 text-left">
              <span className={`block truncate leading-5 ${how === "now" ? "text-[15px] font-semibold" : how === "done" ? "text-ink" : to ? "text-ink-2" : "text-ink-3"}`}>{t(`setup.step.${s}`)}</span>
              {/* Its line is there from the start: the steps under it stay where they are. */}
              <span className="block h-4 truncate text-xs text-ink-3">{how === "done" ? said[s] : how === "passed" ? t("setup.passed") : ""}</span>
            </span>
          </>
        );
        const line = "relative -mx-2.5 flex w-[calc(100%+20px)] items-start gap-4 rounded-xs px-2.5 py-1";
        return (
          <li key={s} aria-current={i === n ? "step" : undefined} className="relative">
            {i < list.length - 1 && <span aria-hidden="true" className={`absolute top-[30px] -bottom-1 left-3 w-px ${i < end ? "bg-[var(--primary)]" : "bg-[var(--line-2)]"}`} />}
            {to ? (
              <button type="button" className={`${line} transition-colors duration-150 hover:bg-[var(--hover)]`} onClick={to}>
                {words}
              </button>
            ) : (
              <div className={line}>{words}</div>
            )}
          </li>
        );
      })}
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

// How wide the card is: for a few fields, and for a step that has a picture or a list beside them.
const FIELDS = 560;
const WIDE = 960;

// saidOf is what was given in each step, in a few words for the list of them.
function useSaid(me: S["Me"] | null, made: Made, begun: Begun | undefined): Partial<Record<Step, string>> {
  const { t } = useT();
  const name = useInfo().data?.name;
  const { room } = made;
  return {
    admin: me?.user.username,
    install: name,
    start: begun && t(`setup.start.${begun}`),
    room: room && `${room.name}, ${t("plan.racks.count", { n: made.racks.length })}`,
    power: made.panels.length ? `${t("chain.panels", { n: made.panels.length })}, ${t("chain.circuits", { n: made.circuits })}` : undefined,
    collect: made.accounts,
    find: made.devices ? t("setup.ready.devices", { n: made.devices }) : undefined,
  };
}

// SetupCard is the wizard in the language chosen: the language at the right of the heading, on
// every step, then the step. The language was a field of its own in the first step's form, alone
// on its row with an empty half beside it; the heading's line has room for it at every width.
function SetupCard({ state, me, locale, onLocale }: { state: S["SetupState"]; me: S["Me"] | null; locale: Locale; onLocale: (l: Locale) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const rest = useRest();
  const made = useMade(!!me && !!rest);
  // How it is begun, as it is being chosen: the list of steps follows the choice at once.
  const [choice, setChoice] = useState<Choice>(rest?.begun ?? "new");
  // The name and the time zone once more, for someone who went back to them.
  const [again, setAgain] = useState(false);
  // Reading everything again takes the app past the first run: the server says it is done. The
  // page it opens on is the one its address names.
  const open = (to = "/") => {
    window.history.replaceState(null, "", base + to);
    // The server has been set up since its name was given. What was read before that would show how to begin once more.
    qc.setQueryData<S["Info"]>(["info"], (was) => was && { ...was, setup_done: true });
    leave();
    void qc.invalidateQueries();
  };
  const beginning = rest?.step === "start";
  const at: Step = again && (rest || state.step === "start") ? "install" : rest && !beginning ? rest.step : beginning || state.step === "done" ? "start" : state.step;
  const list = steps[rest && !beginning ? rest.begun : choice];
  const said = useSaid(me, made, rest?.begun);
  // Back to a step that was open. The admin is made once; and how to begin is asked while nothing was made of it.
  const go = (s: Step) => {
    if (s === "admin") return undefined;
    if (s === "install") return () => setAgain(true);
    if (!rest) return undefined;
    if (s === "start" && (!made.ready || made.room)) return undefined;
    return () => {
      setAgain(false);
      setChoice(rest.begun);
      goTo(s as Rest);
    };
  };
  // A session that ended is begun again at the sign-in page, and the wizard goes on at the step that was open.
  useEffect(() => {
    if (!me) return;
    const out = () => qc.setQueryData(["me"], null);
    window.addEventListener(signedOut, out);
    return () => window.removeEventListener(signedOut, out);
  }, [me, qc]);
  // The code of the steps to come is asked for while how to begin is thought about.
  useEffect(() => void (at === "start" && Steps.load().catch(() => {})), [at]);
  const wide = at === "admin" || at === "install" || (at === "ready" && rest?.begun === "file") ? FIELDS : WIDE;
  return (
    <Card
      // On a phone the step's short name: the longer title wrapped beside the language.
      title={
        <>
          <span className="sm:hidden">{t(`setup.step.${at}`)}</span>
          <span className="max-sm:hidden">{t(`setup.title.${at}`)}</span>
        </>
      }
      wide={wide}
      pane={<StepList list={list} at={at} far={rest?.far ?? at} passed={rest?.passed ?? []} said={said} go={go} />}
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
      {at === "start" && me && <StartStep begun={beginning} example={state.example_available && !made.room} choice={choice} onChoice={setChoice} back={() => setAgain(true)} onDone={() => (choice === "example" ? open() : begin(choice))} />}
      {rest && !beginning && !again && <Steps stand={rest} open={open} />}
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
      // Set up by a request whose answer was lost: what was asked for is there.
      if (err instanceof ApiError && err.code === "setup_done") return onDone();
      setError(problem(err));
      setBusy(false);
    }
  };
  // A new room is the default: an installation set up for real should not start with made-up racks
  // in it because the first choice was left as it was.
  const ways: Choice[] = ["new", "file", ...(example ? ["example" as const] : [])];
  // The arrows go from one to the next, as in any group of choices; Tab goes past them all.
  const move = (e: KeyboardEvent<HTMLDivElement>) => {
    const by = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    if (!by) return;
    e.preventDefault();
    const next = (ways.indexOf(choice) + by + ways.length) % ways.length;
    onChoice(ways[next]!);
    e.currentTarget.querySelectorAll<HTMLElement>("[role=radio]")[next]?.focus();
  };
  return (
    <div className="flex flex-col gap-4">
      <div role="radiogroup" aria-label={t("setup.title.start")} className={`grid gap-4 ${ways.length > 2 ? "@min-[620px]:grid-cols-3" : "@min-[620px]:grid-cols-2"}`} onKeyDown={move}>
        {ways.map((w) => {
          const on = choice === w;
          return (
            <button
              key={w}
              type="button"
              role="radio"
              aria-checked={on}
              tabIndex={on ? 0 : -1}
              onClick={() => onChoice(w)}
              className={`flex items-stretch overflow-hidden rounded-[var(--r-md)] border text-left transition-colors duration-150 @min-[620px]:flex-col ${on ? "border-[var(--accent)] bg-[var(--accent-soft)]" : "border-line-2 hover:border-[var(--ink-3)]"}`}
            >
              <span className={`flex w-[88px] flex-none items-center justify-center border-r px-3 py-3 transition-colors duration-150 @min-[620px]:h-[148px] @min-[620px]:w-auto @min-[620px]:border-r-0 @min-[620px]:border-b @min-[620px]:p-5 ${on ? "border-[var(--accent)] text-ink" : "border-line text-ink-3"}`}>
                <Beginning of={w} />
              </span>
              <span className="min-w-0 flex-1 px-4 py-3">
                <span className="block font-semibold">{t(`setup.start.${w}`)}</span>
                <span className="mt-0.5 block text-ink-2">{t(`setup.start.${w}.body`)}</span>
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
