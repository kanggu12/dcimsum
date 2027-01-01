// The sheet that is printed in the place of the page: how dependable everything that is looked at was, on one A4, for who
// has it read and not looked up. It goes when the print window of the browser closes.
import { useEffect } from "react";
import { createPortal } from "react-dom";
import { useInfo } from "../../api/queries";
import { formatNumber, formatTime, useT } from "../../i18n";
import { daysText } from "../../lib/days";
import { faultName } from "../../lib/health";
import { told } from "./Figures";
import { MonthNames, Months } from "./Months";
import { daysOf, shareText, spanText, targetText, type Numbers, type Place, type Report } from "./words";

export function Paper({ report: r, of, span, places, onClose }: { report: Report; of: string; span: string; places: Place[]; onClose: () => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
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
  const lasted = (l: Numbers["repair"]) => (l ? spanText(locale, l.mean_s) : "-");
  const row = (key: string, name: string, n: Numbers, top: boolean) => (
    <tr key={key}>
      <td className={top ? "top" : "in"}>{name}</td>
      <td className="num">{formatNumber(locale, n.devices)}</td>
      <td className="num">{shareText(locale, n.availability) ?? "-"}</td>
      <td className="num">{targetText(locale, n.target)}</td>
      <td className="num">{n.availability == null ? "-" : spanText(locale, n.down_each_s)}</td>
      <td className="num">{spanText(locale, n.allowed_each_s)}</td>
      <td className="num">{formatNumber(locale, n.issues)}</td>
      <td className="num">{lasted(n.repair)}</td>
      <td className="num">{lasted(n.ack)}</td>
      <td className="num">{n.between_s != null ? spanText(locale, n.between_s) : "-"}</td>
    </tr>
  );
  const rules = r.rules;
  return createPortal(
    <div className="print-sheet energy-paper">
      <header>
        <div>
          <h1>{t("reliability.paper")}</h1>
          <p>
            {info?.name || "dcimsum"}, {of}, {span}
          </p>
        </div>
      </header>
      <dl className="!mt-4" style={{ gridTemplateColumns: "1.35fr repeat(5, minmax(0, 1fr))" }}>
        {told(ctx, r.all, r.before).map((f) => (
          <div key={f.key}>
            <dt>{f.abbr ? `${f.label} (${f.abbr})` : f.label}</dt>
            <dd>
              <strong>{f.value ?? "-"}</strong>
            </dd>
            <dd>{f.sub}</dd>
          </div>
        ))}
      </dl>
      <h2>{t("reliability.months")}</h2>
      <Months paper months={r.months} chosen={r.month ?? ""} height={190} />
      <MonthNames paper months={r.months} />
      <h2>{t("reliability.places")}</h2>
      <table>
        <thead>
          <tr>
            <th>{t("reliability.place")}</th>
            <th className="num">{t("reliability.devices")}</th>
            <th className="num">{t("reliability.availability")}</th>
            <th className="num">{t("reliability.goal")}</th>
            <th className="num">{t("reliability.down_each")}</th>
            <th className="num">{t("reliability.may_be")}</th>
            <th className="num">{t("reliability.issues")}</th>
            <th className="num">MTTR</th>
            <th className="num">MTTA</th>
            <th className="num">MTBF</th>
          </tr>
        </thead>
        <tbody>
          {row("all", of, r.all, true)}
          {places.map((p) => row(`${p.kind}-${p.id}`, p.kind === "team" ? t("where.team", { name: p.name }) : p.name, p, p.kind === "site"))}
        </tbody>
      </table>
      {r.outages.length > 0 && (
        <>
          <h2>{t("reliability.view.outages")}</h2>
          <table>
            <thead>
              <tr>
                <th>{t("issues.col.device")}</th>
                <th>{t("issues.col.what")}</th>
                <th>{t("issues.col.place")}</th>
                <th>{t("reliability.from")}</th>
                <th>{t("reliability.to")}</th>
                <th className="num">{t("reliability.down")}</th>
              </tr>
            </thead>
            <tbody>
              {r.outages.slice(0, 10).map((o) => (
                <tr key={`${o.issue_id}-${o.from}`}>
                  <td>{o.device}</td>
                  <td>{faultName(t, o.code)}</td>
                  <td>{[o.room, o.rack].filter(Boolean).join(" ") || "-"}</td>
                  <td>{formatTime(ctx, o.from, "dated")}</td>
                  <td>{o.to ? formatTime(ctx, o.to, "dated") : t("reliability.not_over")}</td>
                  <td className="num">{spanText(locale, o.seconds)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
      <footer>
        <p>
          {t(`reliability.rules.measure.${rules.measure}`)} {rules.hours === "work" && t("reliability.paper.work", { days: daysText(t, daysOf(rules.work_days)), from: rules.work_from, to: rules.work_to })}
        </p>
        <p>{t("reliability.paper.left_out", { planned: spanText(locale, r.all.planned_s), off: spanText(locale, r.all.off_s), unwatched: spanText(locale, r.all.unwatched_s) })}</p>
        <p>
          {t("energy.paper.zone", { zone: r.zone })} {t("energy.paper.made", { when: formatTime(ctx, new Date().toISOString(), "dated") })}
        </p>
      </footer>
    </div>,
    document.body,
  );
}
