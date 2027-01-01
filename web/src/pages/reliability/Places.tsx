// Every place and team with how it did: for how much of the time its devices were there, and a strip with a part for each
// day or month of the time, in which the days that missed the target stand out.
import { Swatch } from "../../components/Chart";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows } from "../../components/Skeleton";
import { formatNumber, useT } from "../../i18n";
import { dateText } from "../../lib/writers";
import { monthYear } from "../../components/WarrantyMonths";
import { thisMonth } from "../teams/months";
import { kept, keyOf, shareText, spanText, targetText, type Numbers, type Place, type Report } from "./words";

export function Places({ report, places, chosen, onPick }: { report?: Report; places: Place[]; chosen: string; onPick: (p: Place | null) => void }) {
  const { t, locale } = useT();
  const teams = places.filter((p) => p.kind === "team");
  const rooms = places.filter((p) => p.kind !== "team");
  const sites = rooms.some((p) => p.kind === "site");
  const row = (p: Place | null, n: Numbers, parts: (number | null)[], name: string, inside = false) => {
    const key = p ? keyOf(p) : "";
    const pick = () => onPick(p);
    return (
      <tr key={key || "all"} aria-selected={key === chosen} className="cursor-default" tabIndex={0} onClick={pick} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && pick()}>
        <td className={inside ? "" : "font-medium"}>
          <span className={`block max-w-[180px] truncate max-sm:mt-1.5 2xl:max-w-[260px] ${inside ? "pl-4" : ""}`}>{name}</span>
          {/* On a phone, where there is no column for it, under the name. */}
          <span className="mt-1 mb-2 block sm:hidden">
            <PartStrip parts={parts} report={report!} target={n.target} />
          </span>
        </td>
        <td className={`num ${kept(n) === false ? "text-[var(--bad)]" : ""}`}>{shareText(locale, n.availability) ?? <span className="text-ink-3">-</span>}</td>
        <td className="w-full max-sm:hidden">
          <PartStrip parts={parts} report={report!} target={n.target} />
        </td>
        <td className="num hidden text-ink-2 sm:table-cell">{targetText(locale, n.target)}</td>
        <td className="num hidden min-[1800px]:table-cell">{n.repair ? spanText(locale, n.repair.mean_s) : <span className="text-ink-3">-</span>}</td>
        <td className="num">{formatNumber(locale, n.issues)}</td>
      </tr>
    );
  };
  return (
    <ListBox of="reliability">
      <table className="table">
        <thead>
          <tr>
            <th>{t("reliability.place")}</th>
            <th className="num">{t("reliability.availability")}</th>
            <th className="max-sm:hidden">{t(report?.part_of === "month" ? "reliability.by_month" : "reliability.by_day")}</th>
            <th className="num hidden sm:table-cell">{t("reliability.goal")}</th>
            <th className="num hidden min-[1800px]:table-cell">MTTR</th>
            <th className="num">{t("reliability.issues")}</th>
          </tr>
        </thead>
        <tbody>
          {!report && <SkeletonRows rows={6} cols={["", "num", "max-sm:hidden", "num hidden sm:table-cell", "num"]} />}
          {report && (
            <>
              {row(null, report.all, report.parts, t("reliability.all"))}
              {rooms.map((p) => row(p, p, p.parts, p.name, sites && p.kind === "room"))}
              {teams.map((p) => row(p, p, p.parts, t("where.team", { name: p.name })))}
            </>
          )}
        </tbody>
      </table>
    </ListBox>
  );
}

// What a day or a month came to: nothing down, something down that the target lets be, more than that, or not watched.
const STATES = ["up", "within", "missed", "none"] as const;
type State = (typeof STATES)[number];
const stateOf = (v: number | null, target: number): State => (v == null ? "none" : v >= 100 ? "up" : v >= target ? "within" : "missed");
const PAINT: Record<State, string> = { up: "color-mix(in oklab, var(--fine) 46%, transparent)", within: "var(--data)", missed: "var(--bad-dot)", none: "var(--track)" };

// StripNames are what the colours of the strips are, those that there are.
export function StripNames({ report, places }: { report: Report; places: Place[] }) {
  const { t } = useT();
  const seen = new Set([...report.parts.map((v) => stateOf(v, report.all.target)), ...places.flatMap((p) => p.parts.map((v) => stateOf(v, p.target)))]);
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">
      {STATES.filter((s) => seen.has(s)).map((s) => (
        <li key={s} className="flex items-center gap-2">
          <Swatch colour={PAINT[s]} /> {t(`reliability.strip.${s}`)}
        </li>
      ))}
    </ul>
  );
}

// PartStrip is the time of a place from left to right, a slat for each day or month of it.
export function PartStrip({ parts, report, target }: { parts: (number | null)[]; report: Report; target: number }) {
  const { t, locale, tz } = useT();
  const zone = report.zone || tz;
  const name = (i: number) => {
    const at = new Date(report.starts[i]!);
    return report.part_of === "month" ? monthYear(thisMonth(zone, at), locale) : dateText(locale, at, zone);
  };
  const missed = parts.filter((v) => v != null && v < target).length;
  return (
    <span role="img" aria-label={t("reliability.missed.n", { n: missed, total: parts.filter((v) => v != null).length })} className="flex h-4 min-w-[120px] gap-px">
      {parts.map((v, i) => (
        <span key={i} title={`${name(i)}\n${shareText(locale, v) ?? t("reliability.none_known")}`} className="min-w-0 flex-1 rounded-[1px]" style={{ background: PAINT[stateOf(v, target)] }} />
      ))}
    </span>
  );
}
