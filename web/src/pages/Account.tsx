// Your account: your name, language and theme, your password, and the API tokens your scripts
// sign in with. A token's text is shown once, when it is made: only its hash is kept.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useMemo, useState, type FormEvent } from "react";
import { Navigate, Route, Routes } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { savePrefs } from "../api/queries";
import { Ago } from "../components/Ago";
import { Empty, ErrorNote, Name, PageHead, ProblemLine } from "../components/Bits";
import { CodeBlock } from "../components/Code";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field, PasswordField, Segmented } from "../components/Fields";
import { Confirm, Dialog, useToast } from "../components/Layer";
import { Once } from "../components/Once";
import { CodeField, Recovery, useCodeError, useSecondChanged, useSecondSetup } from "../components/Second";
import { Tabs } from "../components/Tabs";
import { ListBox } from "../components/ListBox";
import { formatTime, useT, type Locale } from "../i18n";
import ApiDocs from "./account/ApiDocs";
import { Ways } from "./account/Ways";

export default function Account({ me }: { me: S["Me"] }) {
  const { t } = useT();
  return (
    <>
      <PageHead title={t("account.title")} facts={<span className="mono">{me.user.username}</span>} />
      <Tabs
        label={t("account.title")}
        items={[
          { to: "/account", label: t("account.tab.profile"), end: true },
          { to: "/account/tokens", label: t("account.tab.tokens") },
          { to: "/account/api", label: t("account.tab.api") },
        ]}
      />
      <Routes>
        <Route index element={<Profile me={me} />} />
        <Route path="tokens" element={<Tokens me={me} />} />
        <Route path="api" element={<ApiDocs />} />
        <Route path="*" element={<Navigate to="/account" replace />} />
      </Routes>
    </>
  );
}

function Profile({ me }: { me: S["Me"] }) {
  return (
    // Two panels side by side on a wide screen, the same height; one above the other below. A field is no longer than what
    // is written into it: in a large window they end before it does.
    <div data-flow className="grid max-w-[1632px] items-stretch gap-4 lg:grid-cols-2">
      <Prefs me={me} />
      {me.user.provider_id ? <Elsewhere /> : <Password me={me} />}
      {me.second_step.can && me.via === "session" && <Second me={me} />}
    </div>
  );
}

