// Users: the people who sign in, with their role and when they last did. Admins add people,
// change roles, set a password for someone who lost theirs, and turn accounts off. The server
// keeps at least one admin who can sign in, and nobody can delete themselves.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, ProblemLine } from "../components/Bits";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field, Segmented, Toggle } from "../components/Fields";
import { Confirm, Dialog, useToast } from "../components/Layer";
import { ago, useT } from "../i18n";

const roles = ["viewer", "operator", "admin"] as const;

export default function Users({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const ctx = useT();
  const [editing, setEditing] = useState<S["User"] | "new" | null>(null);
  const list = useQuery({ queryKey: ["users"], queryFn: () => call(api.GET("/users")) });
  const items = list.data?.items ?? [];
  const admins = items.filter((u) => u.role === "admin" && !u.disabled).length;
  // The people fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  return (
    <>
      <PageHead
        title={t("users.title")}
        facts={
          // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
          // not when the list could not be read, which is said under it and waits for nothing.
          !list.data ? (
            !list.error && <SkText w={120} />
          ) : (
            <>
              <span>{t("users.count", { n: items.length })}</span>
              <span>{t("users.admins", { n: admins })}</span>
            </>
          )
        }
        actions={
          <button className="btn btn-primary" onClick={() => setEditing("new")}>
            <Plus size={15} /> {t("users.add")}
          </button>
        }
      />
      {list.error ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-hidden">
          <div className="overflow-x-auto">
            <table className="table">
              <thead>
                <tr>
                  <th>{t("users.col.name")}</th>
                  <th>{t("users.col.role")}</th>
                  <th className="hidden sm:table-cell">{t("users.col.last_login")}</th>
                  <th className="hidden md:table-cell">{t("users.col.language")}</th>
                </tr>
              </thead>
              <tbody className={arrive}>
                {!list.data && <SkeletonRows rows={4} cols={["", "", "hidden sm:table-cell", "hidden md:table-cell"]} />}
                {items.map((u) => (
                  <tr key={u.id} className="cursor-default" onClick={() => setEditing(u)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && setEditing(u)}>
                    <td>
                      <span className="flex items-center gap-2.5">
                        <span className={`grid h-6 w-6 flex-none place-items-center rounded-xs text-xs font-semibold ${u.disabled ? "border border-line-2 text-ink-3" : "bg-[var(--ink)] text-[var(--panel)]"}`}>
                          {(u.display_name || u.username).slice(0, 1).toUpperCase()}
                        </span>
                        <span className={`font-medium ${u.disabled ? "text-ink-3" : ""}`}>{u.display_name || u.username}</span>
                        {u.display_name && <span className="mono hidden text-ink-3 sm:inline">{u.username}</span>}
                        {u.id === me.user.id && <span className="tag">{t("users.you")}</span>}
                        {u.disabled && <span className="tag">{t("users.disabled")}</span>}
                      </span>
                    </td>
                    <td className={u.disabled ? "text-ink-3" : "text-ink-2"}>{t(`role.${u.role}`)}</td>
                    <td className="hidden text-ink-2 sm:table-cell" title={u.last_login_at ?? undefined}>
                      {u.last_login_at ? ago(ctx, u.last_login_at) : <span className="text-ink-3">{t("users.never")}</span>}
                    </td>
                    <td className="hidden text-ink-2 md:table-cell">{u.locale === "ko" ? "한국어" : u.locale === "en" ? "English" : <span className="text-ink-3">{t("users.browser_language")}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && <Empty title={t("users.none")} />}
          </div>
        </div>
      )}
      {editing === "new" && <NewUser onClose={() => setEditing(null)} />}
      {editing && editing !== "new" && <EditUser user={editing} me={me} onClose={() => setEditing(null)} />}
    </>
  );
}

const userWords = (t: (k: string) => string) => (field: string, code: string) => {
  if (field === "username") return code === "taken" ? t("users.error.username_taken") : t("users.error.username");
  if (field === "password" && code === "weak") return t("error.weak");
  return undefined;
};

function NewUser({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => ({ username: "", display_name: "", password: "", password2: "", role: "operator" as S["NewUserBody"]["role"], locale: "" as "" | "en" | "ko" }), []);
  const [f, setF] = useState(start);
  const set = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => setF((x) => ({ ...x, [k]: v }));
  const mismatch = f.password2 !== "" && f.password !== f.password2;
  const state = useSave({
    run: () =>
      call(api.POST("/users", { body: { username: f.username.trim(), display_name: f.display_name.trim(), password: f.password, role: f.role, locale: f.locale } })),
    done: (u) => {
      toast(t("users.created", { name: u.username }));
      qc.invalidateQueries({ queryKey: ["users"] });
      onClose();
    },
    words: userWords(t),
  });
  return (
    <EditSheet
      title={t("users.add")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.username.trim() !== "" && f.password.length >= 10 && f.password === f.password2}
      creating
    >
      <FormSection>
        <Field label={t("users.username")} hint={t("users.username.hint")} error={state.fe("username")}>
          {(id) => <input id={id} className="field mono" autoFocus autoComplete="off" spellCheck={false} value={f.username} onChange={(e) => set("username", e.target.value)} aria-invalid={!!state.fe("username")} />}
        </Field>
        <Field label={t("users.display_name")} optional>
          {(id) => <input id={id} className="field" autoComplete="off" value={f.display_name} onChange={(e) => set("display_name", e.target.value)} />}
        </Field>
        <Field label={t("users.password")} hint={t("users.password.hint")} error={state.fe("password")}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" value={f.password} onChange={(e) => set("password", e.target.value)} aria-invalid={!!state.fe("password")} />}
        </Field>
        <Field label={t("users.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" value={f.password2} onChange={(e) => set("password2", e.target.value)} aria-invalid={mismatch} />}
        </Field>
        <Field label={t("users.col.role")} hint={t(`users.role.${f.role}.hint`)} className="col-span-2">
          {() => <Segmented value={f.role} onChange={(v) => set("role", v)} options={roles.map((r) => ({ value: r, label: t(`role.${r}`) }))} />}
        </Field>
        <Field label={t("users.col.language")} className="col-span-2">
          {(id) => (
            <Combo
              id={id}
              value={f.locale}
              onChange={(v) => set("locale", v)}
              options={[
                { value: "" as const, label: t("users.browser_language") },
                { value: "en" as const, label: "English" },
                { value: "ko" as const, label: "한국어" },
              ]}
            />
          )}
        </Field>
      </FormSection>
    </EditSheet>
  );
}

// userShape is what the edit sheet holds of a user.
const userShape = (u: S["User"]) => ({ display_name: u.display_name, role: u.role, disabled: u.disabled });

function EditUser({ user, me, onClose }: { user: S["User"]; me: S["Me"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => userShape(user), [user]);
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const [password, setPassword] = useState(false);
  const self = user.id === me.user.id;
  const state = useSave({
    version: user.version,
    run: (version, f) => call(api.PUT("/users/{id}", { params: { path: { id: user.id } }, body: { ...f, display_name: f.display_name.trim() }, headers: ifMatch(version) })),
    done: () => {
      toast(t("users.saved", { name: user.username }));
      qc.invalidateQueries({ queryKey: ["users"] });
      qc.invalidateQueries({ queryKey: ["me"] });
      onClose();
    },
    form: { start, value: f, set: setF, from: userShape },
  });
  return (
    <EditSheet
      title={user.display_name || user.username}
      subtitle={<span className="mono">{user.username}</span>}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      footerStart={
        <>
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
          {/* One's own password is changed on one's account page, with the current one, and the
              session stays. Set here, as for someone who forgot theirs, it ended every session,
              this one too, and signed the admin out. */}
          {self ? (
            <Link className="btn" to="/account">
              <KeyRound size={14} /> {t("users.set_password")}
            </Link>
          ) : (
            <button className="btn" onClick={() => setPassword(true)}>
              <KeyRound size={14} /> {t("users.set_password")}
            </button>
          )}
        </>
      }
    >
      <FormSection>
        <Field label={t("users.display_name")} optional className="col-span-2">
          {(id) => <input id={id} className="field" value={f.display_name} onChange={(e) => setF({ ...f, display_name: e.target.value })} />}
        </Field>
        <Field label={t("users.col.role")} hint={t(`users.role.${f.role}.hint`)} className="col-span-2">
          {() => <Segmented value={f.role} onChange={(v) => setF({ ...f, role: v })} options={roles.map((r) => ({ value: r, label: t(`role.${r}`) }))} />}
        </Field>
        <Field label={t("users.turn_off")} hint={t("users.turn_off.hint")} className="col-span-2">
          {(id) => <Toggle id={id} checked={f.disabled} onChange={(v) => setF({ ...f, disabled: v })} />}
        </Field>
      </FormSection>
      {self && <p className="hint">{t("users.self.hint")}</p>}
      {password && <SetPassword user={user} onClose={() => setPassword(false)} />}
      {deleting && (
        <Confirm
          title={t("users.delete.title", { name: user.username })}
          body={t("users.delete.body")}
          action={t("action.delete")}
          name={user.username}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/users/{id}", { params: { path: { id: user.id } }, headers: ifMatch(user.version) }));
            toast(t("users.deleted", { name: user.username }));
            qc.invalidateQueries({ queryKey: ["users"] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// SetPassword gives someone a new password: for a person who forgot theirs. All their sessions
// end, so whoever had the old one is out.
function SetPassword({ user, onClose }: { user: S["User"]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const mismatch = pw2 !== "" && pw !== pw2;
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      await call(api.PUT("/users/{id}/password", { params: { path: { id: user.id } }, body: { password: pw } }));
      toast(t("users.password.set", { name: user.username }));
      onClose();
    } catch (e) {
      setErr(e);
    } finally {
      setBusy(false);
    }
  };
  const weak = err instanceof ApiError && err.code === "weak";
  return (
    <Dialog
      title={t("users.set_password.title", { name: user.username })}
      onClose={onClose}
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || pw.length < 10 || pw !== pw2} onClick={save}>
            {t("users.set_password")}
          </button>
        </>
      }
    >
      <p>{t("users.set_password.body")}</p>
      <div className="mt-3 flex flex-col gap-3 text-ink">
        <Field label={t("users.password")} hint={t("users.password.hint")} error={weak ? t("error.weak") : undefined}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />}
        </Field>
        <Field label={t("users.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <input id={id} className="field" type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} aria-invalid={mismatch} />}
        </Field>
        {err != null && !weak && <ProblemLine error={err} />}
      </div>
    </Dialog>
  );
}
