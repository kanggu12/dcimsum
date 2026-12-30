// Facts drawn from the catalog: each group a section, single values as names and values, table
// facts as tables with the catalog's columns. A fact that could not be read stays in its place
// with why, so a gap is never mistaken for "nothing there".
import { ArrowDown, ArrowUp, ChevronRight } from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useLocation } from "react-router";
import type { S } from "../../api/client";
import { ListBox } from "../../components/ListBox";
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
  withUnit,
  type CatalogFact,
  type Row,
  type Translate,
} from "../../lib/facts";
import { offAt, offRow, openText, type FirmwareOff } from "../../lib/firmware";
import { rowAt } from "../../lib/health";
import { inOrder } from "../../lib/text";
import { mounts, volumesUnder, type Volume } from "../../lib/volumes";
import { looks, type Extra } from "./looks";
import { Pairs, Section } from "./parts";
import { Sign } from "../../components/Signs";
import { useStand } from "../../components/Few";
import { reveal } from "../../lib/parts";

type Facts = S["DeviceFacts"];

// The reading order of facts within a group: what the machine is before what it runs, and the
// identity of a part (maker, model, serial) before its details. Keys not listed keep the order
// of their names after the listed ones. Of the tables, what is wrong or moving comes before the
// long lists of what is there.
const prefixes = ["system.", "os.", "chassis.", "baseboard.", "bios.", "cpu.", "memory.", "gpu.count", "gpu.driver_version", "gpu.cuda_version", "gpu.cuda_toolkits", "gpu.state", "gpu.", "uptime.", "load.avg_1m", "load.avg_5m", "load.avg_15m", "kernel.release", "kernel.version", "kernel.arch", "kernel.cmdline", "time.", "security.", "ssh.", "services.failed", "sessions.", "containers.", "processes.", "ports.", "tls.", "services.", "cron.", "kernel.errors", "config.", "storage.filesystems", "storage.arrays", "storage.raid_controllers", "storage.raid_arrays", "storage.raid_disks", "storage.disks", "storage.smart", "sensors", "psus", "drives", "nics", "sel"];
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
  const text = isTime(value) ? formatTime(ctx, value, "long") : valueText(value, fact.type, fact.unit, locale, t, fact.key);
  if (!text) return <span className="text-ink-3">-</span>;
  return (
    <Toned tone={toneOf(fact.key, value)}>
      <span className={isData(value) ? "mono break-all" : ""}>{text}</span>
    </Toned>
  );
}

// firmwareOf is where the versions of a part's model are, those off the baseline open; wantsText is what is wanted.
const firmwareOf = (d: FirmwareOff) => `/models/firmware?${new URLSearchParams({ at: openText({ part: d.part, maker: d.manufacturer, model: d.model, show: "differ" }) })}`;
const wantsText = (t: Translate, d: FirmwareOff) => t(d.rule === "exact" ? "firmware.wants" : "firmware.wants.least", { version: d.wanted });

