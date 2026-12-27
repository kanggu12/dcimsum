// How everything is doing in four figures, each with its picture.
import type { ReactNode } from "react";
import { Link } from "react-router";
import type { S } from "../../api/client";
import { Blocks, Day, Figure, Parts, Warm } from "../../components/Mini";
import { peakOf, usePlaceGraph } from "../../components/PlaceTrend";
import { useT } from "../../i18n";
import { evenly } from "../../lib/even";
import { kwText } from "../../lib/facts";
import { useHeat } from "../../lib/heat";

type Rack = S["Rack"];

// Vitals is how everything is doing in four figures, each with its picture: how many devices and
// what state they are in, what they draw with the day behind it, the warmest air with the limits
// on its scale, and the units that are taken.
// close is with the picture of each beside it, in a low window.
export function Vitals({ o, racks, close }: { o: S["Overview"]; racks: Rack[]; close?: boolean }) {
  const { t, locale } = useT();
  const limits = useHeat();
  const day = usePlaceGraph({}, 24).data;
  // The warmest air of the racks, with the rack it is in; a device in no rack that is warmer still
  // is named itself. The racks alone said nothing was read while a loose server read 24.8 °C.
  const at = racks.reduce<Rack | null>((a, r) => (r.stats?.inlet_max_c != null && (a === null || r.stats.inlet_max_c > a.stats!.inlet_max_c!) ? r : a), null);
  const loose = o.inlet_max_c != null && (at?.stats?.inlet_max_c == null || o.inlet_max_c > at.stats.inlet_max_c);
  const hottest = loose ? o.inlet_max_c : at?.stats?.inlet_max_c;
  const hotName = loose ? o.inlet_max_device : at?.name;
  const top = day ? peakOf(day) : 0;
  // What PDUs measure is power as well, where no BMC says any.
  const powered = o.power_read > 0 || o.power_metered > 0;
  const share = o.units_total ? (100 * o.units_used) / o.units_total : 0;
  const ill = (o.health.critical ?? 0) + (o.health.warning ?? 0);
  return (
    <section className="panel @container overflow-hidden lg:col-span-full">
      <ul data-flow className={`-mr-px -mb-px grid ${evenly(4).grid}`}>
        <Vital close={close} to="/devices" label={t("overview.devices")} more={ill > 0 ? t("overview.ill", { n: ill }) : undefined} figure={<Figure value={o.devices} className={HERO} />}>
          <Parts
            height={28}
            parts={[
              { key: "critical", value: o.health.critical ?? 0, label: t("health.critical"), colour: "var(--bad-dot)" },
              { key: "warning", value: o.health.warning ?? 0, label: t("health.warning"), colour: "var(--warn-dot)" },
              { key: "ok", value: o.health.ok ?? 0, label: t("health.ok"), colour: "var(--fine)" },
              { key: "unknown", value: o.health.unknown ?? 0, label: t("health.unknown"), colour: "var(--ink-3)", hollow: true },
            ]}
          />
        </Vital>
        <Vital close={close} to="/racks?sort=-power" label={t("place.power")} more={top > 0 ? t("place.top", { kw: kwText(locale, top) }) : undefined} figure={powered ? <Figure value={o.watts / 1000} unit="kW" digits={o.watts < 1000 ? 2 : 1} className={HERO} /> : <None />}>
          {!powered && !top && <Unread />}
          {day && (powered || top > 0) && <Day values={day.watts} form="columns" hue="watt" height={28} />}
        </Vital>
        <Vital close={close} to={loose ? "/devices?sort=-inlet" : "/racks?sort=-inlet"} label={t("overview.inlet")} more={hotName || undefined} figure={hottest != null ? <Figure value={hottest} unit="°C" digits={1} className={HERO} /> : <None />}>
          {hottest == null && <Unread />}
          {hottest != null && (
            // Its numbers end on the line that the pictures beside it end on.
            <div className={close ? "-my-3" : "-mt-4"}>
              <Warm value={hottest} warmth={{ low: 15, warm: limits.warm, hot: limits.hot }} text={(v) => `${v}°`} />
            </div>
          )}
        </Vital>
        <Vital close={close} to="/racks?sort=-units" label={t("overview.space")} more={o.units_total ? t("overview.units", { used: o.units_used, total: o.units_total }) : undefined} figure={o.units_total ? <Figure value={Math.round(share)} unit="%" className={HERO} /> : <None />}>
          {o.units_total > 0 && <Blocks share={share} limit={90} rows={3} />}
        </Vital>
      </ul>
    </section>
  );
}

// The figures of the top of the page: the largest there are, a little smaller on a phone.
const HERO = "text-[26px] sm:text-[38px] sm:leading-[46px]";

// None is a figure that is not there: a dash on the line of the figures beside it. Those stand in a box
// with a quarter of their height over and under them, where the digits turn: without one as high the
// dash was some pixels higher than they are.
const None = () => (
  <span className={`readout inline-flex items-baseline leading-8 text-ink-3 ${HERO}`}>
    <span className="py-[0.25em] leading-none">-</span>
  </span>
);

// Unread stands where the picture of a figure would be, as high as one.
function Unread() {
  const { t } = useT();
  return <span className="flex h-7 items-center text-ink-3">{t("overview.unread")}</span>;
}

function Vital({ to, label, more, figure, children, close }: { to: string; label: string; more?: string; figure: ReactNode; children: ReactNode; close?: boolean }) {
  return (
    <li className="border-r border-b border-line-soft">
      <Link to={to} className={`flex h-full flex-col px-4 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px] sm:px-5 ${close ? "pt-2.5 pb-2" : "min-h-[132px] pt-3.5 pb-4"}`}>
        <span className="flex items-baseline gap-x-3 whitespace-nowrap text-ink-2">
          <span className="flex-none">{label}</span>
          {more && <span className="ml-auto min-w-0 truncate text-ink-3 max-sm:hidden">{more}</span>}
        </span>
        {close ? (
          <span className="flex items-center gap-6">
            {/* The digits have room over and under them to turn in, which the line does not need. */}
            <span className="-my-2 flex-none">{figure}</span>
            <span className="block min-w-0 flex-1">{children}</span>
          </span>
        ) : (
          <>
            <span className="block">{figure}</span>
            <span className="mt-auto block pt-2.5">{children}</span>
          </>
        )}
      </Link>
    </li>
  );
}
