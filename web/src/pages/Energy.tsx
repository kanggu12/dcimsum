// The energy of each month: what the IT equipment took and what the whole facility did, the PUE, the cost and the carbon
// dioxide, of everything, of a site or of a room. The month and the place live in the address, so that they can be sent, and
// one sheet of paper has a month of them all. Where the facility's figure is from is said here too: meters that are read, or
// the bills.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Download, Gauge, Printer, ReceiptText } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { ErrorNote, PageHead } from "../components/Bits";
import { fileHref } from "../components/DevicesFile";
import { Fact } from "../components/Emphasis";
import { Segmented } from "../components/Fields";
import { MoreMenu } from "../components/MoreMenu";
import { NothingYet } from "../components/NothingYet";
import { SkText } from "../components/Skeleton";
import { monthYear } from "../components/WarrantyMonths";
import { useT } from "../i18n";
import { LOW, useMatch } from "../lib/match";
import { mayAt } from "../lib/where";
import { PowerTabs } from "./chain/PowerTabs";
import { useChain } from "./chain/parts";
import { BarNames, Bars } from "./energy/Bars";
import { BillsSheet } from "./energy/BillsSheet";
import { Figures, told } from "./energy/Figures";
import { MetersSheet } from "./energy/MetersSheet";
import { Paper } from "./energy/Paper";
import { Places } from "./energy/Places";
import { anyKnown, firstMonth, keyOf, kwhText, moneyText, nameOf, pueText, shownPlaces, windowOf } from "./energy/words";
import { stepMonth, thisMonth } from "./teams/months";

