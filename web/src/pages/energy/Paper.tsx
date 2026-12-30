// The sheet that is printed in the place of the page: one month of everything on one A4, with the twelve months it is one
// of. It goes when the print window of the browser closes.
import { useEffect } from "react";
import { createPortal } from "react-dom";
import { useInfo } from "../../api/queries";
import type { S } from "../../api/client";
import { monthYear } from "../../components/WarrantyMonths";
import { formatTime, useT } from "../../i18n";
import { kwTenths } from "../../lib/facts";
import { BarNames, Bars } from "./Bars";
import { sourceOf, told } from "./Figures";
import { carbonText, itKnown, keyOf, kwhText, moneyText, nameOf, pueText, readShare, type Place } from "./words";

export function Paper({ report, places, place, month, now, costs, onClose }: { report: S["EnergyReport"]; places: Place[]; place: Place; month: string; now: string; costs: boolean; onClose: () => void }) {
  const ctx = useT();
  const { t, locale, tz } = ctx;
  const info = useInfo().data;
  useEffect(() => {
    // Once it is laid out.
    const id = requestAnimationFrame(() => window.print());
    window.addEventListener("afterprint", onClose);
    return () => {
      cancelAnimationFrame(id);
      window.removeEventListener("afterprint", onClose);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const of = place.months.find((m) => m.month === month)!;
  const carbon = report.co2 != null;
  return createPortal(
    <div className="print-sheet energy-paper">
      <header>
        <div>
          <h1>{t("energy.paper")}</h1>
          <p>
            {info?.name || "dcimsum"}, {monthYear(month, locale)}
            {month === now && ` (${t("energy.paper.under_way")})`}
          </p>
        </div>
      </header>
      <h2>{nameOf(t, place)}</h2>
      <dl>
        {told(ctx, of, report, costs).map((f) => (
          <div key={f.key}>
            <dt>{f.label}</dt>
            <dd>
              <strong>{f.value ?? "-"}</strong> {f.value !== null && f.unit}
            </dd>
            <dd>{f.sub}</dd>
          </div>
        ))}
      </dl>
      <h2>{t("energy.chart")}</h2>
      <Bars paper months={place.months} chosen={month} height={210} />
      <BarNames months={place.months} />
      <h2>
        {t("energy.table")}, {monthYear(month, locale)}
      </h2>
      <table>
        <thead>
          <tr>
            <th>{t("energy.place")}</th>
            <th className="num">{t("energy.it.kwh")}</th>
            <th className="num">{t("energy.paper.average")}</th>
            <th className="num">{t("energy.paper.peak")}</th>
            <th className="num">{t("energy.paper.measured")}</th>
            <th className="num">{t("energy.facility.kwh")}</th>
            <th className="from">{t("energy.source")}</th>
            <th className="num">{t("energy.pue")}</th>
            {costs && <th className="num">{t("energy.cost")}</th>}
            {carbon && <th className="num">{t("energy.co2")}</th>}
          </tr>
        </thead>
        <tbody>
          {places.map((p) => {
            const u = p.months.find((m) => m.month === month);
            if (!u) return null;
            const share = readShare(u);
            return (
              <tr key={keyOf(p)}>
                <td className={p.kind === "room" ? "in" : "top"}>{nameOf(t, p)}</td>
                <td className="num">{itKnown(u) ? kwhText(locale, u.it_kwh) : "-"}</td>
                <td className="num">{u.average_w != null ? kwTenths(locale, u.average_w) : "-"}</td>
                <td className="num">{u.peak_w != null ? kwTenths(locale, u.peak_w) : "-"}</td>
                <td className="num">{share !== null ? `${share}%` : "-"}</td>
                <td className="num">{u.facility_kwh != null ? kwhText(locale, u.facility_kwh) : "-"}</td>
                <td className="from">{u.facility_from ? sourceOf(t, u) : "-"}</td>
                <td className="num">{u.pue != null ? pueText(locale, u.pue) : "-"}</td>
                {costs && <td className="num">{u.cost != null ? moneyText(locale, u.cost, report.currency) : "-"}</td>}
                {carbon && <td className="num">{u.co2_kg != null ? carbonText(locale, u.co2_kg).join(" ") : "-"}</td>}
              </tr>
            );
          })}
        </tbody>
      </table>
      <footer>
        <p>{t("energy.paper.pue")}</p>
        <p>{t("energy.paper.zone", { zone: report.zone || tz })}</p>
        <p>{t("energy.paper.made", { when: formatTime(ctx, new Date().toISOString(), "dated") })}</p>
      </footer>
    </div>,
    document.body,
  );
}
