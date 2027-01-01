// How dependable the devices were: for how much of the time they were there and what is left of what they may be down for,
// how long it took until somebody knew of an issue and until it was over, month by month, place by place, and what the time
// down was made of. All of it is of the time and the place that are chosen over it, which live in the address bar.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Download, Printer, SlidersHorizontal } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { ErrorNote, PageHead } from "../components/Bits";
import { fileHref } from "../components/DevicesFile";
import { Fact } from "../components/Emphasis";
import { Combo, Segmented, Toggle, type Option } from "../components/Fields";
import { can } from "../components/Header";
import { MoreMenu } from "../components/MoreMenu";
import { NothingYet } from "../components/NothingYet";
import { SkText } from "../components/Skeleton";
import { monthYear } from "../components/WarrantyMonths";
import { formatNumber, useT } from "../i18n";
import { LOW, useMatch } from "../lib/match";
import { dateText } from "../lib/writers";
import { Figures } from "./reliability/Figures";
import { MonthNames, Months } from "./reliability/Months";
import { Paper } from "./reliability/Paper";
import { Places, StripNames } from "./reliability/Places";
import { RulesSheet } from "./reliability/Rules";
import { Worst, views, type View } from "./reliability/Worst";
import { kept, keyOfScope, lastShown, shownPlaces, type Scope } from "./reliability/words";
import { stepMonth, thisMonth } from "./teams/months";

type Span = "30" | "90" | "year" | "month";
const kinds = ["server", "switch", "storage", "pdu", "ups", "cooling", "sensor", "other"] as const;

