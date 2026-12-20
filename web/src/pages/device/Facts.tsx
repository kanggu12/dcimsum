// Facts drawn from the catalog: each group a section, single values as names and values, table
// facts as tables with the catalog's columns. A fact that could not be read stays in its place
// with why, so a gap is never mistaken for "nothing there".
import { ArrowDown, ArrowUp } from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useLocation } from "react-router";
import type { S } from "../../api/client";
import { formatTime, useT } from "../../i18n";
import {
  cellText,
  columnLabel,
  factLabel,
  groupLabel,
  isData,
  isTime,
  pairUp,
  rowsOf,
  sameText,
  tableColumns,
  toneOf,
  valueText,
  type CatalogFact,
  type Row,
} from "../../lib/facts";
import { rowAt } from "../../lib/health";
import { inOrder } from "../../lib/text";
import { looks, type Extra } from "./looks";
import { Pairs, Section } from "./parts";

type Facts = S["DeviceFacts"];

// The reading order of facts within a group: what the machine is before what it runs, and the
// identity of a part (maker, model, serial) before its details. Keys not listed keep the order
// of their names after the listed ones. Of the tables, what is wrong or moving comes before the
// long lists of what is there.
const prefixes = ["system.", "os.", "chassis.", "baseboard.", "bios.", "cpu.", "memory.", "gpu.count", "gpu.driver_version", "gpu.state", "gpu.", "uptime.", "load.avg_1m", "load.avg_5m", "load.avg_15m", "kernel.release", "kernel.version", "kernel.arch", "kernel.cmdline", "time.", "security.", "ssh.", "services.failed", "containers.", "processes.", "ports.", "tls.", "services.", "cron.", "kernel.errors", "config.", "storage.filesystems", "storage.arrays", "storage.disks", "storage.smart", "sensors", "psus", "drives", "nics", "sel"];
const leaves = ["manufacturer", "vendor", "product", "model", "name", "serial", "version"];

function rank(list: string[], i: number) {
  return i < 0 ? list.length : i;
}

export function factOrder(a: CatalogFact, b: CatalogFact): number {
  // What the operating system says first; the BMC's view of the same machine after it.
  if (a.source !== b.source) return a.source === "ssh" ? -1 : 1;
  const ka = a.key.replace(/^bmc\./, "");
  const kb = b.key.replace(/^bmc\./, "");
  const pa = rank(prefixes, prefixes.findIndex((p) => ka.startsWith(p)));
  const pb = rank(prefixes, prefixes.findIndex((p) => kb.startsWith(p)));
  if (pa !== pb) return pa - pb;
  const la = rank(leaves, leaves.indexOf(ka.split(".").pop() ?? ""));
  const lb = rank(leaves, leaves.indexOf(kb.split(".").pop() ?? ""));
  if (la !== lb) return la - lb;
  return ka < kb ? -1 : ka > kb ? 1 : 0;
}

// Tone colours a word of state the way the status lights are coloured.
export function Toned({ tone, children }: { tone: string; children: ReactNode }) {
  if (!tone) return <>{children}</>;
  const dot = tone === "ok" ? "dot-ok" : tone === "warn" ? "dot-warn" : tone === "bad" ? "dot-bad" : "";
  return (
    <span className={`inline-flex items-center gap-1.5 ${tone === "bad" ? "text-bad" : tone === "warn" ? "text-warn" : ""}`}>
      <span className={`dot ${dot}`} />
      {children}
    </span>
  );
}

// Missing is why a fact has no value: needs root, a tool that is not installed, and so on.
export function Missing({ reason }: { reason: string }) {
  const { t } = useT();
  return (
    <span className="tag" title={reason === "needs_root" ? t("missing.needs_root.hint") : undefined}>
      {t(`missing.${reason}`)}
    </span>
  );
}

// FactValue is one value, in the face and colour its kind calls for.
export function FactValue({ fact, value }: { fact: CatalogFact; value: unknown }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const text = isTime(value) ? formatTime(ctx, value, "long") : valueText(value, fact.type, fact.unit, locale, t);
  if (!text) return <span className="text-ink-3">-</span>;
  return (
    <Toned tone={toneOf(fact.key, value)}>
      <span className={isData(value) ? "mono break-all" : ""}>{text}</span>
    </Toned>
  );
}

