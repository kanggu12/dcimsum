// The saved views of a list: a row of names over its filters, one press each, with the one that is
// shown marked. Beside the count in the head stands what can be done with the filters as they are:
// save them under a name, or, when a view was opened and changed since, put them in its place or go
// back to it. The row is there once there is a view; saving the first one brings it.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { PencilLine, Trash2, Users } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { useT } from "../i18n";
import { forget, keep, recall } from "../lib/keep";
import { currentView, viewPath, type View, type ViewPage } from "../lib/views";
import { ProblemLine, useProblemText } from "./Bits";
import { Field, Toggle } from "./Fields";
import { can } from "./Header";
import { Confirm, Dialog, useToast } from "./Layer";
import { MoreMenu } from "./MoreMenu";
import { everywhere } from "../lib/where";

// useViews is every view the person has: their own and the shared ones, of all lists.
export const useViews = () => useQuery({ queryKey: ["views"], queryFn: () => call(api.GET("/views")) });

// mayChange: who saved a view, and an admin a shared one.
const mayChange = (me: S["Me"], v: View) => v.user_id === me.user.id || (v.shared && can(me, "admin"));

function useHere(page: ViewPage) {
  const [params, setParams] = useSearchParams();
  const all = useViews();
  const views = all.data?.items.filter((v) => v.page === page);
  return { views, ...currentView(views ?? [], params), go: (search: string) => setParams(new URLSearchParams(search), { replace: true }) };
}

// ViewRow is the row of names.
export function ViewRow({ page, me }: { page: ViewPage; me: S["Me"] }) {
  const { t } = useT();
  const { views, view, changed, filters, go } = useHere(page);
  const [editing, setEditing] = useState<View | null>(null);
  const [deleting, setDeleting] = useState<View | null>(null);
  const toast = useToast();
  const qc = useQueryClient();
  // Until the views have come the row keeps its place, where there was one the last time: it
  // pushed the list down when it came.
  const had = `views.${page}`;
  const [expected] = useState(() => recall(had) !== null);
  useEffect(() => {
    if (views?.length) keep(had, "1");
    else if (views) forget(had);
  }, [views?.length, had]); // eslint-disable-line react-hooks/exhaustive-deps
  if (views ? views.length === 0 : !expected) return null;
  const all = !filters;
  // Two of one name are told apart by who shares them.
  const twice = (v: View) => views!.some((x) => x !== v && x.name.toLowerCase() === v.name.toLowerCase());
  const mark = (on: boolean) => `relative flex h-9 min-w-0 items-center gap-1.5 whitespace-nowrap transition-colors duration-150 ${on ? "text-ink after:absolute after:inset-x-0 after:-bottom-px after:h-[2px] after:bg-[var(--ink)]" : "text-ink-2 hover:text-ink"}`;
  return (
    // It breaks where the names do not fit: there is no telling how many there will be, and one that
    // is out of sight is not used.
    <nav aria-label={t("views.title")} className="mb-4">
      <div className="flex min-h-[37px] flex-wrap items-center gap-x-4 border-b border-line sm:gap-x-6">
        {views && (
          <Link to={`/${page}`} aria-current={all ? "true" : undefined} className={mark(all)}>
            {t("views.all")}
          </Link>
        )}
        {views?.map((v) => {
          const on = v === view;
          const mine = v.user_id === me.user.id;
          return (
            <span key={v.id} className="flex max-w-full items-center gap-1">
              <Link to={viewPath(v)} aria-current={on ? "true" : undefined} className={mark(on)}>
                <span className="min-w-0 truncate">{v.name}</span>
                {v.shared && (
                  <span title={mine ? t("views.shared") : t("views.shared_by", { name: v.owner })} className="inline-flex items-center gap-1 text-ink-3">
                    <Users size={14} aria-hidden="true" />
                    <span className={!mine && twice(v) ? "" : "sr-only"}>{mine ? t("views.shared") : twice(v) ? v.owner : t("views.shared_by", { name: v.owner })}</span>
                  </span>
                )}
                {/* Changed since it was opened; what to do about it stands in the head. */}
                {on && changed && <span className="h-1.5 w-1.5 rounded-full bg-[var(--accent)]" title={t("views.changed", { name: v.name })} />}
              </Link>
              {on && mayChange(me, v) && (
                <MoreMenu
                  bare
                  label={t("views.menu", { name: v.name })}
                  className="btn-quiet btn-icon btn-sm"
                  actions={[
                    { label: t("views.edit"), icon: PencilLine, run: () => setEditing(v) },
                    { label: t("action.delete"), icon: Trash2, run: () => setDeleting(v), rule: true, danger: true },
                  ]}
                />
              )}
            </span>
          );
        })}
      </div>
      {editing && <ViewDialog page={page} me={me} view={editing} query={editing.query} onClose={() => setEditing(null)} />}
      {deleting && (
        <Confirm
          title={t("views.delete.title", { name: deleting.name })}
          body={deleting.shared ? t("views.delete.shared") : undefined}
          action={t("action.delete")}
          onClose={() => setDeleting(null)}
          onConfirm={async () => {
            await call(api.DELETE("/views/{id}", { params: { path: { id: deleting.id } }, headers: ifMatch(deleting.version) }));
            toast(t("views.deleted", { name: deleting.name }));
            // The list stays as it is, under no name.
            go(filters);
            await qc.invalidateQueries({ queryKey: ["views"] });
            setDeleting(null);
          }}
        />
      )}
    </nav>
  );
}

