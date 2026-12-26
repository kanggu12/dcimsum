// What a run of a followed NetBox did, or the next one would do: how many of each kind, and then every
// thing that is not simply as it was, those that want a look first.
import { useQuery } from "@tanstack/react-query";
import { ArrowRight } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { useBy } from "../../components/By";
import { ApiError, api, call, type S } from "../../api/client";
import { useFieldNames } from "../../components/Custom";
import { ErrorNote, ServerWords, entityHref } from "../../components/Bits";
import { Combo, Field } from "../../components/Fields";
import { Sheet } from "../../components/Layer";
import { Sk, SkText } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { Since } from "../device/parts";
import { Problems, useNetBoxHas, useNetboxKey, useNoteText } from "./Problems";
import { useNetBoxWhy } from "./words";

// The kinds of things in the order a run goes through them.
const kinds = ["site", "room", "role", "rack", "device", "cable", "prefix", "reservation"];

// FIRST is how many lines of each list stand there at first, and MORE how many a press adds.
const FIRST = 10;
const MORE = 100;

export function RunReport({ report: r, preview }: { report: S["NetBoxReport"]; preview?: boolean }) {
  const { t } = useT();
  const has = useNetBoxHas();
  const netboxKey = useNetboxKey();
  const noteText = useNoteText();
  const rows = kinds.filter((k) => r.counts[k]).map((k) => [k, r.counts[k]!] as const);
  return (
    // Several short tables: a head that stuck would lie over the end of its own rows.
    <div className="flex flex-col gap-6 [&_th]:static">
      <div className="flex flex-col gap-4">
        <p className="text-ink-2">{has(r.netbox_version, r.read)}</p>
        {rows.length > 0 && (
          <table className="table">
            <thead>
              <tr>
                <th />
                <th className="num">{t("transfer.count.created")}</th>
                <th className="num">{t("transfer.count.updated")}</th>
                <th className="num">{t("transfer.count.unchanged")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(([k, c]) => (
                <tr key={k}>
                  <td>{t(`transfer.entity.${k}`)}</td>
                  <td className="num tabular-nums">{c.created || ""}</td>
                  <td className="num tabular-nums">{c.updated || ""}</td>
                  <td className="num text-ink-3 tabular-nums">{c.untouched || ""}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      <Part title={t("netbox.report.problems")} total={r.problems_total} items={r.problems}>
        {(items) => <Problems problems={items} />}
      </Part>
      <Part title={t("netbox.report.kept")} lead={t("netbox.report.kept.lead")} total={r.kept_total} items={r.kept}>
        {(items) => (
          <Table heads={[t("netbox.col.item"), "dcimsum", "NetBox"]}>
            {items.map((d, i) => (
              <tr key={i}>
                <td>
                  <Thing entity={d.entity} id={d.id} name={d.key} />
                  <FieldName field={d.field} />
                </td>
                <td>
                  <Value field={d.field} v={d.here} />
                </td>
                <td>
                  <Value field={d.field} v={d.there} />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Part>
      <Part title={t("netbox.report.gone")} lead={t("netbox.report.gone.lead")} total={r.gone_total} items={r.gone}>
        {(items) => (
          <Table heads={[t("netbox.col.item"), t("netbox.col.since")]}>
            {items.map((d, i) => (
              <tr key={i}>
                <td>
                  <Thing entity={d.entity} id={d.id ?? 0} name={d.key} />
                </td>
                <td className="text-ink-2">
                  <Since at={d.since} />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Part>
      <Part title={t("netbox.report.removed")} lead={t("netbox.report.removed.lead")} total={r.removed_total} items={r.removed}>
        {(items) => (
          <Table heads={[t("netbox.col.item")]}>
            {items.map((d, i) => (
              <tr key={i}>
                <td>
                  <Thing entity={d.entity} id={0} name={d.key} />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Part>
      <Part title={t("netbox.report.changes")} total={r.changes_total} items={r.changes}>
        {(items) => (
          <Table heads={[t("netbox.col.item"), t("netbox.col.change")]}>
            {items.map((c, i) => (
              <tr key={i}>
                <td>
                  {/* What a run that stored nothing would have added is nowhere to go to. */}
                  <Thing entity={c.entity} id={preview || r.applied ? c.id : 0} name={c.key} />
                </td>
                <td>
                  {c.did === "created" ? (
                    t("transfer.count.created")
                  ) : (
                    <ul className="flex flex-col gap-1">
                      {(c.fields ?? []).map((f) => (
                        <li key={f.field}>
                          <FieldName field={f.field} />
                          <span className="flex flex-wrap items-center gap-x-1.5">
                            <span className="text-ink-3">
                              <Value field={f.field} v={f.from} />
                            </span>
                            <ArrowRight size={12} className="flex-none text-ink-3" />
                            <Value field={f.field} v={f.to} />
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Part>
      <Part title={t("netbox.report.notes")} total={r.notes_total} items={r.notes}>
        {(items) => (
          <Table heads={[t("netbox.col.item"), t("netbox.col.change")]}>
            {items.map((n, i) => (
              <tr key={i}>
                <td>{netboxKey(n.key)}</td>
                <td className="text-ink-2">{noteText(n)}</td>
              </tr>
            ))}
          </Table>
        )}
      </Part>
    </div>
  );
}

// Part is one list of a report: the first lines of it, more of them on a press, and how many there are
// in all when the report does not name every one.
function Part<T>({ title, lead, total, items, children }: { title: string; lead?: string; total: number; items: T[]; children: (items: T[]) => ReactNode }) {
  const { t } = useT();
  const [shown, setShown] = useState(FIRST);
  if (total === 0) return null;
  const left = items.length - shown;
  return (
    <section>
      <h3 className="flex items-baseline gap-2 font-semibold">
        {title}
        <span className="font-normal text-ink-3 tabular-nums">{total}</span>
      </h3>
      {lead && <p className="mt-0.5 text-ink-2">{lead}</p>}
      <div className="mt-2">{children(items.slice(0, shown))}</div>
      {left > 0 ? (
        <button className="btn btn-sm mt-3" onClick={() => setShown((n) => n + MORE)}>
          {t("netbox.report.more", { n: Math.min(left, MORE) })}
        </button>
      ) : (
        total > items.length && <p className="mt-3 text-ink-3">{t("netbox.report.not_listed", { n: total - items.length })}</p>
      )}
    </section>
  );
}

// Table has columns of one width, so a long value wraps instead of widening it past the sheet.
function Table({ heads, children }: { heads: string[]; children: ReactNode }) {
  return (
    <table className="table table-fixed">
      <thead>
        <tr>
          {heads.map((h, i) => (
            <th key={h} className={i === 0 && heads.length > 1 ? "w-[40%]" : ""}>
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody className="[&_td]:py-1.5 [&_td]:align-top [&_td]:break-words [&_td]:whitespace-normal">{children}</tbody>
    </table>
  );
}

// Thing is a thing by its name, with the way to it, and its kind under it.
function Thing({ entity, id, name }: { entity: string; id: number; name: string }) {
  const { t } = useT();
  const to = entityHref(entity, id);
  return (
    <>
      <div>
        {to ? (
          <Link to={to} className="hover:underline">
            {name}
          </Link>
        ) : (
          name
        )}
      </div>
      <div className="text-xs text-ink-3">{t(`audit.entity.${entity}`)}</div>
    </>
  );
}

// FieldName is a field in the page's words: those of an import, or one of its own.
function FieldName({ field }: { field: string }) {
  const { t } = useT();
  const custom = useFieldNames()(field);
  if (custom) return <div className="text-xs text-ink-3">{custom}</div>;
  const own = t(`netbox.field.${field}`);
  const shared = t(`transfer.field.${field}`);
  return <div className="text-xs text-ink-3">{own !== `netbox.field.${field}` ? own : shared !== `transfer.field.${field}` ? shared : field}</div>;
}

// Value is a field's value: a status in the page's words, anything else as it is.
function Value({ field, v }: { field: string; v: string }) {
  const { t } = useT();
  if (v === "") return <span className="text-ink-3">{t("netbox.report.empty")}</span>;
  if (field === "full_depth") return t(v === "true" ? "netbox.yes" : "netbox.no");
  if (field === "status") {
    const word = t(`status.${v}`);
    if (word !== `status.${v}`) return word;
  }
  return <span className="break-words">{v}</span>;
}

// RunSheet is what the runs of a NetBox did: the one asked for, or the last.
export function RunSheet({ box, run: asked = 0, onClose }: { box: S["NetBox"]; run?: number; onClose: () => void }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  const why = useNetBoxWhy();
  const runs = useQuery({ queryKey: ["netbox-runs", box.id], queryFn: () => call(api.GET("/netboxes/{id}/runs", { params: { path: { id: box.id }, query: { limit: 200 } } })) });
  const [picked, setPicked] = useState(asked);
  const items = runs.data?.items ?? (box.last_run ? [box.last_run] : []);
  const run = items.find((r) => r.id === picked) ?? items[0];
  // A run that has ended does not change.
  const report = useQuery({ queryKey: ["netbox-run", run?.id ?? 0], queryFn: () => call(api.GET("/netbox-runs/{id}", { params: { path: { id: run!.id } } })), enabled: !!run, staleTime: Infinity });
  return (
    <Sheet title={t("netbox.report.of", { name: box.name })} onClose={onClose} width={640}>
      {run && (
        <div className="mb-5 flex flex-col gap-4">
          <Field label={t("netbox.report.runs")}>
            {(id) => (
              <Combo
                id={id}
                value={run.id}
                onChange={setPicked}
                options={items.map((r) => {
                  const at = `${formatTime(ctx, r.started_at)}, ${by(r.actor) || t("netbox.report.by_schedule")}`;
                  return { value: r.id, label: at, text: at, hint: r.outcome === "failed" || r.outcome === "refused" ? <span className="text-bad">{t("job.state.failed")}</span> : String(r.created + r.updated || "") };
                })}
              />
            )}
          </Field>
          {(run.outcome === "failed" || run.outcome === "refused") && (
            <div className="flex items-start gap-2.5">
              <span className="dot dot-bad mt-1.5" />
              <div className="min-w-0">
                <p>{run.outcome === "failed" ? why(run.error) : t("netbox.report.refused")}</p>
                {run.outcome === "failed" && run.detail && <ServerWords text={run.detail} />}
              </div>
            </div>
          )}
        </div>
      )}
      {report.error ? <ErrorNote error={report.error} retry={() => report.refetch()} /> : !report.data ? <ReportSkeleton /> : report.data.report && <RunReport key={report.data.id} report={report.data.report} />}
    </Sheet>
  );
}

// PreviewSheet reads a NetBox and says what the next run would do.
export function PreviewSheet({ box, onClose }: { box: S["NetBox"]; onClose: () => void }) {
  const { t } = useT();
  const preview = useQuery({
    queryKey: ["netbox-preview", box.id],
    queryFn: () => call(api.POST("/netboxes/{id}/preview", { params: { path: { id: box.id } } })),
    // Asked afresh each time the sheet is opened, and never behind one's back: it reads a whole NetBox.
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  });
  return (
    <Sheet title={t("netbox.preview.of", { name: box.name })} subtitle={t("netbox.preview.lead")} onClose={onClose} width={640}>
      {preview.error ? (
        <PreviewError error={preview.error} retry={() => preview.refetch()} />
      ) : !preview.data || preview.isFetching ? (
        <>
          <p className="mb-5 text-ink-2">{t("transfer.netbox.reading")}</p>
          <ReportSkeleton />
        </>
      ) : (
        <Previewed report={preview.data} partly={box.partly} />
      )}
    </Sheet>
  );
}

// Previewed is a report of what would be done, under what stops it when something does.
export function Previewed({ report, partly }: { report: S["NetBoxReport"]; partly: boolean }) {
  const { t } = useT();
  return (
    <>
      {!partly && report.problems_total > 0 && (
        <p className="mb-5 flex items-start gap-2.5">
          <span className="dot dot-bad mt-1.5" />
          {t("netbox.report.would_refuse")}
        </p>
      )}
      <RunReport report={report} preview />
    </>
  );
}

// PreviewError says why a NetBox could not be read: the page's words for the address or the token, and
// under them the server's, which name what NetBox answered.
function PreviewError({ error, retry }: { error: unknown; retry: () => void }) {
  const { t } = useT();
  const field = error instanceof ApiError ? (error.problem.fields ?? []).find((f) => f.field === "url" || f.field === "token") : undefined;
  if (!field) return <ErrorNote error={error} retry={retry} />;
  return (
    <div className="flex items-start gap-2.5">
      <span className="dot dot-bad mt-1.5" />
      <div className="min-w-0">
        <p>{t(`transfer.netbox.error.${field.field}`)}</p>
        <ServerWords text={field.message} />
        <button className="btn btn-sm mt-3" onClick={retry}>
          {t("action.retry")}
        </button>
      </div>
    </div>
  );
}

function ReportSkeleton() {
  return (
    <div className="flex flex-col gap-4" aria-busy="true">
      <SkText w={320} />
      <Sk h={28 * 6} />
    </div>
  );
}