// FactSections are the sections of the groups asked for, with only the facts that have a value
// or a reason they have none. drift marks facts that disagree with the record.
export function FactSections({
  groups,
  data,
  catalog,
  skip,
  drift,
  splitTables,
  last = [],
}: {
  groups: readonly string[];
  data: Facts;
  catalog: CatalogFact[];
  skip?: Set<string>;
  drift?: Map<string, S["DriftItem"]>;
  // splitTables gives each table a section of its own, for a tab of one group (the BMC's
  // sensors and event log are not parts of "BMC", they are what the tab is about).
  splitTables?: boolean;
  // last are tables taken out of their groups and drawn after all of them, each a section.
  last?: string[];
}) {
  const ctx = useT();
  const { t } = ctx;
  const values = new Map(data.facts.map((f) => [f.key, f]));
  const missing = new Map(data.missing.map((m) => [m.key, m]));
  // The BMC's word on what the operating system says too stands in the same line (g "bmc" is the
  // BMC's own tab, where its facts are the subject).
  const pairs = pairUp(
    (k) => values.has(k),
    (k) => missing.has(k),
  );
  const paired = new Set(pairs.values());
  const byKey = new Map(catalog.map((c) => [c.key, c]));
  const text = (c: CatalogFact, v: unknown) => valueText(v, c.type, c.unit, ctx.locale, t);
  const sections: ReactNode[] = [];
  for (const g of groups) {
    // What does not apply to the cards a machine has is left out: the line would say nothing.
    const moot = (c: CatalogFact) => (g === "gpu" || g === "infiniband") && c.type !== "table" && !values.has(c.key) && missing.get(c.key)?.reason === "unsupported";
    const entries = catalog.filter((c) => c.group === g && !moot(c) && !skip?.has(c.key) && !last.includes(c.key) && !(g !== "bmc" && paired.has(c.key)) && (values.has(c.key) || missing.has(c.key))).sort(factOrder);
    if (entries.length === 0) continue;
    const singles = entries.filter((c) => c.type !== "table");
    const tables = entries.filter((c) => c.type === "table");
    const own = splitTables ? [] : tables;
    if (singles.length > 0 || own.length > 0)
      sections.push(
      <Section key={g} id={`group-${g}`} title={groupLabel(t, g)}>
        {singles.length > 0 && (
          <Pairs
            wide
            items={singles.map((c) => {
              const f = values.get(c.key);
              const m = missing.get(c.key);
              const bc = g !== "bmc" ? byKey.get(pairs.get(c.key) ?? "") : undefined;
              const bv = bc && values.get(bc.key)?.value;
              const d = drift?.get(c.key) ?? (bc && drift?.get(bc.key));
              return {
                key: c.key,
                label: (
                  <>
                    {factLabel(t, c.key)}
                    {/* A value the BMC gave, in a group the operating system also fills. */}
                    {c.source === "bmc" && g !== "bmc" && <BmcTag />}
                  </>
                ),
                title: f ? t("detail.seen_changed", { seen: formatTime(ctx, f.observed_at), changed: formatTime(ctx, f.changed_at) }) : undefined,
                value: (
                  <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
                    {f ? <FactValue fact={c} value={f.value} /> : m && !bc ? <Missing reason={m.reason} /> : null}
                    {bc && (!f || !sameText(text(c, f.value), text(bc, bv))) && (
                      <span className="inline-flex items-center">
                        <FactValue fact={bc} value={bv} />
                        <BmcTag />
                      </span>
                    )}
                    {d && (
                      <span className="tag tag-warn" title={t("detail.drift.since", { since: formatTime(ctx, d.since) })}>
                        {t("detail.drift.record", { value: d.recorded })}
                      </span>
                    )}
                  </span>
                ),
              };
            })}
          />
        )}
        {own.map((c) => (
          <FactTable key={c.key} fact={c} value={values.get(c.key)?.value} missing={missing.get(c.key)?.reason} first={singles.length === 0 && c === own[0]} />
        ))}
      </Section>,
      );
    if (splitTables) {
      for (const c of tables) sections.push(<TableSection key={c.key} fact={c} value={values.get(c.key)?.value} missing={missing.get(c.key)?.reason} />);
    }
  }
  for (const c of catalog.filter((c) => last.includes(c.key) && (values.has(c.key) || missing.has(c.key))))
    sections.push(<TableSection key={c.key} fact={c} value={values.get(c.key)?.value} missing={missing.get(c.key)?.reason} />);
  return <>{sections}</>;
}

// BmcTag marks a value the BMC gave, in a group the operating system also fills.
function BmcTag() {
  return <span className="tag ml-1.5 font-normal">BMC</span>;
}

// TableSection is a table fact as a section of its own, its name as the section's title.
function TableSection({ fact, value, missing }: { fact: CatalogFact; value: unknown; missing?: string }) {
  const { t } = useT();
  const n = rowsOf(value).length;
  return (
    <Section
      id={`fact-${fact.key}`}
      title={
        <>
          {factLabel(t, fact.key)}
          {fact.source === "bmc" && fact.group !== "bmc" && <BmcTag />}
        </>
      }
      extra={missing ? <Missing reason={missing} /> : n > 0 ? t("detail.rows", { n }) : undefined}>
      <FactTable fact={fact} value={value} bare />
    </Section>
  );
}