// ViewActions stands in the facts of the page's head: what can be done with the filters as they are.
export function ViewActions({ page, me }: { page: ViewPage; me: S["Me"] }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const { views, view, changed, filters } = useHere(page);
  const [saving, setSaving] = useState(false);
  const [busy, setBusy] = useState(false);
  if (!views || !filters || (view && !changed)) return null;
  const replace = async () => {
    if (!view) return;
    setBusy(true);
    try {
      await call(api.PUT("/views/{id}", { params: { path: { id: view.id } }, headers: ifMatch(view.version), body: { page, name: view.name, shared: view.shared, query: filters } }));
      toast(t("views.saved", { name: view.name }));
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      await qc.invalidateQueries({ queryKey: ["views"] });
      setBusy(false);
    }
  };
  return (
    <>
      {view && <span className="text-ink">{t("views.changed", { name: view.name })}</span>}
      {view && mayChange(me, view) && (
        <Press onClick={replace} disabled={busy}>
          {t("views.replace")}
        </Press>
      )}
      <Press onClick={() => setSaving(true)}>{t(view ? "views.new" : "views.save")}</Press>
      {view && (
        <Link to={viewPath(view)} className={pressed}>
          {t("views.revert")}
        </Link>
      )}
      {saving && <ViewDialog page={page} me={me} query={filters} onClose={() => setSaving(false)} />}
    </>
  );
}

// A press among the facts of the head looks like the link it stands beside.
export const pressed = "underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]";
function Press({ onClick, disabled, children }: { onClick: () => void; disabled?: boolean; children: ReactNode }) {
  return (
    <button type="button" className={pressed} onClick={onClick} disabled={disabled}>
      {children}
    </button>
  );
}

// ViewDialog asks for a view's name and whether everybody has it, for a new one or one there is.
function ViewDialog({ page, me, view, query, onClose }: { page: ViewPage; me: S["Me"]; view?: View; query: string; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [, setParams] = useSearchParams();
  const [name, setName] = useState(view?.name ?? "");
  const [shared, setShared] = useState(view?.shared ?? false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const own = err?.field("name");
  const save = async () => {
    if (busy || !name.trim()) return;
    setBusy(true);
    setErr(null);
    const body = { page, name: name.trim(), query, shared };
    try {
      const saved = await call(view ? api.PUT("/views/{id}", { params: { path: { id: view.id } }, headers: ifMatch(view.version), body }) : api.POST("/views", { body }));
      await qc.invalidateQueries({ queryKey: ["views"] });
      // What is on the page is now this view.
      if (!view) setParams(new URLSearchParams(`${saved.query}&view=${saved.id}`), { replace: true });
      toast(t("views.saved", { name: saved.name }));
      onClose();
    } catch (e) {
      setErr(e instanceof ApiError ? e : null);
      setBusy(false);
    }
  };
  return (
    <Dialog
      title={t(view ? "views.edit.title" : "views.save.title")}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || !name.trim()}>
            {t("action.save")}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pt-1">
        <Field label={t("views.name")} error={own ? t(`error.${own.code}`) : undefined}>
          {(id) => <input id={id} className="field" autoFocus maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}
        </Field>
        {/* Putting one in everybody's list is for operators; who shared one can take it back. */}
        {(everywhere(me, "operator") || view?.shared) && <Toggle checked={shared} onChange={setShared} label={t("views.share")} />}
        {err && !own && <ProblemLine error={err} />}
      </div>
    </Dialog>
  );
}