// FactSections are the sections of the groups asked for, with only the facts that have a value
// or a reason they have none. drift marks facts that disagree with the record.
export function FactSections({
  groups,
  data,
  catalog,
  skip,
  drift,
  off = [],
  splitTables,
  last = [],
}: {
  groups: readonly string[];
  data: Facts;
  catalog: CatalogFact[];
  skip?: Set<string>;
  drift?: Map<string, S["DriftItem"]>;
  // off are the parts whose firmware is another version than the one that is wanted.
  off?: readonly FirmwareOff[];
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
  const text = (c: CatalogFact, v: unknown) => valueText(v, c.type, c.unit, ctx.locale, t, c.key);
  const sections: ReactNode[] = [];
  for (const g of groups) {
    // What does not apply to the cards a machine has is left out: the line would say nothing.
    const moot = (c: CatalogFact) => (g === "gpu" || g === "infiniband") && c.type !== "table" && !values.has(c.key) && missing.get(c.key)?.reason === "unsupported";
    const entries = catalog.filter((c) => c.group === g && !moot(c) && !skip?.has(c.key) && !last.includes(c.key) && !(g !== "bmc" && paired.has(c.key)) && (values.has(c.key) || missing.has(c.key))).sort(factOrder);
    if (entries.length === 0) continue;
    const singles = entries.filter((c) => c.type !== "table");
    // A disk's partitions stand under it in the table of disks.
    const withDisks = (c: CatalogFact) => c.key === "storage.volumes" && rowsOf(values.get("storage.disks")?.value).length > 0;
    const tables = entries.filter((c) => c.type === "table" && !withDisks(c) && !spared(c.key, values, missing));
    const own = splitTables ? [] : tables;
    if (singles.length > 0 || own.length > 0)
      sections.push(
      <Section key={g} id={`group-${g}`} title={splitTables ? (
          groupLabel(t, g)
        ) : (
          <span className="flex items-center gap-2.5">
            <Sign of="facts" kind={g} size={16} />
            {groupLabel(t, g)}
          </span>
        )}>
        {singles.length > 0 && (
          <Pairs
            wide
            items={singles.map((c) => {
              const f = values.get(c.key);
              const m = missing.get(c.key);
              const bc = g !== "bmc" ? byKey.get(pairs.get(c.key) ?? "") : undefined;
              const bv = bc && values.get(bc.key)?.value;
              const d = drift?.get(c.key) ?? (bc && drift?.get(bc.key));
              const o = offAt(off, c.key);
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
                    {o && (
                      <Link to={firmwareOf(o)} className="tag tag-warn hover:underline">
                        {wantsText(t, o)}
                      </Link>
                    )}
                  </span>
                ),
              };
            })}
          />
        )}
        {own.map((c) => (
          <FactTable key={c.key} fact={c} value={values.get(c.key)?.value} volumes={c.key === "storage.disks" ? values.get("storage.volumes")?.value : undefined} missing={missing.get(c.key)?.reason} off={off} first={singles.length === 0 && c === own[0]} />
        ))}
      </Section>,
      );
    if (splitTables) {
      for (const c of tables) sections.push(<TableSection key={c.key} fact={c} value={values.get(c.key)?.value} missing={missing.get(c.key)?.reason} off={off} />);
    }
  }
  for (const c of catalog.filter((c) => last.includes(c.key) && (values.has(c.key) || missing.has(c.key))))
    sections.push(<TableSection key={c.key} fact={c} value={values.get(c.key)?.value} missing={missing.get(c.key)?.reason} off={off} />);
  return <>{sections}</>;
}

// spared tells whether a table is one that most machines have nothing for, and this one neither.
function spared(key: string, values: Map<string, { value?: unknown }>, missing: Map<string, { reason: string }>): boolean {
  const rare = looks[key]?.rare;
  if (!rare) return false;
  if (values.has(key)) return rowsOf(values.get(key)?.value).length === 0;
  return typeof rare === "string" && missing.get(key)?.reason === missing.get(rare)?.reason;
}

// BmcTag marks a value the BMC gave, in a group the operating system also fills.
function BmcTag() {
  return <span className="tag ml-1.5 font-normal">BMC</span>;
}