// How many rows a table shows before "show all": a BMC's event log has 200 entries, and the
// rest of the page should not be 200 rows away.
const ROWS = 12;

// ill is how early a row stands for what it says of itself: bad, warning, then all others.
const ill = (r: Row) => {
  const said = Object.entries(r).map(([k, v]) => toneOf(k, v));
  return said.includes("bad") ? 0 : said.includes("warn") ? 1 : 2;
};

// A column as the table draws it: the catalog's, or one that its look adds.
type Shown = { key: string; label: string; numeric: boolean; col?: S["CatalogColumn"]; extra?: Extra };

// FactTable is a table fact: the catalog's columns, less any that are empty in every row, with
// what the table's look adds. A press on a column's name orders the rows by it.
export function FactTable({ fact, value, missing, first, bare }: { fact: CatalogFact; value: unknown; missing?: string; first?: boolean; bare?: boolean }) {
  const { t, locale } = useT();
  const look = looks[fact.key] ?? {};
  const [all, setAll] = useState(false);
  const [sort, setSort] = useState<{ key: string; down: boolean } | null>(look.first ? { key: look.first, down: true } : null);
  const [open, setOpen] = useState<number | null>(null);
  const given = rowsOf(value);
  const { columns, rowUnit } = tableColumns(fact);
  // A VLAN's number is its name: it stands at the left, as names do.
  const number = (type: string, key = "") => (type === "integer" || type === "number") && key !== "vlan";
  // A column nobody filled in (a BMC that gives no thresholds) is left out.
  // So is one that says in every row what the row is named by already (a slot and its locator).
  const same = (k: string) => k !== fact.identity && !!fact.identity && given.length > 1 && given.every((r) => r[k] === r[fact.identity!]);
  const filled = columns.filter((c) => c.key !== look.unfold && !same(c.key) && given.some((r) => r[c.key] !== null && r[c.key] !== undefined && r[c.key] !== ""));
  const shown: Shown[] = [];
  for (const c of filled) {
    if (!look.hide?.includes(c.key)) shown.push({ key: c.key, label: columnLabel(t, c.key), numeric: number(c.type, c.key), col: c });
    for (const x of look.extra ?? []) if (x.after === c.key) shown.push({ key: x.key, label: x.label(t), numeric: !!x.numeric, extra: x });
  }
  // How a part is stands beside its name: on a phone the columns after that are past the edge.
  const state = shown.findIndex((c) => /^(health|status|state|severity)$/.test(c.key));
  if (state > 1) shown.splice(1, 0, ...shown.splice(state, 1));
  const rows = useMemo(() => {
    const at = given.map((r, i) => ({ r, i }));
    // In the machine's own order, but what is not well on top: a table folded at its twelfth row
    // must not hide the one disk that failed. The event log stays in the order of its times.
    if (!sort) return fact.key === "bmc.sel" ? at : at.sort((a, b) => ill(a.r) - ill(b.r) || (look.order?.(a.r, b.r) ?? 0) || a.i - b.i);
    const x = look.extra?.find((e) => e.key === sort.key)?.sort;
    const col = columns.find((c) => c.key === sort.key);
    const by = (a: Row, b: Row) => {
      if (x) return x(a) - x(b);
      const [va, vb] = [a[sort.key], b[sort.key]];
      // What has no value goes last either way.
      if (va == null || vb == null) return va == null && vb == null ? 0 : (va == null) === sort.down ? -1 : 1;
      if (typeof va === "number" && typeof vb === "number") return va - vb;
      return inOrder(col ? cellText(a, col, rowUnit, locale, t) : String(va), col ? cellText(b, col, rowUnit, locale, t) : String(vb));
    };
    return at.sort((a, b) => (sort.down ? -1 : 1) * by(a.r, b.r) || a.i - b.i);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, sort, locale]);
  // An issue leads to the row of its part, which is marked, and shown also where the table is folded.
  const { hash } = useLocation();
  const marks = rowAt(hash, fact.key, fact.identity);
  const deep = !!marks && rows.findIndex(({ r }) => marks(r)) >= ROWS;
  const marked = useRef<HTMLTableRowElement>(null);
  useEffect(() => marked.current?.scrollIntoView({ block: "center" }), [hash]);
  const visible = all || deep ? rows : rows.slice(0, ROWS);
  const firstMarked = marks ? visible.find(({ r }) => marks(r))?.i : undefined;
  // The first press orders numbers from the highest and words from A; the next turns it round,
  // and the third goes back to the order the machine gave.
  const press = (c: Shown) =>
    setSort((s) => {
      const down = c.numeric || !!c.extra;
      if (s?.key !== c.key) return { key: c.key, down };
      return s.down === down ? { key: c.key, down: !down } : null;
    });
  return (
    <div className={first || bare ? "" : "mt-5"}>
      {/* A bare table has its name as the title of its section already. */}
      {!bare && (
        <div className="mb-2 flex items-baseline gap-2">
          <h3 className="font-semibold">
            {factLabel(t, fact.key)}
            {fact.source === "bmc" && fact.group !== "bmc" && <BmcTag />}
          </h3>
          {given.length > 0 && <span className="text-ink-3">{t("detail.rows", { n: given.length })}</span>}
          {missing && <Missing reason={missing} />}
        </div>
      )}
      {given.length === 0 && !missing && <div className="text-ink-3">{t("detail.no_rows")}</div>}
      {given.length > 0 && (
        <div className="-mx-2.5 overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                {shown.map((c) => {
                  const on = sort?.key === c.key;
                  const Arrow = sort?.down ? ArrowDown : ArrowUp;
                  const canSort = given.length > 1 && (!c.extra || !!c.extra.sort);
                  return (
                    <th key={c.key} className={c.numeric ? "num" : ""} aria-sort={on ? (sort.down ? "descending" : "ascending") : undefined}>
                      {canSort ? (
                        <button type="button" className={`inline-flex items-center gap-1 hover:text-ink ${on ? "text-ink" : ""}`} onClick={() => press(c)}>
                          {c.label}
                          {on && <Arrow size={12} aria-hidden="true" />}
                        </button>
                      ) : (
                        c.label
                      )}
                    </th>
                  );
                })}
                {look.unfold && <th />}
              </tr>
            </thead>
            <tbody>
              {visible.map(({ r, i }) => (
                <Fragment key={fact.identity && r[fact.identity] !== undefined ? String(r[fact.identity]) : i}>
                  <tr ref={i === firstMarked ? marked : undefined} className={`${look.none?.(r) ? "text-ink-3" : ""} ${marks?.(r) ? "row-marked" : ""}`}>
                    {shown.map((c) =>
                      look.none?.(r) && c.key === "size_bytes" ? (
                        <td key={c.key} className="num">
                          {t("look.none")}
                        </td>
                      ) : c.col ? (
                        <Cell key={c.key} row={r} col={c.col} rowUnit={rowUnit} numeric={c.numeric} />
                      ) : (
                        <td key={c.key} className={c.numeric ? "num" : ""}>{c.extra!.cell(r) ?? <span className="text-ink-3">-</span>}</td>
                      ),
                    )}
                    {look.unfold && (
                      <td className="text-right">
                        {typeof r[look.unfold] === "string" && r[look.unfold] !== "" && (
                          <button className="btn btn-quiet btn-sm" aria-expanded={open === i} onClick={() => setOpen(open === i ? null : i)}>
                            {t(open === i ? "detail.history.hide" : "detail.history.show")}
                          </button>
                        )}
                      </td>
                    )}
                  </tr>
                  {look.unfold && open === i && (
                    <tr>
                      <td colSpan={shown.length + 1} className="!p-0 !whitespace-normal">
                        <pre className="mono max-h-[360px] overflow-auto bg-panel-2 px-2.5 py-2.5 text-[12px] leading-[18px] text-ink-2">{String(r[look.unfold])}</pre>
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {given.length > ROWS && !deep && (
        <button className="btn btn-quiet btn-sm mt-1.5 -mb-1 -ml-2" onClick={() => setAll((a) => !a)}>
          {all ? t("detail.rows.fewer") : t("detail.rows.all", { n: given.length })}
        </button>
      )}
    </div>
  );
}

function Cell({ row, col, rowUnit, numeric }: { row: Row; col: S["CatalogColumn"]; rowUnit: boolean; numeric: boolean }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const v = row[col.key];
  const text = isTime(v) ? formatTime(ctx, v, "long") : cellText(row, col, rowUnit, locale, t);
  // Long text (a message, a command line) wraps instead of making the table a mile wide.
  const long = typeof v === "string" && v.length > 60;
  return (
    <td className={`${numeric ? "num tabular-nums" : ""} ${long ? "min-w-[280px] !whitespace-normal py-1.5" : ""}`}>
      <Toned tone={toneOf(col.key, v)}>
        <span className={isData(v) || (Array.isArray(v) && v.every(isData)) ? "mono" : ""}>{text || <span className="text-ink-3">-</span>}</span>
      </Toned>
    </td>
  );
}
