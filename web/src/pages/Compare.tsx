// Two to eight devices beside each other: what is recorded of them and what collection saw, a line
// for each thing, in the groups and words of a device's own pages. Which devices is in the address,
// so that a comparison can be sent as it is looked at. What is not like the others is marked with a
// sign and a shade; with many lines alike, only those that differ are shown to begin with.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ArrowLeftToLine, ChevronRight, X } from "lucide-react";
import { Fragment, type CSSProperties } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { useFieldNames, useFieldOf } from "../components/Custom";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { DevicePicker } from "../components/DevicePicker";
import { Fact } from "../components/Emphasis";
import { Toggle } from "../components/Fields";
import { HealthDot } from "../components/Health";
import { ListBox } from "../components/ListBox";
import { MoreMenu } from "../components/MoreMenu";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT, type Vars } from "../i18n";
import { sayValue } from "../lib/custom";
import { MOST, idsIn, onlyDiffering, whyNot, wordsOf, type Cell, type Line } from "../lib/compare";
import { factLabel, groupLabel, isData, useCatalog, valueText, withUnit, type CatalogFact } from "../lib/facts";
import { factOrder } from "./device/Facts";

export default function Compare() {
  const { t } = useT();
  const [params, setParams] = useSearchParams();
  const ids = idsIn(params.get("ids"));
  const catalog = useCatalog();
  const got = useQuery({
    queryKey: ["compare", ids],
    queryFn: () => call(api.GET("/devices/compare", { params: { query: { ids } } })),
    enabled: ids.length >= 2,
    // One device more or less changes a column, and the rest stays where it is.
    placeholderData: keepPreviousData,
  });
  const set = (next: number[], lines?: "all" | "differing") => {
    const p = new URLSearchParams(params);
    // The commas stay as they are: the address is read and sent by people.
    p.delete("ids");
    if (lines) p.set("lines", lines);
    const rest = p.toString();
    setParams(`ids=${next.join(",")}${rest ? `&${rest}` : ""}`, { replace: true });
  };
  const data = ids.length >= 2 && catalog.data ? got.data : undefined;
  const waiting = ids.length >= 2 && !data;
  const arrive = useArrive(!waiting);
  const error = got.error || catalog.error;
  const said = params.get("lines");
  const only = said ? said !== "all" : !!data && onlyDiffering(data.same, data.different);
  const lines = data?.rows.filter((r) => !only || r.differs) ?? [];
  // Those that are still there: the next one takes the place of one that was deleted.
  const there = data ? ids.filter((id) => !data.gone.includes(id)) : ids;
  const add = (width: string) => there.length < MOST && <DevicePicker className={width} value={null} placeholder={t("compare.add")} onChange={(id) => id && !there.includes(id) && set([...there, id])} />;
  return (
    <>
      <PageHead
        title={t("compare.title")}
        facts={
          waiting && !error ? (
            <SkText w={180} />
          ) : (
            data && (
              <>
                <Fact of="compare.facts" with={{ n: data.different }} />
                <Fact of="compare.same" with={{ n: data.same }} />
                {data.gone.length > 0 && <span className="text-ink-3">{t("compare.gone", { n: data.gone.length })}</span>}
              </>
            )
          )
        }
      />
      {error && !data ? (
        <ErrorNote error={error} retry={() => (got.refetch(), catalog.refetch())} />
      ) : ids.length < 2 || (data && data.devices.length < 2) ? (
        <div className="panel">
          <Empty
            of="compare"
            title={t("compare.pick")}
            action={
              <div className="flex w-full max-w-[280px] flex-col gap-3">
                {there.length > 0 && <One key={there[0]} id={there[0]!} onRemove={() => set([])} />}
                {add("w-full")}
                <Link to="/devices" className="btn justify-center">
                  {t("compare.list")}
                </Link>
              </div>
            }
          />
        </div>
      ) : (
        <>
          <div className="mb-3 flex min-h-[30px] flex-wrap items-center justify-between gap-3">
            <Toggle checked={only} onChange={(on) => set(ids, on ? "differing" : "all")} label={t("compare.only")} />
            {add("w-full sm:w-[240px]")}
          </div>
          <div className="panel overflow-clip">
            <ListBox>
              {waiting || !data ? (
                <table className="table">
                  <tbody>
                    <SkeletonRows cols={ids.length + 1} rows={14} />
                  </tbody>
                </table>
              ) : (
                <div className={arrive}>
                  <Sheet devices={data.devices} lines={lines} catalog={catalog.data!} ids={ids} set={set} />
                  {lines.length === 0 && (
                    <Empty
                      of={data.same > 0 ? "same" : "compare"}
                      title={data.same > 0 ? t("compare.alike", { n: data.same }) : t("compare.nothing")}
                      action={
                        data.rows.length > 0 ? (
                          <button className="btn" onClick={() => set(ids, "all")}>
                            {t("compare.show_all")}
                          </button>
                        ) : undefined
                      }
                    />
                  )}
                </div>
              )}
            </ListBox>
          </div>
        </>
      )}
    </>
  );
}

