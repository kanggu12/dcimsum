// The bills of a site or a room, a year on one form: a month is typed or taken away, and a column copied from a spreadsheet
// fills the months under the one it is pasted into. Only what was changed is sent, of every year that was looked at.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { useState } from "react";
import { api, call } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { EditSheet, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { inOrder } from "../../lib/text";
import { timeWriter } from "../../lib/writers";
import { thisMonth } from "../teams/months";
import { COLUMNS, digitsOf, lineOf, numberOf, pasted, same, tidy, wrong, type Line, type Lines } from "./typed";
import { choices, keyOf, ofPlace, type Place } from "./words";

export function BillsSheet({ places, from, currency, onClose }: { places: Place[]; from?: Place; currency: string; onClose: () => void }) {
  const { t, locale, tz } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const now = thisMonth(tz);
  const [key, setKey] = useState(keyOf(from ?? places[0]!));
  const place = places.find((p) => keyOf(p) === key) ?? places[0]!;
  // The bills of a year come with the one before: in January the year to type is the last.
  const [year, setYear] = useState(Number(now.slice(0, 4)) - (now.endsWith("-01") ? 1 : 0));
  // What was typed, of any year, over what is stored.
  const [typed, setTyped] = useState<Lines>({});
  const bills = useQuery({ queryKey: ["energy-bills", key], queryFn: () => call(api.GET("/energy/bills", { params: { query: { site: place.kind === "site" ? place.site_id : undefined, room: place.kind === "room" ? place.room_id : undefined } } })) });
  // The versions are those of what was on the form when a month was typed: a bill somebody else wrote since is not
  // written over unseen.
  const [versions, setVersions] = useState<Record<string, number>>({});
  const stored = (m: string) => bills.data?.items.find((b) => b.month === m);
  const line = (m: string): Line => typed[m] ?? lineOf(stored(m), digits);
  const months = Array.from({ length: 12 }, (_, i) => `${year}-${String(i + 1).padStart(2, "0")}`).filter((m) => m <= now);
  // Cents where one of the year has them, in a currency that has none or none that is said.
  const digits = Math.max(digitsOf(currency), months.some((m) => (stored(m)?.cost ?? 0) % 1) ? 2 : 0);
  const changed = Object.keys(typed)
    .filter((m) => !same(typed[m]!, lineOf(stored(m))))
    .sort(inOrder);
  const put = (lines: Lines) => {
    setVersions((v) => ({ ...Object.fromEntries(Object.keys(lines).map((m) => [m, stored(m)?.version ?? 0])), ...v }));
    setTyped((x) => ({ ...x, ...lines }));
  };
  const state = useSave({
    // Kept after somebody else's change, the months are written whatever is there.
    run: (over) =>
      call(
        api.PUT("/energy/bills", {
          body: { ...ofPlace(place), bills: changed.map((m) => ({ month: m, kwh: numberOf(typed[m]!.kwh), cost: numberOf(typed[m]!.cost), note: typed[m]!.note.trim(), version: over ? undefined : (versions[m] ?? 0) })) },
        }),
      ),
    done: () => {
      toast(t("energy.bills.saved"));
      for (const k of ["energy", "energy-bills"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field, code) => (field.endsWith(".kwh") && code === "required" ? t("energy.bills.error.kwh") : field.endsWith(".month") && code === "changed" ? t("energy.bills.error.month") : undefined),
  });
  const bad = changed.some((m) => Object.values(wrong(typed[m]!)).some(Boolean));
  return (
    <EditSheet
      title={t("energy.bills")}
      onClose={onClose}
      dirty={changed.length > 0}
      state={state}
      canSave={!!bills.data && !bad}
      creating={false}
      width={640}
      head={(leave) => (
        <div className="mb-4 flex flex-wrap items-end gap-x-4 gap-y-3">
          <Field label={t("energy.place")} className="min-w-[200px] flex-1">
            {(id) => (
              <Combo<string>
                id={id}
                value={key}
                options={choices(t, places)}
                onChange={(v) =>
                  leave(() => {
                    setKey(v);
                    setTyped({});
                    setVersions({});
                  })
                }
              />
            )}
          </Field>
          <span role="group" aria-label={t("energy.bills.year")} className="flex h-[30px] items-center gap-1">
            <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => setYear(year - 1)} aria-label={t("energy.bills.before")} title={t("energy.bills.before")}>
              <ChevronLeft size={14} />
            </button>
            <span className="min-w-[52px] text-center tabular-nums">{year}</span>
            <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={year >= Number(now.slice(0, 4))} onClick={() => setYear(year + 1)} aria-label={t("energy.bills.after")} title={t("energy.bills.after")}>
              <ChevronRight size={14} />
            </button>
          </span>
        </div>
      )}
    >
      {bills.error && !bills.data ? (
        <ErrorNote error={bills.error} retry={() => bills.refetch()} />
      ) : (
        <div role="table" aria-label={t("energy.bills")} className="grid grid-cols-[64px_minmax(0,1fr)_minmax(0,1fr)] items-center gap-x-2.5 gap-y-2 sm:grid-cols-[72px_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.3fr)]">
          <div role="row" className="contents text-ink-2">
            <span role="columnheader">{t("energy.bills.month")}</span>
            <span role="columnheader">{t("energy.bills.energy")}</span>
            <span role="columnheader">{currency ? `${t("energy.bills.cost")} (${currency})` : t("energy.bills.cost")}</span>
            <span role="columnheader" className="max-sm:hidden">
              {t("energy.bills.note")}
            </span>
          </div>
          {months.map((m) => {
            const l = line(m);
            const off = typed[m] ? wrong(l) : { kwh: false, cost: false };
            const at = changed.indexOf(m);
            const problem = at < 0 ? undefined : (state.fe(`bills[${at}].kwh`) ?? state.fe(`bills[${at}].month`));
            const name = timeWriter(locale, { month: "long" }).format(new Date(year, Number(m.slice(5)) - 1, 1));
            return (
              <div role="row" key={m} className="contents">
                <span role="rowheader" className="text-ink-2">
                  {timeWriter(locale, { month: "short" }).format(new Date(year, Number(m.slice(5)) - 1, 1))}
                </span>
                {COLUMNS.map((c) => (
                  <span role="cell" key={c} className={c === "note" ? "max-sm:col-span-2 max-sm:col-start-2 max-sm:mb-2" : ""}>
                    <input
                      className={c === "note" ? "field sm:placeholder:text-transparent" : "field mono text-right"}
                      inputMode={c === "note" ? undefined : "decimal"}
                      autoComplete="off"
                      spellCheck={false}
                      maxLength={c === "note" ? 500 : 24}
                      // On a phone it stands under the other two, and says itself what it is.
                      placeholder={c === "note" ? t("energy.bills.note") : undefined}
                      aria-label={`${name}, ${t(c === "kwh" ? "energy.bills.energy" : `energy.bills.${c}`)}`}
                      aria-invalid={(c !== "note" && off[c]) || (c === "kwh" && !!problem) || undefined}
                      disabled={!bills.data}
                      value={l[c]}
                      onChange={(e) => put({ [m]: { ...l, [c]: e.target.value } })}
                      onBlur={() => typed[m] && put({ [m]: tidy(l, digits) })}
                      onPaste={(e) => {
                        const lines = pasted(e.clipboardData.getData("text/plain"), months, line, m, c);
                        if (!lines) return;
                        e.preventDefault();
                        put(Object.fromEntries(Object.entries(lines).map(([k, x]) => [k, tidy(x, digits)])));
                      }}
                    />
                  </span>
                ))}
                {problem && <span className="error-text col-span-full !mt-0 pl-[74px]">{problem}</span>}
              </div>
            );
          })}
        </div>
      )}
      <p className="hint mt-3">{t("energy.bills.paste")}</p>
    </EditSheet>
  );
}
