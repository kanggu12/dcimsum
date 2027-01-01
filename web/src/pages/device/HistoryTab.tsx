// The history tab: what collection saw change, each run of collection, and the edits people
// made, newest first.
import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { ArrowRight } from "lucide-react";
import { Fragment, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ask } from "../../api/ask";
import { By } from "../../components/By";
import { api, call, type S } from "../../api/client";
import { useFieldOf } from "../../components/Custom";
import { ErrorNote, Moment } from "../../components/Bits";
import { Combo } from "../../components/Fields";
import { FaultText } from "../../components/Health";
import { ListBox } from "../../components/ListBox";
import { MoreRow } from "../../components/Pager";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { Older, useMoveWords, useSpareMoves } from "../../components/SpareMoves";
import { Tickets } from "../../components/Tickets";
import { formatTime, useT } from "../../i18n";
import { sayValue } from "../../lib/custom";
import { cellText, columnLabel, duration, factLabel, groupLabel, isData, rowsOf, tableChange, tableColumns, useCatalog, valueText, type CatalogFact } from "../../lib/facts";
import { issuePath } from "../../lib/health";
import { mainCause } from "../../lib/rca";
import { partName } from "../../lib/rma";
import { CauseKind } from "../rca/bits";
import { Track } from "../rma/Track";
import { olderThan, shownOf } from "../../lib/pages";
import { sourceNames, wayOf, ways, type Way } from "../../lib/ways";
import { Dash, Outcome, Section, useDevice, useErrorText } from "./parts";

const PAGE = 50;

export function HistoryTab() {
  const { operator } = useDevice();
  return (
    <div className="panel">
      <Issues />
      <Changes />
      <Runs />
      <Parts />
      <Returns />
      <Analyses />
      {operator && <Edits />}
    </div>
  );
}