export default function Reliability({ me }: { me: S["Me"] }) {
  const { t, locale, tz } = useT();
  const [params, setParams] = useSearchParams();
  const low = useMatch(LOW);
  const tall = useMatch("(min-width: 1280px) and (min-height: 1180px)");
  const [open, setOpen] = useState<"rules" | "paper" | null>(null);
  const get = (k: string) => params.get(k) ?? "";
  const now = thisMonth(tz);
  const given = get("month");
  const month = /^\d{4}-(0[1-9]|1[0-2])$/.test(given) && given <= now ? given : "";
  const span: Span = month ? "month" : get("span") === "90" ? "90" : get("span") === "year" ? "year" : "30";
  const number = (k: string) => Math.max(0, Math.floor(Number(get(k))) || 0);
  const scope: Scope = { site: number("site"), room: number("room"), team: number("team") };
  const kind = kinds.find((k) => k === get("kind"));
  const level = get("level") === "all" ? ("all" as const) : undefined;
  const view: View = views.find((v) => v === get("list")) ?? "outages";

  const time = span === "month" ? { month } : span === "year" ? { month: now, months: 12 } : { days: Number(span) };
  const wide = { ...time, kind, level };
  const chosen = keyOfScope(scope);
  const q = useQuery({ ...ask.reliability({ ...wide, site: scope.site || undefined, room: scope.room || undefined, team: scope.team || undefined }), placeholderData: keepPreviousData });
  // The table has every place, also while one of them is looked at.
  const whole = useQuery({ ...ask.reliability(wide), placeholderData: keepPreviousData });
  // The twelve months of the graph stay where they are when one of them is picked.
  const year = useQuery({ ...ask.reliability({ month: lastShown(month || now, now), months: 12, kind, level, site: scope.site || undefined, room: scope.room || undefined, team: scope.team || undefined }), placeholderData: keepPreviousData });
  const report = q.data;
  const nothing = !!report && !report.since;
  const overview = useQuery({ ...ask.overview(), enabled: nothing });
  const rooms = useQuery(ask.rooms()).data?.items ?? [];
  const teams = useQuery(ask.teams()).data?.items ?? [];

  const update = (changes: Record<string, string | number | null>) =>
    setParams(
      (p) => {
        const next = new URLSearchParams(p);
        for (const [k, v] of Object.entries(changes)) {
          if (v) next.set(k, String(v));
          else next.delete(k);
        }
        return next;
      },
      { replace: true, preventScrollReset: true },
    );
  const goTo = (key: string) => {
    const [of, id] = key.split(":");
    update({ site: of === "site" ? id! : null, room: of === "room" ? id! : null, team: of === "team" ? id! : null });
  };
  const setSpan = (v: Span) => update({ span: v === "90" || v === "year" ? v : null, month: v === "month" ? stepMonth(now, -1) : null });

  const sites = [...new Map(rooms.map((r) => [r.site_id, r.site_name])).entries()];
  const options: Option<string>[] = [
    { value: "", label: t("reliability.all") },
    ...(sites.length > 1 ? sites.map(([id, name]) => ({ value: `site:${id}`, label: name, text: name })) : []),
    ...rooms.map((r, i) => ({ value: `room:${r.id}`, label: r.name, text: r.name, hint: r.site_name, rule: i === 0 && sites.length > 1 })),
    ...teams.map((x, i) => ({ value: `team:${x.id}`, label: t("where.team", { name: x.name }), text: x.name, rule: i === 0 })),
  ];
  const of = options.find((o) => o.value === chosen);
  const ofText = !chosen ? t("reliability.all") : typeof of?.label === "string" ? of.label : t("views.gone");
  if (chosen && !of) options.push({ value: chosen, label: t("views.gone") });
  const day = (at: string, before = 0) => dateText(locale, new Date(new Date(at).getTime() - before), report?.zone || tz);
  const spanText = !report ? "" : span === "month" ? monthYear(month, locale) : `${day(report.from)} ~ ${day(report.until)}`;

  const file = (sheet: string, format: string) => {
    const a = document.createElement("a");
    a.href = fileHref("/reliability/export", { ...wide, site: scope.site, room: scope.room, team: scope.team, sheet, format });
    a.download = "";
    a.click();
  };
  const files = [
    { label: "Excel (.xlsx)", icon: Download, run: () => file("", "xlsx") },
    { label: t("reliability.file.places"), icon: Download, run: () => file("places", "csv") },
    { label: t("reliability.file.outages"), icon: Download, run: () => file("outages", "csv") },
  ];
  const fades = q.isPlaceholderData ? "opacity-60 transition-opacity" : "";
  return (
    <>
      <PageHead
        title={t("reliability.title")}
        facts={
          report ? (
            !nothing && (
              <>
                <span>{spanText}</span>
                <Fact of="reliability.n_devices" with={{ n: formatNumber(locale, report.all.devices) }} />
                {report.unread > 0 && !chosen && <Fact of="reliability.unread" with={{ n: formatNumber(locale, report.unread) }} />}
                {report.filling && <span>{t("reliability.filling")}</span>}
              </>
            )
          ) : (
            !q.error && <SkText w={260} />
          )
        }
        actions={
          <>
            {!nothing && (
              <>
                <button className="btn" disabled={!report} onClick={() => setOpen("paper")}>
                  <Printer size={14} /> {t("energy.print")}
                </button>
                <MoreMenu label={t("teams.use.file")} icon={Download} bare="phone" actions={files} />
              </>
            )}
            {can(me, "operator") && (
              <button className="btn" onClick={() => setOpen("rules")}>
                <SlidersHorizontal size={14} /> {t("reliability.rules")}
              </button>
            )}
          </>
        }
      />
      {q.error && !report ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : nothing ? (
        <div className="panel">{overview.data && <NothingYet me={me} devices={overview.data.devices} words={t("reliability.none")} />}</div>
      ) : (
        <>
          <div className="mb-3 flex flex-wrap items-center gap-x-5 gap-y-2.5">
            <Segmented<Span> label={t("reliability.span")} value={span} onChange={setSpan} options={(["30", "90", "year", "month"] as const).map((v) => ({ value: v, label: t(`reliability.span.${v}`) }))} />
            {span === "month" && (
              <span className="flex items-center gap-1">
                <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => update({ month: stepMonth(month, -1) })} aria-label={t("teams.use.before")} title={t("teams.use.before")}>
                  <ChevronLeft size={14} />
                </button>
                <span className="min-w-[104px] text-center">{monthYear(month, locale)}</span>
                <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={month >= now} onClick={() => update({ month: stepMonth(month, 1) })} aria-label={t("teams.use.after")} title={t("teams.use.after")}>
                  <ChevronRight size={14} />
                </button>
              </span>
            )}
            <span className="grid basis-full grid-cols-2 items-center gap-2.5 sm:ml-auto sm:flex sm:basis-auto sm:gap-x-4">
              <span className="min-w-0 sm:w-[190px]">
                <Combo<string> label={t("teams.filter.place")} value={chosen} onChange={goTo} options={options} />
              </span>
              <span className="min-w-0 sm:w-[150px]">
                <Combo<string> label={t("reliability.kind")} value={kind ?? ""} onChange={(v) => update({ kind: v || null })} options={[{ value: "", label: t("reliability.kind.any") }, ...kinds.map((k) => ({ value: k, label: t(`kind.${k}`) }))]} />
              </span>
              <Toggle checked={level === "all"} onChange={(v) => update({ level: v ? "all" : null })} label={t("reliability.with_warnings")} />
            </span>
          </div>
          <div className="grid gap-4">
            <section className={`panel px-4 pt-[15px] pb-4 sm:px-5 xl:pb-5 ${fades}`} data-lit={report && kept(report.all) === false ? "bad" : undefined} aria-label={t("reliability.figures")}>
              <Figures report={report} waits={<SkText w={90} className="my-[11px]" />} />
            </section>
            <div className="grid gap-4 xl:grid-cols-2">
              <section className="panel min-w-0" aria-label={t("reliability.months")}>
                <div className="pane-head flex-wrap gap-x-4 gap-y-1">
                  <h2 className="min-w-0 truncate">{t("reliability.months")}</h2>
                  {chosen && <span className="min-w-0 truncate text-ink-3">{ofText}</span>}
                </div>
                <div className={`px-4 pt-1 pb-4 sm:px-5 ${year.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                  <Months months={year.data?.months ?? []} chosen={month} onPick={(m) => update({ month: m === month ? null : m, span: null })} height={low ? 210 : tall ? 360 : 260} />
                  <div className="mt-3 min-h-5">{year.data && <MonthNames months={year.data.months} />}</div>
                </div>
              </section>
              <section className={`panel min-w-0 overflow-clip ${whole.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`} aria-label={t("reliability.places")}>
                <div className="pane-head flex-wrap gap-x-5 gap-y-1">
                  <h2>{t("reliability.places")}</h2>
                  <span className="ml-auto">{whole.data && <StripNames report={whole.data} places={shownPlaces(whole.data.places)} />}</span>
                </div>
                <Places report={whole.data} places={shownPlaces(whole.data?.places ?? [])} chosen={chosen} onPick={(p) => goTo(p && `${p.kind}:${p.id}` !== chosen ? `${p.kind}:${p.id}` : "")} />
              </section>
            </div>
            <div className={fades}>
              <Worst report={report} view={view} operator={can(me, "operator")} onView={(v) => update({ list: v === "outages" ? null : v })} />
            </div>
          </div>
        </>
      )}
      {open === "rules" && <RulesSheet me={me} onClose={() => setOpen(null)} />}
      {open === "paper" && report && <Paper report={report} of={ofText} span={spanText} places={chosen ? [] : shownPlaces(report.places)} onClose={() => setOpen(null)} />}
    </>
  );
}