// TableSection is a table fact as a section of its own, its name as the section's title.
function TableSection({ fact, value, missing, off }: { fact: CatalogFact; value: unknown; missing?: string; off: readonly FirmwareOff[] }) {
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
      <FactTable fact={fact} value={value} off={off} bare />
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
// With volumes, a disk has what is on it under its row, and where that is mounted in a column.
export function FactTable({ fact, value, volumes, missing, off, first, bare }: { fact: CatalogFact; value: unknown; volumes?: unknown; missing?: string; off?: readonly FirmwareOff[]; first?: boolean; bare?: boolean }) {
  const { t, locale } = useT();
  const look = looks[fact.key] ?? {};
  const [all, setAll] = useState(false);
  const { at: line, stand } = useStand<HTMLButtonElement>();
  const [sort, setSort] = useState<{ key: string; down: boolean } | null>(look.first ? { key: look.first, down: true } : null);
  const [open, setOpen] = useState<number | null>(null);
  const given = rowsOf(value);
  const { columns, rowUnit } = tableColumns(fact);
  const trees = useMemo(() => new Map(volumes ? rowsOf(value).map((r) => [String(r.name), volumesUnder(volumes, String(r.name))]) : []), [value, volumes]);
  // A few partitions are in sight at once; with many disks each is opened on its own.
  const few = [...trees.values()].reduce((n, v) => n + v.length, 0) <= FEW;
  const [turned, setTurned] = useState<Set<string>>(new Set());
  const unfolded = (disk: string) => few !== turned.has(disk);
  const turn = (disk: string) =>
    setTurned((cur) => {
      const n = new Set(cur);
      if (!n.delete(disk)) n.add(disk);
      return n;
    });
  // A VLAN's number is its name: it stands at the left, as names do.
  const number = (type: string, key = "") => (type === "integer" || type === "number") && key !== "vlan";
  // A column nobody filled in (a BMC that gives no thresholds) is left out.
  // So is one that says in every row what the row is named by already (a slot and its locator).
  const same = (k: string) => k !== fact.identity && !!fact.identity && given.length > 1 && given.every((r) => r[k] === r[fact.identity!]);
  const filled = columns.filter((c) => c.key !== look.unfold && !same(c.key) && given.some((r) => r[c.key] !== null && r[c.key] !== undefined && r[c.key] !== ""));
  const shown: Shown[] = [];
  // Where some rows have a light before their word, the words of the others keep its place.
  const lit = new Set(filled.filter((c) => given.some((r) => toneOf(c.key, r[c.key]))).map((c) => c.key));
  const mounted: Extra = {
    key: "mounted", after: "size_bytes", label: (t) => t("factcol.mount"),
    cell: (r) => {
      const at = mounts(trees.get(String(r.name)) ?? []);
      // What is under the row says the same, with more.
      return at.length && !unfolded(String(r.name)) ? <span className="mono" title={at.join(", ")}>{at.slice(0, 3).join(", ")}{at.length > 3 ? ` +${at.length - 3}` : ""}</span> : "";
    },
  };
  const extras = [...(look.extra ?? []), ...([...trees.values()].some((v) => v.length) ? [mounted] : [])];
  for (const c of filled) {
    if (!look.hide?.includes(c.key)) shown.push({ key: c.key, label: look.label?.[c.key] ? t(look.label[c.key]!) : columnLabel(t, c.key), numeric: number(c.type, c.key), col: c });
    for (const x of extras) if (x.after === c.key) shown.push({ key: x.key, label: x.label(t), numeric: !!x.numeric, extra: x });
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
  useEffect(() => void reveal(marked.current), [hash]);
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
        // Smaller names on a phone, where four columns with a MAC address among them are as wide as
        // the pane.
        <ListBox of="" className="-mx-2.5 max-sm:[&_.mono]:text-[12px]">
          <table className="table table-fit">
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
                      trees.size > 0 && c.key === "name" ? (
                        <DiskName key={c.key} name={String(r.name)} any={!!trees.get(String(r.name))?.length} open={unfolded(String(r.name))} turn={turn} />
                      ) : look.none?.(r) && c.key === "size_bytes" ? (
                        <td key={c.key} className="num">
                          {t("look.none")}
                        </td>
                      ) : c.col ? (
                        <Cell key={c.key} row={r} col={c.col} rowUnit={rowUnit} numeric={c.numeric} lit={lit.has(c.key)} off={off?.length ? offRow(off, fact.key, c.key, r, given) : undefined} />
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
                  {unfolded(String(r.name)) && trees.get(String(r.name))?.map((v, n) => <VolumeRow key={`${v.name} ${n}`} v={v} shown={shown} />)}
                  {look.unfold && open === i && (
                    <tr>
                      <td colSpan={shown.length + 1} className="!p-0 !whitespace-normal">
                        <pre className="mono overflow-x-auto bg-panel-2 px-2.5 py-2.5 text-[12px] leading-[18px] text-ink-2">{String(r[look.unfold])}</pre>
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </ListBox>
      )}
      {given.length > ROWS && !deep && (
        <button ref={line} className="btn btn-quiet btn-sm mt-1.5 -mb-1 -ml-[9px]" onClick={() => (all && stand(), setAll((a) => !a))}>
          {all ? t("detail.rows.fewer") : t("detail.rows.all", { n: given.length })}
        </button>
      )}
    </div>
  );
}

// As many partitions as are in sight to begin with.
const FEW = 8;

// DiskName is the name of a disk with the press that opens what is on it.
function DiskName({ name, any, open, turn }: { name: string; any: boolean; open: boolean; turn: (disk: string) => void }) {
  const { t } = useT();
  return (
    <td>
      {any ? (
        // On the line the rest of the row is written on: centered, the name stood 2 px over it.
        <button type="button" className="-ml-1 inline-flex items-baseline gap-1 hover:text-ink" aria-expanded={open} aria-label={t("detail.volumes.of", { name })} onClick={() => turn(name)}>
          <ChevronRight size={14} aria-hidden="true" className={`flex-none translate-y-0.5 text-ink-3 transition-transform ${open ? "rotate-90" : ""}`} />
          <span className="mono">{name}</span>
        </button>
      ) : (
        // Under the names that have the press before them.
        <span className="mono pl-3.5">{name}</span>
      )}
    </td>
  );
}

// volumeType is what lsblk calls a volume, in words: part, lvm, crypt, raid1. One it has a word for
// that is not here keeps it; a file system straight on the disk has none.
function volumeType(t: Translate, type: string): string {
  if (type === "disk") return "";
  if (type === "part") return t("volume.part");
  if (type === "crypt") return t("volume.crypt");
  return type.replace(/^raid(\d+)$/, "RAID $1").replace(/^lvm$/, "LVM");
}

// VolumeRow is a partition or a volume in the columns of the disk it is on: its name, its size and
// where it is mounted, and in the first column of words what it is.
function VolumeRow({ v, shown }: { v: Volume; shown: Shown[] }) {
  const { t, locale } = useT();
  const what = [volumeType(t, v.type), v.fstype, v.label].filter(Boolean).join(" ");
  const words = shown.find((c) => c.key === "model")?.key;
  return (
    <tr className="text-ink-2">
      {shown.map((c) => (
        <td key={c.key} className={c.numeric ? "num tabular-nums" : ""}>
          {c.key === "name" ? (
            <span className="inline-flex items-baseline gap-2" style={{ paddingLeft: 14 + v.depth * 16 }}>
              <span data-drawing aria-hidden="true" className="h-2.5 w-2 flex-none -translate-y-[3px] border-b border-l border-line-2" />
              <span className="mono">{v.name}</span>
              {!words && what}
            </span>
          ) : c.key === words ? (
            what
          ) : c.key === "size_bytes" && v.size !== null ? (
            withUnit(locale, v.size, "bytes")
          ) : c.key === "mounted" ? (
            <span className="mono">{v.mount}</span>
          ) : null}
        </td>
      ))}
    </tr>
  );
}

function Cell({ row, col, rowUnit, numeric, lit, off }: { row: Row; col: S["CatalogColumn"]; rowUnit: boolean; numeric: boolean; lit?: boolean; off?: FirmwareOff }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const v = row[col.key];
  const text = isTime(v) ? formatTime(ctx, v, "long") : cellText(row, col, rowUnit, locale, t);
  // Long text (a message, a command line) wraps instead of making the table a mile wide.
  const long = typeof v === "string" && v.length > 60;
  // An address of many parts, as the UUID of a GPU, may take two lines between them. Where, is told: Firefox breaks none at a
  // hyphen between figures.
  const parted = typeof v === "string" && v.length > 30;
  const tone = toneOf(col.key, v);
  // A version that is not the wanted one is amber, and leads to the others of its model.
  if (off)
    return (
      <td>
        <Link to={firmwareOf(off)} title={wantsText(t, off)} className="hover:underline">
          <Toned tone="warn">
            <span className="mono">{text}</span>
          </Toned>
        </Link>
      </td>
    );
  return (
    <td className={`${numeric ? "num tabular-nums" : ""} ${long ? "min-w-[280px] !whitespace-normal py-1.5" : ""}`}>
      <Toned tone={tone}>
        <span className={`${isData(v) || (Array.isArray(v) && v.every(isData)) ? `mono ${parted ? "!whitespace-normal" : ""}` : ""} ${lit && !tone ? "pl-3.5" : ""}`}>
          {parted && isData(v)
            ? text.split(/(?<=[-:])/).map((part, i) => (
                <Fragment key={i}>
                  {i > 0 && <wbr />}
                  {part}
                </Fragment>
              ))
            : text || <span className="text-ink-3">-</span>}
        </span>
      </Toned>
    </td>
  );
}
