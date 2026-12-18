// Facts drawn from the catalog: each group a section, single values as names and values, table
// facts as tables with the catalog's columns. A fact that could not be read stays in its place
// with why, so a gap is never mistaken for "nothing there".
import { useState, type ReactNode } from "react";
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
import { Pairs, Section } from "./parts";

type Facts = S["DeviceFacts"];

// The reading order of facts within a group: what the machine is before what it runs, and the
// identity of a part (maker, model, serial) before its details. Keys not listed keep the order
// of their names after the listed ones.
const prefixes = ["system.", "os.", "chassis.", "baseboard.", "bios.", "cpu.", "memory.", "gpu.", "kernel.", "uptime.", "load.", "time.", "security.", "ssh."];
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
}: {
  groups: readonly string[];
  data: Facts;
  catalog: CatalogFact[];
  skip?: Set<string>;
  drift?: Map<string, S["DriftItem"]>;
  // splitTables gives each table a section of its own, for a tab of one group (the BMC's
  // sensors and event log are not parts of "BMC", they are what the tab is about).
  splitTables?: boolean;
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
    const entries = catalog.filter((c) => c.group === g && !skip?.has(c.key) && !(g !== "bmc" && paired.has(c.key)) && (values.has(c.key) || missing.has(c.key))).sort(factOrder);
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
const ROWS = 25;

// FactTable is a table fact: the catalog's columns, less any that are empty in every row.
export function FactTable({ fact, value, missing, first, bare }: { fact: CatalogFact; value: unknown; missing?: string; first?: boolean; bare?: boolean }) {
  const { t } = useT();
  const [all, setAll] = useState(false);
  const rows = rowsOf(value);
  const { columns, rowUnit } = tableColumns(fact);
  // A column nobody filled in (a BMC that gives no thresholds) is left out.
  const shown = columns.filter((c) => rows.some((r) => r[c.key] !== null && r[c.key] !== undefined && r[c.key] !== ""));
  const visible = all ? rows : rows.slice(0, ROWS);
  const numeric = (type: string) => type === "integer" || type === "number";
  return (
    <div className={first || bare ? "" : "mt-5"}>
      {/* A bare table has its name as the title of its section already. */}
      {!bare && (
        <div className="mb-2 flex items-baseline gap-2">
          <h3 className="font-semibold">
            {factLabel(t, fact.key)}
            {fact.source === "bmc" && fact.group !== "bmc" && <BmcTag />}
          </h3>
          {rows.length > 0 && <span className="text-ink-3">{t("detail.rows", { n: rows.length })}</span>}
          {missing && <Missing reason={missing} />}
        </div>
      )}
      {rows.length === 0 && !missing && <div className="text-ink-3">{t("detail.no_rows")}</div>}
      {rows.length > 0 && (
        <div className="-mx-2.5 overflow-x-auto">
          <table className="table">
            <thead>
              <tr>
                {shown.map((c) => (
                  <th key={c.key} className={numeric(c.type) ? "num" : ""}>
                    {columnLabel(t, c.key)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {visible.map((r, i) => (
                <tr key={fact.identity && r[fact.identity] !== undefined ? String(r[fact.identity]) : i}>
                  {shown.map((c) => (
                    <Cell key={c.key} row={r} col={c} rowUnit={rowUnit} numeric={numeric(c.type)} />
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {rows.length > ROWS && (
        <button className="btn btn-quiet btn-sm mt-1.5 -ml-2" onClick={() => setAll((a) => !a)}>
          {all ? t("detail.rows.fewer") : t("detail.rows.all", { n: rows.length })}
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
