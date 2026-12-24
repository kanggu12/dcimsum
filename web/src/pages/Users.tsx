// Users: the people who sign in, with their role and when they last did, and the identity
// providers some of them come from. Admins add people, change roles, set a password for someone who
// lost theirs, and turn accounts off; what a provider says of its people is not changed here. The
// server keeps at least one admin with a password here, and nobody can delete themselves.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Link, Navigate, Route, Routes, useLocation } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, ProblemLine } from "../components/Bits";
import { SkButton, SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field, PasswordField, Segmented, Toggle } from "../components/Fields";
import { Confirm, Dialog, useToast } from "../components/Layer";
import { Tabs } from "../components/Tabs";
import { InTeams, Places, Where, inOf, placeName, placesOf, type PlaceIn } from "../components/Where";
import { ago, useT } from "../i18n";
import { useProviders } from "./users/ProviderForm";
import { Providers } from "./users/Providers";

const roles = ["viewer", "operator", "admin"] as const;

export default function Users({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const ctx = useT();
  const [editing, setEditing] = useState<S["User"] | "new" | null>(null);
  const onProviders = useLocation().pathname.startsWith("/users/providers");
  const [adding, setAdding] = useState(false);
  const providers = useProviders();
  const from = (id: number | null) => providers.data?.items.find((p) => p.id === id)?.name;
  const list = useQuery({ queryKey: ["users"], queryFn: () => call(api.GET("/users")) });
  const items = list.data?.items ?? [];
  const admins = items.filter((u) => u.role === "admin" && !u.disabled).length;
  // The people fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!list.data);
  const people =
    list.error && !list.data ? (
      <ErrorNote error={list.error} retry={() => list.refetch()} />
    ) : (
      <div className="panel overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th>{t("users.col.name")}</th>
                <th>{t("users.col.role")}</th>
                <th className="hidden lg:table-cell">{t("where.col")}</th>
                <th className="hidden sm:table-cell">{t("users.col.last_login")}</th>
                <th className="hidden md:table-cell">{t("users.col.language")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!list.data && <SkeletonRows rows={4} cols={["", "", "hidden lg:table-cell", "hidden sm:table-cell", "hidden md:table-cell"]} />}
              {items.map((u) => (
                <tr key={u.id} className="cursor-default" onClick={() => setEditing(u)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && setEditing(u)}>
                  <td>
                    <span className="flex items-center gap-2.5">
                      <span className={`font-medium ${u.disabled ? "text-ink-3" : ""}`}>{u.display_name || u.username}</span>
                      {u.display_name && <span className="mono hidden text-ink-3 sm:inline">{u.username}</span>}
                      {u.id === me.user.id && <span className="tag">{t("users.you")}</span>}
                      {u.provider_id && <span className="tag">{from(u.provider_id) ?? t("idp.one")}</span>}
                      {u.disabled && <span className="tag">{t("users.disabled")}</span>}
                    </span>
                  </td>
                  <td className={u.disabled ? "text-ink-3" : "text-ink-2"}>{t(`role.${u.role}`)}</td>
                  <td className="hidden lg:table-cell">
                    <Seen user={u} />
                  </td>
                  <td className="hidden text-ink-2 sm:table-cell" title={u.last_login_at ?? undefined}>
                    {u.last_login_at ? ago(ctx, u.last_login_at) : <span className="text-ink-3">{t("users.never")}</span>}
                  </td>
                  <td className="hidden text-ink-2 md:table-cell">
                    {u.locale === "ko" ? "한국어" : u.locale === "en" ? "English" : <span className="text-ink-3">{t("users.browser_language")}</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data && items.length === 0 && <Empty title={t("users.none")} />}
        </div>
      </div>
    );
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
          !onProviders ? (
            <button className="btn btn-primary" onClick={() => setEditing("new")}>
              <Plus size={14} /> {t("users.add")}
            </button>
          ) : // The empty list has the button itself, and while the list is on its way a block holds its place.
          !providers.data ? (
            !providers.error && <SkButton w={110} />
          ) : (
            providers.data.items.length > 0 && (
              <button className="btn btn-primary" onClick={() => setAdding(true)}>
                <Plus size={14} /> {t("idp.add")}
              </button>
            )
          )
        }
      />
      <Tabs
        label={t("users.title")}
        items={[
          { to: "/users", end: true, label: t("users.title") },
          { to: "/users/providers", label: t("idp.title"), badge: !!providers.data?.items.length && <span className="text-xs text-ink-3">{providers.data.items.length}</span> },
        ]}
      />
      <Routes>
        <Route path="providers" element={<Providers list={providers} adding={adding} onAdd={() => setAdding(true)} onAdded={() => setAdding(false)} />} />
        <Route path="*" element={<Navigate to="/users" replace />} />
        <Route index element={people} />
      </Routes>
      {editing === "new" && <NewUser onClose={() => setEditing(null)} />}
      {editing && editing !== "new" && <EditUser user={editing} me={me} provider={editing.provider_id ? (from(editing.provider_id) ?? t("idp.one")) : undefined} onClose={() => setEditing(null)} />}
    </>
  );
}

// Seen is what somebody sees: everything, or the places and the teams that they are given.
function Seen({ user: u }: { user: S["User"] }) {
  const { t } = useT();
  const names = [...u.places.map((p) => `${placeName(p)}${u.everywhere ? ` (${t(`role.${p.role}`)})` : ""}`), ...(u.everywhere ? [] : u.teams.map((x) => t("where.team", { name: x.name })))];
  const all = u.everywhere ? [t("where.all"), ...names] : names;
  if (!all.length) return <span className="text-ink-3">{t("where.nothing")}</span>;
  return (
    <span className="block max-w-[320px] truncate text-ink-2" title={all.join("\n")}>
      {all.join(", ")}
    </span>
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
  const start = useMemo(() => ({ username: "", display_name: "", password: "", password2: "", role: "operator" as S["NewUserBody"]["role"], everywhere: true, places: [] as PlaceIn[], team_ids: [] as number[], locale: "" as "" | "en" | "ko" }), []);
  const [f, setF] = useState(start);
  const set = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => setF((x) => ({ ...x, [k]: v }));
  const mismatch = f.password2 !== "" && f.password !== f.password2;
  const state = useSave({
    run: () => call(api.POST("/users", { body: { username: f.username.trim(), display_name: f.display_name.trim(), password: f.password, role: f.role, everywhere: f.role === "admin" || f.everywhere, places: placesOf(f.role, f.everywhere, f.places), team_ids: f.team_ids, locale: f.locale } })),
    done: (u) => {
      toast(t("users.created", { name: u.username }));
      for (const k of ["users", "teams", "team"]) qc.invalidateQueries({ queryKey: [k] });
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
          {(id) => (
            <input
              id={id}
              className="field mono"
              autoFocus
              autoComplete="off"
              spellCheck={false}
              value={f.username}
              onChange={(e) => set("username", e.target.value)}
              aria-invalid={!!state.fe("username")}
            />
          )}
        </Field>
        <Field label={t("users.display_name")} optional>
          {(id) => <input id={id} className="field" autoComplete="off" value={f.display_name} onChange={(e) => set("display_name", e.target.value)} />}
        </Field>
        <Field label={t("users.password")} hint={t("users.password.hint")} error={state.fe("password")}>
          {(id) => <PasswordField id={id} autoComplete="new-password" value={f.password} onChange={(e) => set("password", e.target.value)} aria-invalid={!!state.fe("password")} />}
        </Field>
        <Field label={t("users.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <PasswordField id={id} autoComplete="new-password" value={f.password2} onChange={(e) => set("password2", e.target.value)} aria-invalid={mismatch} />}
        </Field>
        <Field label={t("users.col.role")} hint={roleHint(t, f.role, f.everywhere)} className="col-span-2">
          {() => <Segmented value={f.role} onChange={(v) => set("role", v)} options={roles.map((r) => ({ value: r, label: t(`role.${r}`) }))} />}
        </Field>
        <Where role={f.role} everywhere={f.everywhere} places={f.places} teams={f.team_ids.length} onChange={(v) => setF((x) => ({ ...x, ...v }))} error={state.fe("places")} />
        <InTeams value={f.team_ids} onChange={(v) => set("team_ids", v)} error={state.fe("team_ids")} />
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
const userShape = (u: S["User"]) => ({ display_name: u.display_name, role: u.role, disabled: u.disabled, everywhere: u.everywhere, places: u.places.map(inOf), team_ids: u.teams.filter((x) => !x.by_group).map((x) => x.id) });

// roleHint is what a role may do, where it holds: a viewer of some places does not see everything.
const roleHint = (t: (k: string) => string, role: S["User"]["role"], everywhere: boolean) => t(role === "admin" || everywhere ? `users.role.${role}.hint` : `where.role.${role}.hint`);

// With a provider (its name), the name and the role are what it says, and only whether the account
// works is changed here.
function EditUser({ user, me, provider, onClose }: { user: S["User"]; me: S["Me"]; provider?: string; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = useMemo(() => userShape(user), [user]);
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const [password, setPassword] = useState(false);
  const self = user.id === me.user.id;
  const byGroup = user.teams.filter((x) => x.by_group);
  const state = useSave({
    version: user.version,
    run: (version, f) => call(api.PUT("/users/{id}", { params: { path: { id: user.id } }, body: { ...f, display_name: f.display_name.trim(), everywhere: f.role === "admin" || f.everywhere, places: placesOf(f.role, f.everywhere, f.places) }, headers: ifMatch(version) })),
    done: () => {
      toast(t("users.saved", { name: user.username }));
      for (const k of ["users", "teams", "team", "me"]) qc.invalidateQueries({ queryKey: [k] });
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
        <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
          <Trash2 size={14} /> {t("action.delete")}
        </button>
      }
    >
      <FormSection>
        <Field label={t("users.display_name")} optional className="col-span-2">
          {(id) =>
            provider ? <span>{f.display_name || user.username}</span> : <input id={id} className="field" value={f.display_name} onChange={(e) => setF({ ...f, display_name: e.target.value })} />
          }
        </Field>
        <Field label={t("users.col.role")} hint={provider ? t("idp.user.hint", { name: provider }) : roleHint(t, f.role, f.everywhere)} className="col-span-2">
          {() =>
            provider ? <span>{t(`role.${f.role}`)}</span> : <Segmented value={f.role} onChange={(v) => setF({ ...f, role: v })} options={roles.map((r) => ({ value: r, label: t(`role.${r}`) }))} />
          }
        </Field>
        {provider ? (
          // What the provider says of them stays; what is given to them here comes on top of it.
          f.role !== "admin" && (
            <Field label={t("where.title")} hint={f.everywhere ? undefined : t("where.provider.hint")} className="col-span-2">
              {() => (f.everywhere ? <span>{t("where.all")}</span> : <Places label={t("where.places")} value={f.places} onChange={(places) => setF({ ...f, places })} error={state.fe("places")} />)}
            </Field>
          )
        ) : (
          <Where role={f.role} everywhere={f.everywhere} places={f.places} teams={f.team_ids.length + byGroup.length} onChange={(v) => setF({ ...f, ...v })} error={state.fe("places")} />
        )}
        <InTeams value={f.team_ids} byGroup={byGroup} onChange={(team_ids) => setF({ ...f, team_ids })} error={state.fe("team_ids")} />
        {/* One's own password is changed on one's account page, with the current one, and the session stays. Set here, as
            for someone who forgot theirs, it ended every session, this one too, and signed the admin out. */}
        {!provider && (
          <Field label={t("users.password")} className="col-span-2">
            {(id) =>
              self ? (
                <Link id={id} className="btn" to="/account">
                  <KeyRound size={14} /> {t("users.set_password")}
                </Link>
              ) : (
                <button id={id} type="button" className="btn" onClick={() => setPassword(true)}>
                  <KeyRound size={14} /> {t("users.set_password")}
                </button>
              )
            }
          </Field>
        )}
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
          {(id) => <PasswordField id={id} autoComplete="new-password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />}
        </Field>
        <Field label={t("users.password2")} error={mismatch ? t("setup.password.mismatch") : undefined}>
          {(id) => <PasswordField id={id} autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} aria-invalid={mismatch} />}
        </Field>
        {err != null && !weak && <ProblemLine error={err} />}
      </div>
    </Dialog>
  );
}