export default function Energy({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t, locale, tz } = ctx;
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState<"bills" | "meters" | "paper" | null>(null);
  const low = useMatch(LOW);
  const now = thisMonth(tz);
  const given = params.get("month") ?? "";
  const asked = /^\d{4}-(0[1-9]|1[0-2])$/.test(given) && given <= now ? given : "";
  // The twelve months that the one picked is among.
  const to = windowOf(asked || now, now);
  const q = useQuery({ ...ask.energy(to === now ? "" : to), placeholderData: keepPreviousData });
  const chain = useChain(0);
  const report = q.data;
  const places = report ? shownPlaces(report.places) : [];
  const place = places.find((p) => keyOf(p) === params.get("place")) ?? places[0];
  const month = asked || firstMonth(places[0]?.months ?? []) || now;
  const of = place?.months.find((m) => m.month === month);
  // A column of money where the settings have a price, or a bill of these months a cost.
  const costs = !!report && (report.price != null || report.places.some((p) => p.months.some((m) => m.cost != null)));
  const view = params.get("view") === "places" ? "places" : "months";

  const update = (changes: Record<string, string | null>) =>
    setParams(
      (p) => {
        const next = new URLSearchParams(p);
        for (const [k, v] of Object.entries(changes)) {
          if (v) next.set(k, v);
          else next.delete(k);
        }
        return next;
      },
      { replace: true, preventScrollReset: true },
    );
  // Whose energy this person may say something of: the sites and the rooms they are an operator of.
  const mine = places.filter((p) => (p.kind === "site" ? mayAt(me, "operator", { site_id: p.site_id }) : p.kind === "room" && mayAt(me, "operator", { room_id: p.room_id })));
  // Nothing measured and no bill in the months the page opens with.
  const nothing = !!report && !asked && !places.some((p) => p.months.some(anyKnown));
  // Nothing says yet what a facility took: the way to say it leads.
  const unknown = !!report && !report.places.some((p) => p.meters || p.months_known);
  const all = places[0];
  // With no device yet, that is what comes first.
  const overview = useQuery({ ...ask.overview(), enabled: nothing });

  const file = (format: string) => {
    const a = document.createElement("a");
    a.href = fileHref("/energy/export", { from: report!.from, to: report!.to, format });
    a.download = "";
    a.click();
  };
  const steps = (
    <span className="ml-auto flex items-center gap-1">
      <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => update({ month: stepMonth(month, -1) })} aria-label={t("teams.use.before")} title={t("teams.use.before")}>
        <ChevronLeft size={14} />
      </button>
      <span className="min-w-[104px] text-center">{monthYear(month, locale)}</span>
      <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={month >= now} onClick={() => update({ month: stepMonth(month, 1) })} aria-label={t("teams.use.after")} title={t("teams.use.after")}>
        <ChevronRight size={14} />
      </button>
    </span>
  );
  const fades = q.isPlaceholderData ? "opacity-60 transition-opacity" : "";
  return (
    <>
      <PageHead
        title={t("chain.title")}
        facts={
          all && report ? (
            !nothing && (
              <>
                <span>{t("energy.span", { from: monthYear(report.from, locale), to: monthYear(report.to, locale) })}</span>
                {all.total_kwh > 0 && <Fact of="energy.total" with={{ kwh: kwhText(locale, all.total_kwh) }} />}
                {/* Of all the months that the energy is of, or of none: one hour of them said it of a year. */}
                {all.pue != null && all.months.every((m) => m.pue != null || !anyKnown(m)) && <Fact of="energy.total.pue" with={{ pue: pueText(locale, all.pue) }} />}
                {all.cost != null && <span className="fact"><b>{moneyText(locale, all.cost, report.currency)}</b></span>}
              </>
            )
          ) : (
            !q.error && <SkText w={300} />
          )
        }
        actions={
          report && (
            <>
              {!nothing && (
                <>
                  <button className="btn" disabled={!of} onClick={() => setOpen("paper")}>
                    <Printer size={14} /> {t("energy.print")}
                  </button>
                  <MoreMenu label={t("teams.use.file")} icon={Download} bare="phone" actions={[{ label: "Excel (.xlsx)", icon: Download, run: () => file("xlsx") }, { label: "CSV (.csv)", icon: Download, run: () => file("csv") }]} />
                </>
              )}
              {mine.length > 0 && (
                <>
                  <button className="btn" onClick={() => setOpen("bills")}>
                    <ReceiptText size={14} /> {t("energy.bills")}
                  </button>
                  <button className={`btn ${unknown ? "btn-primary" : ""}`} onClick={() => setOpen("meters")}>
                    <Gauge size={14} /> {t("energy.meters")}
                  </button>
                </>
              )}
            </>
          )
        }
      />
      <PowerTabs whole={chain.data} />
      {q.error && !report ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : nothing ? (
        <div className="panel">
          {overview.data && <NothingYet me={me} devices={overview.data.devices} words={t("energy.none")} />}
        </div>
      ) : (
        <>
          {/* Beside each other where there is room for both, and one of the two where there is not: the places grow. */}
          {places.length > 1 && (
            <div className="mb-3 lg:hidden">
              <Segmented label={t("energy.view")} value={view} options={[{ value: "months", label: t("energy.view.months") }, { value: "places", label: t("energy.view.places") }]} onChange={(v) => update({ view: v === "places" ? v : null })} />
            </div>
          )}
          <div className={places.length === 1 ? "" : "grid gap-4 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]"}>
            <section className={`panel min-w-0 ${view === "places" && places.length > 1 ? "max-lg:hidden" : ""}`} aria-label={t("energy.chart")}>
              <div className="pane-head flex-wrap gap-x-5 gap-y-1.5">
                <h2 className="min-w-0 truncate">{place ? nameOf(t, place) : <SkText w={120} />}</h2>
                {steps}
              </div>
              <div className={`px-4 pt-1 pb-4 sm:px-5 ${fades}`}>
                <Figures list={told(ctx, of ?? EMPTY, report ?? NONE, costs)} waits={report ? undefined : <SkText w={90} className="my-[11px]" />} />
                <div className="mt-5">
                  <Bars months={place?.months ?? []} chosen={month} onPick={(m) => update({ month: m })} height={low ? 210 : 280} />
                </div>
                <div className="mt-3 min-h-5">{place && <BarNames months={place.months} />}</div>
              </div>
            </section>
            {places.length !== 1 && (
              <section className={`panel min-w-0 overflow-clip ${view === "places" ? "" : "max-lg:hidden"} ${fades}`} aria-label={t("energy.table")}>
                <div className="pane-head flex-wrap gap-x-5 gap-y-1.5">
                  <h2>{t("energy.view.places")}</h2>
                  <span className="text-ink-3 max-lg:hidden">{monthYear(month, locale)}</span>
                  <span className="ml-auto lg:hidden">{steps}</span>
                </div>
                <Places places={places} month={month} chosen={place ? keyOf(place) : ""} report={report} costs={costs} onPick={(key) => update({ place: key === keyOf(places[0]!) ? null : key, view: null })} />
              </section>
            )}
          </div>
        </>
      )}
      {open === "bills" && report && <BillsSheet places={mine} from={place && mine.includes(place) ? place : undefined} currency={report.currency ?? ""} onClose={() => setOpen(null)} />}
      {open === "meters" && report && <MetersSheet me={me} places={mine} from={place && mine.includes(place) ? place : undefined} onClose={() => setOpen(null)} />}
      {open === "paper" && report && place && of && <Paper report={report} places={places} place={place} month={month} now={now} costs={costs} onClose={() => setOpen(null)} />}
    </>
  );
}

// What the figures are drawn of while the answer is not there: as many of them, with nothing in them.
const EMPTY = { month: "", it_kwh: 0, hours: 0, hours_of: 0, total_kwh: 0 };
const NONE = { from: "", to: "", zone: "", places: [] };