// One is the device of an address that has only one yet, over the field that adds the next.
function One({ id, onRemove }: { id: number; onRemove: () => void }) {
  return <DevicePicker value={id} clearable onChange={(v) => v === null && onRemove()} />;
}

// Sheet is the table itself. On a phone the name of a line stands over its values, so that two
// devices have the width of the window to themselves (styles/app.css, .compare).
function Sheet({ devices, lines, catalog, ids, set }: { devices: S["Device"][]; lines: Line[]; catalog: CatalogFact[]; ids: number[]; set: (ids: number[]) => void }) {
  const { t } = useT();
  const nameOf = useFieldNames();
  const kinds = new Map(catalog.map((c) => [c.key, c]));
  // The groups as the server has them in order, and within one the facts in the order of the
  // hardware tab.
  const groups = [...new Set(lines.map((r) => r.group))];
  const inGroup = (g: string) => {
    const own = lines.filter((r) => r.group === g);
    const at = new Map([...new Set(own.map((r) => r.key))].flatMap((k) => kinds.get(k) ?? []).sort((a, b) => Number(a.type === "table") - Number(b.type === "table") || factOrder(a, b)).map((f, i) => [f.key, i]));
    return own.map((r, i) => ({ r, i })).sort((a, b) => (at.get(a.r.key) ?? -1) - (at.get(b.r.key) ?? -1) || a.i - b.i).map(({ r }) => r);
  };
  return (
    <table className="compare" role="table" style={{ "--n": devices.length } as CSSProperties}>
      <thead role="rowgroup">
        <tr role="row">
          <th role="columnheader" scope="col">
            <span className="sr-only">{t("compare.line")}</span>
          </th>
          {devices.map((d, i) => (
            <th key={d.id} role="columnheader" scope="col">
              <div className="flex items-center gap-2">
                <HealthDot state={d.health} />
                <Link to={`/devices/${d.id}`} className="min-w-0 truncate text-[13px] font-semibold text-ink hover:underline">
                  {d.name}
                </Link>
                <MoreMenu
                  bare
                  label={t("compare.menu", { name: d.name })}
                  className="btn-quiet btn-icon btn-sm -my-1 ml-auto"
                  actions={[
                    ...(i > 0 ? [{ label: t("compare.first"), icon: ArrowLeftToLine, run: () => set([d.id, ...ids.filter((x) => x !== d.id)]) }] : []),
                    { label: t("compare.remove"), icon: X, run: () => set(ids.filter((x) => x !== d.id)) },
                  ]}
                />
              </div>
              <div className="mt-0.5 truncate text-ink-3">
                {d.rack_id ? (
                  <>
                    {d.room_name}
                    <ChevronRight size={12} className="mx-1 inline align-[-1px]" />
                    <span className="mono">
                      {d.rack_name}
                      {d.position_u != null && ` U${d.position_u}`}
                    </span>
                  </>
                ) : (
                  t("compare.unplaced")
                )}
              </div>
            </th>
          ))}
        </tr>
      </thead>
      {groups.map((g) => {
        const own = inGroup(g);
        return (
          <tbody key={g} role="rowgroup">
            <tr role="row" className="compare-group">
              <th role="rowheader" scope="rowgroup" colSpan={devices.length + 1}>
                <span>{g === "record" ? t("compare.record") : groupLabel(t, g)}</span>
              </th>
            </tr>
            {own.map((r, i) => {
              const fact = kinds.get(r.key);
              const part = r.part;
              return (
                <Fragment key={`${r.key} ${part ?? ""}`}>
                  {/* The name of a table over its parts, which are named by their place alone. */}
                  {part && r.key !== own[i - 1]?.key && factLabel(t, r.key) !== groupLabel(t, g) && (
                    <tr role="row" className="compare-table">
                      <th role="rowheader" scope="rowgroup" colSpan={devices.length + 1}>
                        <span>
                          {factLabel(t, r.key)}
                          <FromBMC fact={fact} />
                        </span>
                      </th>
                    </tr>
                  )}
                  <tr role="row">
                    <th role="rowheader" scope="row">
                      <span className={part && isData(part) && !/^\d+$/.test(part) ? "mono" : ""}>
                        {part ? atSlashes(partName(r.key, part)) : (nameOf(r.key) ?? label(r.key, t))}
                        {!part && <FromBMC fact={fact} />}
                      </span>
                    </th>
                    {r.cells.map((c, n) => (
                      <Value key={devices[n]!.id} line={r} cell={c} fact={fact} />
                    ))}
                  </tr>
                </Fragment>
              );
            })}
          </tbody>
        );
      })}
    </table>
  );
}

