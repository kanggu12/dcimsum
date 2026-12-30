// The energy of a month in each place, beside each other: the sites, and their server rooms under them.
import type { S } from "../../api/client";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { sourceOf } from "./Figures";
import { itKnown, keyOf, kwhText, moneyText, nameOf, pueText, type Place } from "./words";

export function Places({ places, month, chosen, report, costs, onPick }: { places: Place[]; month: string; chosen: string; report?: S["EnergyReport"]; costs: boolean; onPick: (key: string) => void }) {
  const { t, locale } = useT();
  const dash = <span className="text-ink-3">-</span>;
  const wide = "num hidden xl:table-cell";
  // The last column until there is room for the cost.
  const last = costs ? "num sm:max-xl:!pr-5" : "num";
  return (
    <ListBox of="energy">
      <table className="table">
        <thead>
          <tr>
            <th>{t("energy.place")}</th>
            <th className="num">{t("energy.it.kwh")}</th>
            <th className="num">{t("energy.facility.kwh")}</th>
            <th className={last}>{t("energy.pue")}</th>
            {costs && <th className={wide}>{t("energy.cost")}</th>}
          </tr>
        </thead>
        <tbody>
          {!report && <SkeletonRows rows={4} cols={["", "num", "num", "num"]} />}
          {places.map((p) => {
            const u = p.months.find((m) => m.month === month);
            const key = keyOf(p);
            return (
              <tr key={key} aria-selected={key === chosen} className="cursor-default" tabIndex={0} onClick={() => onPick(key)} onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && onPick(key)}>
                <td className={p.kind === "room" ? "" : "font-medium"}>
                  <span className={`block max-w-[220px] truncate ${p.kind === "room" ? "pl-4" : ""}`}>{nameOf(t, p)}</span>
                </td>
                <td className="num">{u && itKnown(u) ? kwhText(locale, u.it_kwh) : dash}</td>
                {/* Of a site of which only some rooms are known it is no sum of the site. */}
                <td className="num" title={u?.facility_from ? sourceOf(t, u) : undefined}>
                  {u?.facility_kwh != null ? kwhText(locale, u.facility_kwh) : dash}
                </td>
                <td className={last}>{u?.pue != null ? pueText(locale, u.pue) : dash}</td>
                {costs && <td className={wide}>{u?.cost != null ? moneyText(locale, u.cost, report?.currency) : dash}</td>}
              </tr>
            );
          })}
        </tbody>
      </table>
    </ListBox>
  );
}