// Issues are what was wrong with the device and is over, the last to end first, each with how long it
// went on and the way to where it is seen, for one of a reading its graph at that time. Nothing is said
// of a device that never had any: what is wrong now stands on its first tab.
function Issues() {
  const ctx = useT();
  const { t, locale } = ctx;
  const { device: d } = useDevice();
  const [all, setAll] = useState(false);
  const FEW = 10;
  const q = useQuery({
    queryKey: ["issues", "device", d.id, "closed", all],
    queryFn: () => call(api.GET("/issues", { params: { query: { device: d.id, state: "closed", limit: all ? 500 : FEW } } })),
    placeholderData: keepPreviousData,
  });
  const items = q.data?.items ?? [];
  if (!items.length) return null;
  return (
    <Section title={t("detail.history.issues")}>
      <ListBox of="" className="-mx-2.5">
        <table className="table">
          <thead>
            <tr>
              <th className="sm:w-[150px]">{t("issues.col.since")}</th>
              <th className="hidden w-[150px] sm:table-cell">{t("issues.col.ended")}</th>
              <th className="hidden w-[120px] sm:table-cell">{t("detail.history.lasted")}</th>
              <th>{t("issues.col.what")}</th>
            </tr>
          </thead>
          <tbody>
            {items.map((i) => (
              <tr key={i.id}>
                <td className="text-ink-2 tabular-nums max-sm:py-1.5 max-sm:!whitespace-normal"><Moment at={i.opened_at} /></td>
                <td className="hidden text-ink-2 tabular-nums sm:table-cell">{formatTime(ctx, i.closed_at)}</td>
                <td className="hidden text-ink-2 sm:table-cell">{duration(locale, Math.max(60, (Date.parse(i.closed_at!) - Date.parse(i.opened_at)) / 1000))}</td>
                <td className="!whitespace-normal">
                  <Link to={issuePath(d.id, i, d)} className="inline-flex flex-wrap items-center gap-x-2.5 hover:underline">
                    <FaultText fault={i} />
                  </Link>
                  <Tickets list={i.tickets} className="ml-3" />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </ListBox>
      {!all && (q.data?.total ?? 0) > items.length && (
        <MoreRow className="more-row-section" onClick={() => setAll(true)}>
          {t("detail.history.older")}
        </MoreRow>
      )}
    </Section>
  );
}

// Changes are the facts that changed between runs. A run that saw facts for the first time (the
// first collection, a new disk) is one line, not a hundred.
function Changes() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const catalog = useCatalog();
  // One fact's changes over time, by the address: a value on another tab leads to its own.
  const [params, setParams] = useSearchParams();
  const only = params.get("fact") ?? "";
  const q = useInfiniteQuery({
    queryKey: ["device", d.id, "changes", only],
    // One more than a page shows, to know whether there is an older page (lib/pages.ts).
    queryFn: ({ pageParam }) => call(api.GET("/devices/{id}/changes", { params: { path: { id: d.id }, query: { key: only || undefined, before: pageParam, limit: PAGE + 1 } } })),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, PAGE),
    placeholderData: keepPreviousData,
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
  // Which way a run went is the way its facts are read by. It was looked up in the newest hundred
  // runs, and changes older than a few hours had none.
  const source = (items: S["FactChange"][]) => facts.get(items[0]?.key ?? "")?.source;
  // The changes fade in where the skeleton's rows stood, the first time they come.
  const arrive = useArrive(!!q.data);
  return (
    <Section title={t("detail.history.changes")}>
      {(items.length > 0 || only) && catalog.data && (
        <div data-filters className="mb-3 sm:w-[300px]">
          <Combo
            value={only}
            onChange={(v) => {
              const n = new URLSearchParams(params);
              if (v) n.set("fact", v);
              else n.delete("fact");
              setParams(n, { replace: true, preventScrollReset: true });
            }}
            options={[
              { value: "", label: t("changes.any_fact") },
              // Only what has a history: a reading that moves on every run keeps none.
              ...catalog.data.filter((c) => !c.volatile).map((c) => ({ value: c.key, label: factLabel(t, c.key), text: `${factLabel(t, c.key)} ${c.key}`, hint: groupLabel(t, c.group) })),
            ]}
          />
        </div>
      )}
      {q.error && !q.data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : q.data && items.length === 0 ? (
        <p className="text-ink-2">{t("detail.history.no_changes")}</p>
      ) : (
        <ListBox of="" className="-mx-2.5">
          <table className="table">
            <thead className="max-sm:hidden">
              <tr>
                <th className="sm:w-[150px]">{t("detail.history.when")}</th>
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
                const src = source(g.items);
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
                      <td className="!h-8 w-[156px] bg-panel-2 text-ink-2 tabular-nums">{formatTime(ctx, g.at, "long")}</td>
                      <td colSpan={3} className="!h-8 bg-panel-2 text-ink-3">
                        {src && t(`collect.source.${wayOf(src)}`)}
                      </td>
                    </tr>
                    {rows}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </ListBox>
      )}
      {q.hasNextPage && (
        <MoreRow className="more-row-section" busy={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
          {t("detail.history.older")}
        </MoreRow>
      )}
    </Section>
  );
}

function ChangeRow({ c, fact }: { c: S["FactChange"]; fact?: CatalogFact }) {
  const { t, locale } = useT();
  const [open, setOpen] = useState(false);
  const text = (v: unknown) => (fact ? valueText(v, fact.type, fact.unit, locale, t, fact.key) : v === null || v === undefined ? "" : JSON.stringify(v));
  let was: ReactNode;
  let now: ReactNode;
  let detail: ReactNode = null;
  if (fact?.type === "table") {
    // A table is told as rows added, removed and changed, by its identity column; which rows, and
    // what of them, under it.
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
        <>
          {parts.join(", ") || t("detail.rows", { n: rowsOf(c.new_value).length })}
          {c.old_value !== null && parts.length > 0 && (
            <button className="btn btn-quiet btn-sm ml-2" aria-expanded={open} onClick={() => setOpen(!open)}>
              {t(open ? "detail.history.hide" : "detail.history.show")}
            </button>
          )}
        </>
      );
    if (open) detail = <TableDiff fact={fact} c={c} ch={ch} />;
  } else {
    const mono = (v: unknown) => (isData(v) ? "mono" : "");
    was = c.old_value === null ? <Dash /> : <span className={`text-ink-3 line-through decoration-[var(--ink-3)] ${mono(c.old_value)}`}>{text(c.old_value)}</span>;
    now = c.new_value === null ? <span className="text-ink-3">{t("detail.history.gone")}</span> : <span className={mono(c.new_value)}>{text(c.new_value)}</span>;
  }
  return (
    <>
      {/* On a phone the two values stand under the name: in columns the new one was out of sight. */}
      <tr className="sm:hidden">
        <td colSpan={4} className="!h-auto !whitespace-normal py-2">
          <span className="block">{factLabel(t, c.key)}</span>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 [overflow-wrap:anywhere]">
            {was}
            <ArrowRight size={12} className="flex-none text-ink-3" aria-hidden="true" />
            {now}
          </span>
        </td>
      </tr>
      <tr className="max-sm:hidden">
        <td />
        <td>{factLabel(t, c.key)}</td>
        <td className="max-w-[360px] truncate">{was}</td>
        <td className="max-w-[360px] truncate">{now}</td>
      </tr>
      {detail && (
        <tr>
          <td className="max-sm:hidden" />
          <td colSpan={3} className="!h-auto !whitespace-normal pt-1 pb-3">
            {detail}
          </td>
        </tr>
      )}
    </>
  );
}

// TableDiff is what changed in a table: the rows that came and went by name, and each changed one
// with the cells that did.
function TableDiff({ fact, c, ch }: { fact: CatalogFact; c: S["FactChange"]; ch: ReturnType<typeof tableChange> }) {
  const { t, locale } = useT();
  const id = fact.identity || "";
  const { columns, rowUnit } = tableColumns(fact);
  const row = (v: unknown, k: string) => rowsOf(v).find((r, i) => (id && r[id] !== undefined ? String(r[id]) : String(i)) === k);
  const names = (list: string[], word: string) =>
    list.length > 0 && (
      <li className="grid gap-x-4 sm:grid-cols-[120px_minmax(0,1fr)]">
        <span className="text-ink-3">{t(word, { n: list.length })}</span>
        <span className="mono break-words">{list.join(", ")}</span>
      </li>
    );
  return (
    <ul className="flex flex-col gap-1">
      {names(ch.added, "detail.history.added")}
      {names(ch.removed, "detail.history.removed")}
      {ch.changed.map((k) => {
        const a = row(c.old_value, k) ?? {};
        const b = row(c.new_value, k) ?? {};
        const cells = columns.filter((x) => !x.volatile && JSON.stringify(a[x.key] ?? null) !== JSON.stringify(b[x.key] ?? null));
        return (
          <li key={k} className="grid gap-x-4 sm:grid-cols-[120px_minmax(0,1fr)]">
            <span className="mono truncate" title={k}>
              {k}
            </span>
            <span className="flex flex-col">
              {cells.map((x) => (
                <span key={x.key} className="break-words">
                  <span className="text-ink-3">{columnLabel(t, x.key)}</span> <span className="text-ink-3 line-through">{cellText(a, x, rowUnit, locale, t) || "-"}</span>{" "}
                  <span>{cellText(b, x, rowUnit, locale, t) || "-"}</span>
                </span>
              ))}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

// Runs are the tries of collection, with how each went and why one failed. The BMC and the short
// SSH reads run every few minutes: the ones a person looks for are found by way, by what was read
// and by how it went.
function Runs() {
  const ctx = useT();
  const { t, locale } = ctx;
  const { device: d } = useDevice();
  const errorText = useErrorText();
  const [by, setBy] = useState<{ source: "" | Way; scope: "" | "full" | "status"; outcome: "" | "ok" | "partial" | "failed" }>({ source: "", scope: "", outcome: "" });
  const runs = useInfiniteQuery({
    queryKey: ["device", d.id, "run-list", by],
    queryFn: ({ pageParam }) =>
      call(
        api.GET("/devices/{id}/runs", {
          params: { path: { id: d.id }, query: { source: by.source || undefined, scope: by.scope || undefined, outcome: by.outcome || undefined, before: pageParam || undefined, limit: PAGE + 1 } },
        }),
      ),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, PAGE),
    placeholderData: keepPreviousData,
  });
  const items = runs.data?.pages.flatMap((p) => shownOf(p.items, PAGE)) ?? [];
  const filtered = !!(by.source || by.scope || by.outcome);
  // The runs fade in where the skeleton's rows stood, the first time they come.
  const arrive = useArrive(!!runs.data);
  return (
    <Section title={t("detail.history.runs")}>
      {(items.length > 0 || filtered) && (
        <div data-filters className="mb-3 grid gap-2.5 sm:grid-cols-[150px_150px_150px]">
          <Combo
            value={by.source}
            onChange={(v) => setBy({ ...by, source: v })}
            options={[{ value: "" as typeof by.source, label: t("runs.any_way") }, ...ways.filter((w) => w !== "snmp" || d.snmp_enabled || d.observed.last_snmp_at).map((w) => ({ value: w, label: t(`collect.source.${w}`) }))]}
          />
          <Combo
            value={by.scope}
            onChange={(v) => setBy({ ...by, scope: v })}
            options={[{ value: "" as typeof by.scope, label: t("runs.any_scope") }, { value: "full" as const, label: t("runs.scope.full") }, { value: "status" as const, label: t("runs.scope.status") }]}
          />
          <Combo
            value={by.outcome}
            onChange={(v) => setBy({ ...by, outcome: v })}
            options={[{ value: "" as typeof by.outcome, label: t("runs.any_outcome") }, ...(["ok", "partial", "failed"] as const).map((o) => ({ value: o, label: t(`collect.outcome.${o}`) }))]}
          />
        </div>
      )}
      {runs.error && !runs.data ? (
        <ErrorNote error={runs.error} retry={() => runs.refetch()} />
      ) : runs.data && items.length === 0 ? (
        <p className="text-ink-2">{t(filtered ? "runs.none_match" : "detail.history.no_runs")}</p>
      ) : (
        <ListBox of="" className="-mx-2.5">
          <table className="table">
            <thead>
              <tr>
                <th className="sm:w-[150px]">{t("detail.history.when")}</th>
                <th>{t("detail.history.way")}</th>
                <th className="hidden sm:table-cell">{t("runs.read")}</th>
                <th>{t("detail.history.result")}</th>
                <th className="num">{t("detail.history.took")}</th>
                <th className="hidden md:table-cell">{t("detail.history.root")}</th>
                <th className="hidden sm:table-cell">{t("detail.history.error")}</th>
                <th className="hidden sm:table-cell">{t("detail.history.job")}</th>
              </tr>
            </thead>
            <tbody className={`${arrive} ${runs.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
              {!runs.data && <SkeletonRows rows={3} cols={[{ w: 120 }, "", "hidden sm:table-cell", "", "num", "hidden md:table-cell", "hidden sm:table-cell", "hidden sm:table-cell"]} />}
              {items.map((r) => (
                <tr key={r.id}>
                  <td className="tabular-nums max-sm:py-1.5 max-sm:text-[12px] max-sm:!whitespace-normal" title={formatTime(ctx, r.started_at, "long")}>
                    <span className="sm:hidden"><Moment at={r.started_at} /></span>
                    <span className="max-sm:hidden">{formatTime(ctx, r.started_at, "long")}</span>
                  </td>
                  <td>{sourceNames[r.source]}</td>
                  <td className="hidden text-ink-2 sm:table-cell">{t(`runs.scope.${r.scope || "full"}`)}</td>
                  <td className="max-sm:!h-auto max-sm:!whitespace-normal max-sm:py-2">
                    <Outcome outcome={r.outcome} cls={r.error_class} />
                    {/* A phone has no room for a column of why. */}
                    {r.error_class && r.error_class !== "reach_unconfirmed" && <span className={`block sm:hidden ${r.outcome === "failed" ? "text-bad" : "text-ink-2"}`}>{errorText(r.error_class)}</span>}
                  </td>
                  <td className="num tabular-nums">{r.duration_ms != null ? duration(locale, r.duration_ms / 1000) : ""}</td>
                  <td className="hidden text-ink-2 md:table-cell">{r.source === "ssh" ? (r.sudo_used ? t("yes") : t("no")) : ""}</td>
                  <td className="hidden max-w-[420px] truncate sm:table-cell" title={r.error_detail || undefined}>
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
        </ListBox>
      )}
      {runs.hasNextPage && (
        <MoreRow className="more-row-section" busy={runs.isFetchingNextPage} onClick={() => runs.fetchNextPage()}>
          {t("detail.history.older")}
        </MoreRow>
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
  team_id: "teams.one",
  rack_id: "device.rack",
  position_u: "device.position",
  height_u: "device.height",
  face: "device.face",
  full_depth: "device.full_depth",
  stand_side: "device.stand_side",
  bays: "device.bays",
  bay: "device.bay",
  weight_kg: "device.weight",
  power_inlets: "device.power_inlets",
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
  bmc_access_path_id: "device.bmc_access_path",
  bmc_ssh_port: "device.bmc_ssh_port",
  snmp_enabled: "device.snmp_enabled",
  snmp_address: "device.snmp_address",
  recorded_hostname: "device.hostname",
  recorded_manufacturer: "device.manufacturer",
  recorded_model: "device.model",
  recorded_serial: "device.serial",
  asset_tag: "device.asset_tag",
  description: "device.description",
  tags: "device.tags",
  collect_enabled: "device.collect_enabled",
  serial_log: "device.serial_log",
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
    if (f === "team_id") {
      // The name comes in the team itself, which is that of the rack for a device without one of its own.
      const own = (o: Obj) => (o[f] ? ((o.team as { name?: string } | null)?.name ?? o[f]) : null);
      out.push({ field: f, was: own(b), now: own(a) });
      continue;
    }
    const n = nameOf[f];
    out.push({ field: f, was: n ? b[n] || b[f] : b[f], now: n ? a[n] || a[f] : a[f] });
  }
  // The custom fields after them, each by its key as fields.KEY.
  const [was, now] = [b.fields, a.fields].map((v) => (v ?? {}) as Obj) as [Obj, Obj];
  for (const k of new Set([...Object.keys(was), ...Object.keys(now)])) if (JSON.stringify(was[k] ?? null) !== JSON.stringify(now[k] ?? null)) out.push({ field: `fields.${k}`, was: was[k], now: now[k] });
  return out;
}

// Parts are the spare parts that went into the device or came out of it. A device that had none has no
// such section.
function Parts() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const moves = useSpareMoves({ device: d.id }, 20);
  const words = useMoveWords();
  if (moves.items.length === 0) return null;
  return (
    <Section title={t("nav.spares")}>
      <ListBox of="" className="-mx-2.5">
        <table className="table">
          <thead>
            <tr>
              <th className="sm:w-[150px]">{t("detail.history.when")}</th>
              <th>{t("spares.move.part")}</th>
              <th>{t("detail.history.did")}</th>
              <th className="hidden sm:table-cell">{t("detail.history.who")}</th>
              <th className="hidden md:table-cell">{t("spares.field.note")}</th>
            </tr>
          </thead>
          <tbody>
            {moves.items.map((m) => (
              <tr key={m.id}>
                <td className="!h-auto py-2 align-top tabular-nums max-sm:!whitespace-normal"><Moment at={m.at} long /></td>
                <td className="!h-auto py-2 align-top !whitespace-normal">
                  <Link to={`/spares?part=${m.spare_id}`} className="font-medium hover:underline">
                    {m.spare}
                  </Link>
                  {m.note && <div className="text-xs text-ink-2 md:hidden">{m.note}</div>}
                </td>
                <td className="!h-auto py-2 align-top">{words(m)}</td>
                <td className="hidden !h-auto py-2 align-top sm:table-cell"><By of={m.actor} /></td>
                <td className="hidden !h-auto py-2 align-top !whitespace-normal text-ink-2 md:table-cell">{m.note}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </ListBox>
      <Older moves={moves} />
    </Section>
  );
}

// Returns are the parts of the device, or the whole of it, that went back to their maker.
function Returns() {
  const { t } = useT();
  const { device: d } = useDevice();
  const items = useQuery(ask.rmas({ device: d.id })).data?.items ?? [];
  if (items.length === 0) return null;
  return (
    <Section title={t("rma.of_device")}>
      <ListBox of="" className="-mx-2.5">
        <table className="table">
          <tbody>
            {items.map((r) => {
              const its = r.items.filter((i) => i.device_id === d.id);
              return (
                <tr key={r.id}>
                  <td className="!h-auto w-[150px] py-2 align-top">
                    <span className="mono text-ink-2">{r.requested_on}</span>
                  </td>
                  <td className="!h-auto py-2 align-top !whitespace-normal">
                    <Link to={`/rma/${r.id}`} className="font-medium hover:underline">
                      {r.name}
                    </Link>
                  </td>
                  <td className="hidden !h-auto py-2 align-top !whitespace-normal sm:table-cell">
                    {its.map((i, n) => (
                      <div key={n}>
                        {partName(t, i)} <span className="mono text-ink-3">{i.serial}</span>
                      </div>
                    ))}
                  </td>
                  <td className="!h-auto py-2 align-top">
                    <Track of={r} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </ListBox>
    </Section>
  );
}

// Analyses are the reports about what went wrong with the device.
function Analyses() {
  const ctx = useT();
  const { t, locale } = ctx;
  const { device: d } = useDevice();
  const items = useQuery(ask.rcas({ device: d.id })).data?.items ?? [];
  if (items.length === 0) return null;
  return (
    <Section title={t("rca.title")}>
      <ListBox of="" className="-mx-2.5">
        <table className="table">
          <tbody>
            {items.map((r) => {
              const main = mainCause(r);
              return (
                <tr key={r.id}>
                  <td className="!h-auto w-[150px] py-2 align-top text-ink-2 tabular-nums">{formatTime(ctx, r.started_at)}</td>
                  <td className="!h-auto py-2 align-top !whitespace-normal">
                    <Link to={`/rca/${r.id}`} className="font-medium hover:underline">
                      {r.title}
                    </Link>
                  </td>
                  <td className="hidden !h-auto py-2 align-top sm:table-cell">{main && <CauseKind of={main.kind} />}</td>
                  <td className="num hidden !h-auto py-2 align-top sm:table-cell">{duration(locale, r.numbers.lasted_s)}</td>
                  <td className="!h-auto py-2 align-top text-ink-2">{t(`rca.state.${r.state}`)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </ListBox>
    </Section>
  );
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
  const customOf = useFieldOf();
  const show = (v: unknown, field: string): string => {
    const f = customOf(field);
    if (f) return sayValue(t, ctx.locale, f, v);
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
        <ListBox of="" className="-mx-2.5">
          <table className="table">
            <thead>
              <tr>
                <th className="sm:w-[150px]">{t("detail.history.when")}</th>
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
                // The words of this page, or those of the audit log, which has every action.
                const k = [`detail.audit.${verb}`, `audit.action.${verb}`, `audit.action.${e.action}`].find((x) => t(x) !== x);
                return (
                  <tr key={e.id}>
                    <td className="align-top !h-auto py-2 tabular-nums max-sm:!whitespace-normal"><Moment at={e.at} long /></td>
                    <td className="align-top !h-auto py-2"><By of={e.actor} /></td>
                    <td className="align-top !h-auto py-2">{k ? t(k) : verb}</td>
                    <td className="!h-auto py-2 !whitespace-normal">
                      {changes.length === 0 ? (
                        <span className="text-ink-3">{e.action.endsWith(".update") ? t("detail.history.nothing") : ""}</span>
                      ) : (
                        <ul className="flex min-w-[240px] flex-col gap-0.5">
                          {changes.map((c) => (
                            <li key={c.field}>
                              <span className="text-ink-2">{customOf(c.field)?.name ?? t(fieldWords[c.field] ?? c.field)}</span>{" "}
                              {show(c.was, c.field) && <span className="mr-1.5 text-ink-3 line-through">{show(c.was, c.field)}</span>}
                              <span>{show(c.now, c.field) || <Dash />}</span>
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
        </ListBox>
      )}
      {q.hasNextPage && (
        <MoreRow className="more-row-section" busy={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
          {t("detail.history.older")}
        </MoreRow>
      )}
    </Section>
  );
}
