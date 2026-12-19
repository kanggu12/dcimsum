// The history tab: what collection saw change, each run of collection, and the edits people
// made, newest first.
import { useInfiniteQuery } from "@tanstack/react-query";
import { Fragment, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { duration, factLabel, isData, rowsOf, tableChange, useCatalog, valueText, type CatalogFact } from "../../lib/facts";
import { olderThan, shownOf } from "../../lib/pages";
import { Dash, Outcome, Section, useDevice, useErrorText, useRuns } from "./parts";

const PAGE = 50;

export function HistoryTab() {
  const { operator } = useDevice();
  return (
    <div className="panel">
      <Changes />
      <Runs />
      {operator && <Edits />}
    </div>
  );
}

// Changes are the facts that changed between runs. A run that saw facts for the first time (the
// first collection, a new disk) is one line, not a hundred.
function Changes() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const catalog = useCatalog();
  const runs = useRuns(d.id);
  const q = useInfiniteQuery({
    queryKey: ["device", d.id, "changes"],
    // One more than a page shows, to know whether there is an older page (lib/pages.ts).
    queryFn: ({ pageParam }) => call(api.GET("/devices/{id}/changes", { params: { path: { id: d.id }, query: { before: pageParam, limit: PAGE + 1 } } })),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, PAGE),
  });
  const [open, setOpen] = useState<Set<number>>(new Set());
  const facts = new Map((catalog.data ?? []).map((c) => [c.key, c]));
  const items = q.data?.pages.flatMap((p) => shownOf(p.items, PAGE)) ?? [];
  // Consecutive changes of one run are one group.
  const groups: { run: number; at: string; items: S["FactChange"][] }[] = [];
  for (const c of items) {
    const g = groups[groups.length - 1];
    if (g && g.run === c.run_id) g.items.push(c);
    else groups.push({ run: c.run_id, at: c.at, items: [c] });
  }
  const source = (run: number) => runs.data?.items.find((r) => r.id === run)?.source;
  // The changes fade in where the skeleton's rows stood, the first time they come.
  const arrive = useArrive(!!q.data);
  return (
    <Section title={t("detail.history.changes")}>
      {q.error && !q.data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : q.data && items.length === 0 ? (
        <p className="text-ink-2">{t("detail.history.no_changes")}</p>
      ) : (
        <div className="-mx-2.5 overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th className="w-[150px]">{t("detail.history.when")}</th>
                <th>{t("detail.history.what")}</th>
                <th>{t("detail.history.was")}</th>
                <th>{t("detail.history.now")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!q.data && <SkeletonRows rows={3} cols={[{ w: 120 }, "", "", ""]} />}
              {groups.map((g) => {
                const first = g.items.filter((c) => c.old_value === null || c.old_value === undefined);
                const changed = g.items.filter((c) => !(c.old_value === null || c.old_value === undefined));
                const src = source(g.run);
                const rows: ReactNode[] = changed.map((c) => <ChangeRow key={c.id} c={c} fact={facts.get(c.key)} />);
                if (first.length > 0) {
                  const shown = open.has(g.run);
                  rows.push(
                    <tr key={`first-${g.run}`}>
                      <td colSpan={4}>
                        <span className="text-ink-2">{t("detail.history.first", { n: first.length })}</span>
                        <button
                          className="btn btn-quiet btn-sm ml-2"
                          onClick={() =>
                            setOpen((s) => {
                              const n = new Set(s);
                              if (n.has(g.run)) n.delete(g.run);
                              else n.add(g.run);
                              return n;
                            })
                          }
                          aria-expanded={shown}
                        >
                          {shown ? t("detail.history.hide") : t("detail.history.show")}
                        </button>
                      </td>
                    </tr>,
                  );
                  if (shown) for (const c of first) rows.push(<ChangeRow key={c.id} c={c} fact={facts.get(c.key)} />);
                }
                return (
                  <Fragment key={`${g.run}-${g.items[0]?.id}`}>
                    <tr>
                      <td colSpan={4} className="!h-8 bg-panel-2 text-ink-2">
                        <span className="tabular-nums">{formatTime(ctx, g.at, "long")}</span>
                        {src && <span className="ml-3 text-ink-3">{t(src === "ssh" ? "collect.source.ssh" : "collect.source.bmc")}</span>}
                      </td>
                    </tr>
                    {rows}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {q.hasNextPage && (
        <button className="btn btn-sm mt-3" disabled={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
          {t("detail.history.older")}
        </button>
      )}
    </Section>
  );
}

function ChangeRow({ c, fact }: { c: S["FactChange"]; fact?: CatalogFact }) {
  const { t, locale } = useT();
  const text = (v: unknown) => (fact ? valueText(v, fact.type, fact.unit, locale, t) : v === null || v === undefined ? "" : JSON.stringify(v));
  let was: ReactNode;
  let now: ReactNode;
  if (fact?.type === "table") {
    // A table is told as rows added, removed and changed, by its identity column.
    const ch = tableChange(fact, c.old_value, c.new_value);
    const parts = [
      ch.added.length ? t("detail.history.added", { n: ch.added.length }) : "",
      ch.removed.length ? t("detail.history.removed", { n: ch.removed.length }) : "",
      ch.changed.length ? t("detail.history.changed", { n: ch.changed.length }) : "",
    ].filter(Boolean);
    was = c.old_value === null ? <Dash /> : <span className="text-ink-3">{t("detail.rows", { n: rowsOf(c.old_value).length })}</span>;
    now =
      c.new_value === null ? (
        <span className="text-ink-3">{t("detail.history.gone")}</span>
      ) : (
        <span title={[...ch.added, ...ch.removed, ...ch.changed].join(", ")}>{parts.join(", ") || t("detail.rows", { n: rowsOf(c.new_value).length })}</span>
      );
  } else {
    const mono = (v: unknown) => (isData(v) ? "mono" : "");
    was = c.old_value === null ? <Dash /> : <span className={`text-ink-3 line-through decoration-[var(--ink-3)] ${mono(c.old_value)}`}>{text(c.old_value)}</span>;
    now = c.new_value === null ? <span className="text-ink-3">{t("detail.history.gone")}</span> : <span className={mono(c.new_value)}>{text(c.new_value)}</span>;
  }
  return (
    <tr>
      <td />
      <td>{factLabel(t, c.key)}</td>
      <td className="max-w-[360px] truncate">{was}</td>
      <td className="max-w-[360px] truncate">{now}</td>
    </tr>
  );
}

// Runs are the tries of collection, with how each went and why one failed.
function Runs() {
  const ctx = useT();
  const { t, locale } = ctx;
  const { device: d } = useDevice();
  const errorText = useErrorText();
  const runs = useRuns(d.id);
  const items = runs.data?.items ?? [];
  // The runs fade in where the skeleton's rows stood, the first time they come.
  const arrive = useArrive(!!runs.data);
  return (
    <Section title={t("detail.history.runs")} extra={items.length >= 100 ? t("detail.history.runs_newest") : undefined}>
      {runs.error && !runs.data ? (
        <ErrorNote error={runs.error} retry={() => runs.refetch()} />
      ) : runs.data && items.length === 0 ? (
        <p className="text-ink-2">{t("detail.history.no_runs")}</p>
      ) : (
        <div className="-mx-2.5 overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th className="w-[150px]">{t("detail.history.when")}</th>
                <th>{t("detail.history.way")}</th>
                <th>{t("detail.history.result")}</th>
                <th className="num">{t("detail.history.took")}</th>
                <th className="hidden md:table-cell">{t("detail.history.root")}</th>
                <th>{t("detail.history.error")}</th>
                <th className="hidden sm:table-cell">{t("detail.history.job")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!runs.data && <SkeletonRows rows={3} cols={[{ w: 120 }, "", "", "num", "hidden md:table-cell", "", "hidden sm:table-cell"]} />}
              {items.map((r) => (
                <tr key={r.id}>
                  <td className="tabular-nums">{formatTime(ctx, r.started_at, "long")}</td>
                  <td>{r.source === "ssh" ? "SSH" : r.source === "redfish" ? "Redfish" : "IPMI"}</td>
                  <td>
                    <Outcome outcome={r.outcome} cls={r.error_class} />
                  </td>
                  <td className="num tabular-nums">{r.duration_ms != null ? duration(locale, r.duration_ms / 1000) : ""}</td>
                  <td className="hidden text-ink-2 md:table-cell">{r.source === "ssh" ? (r.sudo_used ? t("yes") : t("no")) : ""}</td>
                  <td className="max-w-[420px] truncate" title={r.error_detail || undefined}>
                    {r.error_class && (
                      <span className={r.error_class === "reach_unconfirmed" ? "text-warn" : r.outcome === "failed" ? "text-bad" : "text-ink-2"}>{errorText(r.error_class)}</span>
                    )}
                    {r.error_detail && r.error_class !== "reach_unconfirmed" && <span className="mono ml-2 text-[12px] text-ink-3">{r.error_detail}</span>}
                  </td>
                  <td className="hidden sm:table-cell">
                    {r.job_id && (
                      <Link to={`/jobs/${r.job_id}`} className="mono hover:underline">
                        #{r.job_id}
                      </Link>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  );
}

// The fields of a device an edit is told by, with the words of the device form. Fields that are
// not the device's own (names of what it points at, counts) are left out of the comparison.
const fieldWords: Record<string, string> = {
  name: "device.name",
  kind: "device.kind",
  status: "device.status",
  role_id: "device.role",
  rack_id: "device.rack",
  position_u: "device.position",
  height_u: "device.height",
  face: "device.face",
  full_depth: "device.full_depth",
  bays: "device.bays",
  bay: "device.bay",
  pdu_volts: "device.pdu_volts",
  pdu_amps: "device.pdu_amps",
  pdu_phases: "device.pdu_phases",
  pdu_outlets: "device.pdu_outlets",
  host_ip: "device.host_ip",
  ssh_port: "device.ssh_port",
  access_path_id: "device.access_path",
  bmc_address: "device.bmc_address",
  bmc_protocol: "device.bmc_protocol",
  bmc_tls: "device.bmc_tls",
  bmc_access_path_id: "device.access_path",
  recorded_hostname: "device.hostname",
  recorded_manufacturer: "device.manufacturer",
  recorded_model: "device.model",
  recorded_serial: "device.serial",
  asset_tag: "device.asset_tag",
  description: "device.description",
  tags: "device.tags",
  collect_enabled: "device.collect_enabled",
  collect_interval_min: "device.interval",
};
// An id is shown by the name that comes with it.
const nameOf: Record<string, string> = { role_id: "role_name", rack_id: "rack_name", access_path_id: "access_path_name" };

type Obj = Record<string, unknown>;
// diff is what an edit changed: each field with its value before and after.
export function diff(before: unknown, after: unknown): { field: string; was: unknown; now: unknown }[] {
  const b = (before && typeof before === "object" ? before : {}) as Obj;
  const a = (after && typeof after === "object" ? after : {}) as Obj;
  const out: { field: string; was: unknown; now: unknown }[] = [];
  for (const f of Object.keys(fieldWords)) {
    if (JSON.stringify(b[f] ?? null) === JSON.stringify(a[f] ?? null)) continue;
    const n = nameOf[f];
    out.push({ field: f, was: n ? b[n] || b[f] : b[f], now: n ? a[n] || a[f] : a[f] });
  }
  return out;
}

// Edits are the audit log entries of this device.
function Edits() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const q = useInfiniteQuery({
    queryKey: ["device", d.id, "audit"],
    queryFn: ({ pageParam }) => call(api.GET("/audit", { params: { query: { entity: "device", entity_id: d.id, before: pageParam, limit: PAGE + 1 } } })),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, PAGE),
  });
  const items = q.data?.pages.flatMap((p) => shownOf(p.items, PAGE)) ?? [];
  // The edits fade in where the skeleton's rows stood, the first time they come.
  const arrive = useArrive(!!q.data);
  const show = (v: unknown): string => {
    if (v === null || v === undefined || v === "") return "";
    if (typeof v === "boolean") return v ? t("yes") : t("no");
    if (Array.isArray(v)) return v.join(", ");
    return String(v);
  };
  return (
    <Section title={t("detail.history.edits")}>
      {q.error && !q.data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : q.data && items.length === 0 ? (
        <p className="text-ink-2">{t("detail.history.no_edits")}</p>
      ) : (
        <div className="-mx-2.5 overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                <th className="w-[150px]">{t("detail.history.when")}</th>
                <th>{t("detail.history.who")}</th>
                <th>{t("detail.history.did")}</th>
                <th>{t("detail.history.fields")}</th>
              </tr>
            </thead>
            <tbody className={arrive}>
              {!q.data && <SkeletonRows rows={3} cols={[{ w: 120 }, "", "", ""]} />}
              {items.map((e) => {
                const verb = e.action.split(".").pop() ?? e.action;
                // A change of many devices that changed this one alone keeps it in a list of one.
                const one = (v: unknown) => (Array.isArray(v) && v.length === 1 ? v[0] : v);
                const listed = ["update", "bulk", "move", "drift_accept", "reach_confirm"].includes(verb);
                const changes = listed ? diff(one(e.before), one(e.after)) : [];
                const k = `detail.audit.${verb}`;
                return (
                  <tr key={e.id}>
                    <td className="align-top !h-auto py-2 tabular-nums">{formatTime(ctx, e.at, "long")}</td>
                    <td className="align-top !h-auto py-2">{e.actor}</td>
                    <td className="align-top !h-auto py-2">{t(k) === k ? verb : t(k)}</td>
                    <td className="!h-auto py-2 !whitespace-normal">
                      {changes.length === 0 ? (
                        <span className="text-ink-3">{e.action.endsWith(".update") ? t("detail.history.nothing") : ""}</span>
                      ) : (
                        <ul className="flex min-w-[240px] flex-col gap-0.5">
                          {changes.map((c) => (
                            <li key={c.field}>
                              <span className="text-ink-2">{t(fieldWords[c.field] ?? c.field)}</span>{" "}
                              {show(c.was) && <span className="mr-1.5 text-ink-3 line-through">{show(c.was)}</span>}
                              <span>{show(c.now) || <Dash />}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {q.hasNextPage && (
        <button className="btn btn-sm mt-3" disabled={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
          {t("detail.history.older")}
        </button>
      )}
    </Section>
  );
}
