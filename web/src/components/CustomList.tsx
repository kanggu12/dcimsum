// The custom fields of a list: which of them are columns of it, and what it is narrowed to by them. Both are in the
// address, so that a link and a saved view have them. All of it is one sheet, with a line for each field: as filters of
// their own, twenty of them would fill the page over the list.
import { X } from "lucide-react";
import { useEffect, useState } from "react";
import { useT } from "../i18n";
import { columnsIn, filterText, filtersIn, sayFilter, validFor, waysOf, type CustomField, type Filter, type Target, type Way } from "../lib/custom";
import { CustomValue, useCustomFields } from "./Custom";
import { DateField } from "./Calendar";
import { Combo, useDebounced } from "./Fields";
import { Sheet } from "./Layer";
import { NumberIn } from "./NumberIn";
import { pressed } from "./Views";

export type CustomList = {
  fields: CustomField[];
  // known is false until it is read which fields there are: a list asked for before that would be asked for twice.
  known: boolean;
  columns: CustomField[];
  filters: Filter[];
  // asked are the filters as the API takes them.
  asked: string[];
  put: (key: string, f: Filter | null) => void;
  setColumns: (keys: string[]) => void;
};

// useCustomList reads them out of the address and writes them back.
export function useCustomList(target: Target, params: URLSearchParams, setParams: (p: URLSearchParams, o: { replace: boolean }) => void): CustomList {
  const { fields, known } = useCustomFields(target);
  const columns = columnsIn(params, fields);
  const filters = filtersIn(params, fields);
  const change = (do_: (p: URLSearchParams) => void) => {
    const next = new URLSearchParams(params);
    do_(next);
    next.delete("offset");
    setParams(next, { replace: true });
  };
  return {
    fields,
    // With nothing of theirs in the address there is nothing to wait for.
    known: known || (!params.has("field") && !params.has("cols") && !(params.get("sort") ?? "").includes("field.")),
    columns,
    filters,
    asked: filters.map(filterText),
    put: (key, f) =>
      change((p) => {
        // Those of fields that are gone go with the first change.
        const rest = filters.filter((x) => x.key !== key);
        p.delete("field");
        for (const x of f ? [...rest, f] : rest) p.append("field", filterText(x));
      }),
    setColumns: (keys) => change((p) => (keys.length ? p.set("cols", keys.join(",")) : p.delete("cols"))),
  };
}

// CustomPress is the way to the sheet, among the facts at the head of a list; nothing where there are no fields.
export function CustomPress({ list }: { list: CustomList }) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  if (!list.fields.length) return null;
  return (
    <>
      <button type="button" className={`tap ${pressed}`} aria-haspopup="dialog" onClick={() => setOpen(true)}>
        {t("custom.list")}
      </button>
      {open && <CustomSheet list={list} onClose={() => setOpen(false)} />}
    </>
  );
}

// CustomChips are the filters by custom fields that are on, each with its way out, under the other filters.
export function CustomChips({ list }: { list: CustomList }) {
  const { t, locale } = useT();
  if (!list.filters.length) return null;
  return (
    <div className="mb-3 flex flex-wrap gap-1.5">
      {list.filters.map((x, i) => {
        const f = list.fields.find((y) => y.key === x.key)!;
        const said = sayFilter(t, locale, f, x);
        return (
          <span key={i} className="tag max-w-full gap-1">
            <span className="truncate" title={said}>
              {said}
            </span>
            <button type="button" className="text-ink-3 hover:text-ink" onClick={() => list.put(x.key, null)} aria-label={t("custom.filter.drop", { name: f.name })}>
              <X size={12} />
            </button>
          </span>
        );
      })}
    </div>
  );
}

// CustomCell is a value in its column of a list, on one line.
export function CustomCell({ f, v }: { f: CustomField; v: unknown }) {
  return (
    <td className={`hidden max-w-[220px] truncate sm:table-cell ${f.kind === "number" ? "num" : ""}`}>
      {v === null || v === undefined ? <span className="text-ink-3">-</span> : <CustomValue f={f} v={v} short />}
    </td>
  );
}

