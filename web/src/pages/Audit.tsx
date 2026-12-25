// The audit log: every change, newest first, with who made it. A row opens what the thing was
// before and after, field by field, with the changed fields marked. The server pages by
// "entries older than this one", so the list grows with "show older" rather than numbered pages.
import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { useFieldNames } from "../components/Custom";
import { Empty, ErrorNote, PageHead, entityHref } from "../components/Bits";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { Combo, SearchField, Toggle, useDebounced, withGone } from "../components/Fields";
import { Sheet } from "../components/Layer";
import { ViewActions, ViewRow } from "../components/Views";
import { formatTime, useT } from "../i18n";
import { bookkeeping, partsOf, rowsOf, type Row } from "../lib/auditdiff";
import { saidOf } from "../lib/auditsaid";
import { olderThan, shownOf } from "../lib/pages";

const LIMIT = 100;
const entities = [
  "device",
  "rack",
  "room",
  "room_object",
  "room_picture",
  "photo",
  "site",
  "role",
  "cable",
  "prefix",
  "reservation",
  "credential",
  "secret_store",
  "snmp_definition",
  "credential_rule",
  "access_path",
  "gateway",
  "host_key",
  "tls_pin",
  "user",
  "token",
  "settings",
  "alert_channel",
  "identity_provider",
  "saml_key",
  "quiet_time",
  "work_order",
  "work_step",
  "rack_check",
  "team",
  "calendar",
  "cluster",
  "cluster_node",
  "netbox",
  "scan",
  "job",
  "backup",
  "view",
] as const;
// What can be done to them, by its word in the list: the common first, then by the page it is of.
const actions = [
  "update",
  "create",
  "delete",
  "bulk",
  "layout",
  "connect",
  "drift_accept",
  "credential",
  "reach_confirm",
  "accept",
  "release",
  "forget_secrets",
  "snmp_walk",
  "snmp_try",
  "compact",
  "cancel",
  "test",
  "try",
  "resend",
  "end",
  "replace",
  "move",
  "match",
  "run",
  "start",
  "readdress",
  "login",
  "logout",
  "password",
  "token",
  "prefs",
  "revoke",
  "download",
  "restore",
  "setup",
  "done",
  "undo",
  "mark",
  "found",
  "unmark",
  "settle",
] as const;
const periods = { "1d": 86_400_000, "7d": 7 * 86_400_000, "30d": 30 * 86_400_000 } as const;
type Period = keyof typeof periods | "";

// word looks a key up and falls back to the raw value: a kind of change added later still shows.
function useWord() {
  const { t } = useT();
  return (key: string, raw: string) => {
    const w = t(key);
    return w === key ? raw : w;
  };
}