// Prefs: language and theme apply as they are picked, as in the account menu; the name is typed,
// so it has its own save.
function Prefs({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const toast = useToast();
  const u = me.user;
  const [name, setName] = useState(u.display_name);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async (p: Partial<S["PrefsInputBody"]>) => {
    setBusy(true);
    setErr(null);
    // As the account menu saves them: one after another, as two picks in a row are two saves.
    const e = await savePrefs(p);
    setBusy(false);
    if (e) setErr(e);
    else toast(t("account.saved"));
  };
  return (
    <section className="panel px-4 pt-4 pb-5 sm:px-5">
      <h2 className="mb-4">{t("account.profile")}</h2>
      <div className="flex flex-col gap-4">
        <Field label={t("users.display_name")} hint={t(u.provider_id ? "account.name.elsewhere" : "account.name.hint")}>
          {(id) =>
            u.provider_id ? (
              <div className="flex h-[30px] items-center">{u.display_name || u.username}</div>
            ) : (
              <form
                className="flex items-center gap-3"
                onSubmit={(e: FormEvent) => {
                  e.preventDefault();
                  save({ display_name: name.trim() });
                }}
              >
                <input id={id} className="field" value={name} onChange={(e) => setName(e.target.value)} />
                <button className="btn" disabled={busy || name.trim() === u.display_name}>
                  {t("action.save")}
                </button>
              </form>
            )
          }
        </Field>
        <Field label={t("menu.language")}>
          {() => (
            <Segmented
              columns={88}
              value={(u.locale || "") as "" | Locale}
              onChange={(v) => save({ locale: v })}
              options={[
                { value: "" as const, label: t("menu.language.system") },
                { value: "en" as const, label: "English" },
                { value: "ko" as const, label: "한국어" },
              ]}
            />
          )}
        </Field>
        <Field label={t("menu.theme")}>
          {() => <Segmented columns={88} value={u.theme} onChange={(v) => save({ theme: v })} options={(["", "light", "dark"] as const).map((th) => ({ value: th, label: t(`menu.theme.${th || "system"}`) }))} />}
        </Field>
        {err != null && <ProblemLine error={err} />}
      </div>
    </section>
  );
}

// Elsewhere stands where the password is, for someone who has none here.
function Elsewhere() {
  const { t } = useT();
  return (
    <section className="panel px-4 pt-4 pb-5 sm:px-5">
      <h2 className="mb-2">{t("account.password")}</h2>
      <p className="text-ink-2">{t("account.password.elsewhere")}</p>
    </section>
  );
}

// Password changes the password of the person signed in; their other sessions end, so a
// browser left signed in somewhere is signed out.
function Password({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const toast = useToast();
  const [f, setF] = useState({ current: "", next: "", again: "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const mismatch = f.again !== "" && f.next !== f.again;
  if (me.via !== "session") {
    return (
      <section className="panel px-4 pt-4 pb-5 sm:px-5">
        <h2 className="mb-2">{t("account.password")}</h2>
        <p className="text-ink-2">{t("account.password.token")}</p>
      </section>
    );
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await call(api.PUT("/auth/password", { body: { current: f.current, new: f.next } }));
      setF({ current: "", next: "", again: "" });
      toast(t("account.password.changed"));
    } catch (x) {
      setErr(x instanceof ApiError ? x : null);
    } finally {
      setBusy(false);
    }
  };
  const fe = (name: string) => {
    const p = err?.field(name);
    if (!p) return undefined;
    return p.code === "wrong" ? t("account.password.wrong") : p.code === "weak" ? t("error.weak") : t("admin.field.invalid");
  };
  const general = err && !err.problem.fields?.length ? err : null;
  return (
    // As tall as the pane beside it: its button stands at the foot, on the line the other pane ends on.
    <section className="panel flex flex-col px-4 pt-4 pb-5 sm:px-5">
      <h2 className="mb-4">{t("account.password")}</h2>
      <form onSubmit={submit} className="flex flex-1 flex-col gap-4">
        {/* The username field is for password managers, which file the new password under it. */}
        <input type="text" autoComplete="username" value={me.user.username} readOnly hidden />
        <Field label={t("account.password.current")} error={fe("current")}>
          {(id) => <PasswordField id={id} autoComplete="current-password" value={f.current} onChange={(e) => setF({ ...f, current: e.target.value })} aria-invalid={!!fe("current")} />}
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t("account.password.new")} hint={t("users.password.hint")} error={fe("new")}>
            {(id) => <PasswordField id={id} autoComplete="new-password" value={f.next} onChange={(e) => setF({ ...f, next: e.target.value })} aria-invalid={!!fe("new")} />}
          </Field>
          <Field label={t("users.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
            {(id) => <PasswordField id={id} autoComplete="new-password" value={f.again} onChange={(e) => setF({ ...f, again: e.target.value })} aria-invalid={mismatch} />}
          </Field>
        </div>
        {general && <ProblemLine error={general} />}
        <div className="mt-auto flex flex-wrap items-center justify-end gap-x-4 gap-y-2">
          <span className="hint mt-0 flex-1">{t("account.password.others")}</span>
          <button className="btn btn-primary" disabled={busy || !f.current || f.next.length < 10 || f.next !== f.again}>
            {t("account.password.change")}
          </button>
        </div>
      </form>
    </section>
  );
}

type SecondAct = "off" | "codes" | "phone";

// Second is the second step of the sign-in, a line across the page: how it stands, and what can be done with it.
function Second({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const changed = useSecondChanged();
  const s = me.second_step;
  const [setting, setSetting] = useState(false);
  const [act, setAct] = useState<SecondAct | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  return (
    <section className="panel flex flex-wrap items-center gap-x-6 gap-y-3 px-4 pt-4 pb-5 sm:px-5 sm:pb-4 lg:col-span-2" aria-labelledby="second-step">
      <div className="min-w-0 flex-1 basis-[260px]">
        <h2 id="second-step" className="flex items-center gap-2.5">
          {t("second.title")}
          {s.on && (
            <span className="inline-flex items-center gap-2 text-[13px] font-normal text-ink-2">
              <span className="dot dot-ok" />
              {t("second.on")}
            </span>
          )}
        </h2>
        <p className="mt-1 text-ink-2">{s.on ? t("second.on.facts", { at: formatTime(ctx, s.since), n: s.codes_left }) : t("second.off.body")}</p>
      </div>
      <div className="flex flex-wrap gap-3">
        {s.on ? (
          <>
            <button className="btn" onClick={() => setAct("phone")}>
              {t("second.phone")}
            </button>
            <button className="btn" onClick={() => setAct("codes")}>
              {t("second.renew")}
            </button>
            <button className="btn" onClick={() => setAct("off")}>
              {t("second.turn_off")}
            </button>
          </>
        ) : (
          <button className="btn" onClick={() => setSetting(true)}>
            {t("second.turn_on")}
          </button>
        )}
      </div>
      {setting && (
        <SecondSetup
          onClose={() => {
            setSetting(false);
            changed();
          }}
        />
      )}
      {act && (
        <SecondCode
          act={act}
          onClose={() => setAct(null)}
          onDone={(made) => {
            setAct(null);
            if (made) setCodes(made);
            else if (act === "phone") setSetting(true);
            else toast(t("second.off.done"));
            changed();
          }}
        />
      )}
      {codes && (
        <Dialog
          title={t("second.codes.title")}
          keep
          onClose={() => setCodes(null)}
          actions={
            <button className="btn btn-primary" onClick={() => setCodes(null)}>
              {t("second.kept")}
            </button>
          }
        >
          <Recovery codes={codes} />
        </Dialog>
      )}
    </section>
  );
}

// SecondSetup sets the second step up in a dialog. The recovery codes in it are shown once: a slipped key does not close
// it then.
function SecondSetup({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const setup = useSecondSetup({ onDone: onClose });
  const kept = setup.stage === "codes";
  return (
    <Dialog
      title={setup.title}
      width={kept || setup.stage === "password" ? 440 : 560}
      keep={kept}
      onClose={onClose}
      actions={
        <>
          {!kept && (
            <button className="btn" onClick={onClose}>
              {t("action.cancel")}
            </button>
          )}
          {setup.button}
        </>
      }
    >
      <div className="pt-1">{setup.body}</div>
    </Dialog>
  );
}

// SecondCode asks for a code before the second step is changed: a browser left open is not enough for it.
function SecondCode({ act, onClose, onDone }: { act: SecondAct; onClose: () => void; onDone: (codes?: string[]) => void }) {
  const { t } = useT();
  const codeError = useCodeError();
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const go = async (code: string) => {
    if (busy) return;
    setBusy(true);
    setErr(null);
    try {
      const body = { code: code.trim() };
      if (act === "codes") onDone((await call(api.POST("/auth/second-step/codes", { body }))).codes);
      else {
        await call(api.POST("/auth/second-step/off", { body }));
        onDone();
      }
    } catch (e) {
      setErr(e);
      setCode("");
      setBusy(false);
    }
  };
  return (
    <Dialog
      title={t(`second.${act}.title`)}
      hold={() => busy}
      onClose={onClose}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button type="submit" form="second-code" className="btn btn-primary" disabled={busy || !code.trim()}>
            {t(`second.${act}.action`)}
          </button>
        </>
      }
    >
      <form
        id="second-code"
        className="flex flex-col gap-4 pt-1"
        onSubmit={(e) => {
          e.preventDefault();
          void go(code);
        }}
      >
        <p>{t(`second.${act}.ask`)}</p>
        <CodeField value={code} onChange={setCode} onWhole={(v) => void go(v)} error={codeError(err)} either focus busy={busy} />
        {err != null && !codeError(err) && <ProblemLine error={err} />}
      </form>
    </Dialog>
  );
}

const expiries = [30, 90, 365, 0] as const;

function Tokens({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const qc = useQueryClient();
  const [making, setMaking] = useState(false);
  const [made, setMade] = useState<S["TokenWithText"] | null>(null);
  const [revoking, setRevoking] = useState<S["Token"] | null>(null);
  const list = useQuery({ queryKey: ["tokens"], queryFn: () => call(api.GET("/tokens")) });
  // Revoked tokens stay listed under the live ones, as a record of what existed.
  const items = useMemo(() => [...(list.data?.items ?? [])].sort((a, b) => Number(!!a.revoked_at) - Number(!!b.revoked_at)), [list.data]);
  const live = items.filter((x) => !x.revoked_at).length;
  const session = me.via === "session";
  const now = Date.now();
  // The tokens fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  return (
    <>
      <Ways />
      {/* As tall with the button as without it, so nothing moves when the list comes empty. */}
      <div className="mb-3 flex min-h-[30px] flex-wrap items-center gap-3 low:mb-2">
        {/* Waiting, a block in the count's line. */}
        <span className="flex-1 text-ink-2">{list.data ? t("account.tokens.count", { n: live }) : !list.error && <SkText w={100} />}</span>
        {/* One primary button on a screen: with no token yet, the empty list's own is the one. */}
        {session && !(list.data && items.length === 0) && (
          <button className="btn btn-primary" onClick={() => setMaking(true)}>
            <Plus size={14} /> {t("account.tokens.make")}
          </button>
        )}
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              {/* With none there is nothing under these names, and in a low window the empty list has their room. */}
              <thead className={list.data && items.length === 0 ? "low:hidden" : ""}>
                <tr>
                  <th>{t("account.col.name")}</th>
                  <th className="hidden sm:table-cell">{t("account.col.prefix")}</th>
                  <th>{t("account.col.scope")}</th>
                  <th className="hidden md:table-cell">{t("account.col.last_used")}</th>
                  <th className="hidden md:table-cell">{t("account.col.expires")}</th>
                  <th className="w-[1%]" />
                </tr>
              </thead>
              <tbody className={arrive}>
                {!list.data && <SkeletonRows rows={3} cols={["", "hidden sm:table-cell", "", "hidden md:table-cell", "hidden md:table-cell", { w: 0 }]} />}
                {items.map((k) => {
                  const expired = !!k.expires_at && new Date(k.expires_at).getTime() <= now;
                  const off = !!k.revoked_at || expired;
                  return (
                    <tr key={k.id} className={off ? "text-ink-3" : ""}>
                      <td>
                        <Name title={k.name} className={off ? "" : "font-medium"} beside={off && <span className={k.revoked_at ? "tag" : "tag tag-bad"}>{t(k.revoked_at ? "account.revoked" : "account.expired")}</span>}>
                          {k.name}
                        </Name>
                      </td>
                      <td className="mono hidden sm:table-cell">{k.prefix}</td>
                      <td className={off ? "" : "text-ink-2"}>{t(`role.${k.scope}`)}</td>
                      <td className="hidden md:table-cell">{k.last_used_at ? <Ago at={k.last_used_at} /> : <span className="text-ink-3">{t("access.never_used")}</span>}</td>
                      <td className="hidden md:table-cell">{k.expires_at ? formatTime(ctx, k.expires_at) : <span className="text-ink-3">{t("account.no_end")}</span>}</td>
                      <td className="text-right">
                        {!k.revoked_at && (
                          // Quiet, as every action in a row is: a framed button in a 34 px
                          // row puts its edges a few pixels from the rules.
                          <button className="btn btn-quiet btn-sm" onClick={() => setRevoking(k)}>
                            {t("account.revoke")}
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of="keys"
                title={t("account.tokens.none")}
                action={
                  session && (
                    <button className="btn btn-primary" onClick={() => setMaking(true)}>
                      <Plus size={14} /> {t("account.tokens.make")}
                    </button>
                  )
                }
              />
            )}
          </ListBox>
        </div>
      )}
      {!session && <p className="hint mt-3">{t("account.tokens.from_session")}</p>}
      {making && (
        <MakeToken
          me={me}
          onClose={() => setMaking(false)}
          onMade={(x) => {
            setMaking(false);
            setMade(x);
          }}
        />
      )}
      {made && <Reveal made={made} onClose={() => setMade(null)} />}
      {revoking && (
        <Confirm
          title={t("account.revoke.title", { name: revoking.name })}
          body={t("account.revoke.body")}
          action={t("account.revoke")}
          onClose={() => setRevoking(null)}
          onConfirm={async () => {
            await call(api.DELETE("/tokens/{id}", { params: { path: { id: revoking.id } } }));
            toast(t("account.revoked.toast", { name: revoking.name }));
            qc.invalidateQueries({ queryKey: ["tokens"] });
          }}
        />
      )}
    </>
  );
}

const rank = { viewer: 0, operator: 1, admin: 2 } as const;

function MakeToken({ me, onClose, onMade }: { me: S["Me"]; onClose: () => void; onMade: (x: S["TokenWithText"]) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const start = useMemo(() => ({ name: "", scope: "viewer" as S["NewTokenInputBody"]["scope"], days: 90 as number }), []);
  const [f, setF] = useState(start);
  // A token can do at most what its maker can.
  const scopes = (["viewer", "operator", "admin"] as const).filter((r) => rank[r] <= rank[me.role]);
  const state = useSave({
    run: () => call(api.POST("/tokens", { body: { name: f.name.trim(), scope: f.scope, expires_days: f.days || undefined } })),
    done: (x) => {
      qc.invalidateQueries({ queryKey: ["tokens"] });
      onMade(x);
    },
    words: (field, code) => (field === "scope" && code === "too_high" ? t("account.error.scope") : undefined),
  });
  return (
    <EditSheet
      title={t("account.tokens.make")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== ""}
      saveLabel={t("account.tokens.make.action")}
    >
      <FormSection>
        <Field label={t("account.col.name")} hint={t("account.token.name.hint")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus placeholder={t("account.token.name.placeholder")} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />}
        </Field>
        <Field label={t("account.col.scope")} hint={t(`account.scope.${f.scope}.hint`)} error={state.fe("scope")} className="col-span-2">
          {() => <Segmented value={f.scope} onChange={(v) => setF({ ...f, scope: v })} options={scopes.map((r) => ({ value: r, label: t(`role.${r}`) }))} />}
        </Field>
        <Field label={t("account.col.expires")} className="col-span-2">
          {(id) => (
            <Combo
              id={id}
              value={f.days}
              onChange={(v) => setF({ ...f, days: v })}
              options={expiries.map((d) => ({ value: d as number, label: d ? t("account.expires.days", { n: d }) : t("account.no_end") }))}
            />
          )}
        </Field>
      </FormSection>
    </EditSheet>
  );
}

// Reveal shows a new token's text, the one time it can be seen.
function Reveal({ made, onClose }: { made: S["TokenWithText"]; onClose: () => void }) {
  const { t } = useT();
  return (
    <Dialog
      title={t("account.reveal.title", { name: made.token.name })}
      onClose={onClose}
      keep
      actions={
        <button className="btn btn-primary" onClick={onClose}>
          {t("account.reveal.done")}
        </button>
      }
    >
      <p>{t("account.reveal.body")}</p>
      <Once text={made.text} label={t("account.reveal.title", { name: made.token.name })} />
      <p className="mt-3 text-ink-2">{t("account.reveal.use")}</p>
      <CodeBlock className="mt-2" text="Authorization: Bearer <token>" />
    </Dialog>
  );
}