// partName is what a part is called by its place: a GPU has only a number there.
const partName = (key: string, part: string) => (key === "gpu.devices" ? `GPU ${part}` : part);

// atSlashes lets a path or the name of an image go on to the next line after a slash, and not in the
// middle of a word.
const atSlashes = (s: string) => s.split(/(?<=\/)/).flatMap((x, i) => (i ? [<wbr key={i} />, x] : [x]));

// FromBMC marks what the BMC alone says, in a group the operating system also fills.
function FromBMC({ fact }: { fact?: CatalogFact }) {
  return fact?.source === "bmc" && fact.group !== "bmc" ? <span className="tag ml-1.5 font-normal">BMC</span> : null;
}

// Value is one cell. The sign before what is not like the others says it without the shade.
function Value({ line, cell, fact }: { line: Line; cell: Cell; fact?: CatalogFact }) {
  const { t, locale } = useT();
  const measured = (n: number, unit: string) => withUnit(locale, n, unit);
  const own = useFieldOf()(line.key);
  const words = fact?.type === "table" ? wordsOf(line, cell, fact, locale, t) : null;
  // The whole of it, or only some of a part's words.
  const whole = cell.odd && !words?.some((w) => w.odd);
  let body;
  if (cell.why) body = <span className="text-ink-3">{whyNot(cell.why, t)}</span>;
  else if (words) {
    body = words.map((w) => (
      <span key={w.key} className={w.odd ? "font-medium text-ink" : "text-ink-2"}>
        {w.odd && <Odd />}
        {w.text}
      </span>
    ));
  } else {
    const text = own ? sayValue(t, locale, own, cell.value) : fact ? valueText(cell.value, fact.type, fact.unit, locale, t, fact.key) : recorded(line.key, cell.value, t, measured);
    body = <span className={isData(cell.value) ? "mono" : ""}>{text}</span>;
  }
  return (
    <td role="cell" data-odd={cell.odd || undefined}>
      {/* The sign stands before the first word, and what wraps starts beside it. */}
      <span className="flex">
        {whole && <Odd />}
        <span className="flex min-w-0 flex-wrap gap-x-2">{body}</span>
      </span>
    </td>
  );
}

function Odd() {
  const { t } = useT();
  return (
    <span className="mr-1 text-[15px] font-semibold text-accent" role="img" aria-label={t("compare.odd")} title={t("compare.odd")}>
      ≠
    </span>
  );
}

type T = (key: string, vars?: Vars) => string;

// label is the name of a field of the record, as the form of a device has it, or of a fact.
function label(key: string, t: T): string {
  const field = key.startsWith("record.") ? key.slice("record.".length) : "";
  if (!field) return factLabel(t, key);
  // What says how long it is looked after has the words of its own section.
  const life = { bought_on: "bought", warranty_ends: "warranty", support_contract: "contract", support_number: "contract_number" }[field];
  if (life) return t(`life.${life}`);
  if (field === "team") return t("teams.one");
  const named = { height_u: "height", weight_kg: "weight", collect_interval_min: "interval" }[field] ?? field;
  return t(`device.${named}`);
}

// recorded writes a value of the record in the words of the page.
function recorded(key: string, v: unknown, t: T, unit: (n: number, unit: string) => string): string {
  switch (key) {
    case "record.kind":
      return t(`kind.${String(v)}`);
    case "record.status":
      return t(`status.${String(v)}`);
    case "record.height_u":
      return `${String(v)}U`;
    case "record.weight_kg":
      return unit(Number(v), "kg");
    case "record.collect_interval_min":
      return t("compare.minutes", { n: Number(v) });
    case "record.bmc_protocol":
      return v === "auto" || v === "none" ? t(`device.bmc_protocol.${v}`) : v === "ipmi" ? "IPMI" : "Redfish";
    case "record.pdu_volts":
      return unit(Number(v), "volts");
    case "record.pdu_amps":
      return unit(Number(v), "amps");
    case "record.pdu_phases":
      return t(`device.pdu_phases.${String(v)}`);
  }
  if (typeof v === "boolean") return t(v ? "yes" : "no");
  return Array.isArray(v) ? v.join(", ") : String(v);
}