export default function Audit({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const word = useWord();
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState<S["AuditEntry"] | null>(null);
  const user = Number(params.get("user")) || 0;
  const entity = params.get("entity") ?? "";
  const action = params.get("action") ?? "";
  const period = (Object.keys(periods) as Period[]).find((p) => p === params.get("period")) ?? "";
  // The list asks with the address bar's text, and an address changed by other means puts its text
  // in the field.
  const q = params.get("q") ?? "";
  const [text, setText] = useState(q);
  const typed = useDebounced(text.trim(), 250);
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  const update = (k: string, v: string | number) => {
    const next = new URLSearchParams(params);
    if (v) next.set(k, String(v));
    else next.delete(k);
    setParams(next, { replace: true });
  };
  useEffect(() => {
    if (typed !== q) update("q", typed);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);

  const actors = useQuery({ queryKey: ["audit", "actors"], queryFn: () => call(api.GET("/audit/actors")) });
  const log = useInfiniteQuery({
    queryKey: ["audit", { q, user, entity, action, period }],
    queryFn: ({ pageParam }) =>
      call(
        api.GET("/audit", {
          params: {
            query: {
              q: q || undefined,
              user_id: user || undefined,
              entity: entity || undefined,
              action: action || undefined,
              // The window is counted back from when the page asks, so a refresh moves it along.
              since: period ? new Date(Date.now() - periods[period]).toISOString() : undefined,
              before: pageParam || undefined,
              // One more than a page shows, to know whether there is an older page.
              limit: LIMIT + 1,
            },
          },
        }),
      ),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, LIMIT),
    placeholderData: keepPreviousData,
  });
  const items = useMemo(() => log.data?.pages.flatMap((p) => shownOf(p.items, LIMIT)) ?? [], [log.data]);
  const filtered = !!(q || user || entity || action || period);
  // The entries fade in where the skeleton stood, the first time they come (not with a filter).
  const arrive = useArrive(!!log.data);

  return (
    <>
      {/* Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
          not when the log could not be read, which is said under it and waits for nothing. */}
      <PageHead title={t("audit.title")} facts={
          log.data ? (
            <>
              <span>{t(log.hasNextPage ? "audit.shown_more" : "audit.shown", { n: items.length })}</span>
              <ViewActions page="audit" me={me} />
            </>
          ) : (
            !log.error && <SkText w={120} />
          )
        }
      />
      <ViewRow page="audit" me={me} />
      {/* On a phone the search has a row of its own and the filters share the next two. */}
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <SearchField label={t("audit.search")} text={text} setText={setText} className="w-full sm:max-md:!max-w-none sm:max-md:!basis-full" />
        <div className="min-w-0 flex-[1_1_140px] md:max-w-[180px] md:flex-[1_1_124px]">
          <Combo
            value={user}
            onChange={(v) => update("user", v)}
            options={withGone([{ value: 0, label: t("audit.anyone") }, ...(actors.data?.items ?? []).map((a) => ({ value: a.user_id, label: a.name, text: a.name, hint: a.entries }))], user, !!actors.data, t("views.gone"))}
          />
        </div>
        <div className="min-w-0 flex-[1_1_140px] md:max-w-[180px] md:flex-[1_1_124px]">
          <Combo
            value={entity}
            onChange={(v) => update("entity", v)}
            options={[{ value: "", label: t("audit.any_thing") }, ...entities.map((e) => ({ value: e as string, label: word(`audit.entity.${e}`, e) }))]}
          />
        </div>
        <div className="min-w-0 flex-[1_1_140px] md:max-w-[180px] md:flex-[1_1_124px]">
          <Combo
            value={action}
            onChange={(v) => update("action", v)}
            options={[{ value: "", label: t("audit.any_action") }, ...actions.map((a) => ({ value: a as string, label: word(`audit.action.${a}`, a) }))]}
          />
        </div>
        <div className="min-w-0 flex-[1_1_140px] md:max-w-[160px] md:flex-[1_1_124px]">
          <Combo<Period>
            value={period}
            onChange={(v) => update("period", v)}
            options={[{ value: "" as Period, label: t("audit.any_time") }, ...(Object.keys(periods) as Period[]).map((p) => ({ value: p, label: t(`audit.period.${p}`) }))]}
          />
        </div>
        {filtered && (
          <button className="btn btn-quiet" onClick={() => setParams(new URLSearchParams(), { replace: true })}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>

      {log.error && !log.data ? (
        <ErrorNote error={log.error} retry={() => log.refetch()} />
      ) : (
        <div className="panel overflow-hidden lg:-mb-14">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th className="w-[1%]">{t("audit.col.when")}</th>
                  <th className="hidden sm:table-cell">{t("audit.col.who")}</th>
                  <th>{t("audit.col.action")}</th>
                  <th className="hidden sm:table-cell">{t("audit.col.what")}</th>
                </tr>
              </thead>
              <tbody className={`${arrive} ${log.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {/* The first time only: another filter keeps the last entries, dimmed, meanwhile. */}
                {!log.data && <SkeletonRows rows={12} cols={[{ w: 110 }, "hidden sm:table-cell", "", "hidden sm:table-cell"]} />}
                {items.map((e) => (
                  <tr key={e.id} className="cursor-default" onClick={() => setOpen(e)} tabIndex={0} onKeyDown={(k) => k.key === "Enter" && setOpen(e)}>
                    <td className="text-ink-2 max-lg:max-w-[88px] max-lg:!whitespace-normal" title={formatTime(ctx, e.at, "long")}>
                      {formatTime(ctx, e.at)}
                    </td>
                    <td className="hidden max-w-[220px] truncate sm:table-cell">{e.actor || <span className="text-ink-3">{t("audit.system")}</span>}</td>
                    <td className="max-sm:py-1.5">
                      {actionWord(word, e.action)}
                      {/* On a phone what it was done to stands under what was done: beside it the
                          names ran past the edge. */}
                      <span className="block max-w-[54vw] truncate sm:hidden">
                        <Thing entry={e} />
                      </span>
                    </td>
                    <td className="hidden max-w-[420px] truncate sm:table-cell">
                      <Thing entry={e} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {log.data && items.length === 0 && <Empty title={filtered ? t("audit.none_match") : t("audit.none")} />}
          </ListBox>
          {log.hasNextPage && (
            <div className="flex justify-center border-t border-line px-4 py-2 sm:px-5">
              <button className="btn" disabled={log.isFetchingNextPage} onClick={() => log.fetchNextPage()}>
                {log.isFetchingNextPage ? t("loading") : t("audit.older")}
              </button>
            </div>
          )}
        </div>
      )}
      {open && <Entry entry={open} onClose={() => setOpen(null)} />}
    </>
  );
}

// actionWord is "Changed" for "device.update": the second half of the action, in words.
function actionWord(word: (k: string, raw: string) => string, action: string) {
  const verb = action.split(".").pop() ?? action;
  return word(`audit.action.${verb}`, verb);
}

// Thing is the kind of thing and its name, linked to its page when it has one.
function Thing({ entry }: { entry: S["AuditEntry"] }) {
  const { t } = useT();
  const word = useWord();
  const href = entry.action.endsWith(".delete") ? undefined : entityHref(entry.entity, entry.entity_id);
  const kind = word(`audit.entity.${entry.entity}`, entry.entity);
  // A first-run step on the settings is named by the step: by the kind alone, the steps of the
  // first run were rows of "Set up, Settings" one under another.
  const step = entry.action === "settings.setup" && entry.summary ? word(`audit.setup.${entry.summary.replace(": ", ".")}`, entry.summary) : "";
  // The settings are one thing with no name of its own: the kind alone names it.
  const alone = !step && (entry.entity === "settings" || !entry.summary);
  const name = step || (alone ? kind : saidOf(t, entry.entity, entry.summary));
  // Of several at once the summary has the kind itself, with how many.
  const several = /^\d+ (devices|cables|custom fields): /.test(entry.summary);
  return (
    <span className="inline-flex items-baseline gap-1.5">
      {!alone && !several && <span className="text-ink-3">{kind}</span>}
      {href ? (
        <Link to={href} className="font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
          {name}
        </Link>
      ) : (
        <span className="font-medium">{name}</span>
      )}
      {/* A saved plan is one record for many things moved: how many, after the room's name. */}
      {entry.action === "room.layout" && entry.items != null && <span className="text-ink-3">{t("audit.moved", { n: entry.items })}</span>}
    </span>
  );
}

// Parts shown of an entry of many: a whole hall drawn at once is hundreds of racks.
const PARTS = 200;

function Entry({ entry: listed, onClose }: { entry: S["AuditEntry"]; onClose: () => void }) {
  const ctx = useT();
  const { t } = ctx;
  const word = useWord();
  const [all, setAll] = useState(false);
  // The list leaves before and after out (an entry of a large bulk edit is megabytes), so they
  // are read when the entry is opened. An entry never changes once written: its key is outside
  // "audit", which every new entry refreshes.
  const full = useQuery({
    queryKey: ["audit-entry", listed.id],
    queryFn: () => call(api.GET("/audit/{id}", { params: { path: { id: listed.id } } })),
    staleTime: Infinity,
  });
  const entry = full.data ?? listed;
  const has = { before: entry.before != null, after: entry.after != null };
  // An entry of many things is told one after another; of one, by its fields.
  const parts = useMemo(() => partsOf(entry.before, entry.after), [entry]);
  const rows = useMemo(() => (parts ? parts.flatMap((p) => p.rows) : rowsOf(entry.before, entry.after)), [parts, entry]);
  const visible = (r: Row) => all || (r.changed && !bookkeeping.has(r.k));
  const hidden = rows.some((r) => !visible(r)) || !!parts?.some((p) => p.kind !== "changed");
  const href = entry.action.endsWith(".delete") ? undefined : entityHref(entry.entity, entry.entity_id);
  const meta: [string, ReactNode][] = [
    [t("audit.col.when"), formatTime(ctx, entry.at, "long")],
    [t("audit.col.who"), entry.actor || t("audit.system")],
    [t("audit.ip"), entry.ip && <span className="mono">{entry.ip}</span>],
    [t("audit.request"), entry.request_id && <span className="mono">{entry.request_id}</span>],
  ];
  return (
    <Sheet
      title={`${actionWord(word, entry.action)}: ${saidOf(t, entry.entity, entry.summary)}`}
      subtitle={word(`audit.entity.${entry.entity}`, entry.entity)}
      onClose={onClose}
      width={600}
      footer={
        href && (
          <Link to={href} className="btn" onClick={onClose}>
            {t("audit.open")}
          </Link>
        )
      }
    >
      <dl className="grid grid-cols-[minmax(100px,auto)_1fr] gap-x-4 gap-y-2.5">
        {meta
          .filter(([, v]) => v)
          .map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{k}</dt>
              <dd className="min-w-0 break-words">{v}</dd>
            </div>
          ))}
      </dl>
      {full.error && (
        <div className="mt-5">
          <ErrorNote error={full.error} retry={() => full.refetch()} />
        </div>
      )}
      {full.data && rows.length > 0 && (
        <section className="mt-5 border-t border-line pt-4">
          <div className="mb-3 flex items-center gap-3">
            <h2 className="flex-1">{parts || (has.before && has.after) ? t("audit.changes") : has.after ? t("audit.created_with") : t("audit.deleted_with")}</h2>
            {(hidden || all) && <Toggle checked={all} onChange={setAll} label={t("audit.show_all")} />}
          </div>
          {parts ? (
            <div className="flex flex-col gap-5">
              {parts.slice(0, PARTS).map((p, n) => {
                const fields = p.rows.filter(visible);
                return (
                  <div key={n}>
                    <h3 className="flex items-baseline gap-2.5">
                      <span className="mono min-w-0 truncate">{word(`plan.obj.${p.name}`, p.name)}</span>
                      {p.kind !== "changed" && <span className={`tag ${p.kind === "gone" ? "tag-bad" : ""}`}>{t(p.kind === "new" ? "audit.part.new" : "audit.part.gone")}</span>}
                    </h3>
                    {/* A thing made or deleted is told by its name; its fields wait for the switch. */}
                    {(p.kind === "changed" || all) && fields.length > 0 && <Fields rows={fields} before={p.kind !== "new"} after={p.kind !== "gone"} />}
                  </div>
                );
              })}
              {parts.length > PARTS && <p className="text-ink-2">{t("audit.part.more", { n: parts.length - PARTS })}</p>}
            </div>
          ) : (
            <>
              <Fields rows={rows.filter(visible)} before={has.before} after={has.after} />
              {!rows.some(visible) && <p className="mt-3 text-ink-3">{t("audit.no_field_changes")}</p>}
            </>
          )}
        </section>
      )}
    </Sheet>
  );
}

// Fields is a thing's fields with their values before and after side by side.
function Fields({ rows, before, after }: { rows: Row[]; before: boolean; after: boolean }) {
  const { t } = useT();
  const nameOf = useFieldNames();
  return (
    <div className="grid grid-cols-[minmax(110px,auto)_1fr_1fr] text-[13px]">
      <div className="border-b border-line pb-1.5 text-ink-3">{t("audit.col.field")}</div>
      <div className="border-b border-line pb-1.5 text-ink-3">{before ? t("audit.before") : ""}</div>
      <div className="border-b border-line pb-1.5 text-ink-3">{after ? t("audit.after") : ""}</div>
      {rows.map((r) => (
        <div key={r.k} className="contents">
          <div className={`flex items-start gap-2 border-b border-line py-1.5 pr-3 ${r.changed ? "font-medium" : "text-ink-3"}`}>
            {before && after && <span className={`dot mt-1.5 ${r.changed && !bookkeeping.has(r.k) ? "dot-warn" : "opacity-0"}`} />}
            {/* A custom field by the name people gave it. */}
            {nameOf(r.k) ? <span className="break-words">{nameOf(r.k)}</span> : <span className="mono break-all">{r.k}</span>}
          </div>
          <div className={`border-b border-line py-1.5 pr-3 ${after && r.changed ? "text-ink-3 line-through decoration-[var(--line-2)]" : r.changed ? "" : "text-ink-3"}`}>
            {before && <Value v={r.b} />}
          </div>
          <div className={`border-b border-line py-1.5 ${r.changed ? "" : "text-ink-3"}`}>{after && <Value v={r.a} />}</div>
        </div>
      ))}
    </div>
  );
}

// Value is one field's value: text as it is, the rest as JSON, empty as a quiet word.
function Value({ v }: { v: unknown }) {
  const { t } = useT();
  if (v === null || v === undefined || v === "") return <span className="text-ink-3 no-underline">{t("audit.empty")}</span>;
  if (typeof v === "boolean") return <span>{v ? t("yes") : t("no")}</span>;
  const text = typeof v === "string" ? v : JSON.stringify(v);
  return <span className="mono break-all whitespace-pre-wrap">{text}</span>;
}