function CustomSheet({ list, onClose }: { list: CustomList; onClose: () => void }) {
  const { t } = useT();
  // Ticked here at once: the address, which has them, follows a moment later.
  const [shown, setShown] = useState(() => list.columns.map((f) => f.key));
  const turn = (key: string) => {
    const next = shown.includes(key) ? shown.filter((k) => k !== key) : list.fields.map((x) => x.key).filter((k) => k === key || shown.includes(k));
    setShown(next);
    list.setColumns(next);
  };
  return (
    <Sheet
      title={t("custom.list")}
      onClose={onClose}
      width={560}
      footer={
        <>
          <span className="flex-1" />
          <button className="btn" onClick={onClose}>
            {t("action.done")}
          </button>
        </>
      }
    >
      <p className="mb-1 text-ink-2">{t("custom.list.hint")}</p>
      <div>
        {list.fields.map((f) => (
          <div key={f.key} className="grid gap-x-4 gap-y-2 border-b border-line-soft py-2.5 last:border-b-0 last:pb-0 sm:grid-cols-[180px_minmax(0,1fr)] sm:items-center">
            <label className="flex min-w-0 cursor-pointer items-center gap-2" title={f.name}>
              <input type="checkbox" className="check" checked={shown.includes(f.key)} onChange={() => turn(f.key)} aria-label={t("custom.column.of", { name: f.name })} />
              <span className="min-w-0 truncate font-medium">{f.name}</span>
            </label>
            <FilterLine f={f} filter={list.filters.find((x) => x.key === f.key)} onChange={(x) => list.put(f.key, x)} />
          </div>
        ))}
      </div>
    </Sheet>
  );
}

// FilterLine is what a list is narrowed to by one field. What there is to pick from is picked at once; anything else is
// how to compare, and what with, which goes to the list once it is something that can be asked.
function FilterLine({ f, filter, onChange }: { f: CustomField; filter?: Filter; onChange: (x: Filter | null) => void }) {
  const { t } = useT();
  const label = t("custom.filter.of", { name: f.name });
  const any = { value: "" as const, label: t("custom.filter.any") };
  const [way, setWay] = useState<Way | "">(filter?.way ?? "");
  const [value, setValue] = useState(filter?.value ?? "");
  const typed = useDebounced(value.trim(), 300);
  const now = filter ? filterText(filter) : "";
  // Taken away by its chip, or by another view, it is not on here either.
  const [last, setLast] = useState(now);
  useEffect(() => {
    if (now === last) return;
    setLast(now);
    setWay(filter?.way ?? "");
    setValue(filter?.value ?? "");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [now]);
  const send = (x: Filter | null) => {
    const next = x ? filterText(x) : "";
    if (next === now) return;
    setLast(next);
    onChange(x);
  };
  useEffect(() => {
    if (f.kind === "choice" || f.kind === "boolean" || !way || way === "empty" || way === "filled") return;
    if (validFor(f, typed)) send({ key: f.key, way, value: typed });
    else if (!typed && filter) send(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);

  if (f.kind === "choice" || f.kind === "boolean") {
    const each = f.kind === "boolean" ? [["true", t("yes")], ["false", t("no")]] : (f.choices ?? []).map((c) => [c, c]);
    // One that leaves a value out comes with a link alone.
    const not = filter?.way === "not" ? [{ value: `not:${filter.value}`, label: `${t("custom.filter.not")} ${filter.value}` }] : [];
    return (
      <Combo<string>
        label={label}
        value={!filter ? "" : filter.way === "is" ? `is:${filter.value}` : filter.way === "not" ? `not:${filter.value}` : filter.way}
        onChange={(v) => {
          const [w, ...rest] = v.split(":");
          send(v ? { key: f.key, way: w as Way, value: rest.join(":") } : null);
        }}
        options={[any, ...each.map(([v, l]) => ({ value: `is:${v}`, label: l! })), ...not, { value: "empty", label: t("custom.filter.empty"), rule: true }, { value: "filled", label: t("custom.filter.filled") }]}
      />
    );
  }
  const typing = way && way !== "empty" && way !== "filled";
  const pickWay = (w: Way | "") => {
    setWay(w);
    if (!w) return send(null);
    if (w === "empty" || w === "filled") return send({ key: f.key, way: w, value: "" });
    if (validFor(f, value)) send({ key: f.key, way: w, value: value.trim() });
    else send(null);
  };
  return (
    <div className="flex gap-2.5">
      <div className={typing ? "w-[120px] flex-none" : "min-w-0 flex-1"}>
        <Combo<Way | ""> label={label} value={way} onChange={pickWay} options={[any, ...waysOf(f.kind).map((w, i, all) => ({ value: w, label: t(`custom.filter.${w}`), rule: w === "empty" && i < all.length }))]} />
      </div>
      {typing && (
        <div className="min-w-0 flex-1">
          {f.kind === "date" ? (
            <DateField value={value} onChange={setValue} />
          ) : f.kind === "number" ? (
            <NumberIn label={label} unit={f.unit} step="any" value={value === "" ? null : Number(value)} onChange={(v) => setValue(v === null ? "" : String(v))} />
          ) : (
            <input className="field" aria-label={label} maxLength={200} value={value} onChange={(e) => setValue(e.target.value)} />
          )}
        </div>
      )}
    </div>
  );
}
